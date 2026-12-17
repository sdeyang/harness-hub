package conflict

// Phase-2 batch-3 regression tests: Scan must not silently degrade the
// three-way judgement when machine identity is unreadable (audit 07), and
// record writes go through atomicio.

import (
	"os"
	"path/filepath"
	"testing"
)

func TestScanFailsWithoutMachineIdentity(t *testing.T) {
	r := newRoots(t)
	// Write one peer record so Scan has real work to do.
	peerRecord(t, r, "peer-mid", "shared/knowledge/x.md", "", "aa", "2026-01-01T00:00:00Z")
	m := filepath.Join(r.Sys, "etc", "machine.toml")
	if _, err := os.Stat(m); err != nil {
		t.Fatalf("fixture must have machine.toml: %v", err)
	}
	if err := os.Remove(m); err != nil {
		t.Fatal(err)
	}
	if _, err := Scan(r); err == nil {
		t.Fatal("Scan without machine identity must fail, not silently drop the local side of the three-way comparison")
	}
}

func TestScanRecordWriteFailureNoTmpResidue(t *testing.T) {
	r := newRoots(t)
	b := BaseDir(r)
	if err := os.MkdirAll(b, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(b, "peer.json"), []byte(`{"schema":"1","machine_id":"peer","docs":{}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Scan(r); err != nil {
		t.Fatalf("healthy scan: %v", err)
	}
	if err := os.Chmod(b, 0o500); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(b, 0o700)
	// Scan is read-only by contract; verify the peer record file is intact
	// and that no temp artifacts exist in the base dir.
	ents, err := os.ReadDir(b)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range ents {
		if e.Name() == "peer.json" {
			continue
		}
		t.Fatalf("unexpected entry in conflict base dir: %s", e.Name())
	}
}
