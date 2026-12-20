package mcp

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"hub/internal/hashx"
)

// AuditRecord is one line of hub/var/log/mcp-audit.jsonl. It is machine-local
// (hub/var/ is gitignored) and is written for write-class tool calls only.
type AuditRecord struct {
	TS      string         `json:"ts"`
	Client  string         `json:"client"`
	Proto   string         `json:"proto"`
	Tool    string         `json:"tool"`
	ArgsSHA string         `json:"args_sha256"`
	Result  map[string]any `json:"result,omitempty"`
	RC      int            `json:"rc"`
	Root    string         `json:"root"`
}

// argsHash is the sha256 of the canonical JSON of the call arguments — the
// content itself is never stored in the audit log.
func argsHash(args map[string]any) string {
	b, err := json.Marshal(args)
	if err != nil {
		b = []byte(fmt.Sprintf("%q", fmt.Sprint(args)))
	}
	return hashx.Hex(b)
}

// clientTag renders clientInfo as "name/version" (missing parts omitted).
func (c ClientInfo) Tag() string {
	if c.Name == "" {
		return "unknown"
	}
	if c.Version == "" {
		return c.Name
	}
	return c.Name + "/" + c.Version
}

// writeAudit appends one audit record for a write-class call.
func (s *Server) writeAudit(tool string, args map[string]any, res Result) error {
	if s.AuditPath == "" {
		return nil
	}
	rc := 0
	if res.IsError {
		rc = 1
	}
	rec := AuditRecord{
		TS:      time.Now().UTC().Format(time.RFC3339Nano),
		Client:  s.client.Tag(),
		Proto:   s.proto,
		Tool:    tool,
		ArgsSHA: argsHash(args),
		Result:  res.Audit,
		RC:      rc,
		Root:    s.Roots.Root,
	}
	b, err := json.Marshal(rec)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(s.AuditPath), 0o700); err != nil {
		return err
	}
	f, err := os.OpenFile(s.AuditPath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	if _, err := f.Write(append(b, '\n')); err != nil {
		return err
	}
	return nil
}

// ReadAudit returns the audit records in path (used by tests and tooling).
func ReadAudit(path string) ([]AuditRecord, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	out := []AuditRecord{}
	for _, line := range splitNonEmpty(string(b)) {
		var rec AuditRecord
		if err := json.Unmarshal([]byte(line), &rec); err != nil {
			return out, fmt.Errorf("audit line unparseable: %w", err)
		}
		out = append(out, rec)
	}
	return out, nil
}

// AuditSummary is the read-only rollup rendered by `hub audit` (F4).
type AuditSummary struct {
	Path       string         `json:"path"`
	Exists     bool           `json:"exists"`
	TotalLines int            `json:"total_lines"`
	Filtered   int            `json:"filtered"`
	ByTool     map[string]int `json:"by_tool"`
	Recent     []AuditRecord  `json:"recent"`
}

// SummarizeAudit reads path and rolls the records up: total lines, per-tool
// counts, and the last `limit` records matching `tool` ("" = no filter).
// A missing file yields an empty summary — the audit log is optional
// runtime state, never a hard dependency.
// SummarizeAudit streams the log instead of materializing it. The file is
// append-only with NO rotation anywhere in the product (gc sweeps hub/var/tmp
// only, never hub/var/log), so the previous whole-file ReadAudit + full
// unmarshal made every `hub audit` O(total bytes) in time and memory and grew
// that cost forever. Only per-tool counters and a fixed ring window of the last
// `limit` matching records are kept.
//
// Contract preserved exactly: TotalLines counts non-empty lines, Filtered
// counts tool matches, Recent holds the last `limit` matches in file order
// (never null in JSON), an unparseable line returns (nil, "audit line
// unparseable: …"), and a missing file yields an empty summary.
func SummarizeAudit(path, tool string, limit int) (*AuditSummary, error) {
	sum := &AuditSummary{Path: path, ByTool: map[string]int{}, Recent: []AuditRecord{}}
	if _, err := os.Stat(path); err == nil {
		sum.Exists = true
	}
	if limit < 0 {
		limit = 0
	}
	f, err := os.Open(path)
	if err != nil {
		if os.IsNotExist(err) {
			return sum, nil
		}
		return nil, err
	}
	defer f.Close()
	// Ring window: a naive `recent = recent[1:]` keeps the whole backing array
	// alive, which is the memory cost this rewrite exists to remove.
	win := make([]AuditRecord, limit)
	kept := 0
	br := bufio.NewReader(f)
	for {
		line, rerr := br.ReadString('\n')
		if trimmed := strings.TrimSuffix(line, "\n"); trimmed != "" {
			var rec AuditRecord
			if uerr := json.Unmarshal([]byte(trimmed), &rec); uerr != nil {
				return nil, fmt.Errorf("audit line unparseable: %w", uerr)
			}
			sum.TotalLines++
			sum.ByTool[rec.Tool]++
			if tool == "" || rec.Tool == tool {
				sum.Filtered++
				if limit > 0 {
					win[kept%limit] = rec
					kept++
				}
			}
		}
		if rerr != nil {
			if rerr != io.EOF {
				return nil, rerr
			}
			break
		}
	}
	if kept > 0 {
		out := make([]AuditRecord, 0, kept)
		start := 0
		if kept > limit {
			start = kept % limit // oldest of the window
		}
		for i := 0; i < kept && i < limit; i++ {
			out = append(out, win[(start+i)%limit])
		}
		sum.Recent = out
	}
	return sum, nil
}

func splitNonEmpty(s string) []string {
	out := []string{}
	for _, l := range splitLines(s) {
		if len(l) > 0 {
			out = append(out, l)
		}
	}
	return out
}

func splitLines(s string) []string {
	out := []string{}
	start := 0
	for i := 0; i < len(s); i++ {
		if s[i] == '\n' {
			out = append(out, s[start:i])
			start = i + 1
		}
	}
	if start < len(s) {
		out = append(out, s[start:])
	}
	return out
}
