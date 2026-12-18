// Package export implements `hub export` (F5): a delivery-package builder that
// refreshes the P7 layout for the current version — README, MANIFEST (per-file
// sha256 + bytes), SHA256SUMS (LC_ALL=C sha256sum -c verifiable), a hub-source
// tarball, a docs/ snapshot, acceptance-logs (gate scripts + SHA256SUMS per
// phase/func dir) and test-results.
//
// Hard boundaries respected here: nothing is ever deleted (an existing package
// dir is written into, not wiped), the real hub/etc/config.toml and
// machine.toml never travel (only generated templates), and hub/var runtime
// state, keys and private data are excluded.
package export

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"encoding/json"
	"fmt"
	"hub/internal/hashx"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"hub/internal/root"
	"hub/internal/version"
)

// TarballName is the source archive inside the package.
const TarballName = "hub-source.tar.gz"

// SpotCheck is one byte-for-byte tarball extraction check.
type SpotCheck struct {
	Name   string `json:"name"`
	SHA256 string `json:"sha256"`
	Bytes  int64  `json:"bytes"`
	Match  bool   `json:"match"`
}

// Result describes the built package.
type Result struct {
	Package          string      `json:"package"`
	Version          string      `json:"version"`
	Built            string      `json:"built"`
	HubHEAD          string      `json:"hub_head"`
	Files            int         `json:"files"`
	Bytes            int64       `json:"bytes"`
	ManifestRows     int         `json:"manifest_rows"`
	SumsLines        int         `json:"sums_lines"`
	SumsChecked      int         `json:"sums_checked"`
	SumsOK           bool        `json:"sums_ok"`
	Tarball          string      `json:"tarball"`
	TarballBytes     int64       `json:"tarball_bytes"`
	TarballEntries   int         `json:"tarball_entries"`
	Sections         []string    `json:"sections"`
	Excludes         []string    `json:"excludes"`
	SpotChecks       []SpotCheck `json:"spot_checks"`
	TestsRan         bool        `json:"tests_ran"`
	TestsUnavailable bool        `json:"tests_unavailable,omitempty"`
}

// Options controls one build.
type Options struct {
	// Out is the package directory. Empty = hub/dist/deliverables/<date>-<version>.
	Out string
	// SkipTests skips running go test/vet/gofmt into test-results/.
	SkipTests bool
	// Now anchors the date stamp and tar mtimes (deterministic builds).
	Now time.Time
}

type tarEntry struct {
	name    string
	srcPath string // empty = generated in-memory content
}

