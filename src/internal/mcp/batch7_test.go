package mcp

// Phase-2 batch-7 regression test (audit 05 D-1): an audit-write failure was
// only printed to stderr while the write call returned clean success — a
// silent audit gap under "Every write call is audited".

import (
	"os"
	"strings"
	"testing"
)

func TestAuditFailureSurfacedInResult(t *testing.T) {
	h := newSession(t)
	h.init()
	r := h.roots()
	// Make the audit log unwritable (disk full / permission analogue).
	if err := os.Chmod(r.Sys+"/var/log", 0o555); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(r.Sys+"/var/log", 0o755)
	out := h.callTool("hub_shared_write", map[string]any{
		"kind": "global-knowledge", "path": "shared/knowledge/b7.md", "content": "# b7\n",
	})
	if out.IsError {
		t.Fatalf("call must not fail: %s", out.Text)
	}
	text := out.Text
	if !strings.Contains(text, "WARNING: audit write failed") {
		t.Fatalf("D-1: audit gap is invisible to the client, result=%q", text)
	}
}
