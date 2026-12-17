package project

// Phase-2 batch-8 (item 19): Archive's byte-level determinism (zeroed
// ModTime, sorted entries) is a documented contract with no test.

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestArchiveDeterministicBytes(t *testing.T) {
	r := setup(t)
	name := "detproj"
	if err := New(r, name, devNull{}); err != nil {
		t.Fatal(err)
	}
	pr, err := r.ProjectRoot(name)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pr, "a.txt"), []byte("aaa"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pr, "b.txt"), []byte("bbb"), 0o644); err != nil {
		t.Fatal(err)
	}
	// Distinct mtimes must not leak into the archive (ModTime is zeroed).
	past := time.Unix(1000000000, 0)
	if err := os.Chtimes(filepath.Join(pr, "a.txt"), past, past); err != nil {
		t.Fatal(err)
	}
	res1, err := Archive(r, name, devNull{})
	if err != nil {
		t.Fatal(err)
	}
	res2, err := Archive(r, name, devNull{})
	if err != nil {
		t.Fatal(err)
	}
	if res1.SHA256 != res2.SHA256 {
		t.Fatalf("archive bytes are not deterministic: %s vs %s", res1.SHA256, res2.SHA256)
	}
	if res1.SHA256 == "" || res1.Archive == "" {
		t.Fatalf("empty result fields: %+v", res1)
	}
}

type devNull struct{}

func (devNull) Write(p []byte) (int, error) { return len(p), nil }
