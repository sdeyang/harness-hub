// Package kbindex implements the derived knowledge search layer: Markdown is
// the SSOT under shared/knowledge/ (index domain "knowledge") and hub/docs/
// (index domain "docs"), and the SQLite FTS5 index is derived data that lives
// only under hub/var/ (never in shared, never under HOME elsewhere).
// The sqlite3 CLI is used as a SYSTEM tool (same policy as git): the hub
// binary itself stays free of external Go dependencies and of any AGPL code.
package kbindex

import (
	"bytes"
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"hub/internal/hashx"
	"hub/internal/root"
)

// Index domains (F3): every indexed document carries one of these; "all" is
// the search-side wildcard meaning "no domain filter".
const (
	DomainKnowledge = "knowledge"
	DomainDocs      = "docs"
	DomainAll       = "all"
)

// KBDir returns hub/var/kb (derived index home).
func KBDir(r *root.Roots) string { return filepath.Join(r.Sys, "var", "kb") }

// DBPath returns the FTS5 index path (derived data).
func DBPath(r *root.Roots) string { return filepath.Join(KBDir(r), "knowledge-fts5.db") }

// Stats reports one index run.
type Stats struct {
	Added   int            `json:"added"`
	Updated int            `json:"updated"`
	Deleted int            `json:"deleted"`
	Skipped int            `json:"skipped"`
	Total   int            `json:"total"`
	Domains map[string]int `json:"domains"`
	DB      string         `json:"db"`
}

// Hit is one search result. Path is HUB_ROOT-relative (never absolute).
type Hit struct {
	Path    string  `json:"path"`
	Domain  string  `json:"domain"`
	Snippet string  `json:"snippet"`
	Rank    float64 `json:"rank"`
}

// RunSQL executes SQL on stdin (parameter-safe: the script never touches
// argv) with extra sqlite3 CLI args. Single implementation shared with
// kbvec (audit 07 B4: byte-for-byte duplicate of the old kbvec.runSQL).
func RunSQL(db string, sql string, args ...string) (string, error) {
	return runSQLCore(db, &sql, args...)
}

// sqlite3 runs SQL passed as CLI arguments (no stdin script).
func sqlite3(db string, args ...string) (string, error) {
	return runSQLCore(db, nil, args...)
}

// runSQLCore is the single sqlite3-CLI exec boilerplate (audit P3: the
// RunSQL/sqlite3 twins shared 10 duplicated lines; only stdin differs).
func runSQLCore(db string, stdin *string, args ...string) (string, error) {
	full := append([]string{db}, args...)
	cmd := exec.Command("sqlite3", full...)
	if stdin != nil {
		cmd.Stdin = strings.NewReader(*stdin)
	}
	var out, errb bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errb
	if err := cmd.Run(); err != nil {
		return out.String(), fmt.Errorf("sqlite3 %v: %w: %s", args, err, strings.TrimSpace(errb.String()))
	}
	return out.String(), nil
}

// sqlQuote renders s as a single-quote SQL string literal.
// SQLQuote renders s as an SQL single-quoted string literal (doubled ' is
// the only injection defense on the sqlite3 CLI path; single implementation
// shared with kbvec — audit 3A D-33).
func SQLQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", "''") + "'" }

func sqlQuote(s string) string { return SQLQuote(s) }

// ftsQuery renders q as a safe FTS5 phrase (double quotes doubled) wrapped in
// an SQL single-quoted string literal: MATCH needs a string, not an identifier.
func ftsQuery(q string) string {
	phrase := `"` + strings.ReplaceAll(q, `"`, `""`) + `"`
	return sqlQuote(phrase)
}

type fileRow struct {
	path   string // relative to HUB_ROOT, slash-separated (unique across domains)
	domain string
	abs    string // absolute path on disk (content reads only; never indexed)
	mtime  int64
	size   int64
	sha    string
}

// docSource is one indexed tree: base directory mapped onto one domain.
type docSource struct {
	domain string
	base   string
}

// Sources returns the indexed trees: shared/knowledge -> domain "knowledge",
// hub/docs -> domain "docs" (recursive *.md; handoffs/prompts included — the
// domain column plus the HUB_ROOT-relative path prefix distinguish them).
func Sources(r *root.Roots) []docSource {
	return []docSource{
		{DomainKnowledge, filepath.Join(r.Shared, "knowledge")},
		{DomainDocs, filepath.Join(r.Sys, "docs")},
	}
}

