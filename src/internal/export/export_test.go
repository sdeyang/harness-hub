package export

import (
	"archive/tar"
	"compress/gzip"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"hub/internal/hubinit"
	"hub/internal/root"
	"hub/internal/version"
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
	// Minimal source tree + docs + acceptance evidence for the package.
	touch(t, filepath.Join(r.Sys, "src", "go.mod"), "module hub\n\ngo 1.27\n")
	touch(t, filepath.Join(r.Sys, "src", "main.go"), "package main\n\nfunc main() {}\n")
	touch(t, filepath.Join(r.Sys, "src", "internal", "x", "x.go"), "package x\n")
	touch(t, filepath.Join(r.Sys, "LICENSE"), "LICENSE TEXT\n")
	touch(t, filepath.Join(r.Sys, "docs", "STATE.md"), "# state\n")
	touch(t, filepath.Join(r.Sys, "docs", "handoffs", "F.md"), "# handoff\n")
	touch(t, filepath.Join(r.Sys, "var", "log", "acceptance", "func05", "103-gate.sh"), "#!/usr/bin/env bash\n")
	touch(t, filepath.Join(r.Sys, "var", "log", "acceptance", "func05", "SHA256SUMS"), "abc  ./103-gate.sh\n")
	touch(t, filepath.Join(r.Sys, "var", "log", "acceptance", "func05", "big-log.txt"), "noise\n")
	return r
}

func touch(t *testing.T, p, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestBuildPackageStructureAndSelfVerify(t *testing.T) {
	r := newRoots(t)
	out := filepath.Join(t.TempDir(), "pkg")
	res, err := Build(r, Options{Out: out, SkipTests: true, Now: time.Date(2026, 12, 13, 14, 0, 0, 0, time.UTC)})
	if err != nil {
		t.Fatal(err)
	}
	if !res.SumsOK {
		t.Fatalf("sums not verified: %+v", res)
	}
	if res.Version != version.Version {
		t.Fatalf("version=%s want %s", res.Version, version.Version)
	}
	// Structure.
	for _, p := range []string{
		"README.md", "MANIFEST.md", "SHA256SUMS", TarballName,
		"docs/STATE.md", "docs/handoffs/F.md",
		"acceptance-logs/func05/103-gate.sh", "acceptance-logs/func05/SHA256SUMS",
		"test-results/SKIPPED.txt",
	} {
		if _, err := os.Stat(filepath.Join(out, p)); err != nil {
			t.Fatalf("missing %s: %v", p, err)
		}
	}
	// Large process logs stay out; only gate scripts + sums are collected.
	if _, err := os.Stat(filepath.Join(out, "acceptance-logs", "func05", "big-log.txt")); err == nil {
		t.Fatalf("big log leaked into acceptance-logs/")
	}
	// Real machine config must never travel; templates are fine.
	rels, err := walkFiles(out)
	if err != nil {
		t.Fatal(err)
	}
	for _, rel := range rels {
		base := filepath.Base(rel)
		if (base == "config.toml" || base == "machine.toml") && !strings.HasSuffix(rel, ".example") {
			t.Fatalf("real config leaked into package: %s", rel)
		}
	}
	// Counts are internally consistent: MANIFEST covers everything except
	// SHA256SUMS; the final tree adds SHA256SUMS back.
	if res.ManifestRows != res.SumsLines-1 {
		t.Fatalf("manifest_rows=%d sums_lines=%d", res.ManifestRows, res.SumsLines)
	}
	if res.Files != res.SumsLines+1 {
		t.Fatalf("files=%d sums_lines=%d", res.Files, res.SumsLines)
	}
	if res.SumsChecked != res.SumsLines {
		t.Fatalf("sums_checked=%d sums_lines=%d", res.SumsChecked, res.SumsLines)
	}
	// Spot checks: three members, byte-for-byte equal to their sources.
	if len(res.SpotChecks) != 3 {
		t.Fatalf("spot checks=%d want 3", len(res.SpotChecks))
	}
	for _, s := range res.SpotChecks {
		if !s.Match || s.Bytes <= 0 || len(s.SHA256) != 64 {
			t.Fatalf("bad spot check: %+v", s)
		}
	}
	// Tarball carries the source tree, LICENSE and generated templates.
	names := tarNames(t, filepath.Join(out, TarballName))
	for _, want := range []string{"hub/src/main.go", "hub/LICENSE", "hub/etc-templates/config.toml.example", "hub/etc-templates/machine.toml.example"} {
		if !names[want] {
			t.Fatalf("tarball missing %s", want)
		}
	}
	if names["hub/etc/config.toml"] {
		t.Fatalf("tarball carries the real machine config")
	}
	// README states the version and the F2–F5 summary.
	b, err := os.ReadFile(filepath.Join(out, "README.md"))
	if err != nil {
		t.Fatal(err)
	}
	s := string(b)
	for _, want := range []string{version.Version, "F2:", "F3:", "F4:", "F5:", "SHA256SUMS"} {
		if !strings.Contains(s, want) {
			t.Fatalf("README missing %q", want)
		}
	}
}

func TestRerunIntoExistingPackageIsIdempotent(t *testing.T) {
	r := newRoots(t)
	out := filepath.Join(t.TempDir(), "pkg")
	now := time.Date(2026, 12, 13, 14, 0, 0, 0, time.UTC)
	if _, err := Build(r, Options{Out: out, SkipTests: true, Now: now}); err != nil {
		t.Fatal(err)
	}
	// A stale file from a previous build must not break the fresh sums.
	touch(t, filepath.Join(out, "docs", "STALE.md"), "stale\n")
	res, err := Build(r, Options{Out: out, SkipTests: true, Now: now})
	if err != nil {
		t.Fatal(err)
	}
	if !res.SumsOK {
		t.Fatalf("rerun sums not verified: %+v", res)
	}
}

func TestOutValidation(t *testing.T) {
	r := newRoots(t)
	if _, err := Build(r, Options{Out: "relative/pkg", SkipTests: true}); err == nil {
		t.Fatalf("relative --out accepted")
	}
	if _, err := Build(r, Options{Out: filepath.Join(r.Shared, "pkg"), SkipTests: true}); err == nil {
		t.Fatalf("--out inside shared/ accepted")
	}
	if _, err := Build(r, Options{Out: r.Root, SkipTests: true}); err == nil {
		t.Fatalf("--out at hub root accepted")
	}
}

func TestDefaultOutIsVersionStamped(t *testing.T) {
	r := newRoots(t)
	now := time.Date(2026, 12, 13, 14, 0, 0, 0, time.UTC)
	res, err := Build(r, Options{SkipTests: true, Now: now})
	if err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(r.Sys, "dist", "deliverables", "20261213-"+version.Version)
	if res.Package != want {
		t.Fatalf("package=%s want %s", res.Package, want)
	}
}

func tarNames(t *testing.T, path string) map[string]bool {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	gr, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	tr := tar.NewReader(gr)
	out := map[string]bool{}
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		out[hdr.Name] = true
	}
	return out
}
