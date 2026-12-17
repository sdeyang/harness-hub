package bundle

// Phase-2 batch-3 regression test: manifest writes go through atomicio —
// failure must not damage the existing manifest and must not leave fixed
// .tmp artifacts.

import (
	"os"
	"strings"
	"testing"
)

func TestManifestWriteFailureKeepsOriginalNoResidue(t *testing.T) {
	r := newRoots(t)
	m, err := Create(r, "hub")
	if err != nil {
		t.Fatal(err)
	}
	mp := manifestPath(r, m.Bundle)
	original, err := os.ReadFile(mp)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(Dir(r), 0o500); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(Dir(r), 0o700)

	m.State = StateImported
	if err := writeManifest(r, m); err == nil {
		t.Fatal("manifest write into read-only dir must fail")
	}
	back, err := os.ReadFile(mp)
	if err != nil {
		t.Fatal(err)
	}
	if string(back) != string(original) {
		t.Fatal("existing manifest damaged by failed write")
	}
	ents, err := os.ReadDir(Dir(r))
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range ents {
		if strings.HasPrefix(e.Name(), ".tmp-") {
			t.Fatalf("temp residue after failed manifest write: %s", e.Name())
		}
	}
}
