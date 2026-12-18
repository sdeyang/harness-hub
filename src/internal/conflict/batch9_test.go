package conflict

// Phase-3 P1专项 batch9 (audit 3A P1-4): Scan dropped the local side entirely
// when the recorded file was absent, so a local deletion scanned as CLEAN and
// Syncthing propagated the deletion invisibly.

import (
	"os"
	"strings"
	"testing"
)

func TestScanLocalDeletionVisible(t *testing.T) {
	r := newRoots(t)
	writeDoc(t, r, "v1")
	rel := "shared/knowledge/mutable.md"
	if _, err := Record(r, rel, false); err != nil {
		t.Fatal(err)
	}
	abs := r.Shared + "/knowledge/mutable.md"
	if _, err := os.Stat(abs); err != nil {
		t.Fatalf("doc missing: %v", err)
	}
	if err := os.Remove(abs); err != nil {
		t.Fatal(err)
	}
	rep, err := Scan(r)
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Docs) != 1 {
		t.Fatalf("want 1 finding, got %d", len(rep.Docs))
	}
	f := rep.Docs[0]
	if f.Verdict == Clean {
		t.Fatalf("local deletion scanned as CLEAN — deletion invisible to governance")
	}
	if f.Verdict != Changed {
		t.Fatalf("verdict=%s want CHANGED", f.Verdict)
	}
	if !strings.Contains(strings.ToLower(f.Action), "delet") {
		t.Fatalf("action text must mention the deletion: %q", f.Action)
	}
}
