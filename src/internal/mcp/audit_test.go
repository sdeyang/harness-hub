package mcp

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestWriteSurfaceAudited: every write-class tool call appends exactly one
// audit record carrying ts, clientInfo, tool, args_sha256, result and rc.
func TestWriteSurfaceAudited(t *testing.T) {
	h := newSession(t)
	h.req("initialize", map[string]any{
		"protocolVersion": Proto20250326,
		"clientInfo":      map[string]any{"name": "hermes", "title": "Hermes Agent", "version": "1.0.2"},
	}).mustOK(t)
	r := h.roots()
	for _, d := range []string{"data", "artifacts"} {
		if err := os.MkdirAll(filepath.Join(r.Shared, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}

	calls := []struct {
		tool string
		args map[string]any
	}{
		{"hub_shared_write", map[string]any{"kind": "global-knowledge", "path": "shared/knowledge/a1.md", "content": "alpha"}},
		{"hub_cas_put", map[string]any{"content": "blob-body", "name": "audit-ref"}},
		{"hub_session_append", map[string]any{"harness": "openclaw", "text": "session line"}},
		{"hub_project_new", map[string]any{"name": "auditproj"}},
		{"hub_conflict_record", map[string]any{"path": "shared/knowledge/a1.md"}},
	}
	for _, c := range calls {
		h.callTool(c.tool, c.args).mustAccept(t)
	}

	recs := h.auditRecords()
	if len(recs) != len(calls) {
		t.Fatalf("audit records = %d, want %d", len(recs), len(calls))
	}
	for i, rec := range recs {
		if rec.Tool != calls[i].tool {
			t.Fatalf("record %d tool = %q, want %q", i, rec.Tool, calls[i].tool)
		}
		if rec.TS == "" {
			t.Fatalf("record %d has no ts", i)
		}
		if rec.Client != "hermes/1.0.2" {
			t.Fatalf("record %d client = %q, want hermes/1.0.2 (clientInfo from initialize)", i, rec.Client)
		}
		if len(rec.ArgsSHA) != 64 || strings.Trim(rec.ArgsSHA, "0123456789abcdef") != "" {
			t.Fatalf("record %d args_sha256 = %q, want 64 hex chars", i, rec.ArgsSHA)
		}
		if rec.RC != 0 {
			t.Fatalf("record %d rc = %d, want 0", i, rec.RC)
		}
		if len(rec.Result) == 0 {
			t.Fatalf("record %d has no result metadata", i)
		}
		if rec.Root != r.Root {
			t.Fatalf("record %d root = %q, want fixture root", i, rec.Root)
		}
	}
	// shared_write records the path and the content hash.
	sw := recs[0]
	if sw.Result["path"] != "shared/knowledge/a1.md" {
		t.Fatalf("shared_write result path = %v", sw.Result["path"])
	}
	if len(sw.Result["sha256"].(string)) != 64 {
		t.Fatalf("shared_write result sha = %v", sw.Result["sha256"])
	}
	// args_sha256 differs between distinct argument sets and is stable for
	// identical ones.
	h.callTool("hub_shared_write", map[string]any{"kind": "global-knowledge", "path": "shared/knowledge/a1.md", "content": "alpha"}).mustAccept(t)
	h.callTool("hub_shared_write", map[string]any{"kind": "global-knowledge", "path": "shared/knowledge/a1.md", "content": "beta"}).mustAccept(t)
	recs = h.auditRecords()
	if recs[len(recs)-2].ArgsSHA == recs[len(recs)-1].ArgsSHA {
		t.Fatalf("distinct argument sets must hash differently")
	}
}

// TestRejectedWritesAuditedWithRC1: a refusal is not silence — it is recorded
// with rc=1 so an operator can see the attempt.
func TestRejectedWritesAuditedWithRC1(t *testing.T) {
	h := newSession(t)
	h.init()
	h.callTool("hub_shared_write", map[string]any{"kind": "global-knowledge", "path": "hub/docs/evil.md", "content": "x"}).mustReject(t)
	h.callTool("hub_shared_write", map[string]any{"kind": "global-knowledge", "path": "shared/knowledge/AGENTS.md", "content": "x"}).mustReject(t)
	recs := h.auditRecords()
	if len(recs) != 2 {
		t.Fatalf("rejected writes must be audited: got %d records", len(recs))
	}
	for i, rec := range recs {
		if rec.RC != 1 {
			t.Fatalf("record %d rc = %d, want 1", i, rec.RC)
		}
	}
}

// TestAuditNeverContainsContent: the log stores argument hashes, not the
// content that was written.
func TestAuditNeverContainsContent(t *testing.T) {
	h := newSession(t)
	h.init()
	secret := "TOP-SECRET-INLINE-CONTENT-9d41f0"
	h.callTool("hub_shared_write", map[string]any{"kind": "global-knowledge", "path": "shared/knowledge/secretish.md", "content": secret}).mustAccept(t)
	h.callTool("hub_cas_put", map[string]any{"content": secret}).mustAccept(t)
	b, err := os.ReadFile(h.audit)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), secret) {
		t.Fatalf("audit log must not store written content")
	}
}

// TestAuditLocationAndPermissions: hub/var/log/mcp-audit.jsonl, 0600,
// machine-local (hub/var/ is gitignored).
func TestAuditLocationAndPermissions(t *testing.T) {
	h := newSession(t)
	h.init()
	h.callTool("hub_shared_write", map[string]any{"kind": "global-knowledge", "path": "shared/knowledge/p.md", "content": "x"}).mustAccept(t)
	rel, err := filepath.Rel(filepath.Join(h.roots().Sys), h.audit)
	if err != nil {
		t.Fatal(err)
	}
	if rel != filepath.Join("var", "log", "mcp-audit.jsonl") {
		t.Fatalf("audit path = %s, want hub/var/log/mcp-audit.jsonl", rel)
	}
	fi, err := os.Stat(h.audit)
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode().Perm() != 0o600 {
		t.Fatalf("audit log mode = %v, want 0600", fi.Mode().Perm())
	}
}

// TestNoAuditOption: an explicitly disabled audit path writes nothing.
func TestNoAuditOption(t *testing.T) {
	r := newFixtureRoots(t)
	srv := New(r, "")
	var out strings.Builder
	input := `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-03-26","clientInfo":{"name":"x","version":"1"}}}
{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"hub_shared_write","arguments":{"kind":"global-knowledge","path":"shared/knowledge/no-audit.md","content":"x"}}}
`
	if rc := srv.Serve(strings.NewReader(input), &out); rc != 0 {
		t.Fatalf("Serve rc=%d", rc)
	}
	if _, err := os.Stat(filepath.Join(r.Sys, "var", "log", "mcp-audit.jsonl")); err == nil {
		t.Fatalf("audit disabled but a log file exists")
	}
}
