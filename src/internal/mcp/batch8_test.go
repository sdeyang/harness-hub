package mcp

// Phase-2 batch-8 (item 19): the stdio stream round-trip and concurrent
// tool dispatch had no direct tests (the harness drives one request per
// Serve call).

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func TestServeStreamRoundTrip(t *testing.T) {
	h := newSession(t)
	var reqs []string
	reqs = append(reqs,
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-03-26","clientInfo":{"name":"probe","version":"0"}}}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"hub_knowledge_search","arguments":{"query":"nothing indexed yet"}}}`,
		`{"jsonrpc":"2.0","id":4,"method":"ping"}`,
	)
	lines := h.raw(strings.Join(reqs, "\n") + "\n")
	// notifications produce no response line: expect exactly 4.
	if len(lines) != 4 {
		t.Fatalf("response lines=%d want 4: %v", len(lines), lines)
	}
	r1 := parseResp(t, lines[0]).mustOK(t)
	if _, ok := r1["protocolVersion"]; !ok {
		t.Fatalf("initialize response lacks protocolVersion: %v", r1)
	}
	r2 := parseResp(t, lines[1]).mustOK(t)
	tools, ok := r2["tools"].([]any)
	if !ok || len(tools) != 22 {
		t.Fatalf("tools/list count=%v want 22", len(tools))
	}
	if parseResp(t, lines[2]).Err != nil {
		t.Fatalf("tools/call failed: %v", parseResp(t, lines[2]).Err)
	}
	parseResp(t, lines[3]).mustOK(t)
}

func TestConcurrentToolDispatch(t *testing.T) {
	h := newSession(t)
	h.init()
	srv := h.srv
	if err := os.MkdirAll(filepath.Dir(h.audit), 0o755); err != nil {
		t.Fatal(err)
	}
	// index first: search requires the FTS5 db
	if res := srv.toolIndex["hub_knowledge_index"].Handler(srv, map[string]any{}); res.IsError {
		t.Fatalf("index: %s", res.Text)
	}
	search := srv.toolIndex["hub_knowledge_search"]
	write := srv.toolIndex["hub_shared_write"]
	if search == nil || write == nil {
		t.Fatal("expected both tools registered")
	}
	var wg sync.WaitGroup
	errs := make([]string, 8)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			// onToolsCall is the real dispatch path (validation + handler +
			// audit append); drive it concurrently to exercise shared state
			// and the O_APPEND audit log under -race.
			var params json.RawMessage
			if i%2 == 0 {
				params = json.RawMessage(fmt.Sprintf(`{"name":"hub_knowledge_search","arguments":{"query":"q%d"}}`, i))
			} else {
				params = json.RawMessage(fmt.Sprintf(`{"name":"hub_shared_write","arguments":{"kind":"global-knowledge","path":"shared/knowledge/conc-%d.md","content":"# concurrent %d\n"}}`, i, i))
			}
			res, rpcErr := srv.onToolsCall(params)
			if rpcErr != nil {
				errs[i] = fmt.Sprintf("worker %d: rpc %v", i, rpcErr)
				return
			}
			if m, ok := res.(map[string]any); ok && m["isError"] == true {
				errs[i] = fmt.Sprintf("worker %d: %v", i, res)
			}
		}(i)
	}
	wg.Wait()
	for _, e := range errs {
		if e != "" {
			t.Fatal(e)
		}
	}
	// audit log must contain one row per audited call (4 writes)
	f, err := os.ReadFile(h.audit)
	if err != nil {
		t.Fatal(err)
	}
	n := strings.Count(string(f), "\n")
	if n < 4 {
		t.Fatalf("audit rows=%d want >=4 (concurrent appends lost?)", n)
	}
	var probe map[string]any
	if err := json.Unmarshal([]byte(strings.SplitN(strings.TrimSpace(string(f)), "\n", 2)[0]), &probe); err != nil {
		t.Fatalf("audit row not JSON: %v", err)
	}
}