// Build creates the package and self-verifies it. rc contract: 0 = built and
// verified, 1 = any failure.
func Build(r *root.Roots, opt Options) (*Result, error) {
	now := opt.Now.UTC()
	if now.IsZero() {
		now = time.Now().UTC()
	}
	pkg, err := resolveOut(r, opt.Out, now)
	if err != nil {
		return nil, err
	}
	res := &Result{
		Package:    pkg,
		Version:    version.Version,
		Built:      now.Format(time.RFC3339),
		HubHEAD:    gitHead(r.Sys),
		Sections:   []string{},
		SpotChecks: []SpotCheck{},
		Excludes: []string{
			"hub/etc/config.toml and hub/etc/machine.toml (real machine config, 0600)",
			"hub/var runtime state (logs, index DB, components, cache, backups)",
			"hub/dist binaries and previous packages",
			".git directories",
			"keys, credentials, Syncthing material",
			"private project data (projects/) and full Memory/Session/Transcript stores",
		},
	}
	for _, d := range []string{"", "docs", "test-results", "acceptance-logs"} {
		if err := os.MkdirAll(filepath.Join(pkg, d), 0o755); err != nil {
			return nil, err
		}
	}
	res.Sections = append(res.Sections, "docs", "test-results", "acceptance-logs", "hub-source.tar.gz", "README.md", "MANIFEST.md", "SHA256SUMS")

	if err := copyDocs(r, pkg); err != nil {
		return nil, err
	}
	if err := copyAcceptance(r, pkg); err != nil {
		return nil, err
	}
	entries, tb, err := buildTarball(r, pkg, now)
	if err != nil {
		return nil, err
	}
	res.Tarball = TarballName
	res.TarballBytes = tb
	res.TarballEntries = len(entries)
	ran, err := writeTestResults(r, pkg, opt.SkipTests)
	if err != nil {
		return nil, err
	}
	res.TestsRan = !opt.SkipTests && ran
	res.TestsUnavailable = !opt.SkipTests && !ran
	if err := writeREADME(r, pkg, res, now); err != nil {
		return nil, err
	}
	rows, err := writeManifest(pkg)
	if err != nil {
		return nil, err
	}
	res.ManifestRows = rows
	lines, err := writeSums(pkg)
	if err != nil {
		return nil, err
	}
	res.SumsLines = lines
	// E-D2: a package must not "verify" while a required artifact failed to
	// land (probe 3: gotest.json existed as a directory, absent from sums,
	// build reported 校验通过).
	required := []string{"README.md", "MANIFEST.md", "SHA256SUMS", TarballName}
	if opt.SkipTests {
		required = append(required, filepath.Join("test-results", "SKIPPED.txt"))
	} else {
		required = append(required,
			filepath.Join("test-results", "gotest.json"),
			filepath.Join("test-results", "gotest-summary.txt"))
	}
	for _, rel := range required {
		fi, aerr := os.Stat(filepath.Join(pkg, rel))
		if aerr != nil {
			return nil, fmt.Errorf("export: missing artifact %s: %w", rel, aerr)
		}
		if fi.Size() == 0 {
			return nil, fmt.Errorf("export: artifact %s is empty", rel)
		}
	}
	ok, checked, err := verifySums(pkg)
	if err != nil {
		return nil, err
	}
	res.SumsOK = ok
	res.SumsChecked = checked
	spot, err := spotCheck(pkg, entries)
	if err != nil {
		return nil, err
	}
	res.SpotChecks = spot
	files, bytes, err := countTree(pkg)
	if err != nil {
		return nil, err
	}
	res.Files = files
	res.Bytes = bytes
	if !res.SumsOK {
		return res, fmt.Errorf("export: package SHA256SUMS self-verification failed")
	}
	for _, s := range res.SpotChecks {
		if !s.Match {
			return res, fmt.Errorf("export: tarball spot check mismatch on %s", s.Name)
		}
	}
	return res, nil
}

// resolveOut validates and returns the package directory. Explicit --out must be
// absolute and must never land inside the shared domain (synced, other machines).
func resolveOut(r *root.Roots, out string, now time.Time) (string, error) {
	if out == "" {
		return filepath.Join(r.Sys, "dist", "deliverables", now.Format("20060102")+"-"+version.Version), nil
	}
	if !filepath.IsAbs(out) {
		return "", fmt.Errorf("export: --out must be an absolute path, got %q", out)
	}
	rel, err := filepath.Rel(r.Shared, out)
	if err == nil && !strings.HasPrefix(rel, "..") {
		return "", fmt.Errorf("export: --out must not point inside the shared domain: %q", out)
	}
	if out == r.Root {
		return "", fmt.Errorf("export: --out must not be the hub root itself")
	}
	return out, nil
}

func gitHead(dir string) string {
	// bounded: a hung git (index.lock, credential prompt) must not hang
	// the whole export (audit 3A P2-5)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	b, err := exec.CommandContext(ctx, "git", "-C", dir, "rev-parse", "HEAD").Output()
	if err != nil {
		return "UNKNOWN"
	}
	return strings.TrimSpace(string(b))
}

// copyDocs snapshots hub/docs into the package.
func copyDocs(r *root.Roots, pkg string) error {
	src := filepath.Join(r.Sys, "docs")
	dst := filepath.Join(pkg, "docs")
	return copyTree(src, dst, nil)
}

