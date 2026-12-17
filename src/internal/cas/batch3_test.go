package cas

// Phase-2 batch-3 regression tests: Put dedup must re-verify content
// (audit 07: size-only dedup treats a corrupted blob as a hit), and the ref
// write goes through atomicio (no .tmp residue on failure).

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPutDedupDetectsCorruptedBlob(t *testing.T) {
	r := newRoots(t)
	src := filepath.Join(t.TempDir(), "doc.md")
	data := []byte("canonical content, exactly this\n")
	if err := os.WriteFile(src, data, 0o600); err != nil {
		t.Fatal(err)
	}
	sha, _, existed, err := Put(r, src, "", "")
	if err != nil || existed {
		t.Fatalf("first put: %v existed=%v", err, existed)
	}
	// Corrupt the stored blob with same-size different content.
	blob := BlobPath(r, sha)
	if err := os.Chmod(blob, 0o644); err != nil { // blobs are 0444 by design
		t.Fatal(err)
	}
	corrupt := []byte("CORRUPTED content, exactly this\n")
	if len(corrupt) != len(data) {
		t.Fatal("fixture must keep size identical")
	}
	if err := os.WriteFile(blob, corrupt, 0o644); err != nil {
		t.Fatal(err)
	}
	_, _, _, err = Put(r, src, "", "")
	if err == nil {
		t.Fatal("size-matching corrupted blob must NOT be reported as a hit")
	}
	if !strings.Contains(err.Error(), "corrupt") {
		t.Fatalf("error must name the corruption, got: %v", err)
	}
	// The corrupted blob must not be silently overwritten.
	back, rerr := os.ReadFile(blob)
	if rerr != nil {
		t.Fatal(rerr)
	}
	if string(back) != string(corrupt) {
		t.Fatal("REJECT path must not modify the existing blob (evidence preservation)")
	}
}

func TestPutDedupDetectsSizeMismatchBlob(t *testing.T) {
	r := newRoots(t)
	src := filepath.Join(t.TempDir(), "doc.md")
	if err := os.WriteFile(src, []byte("good content\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	sha, _, _, err := Put(r, src, "", "")
	if err != nil {
		t.Fatal(err)
	}
	blob := BlobPath(r, sha)
	if err := os.Chmod(blob, 0o644); err != nil { // blobs are 0444 by design
		t.Fatal(err)
	}
	if err := os.WriteFile(blob, []byte("trunc"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err = Put(r, src, "", ""); err == nil {
		t.Fatal("size-mismatched blob at the hash path must be an explicit error")
	}
	back, _ := os.ReadFile(blob)
	if string(back) != "trunc" {
		t.Fatal("existing blob must not be silently overwritten")
	}
}

func TestPutRefFailureLeavesNoTmpResidue(t *testing.T) {
	r := newRoots(t)
	src := filepath.Join(t.TempDir(), "doc.md")
	if err := os.WriteFile(src, []byte("content\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	rr := refRoot(r)
	if err := os.MkdirAll(rr, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(rr, 0o500); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(rr, 0o700)
	if _, _, _, err := Put(r, src, "", "myname"); err == nil {
		t.Fatal("ref write into read-only dir must fail")
	}
	ents, err := os.ReadDir(rr)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range ents {
		if strings.HasPrefix(e.Name(), ".tmp-") {
			t.Fatalf("temp residue left after failed ref write: %s", e.Name())
		}
	}
}
