package session

// Phase-2 batch-5 regression tests (audit 02 D-S1, Critical): a shard-name
// conflict during Import dropped the peer's events (they were never stored)
// while marking them ingested — permanently unreachable. The incoming copy
// must land under a disambiguated name and the local sealed shard must stay
// untouched.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// writePeerShard lays down harness/mid/<name>.sealed.jsonl (+manifest) in a
// source tree, returning (srcRoot, shardPath).
func writePeerShard(t *testing.T, src, harness, mid, name string, evs []Event) string {
	t.Helper()
	dir := filepath.Join(src, harness, mid)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	shard := filepath.Join(dir, name+SealedExt)
	if _, err := os.Stat(shard); err == nil {
		os.Chmod(shard, 0o644) // fixture rewrites an existing shard
	}
	var b strings.Builder
	ids := make([]string, 0, len(evs))
	for _, e := range evs {
		line, err := json.Marshal(e)
		if err != nil {
			t.Fatal(err)
		}
		b.Write(line)
		b.WriteString("\n")
		ids = append(ids, e.EventID)
	}
	if err := os.WriteFile(shard, []byte(b.String()), 0o444); err != nil {
		t.Fatal(err)
	}
	man := map[string]any{"schema": "1", "events": len(evs), "event_ids": ids}
	mb, _ := json.Marshal(man)
	manPath := filepath.Join(dir, name+ManifestExt)
	if _, err := os.Stat(manPath); err == nil {
		os.Chmod(manPath, 0o644)
	}
	if err := os.WriteFile(manPath, mb, 0o444); err != nil {
		t.Fatal(err)
	}
	return src
}

func TestImportConflictKeepsPeerEvents(t *testing.T) {
	r := newRoots(t)
	src := filepath.Join(t.TempDir(), "sessions")
	// First import: peer shard 0001 with events e1a/e1b.
	writePeerShard(t, src, "hermes", "peer-mid", "0001-peer-mid",
		[]Event{{EventID: "e1a", TS: "2026-12-01T00:00:00Z"}, {EventID: "e1b", TS: "2026-12-01T00:00:01Z"}})
	if _, err := Import(r, src); err != nil {
		t.Fatal(err)
	}
	local := filepath.Join(SessionsRoot(r), "hermes", "peer-mid", "0001-peer-mid"+SealedExt)
	original, err := os.ReadFile(local)
	if err != nil {
		t.Fatal(err)
	}

	// Second import: SAME shard name, DIFFERENT content (peer-mid events
	// e2a/e2b) — the clone-machine-id / seal-number-reuse scenario.
	writePeerShard(t, src, "hermes", "peer-mid", "0001-peer-mid",
		[]Event{{EventID: "e2a", TS: "2026-12-02T00:00:00Z"}, {EventID: "e2b", TS: "2026-12-02T00:00:01Z"}})
	rep, err := Import(r, src)
	if err != nil {
		t.Fatal(err)
	}
	if rep.ShardConflicts != 1 {
		t.Fatalf("conflicts = %d, want 1", rep.ShardConflicts)
	}

	// The peer's second payload must be stored SOMEWHERE reachable.
	var conflictFile string
	ents, err := os.ReadDir(filepath.Join(SessionsRoot(r), "hermes", "peer-mid"))
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range ents {
		if strings.Contains(e.Name(), ".conflict-") && strings.HasSuffix(e.Name(), SealedExt) {
			conflictFile = filepath.Join(SessionsRoot(r), "hermes", "peer-mid", e.Name())
		}
	}
	if conflictFile == "" {
		t.Fatal("D-S1 CRITICAL: conflicting incoming shard was dropped — peer events e2a/e2b are on no disk, yet were marked ingested")
	}
	raw, err := os.ReadFile(conflictFile)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), "e2a") || !strings.Contains(string(raw), "e2b") {
		t.Fatalf("conflict copy must carry the peer events: %q", raw)
	}

	// The local sealed shard is immutable: untouched.
	now, err := os.ReadFile(local)
	if err != nil {
		t.Fatal(err)
	}
	if string(now) != string(original) {
		t.Fatal("local sealed shard was modified — append-only immutability violated")
	}

	// The note must not claim "kept both" falsely.
	for _, n := range rep.Notes {
		if strings.Contains(n, "kept both") {
			t.Fatalf("note falsely claims both copies kept: %s", n)
		}
	}

	// The conflict copy must be indexed (not re-offered by Inbox forever).
	var sidx shardIndex
	if err := loadIndex(ShardIndexPath(r), &sidx); err != nil {
		t.Fatal(err)
	}
	var foundKey bool
	for k := range sidx {
		if strings.Contains(k, ".conflict-") {
			foundKey = true
		}
	}
	if !foundKey {
		t.Fatal("conflict copy must be indexed under its disambiguated key")
	}
}

func TestImportNormalAndIdempotentPathsUnchanged(t *testing.T) {
	r := newRoots(t)
	src := filepath.Join(t.TempDir(), "sessions")
	writePeerShard(t, src, "hermes", "peer-mid", "0001-peer-mid",
		[]Event{{EventID: "e1", TS: "2026-12-01T00:00:00Z"}})
	rep1, err := Import(r, src)
	if err != nil {
		t.Fatal(err)
	}
	if rep1.ShardsCopied != 1 || rep1.EventsNew != 1 || rep1.ShardConflicts != 0 {
		t.Fatalf("first import: %+v", rep1)
	}
	rep2, err := Import(r, src)
	if err != nil {
		t.Fatal(err)
	}
	if rep2.ShardsCopied != 0 || rep2.ShardsSkipped != 1 || rep2.ShardConflicts != 0 {
		t.Fatalf("idempotent re-import: %+v", rep2)
	}
}
