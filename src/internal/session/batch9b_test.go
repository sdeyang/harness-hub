package session

// Phase-3 3C batch9 (P2-1): the normal import path swallowed manifest sidecar
// write failures with `_ = os.WriteFile`, leaving a shard that peers' export
// validation will reject, with zero diagnostics. The failure must be visible.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestImportManifestWriteFailureNoted(t *testing.T) {
	r := newRoots(t)
	src := filepath.Join(t.TempDir(), "sessions")
	writePeerShard(t, src, "hermes", "peer-mid", "0001-peer-mid",
		[]Event{{EventID: "e1", TS: "2026-12-01T00:00:00Z"}})
	// sabotage the target manifest path: a directory makes WriteFile fail
	manDir := filepath.Join(SessionsRoot(r), "hermes", "peer-mid", "0001-peer-mid"+ManifestExt)
	if err := os.MkdirAll(manDir, 0o700); err != nil {
		t.Fatal(err)
	}
	rep, err := Import(r, src)
	if err != nil {
		t.Fatal(err)
	}
	if rep.ShardsCopied != 1 {
		t.Fatalf("want shard copied, got %+v", rep)
	}
	found := false
	for _, n := range rep.Notes {
		if strings.Contains(n, "manifest copy failed") {
			found = true
		}
	}
	if !found {
		t.Fatalf("manifest write failure was swallowed: notes=%v", rep.Notes)
	}
}