func walkSource(rootDir, domain, base string) ([]fileRow, error) {
	if _, err := os.Stat(base); err != nil {
		return nil, nil // domain tree absent in this root: contributes zero docs
	}
	var rows []fileRow
	err := filepath.WalkDir(base, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if d.Name() == ".git" {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(strings.ToLower(d.Name()), ".md") {
			return nil
		}
		st, err := d.Info()
		if err != nil {
			return nil
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return nil
		}
		sum := hashx.Hex(b)
		rel, err := filepath.Rel(rootDir, p)
		if err != nil {
			return nil
		}
		rows = append(rows, fileRow{
			path:   filepath.ToSlash(rel),
			domain: domain,
			abs:    p,
			mtime:  st.ModTime().Unix(),
			size:   st.Size(),
			sha:    sum,
		})
		return nil
	})
	return rows, err
}

func walkAll(r *root.Roots) ([]fileRow, error) {
	var rows []fileRow
	for _, s := range Sources(r) {
		sub, err := walkSource(r.Root, s.domain, s.base)
		if err != nil {
			return nil, err
		}
		rows = append(rows, sub...)
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].path < rows[j].path })
	return rows, nil
}

func schemaSQL() string {
	return `CREATE TABLE IF NOT EXISTS files(path TEXT PRIMARY KEY, mtime INTEGER, size INTEGER, sha256 TEXT, domain TEXT);
CREATE VIRTUAL TABLE IF NOT EXISTS docs USING fts5(path, domain, body, tokenize='unicode61');`
}

