package mcp

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSharedWriteHappyPath(t *testing.T) {
	h := newSession(t)
	h.init()
	r := h.roots()
	content := "# P8 note\n\nwritten through the MCP surface\n"
	res := h.callTool("hub_shared_write", map[string]any{
		"kind": "global-knowledge", "path": "shared/knowledge/p8.md", "content": content,
	}).mustAccept(t)

	sum := sha256.Sum256([]byte(content))
	want := hex.EncodeToString(sum[:])
	if res["sha256"] != want {
		t.Fatalf("sha256 = %v, want %s", res["sha256"], want)
	}
	if res["bytes"] != float64(len(content)) {
		t.Fatalf("bytes = %v, want %d", res["bytes"], len(content))
	}
	if res["path"] != "shared/knowledge/p8.md" {
		t.Fatalf("path = %v (must be HUB_ROOT-relative, never absolute)", res["path"])
	}
	if filepath.IsAbs(res["path"].(string)) {
		t.Fatalf("returned path is absolute: %v", res["path"])
	}
	got, err := os.ReadFile(filepath.Join(r.Root, "shared/knowledge/p8.md"))
	if err != nil {
		t.Fatalf("file not on disk: %v", err)
	}
	if string(got) != content {
		t.Fatalf("content mismatch: %q", got)
	}
	// No temp litter left behind next to the target.
	entries, err := os.ReadDir(filepath.Join(r.Shared, "knowledge"))
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".tmp-") {
			t.Fatalf("temp file left behind: %s", e.Name())
		}
	}
}

func TestSharedWriteOverwriteBacksUpPrevious(t *testing.T) {
	h := newSession(t)
	h.init()
	r := h.roots()
	p := "shared/knowledge/versioned.md"
	h.callTool("hub_shared_write", map[string]any{"kind": "global-knowledge", "path": p, "content": "v1"}).mustAccept(t)
	h.callTool("hub_shared_write", map[string]any{"kind": "global-knowledge", "path": p, "content": "v2"}).mustAccept(t)

	got, err := os.ReadFile(filepath.Join(r.Root, p))
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "v2" {
		t.Fatalf("target = %q, want v2", got)
	}
	found := false
	bdir := filepath.Join(r.Sys, "var", "backup")
	filepath.WalkDir(bdir, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		if b, err := os.ReadFile(path); err == nil && string(b) == "v1" {
			found = true
		}
		return nil
	})
	if !found {
		t.Fatalf("the previous version was not backed up under %s", bdir)
	}
}

func TestSharedWriteNoImplicitMkdir(t *testing.T) {
	h := newSession(t)
	h.init()
	r := h.roots()
	out := h.callTool("hub_shared_write", map[string]any{
		"kind": "global-knowledge", "path": "shared/knowledge/nope/deep/x.md", "content": "x",
	})
	out.mustReject(t, "does not exist")
	if fi, err := os.Lstat(filepath.Join(r.Shared, "knowledge", "nope")); err == nil && fi.IsDir() {
		t.Fatalf("a rejected write created a directory")
	}
}

