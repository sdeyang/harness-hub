// Package bundle implements Git history exchange via immutable bundles
// (ADR-0002 §2): history travels as a verified artifact in the shared domain,
// never as a file-synced .git directory. Creating a bundle does NOT merge
// anything — the sidecar state stays PENDING until an explicit import+merge
// has run on the receiving machine.
//
// Layout (exchange data, deliberately NOT in Git):
//
//	shared/artifacts/git-bundles/<repo>-<shortsha>-<utc>.bundle
//	shared/artifacts/git-bundles/<repo>-<shortsha>-<utc>.bundle.json
package bundle

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"hub/internal/config"
	"hub/internal/root"
)

// Status values recorded in the sidecar manifest.
const (
	StatePending  = "PENDING"
	StateImported = "IMPORTED"
)

var shaRe = regexp.MustCompile(`^[0-9a-f]{40}$`)

// Manifest is the sidecar describing one bundle. It carries only relative
// repo names — never machine-local absolute paths (shared domain rule).
type Manifest struct {
	Schema       string         `json:"schema"`
	Bundle       string         `json:"bundle"`
	RepoName     string         `json:"repo_name"`
	Branch       string         `json:"branch"`
	Head         string         `json:"head"`
	BundleSHA256 string         `json:"bundle_sha256"`
	CreatedBy    string         `json:"created_by"`
	CreatedAt    string         `json:"created_at"`
	State        string         `json:"state"`
	Imports      []ImportRecord `json:"imports,omitempty"`
}

// Import records one successful import (+merge) on a machine.
type ImportRecord struct {
	MachineID string `json:"machine_id"`
	At        string `json:"at"`
	Merged    bool   `json:"merged"`
	HeadAfter string `json:"head_after"`
	FetchRef  string `json:"fetch_ref"`
	BundleSHA string `json:"bundle_tip"`
}

// Dir returns shared/artifacts/git-bundles.
func Dir(r *root.Roots) string {
	return filepath.Join(r.Shared, "artifacts", "git-bundles")
}

func fileSHA(p string) (string, error) {
	f, err := os.Open(p)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func git(repo string, args ...string) (string, error) {
	cmd := exec.Command("git", append([]string{"-C", repo}, args...)...)
	var stderr strings.Builder
	cmd.Stderr = &stderr
	b, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("git %s: %v: %s", strings.Join(args, " "), err, strings.TrimSpace(stderr.String()))
	}
	return strings.TrimSpace(string(b)), nil
}

// ResolveRepo maps a repo argument (hub | shared | projects/<n>/repo | path)
// to an absolute repository path plus a machine-independent relative name.
func ResolveRepo(r *root.Roots, arg string) (string, string, error) {
	p := arg
	if !filepath.IsAbs(p) {
		p = filepath.Join(r.Root, filepath.Clean(p))
	}
	p = filepath.Clean(p)
	if fi, err := os.Stat(filepath.Join(p, ".git")); err != nil || !fi.IsDir() {
		return "", "", fmt.Errorf("%s is not a git repository (no .git)", p)
	}
	rel, err := filepath.Rel(r.Root, p)
	if err != nil || strings.HasPrefix(rel, "..") {
		return p, filepath.Base(p), nil
	}
	return p, filepath.ToSlash(rel), nil
}

// Create writes a bundle of the repo's current branch into the shared
// artifacts dir and returns its manifest (state=PENDING).
func Create(r *root.Roots, repoArg string) (*Manifest, error) {
	repo, name, err := ResolveRepo(r, repoArg)
	if err != nil {
		return nil, err
	}
	branch, err := git(repo, "symbolic-ref", "--short", "HEAD")
	if err != nil {
		return nil, fmt.Errorf("bundle create needs a branch head: %w", err)
	}
	head, err := git(repo, "rev-parse", "HEAD")
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(Dir(r), 0o700); err != nil {
		return nil, err
	}
	flat := strings.ReplaceAll(name, "/", "-")
	ts := time.Now().UTC().Format("20060102T150405Z")
	base := fmt.Sprintf("%s-%s-%s", flat, head[:10], ts)
	bpath := filepath.Join(Dir(r), base+".bundle")
	if _, err := git(repo, "bundle", "create", bpath, branch); err != nil {
		return nil, err
	}
	if fi, err := os.Stat(bpath); err != nil || fi.Size() == 0 {
		return nil, fmt.Errorf("bundle was not created: %s", bpath)
	}
	if err := os.Chmod(bpath, 0o444); err != nil {
		return nil, err
	}
	mid, err := config.MachineID(r.Sys)
	if err != nil {
		return nil, err
	}
	bsha, err := fileSHA(bpath)
	if err != nil {
		return nil, err
	}
	m := &Manifest{Schema: "1", Bundle: base + ".bundle", RepoName: name, Branch: branch, Head: head,
		BundleSHA256: bsha,
		CreatedBy:    mid, CreatedAt: time.Now().UTC().Format(time.RFC3339Nano), State: StatePending}
	if err := writeManifest(r, m); err != nil {
		return nil, err
	}
	return m, nil
}

func manifestPath(r *root.Roots, bundleName string) string {
	return filepath.Join(Dir(r), bundleName+".json")
}

