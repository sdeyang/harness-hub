package mcp

// Phase-3 3F batch11 (R-11): every list/search tool now shares ONE limit
// semantics — negative collapses to the default, >max clamps, def==0 means
// "all" for pure list tools.

import "testing"

func TestArgLimitSemantics(t *testing.T) {
	cases := []struct {
		in    map[string]any
		def   int
		max   int
		want  int
		label string
	}{
		{map[string]any{}, 20, 500, 20, "absent -> default"},
		{map[string]any{"limit": 5.0}, 20, 500, 5, "explicit"},
		{map[string]any{"limit": -3.0}, 20, 500, 20, "negative -> default"},
		{map[string]any{"limit": 9999.0}, 20, 500, 500, "over max -> clamp"},
		{map[string]any{}, 0, 500, 0, "list default = all"},
	}
	for _, c := range cases {
		if got := argLimit(c.in, c.def, c.max); got != c.want {
			t.Errorf("%s: argLimit=%d want %d", c.label, got, c.want)
		}
	}
}

func TestListToolsAcceptLimit(t *testing.T) {
	h := newSession(t)
	h.req("initialize", map[string]any{
		"protocolVersion": "2025-03-26",
		"clientInfo":      map[string]any{"name": "batch11", "version": "0"},
	})
	h.callTool("hub_session_list", map[string]any{"limit": 1.0}).mustAccept(t)
	h.callTool("hub_memory_list", map[string]any{"limit": 1.0}).mustAccept(t)
	// knowledge_search needs an indexed root (pre-existing contract); its
	// clamp path is covered by TestArgLimitSemantics.
}
