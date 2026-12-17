package gen

// Phase-2 batch-7 regression tests (audit 06 M4/M5): Activate accepted a
// non-existent target, and the atomic current-swap existed twice (gen vs
// update) with diverging temp-name conventions.

import (
	"os"
	"path/filepath"
	"testing"
)

func TestActivateTargetMustExist(t *testing.T) {
	l := newLayout(t)
	if err := l.Activate(filepath.Join(filepath.Dir(l.Current), "releases", "gen-absent")); err == nil {
		t.Fatal("M4: Activate pointed current at a target that does not exist")
	}
	if _, err := os.Readlink(l.Current); err == nil {
		t.Fatal("a rejected Activate must not create current")
	}
}

func TestAtomicSwitchSingleImplementation(t *testing.T) {
	dir := t.TempDir()
	current := filepath.Join(dir, "current")
	targetA := filepath.Join(dir, "a")
	targetB := filepath.Join(dir, "b")
	for _, d := range []string{targetA, targetB} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	// A stale temp from a crashed run must not block the swap.
	if err := os.Symlink(targetA, filepath.Join(dir, ".tmp-current-stale")); err != nil {
		t.Fatal(err)
	}
	if err := AtomicSwitch(current, targetA); err != nil {
		t.Fatal(err)
	}
	if err := AtomicSwitch(current, targetB); err != nil {
		t.Fatal(err)
	}
	link, err := os.Readlink(current)
	if err != nil {
		t.Fatal(err)
	}
	if link != targetB {
		t.Fatalf("current -> %q, want %q", link, targetB)
	}
	ents, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range ents {
		if e.Name() != "current" && e.Name() != "a" && e.Name() != "b" && e.Name() != ".tmp-current-stale" {
			t.Fatalf("swap left residue: %s", e.Name())
		}
	}
}
