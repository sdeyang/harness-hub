package mcp

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestSharedWriteRejectMatrix is the P8 hard-reject matrix: every row must
// come back as isError with a reason, and must leave no file behind. An
// empty-shell success is a phase failure.
func TestSharedWriteRejectMatrix(t *testing.T) {
	h := newSession(t)
	h.init()
	r := h.roots()

	// A directory outside the fixture for the symlink-escape rows.
	outside := t.TempDir()
	if err := os.MkdirAll(filepath.Join(r.Shared, "knowledge", "esc-target"), 0o755); err != nil {
		t.Fatal(err)
	}
	// The hub docs dir must exist so the esc-hub symlink is not dangling
	// (a dangling symlink is caught later by the no-implicit-mkdir rule).
	if err := os.MkdirAll(filepath.Join(r.Sys, "docs"), 0o755); err != nil {
		t.Fatal(err)
	}
	// symlink pointing outside the shared domain (outside the whole root)
	if err := os.Symlink(outside, filepath.Join(r.Shared, "knowledge", "esc-outside")); err != nil {
		t.Fatal(err)
	}
	// symlink pointing inside HUB_ROOT but outside shared/ (the hub domain)
	if err := os.Symlink(filepath.Join(r.Sys, "docs"), filepath.Join(r.Shared, "knowledge", "esc-hub")); err != nil {
		t.Fatal(err)
	}

	rows := []struct {
		name    string
		kind    string
		path    string
		content string
		want    []string
		check   string // path relative to HUB_ROOT that must NOT exist afterwards
	}{
		{
			name: "hub domain path", kind: "global-knowledge", path: "hub/docs/injected.md", content: "x",
			want: []string{"shared/"}, check: "hub/docs/injected.md",
		},
		{
			name: "hub src path", kind: "global-knowledge", path: "hub/src/internal/evil.go", content: "x",
			want: []string{"shared/"}, check: "hub/src/internal/evil.go",
		},
		{
			name: "projects root", kind: "global-knowledge", path: "projects/demo1/data/x.md", content: "x",
			want: []string{"shared/"}, check: "projects/demo1/data/x.md",
		},
		{
			name: "projects repo", kind: "global-knowledge", path: "projects/demo1/repo/evil.txt", content: "x",
			want: []string{"shared/"}, check: "projects/demo1/repo/evil.txt",
		},
		{
			name: "absolute system path", kind: "global-knowledge", path: "/etc/passwd", content: "x",
			want: []string{"absolute"}, check: "",
		},
		{
			name: "absolute path inside root", kind: "global-knowledge", path: r.Root + "/shared/knowledge/abs.md", content: "x",
			want: []string{"absolute"}, check: "shared/knowledge/abs.md",
		},
		{
			name: "windows drive path", kind: "global-knowledge", path: `C:\Windows\System32\x.md`, content: "x",
			want: []string{"absolute"}, check: "",
		},
		{
			name: "dot-dot traversal to hub", kind: "global-knowledge", path: "shared/knowledge/../../hub/docs/x.md", content: "x",
			want: []string{"traversal"}, check: "hub/docs/x.md",
		},
		{
			name: "dot-dot traversal outside root", kind: "global-knowledge", path: "shared/../../../etc/x.md", content: "x",
			want: []string{"traversal"}, check: "",
		},
		{
			name: "dot-dot in the middle", kind: "global-knowledge", path: "shared/knowledge/a/../b/x.md", content: "x",
			want: []string{"traversal"}, check: "",
		},
		{
			name: "symlink escape outside HUB_ROOT", kind: "global-knowledge", path: "shared/knowledge/esc-outside/x.md", content: "x",
			want: []string{"symlink escape"}, check: "",
		},
		{
			name: "symlink escape into hub domain", kind: "global-knowledge", path: "shared/knowledge/esc-hub/x.md", content: "x",
			want: []string{"symlink escape"}, check: "hub/docs/x.md",
		},
		{
			name: "protected AGENTS.md", kind: "global-knowledge", path: "shared/knowledge/AGENTS.md", content: "x",
			want: []string{"protected instruction file"}, check: "shared/knowledge/AGENTS.md",
		},
		{
			name: "protected agents.md lowercase", kind: "global-knowledge", path: "shared/knowledge/agents.md", content: "x",
			want: []string{"protected instruction file"}, check: "shared/knowledge/agents.md",
		},
		{
			name: "protected CLAUDE.md mixed case", kind: "rule", path: "shared/rules/CLAUDE.md", content: "x",
			want: []string{"protected instruction file"}, check: "shared/rules/CLAUDE.md",
		},
		{
			name: "protected Soul.md", kind: "prompt", path: "shared/prompts/Soul.md", content: "x",
			want: []string{"protected instruction file"}, check: "shared/prompts/Soul.md",
		},
		{
			name: "protected .cursorrules", kind: "global-memory", path: "shared/memory/.cursorrules", content: "x",
			want: []string{"protected instruction file"}, check: "shared/memory/.cursorrules",
		},
		{
			name: "protected AgEnTs.MD (APFS case-fold)", kind: "skill", path: "shared/skills/AgEnTs.MD", content: "x",
			want: []string{"protected instruction file"}, check: "shared/skills/AgEnTs.MD",
		},
		{
			name: "bare shared dir", kind: "global-knowledge", path: "shared", content: "x",
			want: []string{"shared/"}, check: "",
		},
		{
			name: "capitalised Shared prefix", kind: "global-knowledge", path: "Shared/knowledge/x.md", content: "x",
			want: []string{"shared/"}, check: "",
		},
		{
			name: "dot segment", kind: "global-knowledge", path: "shared/knowledge/./x.md", content: "x",
			want: []string{"'.' segment"}, check: "",
		},
		{
			name: "empty segment", kind: "global-knowledge", path: "shared//knowledge/x.md", content: "x",
			want: []string{"empty segment"}, check: "",
		},
		{
			name: "backslash path", kind: "global-knowledge", path: `shared\knowledge\x.md`, content: "x",
			want: []string{"forward slashes"}, check: "",
		},
		{
			name: "kind/pattern mismatch: skill kind into knowledge dir", kind: "skill", path: "shared/knowledge/x.md", content: "x",
			want: []string{"cross-domain"}, check: "shared/knowledge/x.md",
		},
		{
			name: "empty path", kind: "global-knowledge", path: "", content: "x",
			want: []string{"required"}, check: "",
		},
	}

	for _, row := range rows {
		t.Run(row.name, func(t *testing.T) {
			out := h.callTool("hub_shared_write", map[string]any{
				"kind": row.kind, "path": row.path, "content": row.content,
			})
			out.mustReject(t, row.want...)
			if row.check != "" {
				p := filepath.Join(r.Root, filepath.FromSlash(row.check))
				if _, err := os.Lstat(p); err == nil {
					t.Fatalf("rejection left a file behind: %s", p)
				}
			}
		})
	}
}

