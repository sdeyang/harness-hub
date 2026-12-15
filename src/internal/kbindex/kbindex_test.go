package kbindex

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"hub/internal/hubinit"
	"hub/internal/root"
)

func setup(t *testing.T) *root.Roots {
	t.Helper()
	if _, err := exec.LookPath("sqlite3"); err != nil {
		t.Skip("sqlite3 CLI not available")
	}
	hubRoot := t.TempDir()
	if err := os.MkdirAll(filepath.Join(hubRoot, "hub"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", t.TempDir())
	t.Setenv("HUB_ROOT", "")
	r, err := root.ResolveRoot(hubRoot)
	if err != nil {
		t.Fatal(err)
	}
	if err := hubinit.Run(r, os.Stdout, false); err != nil {
		t.Fatal(err)
	}
	return r
}

func writeNote(t *testing.T, r *root.Roots, rel, body string) {
	t.Helper()
	p := filepath.Join(r.Shared, "knowledge", filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func writeDoc(t *testing.T, r *root.Roots, rel, body string) {
	t.Helper()
	p := filepath.Join(r.Sys, "docs", filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestIndexSearchRebuildIncremental(t *testing.T) {
	r := setup(t)
	writeNote(t, r, "alpha.md", "# Alpha\nDecision about gRPC retries in the gateway.\n")
	writeNote(t, r, "nested/beta.md", "# Beta\nCache tagging uses page offsets.\n")

	st, err := Index(r, false)
	if err != nil {
		t.Fatal(err)
	}
	if st.Added != 2 || st.Total != 2 {
		t.Fatalf("want added=2 total=2, got %+v", st)
	}

	hits, err := Search(r, "gRPC", 10, "all")
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) != 1 || hits[0].Path != "shared/knowledge/alpha.md" {
		t.Fatalf("search gRPC: %+v", hits)
	}

	// second run: nothing changed -> all skipped
	st, err = Index(r, false)
	if err != nil {
		t.Fatal(err)
	}
	if st.Added != 0 || st.Updated != 0 || st.Deleted != 0 || st.Skipped != 2 {
		t.Fatalf("incremental no-op: %+v", st)
	}

	// modify alpha (size+mtime change) -> updated
	writeNote(t, r, "alpha.md", "# Alpha\nDecision about gRPC retries; revised with circuit breaker.\n")
	st, err = Index(r, false)
	if err != nil {
		t.Fatal(err)
	}
	if st.Updated != 1 {
		t.Fatalf("want updated=1, got %+v", st)
	}
	hits, err = Search(r, "circuit breaker", 10, "all")
	if err != nil || len(hits) != 1 {
		t.Fatalf("search after update: %+v err=%v", hits, err)
	}

	// delete beta -> deleted row drops from index
	if err := os.Remove(filepath.Join(r.Shared, "knowledge", "nested", "beta.md")); err != nil {
		t.Fatal(err)
	}
	st, err = Index(r, false)
	if err != nil {
		t.Fatal(err)
	}
	if st.Deleted != 1 {
		t.Fatalf("want deleted=1, got %+v", st)
	}
	hits, err = Search(r, "page offsets", 10, "all")
	if err != nil || len(hits) != 0 {
		t.Fatalf("deleted doc still searchable: %+v err=%v", hits, err)
	}

	// derived-data guarantee: remove DB entirely, plain index rebuilds identical results
	before, err := Search(r, "gRPC", 10, "all")
	if err != nil {
		t.Fatal(err)
	}
	for _, suffix := range []string{"", "-wal", "-shm"} {
		os.Remove(DBPath(r) + suffix)
	}
	if _, err := Index(r, false); err != nil {
		t.Fatal(err)
	}
	after, err := Search(r, "gRPC", 10, "all")
	if err != nil {
		t.Fatal(err)
	}
	bj, _ := json.Marshal(before)
	aj, _ := json.Marshal(after)
	if string(bj) != string(aj) {
		t.Fatalf("rebuild not reproducible:\n%s\n%s", bj, aj)
	}

	// --rebuild path
	if _, err := Index(r, true); err != nil {
		t.Fatal(err)
	}
	n, err := Count(r)
	if err != nil || n != 1 {
		t.Fatalf("after rebuild count=%d err=%v", n, err)
	}
}

func TestSearchInjectionSafe(t *testing.T) {
	r := setup(t)
	writeNote(t, r, "gamma.md", "one two\n")
	if _, err := Index(r, false); err != nil {
		t.Fatal(err)
	}
	// odd input must behave as a phrase, never as SQL/FTS syntax
	hits, err := Search(r, `x" OR 1=1 --`, 10, "all")
	if err != nil {
		t.Fatalf("injection attempt errored: %v", err)
	}
	if len(hits) != 0 {
		t.Fatalf("injection matched: %+v", hits)
	}
	n, err := Count(r)
	if err != nil || n != 1 {
		t.Fatalf("index damaged by injection attempt: count=%d err=%v", n, err)
	}
}

func TestListMemory(t *testing.T) {
	r := setup(t)
	base := filepath.Join(r.Shared, "memory")
	if err := os.WriteFile(filepath.Join(base, "one.md"), []byte("hello\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(base, "sub", "two.md"), []byte("world\n"), 0o644); err != nil {
		if err := os.MkdirAll(filepath.Join(base, "sub"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(base, "sub", "two.md"), []byte("world\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	ents, err := ListMemory(r)
	if err != nil {
		t.Fatal(err)
	}
	if len(ents) != 2 {
		t.Fatalf("want 2 entries (dotfiles excluded), got %+v", ents)
	}
	if ents[0].Path != "one.md" || ents[1].Path != "sub/two.md" {
		t.Fatalf("paths: %+v", ents)
	}
	// sha256("hello\n")
	const helloSHA = "5891b5b522d5df086d0ff0b110fbd9d21bb4fc7163af34d08286a2e846f6be03"
	if ents[0].SHA256 != helloSHA {
		t.Fatalf("hash mismatch: %s", ents[0].SHA256)
	}
}

func TestTwoDomainsAndFilter(t *testing.T) {
	r := setup(t)
	writeNote(t, r, "alpha.md", "# Alpha\nDecision about gRPC retries in the gateway.\n")
	writeDoc(t, r, "design/zephyr.md", "# Zephyr\nZephyr routing tables live in the docs tree.\n")

	st, err := Index(r, false)
	if err != nil {
		t.Fatal(err)
	}
	if st.Added != 2 || st.Total != 2 {
		t.Fatalf("want added=2 total=2, got %+v", st)
	}
	if st.Domains[DomainKnowledge] != 1 || st.Domains[DomainDocs] != 1 {
		t.Fatalf("per-domain counts: %+v", st.Domains)
	}

	hits, err := Search(r, "Zephyr", 10, DomainAll)
	if err != nil || len(hits) != 1 {
		t.Fatalf("search Zephyr all: %+v err=%v", hits, err)
	}
	if hits[0].Domain != DomainDocs || hits[0].Path != "hub/docs/design/zephyr.md" {
		t.Fatalf("docs hit shape: %+v", hits[0])
	}
	if strings.HasPrefix(hits[0].Path, "/") {
		t.Fatalf("absolute path leaked: %+v", hits[0])
	}

	// domain filter: cross-domain phrases must not leak
	if hits, err = Search(r, "Zephyr", 10, DomainKnowledge); err != nil || len(hits) != 0 {
		t.Fatalf("Zephyr leaked into knowledge domain: %+v err=%v", hits, err)
	}
	if hits, err = Search(r, "gRPC", 10, DomainDocs); err != nil || len(hits) != 0 {
		t.Fatalf("gRPC leaked into docs domain: %+v err=%v", hits, err)
	}
	if hits, err = Search(r, "gRPC", 10, DomainKnowledge); err != nil || len(hits) != 1 || hits[0].Domain != DomainKnowledge {
		t.Fatalf("knowledge hit: %+v err=%v", hits, err)
	}
	if _, err = Search(r, "gRPC", 10, "bogus"); err == nil {
		t.Fatal("unknown domain must error")
	}

	// incremental no-op covers both domains
	st, err = Index(r, false)
	if err != nil {
		t.Fatal(err)
	}
	if st.Added != 0 || st.Updated != 0 || st.Deleted != 0 || st.Skipped != 2 {
		t.Fatalf("incremental no-op across domains: %+v", st)
	}
}

func TestCountByDomain(t *testing.T) {
	r := setup(t)
	by0, err := CountByDomain(r)
	if err != nil {
		t.Fatal(err)
	}
	if len(by0) != 0 {
		t.Fatalf("absent index must yield empty map, got %v", by0)
	}
	writeNote(t, r, "cd1.md", "# CD1\nCount by domain knowledge probe.\n")
	writeDoc(t, r, "cd2.md", "# CD2\nCount by domain docs probe.\n")
	if _, err := Index(r, true); err != nil {
		t.Fatal(err)
	}
	by, err := CountByDomain(r)
	if err != nil {
		t.Fatal(err)
	}
	if by["knowledge"] != 1 || by["docs"] != 1 {
		t.Fatalf("by=%v, want knowledge=1 docs=1", by)
	}
	total, err := Count(r)
	if err != nil {
		t.Fatal(err)
	}
	if total != by["knowledge"]+by["docs"] {
		t.Fatalf("total=%d inconsistent with by=%v", total, by)
	}
}

func TestClearDomain(t *testing.T) {
	r := setup(t)
	writeNote(t, r, "alpha.md", "# Alpha\nKnowledge domain content zebra.\n")
	writeNote(t, r, "beta.md", "# Beta\nKnowledge domain content yak.\n")
	writeDoc(t, r, "design/gamma.md", "# Gamma\nDocs domain content zebra.\n")
	if _, err := Index(r, false); err != nil {
		t.Fatal(err)
	}
	// unknown domain errors; missing DB is a no-op
	if _, err := ClearDomain(r, "bogus"); err == nil {
		t.Fatal("unknown domain must error")
	}
	n, err := ClearDomain(r, DomainKnowledge)
	if err != nil || n != 2 {
		t.Fatalf("ClearDomain knowledge: n=%d err=%v", n, err)
	}
	by, _ := CountByDomain(r)
	if by[DomainKnowledge] != 0 || by[DomainDocs] != 1 {
		t.Fatalf("after clear: %v", by)
	}
	// incremental Index re-adds the cleared domain only
	st, err := Index(r, false)
	if err != nil {
		t.Fatal(err)
	}
	if st.Added != 2 || st.Updated != 0 || st.Total != 3 {
		t.Fatalf("re-add after clear: %+v", st)
	}
	by, _ = CountByDomain(r)
	if by[DomainKnowledge] != 2 || by[DomainDocs] != 1 {
		t.Fatalf("after re-add: %v", by)
	}
	// missing database: nothing to clear, no error
	r2 := setup(t)
	if n, err := ClearDomain(r2, DomainDocs); err != nil || n != 0 {
		t.Fatalf("missing DB clear: n=%d err=%v", n, err)
	}
}

func TestLegacyDBAutoRebuild(t *testing.T) {
	r := setup(t)
	writeNote(t, r, "alpha.md", "current knowledge content zebra\n")
	db := DBPath(r)
	if err := os.MkdirAll(filepath.Dir(db), 0o755); err != nil {
		t.Fatal(err)
	}
	// Pre-F3 database: no domain column, paths relative to shared/knowledge.
	const legacySchema = `CREATE TABLE files(path TEXT PRIMARY KEY, mtime INTEGER, size INTEGER, sha256 TEXT);
CREATE VIRTUAL TABLE docs USING fts5(path, body, tokenize='unicode61');`
	if _, err := sqlite3(db, legacySchema); err != nil {
		t.Fatal(err)
	}
	if _, err := sqlite3(db, "INSERT INTO files VALUES('alpha.md',1,10,'deadbeef'); INSERT INTO docs(path,body) VALUES('alpha.md','legacy sentinel phrase');"); err != nil {
		t.Fatal(err)
	}

	st, err := Index(r, false) // must detect the legacy schema and rebuild
	if err != nil {
		t.Fatal(err)
	}
	if st.Total != 1 || st.Added != 1 {
		t.Fatalf("legacy auto-rebuild stats: %+v", st)
	}
	if st.Domains[DomainKnowledge] != 1 {
		t.Fatalf("legacy rebuild domains: %+v", st.Domains)
	}
	if hits, err := Search(r, "sentinel", 10, DomainAll); err != nil || len(hits) != 0 {
		t.Fatalf("legacy rows survived rebuild: %+v err=%v", hits, err)
	}
	hits, err := Search(r, "zebra", 10, DomainAll)
	if err != nil || len(hits) != 1 || hits[0].Path != "shared/knowledge/alpha.md" {
		t.Fatalf("current content after legacy rebuild: %+v err=%v", hits, err)
	}
}
