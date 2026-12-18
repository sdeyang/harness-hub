package mcp

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"unicode/utf8"

	"hub/internal/cas"
	"hub/internal/conflict"
	"hub/internal/doctor"
	"hub/internal/domain"
	"hub/internal/integration"
	"hub/internal/kbindex"
	"hub/internal/machine"
	"hub/internal/project"
	"hub/internal/session"
	"hub/internal/update"
)

// Result is the outcome of one tool call. Audit carries only metadata
// (paths, hashes, ids) — never the content that was written.
type Result struct {
	Text    string
	IsError bool
	Audit   map[string]any
}

// Param declares one tool argument; the JSON Schema and the validator are
// both derived from it, so they can never disagree.
type Param struct {
	Name        string
	Type        string // string | integer | boolean
	Description string
	Required    bool
	Enum        []string
}

// Tool is one MCP tool.
type Tool struct {
	Name        string
	Description string
	// Audited: every call appends an audit record (metadata only, never
	// content). Write surface since P8; F4 adds the shared-content read
	// surface (hub_knowledge_search, hub_cas_get) — read rows are
	// distinguished from write rows by the tool name in the same jsonl.
	Audited bool
	Params  []Param
	Handler func(*Server, map[string]any) Result
}

var toolNameRe = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

// Schema renders the MCP inputSchema for this tool.
func (t Tool) Schema() map[string]any {
	props := map[string]any{}
	required := []string{}
	for _, p := range t.Params {
		sch := map[string]any{"type": p.Type, "description": p.Description}
		if len(p.Enum) > 0 {
			sch["enum"] = p.Enum
		}
		props[p.Name] = sch
		if p.Required {
			required = append(required, p.Name)
		}
	}
	s := map[string]any{
		"type":                 "object",
		"properties":           props,
		"additionalProperties": false,
	}
	if len(required) > 0 {
		s["required"] = required
	}
	return s
}

// validateArgs rejects unknown keys, missing required keys and wrong types
// with JSON-RPC -32602 (protocol-level invalid params).
func validateArgs(t Tool, args map[string]any) (map[string]any, *rpcError) {
	if args == nil {
		args = map[string]any{}
	}
	byName := map[string]Param{}
	for _, p := range t.Params {
		byName[p.Name] = p
	}
	for k := range args {
		if _, ok := byName[k]; !ok {
			return nil, &rpcError{Code: codeInvalidParams, Message: fmt.Sprintf("tool %s: unknown argument %q", t.Name, k)}
		}
	}
	for _, p := range t.Params {
		v, ok := args[p.Name]
		if !ok {
			if p.Required {
				return nil, &rpcError{Code: codeInvalidParams, Message: fmt.Sprintf("tool %s: missing required argument %q", t.Name, p.Name)}
			}
			continue
		}
		switch p.Type {
		case "string":
			if _, ok := v.(string); !ok {
				return nil, &rpcError{Code: codeInvalidParams, Message: fmt.Sprintf("tool %s: argument %q must be a string", t.Name, p.Name)}
			}
		case "boolean":
			if _, ok := v.(bool); !ok {
				return nil, &rpcError{Code: codeInvalidParams, Message: fmt.Sprintf("tool %s: argument %q must be a boolean", t.Name, p.Name)}
			}
		case "integer":
			if _, ok := asInt(v); !ok {
				return nil, &rpcError{Code: codeInvalidParams, Message: fmt.Sprintf("tool %s: argument %q must be an integer", t.Name, p.Name)}
			}
		}
		if len(p.Enum) > 0 {
			s, _ := v.(string)
			found := false
			for _, e := range p.Enum {
				if e == s {
					found = true
				}
			}
			if !found {
				return nil, &rpcError{Code: codeInvalidParams, Message: fmt.Sprintf("tool %s: argument %q must be one of %s", t.Name, p.Name, strings.Join(p.Enum, ", "))}
			}
		}
	}
	return args, nil
}

