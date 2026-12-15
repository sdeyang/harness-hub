package cas

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"

	"hub/internal/hubinit"
	"hub/internal/root"
)

func newRoots(t *testing.T) *root.Roots {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("HUB_ROOT", "")
	base := t.TempDir()
	if err := os.MkdirAll(filepath.Join(base, "hub"), 0o755); err != nil {
		t.Fatal(err)
	}
	r, err := root.ResolveRoot(base)
	if err != nil {
		t.Fatal(err)
	}
	if err := hubinit.Run(r, io.Discard, false); err != nil {
		t.Fatal(err)
	}
	return r
}

func writeSrc(t *testing.T, content string) string {
	t.Helper()
	f := filepath.Join(t.TempDir(), "src.bin")
	if err := os.WriteFile(f, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return f
}

func TestPutGetRoundtripAndRef(t *testing.T) {
	r := newRoots(t)
	src := writeSrc(t, "hello hub")
	sha, size, existed, err := Put(r, src, "", "greeting")
	if err != nil {
		t.Fatal(err)
	}
	if existed || size != 9 || sha != HashBytes([]byte("hello hub")) {
		t.Errorf("sha=%s size=%d existed=%v", sha, size, existed)
	}
	blob, got, err := Get(r, "greeting", "")
	if err != nil {
		t.Fatal(err)
	}
	if got != sha || string(blob) != "hello hub" {
		t.Errorf("get=%s/%s", got, blob)
	}
	blob2, got2, err := Get(r, "", sha)
	if err != nil || string(blob2) != "hello hub" || got2 != sha {
		t.Errorf("get by sha: %v %s", err, got2)
	}
	st, err := Status(r)
	if err != nil {
		t.Fatal(err)
	}
	if st.Blobs != 1 || st.Refs != 1 || len(st.Pending) != 0 {
		t.Errorf("status=%+v", st)
	}
}

func TestPutRejectsHashMismatch(t *testing.T) {
	r := newRoots(t)
	src := writeSrc(t, "real content")
	actual := HashBytes([]byte("real content"))
	if _, _, _, err := Put(r, src, "0000000000000000000000000000000000000000000000000000000000000000", "x"); err == nil {
		t.Fatal("expected rejection on hash mismatch")
	}
	if _, err := os.Stat(BlobPath(r, actual)); !os.IsNotExist(err) {
		t.Errorf("blob was stored despite mismatch: %v", err)
	}
	st, err := Status(r)
	if err != nil {
		t.Fatal(err)
	}
	if st.Blobs != 0 {
		t.Errorf("store should be empty, got %+v", st)
	}
}

func TestMissingBlobIsSyncPendingNotRepaired(t *testing.T) {
	r := newRoots(t)
	src := writeSrc(t, "not yet here")
	sha, _, _, err := Put(r, src, "", "waiting")
	if err != nil {
		t.Fatal(err)
	}
	p := BlobPath(r, sha)
	if err := os.Chmod(p, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(p); err != nil {
		t.Fatal(err)
	}
	if _, got, err := Get(r, "waiting", ""); !errors.Is(err, ErrPending) {
		t.Errorf("err=%v want ErrPending (sha=%s)", err, got)
	}
	st, err := Status(r)
	if err != nil {
		t.Fatal(err)
	}
	if len(st.Pending) != 1 {
		t.Errorf("pending=%v", st.Pending)
	}
	// nothing may have been fabricated in place of the blob
	if _, err := os.Stat(p); !os.IsNotExist(err) {
		t.Errorf("Get created a placeholder blob: %v", err)
	}
}

func TestVerifyDetectsCorruptBlob(t *testing.T) {
	r := newRoots(t)
	src := writeSrc(t, "original")
	sha, _, _, err := Put(r, src, "", "")
	if err != nil {
		t.Fatal(err)
	}
	p := BlobPath(r, sha)
	if err := os.Chmod(p, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte("mangled"), 0o444); err != nil {
		t.Fatal(err)
	}
	checked, corrupt, err := Verify(r)
	if err != nil {
		t.Fatal(err)
	}
	if checked != 1 || len(corrupt) != 1 {
		t.Errorf("checked=%d corrupt=%v", checked, corrupt)
	}
}

func TestGCReportsButNeverDeletes(t *testing.T) {
	r := newRoots(t)
	src := writeSrc(t, "orphan")
	sha, _, _, err := Put(r, src, "", "")
	if err != nil {
		t.Fatal(err)
	}
	rep, err := GC(r)
	if err != nil {
		t.Fatal(err)
	}
	if rep.Deleted != 0 || len(rep.Unreferenced) != 1 || rep.Unreferenced[0] != sha {
		t.Errorf("gc=%+v", rep)
	}
	if _, err := os.Stat(BlobPath(r, sha)); err != nil {
		t.Errorf("GC deleted a blob: %v", err)
	}
}
