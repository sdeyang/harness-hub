package update

// Phase-2 batch-4 regression tests (REMAINING B group):
//  - smoke-failure recovery must never report success when the pointer
//    restore itself failed (task red line),
//  - AppendHistory call sites must surface failures in the returned report,
//  - dirHash must hash CONTENT, and snapshotUserData must distinguish
//    absent / unreadable / real change.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"hub/internal/root"
)

func chmodRestore(t *testing.T, dir string, mode os.FileMode) {
	t.Helper()
	if err := os.Chmod(dir, mode); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(dir, 0o755) })
}

// --- Task 1: smoke recovery red line ---

func TestSmokeRecoveryFailureNotReportedRolledBack(t *testing.T) {
	r, _ := fixtureRoot(t)
	seedPreviousGeneration(t, r, "old-gen")
	writeApproval(t, r, "test-component")

	integrations := filepath.Dir(CurrentPath(r))
	report, err := Apply(r, "test-component", ApplyOptions{
		SmokeFn: func(*root.Roots) bool {
			// After step 13 promoted and switched current, make the pointer
			// directory read-only: the step-14 restore must fail.
			chmodRestore(t, integrations, 0o500)
			return false
		},
	})
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	if report.Result == "ROLLED_BACK" {
		t.Fatalf("RED LINE: pointer restore failed yet result reports ROLLED_BACK: %s", report.Detail)
	}
	if report.Result != "RECOVERY_FAILED" {
		t.Fatalf("result = %s, want RECOVERY_FAILED (detail: %s)", report.Result, report.Detail)
	}
	if !strings.Contains(report.Detail, "RECOVERY FAILED") {
		t.Fatalf("detail must name the recovery failure: %s", report.Detail)
	}
}

func TestSmokeRecoverySucceedsStillRolledBack(t *testing.T) {
	r, _ := fixtureRoot(t)
	seedPreviousGeneration(t, r, "old-gen")
	writeApproval(t, r, "test-component")
	report, err := Apply(r, "test-component", ApplyOptions{
		SmokeFn: func(*root.Roots) bool { return false },
	})
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	if report.Result != "ROLLED_BACK" {
		t.Fatalf("healthy recovery must keep ROLLED_BACK, got %s (%s)", report.Result, report.Detail)
	}
	link, err := os.Readlink(CurrentPath(r))
	if err != nil || filepath.Base(link) != "old-gen" {
		t.Fatalf("current must be restored to old-gen, link=%q err=%v", link, err)
	}
}

func TestSmokeRolledBackLockMarkerFailureWarns(t *testing.T) {
	r, _ := fixtureRoot(t)
	seedPreviousGeneration(t, r, "old-gen")
	writeApproval(t, r, "test-component")
	report, err := Apply(r, "test-component", ApplyOptions{
		SmokeFn: func(*root.Roots) bool {
			// Pointer restore is fine; make every release dir read-only so
			// the rolled-back lock marker write fails (auxiliary error).
			matches, _ := filepath.Glob(filepath.Join(ReleasesRoot(r), "*"))
			for _, m := range matches {
				chmodRestore(t, m, 0o500)
			}
			return false
		},
	})
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	if report.Result != "ROLLED_BACK" {
		t.Fatalf("recovery succeeded, result must stay ROLLED_BACK, got %s", report.Result)
	}
	if !strings.Contains(report.Detail, "marker write failed") {
		t.Fatalf("auxiliary lock failure must be diagnosable in Detail: %s", report.Detail)
	}
}

// --- Task 2: AppendHistory call sites ---

func TestApplyHistoryFailureWarnsInDetail(t *testing.T) {
	r, _ := fixtureRoot(t)
	writeApproval(t, r, "test-component")
	state := filepath.Dir(HistoryPath(r))
	report, err := Apply(r, "test-component", ApplyOptions{
		SmokeFn: func(*root.Roots) bool {
			chmodRestore(t, state, 0o500)
			return true
		},
	})
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	if report.Result != "ACTIVATED" {
		t.Fatalf("activation itself succeeded; result = %s", report.Result)
	}
	if !strings.Contains(report.Detail, "history append failed") {
		t.Fatalf("history append failure must be diagnosable in Detail, got: %s", report.Detail)
	}
}

func TestStageHistoryFailureWarnsInNotes(t *testing.T) {
	r, _ := fixtureRoot(t)
	chmodRestore(t, filepath.Dir(HistoryPath(r)), 0o500)
	res, err := Stage(r, "test-component", StageOptions{})
	if err != nil {
		t.Fatalf("stage: %v", err)
	}
	if !strings.Contains(res.Notes, "history append failed") {
		t.Fatalf("stage history failure must be diagnosable in Notes, got: %q", res.Notes)
	}
}

