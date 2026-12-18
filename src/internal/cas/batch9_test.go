package cas

// Phase-3 P1专项 batch9 (audit 3A P1-3): a malformed name under shared/data/cas
// (peer-deliverable over Syncthing) made hub gc panic in BlobPath's sha[:2].

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestGCRejectsMalformedBlobName(t *testing.T) {
	r := newRoots(t)
	bad := filepath.Join(casRoot(r), "ab")
	if err := os.MkdirAll(bad, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bad, "x"), []byte("junk"), 0o644); err != nil {
		t.Fatal(err)
	}
	rep, err := GC(r)
	if err != nil {
		t.Fatal(err)
	}
	for _, u := range rep.Unreferenced {
		if u == "x" {
			t.Fatalf("malformed entry counted as unreferenced blob: %v", rep.Unreferenced)
		}
	}
	if len(rep.Malformed) == 0 || !strings.Contains(rep.Malformed[0], "ab/x") {
		t.Fatalf("malformed entry not reported: %+v", rep.Malformed)
	}
}

func TestGetRejectsShortSHA(t *testing.T) {
	r := newRoots(t)
	_, _, err := Get(r, "", "x")
	if err == nil || !strings.Contains(err.Error(), "sha") {
		t.Fatalf("expected invalid-sha error, got %v", err)
	}
}

func TestValidSHA(t *testing.T) {
	if !ValidSHA(strings.Repeat("a", 64)) {
		t.Fatal("64-hex must be valid")
	}
	for _, s := range []string{"x", "", strings.Repeat("g", 64), strings.Repeat("A", 63)} {
		if ValidSHA(s) {
			t.Fatalf("must be invalid: %q", s)
		}
	}
}