func asInt(v any) (int, bool) {
	switch n := v.(type) {
	case float64:
		if n != float64(int(n)) {
			return 0, false
		}
		return int(n), true
	case int:
		return n, true
	case json.Number:
		i, err := n.Int64()
		if err != nil {
			return 0, false
		}
		return int(i), true
	}
	return 0, false
}

func argStr(args map[string]any, k string) string {
	s, _ := args[k].(string)
	return s
}

func argBool(args map[string]any, k string) bool {
	b, _ := args[k].(bool)
	return b
}

func argInt(args map[string]any, k string, def int) int {
	if v, ok := asInt(args[k]); ok {
		return v
	}
	return def
}

// argLimit is the single limit semantics for every list/search tool
// (R-11, audit 3A): negative collapses to the default, values above max
// are clamped, and def==0 means "all" for pure list tools.
func argLimit(args map[string]any, def, max int) int {
	v := argInt(args, "limit", def)
	if v < 0 {
		v = def
	}
	if v > max {
		v = max
	}
	return v
}

func okJSON(v any) Result {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return Result{Text: "ERROR: " + err.Error(), IsError: true}
	}
	return Result{Text: string(b)}
}

func reject(format string, a ...any) Result {
	return Result{Text: "REJECT: " + fmt.Sprintf(format, a...), IsError: true}
}

func failResult(err error) Result {
	return Result{Text: "ERROR: " + err.Error(), IsError: true}
}

// capture runs an io.Writer-producing command and returns its output.
func capture(f func(*bytes.Buffer) int) (string, int) {
	var buf bytes.Buffer
	rc := f(&buf)
	return buf.String(), rc
}

// toolList returns the 22 tools of the v1 surface: 15 read + 7 write.
func toolList() []Tool {
	// Registry order is contractual (tools/list); concatenation keeps it.
	return append(append(toolsCore(), toolsData()...), toolsOps()...)
}

