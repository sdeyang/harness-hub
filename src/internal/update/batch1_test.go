package update

// Phase-2 batch-1 regression tests: AppendHistory corruption handling,
// CompareSemver/BumpType panic-safety on hostile remote tags, backupState
// failure propagation. Written against the audited defects; they must fail
// on the pre-fix code and pass after the fix.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// ---------------------------------------------------------------------------
// AppendHistory
// ---------------------------------------------------------------------------

func TestAppendHistoryMissingThenAppend(t *testing.T) {
	r, _ := fixtureRoot(t)
	ents, err := ReadHistory(r)
	if err != nil || len(ents) != 0 {
		t.Fatalf("fresh root: ReadHistory = %v, %v; want empty, nil", ents, err)
	}
	if err := AppendHistory(r, HistoryEntry{Operation: "stage", Result: "STAGED"}); err != nil {
		t.Fatalf("first append: %v", err)
	}
	if err := AppendHistory(r, HistoryEntry{Operation: "apply", Result: "ACTIVATED"}); err != nil {
		t.Fatalf("second append: %v", err)
	}
	ents, err = ReadHistory(r)
	if err != nil {
		t.Fatalf("read after append: %v", err)
	}
	if len(ents) != 2 || ents[0].Operation != "stage" || ents[1].Result != "ACTIVATED" {
		t.Fatalf("history = %+v; want 2 entries in append order", ents)
	}
}

