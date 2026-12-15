package mcp

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"hub/internal/domain"
	"hub/internal/pathsec"
	"hub/internal/root"
)

// sharedKinds are the write kinds whose target lives in the shared domain.
// `project-data` is deliberately absent: it maps to projects/*/data, which is
// outside shared/ and therefore rejected by the hard-reject matrix.
var sharedKinds = []string{
	"artifact",
	"cas",
	"global-knowledge",
	"global-memory",
	"prompt",
	"rule",
	"skill",
}

// protectedBasenames are instruction files the MCP surface never writes, at
// any path, case-insensitively. This is defence in depth: the hub-side core
// gate (security.protected_instruction_files) is a separate control and is
// disabled on primary, so the MCP server keeps its own blacklist.
var protectedBasenames = []string{"agents.md", "claude.md", "soul.md", ".cursorrules"}

func isSharedKind(kind string) bool {
	for _, k := range sharedKinds {
		if k == kind {
			return true
		}
	}
	return false
}

// isProtectedBasename matches the instruction-file blacklist case-insensitively
// (covers the APFS case-fold case where AGENTS.md and agents.md are the same
// file on disk).
func isProtectedBasename(name string) bool {
	n := strings.ToLower(strings.TrimSpace(name))
	for _, p := range protectedBasenames {
		if n == p {
			return true
		}
	}
	return false
}

// SharedTarget validates a hub_shared_write request and returns the absolute
// target plus its path relative to HUB_ROOT. It enforces, in order:
//
//	kind whitelist (shared domain only)
//	path shape: slash-separated, relative, no empty/dot/dot-dot segments
//	"shared/" prefix, and at least one path below it
//	protected basename blacklist
//	containment inside the shared domain
//	the full domain/pathsec policy used by `hub write`
func SharedTarget(r *root.Roots, kind, path string) (abs string, rel string, err error) {
	k, ok := domain.ParseKind(kind)
	if !ok {
		return "", "", fmt.Errorf("unknown kind %q (kinds: %s)", kind, strings.Join(domain.Kinds(), " "))
	}
	if !isSharedKind(kind) {
		return "", "", fmt.Errorf("kind %q is not a shared-domain kind (shared kinds: %s)",
			kind, strings.Join(sharedKinds, " "))
	}
	if path == "" {
		return "", "", fmt.Errorf("path is required")
	}
	if filepath.IsAbs(path) || strings.HasPrefix(path, "/") || hasWindowsDrive(path) {
		return "", "", fmt.Errorf("absolute path not allowed: %q (use a path relative to HUB_ROOT starting with shared/)", path)
	}
	if strings.ContainsRune(path, '\\') {
		return "", "", fmt.Errorf(`path %q must use forward slashes`, path)
	}
	segs := strings.Split(path, "/")
	for _, s := range segs {
		switch s {
		case "":
			return "", "", fmt.Errorf("path %q has an empty segment", path)
		case ".":
			return "", "", fmt.Errorf("path %q has a '.' segment", path)
		case "..":
			return "", "", fmt.Errorf("path traversal not allowed: %q", path)
		}
	}
	if segs[0] != "shared" {
		return "", "", fmt.Errorf("path %q must start with the shared/ domain prefix", path)
	}
	if len(segs) < 2 {
		return "", "", fmt.Errorf("path %q must name a file under shared/", path)
	}
	if isProtectedBasename(segs[len(segs)-1]) {
		return "", "", fmt.Errorf("protected instruction file %q may never be written through MCP (blacklist: %s)",
			segs[len(segs)-1], strings.Join(protectedBasenames, ", "))
	}
	cand := filepath.Join(r.Root, filepath.FromSlash(path))
	if !pathsec.Within(cand, r.Shared) {
		return "", "", fmt.Errorf("path %q resolves outside the shared domain %s", path, r.Shared)
	}
	// Reuse the CLI policy verbatim: kind pattern, containment, symlink
	// escape and device boundary.
	checked, _, err := domain.CheckWritePath(r, k, cand)
	if err != nil {
		return "", "", err
	}
	if !pathsec.Within(checked, r.Shared) {
		return "", "", fmt.Errorf("policy resolved %q outside the shared domain", checked)
	}
	rel, err = filepath.Rel(r.Root, checked)
	if err != nil {
		return "", "", err
	}
	return checked, filepath.ToSlash(rel), nil
}

func hasWindowsDrive(p string) bool {
	if len(p) < 3 || p[1] != ':' {
		return false
	}
	c := p[0]
	return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
}

// machineIdentityTokens returns strings that must never appear in synced
// shared content: this machine's HUB_ROOT, home directory, username in a path
// context, and hostname.
func machineIdentityTokens(r *root.Roots) []string {
	out := []string{r.Root}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		out = append(out, home)
		if user := filepath.Base(home); user != "" && user != "/" && user != "." {
			out = append(out, "/home/"+user+"/", "C:\\Users\\"+user)
		}
	}
	if hn, err := os.Hostname(); err == nil && hn != "" {
		out = append(out, hn)
	}
	return out
}

// SharedContentGuard enforces the shared-domain content rule: files that
// travel between machines must not carry machine-local absolute paths,
// usernames or host identity.
func SharedContentGuard(r *root.Roots, content []byte) error {
	s := string(content)
	for _, tok := range machineIdentityTokens(r) {
		if tok == "" {
			continue
		}
		if strings.Contains(s, tok) {
			return fmt.Errorf("shared content must not contain machine-local identity %q: shared files are synced across machines (use paths relative to HUB_ROOT)", tok)
		}
	}
	return nil
}

// SharedKindList is exported for tool schemas and docs.
func SharedKindList() []string {
	out := append([]string(nil), sharedKinds...)
	sort.Strings(out)
	return out
}