// toolsCore is one block of the tool registry (audit 07: toolList was a 22-tool
// single function; split by domain for readability, order and content identical
// so tools/list output stays byte-identical).
func toolsCore() []Tool {
	return []Tool{
		{
			Name:        "hub_knowledge_search",
			Description: "Offline FTS5 phrase search over indexed domains: shared/knowledge (domain=knowledge) and hub/docs (domain=docs). Returns path + domain + snippet hits. Audited (F4): every call appends a metadata-only audit row; the query is stored as args_sha256, never plaintext.",
			Audited:     true,
			Params: []Param{
				{Name: "query", Type: "string", Description: "search phrase", Required: true},
				{Name: "limit", Type: "integer", Description: "max hits (default 20, clamped to 500)"},
				{Name: "domain", Type: "string", Description: "restrict to one index domain (default all)", Enum: []string{"knowledge", "docs", "all"}},
			},
			Handler: func(s *Server, a map[string]any) Result {
				domain := argStr(a, "domain")
				if domain == "" {
					domain = kbindex.DomainAll
				}
				hits, err := kbindex.Search(s.Roots, argStr(a, "query"), argLimit(a, 20, 500), domain)
				if err != nil {
					return failResult(err)
				}
				res := okJSON(map[string]any{"query": argStr(a, "query"), "domain": domain, "hits": hits, "count": len(hits)})
				// Audit metadata only: result size and domain — never snippets.
				res.Audit = map[string]any{"count": len(hits), "domain": domain}
				return res
			},
		},
		{
			Name:        "hub_knowledge_index",
			Description: "Rebuild the derived FTS5 index over shared/knowledge and hub/docs (machine-local, regenerable).",
			Params: []Param{
				{Name: "rebuild", Type: "boolean", Description: "drop and recreate the index from scratch"},
			},
			Handler: func(s *Server, a map[string]any) Result {
				st, err := kbindex.Index(s.Roots, argBool(a, "rebuild"))
				if err != nil {
					return failResult(err)
				}
				return okJSON(st)
			},
		},
		{
			Name:        "hub_project_list",
			Description: "List managed projects with repo branch/head/dirty state.",
			Handler: func(s *Server, a map[string]any) Result {
				list, err := project.List(s.Roots)
				if err != nil {
					return failResult(err)
				}
				items := []map[string]any{}
				for _, info := range list {
					items = append(items, map[string]any{
						"name": info.Name, "path": info.Path, "repo": info.Repo,
						"branch": info.Branch, "head": info.Head, "dirty": info.Dirty,
						"adopted": info.Adopted,
					})
				}
				return okJSON(map[string]any{"projects": items, "count": len(items)})
			},
		},
		{
			Name:        "hub_project_status",
			Description: "Detailed status of one managed project.",
			Params: []Param{
				{Name: "name", Type: "string", Description: "project name", Required: true},
			},
			Handler: func(s *Server, a map[string]any) Result {
				out, rc := capture(func(b *bytes.Buffer) int {
					if err := project.Status(s.Roots, argStr(a, "name"), b); err != nil {
						b.WriteString("ERROR: " + err.Error() + "\n")
						return 1
					}
					return 0
				})
				if rc != 0 {
					return Result{Text: out, IsError: true}
				}
				return Result{Text: out}
			},
		},
		{
			Name:        "hub_path_check",
			Description: "Validate a write target against the domain policy without writing anything.",
			Params: []Param{
				{Name: "kind", Type: "string", Description: "write kind (see hub docs)", Required: true},
				{Name: "path", Type: "string", Description: "target path relative to HUB_ROOT", Required: true},
			},
			Handler: func(s *Server, a map[string]any) Result {
				k, ok := domain.ParseKind(argStr(a, "kind"))
				if !ok {
					return reject("unknown kind %q (kinds: %s)", argStr(a, "kind"), strings.Join(domain.Kinds(), " "))
				}
				target := argStr(a, "path")
				if !filepath.IsAbs(target) {
					target = filepath.Join(s.Roots.Root, filepath.Clean(target))
				}
				abs, dr, err := domain.CheckWritePath(s.Roots, k, target)
				if err != nil {
					return reject("%v", err)
				}
				rel, _ := filepath.Rel(s.Roots.Root, abs)
				return okJSON(map[string]any{"ok": true, "kind": string(k), "path": filepath.ToSlash(rel), "domain": dr})
			},
		},
		{
			Name:        "hub_integration_list",
			Description: "List pinned components from manifest.lock.toml.",
			Handler: func(s *Server, a map[string]any) Result {
				out, rc := capture(func(b *bytes.Buffer) int {
					if err := integration.List(s.Roots, b); err != nil {
						b.WriteString("ERROR: " + err.Error() + "\n")
						return 1
					}
					return 0
				})
				if rc != 0 {
					return Result{Text: out, IsError: true}
				}
				return Result{Text: out}
			},
		},
		{
			Name:        "hub_integration_verify",
			Description: "Offline cache-vs-pin consistency check (commit / tree / worktree).",
			Handler: func(s *Server, a map[string]any) Result {
				out, rc := capture(func(b *bytes.Buffer) int { return integration.Verify(s.Roots, b) })
				res := Result{Text: fmt.Sprintf("rc=%d\n%s", rc, out)}
				if rc != 0 {
					res.IsError = true
				}
				return res
			},
		},
	}
}