// copyAcceptance copies, per acceptance dir, the gate scripts and the sealed
// SHA256SUMS (large process logs stay on the machine; the script + sums are the
// verifiable core).
func copyAcceptance(r *root.Roots, pkg string) error {
	src := filepath.Join(r.Sys, "var", "log", "acceptance")
	ents, err := os.ReadDir(src)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, e := range ents {
		if !e.IsDir() {
			continue
		}
		d := filepath.Join(src, e.Name())
		files, rerr := os.ReadDir(d)
		if rerr != nil {
			continue
		}
		sub := filepath.Join(pkg, "acceptance-logs", e.Name())
		if err := os.MkdirAll(sub, 0o755); err != nil {
			return err
		}
		for _, f := range files {
			if f.IsDir() {
				continue
			}
			n := f.Name()
			if strings.HasSuffix(n, ".sh") || strings.HasPrefix(n, "SHA256SUMS") {
				if err := copyFile(filepath.Join(d, n), filepath.Join(sub, n)); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

// etcTemplates are generated stand-ins for the real (excluded) machine config.
func etcTemplates(now time.Time) map[string]string {
	ts := now.Format("2006-01-02T15:04:05Z")
	cfg := "schema = 1\ncreated_at = \"" + ts + "\"\ncreated_by = \"hub export (template, not the real machine config)\"\nroot = \"/path/to/harness-hub\"\n"
	mach := "schema = 1\ncreated_at = \"" + ts + "\"\nhostname = \"your-hostname\"\nmachine_id = \"00000000-0000-0000-0000-000000000000\"\n"
	return map[string]string{
		"hub/etc-templates/config.toml.example":  cfg,
		"hub/etc-templates/machine.toml.example": mach,
	}
}

// buildTarball writes the source archive: hub/src, LICENSE, integrations,
// .gitignore, plus generated etc templates. Real hub/etc never travels.
func buildTarball(r *root.Roots, pkg string, now time.Time) ([]tarEntry, int64, error) {
	entries := []tarEntry{}
	add := func(name, src string) { entries = append(entries, tarEntry{name: name, srcPath: src}) }
	srcRoot := filepath.Join(r.Sys, "src")
	if fi, serr := os.Stat(srcRoot); serr != nil || !fi.IsDir() {
		// Probe 4: hub/src missing produced a 4-entry tarball and rc=0 —
		// an incomplete package that looked successful.
		return nil, 0, fmt.Errorf("export: source tree missing: %s", srcRoot)
	}
	if err := filepath.WalkDir(srcRoot, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, rerr := filepath.Rel(r.Sys, p)
		if rerr != nil {
			return rerr
		}
		name := "hub/" + filepath.ToSlash(rel)
		if d.IsDir() {
			return nil
		}
		add(name, p)
		return nil
	}); err != nil {
		return nil, 0, err
	}
	for _, f := range []string{"LICENSE", ".gitignore"} {
		p := filepath.Join(r.Sys, f)
		if _, serr := os.Stat(p); serr == nil {
			add("hub/"+f, p)
		}
	}
	if err := filepath.WalkDir(filepath.Join(r.Sys, "integrations"), func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, rerr := filepath.Rel(r.Sys, p)
		if rerr != nil {
			return rerr
		}
		if d.IsDir() {
			return nil
		}
		add("hub/"+filepath.ToSlash(rel), p)
		return nil
	}); err != nil && !os.IsNotExist(err) {
		return nil, 0, err
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].name < entries[j].name })

	out := filepath.Join(pkg, TarballName)
	f, err := os.Create(out)
	if err != nil {
		return nil, 0, err
	}
	gz := gzip.NewWriter(f)
	tw := tar.NewWriter(gz)
	tmpl := etcTemplates(now)
	for _, e := range entries {
		if err := writeTarFile(tw, e.name, tmpl[e.name], e.srcPath, now); err != nil {
			f.Close()
			return nil, 0, err
		}
	}
	for name, content := range tmpl {
		if err := writeTarFile(tw, name, content, "", now); err != nil {
			f.Close()
			return nil, 0, err
		}
	}
	if err := tw.Close(); err != nil {
		f.Close()
		return nil, 0, err
	}
	if err := gz.Close(); err != nil {
		f.Close()
		return nil, 0, err
	}
	if err := f.Close(); err != nil {
		return nil, 0, err
	}
	fi, err := os.Stat(out)
	if err != nil {
		return nil, 0, err
	}
	return entries, fi.Size(), nil
}

func writeTarFile(tw *tar.Writer, name, inline, src string, now time.Time) error {
	hdr := &tar.Header{
		Name:    name,
		Mode:    0o644,
		ModTime: now,
		Uid:     0,
		Gid:     0,
	}
	if src != "" {
		b, err := os.ReadFile(src)
		if err != nil {
			return err
		}
		hdr.Size = int64(len(b))
		if err := tw.WriteHeader(hdr); err != nil {
			return err
		}
		_, err = tw.Write(b)
		return err
	}
	hdr.Size = int64(len(inline))
	if err := tw.WriteHeader(hdr); err != nil {
		return err
	}
	_, err := tw.Write([]byte(inline))
	return err
}

