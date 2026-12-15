package session

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"testing"

	"hub/internal/config"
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

func TestAppendSealImportIdempotent(t *testing.T) {
	a, b := newRoots(t), newRoots(t)
	midA, err := config.MachineID(a.Sys)
	if err != nil {
		t.Fatal(err)
	}
	ids := map[string]bool{}
	for i := 0; i < 3; i++ {
		ev, err := Append(a, "hermes", "note", []byte(`{"i":1}`))
		if err != nil {
			t.Fatalf("append %d: %v", i, err)
		}
		if ev.Seq != i+1 {
			t.Errorf("seq=%d want %d", ev.Seq, i+1)
		}
		if ids[ev.EventID] {
			t.Fatalf("event_id reused: %s", ev.EventID)
		}
		ids[ev.EventID] = true
	}
	sh, err := Seal(a, "hermes")
	if err != nil {
		t.Fatal(err)
	}
	if sh.Events != 3 || sh.State != "sealed" {
		t.Errorf("shard=%+v", sh)
	}
	shardPath := filepath.Join(SessionsRoot(a), "hermes", midA, sh.Name)
	st, err := os.Stat(shardPath)
	if err != nil {
		t.Fatal(err)
	}
	if st.Mode().Perm()&0o222 != 0 {
		t.Errorf("sealed shard is writable: %v", st.Mode())
	}
	if _, err := os.Stat(stringsTrim(shardPath, SealedExt) + ManifestExt); err != nil {
		t.Errorf("manifest missing: %v", err)
	}

	// shard lives in a per-machine directory
	if filepath.Base(filepath.Dir(shardPath)) != midA {
		t.Errorf("shard dir=%q want machine id %q", filepath.Dir(shardPath), midA)
	}

	// b has nothing yet
	if in, err := Inbox(b); err != nil || len(in) != 0 {
		t.Fatalf("inbox before import=%d err=%v", len(in), err)
	}
	r1, err := Import(b, SessionsRoot(a))
	if err != nil {
		t.Fatal(err)
	}
	if r1.ShardsSeen != 1 || r1.ShardsCopied != 1 || r1.EventsNew != 3 || r1.EventsDuplicate != 0 {
		t.Errorf("first import=%+v", r1)
	}
	// second import of the same shard: nothing changes
	r2, err := Import(b, SessionsRoot(a))
	if err != nil {
		t.Fatal(err)
	}
	if r2.ShardsCopied != 0 || r2.ShardsSkipped != 1 || r2.EventsNew != 0 || r2.EventsDuplicate != 3 {
		t.Errorf("second import=%+v (want idempotent)", r2)
	}
	// importing a HUB_ROOT works too
	r3, err := Import(b, a.Root)
	if err != nil {
		t.Fatal(err)
	}
	if r3.EventsNew != 0 {
		t.Errorf("third import added events: %+v", r3)
	}
	list, err := List(b, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0].MachineID != midA || list[0].Events != 3 {
		t.Errorf("b shards=%+v", list)
	}
	if in, err := Inbox(b); err != nil || len(in) != 0 {
		t.Errorf("inbox after import=%d err=%v (imported shards must not stay pending)", len(in), err)
	}
}

func TestSealWithoutOpenShard(t *testing.T) {
	a := newRoots(t)
	if _, err := Seal(a, "hermes"); err == nil {
		t.Fatal("seal with no open shard must fail")
	}
}

func TestDuplicateEventIDsDetected(t *testing.T) {
	a := newRoots(t)
	mid, err := config.MachineID(a.Sys)
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(SessionsRoot(a), "hermes", mid)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	ev := Event{EventID: "dup-1", Harness: "hermes", MachineID: mid, Seq: 1, TS: "2026-01-01T00:00:00Z", Kind: "note"}
	line, _ := json.Marshal(ev)
	p := filepath.Join(dir, "0009-"+mid+SealedExt)
	data := append(append([]byte{}, line...), '\n')
	data = append(data, line...)
	data = append(data, '\n')
	if err := os.WriteFile(p, data, 0o444); err != nil {
		t.Fatal(err)
	}
	dups, err := DuplicateEventIDs(a)
	if err != nil {
		t.Fatal(err)
	}
	if len(dups["hermes"]) != 1 {
		t.Errorf("duplicates=%v", dups)
	}
}

func stringsTrim(s, suffix string) string {
	if len(suffix) > 0 && len(s) >= len(suffix) && s[len(s)-len(suffix):] == suffix {
		return s[:len(s)-len(suffix)]
	}
	return s
}
