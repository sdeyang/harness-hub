package mcp

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"hub/internal/hubinit"
	"hub/internal/root"
)

// newFixtureRoots builds a throwaway HUB_ROOT, fully isolated from the real
// hub (the real root has post-activation side effects and must never be
// touched by tests). HOME is redirected so hub init cannot write the real
// user config, and HUB_ROOT is cleared so resolution can't leak.
func newFixtureRoots(t *testing.T) *root.Roots {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("HUB_ROOT", "")
	base := t.TempDir()
	sys := filepath.Join(base, "hub")
	if err := os.MkdirAll(sys, 0o755); err != nil {
		t.Fatalf("mkdir sys: %v", err)
	}
	r := &root.Roots{
		Root:     base,
		Sys:      sys,
		Shared:   filepath.Join(base, "shared"),
		Projects: filepath.Join(base, "projects"),
		Source:   root.SourceFlag,
	}
	if err := hubinit.Run(r, io.Discard, false); err != nil {
		t.Fatalf("fixture hub init: %v", err)
	}
	return r
}

type resp struct {
	Raw    string
	ID     any
	Result map[string]any
	Err    *rpcError
}

func parseResp(t *testing.T, line string) resp {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal([]byte(line), &m); err != nil {
		t.Fatalf("response line is not valid JSON: %v\n%s", err, line)
	}
	r := resp{Raw: line}
	if v, ok := m["id"]; ok {
		r.ID = v
	}
	if e, ok := m["error"]; ok && e != nil {
		em, ok := e.(map[string]any)
		if !ok {
			t.Fatalf("error object malformed: %s", line)
		}
		code, _ := em["code"].(float64)
		msg, _ := em["message"].(string)
		r.Err = &rpcError{Code: int(code), Message: msg}
	}
	if res, ok := m["result"]; ok && res != nil {
		rm, ok := res.(map[string]any)
		if !ok {
			t.Fatalf("result object malformed: %s", line)
		}
		r.Result = rm
	}
	return r
}

func (r resp) mustOK(t *testing.T) map[string]any {
	t.Helper()
	if r.Err != nil {
		t.Fatalf("expected a result, got error %d: %s\n%s", r.Err.Code, r.Err.Message, r.Raw)
	}
	if r.Result == nil {
		t.Fatalf("expected a result, got none: %s", r.Raw)
	}
	return r.Result
}

func (r resp) mustErr(t *testing.T, code int) *rpcError {
	t.Helper()
	if r.Err == nil {
		t.Fatalf("expected JSON-RPC error %d, got result: %s", code, r.Raw)
	}
	if r.Err.Code != code {
		t.Fatalf("expected JSON-RPC code %d, got %d (%s)", code, r.Err.Code, r.Err.Message)
	}
	return r.Err
}

// toolOut is the decoded payload of a tools/call response.
type toolOut struct {
	Text    string
	IsError bool
	Raw     string
}

func (r resp) tool(t *testing.T) toolOut {
	t.Helper()
	res := r.mustOK(t)
	isErr, _ := res["isError"].(bool)
	c, ok := res["content"].([]any)
	if !ok || len(c) == 0 {
		t.Fatalf("tools/call response has no content: %s", r.Raw)
	}
	m, ok := c[0].(map[string]any)
	if !ok {
		t.Fatalf("content[0] is not an object: %s", r.Raw)
	}
	if typ, _ := m["type"].(string); typ != "text" {
		t.Fatalf("content[0].type = %v, want text", typ)
	}
	txt, _ := m["text"].(string)
	return toolOut{Text: txt, IsError: isErr, Raw: r.Raw}
}

// mustAccept asserts the tool succeeded and returns its JSON payload.
func (o toolOut) mustAccept(t *testing.T) map[string]any {
	t.Helper()
	if o.IsError {
		t.Fatalf("expected tool success, got isError: %s", o.Text)
	}
	var v map[string]any
	if err := json.Unmarshal([]byte(o.Text), &v); err != nil {
		t.Fatalf("tool text is not JSON: %v\n%s", err, o.Text)
	}
	return v
}

// mustReject asserts the tool refused (isError) and the reason mentions every
// expected substring. No policy rejection may ever look like a success.
func (o toolOut) mustReject(t *testing.T, want ...string) string {
	t.Helper()
	if !o.IsError {
		t.Fatalf("expected isError rejection, got success: %s", o.Text)
	}
	if !strings.HasPrefix(o.Text, "REJECT:") && !strings.HasPrefix(o.Text, "SYNC_PENDING") &&
		!strings.HasPrefix(o.Text, "ERROR:") {
		t.Fatalf("rejection text has no reason prefix: %s", o.Text)
	}
	for _, w := range want {
		if !strings.Contains(o.Text, w) {
			t.Fatalf("rejection reason %q missing %q", o.Text, w)
		}
	}
	return o.Text
}

// mcpSession is a line-protocol client driving one Server instance.
type mcpSession struct {
	t     *testing.T
	srv   *Server
	n     int
	audit string
}

func newSession(t *testing.T) *mcpSession {
	t.Helper()
	r := newFixtureRoots(t)
	ap := filepath.Join(r.Sys, "var", "log", "mcp-audit.jsonl")
	return &mcpSession{t: t, srv: New(r, ap), audit: ap}
}

func (h *mcpSession) roots() *root.Roots { return h.srv.Roots }

// raw feeds a whole blob of lines and returns the response lines.
func (h *mcpSession) raw(input string) []string {
	h.t.Helper()
	var out bytes.Buffer
	rc := h.srv.Serve(strings.NewReader(input), &out)
	if rc != 0 {
		h.t.Fatalf("Serve rc=%d, want 0", rc)
	}
	return nonEmptyLines(out.String())
}

func (h *mcpSession) req(method string, params any) resp {
	h.t.Helper()
	h.n++
	b, err := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": h.n, "method": method, "params": params})
	if err != nil {
		h.t.Fatalf("encode request: %v", err)
	}
	lines := h.raw(string(b) + "\n")
	if len(lines) != 1 {
		h.t.Fatalf("expected exactly 1 response line, got %d: %v", len(lines), lines)
	}
	return parseResp(h.t, lines[0])
}

func (h *mcpSession) init() {
	h.t.Helper()
	h.req("initialize", map[string]any{
		"protocolVersion": Proto20250326,
		"capabilities":    map[string]any{},
		"clientInfo":      map[string]any{"name": "gotest", "version": "9.9"},
	}).mustOK(h.t)
}

func (h *mcpSession) call(tool string, args map[string]any) resp {
	h.t.Helper()
	return h.req("tools/call", map[string]any{"name": tool, "arguments": args})
}

func (h *mcpSession) callTool(tool string, args map[string]any) toolOut {
	h.t.Helper()
	return h.call(tool, args).tool(h.t)
}

func nonEmptyLines(s string) []string {
	out := []string{}
	for _, l := range strings.Split(s, "\n") {
		if strings.TrimSpace(l) != "" {
			out = append(out, l)
		}
	}
	return out
}

// auditRecords reads the session's audit log (nil-safe when absent).
func (h *mcpSession) auditRecords() []AuditRecord {
	h.t.Helper()
	recs, err := ReadAudit(h.audit)
	if err != nil {
		h.t.Fatalf("read audit: %v", err)
	}
	return recs
}
