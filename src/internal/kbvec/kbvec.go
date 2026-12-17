// Package kbvec implements the F6 semantic layer: chunked embeddings of KB
// documents, stored in NEW tables (kb_vec + kb_vec_meta) inside a SEPARATE
// derived database (hub/var/kb/knowledge-vec.db). The FTS5 database
// (knowledge-fts5.db) and its files/docs tables are never modified — FTS5
// stays exactly as before, and a full `hub reindex` rebuild does not wipe
// vectors. Vectors are pure derived data: deleting the file and re-running
// `hub knowledge embed` reproduces them.
//
// The embedding endpoint is the local llama-server (systemd user unit
// hub-embedding, port 8912, Qwen3-Embedding-0.6B-Q8_0, 1024 dims, no auth —
// never log or store tokens). The hub binary stays dependency-free: net/http
// (stdlib) only; sqlite3 CLI remains the system tool for storage.
package kbvec

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"hub/internal/kbindex"
	"hub/internal/root"
	"hub/internal/version"
)

// Dim is the embedding dimensionality (Qwen3-Embedding-0.6B-Q8_0).
const Dim = 1024

// DefaultEndpoint is the local embedding endpoint (no auth; never log tokens).
const DefaultEndpoint = "http://127.0.0.1:8912/embeddings"

const (
	maxChunkChars = 1500              // chunk budget in characters (paragraph-accumulated)
	batchSize     = 8                 // inputs per HTTP request (llama-server --parallel 1)
	httpTimeout   = 120 * time.Second // per-request timeout
)

// VecDBPath returns the vector database path (derived data, separate file).
func VecDBPath(r *root.Roots) string {
	return filepath.Join(kbindex.KBDir(r), "knowledge-vec.db")
}

func vecSchemaSQL() string {
	return `CREATE TABLE IF NOT EXISTS kb_vec(chunk_id TEXT PRIMARY KEY, path TEXT, domain TEXT, seq INTEGER, text TEXT, vec BLOB, sha256 TEXT);
CREATE TABLE IF NOT EXISTS kb_vec_meta(key TEXT PRIMARY KEY, value TEXT);
CREATE INDEX IF NOT EXISTS kb_vec_path ON kb_vec(path);`
}

// runSQL executes SQL through the sqlite3 CLI (stdin), with extra CLI flags.
func runSQL(db string, sql string, args ...string) (string, error) {
	full := append([]string{db}, args...)
	cmd := exec.Command("sqlite3", full...)
	cmd.Stdin = strings.NewReader(sql)
	var out, errb bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errb
	if err := cmd.Run(); err != nil {
		return out.String(), fmt.Errorf("sqlite3 %v: %w: %s", args, err, strings.TrimSpace(errb.String()))
	}
	return out.String(), nil
}

func sqlStr(s string) string { return "'" + strings.ReplaceAll(s, "'", "''") + "'" }

// Chunk splits a document into paragraph-accumulated chunks of at most
// maxChunkChars characters; oversized paragraphs are hard-split on rune
// boundaries. Deterministic: same input -> same chunk sequence.
func Chunk(doc string) []string {
	doc = strings.ReplaceAll(doc, "\r\n", "\n")
	var chunks []string
	var cur []string
	curLen := 0
	flush := func() {
		if len(cur) > 0 {
			chunks = append(chunks, strings.Join(cur, "\n\n"))
			cur, curLen = nil, 0
		}
	}
	for _, para := range strings.Split(doc, "\n\n") {
		para = strings.TrimSpace(para)
		if para == "" {
			continue
		}
		for len([]rune(para)) > maxChunkChars {
			flush()
			r := []rune(para)
			for len(r) > maxChunkChars {
				chunks = append(chunks, string(r[:maxChunkChars]))
				r = r[maxChunkChars:]
			}
			para = string(r)
		}
		if len(cur) > 0 && curLen+len(para)+2 > maxChunkChars {
			flush()
		}
		cur = append(cur, para)
		curLen += len(para) + 2
	}
	flush()
	return chunks
}

type chunkRow struct {
	id     string // chunk_id = sha256(path|seq|text), stable per content
	path   string
	domain string
	seq    int
	text   string
	sha    string // sha256(text)
}

func makeChunkRow(path, domain string, seq int, text string) chunkRow {
	h := sha256.Sum256([]byte(text))
	id := sha256.Sum256([]byte(path + "\x00" + strconv.Itoa(seq) + "\x00" + text))
	return chunkRow{
		id:     hex.EncodeToString(id[:]),
		path:   path,
		domain: domain,
		seq:    seq,
		text:   text,
		sha:    hex.EncodeToString(h[:]),
	}
}

