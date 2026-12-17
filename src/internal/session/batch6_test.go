package session

// Phase-2 batch-6 regression tests (audit 02 D-S2/D-S3/D-S4): the local
// indexes are read-modify-write with no lock (concurrent imports destroy
// them), the received manifest's sha256 is never checked, and WalkDir
// failures turn partial imports into silent successes.

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func TestConcurrentImportsIndexAllShards(t *testing.T) {
	r := newRoots(t)
	const n = 8
	var wg sync.WaitGroup
	errs := make([]error, n)
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			src := filepath.Join(t.TempDir(), fmt.Sprintf("src%d", i), "sessions")
			mid := fmt.Sprintf("peer-%02d", i)
			writePeerShard(t, src, "hermes", mid, fmt.Sprintf("0001-%s", mid),
				[]Event{{EventID: fmt.Sprintf("ev-%d", i), TS: "2026-12-03T00:00:00Z"}})
			_, errs[i] = Import(r, src)
		}(i)
	}
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Fatalf("concurrent import %d: %v", i, err)
		}
	}
	var sidx shardIndex
	if err := loadIndex(ShardIndexPath(r), &sidx); err != nil {
		t.Fatal(err)
	}
	if len(sidx) != n {
		t.Fatalf("D-S2: shard_index_keys=%d want %d (read-modify-write clobbered)", len(sidx), n)
	}
	var seen seenIndex
	if err := loadIndex(SeenPath(r), &seen); err != nil {
		t.Fatal(err)
	}
	total := 0
	for _, hm := range seen {
		total += len(hm)
	}
	if total != n {
		t.Fatalf("D-S2: seen_event_ids=%d want %d", total, n)
	}
}

func TestImportManifestShaMismatchSkipped(t *testing.T) {
	r := newRoots(t)
	src := filepath.Join(t.TempDir(), "sessions")
	writePeerShard(t, src, "hermes", "peer-mid", "0001-peer-mid",
		[]Event{{EventID: "e1", TS: "2026-12-03T00:00:00Z"}})
	// Corrupt the manifest's claimed sha (peer lies / transfer corruption).
	manPath := filepath.Join(src, "hermes", "peer-mid", "0001-peer-mid"+ManifestExt)
	os.Chmod(manPath, 0o644)
	man := map[string]any{"schema": "1", "events": 1,
		"sha256": strings.Repeat("0", 64)}
	mb, _ := json.Marshal(man)
	if err := os.WriteFile(manPath, mb, 0o444); err != nil {
		t.Fatal(err)
	}
	rep, err := Import(r, src)
	if err != nil {
		t.Fatal(err)
	}
	if rep.ShardsCopied != 0 {
		t.Fatalf("D-S3: shard with lying manifest was copied (%+v) — receiver does zero integrity checks", rep)
	}
	var found bool
	for _, note := range rep.Notes {
		if strings.Contains(note, "manifest") {
			found = true
		}
	}
	if !found {
		t.Fatalf("D-S3: mismatch must be reported, notes=%v", rep.Notes)
	}
	if rep.EventsNew != 0 {
		t.Fatalf("D-S3: events of an unverified shard must not be indexed, got %+v", rep)
	}
}

func TestImportUnreadableDirNoted(t *testing.T) {
	r := newRoots(t)
	src := filepath.Join(t.TempDir(), "sessions")
	writePeerShard(t, src, "hermes", "peer-mid", "0001-peer-mid",
		[]Event{{EventID: "e1", TS: "2026-12-03T00:00:00Z"}})
	if err := os.Chmod(filepath.Join(src, "hermes"), 0o000); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(filepath.Join(src, "hermes"), 0o700)
	rep, err := Import(r, src)
	if err != nil {
		t.Fatalf("import with one unreadable subtree: %v", err)
	}
	var found bool
	for _, note := range rep.Notes {
		if strings.Contains(note, "unreadable") {
			found = true
		}
	}
	if !found {
		t.Fatalf("D-S4: partial import reported as clean success, notes=%v shards_seen=%d", rep.Notes, rep.ShardsSeen)
	}
}
