package mcp

import (
	"encoding/json"
	"reflect"
	"sort"
	"testing"
)

// wantTools is the frozen v1 surface: 15 read + 7 write = 22 tools.
var wantTools = []string{
	// read (15)
	"hub_knowledge_search",
	"hub_knowledge_index",
	"hub_project_list",
	"hub_project_status",
	"hub_path_check",
	"hub_integration_list",
	"hub_integration_verify",
	"hub_doctor",
	"hub_update_status",
	"hub_update_history",
	"hub_session_list",
	"hub_memory_list",
	"hub_machine_status",
	"hub_cas_status",
	"hub_cas_get",
	// write (7)
	"hub_shared_write",
	"hub_session_append",
	"hub_cas_put",
	"hub_project_new",
	"hub_conflict_scan",
	"hub_conflict_find",
	"hub_conflict_record",
}

func snapshot(t *testing.T) []map[string]any {
	t.Helper()
	h := newSession(t)
	h.init()
	res := h.req("tools/list", nil).mustOK(t)
	tools, ok := res["tools"].([]any)
	if !ok {
		t.Fatalf("tools/list has no tools array: %v", res)
	}
	out := make([]map[string]any, 0, len(tools))
	for _, x := range tools {
		m, ok := x.(map[string]any)
		if !ok {
			t.Fatalf("tool entry is not an object: %v", x)
		}
		out = append(out, m)
	}
	return out
}

func TestToolsListSnapshotExactNames(t *testing.T) {
	got := []string{}
	for _, tool := range snapshot(t) {
		name, _ := tool["name"].(string)
		got = append(got, name)
	}
	sort.Strings(got)
	want := append([]string(nil), wantTools...)
	sort.Strings(want)
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("tool set mismatch\n got=%v\nwant=%v", got, want)
	}
	if len(got) != 22 {
		t.Fatalf("tool count = %d, want 22", len(got))
	}
}

func TestToolsListNamesMatchMCPRules(t *testing.T) {
	for _, tool := range snapshot(t) {
		name, _ := tool["name"].(string)
		if !toolNameRe.MatchString(name) {
			t.Fatalf("tool name %q violates [A-Za-z0-9_-]+", name)
		}
		if d, _ := tool["description"].(string); d == "" {
			t.Fatalf("tool %q has no description", name)
		}
	}
}

func TestToolsListSchemasComplete(t *testing.T) {
	for _, tool := range snapshot(t) {
		name, _ := tool["name"].(string)
		sch, ok := tool["inputSchema"].(map[string]any)
		if !ok {
			t.Fatalf("tool %q has no inputSchema object", name)
		}
		if sch["type"] != "object" {
			t.Fatalf("tool %q inputSchema.type = %v, want object", name, sch["type"])
		}
		props, ok := sch["properties"].(map[string]any)
		if !ok {
			t.Fatalf("tool %q inputSchema has no properties map", name)
		}
		if v, ok := sch["additionalProperties"].(bool); !ok || v {
			t.Fatalf("tool %q must set additionalProperties=false", name)
		}
		if req, ok := sch["required"].([]any); ok {
			for _, r := range req {
				rn, _ := r.(string)
				if _, ok := props[rn]; !ok {
					t.Fatalf("tool %q requires %q which is not declared", name, rn)
				}
			}
		}
		for pname, pv := range props {
			pm, ok := pv.(map[string]any)
			if !ok {
				t.Fatalf("tool %q property %q is not an object", name, pname)
			}
			typ, _ := pm["type"].(string)
			switch typ {
			case "string", "integer", "boolean", "number", "object", "array":
			default:
				t.Fatalf("tool %q property %q has unusable type %q", name, pname, typ)
			}
			if d, _ := pm["description"].(string); d == "" {
				t.Fatalf("tool %q property %q has no description", name, pname)
			}
		}
	}
}

func TestToolsListSnapshotDeterministic(t *testing.T) {
	a, err := json.Marshal(snapshot(t))
	if err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal(snapshot(t))
	if err != nil {
		t.Fatal(err)
	}
	if string(a) != string(b) {
		t.Fatalf("tools/list snapshot is not deterministic")
	}
}

func TestToolsListWriteSurfaceDeclared(t *testing.T) {
	// hub_shared_write must declare kind/path/content as required, with kind
	// constrained to the shared-domain enum.
	var found map[string]any
	for _, tool := range snapshot(t) {
		if tool["name"] == "hub_shared_write" {
			found = tool
		}
	}
	if found == nil {
		t.Fatalf("hub_shared_write missing")
	}
	sch := found["inputSchema"].(map[string]any)
	req := sch["required"].([]any)
	if len(req) != 3 {
		t.Fatalf("hub_shared_write required = %v, want kind/path/content", req)
	}
	props := sch["properties"].(map[string]any)
	kind := props["kind"].(map[string]any)
	enum, ok := kind["enum"].([]any)
	if !ok || len(enum) != 7 {
		t.Fatalf("hub_shared_write kind enum = %v, want the 7 shared-domain kinds", kind["enum"])
	}
	seen := map[string]bool{}
	for _, e := range enum {
		seen[e.(string)] = true
	}
	for _, k := range []string{"artifact", "cas", "global-knowledge", "global-memory", "prompt", "rule", "skill"} {
		if !seen[k] {
			t.Fatalf("kind enum missing %q: %v", k, enum)
		}
	}
	if seen["project-data"] || seen["system-src"] || seen["system-var"] {
		t.Fatalf("kind enum must not expose non-shared kinds: %v", enum)
	}
}
