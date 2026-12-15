package hubinit

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"hub/internal/config"
	"hub/internal/root"
)

func setupFake(t *testing.T) (*root.Roots, string) {
	t.Helper()
	hubRoot := t.TempDir()
	if err := os.MkdirAll(filepath.Join(hubRoot, "hub"), 0o755); err != nil {
		t.Fatal(err)
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("HUB_ROOT", "")
	r, err := root.ResolveRoot(hubRoot)
	if err != nil {
		t.Fatal(err)
	}
	return r, home
}

func TestInitThenIdempotent(t *testing.T) {
	r, home := setupFake(t)
	if err := Run(r, os.Stdout, false); err != nil {
		t.Fatalf("first init: %v", err)
	}

	// layout
	if st, err := os.Stat(r.Shared); err != nil || st.Mode().Perm() != 0o700 {
		t.Errorf("shared mode wrong: %v %v", st, err)
	}
	for _, p := range []string{
		filepath.Join(r.Sys, ".git"),
		filepath.Join(r.Shared, ".git"),
		filepath.Join(r.Sys, ".gitignore"),
		filepath.Join(r.Shared, ".gitignore"),
		config.HubConfigPath(r.Sys),
		config.MachinePath(r.Sys),
		filepath.Join(home, ".config", "hub", "config.toml"),
		filepath.Join(r.Shared, "skills"),
		filepath.Join(r.Shared, "README.md"),
	} {
		if _, err := os.Stat(p); err != nil {
			t.Errorf("missing after init: %s", p)
		}
	}
	link := filepath.Join(home, ".local", "bin", "hub")
	if tgt, err := os.Readlink(link); err != nil || tgt != filepath.Join(r.Sys, "dist", "bin", "hub") {
		t.Errorf("bin symlink wrong: %q %v", tgt, err)
	}
	id1, err := config.MachineID(r.Sys)
	if err != nil {
		t.Fatalf("machine id: %v", err)
	}

	// second run: no changes, same machine-id
	var buf bytes.Buffer
	if err := Run(r, &buf, false); err != nil {
		t.Fatalf("second init: %v", err)
	}
	if !strings.Contains(buf.String(), "no changes") {
		t.Errorf("second init reported changes:\n%s", buf.String())
	}
	id2, err := config.MachineID(r.Sys)
	if err != nil || id1 != id2 {
		t.Errorf("machine-id changed: %q -> %q (%v)", id1, id2, err)
	}
	if _, err := os.Lstat(link); err != nil {
		t.Errorf("bin symlink removed on second run")
	}
}

func TestInitFixesSharedPerms(t *testing.T) {
	r, _ := setupFake(t)
	if err := os.MkdirAll(r.Shared, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := Run(r, os.Stdout, false); err != nil {
		t.Fatal(err)
	}
	if st, _ := os.Stat(r.Shared); st.Mode().Perm() != 0o700 {
		t.Errorf("shared perms=%o want 700", st.Mode().Perm())
	}
}

func TestInitKeepsExistingUserConfig(t *testing.T) {
	r, home := setupFake(t)
	up := filepath.Join(home, ".config", "hub", "config.toml")
	if err := os.MkdirAll(filepath.Dir(up), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(up, []byte("root = \"/somewhere/else\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := Run(r, os.Stdout, false); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(up)
	if !strings.Contains(string(b), "/somewhere/else") {
		t.Errorf("existing user config was overwritten: %q", b)
	}
}

func TestInitCreatesSyncTemplateAndIsIdempotent(t *testing.T) {
	r, _ := setupFake(t)
	if err := Run(r, os.Stdout, false); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(r.Sys, "integrations", "hub-syncignore.template")
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatalf("init must materialize the sync template: %v", err)
	}
	if !strings.Contains(string(b), ".git/") {
		t.Error("template must exclude .git/")
	}
	first := string(b)
	if err := Run(r, os.Stdout, false); err != nil {
		t.Fatal(err)
	}
	b2, _ := os.ReadFile(p)
	if string(b2) != first {
		t.Error("second init rewrote the template")
	}
}
