package mcp

import (
	"strings"
	"testing"
)

func TestToolsCallUnknownTool(t *testing.T) {
	h := newSession(t)
	h.init()
	for _, name := range []string{"hub_delete_everything", "shared_write", "bash", "hub__", "hub_update_apply"} {
		h.call(name, map[string]any{}).mustErr(t, codeInvalidParams)
	}
}

func TestToolsCallMissingRequiredParam(t *testing.T) {
	h := newSession(t)
	h.init()
	cases := []struct {
		tool string
		args map[string]any
		want string
	}{
		{"hub_shared_write", map[string]any{"kind": "global-knowledge", "path": "shared/knowledge/x.md"}, "content"},
		{"hub_shared_write", map[string]any{"path": "shared/knowledge/x.md", "content": "c"}, "kind"},
		{"hub_shared_write", map[string]any{"kind": "global-knowledge", "content": "c"}, "path"},
		{"hub_knowledge_search", map[string]any{}, "query"},
		{"hub_project_status", map[string]any{}, "name"},
		{"hub_project_new", map[string]any{}, "name"},
		{"hub_conflict_record", map[string]any{}, "path"},
		{"hub_session_append", map[string]any{"kind": "event", "text": "t"}, "harness"},
		{"hub_session_append", map[string]any{"harness": "hermes"}, "text"},
		{"hub_cas_put", map[string]any{}, "content"},
		{"hub_path_check", map[string]any{"kind": "skill"}, "path"},
	}
	for _, c := range cases {
		r := h.call(c.tool, c.args)
		e := r.mustErr(t, codeInvalidParams)
		if !strings.Contains(e.Message, c.want) {
			t.Fatalf("%s: rejection %q must name the missing argument %q", c.tool, e.Message, c.want)
		}
	}
}

func TestToolsCallUnknownArgumentRejected(t *testing.T) {
	h := newSession(t)
	h.init()
	e := h.call("hub_shared_write", map[string]any{
		"kind": "global-knowledge", "path": "shared/knowledge/x.md", "content": "c",
		"force": true, "target": "/etc/passwd",
	}).mustErr(t, codeInvalidParams)
	if !strings.Contains(e.Message, "unknown argument") {
		t.Fatalf("message = %q", e.Message)
	}
}

func TestToolsCallWrongTypesRejected(t *testing.T) {
	h := newSession(t)
	h.init()
	h.call("hub_shared_write", map[string]any{"kind": 1, "path": "shared/knowledge/x.md", "content": "c"}).mustErr(t, codeInvalidParams)
	h.call("hub_shared_write", map[string]any{"kind": "global-knowledge", "path": "shared/knowledge/x.md", "content": 42}).mustErr(t, codeInvalidParams)
	h.call("hub_knowledge_search", map[string]any{"query": "x", "limit": "ten"}).mustErr(t, codeInvalidParams)
	h.call("hub_knowledge_index", map[string]any{"rebuild": "yes"}).mustErr(t, codeInvalidParams)
	// Non-integral numbers are not integers.
	h.call("hub_knowledge_search", map[string]any{"query": "x", "limit": 1.5}).mustErr(t, codeInvalidParams)
}

func TestToolsCallKindEnumEnforced(t *testing.T) {
	h := newSession(t)
	h.init()
	// A hub-domain kind is rejected at validation time (schema enum), before
	// any handler runs.
	e := h.call("hub_shared_write", map[string]any{
		"kind": "system-src", "path": "shared/knowledge/x.md", "content": "c",
	}).mustErr(t, codeInvalidParams)
	if !strings.Contains(e.Message, "must be one of") {
		t.Fatalf("message = %q", e.Message)
	}
}

func TestToolsCallMissingName(t *testing.T) {
	h := newSession(t)
	h.init()
	h.req("tools/call", map[string]any{"arguments": map[string]any{}}).mustErr(t, codeInvalidParams)
	h.req("tools/call", map[string]any{}).mustErr(t, codeInvalidParams)
	h.req("tools/call", nil).mustErr(t, codeInvalidParams)
}

// ---- read surface smoke on a fixture tree ----

