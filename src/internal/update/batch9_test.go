package update

// Phase-3 3B batch9 (D-15): WriteGenerationLock/AppendHistory hand-rolled
// tmp+rename with FIXED temp names (concurrent writers collide; no fsync).
// They now delegate to atomicio. Behavior lock: file bytes, trailing newline,
// modes, and JSON semantics must stay byte-exact.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestGenerationLockBytesAndMode(t *testing.T) {
	dir := t.TempDir()
	gl := &GenerationLock{
		Generation: "g1", CreatedUTC: "2026-12-18T00:00:00Z", Activation: "staged",
		Component: LockComponent{ID: "demo", Commit: "abc"},
		Tests:     []LockTest{{Name: "worktree-clean", Result: "PASS"}},
	}
	if err := WriteGenerationLock(dir, gl); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, "generation.lock.json")
	raw, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	if raw[len(raw)-1] != '\n' {
		t.Fatal("trailing newline lost")
	}
	var back GenerationLock
	if err := json.Unmarshal(raw, &back); err != nil || back.Generation != "g1" {
		t.Fatalf("roundtrip: %v %+v", err, back)
	}
	if fi, _ := os.Stat(p); fi.Mode().Perm() != 0o644 {
		t.Fatalf("mode=%v want 0644", fi.Mode().Perm())
	}
	// no fixed-name temp left behind
	if _, err := os.Stat(filepath.Join(dir, ".generation.lock.json.tmp")); !os.IsNotExist(err) {
		t.Fatal("legacy fixed temp name still in use")
	}
}

func TestAppendHistoryBytesModeAndAppend(t *testing.T) {
	r, _ := fixtureRoot(t)
	for i, op := range []string{"stage", "apply"} {
		if err := AppendHistory(r, HistoryEntry{TimestampUTC: "t", Operation: op, Result: "OK"}); err != nil {
			t.Fatal(err)
		}
		_ = i
	}
	p := HistoryPath(r)
	raw, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	if raw[len(raw)-1] != '\n' {
		t.Fatal("trailing newline lost")
	}
	if fi, _ := os.Stat(p); fi.Mode().Perm() != 0o600 {
		t.Fatalf("mode=%v want 0600", fi.Mode().Perm())
	}
	if _, err := os.Stat(p + ".tmp"); !os.IsNotExist(err) {
		t.Fatal("legacy fixed temp name still in use")
	}
	entries, err := ReadHistory(r)
	if err != nil || len(entries) != 2 || entries[1].Operation != "apply" {
		t.Fatalf("history: %v %+v", err, entries)
	}
}
