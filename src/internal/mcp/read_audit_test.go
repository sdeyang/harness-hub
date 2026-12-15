package mcp

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// F4: the shared-content read surface (hub_knowledge_search, hub_cas_get)
// appends audit records to the same jsonl with the same field shape as
// writes. Read rows are distinguished from write rows by the tool name and
// never store the query text, snippets, or blob content.

// seedKnowledge writes one doc through the audited write surface and
// rebuilds the derived index so a search has something to match.
func seedKnowledge(t *testing.T, h *mcpSession) {
	t.Helper()
	h.callTool("hub_shared_write", map[string]any{
		"kind": "global-knowledge", "path": "shared/knowledge/f4read.md",
		"content": "polyform read-audit probe: gateway retry budgets",
	}).mustAccept(t)
	h.callTool("hub_knowledge_index", map[string]any{"rebuild": true}).mustAccept(t)
}

// TestReadSearchAudited: one search appends exactly one metadata row.
func TestReadSearchAudited(t *testing.T) {
	h := newSession(t)
	h.init()
	seedKnowledge(t, h)
	nWrite := len(h.auditRecords())
	out := h.callTool("hub_knowledge_search", map[string]any{"query": "polyform", "domain": "knowledge"}).mustAccept(t)
	recs := h.auditRecords()
	if len(recs) != nWrite+1 {
		t.Fatalf("search must append exactly one audit record: %d -> %d", nWrite, len(recs))
	}
	rec := recs[len(recs)-1]
	if rec.Tool != "hub_knowledge_search" {
		t.Fatalf("tool = %q, want hub_knowledge_search (read rows distinguished by tool name)", rec.Tool)
	}
	if rec.RC != 0 {
		t.Fatalf("rc = %d, want 0", rec.RC)
	}
	if len(rec.ArgsSHA) != 64 || strings.Trim(rec.ArgsSHA, "0123456789abcdef") != "" {
		t.Fatalf("args_sha256 = %q, want 64 hex chars", rec.ArgsSHA)
	}
	if rec.Result["domain"] != "knowledge" {
		t.Fatalf("result metadata domain = %v, want knowledge", rec.Result["domain"])
	}
	cnt, _ := rec.Result["count"].(float64)
	want, _ := out["count"].(float64)
	if int(cnt) != int(want) {
		t.Fatalf("result metadata count = %v, tool returned %v", rec.Result["count"], out["count"])
	}
}

// TestReadAuditNoQueryPlaintext: the query travels as args_sha256 only.
func TestReadAuditNoQueryPlaintext(t *testing.T) {
	h := newSession(t)
	h.init()
	seedKnowledge(t, h)
	query := "ZZTOP-SECRET-QUERY-77c1f2"
	h.callTool("hub_knowledge_search", map[string]any{"query": query}).mustAccept(t)
	b, err := os.ReadFile(h.audit)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), query) {
		t.Fatalf("audit log must store args_sha256, never the query plaintext")
	}
}

// TestReadRowsDistinguishableFromWrite: same file, rows separated by tool.
func TestReadRowsDistinguishableFromWrite(t *testing.T) {
	h := newSession(t)
	h.init()
	seedKnowledge(t, h)
	h.callTool("hub_knowledge_search", map[string]any{"query": "polyform"}).mustAccept(t)
	w, r := 0, 0
	for _, rec := range h.auditRecords() {
		switch rec.Tool {
		case "hub_shared_write":
			w++
		case "hub_knowledge_search":
			r++
		}
	}
	if w != 1 || r != 1 {
		t.Fatalf("write rows=%d read rows=%d, want 1/1", w, r)
	}
}

// TestCasGetAudited: metadata (sha/size) is recorded, blob content is not.
func TestCasGetAudited(t *testing.T) {
	h := newSession(t)
	h.init()
	secret := "CAS-BODY-SECRET-4b7e"
	put := h.callTool("hub_cas_put", map[string]any{"content": secret, "name": "f4read-ref"}).mustAccept(t)
	sha, _ := put["sha256"].(string)
	h.callTool("hub_cas_get", map[string]any{"sha": sha}).mustAccept(t)
	recs := h.auditRecords()
	last := recs[len(recs)-1]
	if last.Tool != "hub_cas_get" {
		t.Fatalf("tool = %q, want hub_cas_get", last.Tool)
	}
	if last.Result["sha256"] != sha {
		t.Fatalf("result sha = %v, want %s", last.Result["sha256"], sha)
	}
	b, err := os.ReadFile(h.audit)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), secret) {
		t.Fatalf("audit log must not store blob content")
	}
}

// TestRejectedReadsAuditedWithRC1: a refused read is recorded, not silence.
func TestRejectedReadsAuditedWithRC1(t *testing.T) {
	h := newSession(t)
	h.init()
	h.callTool("hub_cas_get", map[string]any{}).mustReject(t)
	recs := h.auditRecords()
	if len(recs) != 1 || recs[0].Tool != "hub_cas_get" || recs[0].RC != 1 {
		t.Fatalf("rejected read must be audited with rc=1: %+v", recs)
	}
}

// TestSummarizeAudit: counts, tool filter, limit, missing-file contract.
func TestSummarizeAudit(t *testing.T) {
	h := newSession(t)
	h.init()
	seedKnowledge(t, h)
	h.callTool("hub_knowledge_search", map[string]any{"query": "polyform"}).mustAccept(t)
	h.callTool("hub_shared_write", map[string]any{
		"kind": "global-knowledge", "path": "shared/knowledge/f4w2.md", "content": "second write",
	}).mustAccept(t)

	sum, err := SummarizeAudit(h.audit, "", 10)
	if err != nil {
		t.Fatal(err)
	}
	if !sum.Exists || sum.TotalLines != 3 || sum.Filtered != 3 || len(sum.Recent) != 3 {
		t.Fatalf("summary = %+v, want exists, total=3, filtered=3, recent=3", sum)
	}
	if sum.ByTool["hub_shared_write"] != 2 || sum.ByTool["hub_knowledge_search"] != 1 {
		t.Fatalf("by_tool = %v", sum.ByTool)
	}

	sum, err = SummarizeAudit(h.audit, "hub_knowledge_search", 10)
	if err != nil {
		t.Fatal(err)
	}
	if sum.Filtered != 1 || len(sum.Recent) != 1 || sum.Recent[0].Tool != "hub_knowledge_search" {
		t.Fatalf("tool filter = %+v", sum)
	}
	if sum.TotalLines != 3 {
		t.Fatalf("total_lines must stay file-wide: %+v", sum)
	}

	sum, err = SummarizeAudit(h.audit, "", 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(sum.Recent) != 1 || sum.Recent[0].Tool != "hub_shared_write" {
		t.Fatalf("limit=1 must keep the newest row: %+v", sum)
	}

	missing := filepath.Join(t.TempDir(), "absent.jsonl")
	sum, err = SummarizeAudit(missing, "", 10)
	if err != nil {
		t.Fatal(err)
	}
	if sum.Exists || sum.TotalLines != 0 || sum.Filtered != 0 || len(sum.Recent) != 0 || len(sum.ByTool) != 0 {
		t.Fatalf("missing file must yield an empty summary: %+v", sum)
	}
}
