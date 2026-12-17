// Package mcp implements the hub MCP server: a stdio, line-delimited
// JSON-RPC 2.0 server that exposes the shared-domain read/write surface to
// any MCP client (Hermes, OpenClaw, Claude, ...).
//
// Framing: exactly one JSON message per line, terminated by "\n". There is
// no Content-Length framing (that is LSP framing, not MCP stdio transport).
//
// This layer contains no business rules. Every write goes through the very
// same domain/pathsec/atomicio code path that `hub write` uses, so the CLI
// and the MCP surface can never drift apart. The MCP layer adds exactly
// three things on top: protocol handling, argument validation, and the
// write audit log.
//
// Security model: the stdio child-process boundary is the trust boundary
// (no network transport, no MCP-level auth). On top of it the server keeps
// a hard-coded reject matrix: shared-domain writes only, plus a protected
// instruction-file basename blacklist (defence in depth — the hub-side core
// gate is a separate control).
package mcp

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"hub/internal/root"
	"hub/internal/version"
)

// Protocol versions negotiated by initialize.
const (
	Proto20251125 = "2025-11-25"
	Proto20250618 = "2025-06-18"
	Proto20250326 = "2025-03-26"
	Proto20241105 = "2024-11-05"
)

// supportedProtos lists the negotiable protocol versions, newest first.
// 2025-06-18 and 2025-11-25 were added in P9: Hermes SDK requests
// 2025-11-25 and OpenClaw requests 2025-06-18; a -32602 on initialize
// closes the client connection (wiring smoke, 2026-12-13). The server
// keeps the P8 contract of rejecting clearly bogus versions (-32602).
var supportedProtos = []string{Proto20251125, Proto20250618, Proto20250326, Proto20241105}

// maxLineBytes caps one inbound message (8 MiB).
const maxLineBytes = 8 << 20

// JSON-RPC 2.0 error codes used by this server.
const (
	codeParseError     = -32700
	codeInvalidRequest = -32600
	codeMethodNotFound = -32601
	codeInvalidParams  = -32602
	codeInternalError  = -32603
)

// ClientInfo is the identity reported by the client in initialize; it is
// stamped into every audit record.
type ClientInfo struct {
	Name    string `json:"name"`
	Title   string `json:"title,omitempty"`
	Version string `json:"version,omitempty"`
}

// request is one inbound JSON-RPC message.
type request struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params"`
}

// rpcError is the JSON-RPC error object.
type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    any    `json:"data,omitempty"`
}

func (e *rpcError) Error() string { return e.Message }

// Server is one MCP server session bound to a HUB_ROOT.
type Server struct {
	Roots       *root.Roots
	AuditPath   string // "" disables the audit log
	MaxLine     int
	proto       string
	client      ClientInfo
	initialized bool
	tools       []Tool
	toolIndex   map[string]*Tool
}

// New builds a server for r. auditPath is where write calls are logged
// (machine-local, gitignored; "" disables auditing).
func New(r *root.Roots, auditPath string) *Server {
	s := &Server{Roots: r, AuditPath: auditPath, MaxLine: maxLineBytes}
	s.tools = toolList()
	s.toolIndex = make(map[string]*Tool, len(s.tools))
	for i := range s.tools {
		s.toolIndex[s.tools[i].Name] = &s.tools[i]
	}
	return s
}

// Protocol returns the negotiated protocol version ("" before initialize).
func (s *Server) Protocol() string { return s.proto }

// Client returns the clientInfo captured at initialize.
func (s *Server) Client() ClientInfo { return s.client }

// Serve processes messages until in reports EOF. It returns the process exit
// code: 0 on clean EOF/read end, 1 on a hard stdin read error.
func (s *Server) Serve(in io.Reader, out io.Writer) int {
	br := bufio.NewReaderSize(in, 1<<20)
	bw := bufio.NewWriter(out)
	for {
		line, tooLong, err := readLine(br, s.MaxLine)
		if tooLong {
			writeResponse(bw, nil, nil, &rpcError{
				Code:    codeParseError,
				Message: fmt.Sprintf("message exceeds the %d byte line limit", s.MaxLine),
			})
			bw.Flush()
			if err == io.EOF {
				return 0
			}
			continue
		}
		if strings.TrimSpace(line) != "" {
			s.handleLine(bw, line)
			bw.Flush()
		}
		if err == io.EOF {
			return 0
		}
		if err != nil {
			fmt.Fprintf(os.Stderr, "hub mcp serve: stdin read error: %v\n", err)
			return 1
		}
	}
}

