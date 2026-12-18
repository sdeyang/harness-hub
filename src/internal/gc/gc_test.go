package gc

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"hub/internal/atomicio"
	"hub/internal/cas"
	"hub/internal/hubinit"
	"hub/internal/root"
)

func newRoots(t *testing.T) *root.Roots {
	t.Helper()
	// Sweep tests create fresh temps and sweep immediately: disable the
	// production age threshold (audit 06 M1) for the duration of the test.
	old := atomicio.SweepMinAge
	atomicio.SweepMinAge = 0
	t.Cleanup(func() { atomicio.SweepMinAge = old })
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

func touch(t *testing.T, p, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func exists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

// TestSweepRemovesOnlyOrphans: the single allowed real action. Lock files,
// plain files and directories survive; both orphan shapes are removed.
func TestSweepRemovesOnlyOrphans(t *testing.T) {
	r := newRoots(t)
	tmp := filepath.Join(r.Sys, TmpRel)
	touch(t, filepath.Join(tmp, ".tmp-orphan-a"), "a")
	touch(t, filepath.Join(tmp, ".hub-tmp-orphan-b"), "bb")
	touch(t, filepath.Join(tmp, "sub", ".tmp-orphan-c"), "ccc")
	touch(t, filepath.Join(tmp, "sub", ".hub-tmp-orphan-d"), "dddd")
	touch(t, filepath.Join(tmp, "keep.txt"), "keep")
	touch(t, filepath.Join(tmp, "sub", ".config.toml.lock"), "lock")
	touch(t, filepath.Join(tmp, "gate-live", "hub"), "bin")

	rep, err := Collect(r, true)
	if err != nil {
		t.Fatal(err)
	}
	if rep.Tmp.Orphans != 4 {
		t.Fatalf("orphans=%d want 4", rep.Tmp.Orphans)
	}
	if rep.Tmp.Swept != 4 || rep.Deleted != 4 {
		t.Fatalf("swept=%d deleted=%d want 4", rep.Tmp.Swept, rep.Deleted)
	}
	if rep.Tmp.OrphanBytes != 1+2+3+4 {
		t.Fatalf("orphan_bytes=%d want 10", rep.Tmp.OrphanBytes)
	}
	if rep.Tmp.LocksPreserved != 1 {
		t.Fatalf("locks_preserved=%d want 1", rep.Tmp.LocksPreserved)
	}
	for _, p := range []string{
		filepath.Join(tmp, ".tmp-orphan-a"),
		filepath.Join(tmp, ".hub-tmp-orphan-b"),
		filepath.Join(tmp, "sub", ".tmp-orphan-c"),
		filepath.Join(tmp, "sub", ".hub-tmp-orphan-d"),
	} {
		if exists(p) {
			t.Fatalf("orphan survived sweep: %s", p)
		}
	}
	for _, p := range []string{
		filepath.Join(tmp, "keep.txt"),
		filepath.Join(tmp, "sub", ".config.toml.lock"),
		filepath.Join(tmp, "gate-live", "hub"),
	} {
		if !exists(p) {
			t.Fatalf("non-orphan removed by sweep: %s", p)
		}
	}
}

// TestReportOnlyDeletesNothing: with sweep=false nothing changes at all.
func TestReportOnlyDeletesNothing(t *testing.T) {
	r := newRoots(t)
	tmp := filepath.Join(r.Sys, TmpRel)
	touch(t, filepath.Join(tmp, ".tmp-orphan"), "x")
	before, _, err := TreeSHA(r.Root)
	if err != nil {
		t.Fatal(err)
	}
	rep, err := Collect(r, false)
	if err != nil {
		t.Fatal(err)
	}
	after, _, err := TreeSHA(r.Root)
	if err != nil {
		t.Fatal(err)
	}
	if before != after {
		t.Fatalf("dry-run mutated the tree")
	}
	if rep.DryRun != true || rep.Deleted != 0 || rep.Tmp.Swept != 0 {
		t.Fatalf("dry-run report wrong: %+v", rep)
	}
	if rep.Tmp.Orphans != 1 {
		t.Fatalf("orphans=%d want 1", rep.Tmp.Orphans)
	}
	if !exists(filepath.Join(tmp, ".tmp-orphan")) {
		t.Fatalf("dry-run deleted an orphan")
	}
}

// TestSweepNeverTouchesCASStagingBackup: the report-only classes keep their
// bytes across a real sweep.
func TestSweepNeverTouchesCASStagingBackup(t *testing.T) {
	r := newRoots(t)
	// CAS: one referenced blob, one orphan blob (ref removed).
	src := filepath.Join(t.TempDir(), "blob.txt")
	touch(t, src, "blob content")
	sha, _, _, err := cas.Put(r, src, "", "keep-ref")
	if err != nil {
		t.Fatal(err)
	}
	orphan := filepath.Join(t.TempDir(), "orphan.bin")
	touch(t, orphan, "orphan content")
	osha, _, _, err := cas.Put(r, orphan, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(r.Shared, "data", "refs", "keep-ref.json")); err != nil {
		t.Fatal(err)
	}
	// Staging: one promoted generation (also a release) + one stale.
	staging := filepath.Join(r.Sys, "var", "integrations", "staging")
	touch(t, filepath.Join(staging, "gen-promoted", "payload"), "p")
	touch(t, filepath.Join(staging, "gen-stale", "payload"), "s")
	releases := filepath.Join(r.Sys, "var", "integrations", "releases")
	touch(t, filepath.Join(releases, "gen-promoted", "payload"), "p")
	// Backup evidence.
	touch(t, filepath.Join(r.Sys, "var", "backup", "rollback-x", "config.toml"), "cfg")
	// Orphans to sweep.
	tmp := filepath.Join(r.Sys, TmpRel)
	touch(t, filepath.Join(tmp, ".tmp-orphan"), "x")

	sharedBefore, _, err := TreeSHA(r.Shared)
	if err != nil {
		t.Fatal(err)
	}
	backupBefore, _, err := TreeSHA(filepath.Join(r.Sys, "var", "backup"))
	if err != nil {
		t.Fatal(err)
	}
	genBefore, _, err := TreeSHA(filepath.Join(r.Sys, "var", "integrations"))
	if err != nil {
		t.Fatal(err)
	}

	rep, err := Collect(r, true)
	if err != nil {
		t.Fatal(err)
	}
	if rep.CAS.Blobs != 2 || rep.CAS.Referenced != 0 || rep.CAS.Unreferenced != 2 {
		t.Fatalf("cas report wrong: %+v", rep.CAS)
	}
	if rep.CAS.UnreferencedBytes <= 0 {
		t.Fatalf("unreferenced bytes not accounted: %+v", rep.CAS)
	}
	if rep.Staging.Total != 2 || rep.Staging.Stale != 1 || rep.Staging.Releases != 1 {
		t.Fatalf("staging report wrong: %+v", rep.Staging)
	}
	if rep.Releases.Total != 1 || rep.Releases.Retired != 0 {
		t.Fatalf("releases report wrong: %+v", rep.Releases)
	}
	if rep.Backup.Entries != 1 || rep.Backup.Bytes == 0 {
		t.Fatalf("backup report wrong: %+v", rep.Backup)
	}
	if rep.Deleted != 1 {
		t.Fatalf("deleted=%d want 1 (only the tmp orphan)", rep.Deleted)
	}
	// CAS blobs and refs still on disk (never deleted).
	if !exists(cas.BlobPath(r, sha)) || !exists(cas.BlobPath(r, osha)) {
		t.Fatalf("CAS blob deleted")
	}
	sharedAfter, _, err := TreeSHA(r.Shared)
	if err != nil {
		t.Fatal(err)
	}
	if sharedBefore != sharedAfter {
		t.Fatalf("shared domain mutated by gc")
	}
	backupAfter, _, err := TreeSHA(filepath.Join(r.Sys, "var", "backup"))
	if err != nil {
		t.Fatal(err)
	}
	if backupBefore != backupAfter {
		t.Fatalf("backup dir mutated by gc")
	}
	genAfter, _, err := TreeSHA(filepath.Join(r.Sys, "var", "integrations"))
	if err != nil {
		t.Fatal(err)
	}
	if genBefore != genAfter {
		t.Fatalf("integrations (staging/releases) mutated by gc")
	}
}

// TestTreeSHAIsStableAndSensitive: the zero-deletion proof helper is
// deterministic and reacts to content changes.
func TestTreeSHAIsStableAndSensitive(t *testing.T) {
	d := t.TempDir()
	touch(t, filepath.Join(d, "a.txt"), "a")
	touch(t, filepath.Join(d, "sub", "b.txt"), "b")
	s1, n1, err := TreeSHA(d)
	if err != nil {
		t.Fatal(err)
	}
	s2, _, err := TreeSHA(d)
	if err != nil {
		t.Fatal(err)
	}
	if s1 != s2 || n1 != 2 {
		t.Fatalf("TreeSHA not stable: %s %s %d", s1, s2, n1)
	}
	skipped, _, err := TreeSHA(d, "sub")
	if err != nil {
		t.Fatal(err)
	}
	if skipped == s1 {
		t.Fatalf("exclude had no effect")
	}
	touch(t, filepath.Join(d, "c.txt"), "c")
	s3, _, err := TreeSHA(d)
	if err != nil {
		t.Fatal(err)
	}
	if s3 == s1 {
		t.Fatalf("TreeSHA did not notice a new file")
	}
}

// TreeSHA moved from gc.go (3D): production code has zero callers;
// the gate-style tree-sum proof is a test-only concern (audit 3A P3-A6).
// TreeSHA hashes the file tree under root (path + content) so a caller can
// prove "nothing was deleted" across a gc run. Excludes are relative subtrees.
// The sum method is fixed and documented: sorted "relpath\x00sha256(content)\n"
// lines fed into one sha256 (same discipline as the gate baselines).
func TreeSHA(rootDir string, excludes ...string) (string, int, error) {
	var rels []string
	err := filepath.WalkDir(rootDir, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		rel, rerr := filepath.Rel(rootDir, p)
		if rerr != nil {
			return nil
		}
		for _, ex := range excludes {
			if rel == ex || strings.HasPrefix(rel, ex+string(os.PathSeparator)) {
				if d.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
		}
		if d.IsDir() {
			return nil
		}
		rels = append(rels, rel)
		return nil
	})
	if err != nil {
		return "", 0, err
	}
	sort.Strings(rels)
	h := sha256.New()
	for _, rel := range rels {
		f, oerr := os.Open(filepath.Join(rootDir, rel))
		if oerr != nil {
			return "", 0, oerr
		}
		ch := sha256.New()
		_, cerr := io.Copy(ch, f)
		f.Close()
		if cerr != nil {
			return "", 0, cerr
		}
		fmt.Fprintf(h, "%s\x00%s\n", rel, hex.EncodeToString(ch.Sum(nil)))
	}
	return hex.EncodeToString(h.Sum(nil)), len(rels), nil
}
