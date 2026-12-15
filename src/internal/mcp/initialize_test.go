package mcp

import (
	"strings"
	"testing"

	"hub/internal/version"
)

func TestInitializeNegotiates20250326(t *testing.T) {
	h := newSession(t)
	res := h.req("initialize", map[string]any{
		"protocolVersion": Proto20250326,
		"capabilities":    map[string]any{"tools": map[string]any{}},
		"clientInfo":      map[string]any{"name": "hermes", "title": "Hermes Agent", "version": "1.0.2"},
	}).mustOK(t)
	if res["protocolVersion"] != Proto20250326 {
		t.Fatalf("protocolVersion = %v", res["protocolVersion"])
	}
	si, ok := res["serverInfo"].(map[string]any)
	if !ok || si["name"] != "hub" || si["version"] != version.Version {
		t.Fatalf("serverInfo = %v, want name=hub version=%s", res["serverInfo"], version.Version)
	}
	caps, ok := res["capabilities"].(map[string]any)
	if !ok {
		t.Fatalf("capabilities missing")
	}
	if _, ok := caps["tools"]; !ok {
		t.Fatalf("capabilities must advertise tools, got %v", caps)
	}
	if h.srv.Client().Name != "hermes" || h.srv.Client().Version != "1.0.2" {
		t.Fatalf("clientInfo not recorded: %+v", h.srv.Client())
	}
	if h.srv.Protocol() != Proto20250326 {
		t.Fatalf("server protocol = %q", h.srv.Protocol())
	}
}

func TestInitializeNegotiates20241105(t *testing.T) {
	h := newSession(t)
	res := h.req("initialize", map[string]any{
		"protocolVersion": Proto20241105,
		"clientInfo":      map[string]any{"name": "openclaw", "version": "0.1"},
	}).mustOK(t)
	if res["protocolVersion"] != Proto20241105 {
		t.Fatalf("protocolVersion = %v, want the old version echoed", res["protocolVersion"])
	}
	if h.srv.Protocol() != Proto20241105 {
		t.Fatalf("server protocol = %q", h.srv.Protocol())
	}
	// The old protocol must still get the full tool surface.
	list := h.req("tools/list", nil).mustOK(t)
	if got := len(list["tools"].([]any)); got != 22 {
		t.Fatalf("tools/list over %s returned %d tools, want 22", Proto20241105, got)
	}
}

func TestInitializeNegotiatesModernRevisions(t *testing.T) {
	// Hermes/OpenClaw MCP SDKs request 2025-11-25 / 2025-06-18; the server
	// must negotiate them, not reject them (P9 wiring finding 2026-12-13).
	for _, proto := range []string{Proto20251125, Proto20250618} {
		h := newSession(t)
		res := h.req("initialize", map[string]any{
			"protocolVersion": proto,
			"capabilities":    map[string]any{"tools": map[string]any{}},
			"clientInfo":      map[string]any{"name": "hermes", "version": "1.0.2"},
		}).mustOK(t)
		if res["protocolVersion"] != proto {
			t.Fatalf("protocolVersion = %v, want echo of %s", res["protocolVersion"], proto)
		}
		if h.srv.Protocol() != proto {
			t.Fatalf("server protocol = %q", h.srv.Protocol())
		}
		list := h.req("tools/list", nil).mustOK(t)
		if got := len(list["tools"].([]any)); got != 22 {
			t.Fatalf("tools/list over %s returned %d tools, want 22", proto, got)
		}
	}
}

func TestInitializeUnsupportedVersionRejected(t *testing.T) {
	h := newSession(t)
	r := h.req("initialize", map[string]any{
		"protocolVersion": "1999-01-01",
		"clientInfo":      map[string]any{"name": "x", "version": "1"},
	})
	e := r.mustErr(t, codeInvalidParams)
	if !strings.Contains(e.Message, "1999-01-01") {
		t.Fatalf("message must name the rejected version: %s", e.Message)
	}
	if !strings.Contains(e.Message, Proto20250326) || !strings.Contains(e.Message, Proto20241105) {
		t.Fatalf("message must list supported versions: %s", e.Message)
	}
	if h.srv.Protocol() != "" {
		t.Fatalf("a rejected initialize must not set protocol state")
	}
}

func TestInitializeMissingProtocolVersion(t *testing.T) {
	h := newSession(t)
	h.req("initialize", map[string]any{"clientInfo": map[string]any{"name": "x"}}).mustErr(t, codeInvalidParams)
	h.req("initialize", map[string]any{}).mustErr(t, codeInvalidParams)
}

func TestInitializeMalformedParams(t *testing.T) {
	h := newSession(t)
	lines := h.raw(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":"not-an-object"}` + "\n")
	parseResp(t, lines[0]).mustErr(t, codeInvalidParams)
}

func TestInitializeIsIdempotentAndRecordsLatestClient(t *testing.T) {
	h := newSession(t)
	h.init()
	h.req("initialize", map[string]any{
		"protocolVersion": Proto20241105,
		"clientInfo":      map[string]any{"name": "second", "version": "2"},
	}).mustOK(t)
	if h.srv.Client().Name != "second" {
		t.Fatalf("latest clientInfo must win, got %+v", h.srv.Client())
	}
}

func TestClientInfoFlowsIntoAudit(t *testing.T) {
	h := newSession(t)
	h.req("initialize", map[string]any{
		"protocolVersion": Proto20250326,
		"clientInfo":      map[string]any{"name": "hermes", "version": "1.0.2"},
	}).mustOK(t)
	h.callTool("hub_shared_write", map[string]any{
		"kind": "global-knowledge", "path": "shared/knowledge/audit-client.md", "content": "# note\n",
	}).mustAccept(t)
	recs := h.auditRecords()
	if len(recs) != 1 {
		t.Fatalf("expected 1 audit record, got %d", len(recs))
	}
	if recs[0].Client != "hermes/1.0.2" {
		t.Fatalf("audit client = %q, want hermes/1.0.2", recs[0].Client)
	}
	if recs[0].Proto != Proto20250326 {
		t.Fatalf("audit proto = %q", recs[0].Proto)
	}
}
