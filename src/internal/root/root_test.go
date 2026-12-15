package root

import (
	"os"
	"path/filepath"
	"testing"
)

func fakeRoot(t *testing.T) string {
	t.Helper()
	d := t.TempDir()
	if err := os.MkdirAll(filepath.Join(d, "hub"), 0o755); err != nil {
		t.Fatal(err)
	}
	return d
}

func TestPriority(t *testing.T) {
	r1, r2, r3 := fakeRoot(t), fakeRoot(t), fakeRoot(t)
	home := t.TempDir()
	if err := os.MkdirAll(filepath.Join(home, ".config", "hub"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, ".config", "hub", "config.toml"),
		[]byte("schema = 1\nroot = \""+r3+"\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	t.Setenv("HUB_ROOT", r2)

	// 1. flag wins over env and config
	got, err := ResolveRoot(r1)
	if err != nil || got.Root != r1 || got.Source != SourceFlag {
		t.Fatalf("flag stage: %v %+v", err, got)
	}
	// 2. env wins over config
	got, err = ResolveRoot("")
	if err != nil || got.Root != r2 || got.Source != SourceEnv {
		t.Fatalf("env stage: %v %+v", err, got)
	}
	// 3. config wins over default
	t.Setenv("HUB_ROOT", "")
	got, err = ResolveRoot("")
	if err != nil || got.Root != r3 || got.Source != SourceConfig {
		t.Fatalf("config stage: %v %+v", err, got)
	}
	// 4. default when nothing else (point the compiled default at a fake root)
	old := DefaultRoot
	defer func() { DefaultRoot = old }()
	DefaultRoot = r1
	if err := os.Remove(filepath.Join(home, ".config", "hub", "config.toml")); err != nil {
		t.Fatal(err)
	}
	got, err = ResolveRoot("")
	if err != nil || got.Root != r1 || got.Source != SourceDefault {
		t.Fatalf("default stage: %v %+v", err, got)
	}
}

func TestNonPrimaryNoConfigErrors(t *testing.T) {
	old := DefaultRoot
	defer func() { DefaultRoot = old }()
	DefaultRoot = "/nonexistent-hub-default-for-test"
	t.Setenv("HOME", t.TempDir())
	t.Setenv("HUB_ROOT", "")
	if _, err := ResolveRoot(""); err == nil {
		t.Fatal("expected error on machine without any local config")
	}
}

func TestFlagRootMissingOrInvalid(t *testing.T) {
	if _, err := ResolveRoot("/definitely/not/here"); err == nil {
		t.Fatal("expected error for missing --root")
	}
	d := t.TempDir() // exists but has no hub/ subdir
	if _, err := ResolveRoot(d); err == nil {
		t.Fatal("expected error for root without hub/ subdir")
	}
}

func TestProjectPaths(t *testing.T) {
	r := &Roots{Root: "/x", Sys: "/x/hub", Shared: "/x/shared", Projects: "/x/projects"}
	for _, bad := range []string{"", "..", "../evil", "A bad", "a/b", ".hidden"} {
		if _, err := r.ProjectRoot(bad); err == nil {
			t.Errorf("expected reject for name %q", bad)
		}
	}
	p, err := r.ProjectRepo("demo1")
	if err != nil || p != "/x/projects/demo1/repo" {
		t.Errorf("ProjectRepo: %q %v", p, err)
	}
	if p, err := r.ProjectData("demo1"); err != nil || p != "/x/projects/demo1/data" {
		t.Errorf("ProjectData: %q %v", p, err)
	}
	if p, err := r.ProjectVar("demo1"); err != nil || p != "/x/projects/demo1/var" {
		t.Errorf("ProjectVar: %q %v", p, err)
	}
}
