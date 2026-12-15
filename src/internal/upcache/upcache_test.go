package upcache

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// makeOrigin builds a tiny local git repo and returns (url, commit).
func makeOrigin(t *testing.T) (string, string) {
	t.Helper()
	origin := t.TempDir()
	run := func(dir string, args ...string) string {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@l", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@l")
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
		return string(out)
	}
	run(origin, "init", "-q", "-b", "main")
	if err := os.WriteFile(filepath.Join(origin, "f.txt"), []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}
	run(origin, "add", ".")
	run(origin, "commit", "-q", "-m", "one")
	sha := filepath.Base(run(origin, "rev-parse", "HEAD"))
	return origin, sha[:40]
}

func TestCloneAndVerify(t *testing.T) {
	url, commit := makeOrigin(t)
	sys := t.TempDir()
	dir := ComponentDir(sys, "demo", commit)
	if err := CloneAt(url, "main", commit, dir); err != nil {
		t.Fatalf("clone: %v", err)
	}
	res := Verify(sys, "demo", commit, "")
	if !res.CommitOK || !res.WorktreeClean || !res.Pass() {
		t.Fatalf("verify failed: %+v", res)
	}
	// tree pin
	res2 := Verify(sys, "demo", commit, res.HeadTree)
	if !res2.TreeOK {
		t.Fatalf("tree pin mismatch: %+v", res2)
	}
	// wrong pin -> commit check fails
	res3 := Verify(sys, "demo", "0000000000000000000000000000000000000000", "")
	if res3.CommitOK || res3.Pass() {
		t.Fatalf("wrong pin should fail: %+v", res3)
	}
}

func TestTamperDetectedViaWorktree(t *testing.T) {
	url, commit := makeOrigin(t)
	sys := t.TempDir()
	dir := ComponentDir(sys, "demo", commit)
	if err := CloneAt(url, "main", commit, dir); err != nil {
		t.Fatal(err)
	}
	// tamper: modify a tracked file
	if err := os.WriteFile(filepath.Join(dir, "f.txt"), []byte("evil"), 0o644); err != nil {
		t.Fatal(err)
	}
	res := Verify(sys, "demo", commit, "")
	// documented behaviour: commit check still passes (HEAD unchanged)
	if !res.CommitOK {
		t.Fatalf("commit check should still pass after worktree tamper: %+v", res)
	}
	// worktree check reports the modification
	if res.WorktreeClean || len(res.WorktreeDirty) == 0 {
		t.Fatalf("tamper not reported: %+v", res)
	}
	if res.Pass() {
		t.Fatal("overall verify must fail on tampered worktree")
	}
}

func TestCloneRefusesMismatch(t *testing.T) {
	url, _ := makeOrigin(t)
	sys := t.TempDir()
	err := CloneAt(url, "main", "1111111111111111111111111111111111111111", ComponentDir(sys, "demo", "x"))
	if err == nil {
		t.Fatal("expected ls-remote mismatch error")
	}
}
