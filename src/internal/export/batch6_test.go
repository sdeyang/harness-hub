package export

// Phase-2 batch-6 regression tests (audit 02 E-D1/E-D2/E-D3 + probe 4):
// a package must never look complete when tests never ran, an artifact
// failed to write, the manifest hashes itself with a stale digest, or the
// source tree is missing.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

var b6Now = time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)

func TestManifestNoSelfReferenceOnRerun(t *testing.T) {
	r := newRoots(t)
	out := filepath.Join(t.TempDir(), "pkg")
	if _, err := Build(r, Options{Out: out, SkipTests: true, Now: b6Now}); err != nil {
		t.Fatal(err)
	}
	res, err := Build(r, Options{Out: out, SkipTests: true, Now: b6Now})
	if err != nil {
		t.Fatal(err)
	}
	if res.ManifestRows != res.SumsLines-1 {
		t.Fatalf("E-D3: rerun manifest_rows=%d sums_lines=%d — manifest carries a self row whose digest is stale", res.ManifestRows, res.SumsLines)
	}
	b, err := os.ReadFile(filepath.Join(out, "MANIFEST.md"))
	if err != nil {
		t.Fatal(err)
	}
	for _, ln := range strings.Split(string(b), "\n") {
		if strings.HasSuffix(ln, "MANIFEST.md") {
			t.Fatalf("E-D3: MANIFEST.md hashes itself: %q", ln)
		}
	}
}

func TestTestInvocationFailureSurfaced(t *testing.T) {
	r := newRoots(t)
	t.Setenv("PATH", "") // 'go' cannot execute at all
	out := filepath.Join(t.TempDir(), "pkg")
	res, err := Build(r, Options{Out: out, SkipTests: false, Now: b6Now})
	if err != nil {
		t.Fatalf("build with unavailable tests: %v", err)
	}
	if res.TestsRan {
		t.Fatal("E-D1: TestsRan=true although no test ever executed")
	}
	if !res.TestsUnavailable {
		t.Fatal("E-D1: Result must flag TESTS_UNAVAILABLE")
	}
	sum, err := os.ReadFile(filepath.Join(out, "test-results", "gotest-summary.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(sum), "INVOCATION_FAILED") {
		t.Fatalf("summary must state the invocation failure, got: %q", sum)
	}
}

func TestArtifactWriteFailureNotSilent(t *testing.T) {
	r := newRoots(t)
	out := filepath.Join(t.TempDir(), "pkg")
	// Pre-create an artifact path as a DIRECTORY: writing the artifact fails
	// (EISDIR); the old code swallowed it and the package "verified".
	if err := os.MkdirAll(filepath.Join(out, "test-results", "gotest.json"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := Build(r, Options{Out: out, SkipTests: false, Now: b6Now}); err == nil {
		t.Fatal("E-D2: missing artifact must fail the build, not verify a tree that lacks it")
	}
}

func TestTarballMissingSrcFails(t *testing.T) {
	r := newRoots(t)
	if err := os.RemoveAll(filepath.Join(r.Sys, "src")); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(t.TempDir(), "pkg")
	if _, err := Build(r, Options{Out: out, SkipTests: true, Now: b6Now}); err == nil {
		t.Fatal("probe 4: hub/src missing produced a 4-entry tarball and rc=0 — incomplete package looked successful")
	}
}
