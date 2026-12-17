package uplock

// Phase-2 batch-7 regression test (audit 06 M6): RemoveStale probed the lock
// as stale, then removed by PATH — a lock acquired between probe and remove
// (a NEW inode at the same path) was deleted out from under its holder,
// producing double holders.

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

func TestRemoveStaleRefusesReplacedInode(t *testing.T) {
	sys := t.TempDir()
	path := Path(sys)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	// Dead lock file nobody holds: RemoveStale must remove it.
	if err := os.WriteFile(path, []byte("dead"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := RemoveStale(sys); err != nil {
		t.Fatal(err)
	}

	// Race: the file is stale at probe time; a live process creates a NEW
	// lock at the same path and flocks it before the removal lands.
	if err := os.WriteFile(path, []byte("dead"), 0o600); err != nil {
		t.Fatal(err)
	}
	afterProbeHook = func(p string) {
		os.Remove(p)
		f, err := os.OpenFile(p, os.O_CREATE|os.O_RDWR, 0o600)
		if err != nil {
			t.Error(err)
			return
		}
		if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
			t.Error(err)
		}
		held = f // keep fd alive for the process lifetime of this test
	}
	defer func() { afterProbeHook = nil }()
	if _, err := RemoveStale(sys); err == nil {
		t.Fatal("M6: RemoveStale deleted a lock that a live process acquired after the probe (double-holder window)")
	}
	// The live lock file must survive.
	if _, err := os.Stat(path); err != nil {
		t.Fatal("the newly acquired lock was removed")
	}
}

var held *os.File // keeps the raced lock's fd alive
