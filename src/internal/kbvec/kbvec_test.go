package kbvec

import (
	"crypto/sha256"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"hub/internal/hubinit"
	"hub/internal/kbindex"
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

// fakeEndpoint serves deterministic 1024-dim vectors derived from the input
// text (same text -> same vector; nested [[...]] shape like llama-server).
func fakeEndpoint(t *testing.T) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		var in struct {
			Input []string `json:"input"`
		}
		if err := json.NewDecoder(req.Body).Decode(&in); err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		type item struct {
			Index     int         `json:"index"`
			Embedding [][]float64 `json:"embedding"`
		}
		out := make([]item, 0, len(in.Input))
		for i, s := range in.Input {
			h := sha256.Sum256([]byte(s))
			vec := make([]float64, Dim)
			for j := range vec {
				vec[j] = float64(h[j%32])/127.0 - 1.0
			}
			out = append(out, item{Index: i, Embedding: [][]float64{vec}})
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(out)
	}))
}

func TestChunkDeterministic(t *testing.T) {
	doc := "para one\n\npara two\n\n" + strings.Repeat("x", 4000)
	c1, c2 := Chunk(doc), Chunk(doc)
	if len(c1) != len(c2) {
		t.Fatalf("chunk not deterministic: %d vs %d", len(c1), len(c2))
	}
	for i := range c1 {
		if c1[i] != c2[i] {
			t.Fatalf("chunk %d differs", i)
		}
		if len([]rune(c1[i])) > maxChunkChars {
			t.Fatalf("chunk %d exceeds budget: %d runes", i, len([]rune(c1[i])))
		}
	}
	if len(c1) < 2 {
		t.Fatalf("oversized doc must split, got %d chunks", len(c1))
	}
}

func TestEmbedStoresAndValidates(t *testing.T) {
	r := setup(t)
	writeNote(t, r, "alpha.md", "# Alpha\nDecision about gRPC retries in the gateway.\n")
	writeNote(t, r, "beta.md", "# Beta\nCache tagging uses page offsets.\n")
	if _, err := kbindex.Index(r, false); err != nil {
		t.Fatal(err)
	}
	srv := fakeEndpoint(t)
	defer srv.Close()
	res, err := Embed(r, Options{Endpoint: srv.URL})
	if err != nil {
		t.Fatal(err)
	}
	if res.Docs != 2 || res.Chunks != 2 || res.Embedded != 2 || res.Skipped != 0 || res.Deleted != 0 {
		t.Fatalf("first embed stats: %+v", res)
	}
	if res.Dims != Dim {
		t.Fatalf("dims %d != %d", res.Dims, Dim)
	}
	n, err := Count(r)
	if err != nil || n != res.Chunks {
		t.Fatalf("Count=%d err=%v want %d", n, err, res.Chunks)
	}
	// vector blob length = Dim * 4 bytes
	out, err := exec.Command("sqlite3", VecDBPath(r), "SELECT DISTINCT length(vec) FROM kb_vec;").Output()
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(string(out)) != "4096" {
		t.Fatalf("vec blob length = %q, want 4096 (%d dims x 4)", strings.TrimSpace(string(out)), Dim)
	}
	meta, err := Meta(r)
	if err != nil {
		t.Fatal(err)
	}
	if meta["dims"] != "1024" || meta["chunks"] != "2" || meta["docs"] != "2" {
		t.Fatalf("meta: %v", meta)
	}
	// FTS5 tables untouched: schema still carries domain + fts5, count intact
	sch, err := exec.Command("sqlite3", kbindex.DBPath(r),
		"SELECT sql FROM sqlite_master WHERE name IN ('files','docs');").Output()
	if err != nil {
		t.Fatal(err)
	}
	s := string(sch)
	if !strings.Contains(s, "fts5") || !strings.Contains(s, "domain") {
		t.Fatalf("FTS5 schema changed: %s", s)
	}
	if cnt, _ := kbindex.Count(r); cnt != 2 {
		t.Fatalf("FTS5 count changed: %d", cnt)
	}
}

func TestEmbedIncrementalSkips(t *testing.T) {
	r := setup(t)
	writeNote(t, r, "alpha.md", "# Alpha\nDecision about gRPC retries in the gateway.\n")
	if _, err := kbindex.Index(r, false); err != nil {
		t.Fatal(err)
	}
	srv := fakeEndpoint(t)
	defer srv.Close()
	if _, err := Embed(r, Options{Endpoint: srv.URL}); err != nil {
		t.Fatal(err)
	}
	res, err := Embed(r, Options{Endpoint: srv.URL})
	if err != nil {
		t.Fatal(err)
	}
	if res.Embedded != 0 || res.Skipped != res.Chunks || res.Deleted != 0 {
		t.Fatalf("second embed must skip everything: %+v", res)
	}
}