// ServeStdio runs the server on os.Stdin/os.Stdout.
//
// The stdin reader runs in its own goroutine and feeds a channel, so the main
// loop can select on shutdown: on SIGTERM/SIGINT it flushes buffered output
// and returns 0 (closing a blocked fd from another goroutine is not
// guaranteed to wake a read on Linux, so the channel is the reliable design).
func ServeStdio(r *root.Roots, auditPath string) int {
	srv := New(r, auditPath)
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer stop()

	type inbound struct {
		text     string
		oversize bool
	}
	lines := make(chan inbound, 64)
	go func() {
		br := bufio.NewReaderSize(os.Stdin, 1<<20)
		for {
			l, tooLong, err := readLine(br, srv.MaxLine)
			if tooLong {
				lines <- inbound{oversize: true}
			} else if l != "" {
				lines <- inbound{text: l}
			}
			if err != nil {
				close(lines)
				return
			}
		}
	}()

	bw := bufio.NewWriter(os.Stdout)
	for {
		select {
		case <-ctx.Done():
			fmt.Fprintln(os.Stderr, "hub mcp serve: signal received, exiting cleanly")
			bw.Flush()
			return 0
		case in, more := <-lines:
			if !more {
				bw.Flush()
				return 0
			}
			if in.oversize {
				writeResponse(bw, nil, nil, &rpcError{
					Code:    codeParseError,
					Message: fmt.Sprintf("message exceeds the %d byte line limit", srv.MaxLine),
				})
				bw.Flush()
				continue
			}
			srv.handleLine(bw, in.text)
			bw.Flush()
		}
	}
}

// readLine reads one newline-delimited message. It reports tooLong when the
// line exceeds max; in that case the remainder of the line is drained so the
// stream keeps its framing and the session survives.
func readLine(br *bufio.Reader, max int) (string, bool, error) {
	var sb strings.Builder
	for {
		chunk, err := br.ReadSlice('\n')
		if sb.Len()+len(chunk) > max {
			// The line is oversized. ReadSlice never spans two newlines, so
			// if this chunk carries the terminator the whole line is already
			// consumed; otherwise drain until it arrives.
			if bytes.IndexByte(chunk, '\n') >= 0 {
				return "", true, nil
			}
			for {
				drain, derr := br.ReadSlice('\n')
				if bytes.IndexByte(drain, '\n') >= 0 {
					return "", true, nil
				}
				if derr == bufio.ErrBufferFull {
					continue
				}
				return "", true, derr
			}
		}
		sb.Write(chunk)
		switch err {
		case nil:
			return strings.TrimSuffix(sb.String(), "\n"), false, nil
		case bufio.ErrBufferFull:
			continue
		case io.EOF:
			s := strings.TrimSuffix(sb.String(), "\n")
			if s == "" {
				return "", false, io.EOF
			}
			return s, false, io.EOF
		default:
			return sb.String(), false, err
		}
	}
}

// handleLine parses and dispatches one line, writing the response (if the
// message was a request) to bw.
func (s *Server) handleLine(bw *bufio.Writer, line string) {
	var req request
	if err := json.Unmarshal([]byte(line), &req); err != nil {
		writeResponse(bw, nil, nil, &rpcError{Code: codeParseError, Message: "parse error: " + err.Error()})
		return
	}
	if req.JSONRPC != "2.0" || req.Method == "" {
		writeResponse(bw, req.ID, nil, &rpcError{
			Code:    codeInvalidRequest,
			Message: `invalid request: "jsonrpc":"2.0" and "method" are required`,
		})
		return
	}
	notification := len(req.ID) == 0 || string(req.ID) == "null"
	res, rpcErr := s.dispatch(&req)
	if notification {
		if rpcErr != nil {
			// Notifications never get a response; log to stderr only.
			fmt.Fprintf(os.Stderr, "hub mcp serve: notification %s ignored: %s\n", req.Method, rpcErr.Message)
		}
		return
	}
	writeResponse(bw, req.ID, res, rpcErr)
}

// dispatch routes one request to its handler.
func (s *Server) dispatch(req *request) (any, *rpcError) {
	switch req.Method {
	case "initialize":
		return s.onInitialize(req.Params)
	case "notifications/initialized":
		if !s.initialized {
			return nil, &rpcError{Code: codeInvalidRequest, Message: "server not initialized"}
		}
		return nil, nil
	case "ping":
		return map[string]any{}, nil
	case "tools/list":
		if !s.initialized {
			return nil, &rpcError{Code: codeInvalidRequest, Message: "server not initialized: call initialize first"}
		}
		return s.onToolsList()
	case "tools/call":
		if !s.initialized {
			return nil, &rpcError{Code: codeInvalidRequest, Message: "server not initialized: call initialize first"}
		}
		return s.onToolsCall(req.Params)
	default:
		return nil, &rpcError{Code: codeMethodNotFound, Message: "method not found: " + req.Method}
	}
}