// Options configures one Embed run.
type Options struct {
	Endpoint string // embedding endpoint URL (default DefaultEndpoint)
	Limit    int    // max documents to process (0 = all; sorted by path)
	Rebuild  bool   // clear all existing vectors first (deletion count reported)
}

// Result reports one Embed run.
type EmbedResult struct {
	Endpoint string            `json:"endpoint"`
	Docs     int               `json:"docs"`
	Chunks   int               `json:"chunks"`
	Embedded int               `json:"embedded"`
	Skipped  int               `json:"skipped"`
	Deleted  int               `json:"deleted"`
	Dims     int               `json:"dims"`
	DB       string            `json:"db"`
	Meta     map[string]string `json:"meta"`
}

// fileRow is one indexed document (from the FTS5 files table: source of truth).
type fileRow struct {
	path   string
	domain string
}

func indexedFiles(db string) ([]fileRow, error) {
	out, err := runSQL(db, "SELECT path||'|'||domain FROM files ORDER BY path;", "-separator", "|")
	if err != nil {
		return nil, err
	}
	var rows []fileRow
	for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
		if line == "" {
			continue
		}
		i := strings.LastIndex(line, "|")
		if i <= 0 {
			continue
		}
		rows = append(rows, fileRow{path: line[:i], domain: line[i+1:]})
	}
	return rows, nil
}

// Embed chunks the indexed KB documents, calls the embedding endpoint and
// stores 1024-dim vectors in kb_vec (separate derived DB). Endpoint
// unreachable or wrong dimensionality -> error (never a silent success).
// Incremental by default: chunks already stored with the same sha are
// skipped; stale chunks (changed/removed docs) are deleted and reported.
func Embed(r *root.Roots, opts Options) (*EmbedResult, error) {
	if opts.Endpoint == "" {
		opts.Endpoint = DefaultEndpoint
	}
	ftsDB := kbindex.DBPath(r)
	if _, err := os.Stat(ftsDB); err != nil {
		return nil, fmt.Errorf("knowledge index missing (run: hub reindex): %w", err)
	}
	if err := os.MkdirAll(kbindex.KBDir(r), 0o755); err != nil {
		return nil, err
	}
	db := VecDBPath(r)
	if _, err := runSQL(db, vecSchemaSQL()); err != nil {
		return nil, err
	}
	files, err := indexedFiles(ftsDB)
	if err != nil {
		return nil, err
	}
	if opts.Limit > 0 && len(files) > opts.Limit {
		files = files[:opts.Limit]
	}
	// desired chunk set (deterministic order: path, then seq)
	var desired []chunkRow
	for _, f := range files {
		b, err := os.ReadFile(filepath.Join(r.Root, filepath.FromSlash(f.path)))
		if err != nil {
			continue // unreadable doc contributes zero chunks (derived data)
		}
		for i, c := range Chunk(string(b)) {
			desired = append(desired, makeChunkRow(f.path, f.domain, i, c))
		}
	}
	// current stored state: "path|seq" -> sha
	cur := map[string]string{}
	out, err := runSQL(db, "SELECT path||'|'||seq||'|'||COALESCE(sha256,'') FROM kb_vec;", "-separator", "|")
	if err != nil {
		return nil, err
	}
	for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
		if line == "" {
			continue
		}
		parts := strings.Split(line, "|")
		if len(parts) >= 3 {
			cur[parts[0]+"|"+parts[1]] = parts[2]
		}
	}
	res := &EmbedResult{Endpoint: opts.Endpoint, Docs: len(files), Chunks: len(desired), Dims: Dim, DB: db}
	// deletions: rebuild clears everything; otherwise stale (path,seq) rows
	want := map[string]string{}
	for _, c := range desired {
		want[c.path+"|"+strconv.Itoa(c.seq)] = c.sha
	}
	delCount := 0
	if opts.Rebuild {
		out, err := runSQL(db, "SELECT count(*) FROM kb_vec;")
		if err != nil {
			return nil, err
		}
		delCount, _ = strconv.Atoi(strings.TrimSpace(out))
		if _, err := runSQL(db, "DELETE FROM kb_vec;"); err != nil {
			return nil, err
		}
		cur = map[string]string{}
	} else if opts.Limit == 0 {
		// Stale cleanup only on a FULL scan: with --limit the desired set is an
		// intentional subset, so rows outside it are NOT stale and must survive.
		var del strings.Builder
		for key, sha := range cur {
			w, ok := want[key]
			if !ok || w != sha {
				delCount++
				parts := strings.SplitN(key, "|", 2)
				fmt.Fprintf(&del, "DELETE FROM kb_vec WHERE path=%s AND seq=%s;\n", sqlStr(parts[0]), parts[1])
			}
		}
		if delCount > 0 {
			if _, err := runSQL(db, del.String()); err != nil {
				return nil, err
			}
		}
	}
	res.Deleted = delCount
	// missing chunks -> embed in batches, insert per batch (idempotent resume)
	var missing []chunkRow
	for _, c := range desired {
		key := c.path + "|" + strconv.Itoa(c.seq)
		if cur[key] != c.sha {
			missing = append(missing, c)
		}
	}
	res.Skipped = len(desired) - len(missing)
	for start := 0; start < len(missing); start += batchSize {
		end := start + batchSize
		if end > len(missing) {
			end = len(missing)
		}
		batch := missing[start:end]
		texts := make([]string, len(batch))
		for i, c := range batch {
			texts[i] = c.text
		}
		vecs, err := embedTexts(opts.Endpoint, texts)
		if err != nil {
			return res, err
		}
		var b strings.Builder
		for i, c := range batch {
			fmt.Fprintf(&b, "INSERT OR REPLACE INTO kb_vec(chunk_id,path,domain,seq,text,vec,sha256) VALUES(%s,%s,%s,%d,%s,x'%s',%s);\n",
				sqlStr(c.id), sqlStr(c.path), sqlStr(c.domain), c.seq, sqlStr(c.text), encodeVec(vecs[i]), sqlStr(c.sha))
		}
		if _, err := runSQL(db, b.String()); err != nil {
			return res, err
		}
		res.Embedded += len(batch)
	}
	// metadata
	res.Meta = map[string]string{
		"dims":     strconv.Itoa(Dim),
		"model":    "Qwen3-Embedding-0.6B-Q8_0 (llama-server)",
		"endpoint": opts.Endpoint,
		"built_at": time.Now().UTC().Format(time.RFC3339),
		"chunks":   strconv.Itoa(res.Embedded + res.Skipped),
		"docs":     strconv.Itoa(res.Docs),
		"version":  version.Version,
	}
	var mb strings.Builder
	for k, v := range res.Meta {
		fmt.Fprintf(&mb, "INSERT OR REPLACE INTO kb_vec_meta(key,value) VALUES(%s,%s);\n", sqlStr(k), sqlStr(v))
	}
	if _, err := runSQL(db, mb.String()); err != nil {
		return nil, err
	}
	return res, nil
}

