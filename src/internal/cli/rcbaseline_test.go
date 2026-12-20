package cli

import (
	"os"
	"path/filepath"
	"testing"

	"hub/internal/hubinit"
	"hub/internal/root"
)

// TestRcBaseline pins the exit-code contract for every command family
// entry point (audit 04 E-1: the rc table was never tested; the CLI iron
// rule forbids changing command names, argument semantics, or exit codes).
// Values were probed against the pre-refactor code (healthy fixture root).
// Any change here is a contract change and needs explicit justification.
func TestRcBaseline(t *testing.T) {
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
	dist := filepath.Join(r.Sys, "dist", "bin")
	if err := os.MkdirAll(dist, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dist, "hub"), []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		args []string
		want int
	}{
		// implemented single commands
		{[]string{"version"}, 0},
		{[]string{"help"}, 0},
		{[]string{"status"}, 0},
		{[]string{"doctor"}, 0},
		{[]string{"gc"}, 0},
		// bare families: NOT_IMPLEMENTED (STATE.md rc=3 family; the STATE
		// list is narrower than reality — cas/bundle/sync/self/machine/
		// conflict answer 3 as well, pinned here, doc fix tracked)
		{[]string{"--version"}, 3},
		{[]string{"mcp"}, 3},
		{[]string{"update"}, 3},
		{[]string{"session"}, 3},
		{[]string{"knowledge"}, 3},
		{[]string{"integration"}, 3},
		{[]string{"memory"}, 3},
		{[]string{"cas"}, 3},
		{[]string{"bundle"}, 3},
		{[]string{"sync"}, 3},
		{[]string{"self"}, 3},
		{[]string{"machine"}, 3},
		{[]string{"conflict"}, 3},
		// unknown subcommands under a valid root
		{[]string{"project", "bogus"}, 3},
		{[]string{"skills", "bogus"}, 3},
		{[]string{"path", "bogus"}, 3},
		{[]string{"backup", "bogus"}, 3},
		{[]string{"knowledge", "bogus"}, 3},
		{[]string{"integration", "bogus"}, 3},
		{[]string{"session", "bogus"}, 3},
		{[]string{"update", "bogus"}, 3},
		{[]string{"memory", "bogus"}, 3},
		{[]string{"cas", "bogus"}, 3},
		{[]string{"bundle", "bogus"}, 3},
		{[]string{"sync", "bogus"}, 3},
		{[]string{"self", "bogus"}, 3},
		{[]string{"machine", "bogus"}, 3},
		{[]string{"conflict", "bogus"}, 3},
		{[]string{"canary", "bogus"}, 1}, // canary default is usage-error, pinned as-is
		{[]string{"internal", "bogus"}, 3},
		// argument validation
		{[]string{"knowledge", "search", "q", "--limit", "abc"}, 1},
		{[]string{"search", "q", "--domain", "bogus"}, 1},
		{[]string{"export", "--help"}, 1},
	}
	for _, c := range cases {
		if got := Run(c.args); got != c.want {
			t.Errorf("Run(%v) = %d, want %d", c.args, got, c.want)
		}
	}

	// D7 documented behavior: with an unresolvable root, family commands
	// report the root error (rc=1) BEFORE subcommand validation (rc=3).
	t.Setenv("HUB_ROOT", filepath.Join(hubRoot, "nope"))
	// P3 D-07 validator unification: reindex shares validateDomain; bad
	// domain must keep rc=1 and the exact stderr contract.
	if got := Run([]string{"reindex", "--domain", "bogus"}); got != 1 {
		t.Errorf("reindex --domain bogus rc=%d want 1", got)
	}
	if got := Run([]string{"project", "bogus"}); got != 1 {
		t.Errorf("root-missing project bogus = %d, want 1 (root error precedes NOT_IMPLEMENTED)", got)
	}
}
