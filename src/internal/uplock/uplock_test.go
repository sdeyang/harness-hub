package uplock

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

func TestAcquireRelease(t *testing.T) {
	dir := t.TempDir()
	lock, err := Acquire(dir, "test-op")
	if err != nil {
		t.Fatalf("acquire: %v", err)
	}
	// Lock file exists
	if _, err := os.Stat(Path(dir)); err != nil {
		t.Fatalf("lock file missing: %v", err)
	}
	// Holder metadata written
	h := ReadHolder(Path(dir))
	if h == nil {
		t.Fatal("holder metadata not written")
	}
	if h.Operation != "test-op" {
		t.Errorf("operation = %q, want test-op", h.Operation)
	}
	lock.Release()
	// After release, probe shows stale (file exists, flock free)
	st := Probe(dir)
	if !st.Exists {
		t.Error("lock file should still exist after release")
	}
	if !st.Stale {
		t.Error("lock should be stale after release")
	}
}

func TestMutualExclusion(t *testing.T) {
	dir := t.TempDir()
	lock1, err := Acquire(dir, "first")
	if err != nil {
		t.Fatalf("first acquire: %v", err)
	}
	defer lock1.Release()
	// Second acquire must fail
	_, err = Acquire(dir, "second")
	if err == nil {
		t.Fatal("second acquire should have failed (lock held)")
	}
	t.Logf("mutual exclusion error: %v", err)
}

func TestProbeNoLock(t *testing.T) {
	dir := t.TempDir()
	st := Probe(dir)
	if st.Exists {
		t.Error("probe should report no lock when file absent")
	}
}

func TestRemoveStale(t *testing.T) {
	dir := t.TempDir()
	lock, err := Acquire(dir, "to-remove")
	if err != nil {
		t.Fatalf("acquire: %v", err)
	}
	lock.Release()
	// Now stale: remove should succeed
	removed, err := RemoveStale(dir)
	if err != nil {
		t.Fatalf("remove stale: %v", err)
	}
	if !removed {
		t.Error("RemoveStale should have removed the stale lock")
	}
	if _, err := os.Stat(Path(dir)); !os.IsNotExist(err) {
		t.Error("lock file should be gone after RemoveStale")
	}
}

func TestRemoveStaleRefusesHeld(t *testing.T) {
	dir := t.TempDir()
	lock, err := Acquire(dir, "held")
	if err != nil {
		t.Fatalf("acquire: %v", err)
	}
	defer lock.Release()
	// Lock is held: RemoveStale must refuse
	_, err = RemoveStale(dir)
	if err == nil {
		t.Fatal("RemoveStale should refuse when lock is held")
	}
}

func TestConcurrentFlock(t *testing.T) {
	// Verify that a raw flock on the same file blocks a second non-blocking attempt
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "var", "lock"), 0o700); err != nil {
		t.Fatal(err)
	}
	path := Path(dir)
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		t.Fatalf("initial flock: %v", err)
	}
	// Probe should report held
	st := Probe(dir)
	if !st.Held {
		t.Error("probe should report held when flock is active")
	}
	syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
}
