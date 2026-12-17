// Package upcache manages the read-only upstream cache under
// hub/var/cache/upstream/<id>/<commit>/ and verifies cache contents against
// manifest pins (HEAD commit + git tree hash + worktree cleanliness).
// Cache dirs are derived data: never in Git, never synced.
package upcache

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
)

// CacheRoot returns hub/var/cache/upstream under the system domain.
func CacheRoot(sysRoot string) string {
	return filepath.Join(sysRoot, "var", "cache", "upstream")
}

// ComponentDir returns the cache directory for one pinned component.
func ComponentDir(sysRoot, id, commit string) string {
	return filepath.Join(CacheRoot(sysRoot), id, commit)
}

func git(dir string, args ...string) (string, error) {
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	s := strings.TrimSpace(string(out))
	if err != nil {
		return s, fmt.Errorf("git %s: %w: %s", strings.Join(args, " "), err, s)
	}
	return s, nil
}

var repoSchemeRe = regexp.MustCompile(`^([A-Za-z][A-Za-z0-9+.-]*)://`)

// scpRe matches the scp-style transport shape user@host:path (no scheme).
// The host segment must not contain '/'.
var scpRe = regexp.MustCompile(`^[A-Za-z0-9._%+-]+@[^/:]+:.+`)

// allowedRepoURL is the transport gate for manifest repo URLs (audit 06
// M10). The manifest travels through peer sync, so its repo field is
// semi-trusted: ext::/config:: style transports make git execute external
// programs on BOTH machines, and a leading '-' turns the URL into a git
// command-line option. Only the transports the project actually uses pass:
// https, ssh, scp-style, and plain local paths. file:// is deliberately
// rejected — local upstreams use plain paths (fixtures, update tests), so
// the git file transport adds no supported use case, only attack surface.
func allowedRepoURL(u string) error {
	if u == "" {
		return fmt.Errorf("repo URL is empty")
	}
	if strings.HasPrefix(u, "-") {
		return fmt.Errorf("repo URL %q starts with '-': git option injection", u)
	}
	if strings.Contains(u, "::") {
		return fmt.Errorf("repo URL %q uses a forbidden git transport helper (ext::/config:: family)", u)
	}
	if m := repoSchemeRe.FindStringSubmatch(u); m != nil {
		switch strings.ToLower(m[1]) {
		case "https", "ssh":
			return nil
		default:
			return fmt.Errorf("repo URL %q: scheme %q not allowed (https/ssh/scp-style/local only)", u, m[1])
		}
	}
	if scpRe.MatchString(u) {
		return nil
	}
	if strings.HasPrefix(u, "/") || strings.HasPrefix(u, "./") || strings.HasPrefix(u, "../") {
		return nil
	}
	return fmt.Errorf("repo URL %q: not a supported transport (https/ssh/scp-style/local)", u)
}

// CloneAt fetches exactly one commit into dir (no full history, no scripts)
// and asserts HEAD == commit. refspec is used for the ls-remote comparison.
func CloneAt(repoURL, ref, commit, dir string) error {
	if err := allowedRepoURL(repoURL); err != nil {
		return err
	}
	if _, err := os.Stat(dir); err == nil {
		head, herr := git(dir, "rev-parse", "HEAD")
		if herr == nil && head == commit {
			return nil // already cached
		}
		return fmt.Errorf("cache dir %s exists but HEAD=%v != %s", dir, head, commit)
	}
	// ls-remote comparison first (P0 recipe)
	ls, err := git(".", "ls-remote", repoURL, ref)
	if err != nil {
		return fmt.Errorf("ls-remote %s %s: %w", repoURL, ref, err)
	}
	remoteSHA := strings.Fields(ls)
	if len(remoteSHA) == 0 || remoteSHA[0] != commit {
		return fmt.Errorf("ls-remote %s@%s = %q, manifest pin = %s", repoURL, ref,
			strings.Join(remoteSHA, " "), commit)
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	if _, err := git(dir, "init", "-q"); err != nil {
		return err
	}
	if _, err := git(dir, "remote", "add", "origin", repoURL); err != nil {
		return err
	}
	if _, err := git(dir, "fetch", "-q", "--depth", "1", "origin", commit); err != nil {
		return err
	}
	if _, err := git(dir, "checkout", "-q", "--detach", commit); err != nil {
		return err
	}
	head, err := git(dir, "rev-parse", "HEAD")
	if err != nil {
		return err
	}
	if head != commit {
		return fmt.Errorf("post-clone HEAD %s != pin %s", head, commit)
	}
	return nil
}

// Result is one component's verification outcome.
type Result struct {
	ID            string
	Dir           string
	CommitOK      bool
	HeadCommit    string
	TreeOK        bool
	HeadTree      string
	ManifestTree  string
	WorktreeClean bool
	WorktreeDirty []string
	Errors        []string
}

// Pass reports full consistency (commit + tree when pinned + clean worktree).
func (r *Result) Pass() bool {
	return r.CommitOK && r.TreeOK && r.WorktreeClean && len(r.Errors) == 0
}

// Verify checks one cached component against its manifest pin.
// Documented tamper behaviour: modifying a worktree file does NOT change
// HEAD (commit check still passes) but IS reported via worktree status and
// via the tree field: manifest `tree` pins HEAD^{tree}; a tampered worktree
// is detected by `git status --porcelain` and reported as WORKTREE_MODIFIED.
func Verify(sysRoot string, id, commit, treePin string) *Result {
	res := &Result{ID: id, Dir: ComponentDir(sysRoot, id, commit)}
	if _, err := os.Stat(res.Dir); err != nil {
		res.Errors = append(res.Errors, fmt.Sprintf("cache dir missing: %v", err))
		return res
	}
	head, err := git(res.Dir, "rev-parse", "HEAD")
	if err != nil {
		res.Errors = append(res.Errors, err.Error())
	} else {
		res.HeadCommit = head
		res.CommitOK = head == commit
	}
	ht, err := git(res.Dir, "rev-parse", "HEAD^{tree}")
	if err != nil {
		res.Errors = append(res.Errors, err.Error())
	} else {
		res.HeadTree = ht
		res.TreeOK = treePin == "" || ht == treePin
		res.ManifestTree = treePin
	}
	st, err := git(res.Dir, "status", "--porcelain")
	if err != nil {
		res.Errors = append(res.Errors, err.Error())
	} else {
		res.WorktreeClean = st == ""
		if st != "" {
			res.WorktreeDirty = strings.Split(st, "\n")
		}
	}
	return res
}
