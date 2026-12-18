package project

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"hub/internal/hubinit"
	"hub/internal/root"
)

func setup(t *testing.T) *root.Roots {
	t.Helper()
	hubRoot := t.TempDir()
	if err := os.MkdirAll(filepath.Join(hubRoot, "hub"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", t.TempDir())
	t.Setenv("HUB_ROOT", "")
	r, err := root.ResolveRoot(hubRoot)
	if err != nil {
		t.Fatal(err)
	}
	if err := hubinit.Run(r, os.Stdout, false); err != nil {
		t.Fatal(err)
	}
	return r
}

func TestNewListStatus(t *testing.T) {
	r := setup(t)
	if err := New(r, "demo1", os.Stdout); err != nil {
		t.Fatal(err)
	}
	pr := filepath.Join(r.Projects, "demo1")
	for _, p := range []string{"project.toml", "repo/.git", "repo/AGENTS.md", "repo/.gitignore", "repo/.hub", "data", "var/log", "var/tmp", "var/cache"} {
		if _, err := os.Stat(filepath.Join(pr, p)); err != nil {
			t.Errorf("missing %s: %v", p, err)
		}
	}
	if err := New(r, "demo1", os.Stdout); err == nil {
		t.Error("duplicate new should fail")
	}
	if err := New(r, "../evil", os.Stdout); err == nil {
		t.Error("invalid name should fail")
	}
	list, err := List(r)
	if err != nil || len(list) != 1 || list[0].Name != "demo1" {
		t.Fatalf("list=%v err=%v", list, err)
	}
	var buf bytes.Buffer
	if err := Status(r, "demo1", &buf); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(buf.String(), "demo1") || !strings.Contains(buf.String(), "branch=main") {
		t.Errorf("status output:\n%s", buf.String())
	}
	// .hub ignored, project.toml outside repo tracking
	if err := execCheckIgnore(pr, ".hub"); err != nil {
		t.Errorf(".hub not ignored: %v", err)
	}
}

func execCheckIgnore(pr, path string) error {
	cmd := exec.Command("git", "-C", filepath.Join(pr, "repo"), "check-ignore", path)
	return cmd.Run()
}

func TestAdopt(t *testing.T) {
	r := setup(t)
	src := t.TempDir()
	// build a source repo with nested content
	if err := os.MkdirAll(filepath.Join(src, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(src, "main.go"), []byte("package main\n"), 0o644)
	os.WriteFile(filepath.Join(src, "sub", "lib.go"), []byte("package sub\n"), 0o644)
	if err := gitInitRepo(src); err != nil {
		t.Fatal(err)
	}
	before := treeSnapshot(t, src)

	// dry-run changes nothing
	var buf bytes.Buffer
	if err := Adopt(r, src, "demo2", true, &buf); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(r.Projects, "demo2")); !os.IsNotExist(err) {
		t.Error("dry-run created the target")
	}
	if treeSnapshot(t, src) != before {
		t.Error("dry-run touched the source")
	}

	// real adopt
	if err := Adopt(r, src, "demo2", false, os.Stdout); err != nil {
		t.Fatal(err)
	}
	repo := filepath.Join(r.Projects, "demo2", "repo")
	for _, p := range []string{"main.go", "sub/lib.go", ".gitignore", "AGENTS.md"} {
		if _, err := os.Stat(filepath.Join(repo, p)); err != nil {
			t.Errorf("copied missing %s: %v", p, err)
		}
	}
	// P2-9 contract change: .git (remote URLs, hooks, machine-local config)
	// is deliberately NOT copied into the shared tree.
	if _, err := os.Stat(filepath.Join(repo, ".git")); !os.IsNotExist(err) {
		t.Error(".git was copied into the adopted tree (P2-9 leak)")
	}
	if treeSnapshot(t, src) != before {
		t.Error("adopt modified the source")
	}
	// no overwrite of same-name target
	if err := Adopt(r, src, "demo2", false, os.Stdout); err == nil {
		t.Error("second adopt should fail")
	}
	// P2-9: the adopted tree has no .git, so check-ignore is not applicable;
	// hygiene is the .gitignore FILE content, effective the moment the owner
	// runs git init locally.
	ig, err := os.ReadFile(filepath.Join(r.Projects, "demo2", "repo", ".gitignore"))
	if err != nil || !strings.Contains(string(ig), ".hub") {
		t.Errorf("adopted repo .gitignore must cover .hub: %v content=%q", err, ig)
	}
}

func treeSnapshot(t *testing.T, dir string) string {
	t.Helper()
	var b strings.Builder
	filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(dir, p)
		if d.IsDir() {
			b.WriteString("d " + rel + "\n")
			return nil
		}
		data, _ := os.ReadFile(p)
		b.WriteString("f " + rel + " " + string(data) + "\n")
		return nil
	})
	return b.String()
}

func TestArchiveNonDestructive(t *testing.T) {
	r := setup(t)
	if err := New(r, "arch1", io.Discard); err != nil {
		t.Fatal(err)
	}
	before := treeSnapshot(t, filepath.Join(r.Projects, "arch1"))
	res, err := Archive(r, "arch1", io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	if res.Files <= 0 || res.Bytes <= 0 || res.SHA256 == "" {
		t.Fatalf("unexpected result: %+v", res)
	}
	if _, err := os.Stat(res.Archive); err != nil {
		t.Fatalf("archive missing: %v", err)
	}
	// .sha256 sidecar matches
	side, err := os.ReadFile(res.Archive + ".sha256")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(string(side), res.SHA256) {
		t.Fatalf("sidecar sha mismatch: %s vs %s", side, res.SHA256)
	}
	// record JSON exists and parses
	recPath := strings.TrimSuffix(res.Archive, ".tar.gz") + ".archive.json"
	recData, err := os.ReadFile(recPath)
	if err != nil {
		t.Fatal(err)
	}
	var rec ArchiveResult
	if err := json.Unmarshal(recData, &rec); err != nil {
		t.Fatal(err)
	}
	if rec.Name != "arch1" || rec.SHA256 != res.SHA256 {
		t.Fatalf("record mismatch: %+v", rec)
	}
	// originals untouched
	after := treeSnapshot(t, filepath.Join(r.Projects, "arch1"))
	if before != after {
		t.Fatal("archive mutated the project tree")
	}
	// archive is a valid tar.gz whose file set equals the project tree
	f, err := os.Open(res.Archive)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	tr := tar.NewReader(gz)
	var names []string
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		names = append(names, hdr.Name)
	}
	if len(names) != res.Files {
		t.Fatalf("tar file count %d != reported %d", len(names), res.Files)
	}
}

func TestArchiveUnknownProject(t *testing.T) {
	r := setup(t)
	if _, err := Archive(r, "nosuch", io.Discard); err == nil {
		t.Fatal("want error for unknown project")
	}
}
