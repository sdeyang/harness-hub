package skillpipe

// Phase-2 batch-2 regression tests: symlink non-follow on untrusted source
// trees (audit 06 H1), .adopt.json FromPath boundary (audit 06 M9),
// Import/Adopt failure cleanup (audit 06 M7).

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// ---------------------------------------------------------------------------
// H1: filesUnder must never list (and Import/Adopt never read) symlinks
// ---------------------------------------------------------------------------

func TestImportSkipsSymlinkedFileInSkill(t *testing.T) {
	r := mkRoots(t)
	outside := filepath.Join(t.TempDir(), "private-key.pem")
	if err := os.WriteFile(outside, []byte("TOPSECRET-PRIVATE-KEY\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	src := t.TempDir()
	dir := mkSkillRet(t, src, "alpha", "body")
	if err := os.MkdirAll(filepath.Join(dir, "references"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(dir, "references", "leak.txt")); err != nil {
		t.Fatal(err)
	}
	if err := Import(r, src, "testbox/hermes/main", false, io.Discard); err != nil {
		t.Fatalf("import with symlink in source: %v", err)
	}
	dest := filepath.Join(r.Shared, "agents", "testbox", "hermes", "main", "skills", "alpha")
	if _, err := os.Stat(filepath.Join(dest, "SKILL.md")); err != nil {
		t.Fatalf("regular skill content must import: %v", err)
	}
	entries, err := os.ReadDir(filepath.Join(dest, "references"))
	if err == nil {
		for _, e := range entries {
			if e.Name() == "leak.txt" {
				t.Fatal("symlinked file was imported — content of an arbitrary host file entered the synced shared domain")
			}
		}
	}
	// The secret must not appear anywhere under the hub root.
	if leaked := grepTree(t, r.Root, "TOPSECRET-PRIVATE-KEY"); leaked != "" {
		t.Fatalf("secret leaked into hub root at %s", leaked)
	}
}

func TestImportSkipsSymlinkedDirInSkill(t *testing.T) {
	r := mkRoots(t)
	outside := filepath.Join(t.TempDir(), "etcdir")
	if err := os.MkdirAll(outside, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(outside, "shadow"), []byte("TOPSECRET-SHADOW\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	src := t.TempDir()
	dir := mkSkillRet(t, src, "beta", "body")
	if err := os.Symlink(outside, filepath.Join(dir, "refs")); err != nil {
		t.Fatal(err)
	}
	if err := Import(r, src, "testbox/hermes/main", false, io.Discard); err != nil {
		t.Fatalf("import with symlinked dir in source: %v", err)
	}
	if leaked := grepTree(t, r.Root, "TOPSECRET-SHADOW"); leaked != "" {
		t.Fatalf("symlinked directory content leaked into hub root at %s", leaked)
	}
}

func TestAdoptSkipsSymlinkedFile(t *testing.T) {
	r := mkRoots(t)
	outside := filepath.Join(t.TempDir(), "priv")
	if err := os.WriteFile(outside, []byte("TOPSECRET-ADOPT\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	srcDir := treeSkill(t, r, "testbox/hermes/agent-a", "gamma", "body")
	if err := os.MkdirAll(filepath.Join(srcDir, "ref"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(srcDir, "ref", "leak.txt")); err != nil {
		t.Fatal(err)
	}
	if _, err := Adopt(r, "testbox/hermes/agent-a", "gamma", "testbox/hermes/agent-b", false, io.Discard); err != nil {
		t.Fatalf("adopt: %v", err)
	}
	if leaked := grepTree(t, r.Root, "TOPSECRET-ADOPT"); leaked != "" {
		t.Fatalf("adopt followed a symlink; secret landed at %s", leaked)
	}
}

// ---------------------------------------------------------------------------
// M9: AdoptCheck must treat .adopt.json as untrusted input
// ---------------------------------------------------------------------------

func writeAdoptJSON(t *testing.T, skillsDir string, recs map[string]map[string]any) {
	t.Helper()
	b, err := json.Marshal(map[string]any{"records": recs})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(skillsDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(skillsDir, ".adopt.json"), b, 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestAdoptCheckRejectsPathEscapes(t *testing.T) {
	r := mkRoots(t)
	canary := filepath.Join(t.TempDir(), "canary.txt")
	if err := os.WriteFile(canary, []byte("TOPSECRET-CANARY\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	relCanary := canary // absolute escape attempt
	skillsDir := filepath.Join(r.Shared, "agents", "testbox", "hermes", "agent-a", "skills")
	// one legitimate record + several hostile ones
	treeSkill(t, r, "testbox/hermes/agent-a", "good", "body")
	sha := shaHex(t, filepath.Join(skillsDir, "good", "SKILL.md"))
	writeAdoptJSON(t, skillsDir, map[string]map[string]any{
		"good": {"name": "good", "from_scope": "testbox/hermes/agent-a",
			"from_path": "good", "skill_md_sha256": sha},
		"multi-dot": {"name": "multi-dot", "from_scope": "testbox/hermes/agent-a",
			"from_path": "../../../../../" + strings.TrimPrefix(canary, "/"), "skill_md_sha256": "x"},
		"abs": {"name": "abs", "from_scope": "testbox/hermes/agent-a",
			"from_path": relCanary, "skill_md_sha256": "x"},
		"empty": {"name": "empty", "from_scope": "testbox/hermes/agent-a",
			"from_path": "", "skill_md_sha256": "x"},
		"dotdot-inside": {"name": "dotdot-inside", "from_scope": "testbox/hermes/agent-a",
			"from_path": "good/../../../../../etc/passwd", "skill_md_sha256": "x"},
	})
	lines, err := AdoptCheck(r)
	if err != nil {
		t.Fatalf("AdoptCheck must not hard-fail on hostile records: %v", err)
	}
	byName := map[string]AdoptCheckLine{}
	for _, l := range lines {
		byName[l.Name] = l
	}
	if l, ok := byName["good"]; !ok || l.Status != "CURRENT" {
		t.Fatalf("legitimate record must still be reported CURRENT, got %+v", byName["good"])
	}
	for _, hostile := range []string{"multi-dot", "abs", "empty", "dotdot-inside"} {
		l, ok := byName[hostile]
		if !ok {
			t.Fatalf("hostile record %q missing from report", hostile)
		}
		if l.Status != "INVALID" {
			t.Fatalf("hostile record %q status = %q, want INVALID", hostile, l.Status)
		}
	}
}

func TestAdoptCheckRejectsSymlinkEscape(t *testing.T) {
	r := mkRoots(t)
	outside := filepath.Join(t.TempDir(), "out")
	if err := os.MkdirAll(filepath.Join(outside, "linkskill"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(outside, "linkskill", "SKILL.md"), []byte("TOPSECRET-LINK\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	skillsDir := filepath.Join(r.Shared, "agents", "testbox", "hermes", "agent-a", "skills")
	if err := os.MkdirAll(skillsDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(outside, "linkskill"), filepath.Join(skillsDir, "evil")); err != nil {
		t.Fatal(err)
	}
	writeAdoptJSON(t, skillsDir, map[string]map[string]any{
		"evil": {"name": "evil", "from_scope": "testbox/hermes/agent-a",
			"from_path": "evil", "skill_md_sha256": "x"},
	})
	lines, err := AdoptCheck(r)
	if err != nil {
		t.Fatalf("AdoptCheck: %v", err)
	}
	for _, l := range lines {
		if l.Name == "evil" && l.Status != "INVALID" {
			t.Fatalf("symlink-escaping record status = %q, want INVALID", l.Status)
		}
	}
}

// ---------------------------------------------------------------------------
// M7: failure mid-write must not leave a half skill (permanent REJECT trap)
// ---------------------------------------------------------------------------

func TestAdoptMidFailureCleansUpNewSkill(t *testing.T) {
	r := mkRoots(t)
	srcDir := treeSkill(t, r, "testbox/hermes/agent-a", "delta", "body")
	refDir := filepath.Join(srcDir, "references")
	if err := os.MkdirAll(refDir, 0o700); err != nil {
		t.Fatal(err)
	}
	second := filepath.Join(refDir, "b.md")
	if err := os.WriteFile(second, []byte("second\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	// SKILL.md (first in sorted order) writes fine; b.md becomes unreadable.
	if err := os.Chmod(second, 0o000); err != nil {
		t.Fatal(err)
	}

	res, err := Adopt(r, "testbox/hermes/agent-a", "delta", "testbox/hermes/agent-b", false, io.Discard)
	if err == nil {
		os.Chmod(second, 0o600)
		t.Fatal("adopt must fail when a source file is unreadable")
	}
	if res.Status == "WROTE" {
		t.Fatal("failed adopt must not report WROTE")
	}
	dst := filepath.Join(r.Shared, "agents", "testbox", "hermes", "agent-b", "skills", "delta")
	if _, err := os.Stat(dst); !os.IsNotExist(err) {
		os.Chmod(second, 0o600)
		t.Fatalf("half-adopted skill left behind at %s (collision gate would REJECT the name forever)", dst)
	}
	// After the transient failure clears, a retry must succeed fully.
	if err := os.Chmod(second, 0o600); err != nil {
		t.Fatal(err)
	}
	// After the transient failure clears, a retry must succeed fully.
	if _, err := Adopt(r, "testbox/hermes/agent-a", "delta", "testbox/hermes/agent-b", false, io.Discard); err != nil {
		t.Fatalf("retry after transient failure: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dst, "references", "b.md")); err != nil {
		t.Fatalf("retry did not complete the skill: %v", err)
	}
}

func TestImportMidFailureCleansUpNewSkill(t *testing.T) {
	r := mkRoots(t)
	src := t.TempDir()
	dir := mkSkillRet(t, src, "eps", "body")
	refDir := filepath.Join(dir, "references")
	if err := os.MkdirAll(refDir, 0o700); err != nil {
		t.Fatal(err)
	}
	second := filepath.Join(refDir, "b.md")
	if err := os.WriteFile(second, []byte("second\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(second, 0o000); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(second, 0o600)

	if err := Import(r, src, "testbox/hermes/main", false, io.Discard); err == nil {
		t.Fatal("import must fail when a source file is unreadable")
	}
	dest := filepath.Join(r.Shared, "agents", "testbox", "hermes", "main", "skills", "eps")
	if _, err := os.Stat(dest); !os.IsNotExist(err) {
		t.Fatalf("half-imported skill left behind at %s", dest)
	}
}

func TestAdoptProvenanceGateBeforeWrites(t *testing.T) {
	r := mkRoots(t)
	treeSkill(t, r, "testbox/hermes/agent-a", "zeta", "body")
	intoDir := filepath.Join(r.Shared, "agents", "testbox", "hermes", "agent-b", "skills")
	if err := os.MkdirAll(intoDir, 0o700); err != nil {
		t.Fatal(err)
	}
	// .adopt.json as a directory: readAdopt fails, adopt must abort with zero writes.
	if err := os.MkdirAll(filepath.Join(intoDir, ".adopt.json"), 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := Adopt(r, "testbox/hermes/agent-a", "zeta", "testbox/hermes/agent-b", false, io.Discard); err == nil {
		t.Fatal("unreadable provenance file must block adopt")
	}
	if _, err := os.Stat(filepath.Join(intoDir, "zeta")); !os.IsNotExist(err) {
		t.Fatal("adopt must not write bodies when the provenance file is unreadable")
	}
}

// helpers

func mkSkillRet(t *testing.T, dir, name, body string) string {
	t.Helper()
	d := filepath.Join(dir, name)
	if err := os.MkdirAll(d, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(d, "SKILL.md"), []byte("---\nname: "+name+"\n---\n"+body+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return d
}

func shaHex(t *testing.T, p string) string {
	t.Helper()
	s, err := sha256File(p)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func grepTree(t *testing.T, rootDir, needle string) string {
	t.Helper()
	var found string
	filepath.Walk(rootDir, func(p string, fi os.FileInfo, err error) error {
		if err != nil || found != "" || fi.IsDir() || !fi.Mode().IsRegular() {
			return nil
		}
		b, rerr := os.ReadFile(p)
		if rerr == nil && strings.Contains(string(b), needle) {
			found = p
		}
		return nil
	})
	return found
}