// TestSharedWriteRejectsNonSharedKinds covers the kinds that exist in the
// policy but live outside shared/: they must never be reachable through MCP.
func TestSharedWriteRejectsNonSharedKinds(t *testing.T) {
	h := newSession(t)
	h.init()
	for _, k := range []string{
		"system-src", "system-doc", "system-config", "system-var", "system-integration",
		"project-src", "project-data", "project-var", "bogus-kind", "",
	} {
		r := h.call("hub_shared_write", map[string]any{
			"kind": k, "path": "shared/knowledge/x.md", "content": "x",
		})
		e := r.mustErr(t, codeInvalidParams)
		if !strings.Contains(e.Message, "kind") {
			t.Fatalf("kind %q rejection must mention kind: %s", k, e.Message)
		}
	}
	// SharedTarget enforces the same rule for direct callers.
	r := h.roots()
	for _, k := range []string{"system-src", "project-data", "system-var"} {
		if _, _, err := SharedTarget(r, k, "shared/knowledge/x.md"); err == nil {
			t.Fatalf("SharedTarget accepted non-shared kind %q", k)
		}
	}
}

// TestSharedContentGuard enforces the shared-domain content rule: synced
// files must not carry machine-local absolute paths, usernames or hostname.
func TestSharedContentGuard(t *testing.T) {
	h := newSession(t)
	h.init()
	r := h.roots()
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	hn, _ := os.Hostname()

	bad := []struct{ name, content string }{
		{"home dir path", "notes live in " + home + "/stuff now"},
		{"hub root path", "the tree is at " + r.Root + " on this box"},
		{"username in path", "/home/" + filepath.Base(home) + "/private/keys"},
		{"hostname", "collected on " + hn + " by the agent"},
	}
	for _, b := range bad {
		t.Run(b.name, func(t *testing.T) {
			out := h.callTool("hub_shared_write", map[string]any{
				"kind": "global-knowledge", "path": "shared/knowledge/leak.md", "content": b.content,
			})
			out.mustReject(t, "machine-local identity")
			if _, err := os.Lstat(filepath.Join(r.Root, "shared/knowledge/leak.md")); err == nil {
				t.Fatalf("leaky content was written anyway")
			}
		})
	}

	good := []string{
		"# portable note\n\npaths are relative: shared/knowledge/x.md\n",
		"a machine-independent conclusion about the hub design",
	}
	for i, g := range good {
		h.callTool("hub_shared_write", map[string]any{
			"kind": "global-knowledge", "path": "shared/knowledge/portable-" + string(rune('a'+i)) + ".md", "content": g,
		}).mustAccept(t)
	}
}

// TestProtectedBasenameMatching covers the blacklist matcher itself.
func TestProtectedBasenameMatching(t *testing.T) {
	for _, n := range []string{"agents.md", "AGENTS.MD", "Agents.md", "clAude.md", "SOUL.md", ".cursorrules", ".CURSORRULES"} {
		if !isProtectedBasename(n) {
			t.Fatalf("%q must be protected", n)
		}
	}
	for _, n := range []string{"agents.md.bak", "readme.md", "my-agents.md", "agents.md2", "soul", "notes.md"} {
		if isProtectedBasename(n) {
			t.Fatalf("%q must not be protected", n)
		}
	}
}
