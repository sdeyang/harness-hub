package cli

import (
	"os"
	"path/filepath"
	"testing"

	"hub/internal/hubinit"
	"hub/internal/root"
)

// TestFlagEdgeRc pins the approved parser tightening (audit 04 D1/D2,
// user-approved 2026-12-18): unknown flags in the update/self family fail
// with rc=1 instead of being silently dropped, and a dangling value flag
// fails with rc=1 instead of being treated as a query word.
func TestFlagEdgeRc(t *testing.T) {
	hubRoot := t.TempDir()
	if err := os.MkdirAll(filepath.Join(hubRoot, "hub"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", t.TempDir())
	t.Setenv("HUB_ROOT", hubRoot)
	r, err := root.ResolveRoot("")
	if err != nil {
		t.Fatal(err)
	}
	if err := hubinit.Run(r, os.Stdout, false); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		args []string
		want int
		why  string
	}{
		// D1: the exact reproductions from the audit
		{[]string{"update", "status", "--jsonx"}, 1, "typo'd --json must not silently print human output at rc=0"},
		{[]string{"update", "apply", "superpowers", "--dryrun"}, 1, "typo'd --dry-run must NOT enter the real 15-step activation path"},
		{[]string{"self", "update", "--offlin"}, 1, "typo'd flag in self family"},
		{[]string{"integration", "deactivate", "--jsonn"}, 1, "typo'd flag in integration deactivate"},
		// D2: dangling value flags
		{[]string{"search", "--limit"}, 1, "dangling --limit must not become the query word"},
		{[]string{"knowledge", "search", "q", "--domain"}, 1, "dangling --domain must fail"},
		{[]string{"audit", "--tool"}, 1, "dangling --tool must fail"},
		{[]string{"export", "--out"}, 1, "dangling --out must fail"},
		// unchanged accepts
		{[]string{"update", "status", "--json"}, 0, "known flag unaffected"},
	}
	for _, c := range cases {
		if got := Run(c.args); got != c.want {
			t.Errorf("Run(%v) = %d, want %d (%s)", c.args, got, c.want, c.why)
		}
	}
}

// TestParseLimitForms pins the exact historical error text for both flag
// forms (the flagscan migration must not reword user-visible diagnostics).
func TestParseLimitForms(t *testing.T) {
	if n, err := parseLimit(flagVal{Val: "5", Raw: "5"}); err != nil || n != 5 {
		t.Fatalf("valid limit: %d %v", n, err)
	}
	_, err := parseLimit(flagVal{Val: "x", Raw: "x"})
	if err == nil || err.Error() != `invalid --limit "x"` {
		t.Fatalf("space form text changed: %v", err)
	}
	_, err = parseLimit(flagVal{Val: "x", Raw: "--limit=x"})
	if err == nil || err.Error() != `invalid --limit "--limit=x"` {
		t.Fatalf("= form text changed: %v", err)
	}
}

func TestFlagscanBasics(t *testing.T) {
	vals, bools, pos, unknown, dangling := flagscan(
		[]string{"q1", "--json", "--limit", "7", "--domain=docs", "--zzz", "--mode"},
		map[string]bool{"json": false, "limit": true, "domain": true, "mode": true})
	if !bools["json"] || vals["limit"].Val != "7" || vals["domain"].Val != "docs" {
		t.Fatalf("scan: %+v %+v", bools, vals)
	}
	if len(pos) != 1 || pos[0] != "q1" {
		t.Fatalf("pos=%v", pos)
	}
	if len(unknown) != 1 || unknown[0] != "--zzz" {
		t.Fatalf("unknown=%v", unknown)
	}
	if len(dangling) != 1 || dangling[0] != "--mode" {
		t.Fatalf("dangling=%v", dangling)
	}
}