func TestEmbedRebuildReportsDeletions(t *testing.T) {
	r := setup(t)
	writeNote(t, r, "alpha.md", "# Alpha\nDecision about gRPC retries in the gateway.\n")
	writeNote(t, r, "beta.md", "# Beta\nCache tagging uses page offsets.\n")
	if _, err := kbindex.Index(r, false); err != nil {
		t.Fatal(err)
	}
	srv := fakeEndpoint(t)
	defer srv.Close()
	first, err := Embed(r, Options{Endpoint: srv.URL})
	if err != nil {
		t.Fatal(err)
	}
	res, err := Embed(r, Options{Endpoint: srv.URL, Rebuild: true})
	if err != nil {
		t.Fatal(err)
	}
	if res.Deleted != first.Chunks {
		t.Fatalf("rebuild deleted=%d want %d", res.Deleted, first.Chunks)
	}
	if res.Embedded != res.Chunks || res.Skipped != 0 {
		t.Fatalf("rebuild must re-embed everything: %+v", res)
	}
}

func TestEmbedStaleChunksRemoved(t *testing.T) {
	r := setup(t)
	writeNote(t, r, "alpha.md", "# Alpha\nOriginal content about gRPC.\n")
	if _, err := kbindex.Index(r, false); err != nil {
		t.Fatal(err)
	}
	srv := fakeEndpoint(t)
	defer srv.Close()
	first, err := Embed(r, Options{Endpoint: srv.URL})
	if err != nil {
		t.Fatal(err)
	}
	// change the doc -> its chunks are stale; incremental embed replaces them
	writeNote(t, r, "alpha.md", "# Alpha\nRevised content about gRPC retries.\n")
	if _, err := kbindex.Index(r, false); err != nil {
		t.Fatal(err)
	}
	res, err := Embed(r, Options{Endpoint: srv.URL})
	if err != nil {
		t.Fatal(err)
	}
	if res.Deleted != first.Chunks {
		t.Fatalf("stale deletion count=%d want %d", res.Deleted, first.Chunks)
	}
	if res.Embedded != res.Chunks {
		t.Fatalf("changed doc chunks must re-embed: %+v", res)
	}
	n, _ := Count(r)
	if n != res.Chunks {
		t.Fatalf("count after stale cleanup=%d want %d", n, res.Chunks)
	}
}

func TestEmbedLimitDoesNotDeleteOutsideScope(t *testing.T) {
	r := setup(t)
	// three docs; embed all, then a --limit 1 run must NOT delete the other two
	writeNote(t, r, "a.md", "# A\nFirst document about gRPC retries.\n")
	writeNote(t, r, "b.md", "# B\nSecond document about cache tagging.\n")
	writeNote(t, r, "c.md", "# C\nThird document about page offsets.\n")
	if _, err := kbindex.Index(r, false); err != nil {
		t.Fatal(err)
	}
	srv := fakeEndpoint(t)
	defer srv.Close()
	full, err := Embed(r, Options{Endpoint: srv.URL})
	if err != nil {
		t.Fatal(err)
	}
	lim, err := Embed(r, Options{Endpoint: srv.URL, Limit: 1})
	if err != nil {
		t.Fatal(err)
	}
	if lim.Deleted != 0 {
		t.Fatalf("--limit must not delete out-of-scope vectors, deleted=%d", lim.Deleted)
	}
	n, _ := Count(r)
	if n != full.Chunks {
		t.Fatalf("--limit shrank the store: %d != %d", n, full.Chunks)
	}
	// and a subsequent full run still converges (nothing left to embed)
	again, err := Embed(r, Options{Endpoint: srv.URL})
	if err != nil {
		t.Fatal(err)
	}
	if again.Embedded != 0 || again.Skipped != again.Chunks {
		t.Fatalf("full run after --limit must skip all: %+v", again)
	}
}

func TestEmbedEndpointFailures(t *testing.T) {
	r := setup(t)
	writeNote(t, r, "alpha.md", "# Alpha\nDecision about gRPC retries.\n")
	if _, err := kbindex.Index(r, false); err != nil {
		t.Fatal(err)
	}
	// unreachable endpoint -> error, never silent success
	_, err := Embed(r, Options{Endpoint: "http://127.0.0.1:1/embeddings"})
	if err == nil || !strings.Contains(err.Error(), "unreachable") {
		t.Fatalf("unreachable endpoint must error, got %v", err)
	}
	// wrong dimensionality -> error
	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		var in struct {
			Input []string `json:"input"`
		}
		json.NewDecoder(req.Body).Decode(&in)
		type item struct {
			Index     int         `json:"index"`
			Embedding [][]float64 `json:"embedding"`
		}
		out := make([]item, 0, len(in.Input))
		for i := range in.Input {
			out = append(out, item{Index: i, Embedding: [][]float64{make([]float64, 384)}})
		}
		json.NewEncoder(w).Encode(out)
	}))
	defer bad.Close()
	_, err = Embed(r, Options{Endpoint: bad.URL})
	if err == nil || !strings.Contains(err.Error(), "dimensionality") {
		t.Fatalf("wrong dims must error, got %v", err)
	}
}

