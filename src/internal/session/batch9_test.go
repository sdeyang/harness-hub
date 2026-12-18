package session

// Phase-3 P1专项 batch9 (audit 3A P1-1/P1-2): Seal numbered shards by COUNT+1,
// so a gap made the next Seal silently overwrite (destroy) an existing sealed
// shard; and Seal took no lock, so an in-flight Append wrote into the sealed
// shard, desyncing it from its manifest forever.

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"testing"
	"time"

	"hub/internal/config"
	"hub/internal/root"
)

func midOf(t *testing.T, r *root.Roots) string {
	t.Helper()
	mid, err := config.MachineID(r.Sys)
	if err != nil {
		t.Fatal(err)
	}
	return mid
}

func shardDirFor(t *testing.T, r *root.Roots) string {
	t.Helper()
	return filepath.Join(SessionsRoot(r), "hermes", midOf(t, r))
}

func sortedSealed(t *testing.T, dir string) []string {
	t.Helper()
	ents, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range ents {
		if strings.HasSuffix(e.Name(), SealedExt) {
			out = append(out, e.Name())
		}
	}
	sort.Strings(out)
	return out
}

func TestSealNumberingSurvivesGap(t *testing.T) {
	r := newRoots(t)
	for i := 0; i < 2; i++ {
		if _, err := Append(r, "hermes", "event", []byte(`{"n":1}`)); err != nil {
			t.Fatal(err)
		}
		if _, err := Seal(r, "hermes"); err != nil {
			t.Fatal(err)
		}
	}
	dir := shardDirFor(t, r)
	sealed := sortedSealed(t, dir)
	if len(sealed) != 2 {
		t.Fatalf("want 2 sealed, got %v", sealed)
	}
	// simulate post-import cleanup: the FIRST shard leaves the tree
	first := filepath.Join(dir, sealed[0])
	if err := os.Chmod(first, 0o644); err != nil {
		t.Fatal(err)
	}
	victim := filepath.Join(dir, sealed[1])
	before, err := os.ReadFile(victim)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(first); err != nil {
		t.Fatal(err)
	}
	if _, err := Append(r, "hermes", "event", []byte(`{"n":2}`)); err != nil {
		t.Fatal(err)
	}
	if _, err := Seal(r, "hermes"); err != nil {
		t.Fatal(err)
	}
	after, err := os.ReadFile(victim)
	if err != nil {
		t.Fatal(err)
	}
	if string(after) != string(before) {
		t.Fatalf("existing sealed shard was overwritten (data destroyed):\nold=%q\nnew=%q", before, after)
	}
	shards := sortedSealed(t, dir)
	if len(shards) != 2 {
		t.Fatalf("want 2 shards, got %v", shards)
	}
	if shards[1] == sealed[1] {
		t.Fatalf("new seal reused number %s", sealed[1])
	}
}

func TestSealRespectsAppendLock(t *testing.T) {
	r := newRoots(t)
	if _, err := Append(r, "hermes", "event", []byte(`{"a":1}`)); err != nil {
		t.Fatal(err)
	}
	dir := shardDirFor(t, r)
	lf, err := os.OpenFile(filepath.Join(dir, "."+openPrefix+midOf(t, r)+".jsonl.lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer lf.Close()
	if err := syscall.Flock(int(lf.Fd()), syscall.LOCK_EX); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		_, err := Seal(r, "hermes")
		done <- err
	}()
	select {
	case err := <-done:
		t.Fatalf("Seal completed while Append lock was held (race): err=%v", err)
	case <-time.After(150 * time.Millisecond):
	}
	if err := syscall.Flock(int(lf.Fd()), syscall.LOCK_UN); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Seal after release: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Seal did not complete after lock release")
	}
}