// TestSharedWriteAllSevenKinds proves every shared-domain kind reaches its
// own directory through the policy.
func TestSharedWriteAllSevenKinds(t *testing.T) {
	h := newSession(t)
	h.init()
	r := h.roots()
	// hubinit only scaffolds skills/knowledge/memory/rules/prompts; the
	// exchange dirs (data, artifacts) exist on a real tree, create them here.
	for _, d := range []string{"data", "artifacts"} {
		if err := os.MkdirAll(filepath.Join(r.Shared, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	rows := []struct{ kind, path string }{
		{"global-knowledge", "shared/knowledge/k.md"},
		{"global-memory", "shared/memory/m.md"},
		{"skill", "shared/skills/s.md"},
		{"rule", "shared/rules/r.md"},
		{"prompt", "shared/prompts/p.md"},
		{"artifact", "shared/artifacts/a.md"},
		{"cas", "shared/data/c.md"},
	}
	for _, row := range rows {
		t.Run(row.kind, func(t *testing.T) {
			res := h.callTool("hub_shared_write", map[string]any{
				"kind": row.kind, "path": row.path, "content": "payload for " + row.kind + "\n",
			}).mustAccept(t)
			if res["path"] != row.path {
				t.Fatalf("path = %v, want %s", res["path"], row.path)
			}
			if _, err := os.ReadFile(filepath.Join(r.Root, filepath.FromSlash(row.path))); err != nil {
				t.Fatalf("file missing: %v", err)
			}
		})
	}
}

func TestCasPutGetRoundtrip(t *testing.T) {
	h := newSession(t)
	h.init()
	content := "cross-machine payload\n"
	res := h.callTool("hub_cas_put", map[string]any{"content": content, "name": "p8-ref"}).mustAccept(t)
	sum := sha256.Sum256([]byte(content))
	sha := hex.EncodeToString(sum[:])
	if res["sha256"] != sha {
		t.Fatalf("cas_put sha = %v, want %s", res["sha256"], sha)
	}
	got := h.callTool("hub_cas_get", map[string]any{"sha": sha}).mustAccept(t)
	if got["content"] != content {
		t.Fatalf("cas_get content = %v", got["content"])
	}
	byName := h.callTool("hub_cas_get", map[string]any{"name": "p8-ref"}).mustAccept(t)
	if byName["sha256"] != sha {
		t.Fatalf("cas_get by name = %v", byName)
	}
	// expect_sha mismatch must reject and store nothing.
	h.callTool("hub_cas_put", map[string]any{"content": "other", "expect_sha": sha}).mustReject(t, "hash mismatch")
	st := h.callTool("hub_cas_status", nil).mustAccept(t)
	if n, _ := st["blobs"].(float64); n != 1 {
		t.Fatalf("cas blobs = %v, want 1 (rejected blob not stored)", st["blobs"])
	}
	// hub_cas_get with neither sha nor name is a rejection, not a shell success.
	h.callTool("hub_cas_get", map[string]any{}).mustReject(t, "sha or name")
}

func TestCasGetPendingIsNotFabricated(t *testing.T) {
	h := newSession(t)
	h.init()
	// A ref whose blob has not arrived (peer-written ref, no blob) => SYNC_PENDING.
	r := h.roots()
	refs := filepath.Join(r.Shared, "data", "refs")
	if err := os.MkdirAll(refs, 0o700); err != nil {
		t.Fatal(err)
	}
	ghost := strings.Repeat("a", 64)
	body, _ := json.Marshal(map[string]any{"name": "ghost", "sha256": ghost, "size": 3, "created_by": "peer", "created_at": "2026-12-13T00:00:00Z"})
	if err := os.WriteFile(filepath.Join(refs, "ghost.json"), body, 0o600); err != nil {
		t.Fatal(err)
	}
	out := h.callTool("hub_cas_get", map[string]any{"name": "ghost"})
	out.mustReject(t, "SYNC_PENDING")
	// Nothing was created to "repair" the missing blob: walk the whole CAS
	// tree and require that no file named after the pending hash appeared.
	found := false
	filepath.WalkDir(filepath.Join(r.Shared, "data"), func(path string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() && strings.Contains(filepath.Base(path), ghost) {
			found = true
		}
		return nil
	})
	if found {
		t.Fatalf("a pending blob was fabricated")
	}
}

func TestSessionAppendWritesShard(t *testing.T) {
	h := newSession(t)
	h.init()
	r := h.roots()
	res := h.callTool("hub_session_append", map[string]any{
		"harness": "hermes", "kind": "note", "text": "P8 wrote through MCP",
	}).mustAccept(t)
	if res["harness"] != "hermes" {
		t.Fatalf("harness = %v", res["harness"])
	}
	if res["seq"] != float64(1) {
		t.Fatalf("seq = %v, want 1", res["seq"])
	}
	mid := res["machine_id"].(string)
	shard := filepath.Join(r.Shared, "artifacts", "sessions", "hermes", mid, "open-"+mid+".jsonl")
	b, err := os.ReadFile(shard)
	if err != nil {
		t.Fatalf("shard not written: %v", err)
	}
	lines := strings.Split(strings.TrimSpace(string(b)), "\n")
	if len(lines) != 1 {
		t.Fatalf("shard has %d lines, want 1", len(lines))
	}
	var ev map[string]any
	if err := json.Unmarshal([]byte(lines[0]), &ev); err != nil {
		t.Fatalf("shard line is not JSON: %v", err)
	}
	if ev["kind"] != "note" {
		t.Fatalf("event kind = %v", ev["kind"])
	}
	pl, _ := ev["payload"].(map[string]any)
	if pl["text"] != "P8 wrote through MCP" {
		t.Fatalf("payload = %v", ev["payload"])
	}
	// Second append increments seq in the same shard.
	h.callTool("hub_session_append", map[string]any{"harness": "hermes", "text": "second"}).mustAccept(t)
	h.callTool("hub_session_list", map[string]any{"harness": "hermes"}).mustAccept(t)
	// Invalid harness id is rejected (path-shape safety).
	h.callTool("hub_session_append", map[string]any{"harness": "../evil", "text": "x"}).mustReject(t, "harness")
}

func TestProjectNewThroughMCP(t *testing.T) {
	h := newSession(t)
	h.init()
	r := h.roots()
	h.callTool("hub_project_new", map[string]any{"name": "p8proj"}).mustAccept(t)
	repo := filepath.Join(r.Projects, "p8proj", "repo")
	if fi, err := os.Stat(filepath.Join(repo, ".git")); err != nil || !fi.IsDir() {
		t.Fatalf("project repo not created: %v", err)
	}
	// Never overwrites.
	h.callTool("hub_project_new", map[string]any{"name": "p8proj"}).mustReject(t, "already exists")
	// Invalid names rejected by the project name policy.
	h.callTool("hub_project_new", map[string]any{"name": "Bad Name"}).mustReject(t, "invalid project name")
}

func TestConflictRecordScanFind(t *testing.T) {
	h := newSession(t)
	h.init()
	r := h.roots()
	p := "shared/knowledge/doc.md"
	h.callTool("hub_shared_write", map[string]any{"kind": "global-knowledge", "path": p, "content": "base"}).mustAccept(t)
	rec := h.callTool("hub_conflict_record", map[string]any{"path": p}).mustAccept(t)
	if rec["path"] != p {
		t.Fatalf("record path = %v", rec["path"])
	}
	if rec["sha256"] == "" || rec["base_sha256"] == "" {
		t.Fatalf("record missing hashes: %v", rec)
	}
	scan := h.callTool("hub_conflict_scan", nil).mustAccept(t)
	if scan["conflicts"] != float64(0) {
		t.Fatalf("fresh record must not be a conflict: %v", scan)
	}
	// A Syncthing-style conflict file is detected, never renamed or deleted.
	cf := filepath.Join(r.Shared, "knowledge", "doc.md.sync-conflict-20261213-010101-PEER.json")
	if err := os.WriteFile(cf, []byte("peer"), 0o600); err != nil {
		t.Fatal(err)
	}
	find := h.callTool("hub_conflict_find", nil).mustAccept(t)
	if find["count"] != float64(1) {
		t.Fatalf("conflict_find count = %v, want 1", find["count"])
	}
	if _, err := os.Lstat(cf); err != nil {
		t.Fatalf("conflict detection touched the original file")
	}
	// conflict_record outside shared/ is rejected.
	h.callTool("hub_conflict_record", map[string]any{"path": "hub/docs/x.md"}).mustReject(t, "shared/")
}
