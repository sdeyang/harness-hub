// Package project implements the project lifecycle: new, list, status, adopt.
// Layout per project: projects/<name>/project.toml (outside git) + repo/
// (own git repo with AGENTS.md and git-ignored .hub/) + data/ + var/{log,tmp,cache}.
package project

import (
	"archive/tar"
	"compress/gzip"
	"encoding/json"
	"fmt"
	"hub/internal/gitcmd"
	"hub/internal/hashx"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"hub/internal/atomicio"
	"hub/internal/config"
	"hub/internal/pathsec"
	"hub/internal/root"
	"hub/internal/tomlmini"
	"hub/internal/version"
)

const repoGitignore = ".hub/\n*.lock\n"

// existsDir/existsAny delegate to root (audit 07 B7: single definition).
func existsDir(p string) bool { return root.ExistsDir(p) }
func existsAny(p string) bool { return root.ExistsAny(p) }

func agentsMd(name string) string {
	return "# AGENTS.md — " + name + "\n\n" +
		"This project is managed by harness-hub at projects/" + name + "/repo/.\n\n" +
		"- Keep project source inside this repo only.\n" +
		"- Private data lives in ../data/, runtime state in ../var/ (never in git).\n" +
		"- .hub/ is local runtime state and is git-ignored.\n" +
		"- Follow the Hub three-domain rules (hub/docs/DESIGN.md): no cross-domain writes.\n"
}

func writeProjectToml(pr, name string, adopted bool) error {
	t := tomlmini.New()
	t.Set("schema", config.Schema)
	t.Set("name", name)
	t.Set("hub_version", version.Version)
	t.Set("created_at", time.Now().UTC().Format(time.RFC3339))
	if adopted {
		t.Set("adopted", "true")
	}
	return config.WriteTable(filepath.Join(pr, "project.toml"), t)
}

func scaffoldProjectDirs(pr string) error {
	for _, d := range []string{"data", "var/log", "var/tmp", "var/cache"} {
		if err := os.MkdirAll(filepath.Join(pr, d), 0o755); err != nil {
			return err
		}
	}
	return nil
}

func gitInitRepo(repo string) error {
	cmd := exec.Command("git", "-C", repo, "init", "-b", "main")
	if b, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("git init %s: %v: %s", repo, err, b)
	}
	return nil
}

// New creates a managed project.
func New(r *root.Roots, name string, out io.Writer) error {
	pr, err := r.ProjectRoot(name)
	if err != nil {
		return err
	}
	if existsAny(pr) {
		return fmt.Errorf("project already exists: %s (no overwrite)", pr)
	}
	if err := os.MkdirAll(pr, 0o755); err != nil {
		return err
	}
	repo := filepath.Join(pr, "repo")
	if err := os.MkdirAll(filepath.Join(repo, ".hub"), 0o700); err != nil {
		return err
	}
	if err := scaffoldProjectDirs(pr); err != nil {
		return err
	}
	if err := atomicio.Write(filepath.Join(repo, ".gitignore"), []byte(repoGitignore), atomicio.Options{}); err != nil {
		return err
	}
	if err := atomicio.Write(filepath.Join(repo, "AGENTS.md"), []byte(agentsMd(name)), atomicio.Options{}); err != nil {
		return err
	}
	if err := gitInitRepo(repo); err != nil {
		return err
	}
	if err := writeProjectToml(pr, name, false); err != nil {
		return err
	}
	fmt.Fprintf(out, "created project %s at %s\n", name, pr)
	return nil
}

// Info summarizes a project.
type Info struct {
	Name    string
	Path    string
	Repo    bool
	Branch  string
	Head    string
	Dirty   int
	Adopted bool
}

func statusOf(r *root.Roots, name string) (*Info, error) {
	pr, err := r.ProjectRoot(name)
	if err != nil {
		return nil, err
	}
	if !existsDir(pr) {
		return nil, fmt.Errorf("project not found: %s", name)
	}
	info := &Info{Name: name, Path: pr}
	if t, err := config.LoadTable(filepath.Join(pr, "project.toml")); err == nil {
		if v, ok := t.Get("adopted"); ok {
			info.Adopted = v == "true"
		}
	}
	repo := filepath.Join(pr, "repo")
	if existsDir(filepath.Join(repo, ".git")) {
		info.Repo = true
		if b, err := gitOut(repo, "symbolic-ref", "--short", "-q", "HEAD"); err == nil {
			info.Branch = b
		} else {
			info.Branch = "(detached)"
		}
		if h, err := gitOut(repo, "rev-parse", "--short", "HEAD"); err == nil {
			info.Head = h
		} else {
			info.Head = "no-commits"
		}
		if s, err := gitOut(repo, "status", "--porcelain"); err == nil && s != "" {
			info.Dirty = len(strings.Split(s, "\n"))
		}
	}
	return info, nil
}

// gitOut delegates to the shared wrapper (audit 07 B6).
func gitOut(repo string, args ...string) (string, error) {
	return gitcmd.Run(repo, args...)
}