// writeTestResults runs the Go trio into test-results/ (or records the skip).
// writeTestResults runs the test/vet/gofmt artifacts. It returns ranOK=false
// when 'go test' could not execute at all (missing toolchain, build failure):
// a package must never claim a clean 0-pass/0-fail summary for tests that
// never ran (audit 02 E-D1). Every artifact write failure is propagated
// (E-D2).
func writeTestResults(r *root.Roots, pkg string, skip bool) (bool, error) {
	dir := filepath.Join(pkg, "test-results")
	if skip {
		return false, os.WriteFile(filepath.Join(dir, "SKIPPED.txt"),
			[]byte("test-results skipped (--skip-tests)\n"), 0o644)
	}
	src := filepath.Join(r.Sys, "src")
	run := func(name string, args ...string) error {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
		defer cancel()
		cmd := exec.CommandContext(ctx, name, args...)
		cmd.Dir = src
		b, err := cmd.Output()
		rc := -1
		if ee, ok := err.(*exec.ExitError); ok {
			rc = ee.ExitCode()
		}
		hdr := fmt.Sprintf("EXIT %d\n", rc)
		if ee, ok := err.(*exec.ExitError); ok && len(ee.Stderr) > 0 {
			hdr += "stderr: " + string(ee.Stderr) + "\n"
		}
		// Sanitize the whole invocation into one flat file name — the old
		// code only replaced spaces, so "go vet ./..." produced a path with
		// slashes, the write failed, and the error was swallowed (the
		// artifact never existed).
		flat := name + "-" + strings.Join(args, "-")
		flat = strings.NewReplacer("/", "_", "\\", "_", " ", "_", ":", "_", ".", "_").Replace(flat)
		return os.WriteFile(filepath.Join(dir, flat+".txt"), []byte(hdr+string(b)), 0o644)
	}
	// go test -json (machine readable) + a human summary.
	testCtx, testCancel := context.WithTimeout(context.Background(), 45*time.Minute)
	defer testCancel()
	cmd := exec.CommandContext(testCtx, "go", "test", "./...", "-json")
	cmd.Dir = src
	out, terr := cmd.Output()
	pass, fail := 0, 0
	var lines []string
	for _, ln := range strings.Split(string(out), "\n") {
		var rec struct {
			Action  string `json:"Action"`
			Package string `json:"Package"`
			Test    string `json:"Test"`
		}
		if json.Unmarshal([]byte(ln), &rec) != nil {
			continue
		}
		switch rec.Action {
		case "pass":
			if rec.Test == "" {
				pass++
			}
		case "fail":
			if rec.Test == "" {
				fail++
				lines = append(lines, "FAIL "+rec.Package)
			}
		}
	}
	summary := fmt.Sprintf("go test ./... -json: packages_pass=%d packages_fail=%d\n", pass, fail)
	summary += strings.Join(lines, "\n") + "\n"
	ranOK := true
	if terr != nil && pass == 0 && fail == 0 {
		// Nothing parseable AND non-zero invocation: the run never happened.
		ranOK = false
		rc := -1
		if ee, ok := terr.(*exec.ExitError); ok {
			rc = ee.ExitCode()
		}
		summary += fmt.Sprintf("INVOCATION_FAILED rc=%d: %v\n", rc, terr)
		if ee, ok := terr.(*exec.ExitError); ok && len(ee.Stderr) > 0 {
			summary += string(ee.Stderr)
		}
		// The machine-readable artifact records the failure too (a zero-byte
		// gotest.json would be indistinguishable from a write failure).
		out = []byte(fmt.Sprintf("{\"Action\":\"output\",\"Package\":\"_export\",\"Output\":\"INVOCATION_FAILED rc=%d\\n\"}\n", rc))
	}
	if err := os.WriteFile(filepath.Join(dir, "gotest.json"), out, 0o644); err != nil {
		return false, err
	}
	if err := os.WriteFile(filepath.Join(dir, "gotest-summary.txt"), []byte(summary), 0o644); err != nil {
		return false, err
	}
	if err := run("go", "vet", "./..."); err != nil {
		return false, err
	}
	if err := run("gofmt", "-l", "."); err != nil {
		return false, err
	}
	return ranOK, os.WriteFile(filepath.Join(dir, "version.txt"), []byte(version.Version+"\n"), 0o644)
}

