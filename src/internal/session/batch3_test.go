package session

// Phase-2 batch-3 regression tests: saveIndex and shard landing go through
// atomicio — a failed write must leave no fixed-name .tmp artifact and must
// not damage the existing file (audit 02 High: concurrent fixed-name tmp
// renames corrupted the index).

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSaveIndexFailureKeepsOriginalNoResidue(t *testing.T) {
	r := newRoots(t)
	p := ShardIndexPath(r)
	original := `{"shards":{"h/m/0001-m.jsonl":"seen"}}` + "\n"
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(original), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(filepath.Dir(p), 0o500); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(filepath.Dir(p), 0o700)

	if err := saveIndex(p, map[string]any{"shards": map[string]string{"x": "y"}}); err == nil {
		t.Fatal("saveIndex into a read-only dir must fail")
	}
	raw, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	if string(raw) != original {
		t.Fatalf("existing index damaged: %q", raw)
	}
	ents, err := os.ReadDir(filepath.Dir(p))
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range ents {
		if strings.HasPrefix(e.Name(), ".tmp-") {
			t.Fatalf("temp residue after failed saveIndex: %s", e.Name())
		}
	}
}