func TestVectorSearchContract(t *testing.T) {
	r := setup(t)
	const body = "# Alpha\nDecision about gRPC retries in the gateway.\n"
	writeNote(t, r, "alpha.md", body)
	if _, err := kbindex.Index(r, false); err != nil {
		t.Fatal(err)
	}
	srv := fakeEndpoint(t)
	defer srv.Close()
	if _, err := Embed(r, Options{Endpoint: srv.URL}); err != nil {
		t.Fatal(err)
	}
	// exact chunk text (Chunk trims/trailing-newline-normalizes) -> identical
	// deterministic vector -> cosine 1.0
	hits, err := Search(r, strings.TrimSpace(body), 5, kbindex.DomainAll, srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) != 1 || hits[0].Path != "shared/knowledge/alpha.md" {
		t.Fatalf("vector search hits: %+v", hits)
	}
	if hits[0].RetrievalMode != "vector" {
		t.Fatalf("retrieval_mode = %q, want vector", hits[0].RetrievalMode)
	}
	if hits[0].Score < 0.999 {
		t.Fatalf("identical text must score ~1.0, got %f", hits[0].Score)
	}
	// empty store -> explicit error (caller decides fallback)
	r2 := setup(t)
	writeNote(t, r2, "x.md", "x\n")
	if _, err := kbindex.Index(r2, false); err != nil {
		t.Fatal(err)
	}
	if _, err := Search(r2, "x", 5, kbindex.DomainAll, srv.URL); err == nil {
		t.Fatal("empty vector store must error")
	}
}

func TestMergeContract(t *testing.T) {
	fts := []kbindex.Hit{
		{Path: "a.md", Domain: "knowledge", Snippet: "A", Rank: -1.5},
		{Path: "b.md", Domain: "docs", Snippet: "B", Rank: -0.5},
	}
	vec := []Hit{
		{Path: "b.md", Domain: "docs", Snippet: "B'", Score: 0.9},
		{Path: "c.md", Domain: "knowledge", Snippet: "C", Score: 0.7},
	}
	// fts mode: FTS5 only
	got := Merge("fts", fts, vec, 10)
	if len(got) != 2 || got[0].RetrievalMode != "fts" || got[1].RetrievalMode != "fts" {
		t.Fatalf("fts mode: %+v", got)
	}
	// vector mode: vectors only
	got = Merge("vector", fts, vec, 10)
	if len(got) != 2 || got[0].Path != "b.md" || got[0].RetrievalMode != "vector" || got[1].Path != "c.md" {
		t.Fatalf("vector mode: %+v", got)
	}
	// auto, thin FTS5 (1 < limit): supplement, dedupe by path, FTS5 preserved
	got = Merge("auto", fts[:1], vec, 10)
	if len(got) != 3 {
		t.Fatalf("auto thin: %+v", got)
	}
	if got[0].Path != "a.md" || got[0].RetrievalMode != "fts" {
		t.Fatalf("auto must keep FTS5 first: %+v", got)
	}
	if got[1].Path != "b.md" || got[1].RetrievalMode != "vector" {
		t.Fatalf("auto supplement dedupe: %+v", got)
	}
	if got[2].Path != "c.md" {
		t.Fatalf("auto supplement order: %+v", got)
	}
	// auto, FTS5 sufficient (>= limit): no vector supplementation
	got = Merge("auto", fts, vec, 2)
	if len(got) != 2 || got[0].RetrievalMode != "fts" || got[1].RetrievalMode != "fts" {
		t.Fatalf("auto sufficient: %+v", got)
	}
	// auto, empty FTS5: pure vector
	got = Merge("auto", nil, vec, 10)
	if len(got) != 2 {
		t.Fatalf("auto empty fts: %+v", got)
	}
	for _, g := range got {
		if g.RetrievalMode != "vector" {
			t.Fatalf("auto empty fts must be vector: %+v", got)
		}
	}
	// score passthrough: fts rank / vector similarity
	if got := Merge("fts", fts, nil, 10); got[0].Score != -1.5 {
		t.Fatalf("fts score passthrough: %v", got[0].Score)
	}
	if got := Merge("vector", nil, vec, 10); got[0].Score != 0.9 {
		t.Fatalf("vector score passthrough: %v", got[0].Score)
	}
}

func TestVecStoreSeparateFromFTS5(t *testing.T) {
	r := setup(t)
	writeNote(t, r, "alpha.md", "# Alpha\nDecision about gRPC retries.\n")
	if _, err := kbindex.Index(r, false); err != nil {
		t.Fatal(err)
	}
	srv := fakeEndpoint(t)
	defer srv.Close()
	if _, err := Embed(r, Options{Endpoint: srv.URL}); err != nil {
		t.Fatal(err)
	}
	// a full FTS5 rebuild must NOT wipe vectors (separate derived DB)
	if _, err := kbindex.Index(r, true); err != nil {
		t.Fatal(err)
	}
	n, err := Count(r)
	if err != nil || n == 0 {
		t.Fatalf("vectors must survive FTS5 rebuild: n=%d err=%v", n, err)
	}
	// and the vec DB path differs from the FTS5 DB path
	if VecDBPath(r) == kbindex.DBPath(r) {
		t.Fatal("vec store must be a separate file")
	}
}