func writeREADME(r *root.Roots, pkg string, res *Result, now time.Time) error {
	var sb strings.Builder
	sb.WriteString("# Harness Hub delivery package — " + now.Format("2006-01-02") + " " + res.Version + "\n\n")
	sb.WriteString("Built by `hub export` at " + res.Built + " (hub HEAD " + res.HubHEAD + ").\n\n")
	sb.WriteString("## New since the P7 package (0.6.0-p7)\n\n")
	sb.WriteString("- F2: read-only dual-machine reconcile (`hub/src/scripts/reconcile-peers.py`, verdict + per-check detail) and the `_f2-a2a/` mailbox alignment recipe.\n")
	sb.WriteString("- F3: `hub knowledge index|search` covers two domains (shared/knowledge + hub/docs), `--domain` filter, HUB_ROOT-relative paths, legacy index auto-rebuild.\n")
	sb.WriteString("- F4: MCP read-retrieval audit (`hub_knowledge_search`, `hub_cas_get`; metadata only, no content), `hub status --json` aggregate, `hub audit --json --tool --limit`.\n")
	sb.WriteString("- F5: `hub gc` (aggregate report + hub/var/tmp orphan sweep, everything else report-only), `hub export` (this package).\n")
	sb.WriteString("- F6: `hub reindex` (explicit KB rebuild), `hub knowledge embed` (1024-dim vectors into the separate derived store), `hub search` facade (FTS5 first, vector fallback, per-hit retrieval_mode).\n")
	sb.WriteString("- F7: `hub skills` (skills-cli engine output enters shared/skills only through the skillpipe collision gate), `hub canary` (Superpowers bootstrap C1–C5), `hub memory seal` (read-only shared/memory integrity seal), `hub project archive` (non-destructive packaging), version stamp " + res.Version + ".\n\n")
	sb.WriteString("## Contents\n\n")
	sb.WriteString("- README.md (this file)\n- MANIFEST.md (per-file sha256 + bytes)\n- SHA256SUMS (`LC_ALL=C sha256sum -c SHA256SUMS` from inside the package)\n- " + TarballName + " (hub/src + LICENSE + integrations + generated etc templates; real hub/etc excluded)\n- docs/ (hub/docs snapshot)\n- acceptance-logs/ (per phase/func dir: gate scripts + sealed SHA256SUMS)\n- test-results/ (go test -json + summary, go vet, gofmt, version)\n\n")
	sb.WriteString("## Excluded (hard boundaries)\n\n")
	for _, e := range res.Excludes {
		sb.WriteString("- " + e + "\n")
	}
	sb.WriteString("\n## Notes\n\n")
	if res.TestsUnavailable {
		sb.WriteString("- TESTS_UNAVAILABLE: 'go test' could not be executed during this build; test-results/gotest-summary.txt records the invocation failure. Do not treat this package as test-verified.\n")
	}
	sb.WriteString("- acceptance-logs/ is a build-time snapshot; the authoritative evidence stays in hub/var/log/acceptance/ on the machine.\n")
	sb.WriteString("- MANIFEST.md lists every file except itself and SHA256SUMS; SHA256SUMS covers all files except itself.\n")
	return os.WriteFile(filepath.Join(pkg, "README.md"), []byte(sb.String()), 0o644)
}

// writeManifest writes MANIFEST.md: one row per file (sha256, bytes, path).
func writeManifest(pkg string) (int, error) {
	rels, err := walkFiles(pkg)
	if err != nil {
		return 0, err
	}
	var sb strings.Builder
	sb.WriteString("# MANIFEST — " + resVersion() + "\n\n")
	sb.WriteString("One row per file: sha256, bytes, path.\nMANIFEST.md and SHA256SUMS are excluded (a manifest cannot carry its own hash).\n\n")
	rows := 0
	for _, rel := range rels {
		if rel == "SHA256SUMS" || rel == "MANIFEST.md" {
			// A manifest cannot carry its own hash: the self row's digest
			// goes stale on every rerun (audit 02 E-D3, probe 2).
			continue
		}
		sha, size, cerr := fileSHA(filepath.Join(pkg, rel))
		if cerr != nil {
			return 0, cerr
		}
		fmt.Fprintf(&sb, "%s  %d  %s\n", sha, size, rel)
		rows++
	}
	return rows, os.WriteFile(filepath.Join(pkg, "MANIFEST.md"), []byte(sb.String()), 0o644)
}

func resVersion() string { return version.Version }