func TestReadSurfaceSmoke(t *testing.T) {
	h := newSession(t)
	h.init()
	r := h.roots()

	// knowledge: seed a note, index it, then search
	seed := "shared/knowledge/p8-note.md"
	h.callTool("hub_shared_write", map[string]any{
		"kind": "global-knowledge", "path": seed, "content": "# P8 note\n\nquantum widget registry\n",
	}).mustAccept(t)
	idx := h.callTool("hub_knowledge_index", map[string]any{"rebuild": true}).mustAccept(t)
	if _, ok := idx["total"]; !ok {
		t.Fatalf("knowledge_index payload: %v", idx)
	}
	sres := h.callTool("hub_knowledge_search", map[string]any{"query": "quantum", "limit": 5}).mustAccept(t)
	if n, _ := sres["count"].(float64); n < 1 {
		t.Fatalf("knowledge_search found no hits: %v", sres)
	}
	// F3: every hit carries its index domain; default domain filter is "all".
	hl, _ := sres["hits"].([]any)
	if len(hl) == 0 {
		t.Fatalf("knowledge_search hits empty: %v", sres)
	}
	if h0, _ := hl[0].(map[string]any); h0["domain"] != "knowledge" {
		t.Fatalf("hit missing domain field: %v", hl[0])
	}
	if sres["domain"] != "all" {
		t.Fatalf("default domain echo = %v, want all", sres["domain"])
	}
	// F3: domain filter excludes the knowledge note.
	fres := h.callTool("hub_knowledge_search", map[string]any{"query": "quantum", "domain": "docs"}).mustAccept(t)
	if n, _ := fres["count"].(float64); n != 0 {
		t.Fatalf("domain=docs should not match knowledge note: %v", fres)
	}

	// project list/status
	h.callTool("hub_project_new", map[string]any{"name": "p8demo"}).mustAccept(t)
	pl := h.callTool("hub_project_list", nil).mustAccept(t)
	if n, _ := pl["count"].(float64); n != 1 {
		t.Fatalf("project_list count = %v, want 1", pl["count"])
	}
	if out := h.callTool("hub_project_status", map[string]any{"name": "p8demo"}); out.IsError {
		t.Fatalf("project_status errored: %s", out.Text)
	}

	// path check
	pc := h.callTool("hub_path_check", map[string]any{"kind": "global-knowledge", "path": "shared/knowledge/ok.md"}).mustAccept(t)
	if pc["ok"] != true {
		t.Fatalf("path_check payload = %v", pc)
	}

	// machine status carries the fixture machine id
	ms := h.callTool("hub_machine_status", nil).mustAccept(t)
	if id, _ := ms["machine_id"].(string); len(id) < 8 {
		t.Fatalf("machine_status has no machine_id: %v", ms)
	}
	if rootOut, _ := ms["root"].(string); rootOut != r.Root {
		t.Fatalf("machine_status root = %v, want fixture %s", ms["root"], r.Root)
	}

	// doctor: report passthrough with rc
	doc := h.callTool("hub_doctor", nil).mustAccept(t)
	if _, ok := doc["rc"]; !ok {
		t.Fatalf("doctor payload has no rc: %v", doc)
	}

	// update status/history
	us := h.callTool("hub_update_status", nil).mustAccept(t)
	if _, ok := us["current_present"]; !ok {
		t.Fatalf("update_status payload: %v", us)
	}
	h.callTool("hub_update_history", nil).mustAccept(t)

	// session list, memory list, cas status
	h.callTool("hub_session_list", nil).mustAccept(t)
	h.callTool("hub_memory_list", nil).mustAccept(t)
	h.callTool("hub_cas_status", nil).mustAccept(t)

	// conflict detectors (read-only)
	h.callTool("hub_conflict_scan", nil).mustAccept(t)
	h.callTool("hub_conflict_find", nil).mustAccept(t)

	// integration list/verify must answer without crashing on a fixture that
	// has no manifest: an error result is acceptable, a shell success is not.
	if out := h.callTool("hub_integration_list", nil); out.Text == "" {
		t.Fatalf("integration_list returned empty text")
	}
	if out := h.callTool("hub_integration_verify", nil); out.Text == "" {
		t.Fatalf("integration_verify returned empty text")
	}
}

func TestReadCallsNeverAudited(t *testing.T) {
	h := newSession(t)
	h.init()
	for _, c := range []struct {
		tool string
		args map[string]any
	}{
		{"hub_project_list", nil},
		{"hub_machine_status", nil},
		{"hub_memory_list", nil},
		{"hub_cas_status", nil},
		{"hub_update_status", nil},
		{"hub_session_list", nil},
		{"hub_conflict_scan", nil},
		{"hub_conflict_find", nil},
		{"hub_path_check", map[string]any{"kind": "global-knowledge", "path": "shared/knowledge/x.md"}},
		{"hub_doctor", nil},
	} {
		h.callTool(c.tool, c.args)
	}
	if recs := h.auditRecords(); len(recs) != 0 {
		t.Fatalf("read calls must not be audited, got %d records: %+v", len(recs), recs)
	}
}

func TestPingAlwaysWorks(t *testing.T) {
	h := newSession(t)
	h.req("ping", nil).mustOK(t)
	h.init()
	h.req("ping", nil).mustOK(t)
}
