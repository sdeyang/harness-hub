package mcp

import (
	"encoding/json"
	"strings"
	"testing"
)

// ---- framing: one JSON message per line, no Content-Length frames ----

func TestFrameSingleMessage(t *testing.T) {
	h := newSession(t)
	res := h.req("initialize", map[string]any{
		"protocolVersion": Proto20250326,
		"clientInfo":      map[string]any{"name": "frame-test", "version": "1"},
	})
	got := res.mustOK(t)
	if got["protocolVersion"] != Proto20250326 {
		t.Fatalf("protocolVersion = %v, want %s", got["protocolVersion"], Proto20250326)
	}
	if res.ID != float64(1) {
		t.Fatalf("id = %v, want 1 echoed", res.ID)
	}
}

func TestFrameMultipleMessagesOneWrite(t *testing.T) {
	h := newSession(t)
	initReq, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "initialize",
		"params": map[string]any{"protocolVersion": Proto20250326, "clientInfo": map[string]any{"name": "n", "version": "1"}}})
	notif, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "method": "notifications/initialized"})
	ping1, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 2, "method": "ping"})
	ping2, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 3, "method": "ping"})
	// Three requests plus one notification written in a single burst.
	lines := h.raw(string(initReq) + "\n" + string(notif) + "\n" + string(ping1) + "\n" + string(ping2) + "\n")
	if len(lines) != 3 {
		t.Fatalf("expected 3 response lines (notification gets none), got %d: %v", len(lines), lines)
	}
	ids := []any{}
	for _, l := range lines {
		r := parseResp(t, l)
		ids = append(ids, r.ID)
	}
	want := []any{float64(1), float64(2), float64(3)}
	for i := range want {
		if ids[i] != want[i] {
			t.Fatalf("response %d id = %v, want %v (order must be preserved)", i, ids[i], want[i])
		}
	}
}

func TestFrameEmptyLinesSkipped(t *testing.T) {
	h := newSession(t)
	body, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 7, "method": "ping"})
	lines := h.raw("\n\n   \n" + string(body) + "\n\n")
	if len(lines) != 1 {
		t.Fatalf("expected 1 response for 1 request (blank lines skipped), got %d: %v", len(lines), lines)
	}
	if parseResp(t, lines[0]).ID != float64(7) {
		t.Fatalf("id mismatch: %s", lines[0])
	}
}

func TestFrameParseError(t *testing.T) {
	h := newSession(t)
	lines := h.raw("this is not json\n")
	if len(lines) != 1 {
		t.Fatalf("expected 1 response line, got %d", len(lines))
	}
	r := parseResp(t, lines[0])
	r.mustErr(t, codeParseError)
	if r.ID != nil {
		t.Fatalf("parse error must carry id=null, got %v", r.ID)
	}
}

func TestFrameTruncatedJSON(t *testing.T) {
	h := newSession(t)
	r := parseResp(t, h.raw(`{"jsonrpc":"2.0","id":3,"method":"ping"` + "\n")[0])
	r.mustErr(t, codeParseError)
}

func TestFrameNoContentLengthFraming(t *testing.T) {
	h := newSession(t)
	body, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "ping"})
	// LSP-style framing must NOT be accepted: the header line is a parse
	// error, and the JSON body is then handled as its own message.
	lines := h.raw("Content-Length: " + strings.Repeat("0", 2) + "\r\n\r\n" + string(body) + "\n")
	if len(lines) < 1 {
		t.Fatalf("expected at least 1 response, got %v", lines)
	}
	parseResp(t, lines[0]).mustErr(t, codeParseError)
}

func TestFrameOversizedLineRejectedAndSessionSurvives(t *testing.T) {
	h := newSession(t)
	h.srv.MaxLine = 4096
	big := strings.Repeat("A", 5000)
	body, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 11, "method": "ping"})
	lines := h.raw(big + "\n" + string(body) + "\n")
	if len(lines) != 2 {
		t.Fatalf("expected 2 responses (oversized rejected, next served), got %d: %v", len(lines), lines)
	}
	e := parseResp(t, lines[0]).mustErr(t, codeParseError)
	if !strings.Contains(e.Message, "exceeds") {
		t.Fatalf("oversized rejection message = %q, want it to mention the limit", e.Message)
	}
	if parseResp(t, lines[1]).ID != float64(11) {
		t.Fatalf("session did not survive the oversized line: %s", lines[1])
	}
}

func TestFrameUnknownMethod(t *testing.T) {
	h := newSession(t)
	h.init()
	r := h.req("tools/execute", map[string]any{})
	r.mustErr(t, codeMethodNotFound)
	if !strings.Contains(r.Err.Message, "tools/execute") {
		t.Fatalf("message should name the method: %s", r.Err.Message)
	}
}

func TestFrameInvalidRequest(t *testing.T) {
	h := newSession(t)
	bad, _ := json.Marshal(map[string]any{"jsonrpc": "1.0", "id": 1, "method": "ping"})
	parseResp(t, h.raw(string(bad) + "\n")[0]).mustErr(t, codeInvalidRequest)
	noMethod, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 2})
	parseResp(t, h.raw(string(noMethod) + "\n")[0]).mustErr(t, codeInvalidRequest)
}

func TestFrameNotificationGetsNoResponse(t *testing.T) {
	h := newSession(t)
	h.init()
	notif, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "method": "notifications/initialized"})
	if lines := h.raw(string(notif) + "\n"); len(lines) != 0 {
		t.Fatalf("notification must produce no response, got %v", lines)
	}
}

func TestServeEOFReturnsZero(t *testing.T) {
	h := newSession(t)
	var out strings.Builder
	if rc := h.srv.Serve(strings.NewReader(""), &out); rc != 0 {
		t.Fatalf("Serve on empty stdin rc=%d, want 0", rc)
	}
	if out.Len() != 0 {
		t.Fatalf("empty stdin produced output: %q", out.String())
	}
}

func TestRequestBeforeInitializeRejected(t *testing.T) {
	h := newSession(t)
	h.req("tools/list", nil).mustErr(t, codeInvalidRequest)
	h.req("tools/call", map[string]any{"name": "hub_project_list"}).mustErr(t, codeInvalidRequest)
	// ping is always allowed
	h.req("ping", nil).mustOK(t)
}
