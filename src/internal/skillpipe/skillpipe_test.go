package skillpipe

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"hub/internal/root"
)

// mkRoots builds a throwaway hub root with a machine.toml (hostname=testbox)
// and an empty three-level tree. Fixture dirs are recreated per test, so a
// previous run can never pollute the next one.
func mkRoots(t *testing.T) *root.Roots {
	t.Helper()
	base := t.TempDir()
	for _, d := range []string{"hub/etc", "shared/skills", "shared/agents", "projects"} {
		if err := os.MkdirAll(filepath.Join(base, d), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	toml := "created_at = \"2026-12-14T00:00:00Z\"\nhostname = \"testbox\"\nmachine_id = \"00000000-0000-4000-8000-000000000000\"\nschema = \"1\"\n"
	if err := os.WriteFile(filepath.Join(base, "hub", "etc", "machine.toml"), []byte(toml), 0o600); err != nil {
		t.Fatal(err)
	}
	return &root.Roots{Root: base, Sys: filepath.Join(base, "hub"), Shared: filepath.Join(base, "shared"), Projects: filepath.Join(base, "projects")}
}

func mkSkill(t *testing.T, dir, name, body string) {
	t.Helper()
	d := filepath.Join(dir, name)
	if err := os.MkdirAll(d, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(d, "SKILL.md"), []byte("---\nname: "+name+"\n---\n"+body+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
}

// treeSkill writes a skill directly into a tree scope.
func treeSkill(t *testing.T, r *root.Roots, scope, name, body string) string {
	t.Helper()
	dir := filepath.Join(r.Shared, "agents", scope, "skills")
	mkSkill(t, dir, name, body)
	return filepath.Join(dir, name)
}

func TestMachineNameAndDefaultScope(t *testing.T) {
	r := mkRoots(t)
	if got := MachineName(r); got != "testbox" {
		t.Fatalf("MachineName = %q, want testbox", got)
	}
	sc, err := DefaultScope(r)
	if err != nil {
		t.Fatal(err)
	}
	if sc.String() != "testbox/hermes/default" {
		t.Fatalf("DefaultScope = %q", sc)
	}
}

func TestMachineNameMissing(t *testing.T) {
	r := mkRoots(t)
	if err := os.Remove(filepath.Join(r.Sys, "etc", "machine.toml")); err != nil {
		t.Fatal(err)
	}
	if got := MachineName(r); got != "" {
		t.Fatalf("want empty machine name, got %q", got)
	}
	if _, err := DefaultScope(r); err == nil {
		t.Fatal("expected DefaultScope to fail without machine.toml")
	}
}

func TestParseScope(t *testing.T) {
	if sc, err := parseScope("m/h/a"); err != nil || sc.String() != "m/h/a" {
		t.Fatalf("valid scope rejected: %v %+v", err, sc)
	}
	for _, bad := range []string{"m/h", "m/h/a/x", "m//a", "m/h/../a", "/h/a"} {
		if _, err := parseScope(bad); err == nil {
			t.Errorf("expected rejection of %q", bad)
		}
	}
}

func TestImportIntoTreeDefaultScope(t *testing.T) {
	r := mkRoots(t)
	from := t.TempDir()
	mkSkill(t, from, "alpha", "A v1")
	if err := Import(r, from, "", false, io.Discard); err != nil {
		t.Fatalf("import new: %v", err)
	}
	// idempotent identical re-import
	if err := Import(r, from, "", false, io.Discard); err != nil {
		t.Fatalf("idempotent import: %v", err)
	}
	b, err := os.ReadFile(filepath.Join(r.Shared, "agents", "testbox", "hermes", "default", "skills", "alpha", "SKILL.md"))
	if err != nil {
		t.Fatal(err)
	}
	if string(b) != "---\nname: alpha\n---\nA v1\n" {
		t.Fatalf("bad content: %q", b)
	}
}

func TestImportIntoExplicitScope(t *testing.T) {
	r := mkRoots(t)
	from := t.TempDir()
	mkSkill(t, from, "beta", "B")
	if err := Import(r, from, "m2/h2/a2", false, io.Discard); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(r.Shared, "agents", "m2", "h2", "a2", "skills", "beta", "SKILL.md")); err != nil {
		t.Fatalf("skill not in explicit scope: %v", err)
	}
	if _, err := os.Stat(filepath.Join(r.Shared, "agents", "testbox", "hermes", "default", "skills", "beta")); !os.IsNotExist(err) {
		t.Fatal("explicit scope leaked into default scope")
	}
}

func TestRejectSameScopeDifferentContent(t *testing.T) {
	r := mkRoots(t)
	srcA := t.TempDir()
	srcB := t.TempDir()
	mkSkill(t, srcA, "hello", "from A")
	mkSkill(t, srcB, "hello", "from B")
	if err := Import(r, srcA, "s/h/a", false, io.Discard); err != nil {
		t.Fatal(err)
	}
	if err := Import(r, srcB, "s/h/a", false, io.Discard); err == nil {
		t.Fatal("expected rejection of same-scope same-name different-content skill")
	}
	b, _ := os.ReadFile(filepath.Join(r.Shared, "agents", "s", "h", "a", "skills", "hello", "SKILL.md"))
	if string(b) != "---\nname: hello\n---\nfrom A\n" {
		t.Fatalf("content was overwritten: %q", b)
	}
}

func TestRejectSameScopeDifferentFileSet(t *testing.T) {
	r := mkRoots(t)
	srcA := t.TempDir()
	srcB := t.TempDir()
	mkSkill(t, srcA, "hello", "same")
	mkSkill(t, srcB, "hello", "same")
	if err := os.WriteFile(filepath.Join(srcB, "hello", "extra.md"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := Import(r, srcA, "s/h/a", false, io.Discard); err != nil {
		t.Fatal(err)
	}
	if err := Import(r, srcB, "s/h/a", false, io.Discard); err == nil {
		t.Fatal("expected rejection on differing file set")
	}
}

func TestCrossScopeSameNameIsNotACollision(t *testing.T) {
	r := mkRoots(t)
	srcA := t.TempDir()
	srcB := t.TempDir()
	mkSkill(t, srcA, "shared-name", "from A")
	mkSkill(t, srcB, "shared-name", "from B")
	if err := Import(r, srcA, "m1/h/a", false, io.Discard); err != nil {
		t.Fatalf("first scope import: %v", err)
	}
	if err := Import(r, srcB, "m2/h/a", false, io.Discard); err != nil {
		t.Fatalf("cross-scope same name must not be rejected: %v", err)
	}
	groups, err := Duplicates(r)
	if err != nil {
		t.Fatal(err)
	}
	if len(groups) != 1 || groups[0].Name != "shared-name" || len(groups[0].Scopes) != 2 {
		t.Fatalf("unexpected duplicates: %+v", groups)
	}
	// both bodies intact
	for _, scope := range []string{"m1/h/a", "m2/h/a"} {
		b, err := os.ReadFile(filepath.Join(r.Shared, "agents", scope, "skills", "shared-name", "SKILL.md"))
		if err != nil {
			t.Fatal(err)
		}
		if len(b) == 0 {
			t.Fatalf("empty body in %s", scope)
		}
	}
}

func TestRuntimeStateExcludedFromSkillFiles(t *testing.T) {
	r := mkRoots(t)
	d := treeSkill(t, r, "m/h/a", "rt", "body")
	for _, p := range []string{".usage.json", ".curator_ledger.jsonl", ".curator_state", ".bundled_manifest", ".locks/x.lock", ".hub/taps.json", "__pycache__/mod.pyc", "byte.pyc", ".SKILL.md.lock"} {
		full := filepath.Join(d, p)
		if err := os.MkdirAll(filepath.Dir(full), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte("runtime"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	infos, err := List(r)
	if err != nil {
		t.Fatal(err)
	}
	if len(infos) != 1 {
		t.Fatalf("want 1 skill, got %+v", infos)
	}
	if infos[0].Files != 1 {
		t.Fatalf("runtime state counted as skill files: %+v", infos[0])
	}
	// a staging copy carrying the same runtime state must not collide
	from := t.TempDir()
	mkSkill(t, from, "rt", "body")
	for _, p := range []string{".usage.json", "__pycache__/mod.pyc"} {
		full := filepath.Join(from, "rt", p)
		if err := os.MkdirAll(filepath.Dir(full), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte("runtime"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := Import(r, from, "m/h/a", false, io.Discard); err != nil {
		t.Fatalf("runtime state must not trigger a collision: %v", err)
	}
}

func TestListUnionTreeAndLegacy(t *testing.T) {
	r := mkRoots(t)
	treeSkill(t, r, "m2/h/a", "zed", "z")
	treeSkill(t, r, "m1/h/a", "abc", "a")
	mkSkill(t, filepath.Join(r.Shared, "skills"), "legacy-one", "l")
	infos, err := List(r)
	if err != nil {
		t.Fatal(err)
	}
	if len(infos) != 3 {
		t.Fatalf("want tree+legacy union of 3, got %+v", infos)
	}
	// stable order: scope then name
	for i := 1; i < len(infos); i++ {
		if infos[i-1].Scope > infos[i].Scope || (infos[i-1].Scope == infos[i].Scope && infos[i-1].Name > infos[i].Name) {
			t.Fatalf("unstable order at %d: %+v", i, infos)
		}
	}
	var legacy, tree int
	for _, in := range infos {
		if in.Scope == LegacyScope {
			legacy++
			if in.Path != filepath.Join("shared", "skills", "legacy-one") {
				t.Fatalf("legacy path = %q", in.Path)
			}
		} else {
			tree++
			if in.Machine == "" || in.Harness == "" || in.Agent == "" {
				t.Fatalf("tree scope fields empty: %+v", in)
			}
		}
	}
	if legacy != 1 || tree != 2 {
		t.Fatalf("legacy=%d tree=%d", legacy, tree)
	}
}

func TestListEmptyReturnsArrayNotNull(t *testing.T) {
	r := mkRoots(t)
	infos, err := List(r)
	if err != nil {
		t.Fatal(err)
	}
	if infos == nil {
		t.Fatal("List returned nil slice")
	}
	b, _ := json.Marshal(infos)
	if string(b) != "[]" {
		t.Fatalf("empty List marshals to %s, want []", b)
	}
	problems, err := Verify(r)
	if err != nil {
		t.Fatal(err)
	}
	if problems == nil {
		t.Fatal("Verify returned nil slice")
	}
	pb, _ := json.Marshal(problems)
	if string(pb) != "[]" {
		t.Fatalf("empty Verify marshals to %s, want []", pb)
	}
}

func TestVerifyProblemsCarryScope(t *testing.T) {
	r := mkRoots(t)
	treeSkill(t, r, "m/h/a", "good", "x")
	d := filepath.Join(r.Shared, "agents", "m", "h", "a", "skills", "broken")
	if err := os.MkdirAll(d, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(d, "SKILL.md"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	problems, err := Verify(r)
	if err != nil {
		t.Fatal(err)
	}
	if len(problems) != 1 || problems[0] != "m/h/a/broken: empty SKILL.md" {
		t.Fatalf("unexpected problems: %v", problems)
	}
}

func TestAgentSkillRoots(t *testing.T) {
	r := mkRoots(t)
	treeSkill(t, r, "m2/h/a", "x", "1")
	treeSkill(t, r, "m1/h/a", "x", "1")
	treeSkill(t, r, "m1/h/b", "x", "1")
	// an agent dir without a skills/ subdir must not be reported
	if err := os.MkdirAll(filepath.Join(r.Shared, "agents", "m1", "h", "noskills"), 0o700); err != nil {
		t.Fatal(err)
	}
	scopes, err := AgentSkillRoots(r)
	if err != nil {
		t.Fatal(err)
	}
	if len(scopes) != 3 {
		t.Fatalf("want 3 scopes, got %+v", scopes)
	}
	want := []string{"m1/h/a", "m1/h/b", "m2/h/a"}
	for i, s := range scopes {
		if s.String() != want[i] {
			t.Fatalf("scope %d = %q, want %q", i, s, want[i])
		}
	}
}

func TestDryRunWritesNothing(t *testing.T) {
	r := mkRoots(t)
	from := t.TempDir()
	mkSkill(t, from, "newone", "x")
	if err := Import(r, from, "m/h/a", true, io.Discard); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(r.Shared, "agents", "m", "h", "a", "skills", "newone")); !os.IsNotExist(err) {
		t.Fatal("dry-run wrote something")
	}
}

// Hermes skill trees nest skills under category directories; a single-level
// scan would miss them.
func TestNestedCategorySkills(t *testing.T) {
	r := mkRoots(t)
	treeSkill(t, r, "m/h/a", "cat1/deep-skill", "nested")
	treeSkill(t, r, "m/h/a", "top-skill", "flat")
	infos, err := List(r)
	if err != nil {
		t.Fatal(err)
	}
	if len(infos) != 2 {
		t.Fatalf("want 2 skills (nested+flat), got %+v", infos)
	}
	names := []string{infos[0].Name, infos[1].Name}
	want := []string{"cat1/deep-skill", "top-skill"}
	for i := range want {
		if names[i] != want[i] {
			t.Fatalf("name %d = %q, want %q", i, names[i], want[i])
		}
	}
	problems, err := Verify(r)
	if err != nil {
		t.Fatal(err)
	}
	if len(problems) != 0 {
		t.Fatalf("category dir reported as problem: %v", problems)
	}
}

// .archive holds retired skill bodies: kept in git, not active skills.
func TestArchiveExcludedFromSkills(t *testing.T) {
	r := mkRoots(t)
	treeSkill(t, r, "m/h/a", "live", "x")
	treeSkill(t, r, "m/h/a", ".archive/retired", "old")
	infos, err := List(r)
	if err != nil {
		t.Fatal(err)
	}
	if len(infos) != 1 || infos[0].Name != "live" {
		t.Fatalf(".archive leaked into List: %+v", infos)
	}
	problems, err := Verify(r)
	if err != nil {
		t.Fatal(err)
	}
	if len(problems) != 0 {
		t.Fatalf(".archive reported as problem: %v", problems)
	}
}

func TestVerifyReportsOrphanDir(t *testing.T) {
	r := mkRoots(t)
	treeSkill(t, r, "m/h/a", "good", "x")
	if err := os.MkdirAll(filepath.Join(r.Shared, "agents", "m", "h", "a", "skills", "halfbuilt"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(r.Shared, "agents", "m", "h", "a", "skills", "halfbuilt", "notes.txt"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	problems, err := Verify(r)
	if err != nil {
		t.Fatal(err)
	}
	if len(problems) != 1 || problems[0] != "m/h/a/halfbuilt: missing SKILL.md" {
		t.Fatalf("unexpected problems: %v", problems)
	}
}

// --- S4: adopt ---

func sha256sumFile(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

func readAdoptFile(t *testing.T, r *root.Roots, scope string) map[string]adoptRecord {
	t.Helper()
	recs, err := readAdopt(filepath.Join(r.Shared, "agents", scope, "skills"))
	if err != nil {
		t.Fatal(err)
	}
	return recs
}

func TestAdoptCrossScopeCopiesAndRecords(t *testing.T) {
	r := mkRoots(t)
	src := treeSkill(t, r, "m1/h/a", "x", "body v1")
	before := sha256sumFile(t, filepath.Join(src, "SKILL.md"))
	res, err := Adopt(r, "m1/h/a", "x", "m2/h/b", false, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	if res.Status != "WROTE" {
		t.Fatalf("status = %q, want WROTE", res.Status)
	}
	dst := filepath.Join(r.Shared, "agents", "m2", "h", "b", "skills", "x", "SKILL.md")
	if sha256sumFile(t, dst) != before {
		t.Fatal("adopted copy differs from source")
	}
	if sha256sumFile(t, filepath.Join(src, "SKILL.md")) != before {
		t.Fatal("source bytes changed (adopt must copy, never move)")
	}
	recs := readAdoptFile(t, r, "m2/h/b")
	rec, ok := recs["x"]
	if !ok {
		t.Fatalf("no provenance record: %+v", recs)
	}
	if rec.Name != "x" || rec.FromScope != "m1/h/a" || rec.FromPath != "x" ||
		rec.SkillMDSha256 != before || rec.Files != 1 || rec.Bytes <= 0 || rec.AdoptedAt == "" {
		t.Fatalf("record incomplete: %+v", rec)
	}
	if _, err := time.Parse(time.RFC3339, rec.AdoptedAt); err != nil {
		t.Fatalf("adopted_at not RFC3339: %v", err)
	}
}

func TestAdoptCategoryPathKeepsRelativeFromPath(t *testing.T) {
	r := mkRoots(t)
	treeSkill(t, r, "m1/h/a", "creative/foo", "nested")
	if _, err := Adopt(r, "m1/h/a", "creative/foo", "m2/h/b", false, io.Discard); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(r.Shared, "agents", "m2", "h", "b", "skills", "creative", "foo", "SKILL.md")); err != nil {
		t.Fatalf("category skill not adopted: %v", err)
	}
	rec := readAdoptFile(t, r, "m2/h/b")["creative/foo"]
	if rec.FromPath != "creative/foo" {
		t.Fatalf("from_path = %q, want creative/foo", rec.FromPath)
	}
}

func TestAdoptSkipIdenticalRefreshesRecordRejectsDifferent(t *testing.T) {
	r := mkRoots(t)
	treeSkill(t, r, "m1/h/a", "x", "same")
	if _, err := Adopt(r, "m1/h/a", "x", "m2/h/b", false, io.Discard); err != nil {
		t.Fatal(err)
	}
	// identical re-adopt: SKIP, record refreshed (new adopted_at)
	first := readAdoptFile(t, r, "m2/h/b")["x"]
	time.Sleep(1100 * time.Millisecond) // RFC3339 second resolution
	res, err := Adopt(r, "m1/h/a", "x", "m2/h/b", false, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	if res.Status != "SKIP" {
		t.Fatalf("status = %q, want SKIP", res.Status)
	}
	second := readAdoptFile(t, r, "m2/h/b")["x"]
	if second.AdoptedAt <= first.AdoptedAt {
		t.Fatalf("record not refreshed: %q <= %q", second.AdoptedAt, first.AdoptedAt)
	}
	// different content: REJECT, target untouched
	treeSkill(t, r, "m3/h/c", "x", "different")
	dstBefore := sha256sumFile(t, filepath.Join(r.Shared, "agents", "m2", "h", "b", "skills", "x", "SKILL.md"))
	if _, err := Adopt(r, "m3/h/c", "x", "m2/h/b", false, io.Discard); err == nil {
		t.Fatal("expected REJECT on different content")
	} else if !strings.Contains(err.Error(), "REJECT") {
		t.Fatalf("error not a REJECT: %v", err)
	}
	if sha256sumFile(t, filepath.Join(r.Shared, "agents", "m2", "h", "b", "skills", "x", "SKILL.md")) != dstBefore {
		t.Fatal("REJECT overwrote target content")
	}
}

func TestAdoptCheckCurrentStaleMissing(t *testing.T) {
	r := mkRoots(t)
	treeSkill(t, r, "m1/h/a", "x", "v1")
	treeSkill(t, r, "m1/h/a", "y", "v1")
	if _, err := Adopt(r, "m1/h/a", "x", "m2/h/b", false, io.Discard); err != nil {
		t.Fatal(err)
	}
	if _, err := Adopt(r, "m1/h/a", "y", "m2/h/b", false, io.Discard); err != nil {
		t.Fatal(err)
	}
	lines, err := AdoptCheck(r)
	if err != nil {
		t.Fatal(err)
	}
	if len(lines) != 2 {
		t.Fatalf("want 2 lines, got %+v", lines)
	}
	for _, l := range lines {
		if l.Status != "CURRENT" {
			t.Fatalf("fresh adopt not CURRENT: %+v", lines)
		}
	}
	// stale x: modify source SKILL.md
	srcX := filepath.Join(r.Shared, "agents", "m1", "h", "a", "skills", "x", "SKILL.md")
	if err := os.WriteFile(srcX, []byte("---\nname: x\n---\nv2 CHANGED\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	lines, err = AdoptCheck(r)
	if err != nil {
		t.Fatal(err)
	}
	var stale *AdoptCheckLine
	for i := range lines {
		if lines[i].Name == "x" {
			stale = &lines[i]
		}
	}
	if stale == nil || stale.Status != "STALE" || stale.Recorded == stale.Now || len(stale.Now) != 64 {
		t.Fatalf("x not STALE with differing sha: %+v", lines)
	}
	// missing y: delete source; record and target must survive
	if err := os.RemoveAll(filepath.Join(r.Shared, "agents", "m1", "h", "a", "skills", "y")); err != nil {
		t.Fatal(err)
	}
	lines, err = AdoptCheck(r)
	if err != nil {
		t.Fatal(err)
	}
	var miss *AdoptCheckLine
	for i := range lines {
		if lines[i].Name == "y" {
			miss = &lines[i]
		}
	}
	if miss == nil || miss.Status != "MISSING" {
		t.Fatalf("y not MISSING: %+v", lines)
	}
	if _, err := os.Stat(filepath.Join(r.Shared, "agents", "m2", "h", "b", "skills", "y", "SKILL.md")); err != nil {
		t.Fatal("MISSING deleted the adopted target")
	}
	if _, ok := readAdoptFile(t, r, "m2/h/b")["y"]; !ok {
		t.Fatal("MISSING deleted the provenance record")
	}
}

func TestAdoptDryRunZeroWrite(t *testing.T) {
	r := mkRoots(t)
	treeSkill(t, r, "m1/h/a", "x", "v1")
	res, err := Adopt(r, "m1/h/a", "x", "m9/h/z", true, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	if res.Status != "DRY-RUN" {
		t.Fatalf("status = %q, want DRY-RUN", res.Status)
	}
	if _, err := os.Stat(filepath.Join(r.Shared, "agents", "m9")); !os.IsNotExist(err) {
		t.Fatal("dry-run wrote the target scope")
	}
	if _, err := os.Stat(filepath.Join(r.Shared, "agents", "m2", "h", "b", "skills", ".adopt.json")); !os.IsNotExist(err) {
		t.Fatal("dry-run wrote a provenance record")
	}
}

func TestAdoptFileNotCountedAsSkill(t *testing.T) {
	r := mkRoots(t)
	treeSkill(t, r, "m1/h/a", "x", "v1")
	before, err := List(r)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Adopt(r, "m1/h/a", "x", "m2/h/b", false, io.Discard); err != nil {
		t.Fatal(err)
	}
	after, err := List(r)
	if err != nil {
		t.Fatal(err)
	}
	if len(after) != len(before)+1 {
		t.Fatalf("List count %d -> %d (want +1 for the adopted copy only)", len(before), len(after))
	}
	for _, in := range after {
		if in.Name == ".adopt.json" {
			t.Fatal(".adopt.json counted as a skill")
		}
	}
	problems, err := Verify(r)
	if err != nil {
		t.Fatal(err)
	}
	if len(problems) != 0 {
		t.Fatalf(".adopt.json caused verify problems: %v", problems)
	}
}

func TestAdoptCheckEmptyRootsArrayNotNull(t *testing.T) {
	r := mkRoots(t)
	treeSkill(t, r, "m1/h/a", "x", "v1") // scope exists, no .adopt.json anywhere
	lines, err := AdoptCheck(r)
	if err != nil {
		t.Fatal(err)
	}
	if lines == nil {
		t.Fatal("AdoptCheck returned nil slice")
	}
	b, _ := json.Marshal(lines)
	if string(b) != "[]" {
		t.Fatalf("empty AdoptCheck marshals to %s, want []", b)
	}
	// empty (zero-byte) record file behaves the same
	if err := os.WriteFile(filepath.Join(r.Shared, "agents", "m1", "h", "a", "skills", ".adopt.json"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	lines, err = AdoptCheck(r)
	if err != nil || len(lines) != 0 {
		t.Fatalf("empty record file: lines=%v err=%v", lines, err)
	}
}

func TestAdoptNegativeCases(t *testing.T) {
	r := mkRoots(t)
	treeSkill(t, r, "m1/h/a", "x", "v1")
	// traversal in the skill name is rejected
	if _, err := Adopt(r, "m1/h/a", "../evil", "m2/h/b", false, io.Discard); err == nil {
		t.Fatal("expected rejection of ../ skill name")
	}
	// missing source is an error
	if _, err := Adopt(r, "m1/h/a", "nosuch", "m2/h/b", false, io.Discard); err == nil {
		t.Fatal("expected error for missing source skill")
	}
	// invalid scope strings are rejected
	if _, err := Adopt(r, "m1/h", "x", "m2/h/b", false, io.Discard); err == nil {
		t.Fatal("expected rejection of 2-segment scope")
	}
	if _, err := Adopt(r, "m1/h/a", "x", "m2/h", false, io.Discard); err == nil {
		t.Fatal("expected rejection of 2-segment into scope")
	}
	// corrupt .adopt.json is an error, never a silent reset
	badDir := filepath.Join(r.Shared, "agents", "m2", "h", "b", "skills")
	if err := os.MkdirAll(badDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(badDir, ".adopt.json"), []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := AdoptCheck(r); err == nil {
		t.Fatal("expected error on corrupt .adopt.json")
	}
	if _, err := Adopt(r, "m1/h/a", "x", "m2/h/b", false, io.Discard); err == nil {
		t.Fatal("expected adopt to fail on corrupt .adopt.json (no silent reset)")
	}
}