func (s *Server) onInitialize(params json.RawMessage) (any, *rpcError) {
	var p struct {
		ProtocolVersion string         `json:"protocolVersion"`
		Capabilities    map[string]any `json:"capabilities"`
		ClientInfo      ClientInfo     `json:"clientInfo"`
	}
	if len(params) > 0 {
		if err := json.Unmarshal(params, &p); err != nil {
			return nil, &rpcError{Code: codeInvalidParams, Message: "initialize params invalid: " + err.Error()}
		}
	}
	if p.ProtocolVersion == "" {
		return nil, &rpcError{Code: codeInvalidParams, Message: "initialize requires protocolVersion"}
	}
	ok := false
	for _, v := range supportedProtos {
		if v == p.ProtocolVersion {
			ok = true
			break
		}
	}
	if !ok {
		return nil, &rpcError{
			Code:    codeInvalidParams,
			Message: fmt.Sprintf("unsupported protocolVersion %q (supported: %s)", p.ProtocolVersion, strings.Join(supportedProtos, ", ")),
		}
	}
	s.proto = p.ProtocolVersion
	s.client = p.ClientInfo
	s.initialized = true
	return map[string]any{
		"protocolVersion": s.proto,
		"capabilities":    map[string]any{"tools": map[string]any{"listChanged": false}},
		"serverInfo":      map[string]any{"name": "hub", "title": "harness-hub manager", "version": version.Version},
		"instructions": "hub exposes the shared-domain read/write surface. Writes are accepted only under shared/ " +
			"(hub-domain writes, activation and rollback stay in the CLI). Every write call is audited to " +
			"hub/var/log/mcp-audit.jsonl on this machine.",
	}, nil
}

func (s *Server) onToolsList() (any, *rpcError) {
	out := make([]map[string]any, 0, len(s.tools))
	for _, t := range s.tools {
		out = append(out, map[string]any{
			"name":        t.Name,
			"description": t.Description,
			"inputSchema": t.Schema(),
		})
	}
	return map[string]any{"tools": out}, nil
}

func (s *Server) onToolsCall(params json.RawMessage) (any, *rpcError) {
	var p struct {
		Name      string         `json:"name"`
		Arguments map[string]any `json:"arguments"`
	}
	if len(params) == 0 {
		return nil, &rpcError{Code: codeInvalidParams, Message: "tools/call requires params"}
	}
	if err := json.Unmarshal(params, &p); err != nil {
		return nil, &rpcError{Code: codeInvalidParams, Message: "tools/call params invalid: " + err.Error()}
	}
	if p.Name == "" {
		return nil, &rpcError{Code: codeInvalidParams, Message: "tools/call requires name"}
	}
	tool := s.toolIndex[p.Name]
	if tool == nil {
		return nil, &rpcError{Code: codeInvalidParams, Message: "unknown tool: " + p.Name}
	}
	args, verr := validateArgs(*tool, p.Arguments)
	if verr != nil {
		return nil, verr
	}
	res := tool.Handler(s, args)
	if tool.Audited {
		if aerr := s.writeAudit(tool.Name, p.Arguments, res); aerr != nil {
			fmt.Fprintf(os.Stderr, "hub mcp serve: audit write failed: %v\n", aerr)
			// Keep the non-blocking design (an audit gap must not roll back
			// a successful data write), but make the gap VISIBLE to the
			// client: the initialize instructions promise "Every write call
			// is audited" (audit 05 D-1).
			res.Text += fmt.Sprintf("\nWARNING: audit write failed: %v", aerr)
		}
	}
	return map[string]any{
		"content": []any{map[string]any{"type": "text", "text": res.Text}},
		"isError": res.IsError,
	}, nil
}

// writeResponse emits one JSON-RPC response line.
func writeResponse(bw *bufio.Writer, id json.RawMessage, result any, rpcErr *rpcError) {
	resp := map[string]any{"jsonrpc": "2.0"}
	if len(id) > 0 {
		resp["id"] = json.RawMessage(id)
	} else {
		resp["id"] = nil
	}
	if rpcErr != nil {
		resp["error"] = rpcErr
	} else {
		resp["result"] = result
	}
	b, err := json.Marshal(resp)
	if err != nil {
		fmt.Fprintf(os.Stderr, "hub mcp serve: cannot encode response: %v\n", err)
		return
	}
	bw.Write(b)
	bw.WriteByte('\n')
}
