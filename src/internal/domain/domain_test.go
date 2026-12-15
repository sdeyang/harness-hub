package domain

import (
	"os"
	"path/filepath"
	"testing"

	"hub/internal/root"
)

func setupRoot(t *testing.T) *root.Roots {
	t.Helper()
	base := t.TempDir()
	r := &root.Roots{
		Root:     base,
		Sys:      filepath.Join(base, "hub"),
		Shared:   filepath.Join(base, "shared"),
		Projects: filepath.Join(base, "projects"),
	}
	for _, d := range []string{"hub/docs", "hub/var", "hub/src", "shared/memory", "shared/skills", "shared/agents/m1/h1/a1/skills", "shared/data", "projects/demo1/repo", "projects/demo1/data"} {
		if err := os.MkdirAll(filepath.Join(base, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return r
}

func TestAllowedWrites(t *testing.T) {
	r := setupRoot(t)
	ok := []struct {
		kind Kind
		path string
	}{
		{KindProjectSrc, filepath.Join(r.Projects, "demo1/repo/main.go")},
		{KindProjectData, filepath.Join(r.Projects, "demo1/data/blob.bin")},
		{KindGlobalMemory, filepath.Join(r.Shared, "memory/note.md")},
		{KindSkill, filepath.Join(r.Shared, "skills/x/SKILL.md")},
		{KindSkill, filepath.Join(r.Shared, "agents/m1/h1/a1/skills/x/SKILL.md")},
		{KindCAS, filepath.Join(r.Shared, "data/ab/cd/abcd1234")},
		{KindSystemDoc, filepath.Join(r.Sys, "docs/DESIGN.md")},
		{KindSystemVar, filepath.Join(r.Sys, "var/tmp/x")},
	}
	for _, c := range ok {
		if _, _, err := CheckWritePath(r, c.kind, c.path); err != nil {
			t.Errorf("should allow %s %s: %v", c.kind, c.path, err)
		}
	}
}

func TestCrossDomainRejections(t *testing.T) {
	r := setupRoot(t)
	rejected := []struct {
		kind Kind
		path string
	}{
		// project source into hub system domain
		{KindProjectSrc, filepath.Join(r.Sys, "docs/evil.go")},
		{KindProjectSrc, filepath.Join(r.Shared, "x.go")},
		// project-private data into shared domain
		{KindProjectData, filepath.Join(r.Shared, "memory/private.md")},
		{KindProjectData, filepath.Join(r.Sys, "var/private.bin")},
		// global memory into projects domain
		{KindGlobalMemory, filepath.Join(r.Projects, "demo1/data/mem.md")},
		{KindGlobalMemory, filepath.Join(r.Sys, "docs/mem.md")},
		// skills into project repo
		{KindSkill, filepath.Join(r.Projects, "demo1/repo/skills/x.md")},
		// tree scope with a missing segment (machine/harness only)
		{KindSkill, filepath.Join(r.Shared, "agents/x/y/skills/x.md")},
		// tree scope with an extra segment (four before skills)
		{KindSkill, filepath.Join(r.Shared, "agents/x/y/z/w/skills/x.md")},
		// tree scope written two levels deep without the skills segment
		{KindSkill, filepath.Join(r.Shared, "agents/x/y/z/notes.md")},
		// anything directly at root level
		{KindSystemDoc, filepath.Join(r.Root, "top.md")},
		// outside HUB_ROOT entirely
		{KindSystemDoc, "/etc/passwd"},
		// project kind without a project name segment
		{KindProjectSrc, filepath.Join(r.Projects, "repo/x.go")},
	}
	for _, c := range rejected {
		if _, _, err := CheckWritePath(r, c.kind, c.path); err == nil {
			t.Errorf("should reject %s %s", c.kind, c.path)
		}
	}
}

func TestSymlinkEscapeRejected(t *testing.T) {
	r := setupRoot(t)
	link := filepath.Join(r.Shared, "memory", "link-out")
	if err := os.Symlink("/etc", link); err != nil {
		t.Fatal(err)
	}
	if _, _, err := CheckWritePath(r, KindGlobalMemory, filepath.Join(link, "newnote")); err == nil {
		t.Error("expected symlink escape rejection")
	}
	// also escaping via projects/<n>/data link
	link2 := filepath.Join(r.Projects, "demo1", "data", "escape")
	if err := os.Symlink("/tmp", link2); err != nil {
		t.Fatal(err)
	}
	if _, _, err := CheckWritePath(r, KindProjectData, filepath.Join(link2, "x")); err == nil {
		t.Error("expected symlink escape rejection in project data")
	}
}

func TestUnknownKind(t *testing.T) {
	r := setupRoot(t)
	if _, _, err := CheckWritePath(r, Kind("bogus"), filepath.Join(r.Shared, "x")); err == nil {
		t.Error("expected unknown kind error")
	}
}