// List returns all projects under the projects root.
func List(r *root.Roots) ([]*Info, error) {
	ents, err := os.ReadDir(r.Projects)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	var out []*Info
	for _, e := range ents {
		if !e.IsDir() {
			continue
		}
		if !existsAny(filepath.Join(r.Projects, e.Name(), "project.toml")) {
			continue
		}
		info, err := statusOf(r, e.Name())
		if err != nil {
			return nil, err
		}
		out = append(out, info)
	}
	return out, nil
}

// Status prints one project's details.
func Status(r *root.Roots, name string, out io.Writer) error {
	info, err := statusOf(r, name)
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "project:   %s\n", info.Name)
	fmt.Fprintf(out, "path:      %s\n", info.Path)
	fmt.Fprintf(out, "adopted:   %v\n", info.Adopted)
	if info.Repo {
		fmt.Fprintf(out, "git repo:  branch=%s head=%s dirty=%d\n", info.Branch, info.Head, info.Dirty)
	} else {
		fmt.Fprintf(out, "git repo:  MISSING (projects/<n>/repo must be its own repo)\n")
	}
	for _, d := range []string{"repo", "data", "var/log", "var/tmp", "var/cache"} {
		mark := "ok"
		if !existsDir(filepath.Join(info.Path, d)) {
			mark = "MISSING"
		}
		fmt.Fprintf(out, "  %-10s %s\n", d, mark)
	}
	return nil
}

func scanTree(rootDir string) (files int, bytes int64, err error) {
	err = filepath.WalkDir(rootDir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if d.Name() == ".git" { // count what adopt will actually copy (P2-9)
				return filepath.SkipDir
			}
			return nil
		}
		files++
		if st, err := d.Info(); err == nil {
			bytes += st.Size()
		}
		return nil
	})
	return
}

func copyTree(src, dst string) error {
	return filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, p)
		if err != nil {
			return err
		}
		// P2-9 (audit 3A): .git directories carry machine-local state —
		// remote URLs (often private), credentials in url.include files,
		// executable hooks. The adopted tree lives under projects/ and
		// syncs through Syncthing; shipping .git would leak that state to
		// every peer. Adopted projects start as plain trees; the owner
		// runs git init / hub project tooling locally.
		if d.IsDir() && d.Name() == ".git" {
			return filepath.SkipDir
		}
		tp := filepath.Join(dst, rel)
		switch {
		case d.Type()&os.ModeSymlink != 0:
			tgt, err := os.Readlink(p)
			if err != nil {
				return err
			}
			return os.Symlink(tgt, tp)
		case d.IsDir():
			st, err := os.Stat(p)
			if err != nil {
				return err
			}
			return os.MkdirAll(tp, st.Mode().Perm())
		default:
			st, err := os.Lstat(p)
			if err != nil {
				return err
			}
			data, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			return os.WriteFile(tp, data, st.Mode().Perm())
		}
	})
}

// ensureRepoHygiene makes sure the copied repo ignores .hub/ and has AGENTS.md.
func ensureRepoHygiene(repo, name string) error {
	gi := filepath.Join(repo, ".gitignore")
	need := true
	if b, err := os.ReadFile(gi); err == nil {
		for _, line := range strings.Split(string(b), "\n") {
			if strings.TrimSpace(line) == ".hub/" {
				need = false
				break
			}
		}
		if need {
			f, err := os.OpenFile(gi, os.O_APPEND|os.O_WRONLY, 0o644)
			if err != nil {
				return err
			}
			defer f.Close()
			sep := ""
			if len(b) > 0 && b[len(b)-1] != '\n' {
				sep = "\n"
			}
			if _, err := f.WriteString(sep + repoGitignore); err != nil {
				return err
			}
		}
	} else if os.IsNotExist(err) {
		if err := atomicio.Write(gi, []byte(repoGitignore), atomicio.Options{}); err != nil {
			return err
		}
	} else {
		return err
	}
	agents := filepath.Join(repo, "AGENTS.md")
	if !existsAny(agents) {
		return atomicio.Write(agents, []byte(agentsMd(name)), atomicio.Options{})
	}
	return nil
}

// Adopt imports an existing directory as a project by copying it (the
// original stays untouched). Refuses to overwrite an existing project.
func Adopt(r *root.Roots, src, name string, dryRun bool, out io.Writer) error {
	sabs, err := filepath.Abs(src)
	if err != nil {
		return err
	}
	st, err := os.Stat(sabs)
	if err != nil {
		return fmt.Errorf("adopt source: %w", err)
	}
	if !st.IsDir() {
		return fmt.Errorf("adopt source is not a directory: %s", sabs)
	}
	if name == "" {
		name = filepath.Base(sabs)
	}
	pr, err := r.ProjectRoot(name)
	if err != nil {
		return err
	}
	if existsAny(pr) {
		return fmt.Errorf("target project already exists: %s (adopt never overwrites)", pr)
	}
	if pathsec.Within(sabs, r.Projects) {
		return fmt.Errorf("source is already inside the projects root: %s", sabs)
	}
	files, size, err := scanTree(sabs)
	if err != nil {
		return err
	}
	if dryRun {
		fmt.Fprintf(out, "DRY-RUN adopt %s -> %s\n", sabs, pr)
		fmt.Fprintf(out, "  files=%d bytes=%d git=%t\n", files, size, existsDir(filepath.Join(sabs, ".git")))
		fmt.Fprintf(out, "  plan: copy tree into repo/ (original untouched; .git excluded — remote URLs/hooks are machine-local), add project.toml + data/ + var/, ensure .gitignore covers .hub/\n")
		return nil
	}
	if err := os.MkdirAll(pr, 0o755); err != nil {
		return err
	}
	repo := filepath.Join(pr, "repo")
	if err := copyTree(sabs, repo); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Join(repo, ".hub"), 0o700); err != nil {
		return err
	}
	if err := ensureRepoHygiene(repo, name); err != nil {
		return err
	}
	if err := scaffoldProjectDirs(pr); err != nil {
		return err
	}
	if err := writeProjectToml(pr, name, true); err != nil {
		return err
	}
	fmt.Fprintf(out, "adopted %s -> %s (original untouched)\n", sabs, pr)
	return nil
}

