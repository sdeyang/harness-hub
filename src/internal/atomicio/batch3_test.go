package atomicio

// Phase-2 batch-3: Options.Mode lets read-only artifacts (CAS blobs, sealed
// session shards, cas-get outputs) keep their 0444 semantics through the
// atomic pipeline instead of hand-rolled tmp+rename.

import (
	"os"
	"path/filepath"
	"testing"
)

func TestWriteModeOption(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "blob")
	if err := Write(target, []byte("payload"), Options{Mode: 0o444}); err != nil {
		t.Fatalf("write with Mode: %v", err)
	}
	fi, err := os.Stat(target)
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode().Perm() != 0o444 {
		t.Fatalf("perm = %o, want 444", fi.Mode().Perm())
	}
}

func TestWriteDefaultModeUnchanged(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "state.json")
	if err := Write(target, []byte("{}"), Options{}); err != nil {
		t.Fatal(err)
	}
	fi, err := os.Stat(target)
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode().Perm() != 0o600 {
		t.Fatalf("default perm = %o, want 600 (existing semantics preserved)", fi.Mode().Perm())
	}
}