// toolsData is one block of the tool registry (audit 07: toolList was a 22-tool
// single function; split by domain for readability, order and content identical
// so tools/list output stays byte-identical).
func toolsData() []Tool {
	return []Tool{
		{
			Name:        "hub_doctor",
			Description: "Run the health checks and return the --json report. rc=1 with WARN entries is the designed post-activation steady state.",
			Handler: func(s *Server, a map[string]any) Result {
				out, rc := capture(func(b *bytes.Buffer) int { return doctor.Run(s.Roots, false, true, b) })
				var parsed any
				if err := json.Unmarshal([]byte(out), &parsed); err != nil {
					return okJSON(map[string]any{"rc": rc, "output": out})
				}
				res := Result{}
				res.Text = string(mustJSON(map[string]any{"rc": rc, "doctor": parsed}))
				if rc >= 2 {
					res.IsError = true
				}
				return res
			},
		},
		{
			Name:        "hub_update_status",
			Description: "Current generation, staging, releases and history summary.",
			Handler: func(s *Server, a map[string]any) Result {
				st, err := update.Status(s.Roots)
				if err != nil {
					return failResult(err)
				}
				return okJSON(st)
			},
		},
		{
			Name:        "hub_update_history",
			Description: "Update transaction history (most recent last).",
			Params: []Param{
				{Name: "limit", Type: "integer", Description: "max entries (default 20, clamped to 500, newest last)"},
			},
			Handler: func(s *Server, a map[string]any) Result {
				hs, err := update.ReadHistory(s.Roots)
				if err != nil {
					return failResult(err)
				}
				limit := argLimit(a, 20, 500)
				if limit > 0 && len(hs) > limit {
					hs = hs[len(hs)-limit:]
				}
				return okJSON(map[string]any{"entries": hs, "count": len(hs)})
			},
		},
		{
			Name:        "hub_session_list",
			Description: "List session shards per device (open and sealed).",
			Params: []Param{
				{Name: "harness", Type: "string", Description: "filter by harness id"},
				{Name: "limit", Type: "integer", Description: "max shards (default 0 = all; keeps the newest limit entries)"},
			},
			Handler: func(s *Server, a map[string]any) Result {
				shards, err := session.List(s.Roots, argStr(a, "harness"))
				if err != nil {
					return failResult(err)
				}
				if limit := argLimit(a, 0, 500); limit > 0 && len(shards) > limit {
					shards = shards[len(shards)-limit:]
				}
				return okJSON(map[string]any{"shards": shards, "count": len(shards)})
			},
		},
		{
			Name:        "hub_memory_list",
			Description: "List shared/memory entries with sha256 and size.",
			Params: []Param{
				{Name: "limit", Type: "integer", Description: "max entries (default 0 = all; keeps the first limit entries)"},
			},
			Handler: func(s *Server, a map[string]any) Result {
				ents, err := kbindex.ListMemory(s.Roots)
				if err != nil {
					return failResult(err)
				}
				if limit := argLimit(a, 0, 500); limit > 0 && len(ents) > limit {
					ents = ents[:limit]
				}
				return okJSON(map[string]any{"entries": ents, "count": len(ents)})
			},
		},
		{
			Name:        "hub_machine_status",
			Description: "Machine identity, domain roots, repo heads and generation state.",
			Handler: func(s *Server, a map[string]any) Result {
				st, err := machine.Collect(s.Roots)
				if err != nil {
					return failResult(err)
				}
				var buf bytes.Buffer
				if err := machine.Write(&buf, st, true); err != nil {
					return failResult(err)
				}
				var parsed any
				if err := json.Unmarshal(buf.Bytes(), &parsed); err != nil {
					return Result{Text: buf.String()}
				}
				return okJSON(parsed)
			},
		},
		{
			Name:        "hub_cas_status",
			Description: "Content-addressed store snapshot: blobs, bytes, refs, pending refs, corrupt blobs.",
			Handler: func(s *Server, a map[string]any) Result {
				snap, err := cas.Status(s.Roots)
				if err != nil {
					return failResult(err)
				}
				return okJSON(snap)
			},
		},
	}
}