// ArchiveResult describes one non-destructive project archive.
type ArchiveResult struct {
	Name       string `json:"name"`
	Archive    string `json:"archive"`
	SHA256     string `json:"sha256"`
	Bytes      int64  `json:"bytes"`
	Files      int    `json:"files"`
	ArchivedAt string `json:"archived_at"`
}

// Archive packages a project directory into a deterministic tar.gz under
// hub/var/archives/projects/ (hub-owned derived data). Non-destructive:
// the project tree is only read, never moved or deleted.
func Archive(r *root.Roots, name string, out io.Writer) (*ArchiveResult, error) {
	if err := root.ValidateName(name); err != nil {
		return nil, err
	}
	pr, err := r.ProjectRoot(name)
	if err != nil {
		return nil, err
	}
	st, err := os.Stat(pr)
	if err != nil || !st.IsDir() {
		return nil, fmt.Errorf("project not found: %s", name)
	}

	// deterministic file list: sorted relative paths, regular files only
	var rels []string
	err = filepath.WalkDir(pr, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		if !d.Type().IsRegular() {
			return nil // skip symlinks/sockets/etc.
		}
		rel, err := filepath.Rel(pr, p)
		if err != nil {
			return err
		}
		rels = append(rels, rel)
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Strings(rels)

	archDir := filepath.Join(r.Sys, "var", "archives", "projects")
	if err := os.MkdirAll(archDir, 0o700); err != nil {
		return nil, err
	}
	ts := root.UTCStamp()
	archive := filepath.Join(archDir, name+"-"+ts+".tar.gz")

	f, err := os.Create(archive)
	if err != nil {
		return nil, err
	}
	gz := gzip.NewWriter(f)
	tw := tar.NewWriter(gz)
	// failArchive collapses the four identical cleanup blocks (audit 07 B3).
	failArchive := func(e error) error {
		tw.Close()
		gz.Close()
		f.Close()
		os.Remove(archive)
		return e
	}
	var total int64
	for _, rel := range rels {
		abs := filepath.Join(pr, rel)
		fi, err := os.Stat(abs)
		if err != nil {
			return nil, failArchive(err)
		}
		hdr := &tar.Header{
			Name:    rel,
			Mode:    int64(fi.Mode().Perm()),
			Size:    fi.Size(),
			ModTime: time.Time{}, // deterministic
			Format:  tar.FormatGNU,
		}
		if err := tw.WriteHeader(hdr); err != nil {
			return nil, failArchive(err)
		}
		sf, err := os.Open(abs)
		if err != nil {
			return nil, failArchive(err)
		}
		// streamed: a large source file must not be buffered whole (audit 3A P2-8)
		cw, err := io.Copy(tw, sf)
		sf.Close()
		if err != nil {
			return nil, failArchive(err)
		}
		total += cw
	}
	if err := tw.Close(); err != nil {
		f.Close()
		os.Remove(archive)
		return nil, err
	}
	if err := gz.Close(); err != nil {
		f.Close()
		os.Remove(archive)
		return nil, err
	}
	if err := f.Close(); err != nil {
		os.Remove(archive)
		return nil, err
	}

	sha, arcSize, err := hashx.File(archive) // streamed, no full-archive buffer
	if err != nil {
		return nil, err
	}
	if err := os.WriteFile(archive+".sha256", []byte(sha+"  "+filepath.Base(archive)+"\n"), 0o600); err != nil {
		return nil, err
	}

	res := &ArchiveResult{
		Name:       name,
		Archive:    archive,
		SHA256:     sha,
		Bytes:      arcSize,
		Files:      len(rels),
		ArchivedAt: time.Now().UTC().Format(time.RFC3339),
	}
	rec, err := json.MarshalIndent(res, "", "  ")
	if err != nil {
		return nil, err
	}
	if err := os.WriteFile(strings.TrimSuffix(archive, ".tar.gz")+".archive.json", append(rec, '\n'), 0o600); err != nil {
		return nil, err
	}
	fmt.Fprintf(out, "ARCHIVED %s -> %s (%d files, %d bytes, sha256 %s)\n", name, archive, res.Files, res.Bytes, sha)
	return res, nil
}
