package bundle

import (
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
	// both roots need a first commit before they can bundle anything
	commit(t, r, "hub", "README.md", "initial\n")
	return r
}

func commit(t *testing.T, r *root.Roots, repoArg, path, content string) {
	t.Helper()
	repo, _, err := ResolveRepo(r, repoArg)
	if err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(repo, path)
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(target, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"add", path},
		{"-c", "user.name=test", "-c", "user.email=test@localhost", "commit", "-m", "commit " + path}} {
		cmd := exec.Command("git", append([]string{"-C", repo}, args...)...)
		// Deterministic commit timestamps: the exchange test's two roots
		// share history only because their initial commits are byte-identical
		// (same tree, identity, message). With wall-clock timestamps the
		// SHAs diverge whenever the two commits straddle a second boundary,
		// making "git merge --ff" fail with "unrelated histories" at random.
		if len(args) >= 3 && args[len(args)-3] == "commit" {
			cmd.Env = append(os.Environ(),
				"GIT_AUTHOR_DATE=2026-01-01T00:00:00 +0800",
				"GIT_COMMITTER_DATE=2026-01-01T00:00:00 +0800")
		}
		if b, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v: %s", args, err, b)
		}
	}
}

func head(t *testing.T, r *root.Roots, repoArg string) string {
	t.Helper()
	repo, _, err := ResolveRepo(r, repoArg)
	if err != nil {
		t.Fatal(err)
	}
	b, err := exec.Command("git", "-C", repo, "rev-parse", "HEAD").Output()
	if err != nil {
		t.Fatal(err)
	}
	return string(b[:40])
}

func TestBundleCreateStaysPending(t *testing.T) {
	a := newRoots(t)
	m, err := Create(a, "hub")
	if err != nil {
		t.Fatal(err)
	}
	if m.State != StatePending {
		t.Errorf("state=%s want PENDING", m.State)
	}
	if _, err := os.Stat(filepath.Join(Dir(a), m.Bundle)); err != nil {
		t.Errorf("bundle file missing: %v", err)
	}
	// a bundle that exists is not a merge: the receiving repo never moved
	if _, err := os.Stat(filepath.Join(Dir(a), m.Bundle+".json")); err != nil {
		t.Errorf("sidecar missing: %v", err)
	}
}

func TestBundleExchangeConvergesHeads(t *testing.T) {
	a, b := newRoots(t), newRoots(t)
	commit(t, a, "hub", "docs/p5.md", "work done on peer A\n")
	headA := head(t, a, "hub")

	m, err := Create(a, "hub")
	if err != nil {
		t.Fatal(err)
	}
	// the bundle travels as a file (Syncthing stand-in), never .git
	data, err := os.ReadFile(filepath.Join(Dir(a), m.Bundle))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(Dir(b), 0o700); err != nil {
		t.Fatal(err)
	}
	dst := filepath.Join(Dir(b), m.Bundle)
	if err := os.WriteFile(dst, data, 0o444); err != nil {
		t.Fatal(err)
	}
	// the sidecar travels with the bundle: it is what pins the expected hash
	side, err := os.ReadFile(filepath.Join(Dir(a), m.Bundle+".json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dst+".json", side, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Verify(b, m.Bundle, "hub"); err != nil {
		t.Fatalf("verify in receiver: %v", err)
	}
	imp, err := Import(b, m.Bundle, "hub", true)
	if err != nil {
		t.Fatal(err)
	}
	if !imp.Merged {
		t.Fatal("expected a merge")
	}
	if head(t, b, "hub") != headA {
		t.Errorf("heads diverged: A=%s B=%s", headA, head(t, b, "hub"))
	}
	mm, err := ReadManifest(b, m.Bundle)
	if err != nil {
		t.Fatal(err)
	}
	if mm.State != StateImported || len(mm.Imports) != 1 {
		t.Errorf("manifest=%+v", mm)
	}
}

func TestCorruptBundleIsRejectedAndNotImported(t *testing.T) {
	a, b := newRoots(t), newRoots(t)
	commit(t, a, "hub", "docs/p5.md", "work on A\n")
	m, err := Create(a, "hub")
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(Dir(a), m.Bundle))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(Dir(b), 0o700); err != nil {
		t.Fatal(err)
	}
	corrupt := filepath.Join(Dir(b), m.Bundle)
	// the sidecar arrives intact, the payload does not: truncation must fail
	if err := os.WriteFile(corrupt, data[:len(data)/2], 0o444); err != nil {
		t.Fatal(err)
	}
	side, err := os.ReadFile(filepath.Join(Dir(a), m.Bundle+".json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(corrupt+".json", side, 0o600); err != nil {
		t.Fatal(err)
	}
	before := head(t, b, "hub")
	if _, err := Verify(b, m.Bundle, "hub"); err == nil {
		t.Fatal("corrupt bundle passed verification")
	}
	if _, err := Import(b, m.Bundle, "hub", true); err == nil {
		t.Fatal("corrupt bundle was imported")
	}
	if head(t, b, "hub") != before {
		t.Errorf("import changed the repo head despite corruption")
	}
}

// TestBundleSHAMismatchRejectedByManifest isolates the defense-in-depth layer:
// a payload with a VALID git structure whose sidecar claims a different sha
// must be rejected, and the receiving repo head must not move.
func TestBundleSHAMismatchRejectedByManifest(t *testing.T) {
	a, b := newRoots(t), newRoots(t)
	commit(t, a, "hub", "docs/p5.md", "work on A\n")
	m, err := Create(a, "hub")
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(Dir(a), m.Bundle))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(Dir(b), 0o700); err != nil {
		t.Fatal(err)
	}
	dst := filepath.Join(Dir(b), m.Bundle)
	if err := os.WriteFile(dst, data, 0o444); err != nil {
		t.Fatal(err)
	}
	// sidecar claims a well-formed 64-hex sha that is NOT the payload's real one
	fake := *m
	fake.BundleSHA256 = strings.Repeat("a", 64)
	sb, err := json.MarshalIndent(&fake, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dst+".json", sb, 0o600); err != nil {
		t.Fatal(err)
	}
	before := head(t, b, "hub")
	if _, err := Verify(b, m.Bundle, "hub"); err == nil {
		t.Fatal("manifest sha mismatch passed verification")
	}
	if _, err := Import(b, m.Bundle, "hub", true); err == nil {
		t.Fatal("sha-mismatched bundle was imported")
	}
	if head(t, b, "hub") != before {
		t.Errorf("import moved head despite manifest sha mismatch")
	}
}
