package gc

// Phase-2 batch-6 regression tests (audit 03): the sweep deletes lock files
// it advertises as protected (isLock vs atomicio.Sweep prefix mismatch), and
// sweep failures are reported as success.

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSweepPreservesLockNamedTemp(t *testing.T) {
	r := newRoots(t)
	tmpDir := filepath.Join(r.Sys, TmpRel)
	if err := os.MkdirAll(tmpDir, 0o700); err != nil {
		t.Fatal(err)
	}
	lock := filepath.Join(tmpDir, ".tmp-hub.lock") // isOrphan AND isLock
	if err := os.WriteFile(lock, []byte("held"), 0o600); err != nil {
		t.Fatal(err)
	}
	plain := filepath.Join(tmpDir, ".tmp-orphan")
	if err := os.WriteFile(plain, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	rep, err := Collect(r, true)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(lock); err != nil {
		t.Fatalf("lock-suffixed temp was deleted while the report advertises locks preserved (LocksPreserved=%d Swept=%d)", rep.Tmp.LocksPreserved, rep.Tmp.Swept)
	}
	if _, err := os.Stat(plain); !os.IsNotExist(err) {
		t.Fatal("plain orphan must still be swept")
	}
}

func TestSweepUnreadableDirIsError(t *testing.T) {
	r := newRoots(t)
	sub := filepath.Join(r.Sys, TmpRel, "locked-sub")
	if err := os.MkdirAll(sub, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(sub, 0o000); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(sub, 0o700)
	if _, err := Collect(r, true); err == nil {
		t.Fatal("unreadable directory inside the sweep root must fail the run, not report success over a partial scan")
	}
}
