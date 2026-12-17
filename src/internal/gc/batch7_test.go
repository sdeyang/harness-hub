package gc

// Phase-2 batch-7 regression test (audit 06 M1): the sweep loop must honour
// the same mtime threshold as atomicio.Sweep — a temp file being written
// concurrently must not be deleted.

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"hub/internal/atomicio"
)

func TestSweepRespectsAgeThreshold(t *testing.T) {
	r := newRoots(t)
	// newRoots zeroes the threshold for the sweep fixtures; this test needs
	// the production threshold restored.
	atomicio.SweepMinAge = time.Hour
	tmpDir := filepath.Join(r.Sys, TmpRel)
	if err := os.MkdirAll(tmpDir, 0o700); err != nil {
		t.Fatal(err)
	}
	fresh := filepath.Join(tmpDir, ".tmp-in-flight")
	old := filepath.Join(tmpDir, ".tmp-crashed")
	for _, p := range []string{fresh, old} {
		if err := os.WriteFile(p, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	past := time.Now().Add(-3 * time.Hour)
	if err := os.Chtimes(old, past, past); err != nil {
		t.Fatal(err)
	}
	rep, err := Collect(r, true)
	if err != nil {
		t.Fatal(err)
	}
	if rep.Tmp.Swept != 1 {
		t.Fatalf("swept=%d want 1 (only the stale temp)", rep.Tmp.Swept)
	}
	if _, err := os.Stat(fresh); err != nil {
		t.Fatal("M1: gc swept a temp file younger than the sweep threshold")
	}
	_ = atomicio.SweepMinAge
}