func writeManifest(r *root.Roots, m *Manifest) error {
	b, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(Dir(r), 0o700); err != nil {
		return err
	}
	tmp := filepath.Join(Dir(r), ".tmp-"+m.Bundle+".json")
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, manifestPath(r, m.Bundle))
}

// ReadManifest loads the sidecar for a bundle (by name, path or argument).
func ReadManifest(r *root.Roots, bundleArg string) (*Manifest, error) {
	name := filepath.Base(bundleArg)
	if !strings.HasSuffix(name, ".bundle") {
		return nil, fmt.Errorf("bundle argument must end in .bundle: %s", bundleArg)
	}
	b, err := os.ReadFile(manifestPath(r, name))
	if err != nil {
		return nil, err
	}
	var m Manifest
	if err := json.Unmarshal(b, &m); err != nil {
		return nil, err
	}
	return &m, nil
}

func bundlePath(r *root.Roots, bundleArg string) (string, error) {
	p := bundleArg
	if !filepath.IsAbs(p) {
		p = filepath.Join(Dir(r), filepath.Base(p))
	}
	if _, err := os.Stat(p); err != nil {
		return "", fmt.Errorf("bundle not found: %s", p)
	}
	return filepath.Clean(p), nil
}

// Heads lists the refs a bundle carries (structure check only). A truncated
// or mangled bundle fails here, before anything can be imported.
func Heads(r *root.Roots, bundleArg string) (map[string]string, error) {
	p, err := bundlePath(r, bundleArg)
	if err != nil {
		return nil, err
	}
	out, err := git(r.Sys, "bundle", "list-heads", p)
	if err != nil {
		return nil, fmt.Errorf("REJECT: bundle structure invalid: %v", err)
	}
	heads := map[string]string{}
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		f := strings.Fields(line)
		if len(f) != 2 || !shaRe.MatchString(f[0]) {
			return nil, fmt.Errorf("REJECT: bundle has a malformed head line: %q", line)
		}
		heads[f[1]] = f[0]
	}
	if len(heads) == 0 {
		return nil, fmt.Errorf("REJECT: bundle carries no refs")
	}
	return heads, nil
}

// Verify checks structure and (when a target repo is given) prerequisites.
func Verify(r *root.Roots, bundleArg, repoArg string) (map[string]string, error) {
	heads, err := Heads(r, bundleArg)
	if err != nil {
		return nil, err
	}
	p, _ := bundlePath(r, bundleArg)
	if m, err := ReadManifest(r, p); err == nil && m.BundleSHA256 != "" {
		got, herr := fileSHA(p)
		if herr != nil {
			return heads, fmt.Errorf("REJECT: bundle unreadable: %v", herr)
		}
		if got != m.BundleSHA256 {
			return heads, fmt.Errorf("REJECT: bundle content does not match its manifest (claimed %s, actual %s)", m.BundleSHA256, got)
		}
	}
	// git's own structural + prerequisite check always runs as well
	if repoArg != "" {
		repo, _, err := ResolveRepo(r, repoArg)
		if err != nil {
			return nil, err
		}
		if _, err := git(repo, "bundle", "verify", p); err != nil {
			return heads, fmt.Errorf("REJECT: prerequisites missing in %s: %v", repo, err)
		}
	}
	return heads, nil
}

// Import fetches a bundle into a repo and optionally merges it. A failed
// verification means NO change: the repo head stays exactly as it was.
func Import(r *root.Roots, bundleArg, repoArg string, merge bool) (*ImportRecord, error) {
	heads, err := Verify(r, bundleArg, repoArg)
	if err != nil {
		return nil, err
	}
	repo, _, err := ResolveRepo(r, repoArg)
	if err != nil {
		return nil, err
	}
	p, _ := bundlePath(r, bundleArg)
	m, err := ReadManifest(r, p)
	if err != nil {
		return nil, err
	}
	refName := "refs/heads/" + m.Branch
	tip, ok := heads[refName]
	if !ok {
		if len(heads) != 1 {
			return nil, fmt.Errorf("bundle refs %v do not include %s", keys(heads), refName)
		}
		for k, v := range heads {
			refName, tip = k, v
		}
	}
	localRef := "refs/hub-bundle/" + strings.TrimPrefix(refName, "refs/heads/")
	if _, err := git(repo, "fetch", p, refName+":"+localRef); err != nil {
		return nil, fmt.Errorf("import fetch failed (nothing merged): %v", err)
	}
	imp := &ImportRecord{FetchRef: localRef, BundleSHA: tip, Merged: false}
	if merge {
		if _, err := git(repo, "-c", "user.name=hub-bundle-import", "-c", "user.email=hub@localhost",
			"merge", "--no-edit", "--ff", localRef); err != nil {
			return nil, fmt.Errorf("bundle fetched to %s but merge failed (resolve manually): %v", localRef, err)
		}
		imp.Merged = true
	}
	headAfter, _ := git(repo, "rev-parse", "HEAD")
	imp.HeadAfter = headAfter
	mid, err := config.MachineID(r.Sys)
	if err != nil {
		return nil, err
	}
	imp.MachineID = mid
	imp.At = time.Now().UTC().Format(time.RFC3339Nano)
	m.Imports = append(m.Imports, *imp)
	m.State = StateImported
	if err := writeManifest(r, m); err != nil {
		return imp, err
	}
	return imp, nil
}

func keys(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