// toolsOps is one block of the tool registry (audit 07: toolList was a 22-tool
// single function; split by domain for readability, order and content identical
// so tools/list output stays byte-identical).
func toolsOps() []Tool {
	sharedKindEnum := SharedKindList()
	return []Tool{
		{
			Name:        "hub_cas_get",
			Description: "Fetch a CAS blob by sha256 or ref name. A valid ref whose blob has not arrived is SYNC_PENDING (never fabricated). Audited (F4): metadata only (sha256/size), never the blob content.",
			Audited:     true,
			Params: []Param{
				{Name: "sha", Type: "string", Description: "blob content hash"},
				{Name: "name", Type: "string", Description: "ref name"},
			},
			Handler: func(s *Server, a map[string]any) Result {
				sha, name := argStr(a, "sha"), argStr(a, "name")
				if sha == "" && name == "" {
					return reject("hub_cas_get requires sha or name")
				}
				blob, resolved, err := cas.Get(s.Roots, name, sha)
				if err != nil {
					if errors.Is(err, cas.ErrPending) {
						res := Result{
							Text:    "SYNC_PENDING: " + resolved + " (reference is valid; blob has not arrived — nothing was fabricated or repaired)",
							IsError: true,
						}
						res.Audit = map[string]any{"resolved": resolved, "pending": true}
						return res
					}
					return failResult(err)
				}
				res := okJSON(map[string]any{"sha256": resolved, "size": len(blob)})
				if utf8.Valid(blob) {
					res.Text = string(mustJSON(map[string]any{"sha256": resolved, "size": len(blob), "content": string(blob)}))
				} else {
					res.Text = string(mustJSON(map[string]any{"sha256": resolved, "size": len(blob), "content_base64": base64.StdEncoding.EncodeToString(blob)}))
				}
				res.Audit = map[string]any{"sha256": resolved, "size": len(blob)}
				return res
			},
		},
		{
			Name: "hub_shared_write",
			Description: "Atomically write one file inside the shared domain through the same policy path as `hub write`. " +
				"kind must be a shared-domain kind, path must start with shared/, machine-local identity in content is rejected, " +
				"and protected instruction-file basenames are blacklisted.",
			Audited: true,
			Params: []Param{
				{Name: "kind", Type: "string", Description: "shared-domain write kind", Required: true, Enum: sharedKindEnum},
				{Name: "path", Type: "string", Description: "target path relative to HUB_ROOT, must start with shared/", Required: true},
				{Name: "content", Type: "string", Description: "inline file content", Required: true},
			},
			Handler: func(s *Server, a map[string]any) Result {
				return s.sharedWrite(argStr(a, "kind"), argStr(a, "path"), argStr(a, "content"))
			},
		},
		{
			Name:        "hub_session_append",
			Description: "Append one event to this device's open session shard for a harness (append-only, flock-serialized).",
			Audited:     true,
			Params: []Param{
				{Name: "harness", Type: "string", Description: "harness id (e.g. hermes, openclaw)", Required: true},
				{Name: "kind", Type: "string", Description: "event kind (default event)"},
				{Name: "text", Type: "string", Description: "event text (stored as {\"text\": ...} payload)", Required: true},
			},
			Handler: func(s *Server, a map[string]any) Result {
				harness := argStr(a, "harness")
				if !toolNameRe.MatchString(harness) {
					return reject("invalid harness id %q (use [A-Za-z0-9_-]+)", harness)
				}
				payload, err := json.Marshal(map[string]string{"text": argStr(a, "text")})
				if err != nil {
					return failResult(err)
				}
				ev, err := session.Append(s.Roots, harness, orDefault(argStr(a, "kind"), "event"), payload)
				if err != nil {
					return failResult(err)
				}
				res := okJSON(ev)
				res.Audit = map[string]any{"harness": ev.Harness, "event_id": ev.EventID, "seq": ev.Seq}
				return res
			},
		},
		{
			Name:        "hub_cas_put",
			Description: "Store an inline blob in the content-addressed store (shared/data). Optional ref name; expect_sha rejects a hash mismatch.",
			Audited:     true,
			Params: []Param{
				{Name: "content", Type: "string", Description: "inline blob content", Required: true},
				{Name: "name", Type: "string", Description: "also create a ref with this name"},
				{Name: "expect_sha", Type: "string", Description: "reject unless content hashes to this value"},
			},
			Handler: func(s *Server, a map[string]any) Result {
				tmp, err := s.stageTemp(argStr(a, "content"))
				if err != nil {
					return failResult(err)
				}
				defer os.Remove(tmp)
				sha, size, existed, err := cas.Put(s.Roots, tmp, argStr(a, "expect_sha"), argStr(a, "name"))
				if err != nil {
					return reject("%v", err)
				}
				res := okJSON(map[string]any{"sha256": sha, "size": size, "existed": existed, "ref": argStr(a, "name")})
				res.Audit = map[string]any{"sha256": sha, "size": size, "ref": argStr(a, "name"), "existed": existed}
				return res
			},
		},
		{
			Name:        "hub_project_new",
			Description: "Create a managed project (projects/<name> with a scaffolded repo). Never overwrites an existing project.",
			Audited:     true,
			Params: []Param{
				{Name: "name", Type: "string", Description: "project name ([a-z0-9][a-z0-9._-]{0,63})", Required: true},
			},
			Handler: func(s *Server, a map[string]any) Result {
				name := argStr(a, "name")
				var buf bytes.Buffer
				if err := project.New(s.Roots, name, &buf); err != nil {
					return reject("%v", err)
				}
				pr, err := s.Roots.ProjectRoot(name)
				if err != nil {
					return failResult(err)
				}
				rel, _ := filepath.Rel(s.Roots.Root, pr)
				res := okJSON(map[string]any{"created": name, "path": filepath.ToSlash(rel), "repo": filepath.ToSlash(rel) + "/repo"})
				res.Audit = map[string]any{"name": name, "path": filepath.ToSlash(rel)}
				return res
			},
		},
		{
			Name:        "hub_conflict_scan",
			Description: "Three-way base-hash comparison over recorded documents. Read-only: reports CONFLICTED, never merges.",
			Params:      nil,
			Handler: func(s *Server, a map[string]any) Result {
				rep, err := conflict.Scan(s.Roots)
				if err != nil {
					return failResult(err)
				}
				return okJSON(rep)
			},
		},
		{
			Name:        "hub_conflict_find",
			Description: "List Syncthing-style *.sync-conflict-* files (detect only; nothing renamed or deleted).",
			Handler: func(s *Server, a map[string]any) Result {
				files, err := conflict.Find(s.Roots)
				if err != nil {
					return failResult(err)
				}
				return okJSON(map[string]any{"sync_conflict_files": files, "count": len(files)})
			},
		},
		{
			Name:        "hub_conflict_record",
			Description: "Record this machine's hash for a mutable shared document (enables three-way conflict detection). rebase accepts current content as the agreed base.",
			Audited:     true,
			Params: []Param{
				{Name: "path", Type: "string", Description: "document path relative to HUB_ROOT (must be under shared/)", Required: true},
				{Name: "rebase", Type: "boolean", Description: "accept current content as the new agreed base"},
			},
			Handler: func(s *Server, a map[string]any) Result {
				p := argStr(a, "path")
				if !strings.HasPrefix(filepath.ToSlash(filepath.Clean(p)), "shared/") {
					return reject("conflict record path %q must be under shared/", p)
				}
				ref, err := conflict.Record(s.Roots, p, argBool(a, "rebase"))
				if err != nil {
					return failResult(err)
				}
				res := okJSON(ref)
				res.Audit = map[string]any{"path": ref.Path, "sha256": ref.SHA256, "base_sha256": ref.BaseSHA}
				return res
			},
		},
	}
}

func orDefault(v, def string) string {
	if v == "" {
		return def
	}
	return v
}

func mustJSON(v any) []byte {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return []byte("ERROR: " + err.Error())
	}
	return b
}

// stageTemp writes inline content to a temp file under hub/var/tmp/mcp so the
// write goes through the same read-file -> policy -> atomic-write sequence as
// `hub write --from FILE`.
func (s *Server) stageTemp(content string) (string, error) {
	dir := filepath.Join(s.Roots.Sys, "var", "tmp", "mcp")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	f, err := os.CreateTemp(dir, ".tmp-inline-*")
	if err != nil {
		return "", err
	}
	defer f.Close()
	if _, err := f.WriteString(content); err != nil {
		return "", err
	}
	if err := f.Sync(); err != nil {
		return "", err
	}
	return f.Name(), nil
}