func TestAppendHistoryEmptyFileIsTreatedAsEmpty(t *testing.T) {
	r, _ := fixtureRoot(t)
	p := HistoryPath(r)
	if err := os.WriteFile(p, []byte(""), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := AppendHistory(r, HistoryEntry{Operation: "apply", Result: "ACTIVATED"}); err != nil {
		t.Fatalf("append onto empty file must succeed: %v", err)
	}
	ents, err := ReadHistory(r)
	if err != nil || len(ents) != 1 {
		t.Fatalf("history after append onto empty file: %v, %v; want 1 entry", ents, err)
	}
}

func TestAppendHistoryCorruptReturnsErrorAndPreservesFile(t *testing.T) {
	r, _ := fixtureRoot(t)
	p := HistoryPath(r)
	corrupt := `{"not": "an array"`
	if err := os.WriteFile(p, []byte(corrupt), 0o600); err != nil {
		t.Fatal(err)
	}
	err := AppendHistory(r, HistoryEntry{Operation: "apply", Result: "ACTIVATED"})
	if err == nil {
		t.Fatal("corrupt history file must return an error, not silently reset the log")
	}
	raw, rerr := os.ReadFile(p)
	if rerr != nil {
		t.Fatal(rerr)
	}
	if string(raw) != corrupt {
		t.Fatalf("corrupt file must be left byte-identical, got %q", raw)
	}
}

func TestAppendHistoryWriteFailureKeepsOriginalIntact(t *testing.T) {
	r, _ := fixtureRoot(t)
	p := HistoryPath(r)
	original, err := json.Marshal([]HistoryEntry{{Operation: "stage", Result: "STAGED"}})
	if err != nil {
		t.Fatal(err)
	}
	original = append(original, '\n')
	if err := os.WriteFile(p, original, 0o600); err != nil {
		t.Fatal(err)
	}
	stateDir := filepath.Dir(p)
	if err := os.Chmod(stateDir, 0o500); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(stateDir, 0o755)

	if err := AppendHistory(r, HistoryEntry{Operation: "apply", Result: "ACTIVATED"}); err == nil {
		t.Fatal("append with unwritable state dir must return an error")
	}
	raw, rerr := os.ReadFile(p)
	if rerr != nil {
		t.Fatal(rerr)
	}
	if string(raw) != string(original) {
		t.Fatalf("original history must stay intact on write failure, got %q", raw)
	}
}

// ---------------------------------------------------------------------------
// CompareSemver / BumpType
// ---------------------------------------------------------------------------

func TestCompareSemverValidBehaviorPreserved(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{
		{"0.9.2", "0.10.0", -1},
		{"0.10.0", "0.9.2", 1},
		{"v1.2.3", "1.2.3", 0},
		{"1.2.3+build9", "1.2.3", 0},
		{"v0.9.2-s4", "0.9.2", 0}, // existing semantics: suffix digits ignored
		{"1.2.3", "1.2.4", -1},
		{"2.0.0", "1.99.99", 1},
	}
	for _, c := range cases {
		if got := CompareSemver(c.a, c.b); got != c.want {
			t.Errorf("CompareSemver(%q, %q) = %d, want %d", c.a, c.b, got, c.want)
		}
	}
}

func TestCompareSemverHostileTagsNoPanic(t *testing.T) {
	// Remote GitHub tags are attacker-influenced input: none of these may panic.
	hostile := []string{
		"", "v", "x", "1..2", "0.9.-rc", "a.b.c", "1.2.3.4.5",
		"99999999999999999999999999999", strings.Repeat("9", 4096),
		"-.-.-", "0-1-2", "1.-.2", "..", "v-", "0.9.2\u0000rc",
		"release/2026-01-01", "v1.x", "1.2.x",
	}
	for _, a := range hostile {
		for _, b := range hostile {
			got := CompareSemver(a, b)
			if got < -1 || got > 1 {
				t.Fatalf("CompareSemver(%q, %q) = %d; want -1/0/1", a, b, got)
			}
		}
	}
	// Digit-less segments must compare as 0, never crash.
	if got := CompareSemver("x", "1"); got != -1 {
		t.Errorf(`CompareSemver("x","1") = %d, want -1`, got)
	}
	if got := CompareSemver("", "0.0.0"); got != 0 {
		t.Errorf(`CompareSemver("","0.0.0") = %d, want 0`, got)
	}
}

func TestBumpTypeHostileTagsNoPanic(t *testing.T) {
	hostile := []string{"", "v", "x", "1..2", "a.b.c", "99999999999999999999999999", "-.-.-", "1.2.x"}
	for _, cur := range hostile {
		for _, tgt := range hostile {
			switch got := BumpType(cur, tgt); got {
			case "NONE", "MAJOR", "MINOR", "PATCH":
			default:
				t.Fatalf("BumpType(%q, %q) = %q; want NONE/MAJOR/MINOR/PATCH", cur, tgt, got)
			}
		}
	}
	if got := BumpType("1.2.3", "x"); got != "MAJOR" {
		t.Errorf(`BumpType("1.2.3","x") = %q, want MAJOR`, got)
	}
	if got := BumpType("0.2.3", "0.x.4"); got != "MINOR" {
		t.Errorf(`BumpType("0.2.3","0.x.4") = %q, want MINOR`, got)
	}
}

// ---------------------------------------------------------------------------
// backupState
// ---------------------------------------------------------------------------

func TestBackupStateNormal(t *testing.T) {
	r, _ := fixtureRoot(t)
	dir, err := backupState(r, "test-component")
	if err != nil {
		t.Fatalf("backupState: %v", err)
	}
	if _, err := os.Stat(dir); err != nil {
		t.Fatalf("backup dir missing: %v", err)
	}
	raw, err := os.ReadFile(filepath.Join(dir, "pointer-state.json"))
	if err != nil {
		t.Fatalf("pointer-state.json: %v", err)
	}
	var state map[string]string
	if err := json.Unmarshal(raw, &state); err != nil {
		t.Fatalf("pointer-state.json unparseable: %v", err)
	}
	if state["current_target"] != "ABSENT" {
		t.Errorf("pointer-state current_target = %q, want ABSENT", state["current_target"])
	}
	if state["component_id"] != "test-component" {
		t.Errorf("pointer-state component_id = %q, want test-component", state["component_id"])
	}
	mraw, err := os.ReadFile(filepath.Join(dir, "manifest.lock.toml"))
	if err != nil {
		t.Fatalf("manifest.lock.toml missing from backup: %v", err)
	}
	if !strings.Contains(string(mraw), "test-component") {
		t.Error("manifest backup does not contain the manifest content")
	}
}

func TestBackupStateManifestUnreadableIsError(t *testing.T) {
	r, _ := fixtureRoot(t)
	m := filepath.Join(r.Sys, "integrations", "manifest.lock.toml")
	if err := os.Chmod(m, 0o000); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(m, 0o644)
	if _, err := backupState(r, "test-component"); err == nil {
		t.Fatal("unreadable manifest must fail the backup, not silently skip it")
	}
}

func TestBackupStateMissingManifestIsLegal(t *testing.T) {
	r, _ := fixtureRoot(t)
	m := filepath.Join(r.Sys, "integrations", "manifest.lock.toml")
	if err := os.Remove(m); err != nil {
		t.Fatal(err)
	}
	dir, err := backupState(r, "test-component")
	if err != nil {
		t.Fatalf("missing manifest is a legal pre-init state, backup must succeed: %v", err)
	}
	raw, err := os.ReadFile(filepath.Join(dir, "pointer-state.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), "ABSENT") {
		t.Error("pointer-state must record manifest absence")
	}
}

func TestBackupStateBackupRootNotWritable(t *testing.T) {
	r, _ := fixtureRoot(t)
	b := filepath.Join(r.Sys, "var", "backup")
	if err := os.Chmod(b, 0o500); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(b, 0o755)
	if _, err := backupState(r, "test-component"); err == nil {
		t.Fatal("unwritable backup root must return an error")
	}
}

func TestBackupStateToWriteFailureKeepsExistingBackupIntact(t *testing.T) {
	r, _ := fixtureRoot(t)
	// An older, complete backup must never be damaged by a later failing run.
	old := filepath.Join(r.Sys, "var", "backup", "apply-old-complete")
	if err := os.MkdirAll(old, 0o700); err != nil {
		t.Fatal(err)
	}
	good := `{"component_id":"test-component","current_target":"ABSENT"}`
	oldFile := filepath.Join(old, "pointer-state.json")
	if err := os.WriteFile(oldFile, []byte(good), 0o600); err != nil {
		t.Fatal(err)
	}
	// A backup dir whose writes all fail (read-only directory).
	bad := filepath.Join(r.Sys, "var", "backup", "apply-new-fail")
	if err := os.MkdirAll(bad, 0o500); err != nil {
		t.Fatal(err)
	}
	if err := backupStateTo(r, "test-component", bad); err == nil {
		t.Fatal("writes into a read-only dir must return an error")
	}
	raw, err := os.ReadFile(oldFile)
	if err != nil {
		t.Fatalf("existing backup damaged: %v", err)
	}
	if string(raw) != good {
		t.Fatalf("existing backup content changed: %q", raw)
	}
}