func TestRollbackHistoryFailureWarnsInDetail(t *testing.T) {
	r, _ := fixtureRoot(t)
	seedPreviousGeneration(t, r, "old-gen")
	// Rollback resolves the target from history (audit 01 H-2): the seeded
	// generation must appear as ACTIVATED for a previous to exist.
	if err := AppendHistory(r, HistoryEntry{
		TimestampUTC: "2026-12-01T00:00:00Z", Operation: "apply",
		ComponentID: "test-component", Generation: "old-gen", Result: "ACTIVATED",
	}); err != nil {
		t.Fatal(err)
	}
	writeApproval(t, r, "test-component")
	if _, err := Apply(r, "test-component", ApplyOptions{
		SmokeFn: func(*root.Roots) bool { return true },
	}); err != nil {
		t.Fatal(err)
	}
	chmodRestore(t, filepath.Dir(HistoryPath(r)), 0o500)
	res, err := Rollback(r, RollbackOptions{})
	if err != nil {
		t.Fatalf("rollback: %v", err)
	}
	if !strings.Contains(res.Detail, "history append failed") {
		t.Fatalf("rollback history failure must be diagnosable in Detail, got: %s", res.Detail)
	}
}

func TestSelfUpdateHistoryFailureWarnsInDetail(t *testing.T) {
	r, _ := fixtureRoot(t)
	chmodRestore(t, filepath.Dir(HistoryPath(r)), 0o500)
	res, err := SelfUpdate(r, true)
	if err != nil {
		t.Fatalf("self-update: %v", err)
	}
	if !strings.Contains(res.Detail, "history append failed") {
		t.Fatalf("self-update history failure must be diagnosable in Detail, got: %s", res.Detail)
	}
}

// --- Task 3: dirHash content + snapshot tri-state ---

func TestDirHashContentSensitive(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "a.md")
	if err := os.WriteFile(target, []byte("one"), 0o644); err != nil {
		t.Fatal(err)
	}
	h1, err := dirHash(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(target, []byte("two"), 0o644); err != nil {
		t.Fatal(err)
	}
	h2, err := dirHash(dir)
	if err != nil {
		t.Fatal(err)
	}
	if h1 == h2 {
		t.Fatal("RED: content changed, path unchanged — path-only hash misses user-data corruption (audit 01 C-4)")
	}
}

func TestDirHashUnreadableSubdirIsError(t *testing.T) {
	dir := t.TempDir()
	sub := filepath.Join(dir, "sub")
	if err := os.MkdirAll(filepath.Join(sub, "deep"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sub, "deep", "x.md"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	chmodRestore(t, sub, 0o000)
	if _, err := dirHash(dir); err == nil {
		t.Fatal("unreadable subtree must be an explicit error, not a hash missing that subtree")
	}
}

func TestDirHashUnreadableFileIsError(t *testing.T) {
	dir := t.TempDir()
	f := filepath.Join(dir, "secret.md")
	if err := os.WriteFile(f, []byte("s"), 0o644); err != nil {
		t.Fatal(err)
	}
	chmodRestore(t, f, 0o000)
	if _, err := dirHash(dir); err == nil {
		t.Fatal("unreadable file must be an explicit error, not silently skipped from the hash")
	}
}

func TestSnapshotUserDataAbsentVsUnreadable(t *testing.T) {
	r, _ := fixtureRoot(t)
	mem := filepath.Join(r.Shared, "memory")
	if err := os.RemoveAll(mem); err != nil {
		t.Fatal(err)
	}
	s, err := snapshotUserData(r)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(s, "absent") {
		t.Fatalf("legitimately missing dir must snapshot as absent, got %q", s)
	}
	if err := os.MkdirAll(mem, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(mem, "m.md"), []byte("m"), 0o644); err != nil {
		t.Fatal(err)
	}
	chmodRestore(t, mem, 0o000)
	if _, err := snapshotUserData(r); err == nil {
		t.Fatal("unreadable user-data dir must be an explicit error, never recorded as absent (false-positive 'preserved')")
	}
}

func TestSnapshotUserDataContentChangeDetected(t *testing.T) {
	r, _ := fixtureRoot(t)
	kn := filepath.Join(r.Shared, "knowledge")
	if err := os.MkdirAll(kn, 0o755); err != nil {
		t.Fatal(err)
	}
	f := filepath.Join(kn, "x.md")
	if err := os.WriteFile(f, []byte("original"), 0o644); err != nil {
		t.Fatal(err)
	}
	s1, err := snapshotUserData(r)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(f, []byte("corrupted in place"), 0o644); err != nil {
		t.Fatal(err)
	}
	s2, err := snapshotUserData(r)
	if err != nil {
		t.Fatal(err)
	}
	if s1 == s2 {
		t.Fatal("in-place user-data corruption between snapshots must change the snapshot")
	}
}