// embedTexts calls the endpoint for each text batch and returns validated
// 1024-dim vectors. Response shape: [{"index":i,"embedding":[[...]]}] (the
// embedding is nested one level); anything else is an error.
func embedTexts(endpoint string, texts []string) ([][]float32, error) {
	var all [][]float32
	client := &http.Client{Timeout: httpTimeout}
	for start := 0; start < len(texts); start += batchSize {
		end := start + batchSize
		if end > len(texts) {
			end = len(texts)
		}
		body, err := json.Marshal(map[string]any{"input": texts[start:end]})
		if err != nil {
			return nil, err
		}
		req, err := http.NewRequest("POST", endpoint, bytes.NewReader(body))
		if err != nil {
			return nil, err
		}
		req.Header.Set("Content-Type", "application/json")
		resp, err := client.Do(req)
		if err != nil {
			return nil, fmt.Errorf("embedding endpoint %s unreachable: %w", endpoint, err)
		}
		var rb bytes.Buffer
		_, readErr := rb.ReadFrom(resp.Body)
		resp.Body.Close()
		if readErr != nil {
			return nil, fmt.Errorf("embedding endpoint read error: %w", readErr)
		}
		if resp.StatusCode != http.StatusOK {
			return nil, fmt.Errorf("embedding endpoint returned HTTP %d: %s", resp.StatusCode, strings.TrimSpace(rb.String()))
		}
		var arr []struct {
			Index     int         `json:"index"`
			Embedding [][]float64 `json:"embedding"`
		}
		if err := json.Unmarshal(rb.Bytes(), &arr); err != nil {
			return nil, fmt.Errorf("embedding endpoint returned unexpected JSON: %w", err)
		}
		if len(arr) != end-start {
			return nil, fmt.Errorf("embedding response length %d != %d inputs", len(arr), end-start)
		}
		for i, item := range arr {
			if item.Index != i {
				return nil, fmt.Errorf("embedding response index %d != position %d", item.Index, i)
			}
			if len(item.Embedding) != 1 || len(item.Embedding[0]) != Dim {
				return nil, fmt.Errorf("embedding dimensionality %v != %d (expected nested [[...]] of %d)", dimShape(item.Embedding), Dim, Dim)
			}
			vec := make([]float32, Dim)
			for j, v := range item.Embedding[0] {
				vec[j] = float32(v)
			}
			all = append(all, vec)
		}
	}
	return all, nil
}