// dropDB removes the derived database and its sidecar files.
func dropDB(db string) error {
	for _, suffix := range []string{"", "-wal", "-shm"} {
		if err := os.Remove(db + suffix); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	return nil
}

// hasDomainSchema reports whether an existing database already carries the
// domain column in both tables. Pre-F3 databases lack it (and store paths
// relative to shared/knowledge); they are dropped and rebuilt rather than
// patched — the index is derived data, so drop/recreate is always safe.
func hasDomainSchema(db string) (bool, error) {
	out, err := sqlite3(db, "SELECT COALESCE((SELECT sql FROM sqlite_master WHERE name='docs'),'')||'#'||COALESCE((SELECT sql FROM sqlite_master WHERE name='files'),'');")
	if err != nil {
		return false, err
	}
	s := strings.TrimSpace(out)
	if s == "" || s == "#" {
		return true, nil // empty database: schemaSQL creates the current schema
	}
	return strings.Contains(s, "domain"), nil
}

// Index scans shared/knowledge (domain knowledge) and hub/docs (domain docs)
// for *.md and (re)builds the FTS5 index. rebuild=true drops and recreates
// everything; otherwise mtime+size+sha256 decide added/changed/deleted/skipped,
// and a pre-domain (legacy) database is auto-rebuilt. The index is fully
// reproducible: deleting the DB and re-running yields identical search results.
func Index(r *root.Roots, rebuild bool) (*Stats, error) {
	if err := os.MkdirAll(KBDir(r), 0o755); err != nil {
		return nil, err
	}
	db := DBPath(r)
	if rebuild {
		if err := dropDB(db); err != nil {
			return nil, err
		}
	} else if _, err := os.Stat(db); err == nil {
		fresh, err := hasDomainSchema(db)
		if err != nil {
			return nil, err
		}
		if !fresh {
			if err := dropDB(db); err != nil {
				return nil, err
			}
		}
	}
	if _, err := sqlite3(db, schemaSQL()); err != nil {
		return nil, err
	}
	rows, err := walkAll(r)
	if err != nil {
		return nil, err
	}
	want := map[string]fileRow{}
	for _, rw := range rows {
		want[rw.path] = rw
	}
	// current index state
	cur := map[string]string{} // path -> "mtime:size"
	out, err := sqlite3(db, "-separator", "|", "SELECT path||'|'||mtime||'|'||size FROM files;")
	if err != nil {
		return nil, err
	}
	for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
		if line == "" {
			continue
		}
		parts := strings.Split(line, "|")
		if len(parts) == 3 {
			cur[parts[0]] = parts[1] + ":" + parts[2]
		}
	}
	st := &Stats{DB: db}
	var changed, added, deleted []fileRow
	for _, rw := range rows {
		key := strconv.FormatInt(rw.mtime, 10) + ":" + strconv.FormatInt(rw.size, 10)
		old, seen := cur[rw.path]
		switch {
		case !seen:
			added = append(added, rw)
		case old != key:
			changed = append(changed, rw)
		default:
			st.Skipped++
		}
	}
	for p := range cur {
		if _, ok := want[p]; !ok {
			deleted = append(deleted, fileRow{path: p})
		}
	}
	// remove stale/changed docs+files rows, then import the delta via CSV
	var stmts strings.Builder
	rm := append([]fileRow{}, deleted...)
	rm = append(rm, changed...)
	for _, rw := range rm {
		fmt.Fprintf(&stmts, "DELETE FROM docs WHERE path=%s; DELETE FROM files WHERE path=%s;\n", sqlQuote(rw.path), sqlQuote(rw.path))
	}
	if stmts.Len() > 0 {
		if _, err := sqlite3(db, stmts.String()); err != nil {
			return nil, err
		}
	}
	toImport := append([]fileRow{}, added...)
	toImport = append(toImport, changed...)
	if len(toImport) > 0 {
		// Two CSVs, columns matching each table exactly (bare .import needs no
		// subcommand form: the CLI tokenizer does not strip quoted table args).
		docsCSV, err := os.CreateTemp(KBDir(r), "kbdocs-*.csv")
		if err != nil {
			return nil, err
		}
		defer os.Remove(docsCSV.Name())
		filesCSV, err := os.CreateTemp(KBDir(r), "kbfiles-*.csv")
		if err != nil {
			docsCSV.Close()
			return nil, err
		}
		defer os.Remove(filesCSV.Name())
		dw := csv.NewWriter(docsCSV)
		fw := csv.NewWriter(filesCSV)
		for _, rw := range toImport {
			b, err := os.ReadFile(rw.abs)
			if err != nil {
				docsCSV.Close()
				filesCSV.Close()
				return nil, err
			}
			if err := dw.Write([]string{rw.path, rw.domain, string(b)}); err != nil {
				docsCSV.Close()
				filesCSV.Close()
				return nil, err
			}
			if err := fw.Write([]string{rw.path, strconv.FormatInt(rw.mtime, 10), strconv.FormatInt(rw.size, 10), rw.sha, rw.domain}); err != nil {
				docsCSV.Close()
				filesCSV.Close()
				return nil, err
			}
		}
		dw.Flush()
		fw.Flush()
		if err := dw.Error(); err != nil {
			docsCSV.Close()
			filesCSV.Close()
			return nil, err
		}
		if err := fw.Error(); err != nil {
			docsCSV.Close()
			filesCSV.Close()
			return nil, err
		}
		docsCSV.Close()
		filesCSV.Close()
		// sqlite 3.55 CLI syntax: .import [OPTIONS] FILE TABLE
		if _, err := sqlite3(db, fmt.Sprintf(".import --csv %s docs", sqlQuote(docsCSV.Name()))); err != nil {
			return nil, err
		}
		if _, err := sqlite3(db, fmt.Sprintf(".import --csv %s files", sqlQuote(filesCSV.Name()))); err != nil {
			return nil, err
		}
	}
	st.Added, st.Updated, st.Deleted = len(added), len(changed), len(deleted)
	cnt, err := sqlite3(db, "SELECT count(*) FROM docs;")
	if err != nil {
		return nil, err
	}
	st.Total, _ = strconv.Atoi(strings.TrimSpace(cnt))
	st.Domains = map[string]int{}
	dist, err := sqlite3(db, "-separator", "|", "SELECT domain||'|'||count(*) FROM docs GROUP BY domain;")
	if err != nil {
		return nil, err
	}
	for _, line := range strings.Split(strings.TrimSpace(dist), "\n") {
		if line == "" {
			continue
		}
		parts := strings.Split(line, "|")
		if len(parts) == 2 {
			n, _ := strconv.Atoi(parts[1])
			st.Domains[parts[0]] = n
		}
	}
	return st, nil
}

// ClearDomain deletes every row of one domain from both derived tables
// (files + docs FTS5) and returns the number of files rows removed. Used by
// `hub reindex --domain D` (clear one domain, then incremental Index re-adds
// it). A missing database yields 0, nil — nothing to clear.
func ClearDomain(r *root.Roots, domain string) (int, error) {
	switch domain {
	case DomainKnowledge, DomainDocs:
	default:
		return 0, fmt.Errorf("unknown domain %q (want knowledge|docs)", domain)
	}
	db := DBPath(r)
	if _, err := os.Stat(db); err != nil {
		return 0, nil
	}
	out, err := sqlite3(db, "SELECT count(*) FROM files WHERE domain="+sqlQuote(domain)+";")
	if err != nil {
		return 0, err
	}
	n, _ := strconv.Atoi(strings.TrimSpace(out))
	if _, err := sqlite3(db, "DELETE FROM docs WHERE domain="+sqlQuote(domain)+"; DELETE FROM files WHERE domain="+sqlQuote(domain)+";"); err != nil {
		return 0, err
	}
	return n, nil
}

