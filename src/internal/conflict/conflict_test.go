package conflict

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"testing"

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

// peerRecord writes a second machine's record file (single writer per file,
// exactly how two devices would each own their own).
func peerRecord(t *testing.T, r *root.Roots, mid, path, baseSHA, curSHA, seenAt string) {
	t.Helper()
	rec := MachineRecord{Schema: "1", MachineID: mid, UpdatedAt: seenAt,
		Docs: map[string]*DocRef{path: {Path: path, SHA256: curSHA, BaseSHA: baseSHA, Size: 3, SeenAt: seenAt}}}
	b, err := json.MarshalIndent(rec, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(BaseDir(r), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(BaseDir(r), mid+".json"), b, 0o600); err != nil {
		t.Fatal(err)
	}
}

func writeDoc(t *testing.T, r *root.Roots, content string) {
	t.Helper()
	p := filepath.Join(r.Shared, "knowledge", "mutable.md")
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestThreeWayConflictIsReportedAndBothSidesKept(t *testing.T) {
	r := newRoots(t)
	writeDoc(t, r, "v1\n")
	ref, err := Record(r, "shared/knowledge/mutable.md", false)
	if err != nil {
		t.Fatal(err)
	}
	base := ref.SHA256

	// a peer started from the same base and wrote its own version
	peerRecord(t, r, "11111111-1111-4111-8111-111111111111", "shared/knowledge/mutable.md", base,
		"2222222222222222222222222222222222222222222222222222222222222222", "2026-12-13T00:00:01Z")

	// this machine edited the same doc afterwards
	writeDoc(t, r, "local edit\n")
	if _, err := Record(r, "shared/knowledge/mutable.md", false); err != nil {
		t.Fatal(err)
	}
	rep, err := Scan(r)
	if err != nil {
		t.Fatal(err)
	}
	if rep.Conflicts != 1 {
		t.Fatalf("scan=%+v", rep)
	}
	f := rep.Docs[0]
	if f.Verdict != Conflicted {
		t.Errorf("verdict=%s want CONFLICT", f.Verdict)
	}
	if f.BaseSHA != base {
		t.Errorf("base=%s want %s", f.BaseSHA, base)
	}
	if len(f.Values) != 2 {
		t.Errorf("distinct values=%v want 2", f.Values)
	}
	// nothing was overwritten: the local file still holds our edit
	got, err := os.ReadFile(filepath.Join(r.Shared, "knowledge", "mutable.md"))
	if err != nil || string(got) != "local edit\n" {
		t.Errorf("local content changed: %q %v", got, err)
	}
	// and the base is preserved for the next round (no silent rebase)
	if f.Action == "none" {
		t.Errorf("conflict must carry an explicit action")
	}
}

func TestSingleSidedChangeIsNotAConflict(t *testing.T) {
	r := newRoots(t)
	writeDoc(t, r, "v1\n")
	ref, err := Record(r, "shared/knowledge/mutable.md", false)
	if err != nil {
		t.Fatal(err)
	}
	peerRecord(t, r, "33333333-3333-4333-8333-333333333333", "shared/knowledge/mutable.md",
		ref.SHA256, ref.SHA256, "2026-12-13T00:00:01Z")
	rep, err := Scan(r)
	if err != nil {
		t.Fatal(err)
	}
	if rep.Conflicts != 0 || rep.Clean != 1 {
		t.Errorf("scan=%+v want clean", rep)
	}
	writeDoc(t, r, "only I edited\n")
	if _, err := Record(r, "shared/knowledge/mutable.md", false); err != nil {
		t.Fatal(err)
	}
	rep, err = Scan(r)
	if err != nil {
		t.Fatal(err)
	}
	if rep.Conflicts != 0 || rep.Changed != 1 {
		t.Errorf("scan=%+v want changed=1", rep)
	}
}

func TestSyncConflictFilesDetectedAndPreserved(t *testing.T) {
	r := newRoots(t)
	p := filepath.Join(r.Shared, "knowledge", "note.sync-conflict-20261213-000000-PEERID.md")
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte("peer copy\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	files, err := Find(r)
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 1 {
		t.Fatalf("files=%+v", files)
	}
	dir, n, err := Backup(r)
	if err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Errorf("backed up %d", n)
	}
	if _, err := os.Stat(p); err != nil {
		t.Errorf("original was removed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "shared", "knowledge", "note.sync-conflict-20261213-000000-PEERID.md")); err != nil {
		t.Errorf("backup copy missing: %v", err)
	}
	// detection is stable: the artifact is still listed afterwards
	again, err := Find(r)
	if err != nil || len(again) != 1 {
		t.Errorf("find after backup=%v err=%v", again, err)
	}
}

// TestScanMissingLocalFileIsGraceful locks in graceful degradation: when this
// machine's copy of a recorded doc has vanished out-of-band, Scan must not
// panic and must not fabricate a conflict (a deletion is not a content split).
func TestScanMissingLocalFileIsGraceful(t *testing.T) {
	r := newRoots(t)
	writeDoc(t, r, "v1\n")
	ref, err := Record(r, "shared/knowledge/mutable.md", false)
	if err != nil {
		t.Fatal(err)
	}
	peerRecord(t, r, "44444444-4444-4444-8444-444444444444", "shared/knowledge/mutable.md",
		ref.SHA256, ref.SHA256, "2026-12-13T00:00:01Z")
	if err := os.Remove(filepath.Join(r.Shared, "knowledge", "mutable.md")); err != nil {
		t.Fatal(err)
	}
	rep, err := Scan(r) // must not panic on the missing local file
	if err != nil {
		t.Fatal(err)
	}
	if rep.Conflicts != 0 {
		t.Errorf("missing local file must not fabricate a conflict: %+v", rep)
	}
}
