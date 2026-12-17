package update

// Phase-2 batch-7 regression tests (audit 01 H-1..H-4): Rollback ignored
// --to, claimed success while skipping the switch, returned nil on a
// symlink/rename failure with zeroed fields, and hardcoded HOME in smoke.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"hub/internal/root"
)

func seedRollbackScene(t *testing.T, activated []string, current string) *root.Roots {
	t.Helper()
	r, _ := fixtureRoot(t)
	for _, g := range activated {
		if err := os.MkdirAll(filepath.Join(StagingRoot(r), g), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Join(ReleasesRoot(r), g), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for i, g := range activated {
		if err := AppendHistory(r, HistoryEntry{
			TimestampUTC: "2026-12-0" + string(rune('1'+i)) + "T00:00:00Z",
			Operation:    "apply", ComponentID: "superpowers",
			Generation: g, Result: "ACTIVATED",
		}); err != nil {
			t.Fatal(err)
		}
	}
	if current != "" {
		if err := os.Symlink(filepath.Join(ReleasesRoot(r), current), CurrentPath(r)); err != nil {
			t.Fatal(err)
		}
	}
	return r
}

func TestRollbackHonorsToGeneration(t *testing.T) {
	r := seedRollbackScene(t, []string{"gen-one", "gen-two", "gen-three"}, "gen-three")
	res, err := Rollback(r, RollbackOptions{ToGeneration: "gen-one"})
	if err != nil {
		t.Fatal(err)
	}
	link, err := os.Readlink(CurrentPath(r))
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Base(link) != "gen-one" {
		t.Fatalf("H-1: --to gen-one ignored, current now points at %q (the code picked prev from history)", link)
	}
	if strings.Contains(res.Detail, "refused") {
		t.Fatalf("a valid --to target must not be refused: %s", res.Detail)
	}
	if res.PreviousGeneration != "gen-one" {
		t.Fatalf("PreviousGeneration = %q, want gen-one", res.PreviousGeneration)
	}
}

func TestRollbackUnknownToIsFailure(t *testing.T) {
	r := seedRollbackScene(t, []string{"gen-one", "gen-two", "gen-three"}, "gen-three")
	res, err := Rollback(r, RollbackOptions{ToGeneration: "gen-nine"})
	if err == nil && res.Success {
		t.Fatalf("H-1: unknown --to target reported success (silent fallback): %s", res.Detail)
	}
	link, _ := os.Readlink(CurrentPath(r))
	if filepath.Base(link) != "gen-three" {
		t.Fatalf("a rejected --to must leave current untouched, now %q", link)
	}
}

func TestRollbackNoPreviousIsFailure(t *testing.T) {
	r := seedRollbackScene(t, []string{"gen-one"}, "gen-one")
	res, err := Rollback(r, RollbackOptions{})
	if err != nil {
		return // an explicit error is also an honest answer
	}
	if res.Success {
		t.Fatalf("H-2: current exists, no previous activated generation — the switch was skipped yet Success=true: %s", res.Detail)
	}
	if strings.Contains(res.Detail, "rollback complete") {
		t.Fatalf("H-2: Detail claims a complete rollback although no switch happened: %s", res.Detail)
	}
	if !strings.Contains(res.Detail, "previous") {
		t.Fatalf("H-2: Detail must name the cause (no previous activated generation): %s", res.Detail)
	}
}

func TestRollbackPrevStagingMissingIsFailure(t *testing.T) {
	r := seedRollbackScene(t, []string{"gen-one", "gen-two"}, "gen-two")
	for _, d := range []string{StagingRoot(r), ReleasesRoot(r)} {
		if err := os.RemoveAll(filepath.Join(d, "gen-one")); err != nil {
			t.Fatal(err)
		}
	}
	res, err := Rollback(r, RollbackOptions{})
	if err != nil {
		return
	}
	if res.Success {
		t.Fatalf("H-2: target staging dir missing, switch skipped, yet Success=true: %s", res.Detail)
	}
	if strings.Contains(res.Detail, "rollback complete") {
		t.Fatalf("H-2: Detail claims a complete rollback although no switch happened: %s", res.Detail)
	}
	if !strings.Contains(res.Detail, "staging") {
		t.Fatalf("H-2: Detail must name the cause (target staging dir missing): %s", res.Detail)
	}
}

func TestRollbackSymlinkFailureReturnsError(t *testing.T) {
	r := seedRollbackScene(t, []string{"gen-one", "gen-two"}, "gen-two")
	integrations := filepath.Dir(CurrentPath(r))
	if err := os.Chmod(integrations, 0o555); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(integrations, 0o755)
	_, err := Rollback(r, RollbackOptions{})
	if err == nil {
		t.Fatal("H-3: symlink creation failed (read-only dir) yet the call returned nil — zeroed fields lied about user data and smoke, history unrecorded")
	}
	if !strings.Contains(err.Error(), "rollback") {
		t.Fatalf("error must name the rollback failure: %v", err)
	}
}

func TestSmokeEnvUsesRealHome(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	env := smokeEnv()
	var got string
	for _, kv := range env {
		if strings.HasPrefix(kv, "HOME=") {
			got = kv
		}
	}
	if got != "HOME="+home {
		t.Fatalf("H-4: smoke test env pins HOME=%q (hardcoded /home/user distorts the activation gate off this machine)", got)
	}
}