// Search runs an offline FTS5 phrase query and returns ranked hits.
// domain filters results to one index domain; "" or DomainAll means no filter.
func Search(r *root.Roots, query string, limit int, domain string) ([]Hit, error) {
	db := DBPath(r)
	if _, err := os.Stat(db); err != nil {
		return nil, fmt.Errorf("knowledge index missing (run: hub knowledge index): %w", err)
	}
	switch domain {
	case "", DomainAll, DomainKnowledge, DomainDocs:
	default:
		return nil, fmt.Errorf("unknown domain %q (want knowledge|docs|all)", domain)
	}
	if limit <= 0 {
		limit = 20
	}
	where := "docs MATCH " + ftsQuery(query)
	if domain != "" && domain != DomainAll {
		where += " AND domain=" + sqlQuote(domain)
	}
	sql := fmt.Sprintf(
		"SELECT path, domain, snippet(docs,2,'«','»','…',16) AS snippet, rank FROM docs WHERE %s ORDER BY rank LIMIT %d;",
		where, limit)
	out, err := sqlite3(db, "-json", sql)
	if err != nil {
		return nil, err
	}
	var hits []Hit
	s := strings.TrimSpace(out)
	if s == "" {
		return hits, nil
	}
	if err := json.Unmarshal([]byte(s), &hits); err != nil {
		return nil, fmt.Errorf("unexpected sqlite json: %w", err)
	}
	return hits, nil
}

// Count returns the indexed document count (doctor hook).
func Count(r *root.Roots) (int, error) {
	db := DBPath(r)
	if _, err := os.Stat(db); err != nil {
		return 0, nil
	}
	out, err := sqlite3(db, "SELECT count(*) FROM docs;")
	if err != nil {
		return 0, err
	}
	n, err := strconv.Atoi(strings.TrimSpace(out))
	if err != nil {
		return 0, err
	}
	return n, nil
}

// CountByDomain returns per-domain document counts (read-only; F4 status
// hook). A missing index yields an empty map, never an error.
func CountByDomain(r *root.Roots) (map[string]int, error) {
	res := map[string]int{}
	db := DBPath(r)
	if _, err := os.Stat(db); err != nil {
		return res, nil
	}
	out, err := sqlite3(db, "-json", "SELECT domain AS domain, count(*) AS n FROM docs GROUP BY domain;")
	if err != nil {
		return nil, err
	}
	s := strings.TrimSpace(out)
	if s == "" {
		return res, nil
	}
	var rows []struct {
		Domain string `json:"domain"`
		N      int    `json:"n"`
	}
	if err := json.Unmarshal([]byte(s), &rows); err != nil {
		return nil, fmt.Errorf("unexpected sqlite json: %w", err)
	}
	for _, rw := range rows {
		res[rw.Domain] = rw.N
	}
	return res, nil
}

// MemoryEntry is one shared/memory record.
type MemoryEntry struct {
	Path   string `json:"path"`
	SHA256 string `json:"sha256"`
	Size   int64  `json:"size"`
	MTime  int64  `json:"mtime"`
}

// ListMemory enumerates shared/memory files with content hashes.
// (Event sealing shards belong to P5; this is the P3 conclusion-file view.)
func ListMemory(r *root.Roots) ([]MemoryEntry, error) {
	base := filepath.Join(r.Shared, "memory")
	var out []MemoryEntry
	err := filepath.WalkDir(base, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		if strings.HasPrefix(d.Name(), ".") {
			return nil // .gitkeep and lock files are not memory entries
		}
		st, err := d.Info()
		if err != nil {
			return nil
		}
		f, err := os.Open(p)
		if err != nil {
			return nil
		}
		defer f.Close()
		h := sha256.New()
		if _, err := io.Copy(h, f); err != nil {
			return nil
		}
		rel, err := filepath.Rel(base, p)
		if err != nil {
			return nil
		}
		out = append(out, MemoryEntry{
			Path:   filepath.ToSlash(rel),
			SHA256: hex.EncodeToString(h.Sum(nil)),
			Size:   st.Size(),
			MTime:  st.ModTime().Unix(),
		})
		return nil
	})
	sort.Slice(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	return out, err
}
