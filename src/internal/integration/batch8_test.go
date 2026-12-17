package integration

// Phase-2 batch-8 (audit 04 E / item 19): Verify's four reported states
// (OK / MISSING / FAIL-commit / MODIFIED) plus SKIP and MANIFEST_INVALID
// had zero tests.

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"hub/internal/upcache"
)

func gitOrigin(t *testing.T) (url, commit, tree string) {
	t.Helper()
	dir := t.TempDir()
	run := func(args ...string) string {
		cmd := exec.Command("git", append([]string{"-C", dir,
			"-c", "user.name=t", "-c", "user.email=t@example.invalid"}, args...)...)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	run("init", "-b", "main")
	if err := os.WriteFile(filepath.Join(dir, "f.txt"), []byte("hello\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run("add", "f.txt")
	run("commit", "-m", "one")
	return dir, run("rev-parse", "HEAD"), run("rev-parse", "HEAD^{tree}")
}

func TestVerifyFourStates(t *testing.T) {
	r := planRoot(t)
	url, commit, tree := gitOrigin(t)

	manifest := func(id, status, c, tr string) string {
		return `[[component]]
id = "` + id + `"
repo = "` + url + `"
source_type = "git"
version = "v0"
commit = "` + c + `"
tree = "` + tr + `"
archive_sha256 = "not_applicable"
license = "MIT"
role = "test"
status = "` + status + `"
update_channel = "stable"
adapter = "harness_plugin"
component_type = "harness_plugin"
supported_harnesses = ["hermes"]
bootstrap_contract = "pre_llm_call first-turn injection"
required_tests = []
verified_at = "2026-12-18"
`
	}
	// 1) admitted component with NO cache -> MISSING, rc=1
	os.WriteFile(ManifestPath(r), []byte(manifest("demo", "admitted", commit, tree)), 0o644)
	var buf bytes.Buffer
	if rc := Verify(r, &buf); rc != 1 || !strings.Contains(buf.String(), "MISSING") {
		t.Fatalf("missing cache: rc=%d out=%s", rc, buf.String())
	}

	// 2) clone the pinned commit -> OK, rc=0
	dir := upcache.ComponentDir(r.Sys, "demo", commit)
	if err := upcache.CloneAt(url, "main", commit, dir); err != nil {
		t.Fatal(err)
	}
	buf.Reset()
	if rc := Verify(r, &buf); rc != 0 || !strings.Contains(buf.String(), "OK") {
		t.Fatalf("healthy cache: rc=%d out=%s", rc, buf.String())
	}

	// 3) cache present under a pinned commit whose HEAD differs -> FAIL
	// (commit), rc=1 (the MISSING branch is covered in step 1)
	ghost := strings.Repeat("0", 40)
	ghostDir := upcache.ComponentDir(r.Sys, "demo", ghost)
	if err := upcache.CloneAt(url, "main", commit, ghostDir); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(ManifestPath(r), []byte(manifest("demo", "admitted", ghost, tree)), 0o644)
	buf.Reset()
	if rc := Verify(r, &buf); rc != 1 || !strings.Contains(buf.String(), "commit") || strings.Contains(buf.String(), "MISSING") {
		t.Fatalf("commit mismatch: rc=%d out=%s", rc, buf.String())
	}

	// 4) worktree tamper -> MODIFIED, rc=1
	os.WriteFile(ManifestPath(r), []byte(manifest("demo", "admitted", commit, tree)), 0o644)
	if err := os.WriteFile(filepath.Join(dir, "f.txt"), []byte("evil"), 0o644); err != nil {
		t.Fatal(err)
	}
	buf.Reset()
	if rc := Verify(r, &buf); rc != 1 || !strings.Contains(buf.String(), "MODIFIED") {
		t.Fatalf("tamper: rc=%d out=%s", rc, buf.String())
	}

	// 5) non-admitted status -> SKIP (not failed), rc=0
	os.WriteFile(ManifestPath(r), []byte(manifest("demo", "experimental", commit, tree)), 0o644)
	buf.Reset()
	if rc := Verify(r, &buf); rc != 0 || !strings.Contains(buf.String(), "SKIP") {
		t.Fatalf("experimental: rc=%d out=%s", rc, buf.String())
	}

	// 6) malformed manifest -> MANIFEST_INVALID, rc=1
	os.WriteFile(ManifestPath(r), []byte("this is not = a [[toml"), 0o644)
	buf.Reset()
	if rc := Verify(r, &buf); rc != 1 || !strings.Contains(buf.String(), "MANIFEST_INVALID") {
		t.Fatalf("bad manifest: rc=%d out=%s", rc, buf.String())
	}
}