func dimShape(e [][]float64) string {
	shapes := make([]string, 0, len(e))
	for _, row := range e {
		shapes = append(shapes, strconv.Itoa(len(row)))
	}
	return "[" + strings.Join(shapes, ",") + "]"
}

func encodeVec(v []float32) string {
	buf := make([]byte, 4*len(v))
	for i, f := range v {
		binary.LittleEndian.PutUint32(buf[4*i:], math.Float32bits(f))
	}
	return hex.EncodeToString(buf)
}

func decodeVec(hexStr string) ([]float32, error) {
	b, err := hex.DecodeString(hexStr)
	if err != nil {
		return nil, err
	}
	if len(b)%4 != 0 {
		return nil, fmt.Errorf("vector blob length %d not a multiple of 4", len(b))
	}
	v := make([]float32, len(b)/4)
	for i := range v {
		v[i] = math.Float32frombits(binary.LittleEndian.Uint32(b[4*i:]))
	}
	return v, nil
}

// Hit is one vector search result.
type Hit struct {
	Path          string  `json:"path"`
	Domain        string  `json:"domain"`
	Seq           int     `json:"seq"`
	Snippet       string  `json:"snippet"`
	Score         float64 `json:"score"`
	RetrievalMode string  `json:"retrieval_mode"`
}

// Search embeds the query and returns the top-limit chunks by cosine
// similarity. Empty vector store -> error (caller decides fallback policy);
// endpoint failure -> error. domain filters; ""/all = no filter.
func Search(r *root.Roots, query string, limit int, domain, endpoint string) ([]Hit, error) {
	if endpoint == "" {
		endpoint = DefaultEndpoint
	}
	if limit <= 0 {
		limit = 20
	}
	db := VecDBPath(r)
	if _, err := os.Stat(db); err != nil {
		return nil, fmt.Errorf("no vectors built yet (run: hub knowledge embed): %w", err)
	}
	out, err := runSQL(db, "SELECT count(*) FROM kb_vec;")
	if err != nil {
		return nil, err
	}
	n, _ := strconv.Atoi(strings.TrimSpace(out))
	if n == 0 {
		return nil, errors.New("no vectors built yet (run: hub knowledge embed)")
	}
	vecs, err := embedTexts(endpoint, []string{query})
	if err != nil {
		return nil, err
	}
	qv := vecs[0]
	// Model-consistency gate (audit 07): scoring a query embedding against
	// vectors built by a different model silently degrades ranking. The
	// index records its identity in kb_vec_meta; refuse to mix.
	meta, merr := Meta(r)
	if merr != nil {
		return nil, fmt.Errorf("read vector metadata: %w", merr)
	}
	model, dimsStr := meta["model"], meta["dims"]
	if model == "" || dimsStr == "" {
		return nil, fmt.Errorf("vector index has no model metadata (kb_vec_meta missing model/dims) — rerun: hub knowledge embed")
	}
	idxDims, derr := strconv.Atoi(dimsStr)
	if derr != nil || idxDims <= 0 {
		return nil, fmt.Errorf("vector index dims metadata invalid (%q) — rerun: hub knowledge embed", dimsStr)
	}
	if len(qv) != idxDims {
		return nil, fmt.Errorf("embedding model mismatch: endpoint returns %d dims, index built with model %q (%d dims) — rerun: hub knowledge embed", len(qv), model, idxDims)
	}
	where := ""
	if domain != "" && domain != kbindex.DomainAll {
		where = " WHERE domain=" + sqlStr(domain)
	}
	out, err = runSQL(db, fmt.Sprintf("SELECT hex(vec) AS v, path, domain, seq, text FROM kb_vec%s;", where), "-json")
	if err != nil {
		return nil, err
	}
	s := strings.TrimSpace(out)
	if s == "" {
		return nil, nil
	}
	var rows []struct {
		V      string `json:"v"`
		Path   string `json:"path"`
		Domain string `json:"domain"`
		Seq    int    `json:"seq"`
		Text   string `json:"text"`
	}
	if err := json.Unmarshal([]byte(s), &rows); err != nil {
		return nil, fmt.Errorf("unexpected sqlite json: %w", err)
	}
	type scored struct {
		h Hit
		s float64
	}
	var res []scored
	for _, rw := range rows {
		v, err := decodeVec(rw.V)
		if err != nil {
			return nil, fmt.Errorf("corrupt vector for %s: %w", rw.Path, err)
		}
		if len(v) != idxDims {
			return nil, fmt.Errorf("vector for %s has %d dims, index declares %d (model %q) — mixed-model index, rerun: hub knowledge embed", rw.Path, len(v), idxDims, model)
		}
		sim := cosine(qv, v)
		snip := rw.Text
		if r := []rune(snip); len(r) > 160 {
			snip = string(r[:160]) + "…"
		}
		res = append(res, scored{Hit{Path: rw.Path, Domain: rw.Domain, Seq: rw.Seq, Snippet: snip, Score: sim, RetrievalMode: "vector"}, sim})
	}
	sort.SliceStable(res, func(i, j int) bool { return res[i].s > res[j].s })
	if len(res) > limit {
		res = res[:limit]
	}
	hits := make([]Hit, 0, len(res))
	for _, x := range res {
		hits = append(hits, x.h)
	}
	return hits, nil
}