// writeSums writes SHA256SUMS (relative paths, sorted, excluding itself).
func writeSums(pkg string) (int, error) {
	rels, err := walkFiles(pkg)
	if err != nil {
		return 0, err
	}
	var sb strings.Builder
	n := 0
	for _, rel := range rels {
		if rel == "SHA256SUMS" {
			continue
		}
		sha, _, cerr := fileSHA(filepath.Join(pkg, rel))
		if cerr != nil {
			return 0, cerr
		}
		fmt.Fprintf(&sb, "%s  ./%s\n", sha, rel)
		n++
	}
	return n, os.WriteFile(filepath.Join(pkg, "SHA256SUMS"), []byte(sb.String()), 0o644)
}

// verifySums recomputes every listed file and reports the verdict.
func verifySums(pkg string) (bool, int, error) {
	b, err := os.ReadFile(filepath.Join(pkg, "SHA256SUMS"))
	if err != nil {
		return false, 0, err
	}
	checked := 0
	for _, ln := range strings.Split(string(b), "\n") {
		ln = strings.TrimSpace(ln)
		if ln == "" {
			continue
		}
		parts := strings.SplitN(ln, "  ", 2)
		if len(parts) != 2 {
			return false, checked, fmt.Errorf("export: malformed SHA256SUMS line %q", ln)
		}
		rel := strings.TrimPrefix(strings.TrimSpace(parts[1]), "./")
		sha, _, cerr := fileSHA(filepath.Join(pkg, rel))
		if cerr != nil {
			return false, checked, cerr
		}
		if sha != parts[0] {
			return false, checked, fmt.Errorf("export: checksum mismatch for %s", rel)
		}
		checked++
	}
	return checked > 0, checked, nil
}

// spotCheck extracts three tarball members and compares them byte-for-byte
// with their on-disk sources.
func spotCheck(pkg string, entries []tarEntry) ([]SpotCheck, error) {
	var picks []tarEntry
	for _, e := range entries {
		if e.srcPath == "" {
			continue
		}
		if fi, err := os.Stat(e.srcPath); err == nil && fi.Mode().IsRegular() {
			picks = append(picks, e)
		}
	}
	if len(picks) == 0 {
		return nil, fmt.Errorf("export: no source files available for spot check")
	}
	idx := []int{0, len(picks) / 2, len(picks) - 1}
	seen := map[int]bool{}
	var chosen []tarEntry
	for _, i := range idx {
		if !seen[i] {
			seen[i] = true
			chosen = append(chosen, picks[i])
		}
	}
	f, err := os.Open(filepath.Join(pkg, TarballName))
	if err != nil {
		return nil, err
	}
	defer f.Close()
	gr, err := gzip.NewReader(f)
	if err != nil {
		return nil, err
	}
	tr := tar.NewReader(gr)
	want := map[string]tarEntry{}
	for _, c := range chosen {
		want[c.name] = c
	}
	out := []SpotCheck{}
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		c, ok := want[hdr.Name]
		if !ok {
			continue
		}
		got, rerr := io.ReadAll(tr)
		if rerr != nil {
			return nil, rerr
		}
		src, rerr := os.ReadFile(c.srcPath)
		if rerr != nil {
			return nil, rerr
		}
		out = append(out, SpotCheck{
			Name:   hdr.Name,
			SHA256: hashx.Hex(got),
			Bytes:  int64(len(got)),
			Match:  string(got) == string(src),
		})
		if len(out) == len(want) {
			break
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

func fileSHA(p string) (string, int64, error) { return hashx.File(p) }

func walkFiles(pkg string) ([]string, error) {
	var rels []string
	err := filepath.WalkDir(pkg, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		rel, rerr := filepath.Rel(pkg, p)
		if rerr != nil {
			return rerr
		}
		rels = append(rels, filepath.ToSlash(rel))
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Strings(rels)
	return rels, nil
}

func countTree(pkg string) (int, int64, error) {
	rels, err := walkFiles(pkg)
	if err != nil {
		return 0, 0, err
	}
	var total int64
	for _, rel := range rels {
		_, size, cerr := fileSHA(filepath.Join(pkg, rel))
		if cerr != nil {
			return 0, 0, cerr
		}
		total += size
	}
	return len(rels), total, nil
}

func copyFile(src, dst string) error {
	b, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	return os.WriteFile(dst, b, 0o644)
}

// copyTree copies src into dst, skipping excluded relative subtrees.
func copyTree(src, dst string, excludes []string) error {
	return filepath.WalkDir(src, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, rerr := filepath.Rel(src, p)
		if rerr != nil {
			return rerr
		}
		for _, ex := range excludes {
			if rel == ex || strings.HasPrefix(rel, ex+"/") {
				if d.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
		}
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		return copyFile(p, target)
	})
}
