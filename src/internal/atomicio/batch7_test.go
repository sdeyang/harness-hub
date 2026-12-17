package atomicio

// Phase-2 batch-7 regression tests (audit 06 M1): Sweep had no mtime
// threshold, so a temp file being written concurrently by another Write was
// deleted mid-flight, hard-failing that write.

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestSweepAgeThreshold(t *testing.T) {
	dir := t.TempDir()
	if SweepMinAge < time.Minute {
		t.Fatalf("production default must be a real threshold, got %v", SweepMinAge)
	}
	fresh := filepath.Join(dir, ".tmp-being-written")
	old := filepath.Join(dir, ".tmp-crashed-run")
	for _, p := range []string{fresh, old} {
		if err := os.WriteFile(p, []byte("data"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	past := time.Now().Add(-2 * time.Hour)
	if err := os.Chtimes(old, past, past); err != nil {
		t.Fatal(err)
	}
	n, err := Sweep(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(fresh); err != nil {
		t.Fatal("M1: a temp file created moments ago (a concurrent Write in flight) was swept")
	}
	if _, err := os.Stat(old); !os.IsNotExist(err) {
		t.Fatal("a stale temp beyond the threshold must be swept")
	}
	if n != 1 {
		t.Fatalf("swept = %d, want 1", n)
	}
}
