package mcp

// SummarizeAudit streams. The audit log is append-only and NOTHING rotates it
// (gc sweeps hub/var/tmp only, never hub/var/log), so the old whole-file
// ReadAudit + full unmarshal made every `hub audit` O(total bytes) forever.
// These tests pin the streaming contract: ring order, the empty-array JSON
// shape, a line longer than bufio.Scanner's 64 KiB cap, and a bounded
// allocation that a regression back to ReadAudit would break.

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// writeAuditLog writes n JSONL audit records cycling over `tools`.
func writeAuditLog(t *testing.T, path string, n int, tools ...string) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	w := bufio.NewWriter(f)
	for i := 0; i < n; i++ {
		tool := tools[i%len(tools)]
		fmt.Fprintf(w, `{"ts":"2026-12-21T00:%02d:%02dZ","client":"c","proto":"2025-11-25","tool":%q,"args_sha256":"%064x","rc":0,"root":"/r"}`+"\n",
			i%60, i%60, tool, uint64(i))
	}
	if err := w.Flush(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
}

// TestSummarizeAuditRingOrder: Recent must be the last `limit` matches in file
// order, not the first, and not reversed.
func TestSummarizeAuditRingOrder(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "audit.jsonl")
	writeAuditLog(t, path, 10, "hub_write")
	sum, err := SummarizeAudit(path, "", 3)
	if err != nil {
		t.Fatal(err)
	}
	if sum.TotalLines != 10 || sum.Filtered != 10 {
		t.Fatalf("counts: total=%d filtered=%d", sum.TotalLines, sum.Filtered)
	}
	if len(sum.Recent) != 3 {
		t.Fatalf("Recent len = %d, want 3", len(sum.Recent))
	}
	// Records 1..10 carry minutes 00..09; the last 3 must be minutes 07,08,09
	// in file order.
	for i, rec := range sum.Recent {
		wantMin := fmt.Sprintf("00:%02d", 7+i)
		if !strings.Contains(rec.TS, wantMin) {
			t.Fatalf("Recent[%d].TS = %s, want minute %s (ring order broken)", i, rec.TS, wantMin)
		}
	}
}

// TestSummarizeAuditLimitZeroIsJSONArray pins the project's known trap: a nil
// slice marshals as null.
func TestSummarizeAuditLimitZeroIsJSONArray(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "audit.jsonl")
	writeAuditLog(t, path, 5, "hub_write")
	for _, limit := range []int{0, -1} {
		sum, err := SummarizeAudit(path, "", limit)
		if err != nil {
			t.Fatal(err)
		}
		b, err := json.Marshal(sum)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(b), `"recent":null`) {
			t.Fatalf("limit=%d marshals recent as null: %s", limit, string(b))
		}
		if len(sum.Recent) != 0 {
			t.Fatalf("limit=%d kept %d records", limit, len(sum.Recent))
		}
		if sum.TotalLines != 5 || sum.Filtered != 5 {
			t.Fatalf("limit=%d counts: total=%d filtered=%d", limit, sum.TotalLines, sum.Filtered)
		}
	}
}

// TestSummarizeAuditLineBeyondScannerCap: bufio.Scanner's default 64 KiB token
// cap would silently truncate/drop a long record. The streaming reader must
// have no such cap.
func TestSummarizeAuditLineBeyondScannerCap(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "audit.jsonl")
	big := strings.Repeat("x", 200*1024)
	line := fmt.Sprintf(`{"ts":"t","client":"c","proto":"p","tool":"hub_write","args_sha256":"a","rc":0,"root":%q}`, big)
	if err := os.WriteFile(path, []byte(line+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	sum, err := SummarizeAudit(path, "", 10)
	if err != nil {
		t.Fatalf("long line rejected: %v", err)
	}
	if sum.TotalLines != 1 {
		t.Fatalf("TotalLines = %d, want 1", sum.TotalLines)
	}
	if len(sum.Recent) != 1 || sum.Recent[0].Root != big {
		t.Fatal("long record content lost")
	}
}

// TestSummarizeAuditBoundedHeap is the regression gate, calibrated by
// measurement, not by guess. Over a 50k-line / 10.1 MB log:
//
//	whole-file path: live heap +32.9 MB, cumulative allocation 77.1 MB
//	streamed path:   live heap +3.9 MB,  cumulative allocation 31.6 MB
//
// Live heap is the metric that matters (the log has no rotation, so the whole
// record slice used to stay resident for every `hub audit`); TotalAlloc is the
// weaker signal because JSON unmarshalling dominates it. Budget 16 MB leaves a
// 4x margin on both sides of the measured split.
func TestSummarizeAuditBoundedHeap(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "audit.jsonl")
	writeAuditLog(t, path, 50000, "hub_write", "hub_shared_write", "hub_session_append")
	st, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if st.Size() < 6*1024*1024 {
		t.Skipf("fixture too small to separate the two paths: %d bytes", st.Size())
	}
	runtime.GC()
	runtime.GC()
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	sum, err := SummarizeAudit(path, "hub_write", 20)
	runtime.ReadMemStats(&after)
	if err != nil {
		t.Fatal(err)
	}
	if sum.TotalLines != 50000 {
		t.Fatalf("TotalLines = %d, want 50000", sum.TotalLines)
	}
	if len(sum.Recent) != 20 {
		t.Fatalf("Recent len = %d, want 20", len(sum.Recent))
	}
	grew := after.HeapAlloc - before.HeapAlloc
	const budget = 16 * 1024 * 1024
	if grew > budget {
		const mb = 1024 * 1024
		t.Fatalf("SummarizeAudit retained %d MB live heap for a %d MB log; streaming regressed (budget %d MB, streamed measured 3.9 MB, whole-file measured 32.9 MB)",
			grew/mb, st.Size()/mb, budget/mb)
	}
}

// TestSummarizeAuditUnparseableIsHardError preserves the old contract: a bad
// line yields (nil, "audit line unparseable"), not a partial summary.
func TestSummarizeAuditUnparseableIsHardError(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "audit.jsonl")
	body := `{"tool":"hub_write"}` + "\n" + "{ this is not json }\n"
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	sum, err := SummarizeAudit(path, "", 10)
	if err == nil {
		t.Fatal("unparseable line accepted")
	}
	if !strings.Contains(err.Error(), "audit line unparseable") {
		t.Fatalf("wording changed: %v", err)
	}
	if sum != nil {
		t.Fatal("must return nil summary on unparseable input")
	}
}

// TestSummarizeAuditEmptyLinesIgnored matches the historical splitNonEmpty
// behaviour: blank lines never count toward TotalLines.
func TestSummarizeAuditEmptyLinesIgnored(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "audit.jsonl")
	body := "\n\n" + `{"tool":"hub_write"}` + "\n\n" + `{"tool":"hub_read"}` + "\n"
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	sum, err := SummarizeAudit(path, "", 10)
	if err != nil {
		t.Fatal(err)
	}
	if sum.TotalLines != 2 {
		t.Fatalf("TotalLines = %d, want 2 (blank lines counted?)", sum.TotalLines)
	}
	if sum.ByTool["hub_write"] != 1 || sum.ByTool["hub_read"] != 1 {
		t.Fatalf("ByTool = %v", sum.ByTool)
	}
}
