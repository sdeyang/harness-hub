package doctor

// Phase-2 batch-5 regression tests (audit 03 D1, Critical): `hub doctor
// --fix` swept .tmp-* files from EVERY directory under hub/var and every
// project tree — user data (rollback evidence, dist, kb, project working
// trees) was deleted outside the gc deletion whitelist.

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"hub/internal/atomicio"
	"hub/internal/gc"
)

func TestFixSweepStaysInWhitelist(t *testing.T) {
	old := atomicio.SweepMinAge
	atomicio.SweepMinAge = 0
	t.Cleanup(func() { atomicio.SweepMinAge = old })
	r := setupHealthy(t)
	// User data bearing .tmp-* names OUTSIDE hub/var/tmp:
	protected := []string{
		filepath.Join(r.Sys, "var", "backup", "rollback-x", ".tmp-user-file"),
		filepath.Join(r.Sys, "dist", "bin", ".tmp-dist-file"),
		filepath.Join(r.Sys, "var", "kb", ".tmp-kb"),
		filepath.Join(r.Projects, "p1", "repo", ".tmp-project-file"),
	}
	for _, p := range protected {
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("user data"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	// One genuine hub-owned orphan inside the whitelist:
	tmpDir := filepath.Join(r.Sys, gc.TmpRel)
	if err := os.MkdirAll(tmpDir, 0o700); err != nil {
		t.Fatal(err)
	}
	orphan := filepath.Join(tmpDir, ".tmp-hub-owned")
	if err := os.WriteFile(orphan, []byte("stale"), 0o600); err != nil {
		t.Fatal(err)
	}
	// A lock file inside the whitelist must survive (gc policy).
	lock := filepath.Join(tmpDir, "hub.lock")
	if err := os.WriteFile(lock, []byte("held"), 0o600); err != nil {
		t.Fatal(err)
	}

	var out bytes.Buffer
	Run(r, true, false, &out)

	for _, p := range protected {
		if _, err := os.Stat(p); err != nil {
			t.Fatalf("D1 CRITICAL: --fix deleted user data at %s", p)
		}
	}
	if _, err := os.Stat(orphan); !os.IsNotExist(err) {
		t.Fatal("whitelisted hub-owned orphan must be swept by --fix")
	}
	if _, err := os.Stat(lock); err != nil {
		t.Fatal("lock file must be preserved")
	}
	if !strings.Contains(out.String(), "tmp-orphans") {
		t.Fatalf("check name tmp-orphans must remain (gate baseline): %s", out.String())
	}
}

func TestScanWarnOnlyCountsWhitelist(t *testing.T) {
	r := setupHealthy(t)
	tmpDir := filepath.Join(r.Sys, gc.TmpRel)
	if err := os.MkdirAll(tmpDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tmpDir, ".tmp-x"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	Run(r, false, false, &out)
	if !strings.Contains(out.String(), "tmp-orphans") || !strings.Contains(out.String(), "WARN") {
		t.Fatalf("whitelisted orphan without --fix must warn: %s", out.String())
	}
	if _, err := os.Stat(filepath.Join(tmpDir, ".tmp-x")); err != nil {
		t.Fatal("scan-only must not delete")
	}
}