func cosine(a, b []float32) float64 {
	var dot, na, nb float64
	n := len(a)
	if len(b) < n {
		n = len(b)
	}
	for i := 0; i < n; i++ {
		dot += float64(a[i]) * float64(b[i])
		na += float64(a[i]) * float64(a[i])
		nb += float64(b[i]) * float64(b[i])
	}
	if na == 0 || nb == 0 {
		return 0
	}
	return dot / (math.Sqrt(na) * math.Sqrt(nb))
}

// Result is one merged facade hit (FTS5 and vector results share this shape).
type Result struct {
	Path          string  `json:"path"`
	Domain        string  `json:"domain"`
	Snippet       string  `json:"snippet"`
	RetrievalMode string  `json:"retrieval_mode"` // fts | vector
	Score         float64 `json:"score"`
}

// Merge applies the F6 facade contract:
//   - mode fts: FTS5 hits only (retrieval_mode=fts).
//   - mode vector: vector hits only (retrieval_mode=vector).
//   - mode auto: FTS5 first; when FTS5 yields fewer than limit hits, vector
//     results supplement (deduplicated by path) up to limit. FTS5 results are
//     always preserved; vector absence never removes them.
func Merge(mode string, fts []kbindex.Hit, vec []Hit, limit int) []Result {
	out := []Result{}
	seen := map[string]bool{}
	if mode != "vector" {
		for _, h := range fts {
			out = append(out, Result{Path: h.Path, Domain: h.Domain, Snippet: h.Snippet, RetrievalMode: "fts", Score: h.Rank})
			seen[h.Path] = true
		}
	}
	if mode != "fts" && len(out) < limit {
		for _, h := range vec {
			if seen[h.Path] {
				continue
			}
			out = append(out, Result{Path: h.Path, Domain: h.Domain, Snippet: h.Snippet, RetrievalMode: "vector", Score: h.Score})
			seen[h.Path] = true
			if len(out) >= limit {
				break
			}
		}
	}
	return out
}

// Count returns the stored vector count (0 when the store is absent).
func Count(r *root.Roots) (int, error) {
	db := VecDBPath(r)
	if _, err := os.Stat(db); err != nil {
		return 0, nil
	}
	out, err := runSQL(db, "SELECT count(*) FROM kb_vec;")
	if err != nil {
		return 0, err
	}
	n, err := strconv.Atoi(strings.TrimSpace(out))
	if err != nil {
		return 0, err
	}
	return n, nil
}

// Meta returns the kb_vec_meta key/value pairs (empty map when absent).
func Meta(r *root.Roots) (map[string]string, error) {
	res := map[string]string{}
	db := VecDBPath(r)
	if _, err := os.Stat(db); err != nil {
		return res, nil
	}
	out, err := runSQL(db, "SELECT key||'|'||value FROM kb_vec_meta;", "-separator", "|")
	if err != nil {
		return nil, err
	}
	for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
		if line == "" {
			continue
		}
		i := strings.Index(line, "|")
		if i > 0 {
			res[line[:i]] = line[i+1:]
		}
	}
	return res, nil
}
