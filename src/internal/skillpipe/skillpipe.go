// Package skillpipe enforces the Hub skills pipeline: the upstream
// vercel-labs/skills CLI is used only as an import/lock/restore ENGINE in a
// staging workspace; promotion into the SSOT goes through this gate, which
// rejects same-name collisions from different sources (the CLI itself
// silently overwrites — recorded as a P2 finding).
//
// S3: the SSOT is the three-level tree
//
//	shared/agents/<machine>/<harness>/<agent>/skills/<skill>/
//
// one scope per agent; every device owns its own subtree. The flat root
// shared/skills stays as a legacy compatibility root (the two P2 fixtures
// are not migrated) and is reported with scope="legacy". Same-name skills in
// DIFFERENT scopes are the normal case, not a collision: they are reported
// report-only (Duplicates) and never rejected. Only same-scope same-name
// skills with different content are rejected (no silent overwrite).
package skillpipe

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"hub/internal/hashx"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"hub/internal/atomicio"
	"hub/internal/config"
	"hub/internal/domain"
	"hub/internal/root"
)

// Scope is one agent skill scope: the first three segments of the tree.
type Scope struct {
	Machine string `json:"machine"`
	Harness string `json:"harness"`
	Agent   string `json:"agent"`
}

// String renders the scope as machine/harness/agent.
func (s Scope) String() string {
	return s.Machine + "/" + s.Harness + "/" + s.Agent
}

// LegacyScope is the scope label of the flat shared/skills root.
const LegacyScope = "legacy"

// MachineName reads hostname from hub/etc/machine.toml — the authoritative
// machine segment of the tree. Never os.Hostname() (the directory segment is
// a project decision, e.g. "host" on peer-host).
func MachineName(r *root.Roots) string {
	t, err := config.LoadTable(config.MachinePath(r.Sys))
	if err != nil {
		return ""
	}
	hn, _ := t.Get("hostname")
	return hn
}

// DefaultScope is the scope Import targets when --into is not given.
func DefaultScope(r *root.Roots) (Scope, error) {
	m := MachineName(r)
	if m == "" {
		return Scope{}, fmt.Errorf("cannot resolve machine segment: hub/etc/machine.toml has no hostname; pass --into <machine>/<harness>/<agent>")
	}
	return Scope{Machine: m, Harness: "hermes", Agent: "default"}, nil
}

// runtimeState reports whether a tree-relative path is per-agent runtime
// state rather than skill content. The predicate is aligned line by line
// with shared/.gitignore (agents/** exclusions): those files are machine- and
// version-bound, append-only ledgers and interpreter bytecode, so they must
// not count as skill files nor take part in collision comparisons.
func runtimeState(rel string) bool {
	segs := strings.Split(rel, "/")
	base := segs[len(segs)-1]
	// atomicio leaves .<base>.lock flock files on purpose (P1).
	if strings.HasPrefix(base, ".") && strings.HasSuffix(base, ".lock") {
		return true
	}
	if strings.HasSuffix(base, ".pyc") {
		return true
	}
	for _, s := range segs {
		switch s {
		case ".usage.json", ".curator_ledger.jsonl", ".curator_state", ".bundled_manifest":
			return true
		case ".locks", ".hub", "__pycache__", ".archive":
			// directory names: everything below them is runtime state /
			// retired bodies, never skill content.
			return true
		}
	}
	return false
}

// skillDirs lists skill directories under skillsRoot recursively, as
// "/"-joined paths relative to skillsRoot. Hermes skill trees nest skills
// under category directories (skills/<category>/<skill>/SKILL.md), so a
// single-level scan would miss most of them. Runtime state and .archive
// (retired skill bodies, kept in git but not active skills) are excluded.
func skillDirs(skillsRoot string) ([]string, error) {
	if _, err := os.Stat(skillsRoot); err != nil {
		if os.IsNotExist(err) {
			return []string{}, nil
		}
		return nil, err
	}
	out := []string{}
	err := filepath.Walk(skillsRoot, func(p string, fi os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if !fi.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(skillsRoot, p)
		if err != nil {
			return err
		}
		if rel == "." {
			return nil
		}
		if runtimeState(rel) {
			return filepath.SkipDir
		}
		if md, err := os.Stat(filepath.Join(p, "SKILL.md")); err == nil && md.Mode().IsRegular() {
			out = append(out, rel)
		}
		return nil
	})
	sort.Strings(out)
	return out, err
}

// selfOrSubtree reports whether rel is itself a skill dir or a category
// directory holding skills (i.e. neither is a broken/orphan skill folder).
func selfOrSubtree(dirs []string, rel string) bool {
	prefix := rel + "/"
	for _, d := range dirs {
		if d == rel || strings.HasPrefix(d, prefix) {
			return true
		}
	}
	return false
}

// SkillDirs detects skill folders (dirs containing SKILL.md) under from.
func SkillDirs(from string) ([]string, error) {
	entries, err := os.ReadDir(from)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, e := range entries {
		// entries may be symlinks to dirs (skills install links from the
		// .agents store); resolve before deciding.
		if !e.IsDir() {
			if fi, err := os.Stat(filepath.Join(from, e.Name())); err != nil || !fi.IsDir() {
				continue
			}
		}
		if fi, err := os.Stat(filepath.Join(from, e.Name(), "SKILL.md")); err == nil && fi.Mode().IsRegular() {
			// resolve symlinks so filepath.Walk descends into the real dir
			p, err := filepath.EvalSymlinks(filepath.Join(from, e.Name()))
			if err != nil {
				return nil, err
			}
			out = append(out, p)
		}
	}
	return out, nil
}

// filesUnder lists content files under dir, excluding runtime state.
// Symlinks are never listed: the source tree is untrusted (third-party
// skills engine output, peer-synced trees), and following links let
// os.ReadFile pull arbitrary host files (private keys, credentials) into
// the git-tracked, Syncthing-replicated shared domain (audit 06 H1).
// filepath.Walk lstats, so symlinks arrive here as ModeSymlink and
// symlinked directories are not descended.
func filesUnder(dir string) ([]string, error) {
	var out []string
	err := filepath.Walk(dir, func(p string, fi os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if fi.Mode()&os.ModeSymlink != 0 {
			return nil
		}
		if !fi.IsDir() {
			rel, err := filepath.Rel(dir, p)
			if err != nil {
				return err
			}
			if runtimeState(rel) {
				return nil
			}
			out = append(out, rel)
		}
		return nil
	})
	sort.Strings(out)
	return out, err
}

// listSubdirs returns directory names under path (symlinks resolved).
func listSubdirs(path string) ([]string, error) {
	entries, err := os.ReadDir(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	out := []string{}
	for _, e := range entries {
		if fi, err := os.Stat(filepath.Join(path, e.Name())); err != nil || !fi.IsDir() {
			continue
		}
		out = append(out, e.Name())
	}
	sort.Strings(out)
	return out, nil
}

// AgentSkillRoots enumerates the scopes present in the three-level tree
// shared/agents/<machine>/<harness>/<agent>/skills (read-only, stable order).
func AgentSkillRoots(r *root.Roots) ([]Scope, error) {
	agentsDir := filepath.Join(r.Shared, "agents")
	out := []Scope{}
	machines, err := listSubdirs(agentsDir)
	if err != nil {
		return nil, err
	}
	for _, m := range machines {
		harnesses, err := listSubdirs(filepath.Join(agentsDir, m))
		if err != nil {
			return nil, err
		}
		for _, h := range harnesses {
			agents, err := listSubdirs(filepath.Join(agentsDir, m, h))
			if err != nil {
				return nil, err
			}
			for _, a := range agents {
				skillsDir := filepath.Join(agentsDir, m, h, a, "skills")
				if fi, err := os.Stat(skillsDir); err != nil || !fi.IsDir() {
					continue
				}
				out = append(out, Scope{Machine: m, Harness: h, Agent: a})
			}
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].String() < out[j].String() })
	return out, nil
}

// SkillInfo describes one SSOT skill and the scope it lives in.
type SkillInfo struct {
	Name          string `json:"name"`
	Machine       string `json:"machine"`
	Harness       string `json:"harness"`
	Agent         string `json:"agent"`
	Scope         string `json:"scope"`
	Path          string `json:"path"`
	Files         int    `json:"files"`
	Bytes         int64  `json:"bytes"`
	SkillMDSha256 string `json:"skill_md_sha256"`
}

func skillInfo(dir, name string, sc Scope, relPath, scope string) (SkillInfo, error) {
	files, err := filesUnder(dir)
	if err != nil {
		return SkillInfo{}, err
	}
	var bytes int64
	for _, rel := range files {
		if fi, err := os.Stat(filepath.Join(dir, rel)); err == nil {
			bytes += fi.Size()
		}
	}
	sha := ""
	if md, err := os.ReadFile(filepath.Join(dir, "SKILL.md")); err == nil {
		h := sha256.Sum256(md)
		sha = hex.EncodeToString(h[:])
	}
	return SkillInfo{
		Name: name, Machine: sc.Machine, Harness: sc.Harness, Agent: sc.Agent,
		Scope: scope, Path: relPath,
		Files: len(files), Bytes: bytes, SkillMDSha256: sha,
	}, nil
}

// List enumerates the SSOT skills: the three-level tree plus the legacy
// flat root (read-only). Empty roots yield []SkillInfo{} — never nil.
func List(r *root.Roots) ([]SkillInfo, error) {
	out := []SkillInfo{}
	scopes, err := AgentSkillRoots(r)
	if err != nil {
		return nil, err
	}
	for _, sc := range scopes {
		skillsDir := filepath.Join(r.Shared, "agents", sc.Machine, sc.Harness, sc.Agent, "skills")
		names, err := skillDirs(skillsDir)
		if err != nil {
			return nil, err
		}
		for _, name := range names {
			dir := filepath.Join(skillsDir, name)
			rel := filepath.Join("shared", "agents", sc.Machine, sc.Harness, sc.Agent, "skills", name)
			info, err := skillInfo(dir, name, sc, rel, sc.String())
			if err != nil {
				return nil, err
			}
			out = append(out, info)
		}
	}
	// legacy flat root
	legacyRoot := filepath.Join(r.Shared, "skills")
	names, err := skillDirs(legacyRoot)
	if err != nil {
		return nil, err
	}
	for _, name := range names {
		dir := filepath.Join(legacyRoot, name)
		info, err := skillInfo(dir, name, Scope{Machine: "-", Harness: "-", Agent: "-"}, filepath.Join("shared", "skills", name), LegacyScope)
		if err != nil {
			return nil, err
		}
		out = append(out, info)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Scope != out[j].Scope {
			return out[i].Scope < out[j].Scope
		}
		return out[i].Name < out[j].Name
	})
	return out, nil
}

// DupGroup is one skill name present in more than one scope.
type DupGroup struct {
	Name   string   `json:"name"`
	Scopes []string `json:"scopes"`
}

// Duplicates reports skill names that exist in more than one scope.
// Cross-scope duplication is the normal case on a multi-device hub (every
// device owns its own subtree), so this is report-only and never a rejection.
func Duplicates(r *root.Roots) ([]DupGroup, error) {
	infos, err := List(r)
	if err != nil {
		return nil, err
	}
	byName := map[string][]string{}
	order := []string{}
	for _, in := range infos {
		if _, seen := byName[in.Name]; !seen {
			order = append(order, in.Name)
		}
		byName[in.Name] = append(byName[in.Name], in.Scope)
	}
	out := []DupGroup{}
	for _, name := range order {
		if len(byName[name]) > 1 {
			out = append(out, DupGroup{Name: name, Scopes: byName[name]})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

// Import promotes skill folders from a staging dir into the tree scope of
// <machine>/<harness>/<agent> via the domain policy + atomic write pipeline.
// into == "" means DefaultScope(r). Same-scope skill with DIFFERENT content
// from a new source is rejected (no silent overwrite); identical content is
// idempotent (skipped). Cross-scope names are never rejected.
func Import(r *root.Roots, from, into string, dryRun bool, w io.Writer) error {
	sc, err := parseScope(into)
	if err != nil {
		return err
	}
	if into == "" {
		if sc, err = DefaultScope(r); err != nil {
			return err
		}
	}
	skills, err := SkillDirs(from)
	if err != nil {
		return err
	}
	if len(skills) == 0 {
		return fmt.Errorf("no skill folders (dirs with SKILL.md) under %s", from)
	}
	skillsRoot := filepath.Join(r.Shared, "agents", sc.Machine, sc.Harness, sc.Agent, "skills")
	// collision gate first: reject BEFORE writing anything
	for _, s := range skills {
		name := filepath.Base(s)
		dest := filepath.Join(skillsRoot, name)
		if _, err := os.Stat(dest); err != nil {
			continue // new skill in this scope
		}
		srcFiles, err := filesUnder(s)
		if err != nil {
			return err
		}
		dstFiles, err := filesUnder(dest)
		if err != nil {
			return err
		}
		if strings.Join(srcFiles, ",") != strings.Join(dstFiles, ",") {
			return fmt.Errorf("REJECT: skill %q exists in scope %s with a different file set (collision from %s); no silent overwrite", name, sc, from)
		}
		for _, rel := range srcFiles {
			a, err := os.ReadFile(filepath.Join(s, rel))
			if err != nil {
				return err
			}
			b, err := os.ReadFile(filepath.Join(dest, rel))
			if err != nil {
				return err
			}
			if string(a) != string(b) {
				return fmt.Errorf("REJECT: skill %q exists in scope %s with different content in %s (collision from %s); no silent overwrite", name, sc, rel, from)
			}
		}
		fmt.Fprintf(w, "SKIP   skill %q already in scope %s, byte-identical\n", name, sc)
	}
	if dryRun {
		fmt.Fprintf(w, "DRY-RUN would import %d skill folder(s) into %s\n", len(skills), skillsRoot)
		return nil
	}
	for _, s := range skills {
		name := filepath.Base(s)
		dest := filepath.Join(skillsRoot, name)
		_, destStat := os.Stat(dest)
		destExisted := destStat == nil
		srcFiles, err := filesUnder(s)
		if err != nil {
			return err
		}
		for _, rel := range srcFiles {
			relPath := filepath.Join("shared", "agents", sc.Machine, sc.Harness, sc.Agent, "skills", name, rel)
			abs := filepath.Join(r.Root, relPath)
			target, _, err := domain.CheckWritePath(r, domain.KindSkill, abs)
			if err != nil {
				return writeAborted(dest, destExisted, fmt.Errorf("policy for %s: %w", relPath, err))
			}
			content, err := os.ReadFile(filepath.Join(s, rel))
			if err != nil {
				return writeAborted(dest, destExisted, err)
			}
			// Same content rule as MCP hub_shared_write (audit 06 M8): skill
			// files sync through git + Syncthing and must not carry
			// machine-local identity.
			if err := domain.SharedContentGuard(r, content); err != nil {
				return writeAborted(dest, destExisted, fmt.Errorf("content policy for %s: %w", relPath, err))
			}
			if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
				return writeAborted(dest, destExisted, err)
			}
			if err := atomicio.Write(target, content, atomicio.Options{
				BackupDir: filepath.Join(r.Sys, "var", "backup"),
				BackupRel: relPath,
			}); err != nil {
				return writeAborted(dest, destExisted, err)
			}
			fmt.Fprintf(w, "WROTE  %s (%d bytes)\n", target, len(content))
		}
	}
	return nil
}

// writeAborted unwinds a mid-write Import/Adopt of a NEW skill: the skill
// directory did not exist before this run, so removing it loses nothing and
// prevents the collision gate (file-set mismatch => permanent REJECT) from
// poisoning every retry. A skill that existed before the run is never
// removed: its files are rewritten atomically, so it is intact on failure.
func writeAborted(dest string, existedBefore bool, err error) error {
	if existedBefore {
		return err
	}
	if rmErr := os.RemoveAll(dest); rmErr != nil {
		return fmt.Errorf("%w (and rollback of %s failed: %v)", err, dest, rmErr)
	}
	return fmt.Errorf("%w (new files rolled back; no partial skill left)", err)
}

// parseScope validates a machine/harness/agent triple.
func parseScope(s string) (Scope, error) {
	if s == "" {
		return Scope{}, nil
	}
	parts := strings.Split(s, "/")
	if len(parts) != 3 {
		return Scope{}, fmt.Errorf("--into must be <machine>/<harness>/<agent>, got %q", s)
	}
	for _, p := range parts {
		if p == "" || p == "." || p == ".." || strings.ContainsAny(p, "/\\") {
			return Scope{}, fmt.Errorf("--into has an invalid segment in %q", s)
		}
	}
	return Scope{Machine: parts[0], Harness: parts[1], Agent: parts[2]}, nil
}

// Verify sanity-checks every SSOT skill in the tree and the legacy root:
// SKILL.md must exist and be non-empty. Problems are prefixed with the scope.
// Returns []string{} when clean — never nil. Read-only.
func Verify(r *root.Roots) ([]string, error) {
	problems := []string{} // never nil: JSON consumers must see [], not null
	scopes, err := AgentSkillRoots(r)
	if err != nil {
		return nil, err
	}
	check := func(dir, name, scope string) {
		md := filepath.Join(dir, "SKILL.md")
		fi, err := os.Stat(md)
		if err != nil || !fi.Mode().IsRegular() {
			problems = append(problems, scope+"/"+name+": missing SKILL.md")
			return
		}
		if fi.Size() == 0 {
			problems = append(problems, scope+"/"+name+": empty SKILL.md")
		}
	}
	// orphans: a top-level entry that is neither runtime state, nor a skill,
	// nor a category directory holding skills.
	orphans := func(skillsDir, scope string, dirs []string) error {
		entries, err := os.ReadDir(skillsDir)
		if err != nil {
			if os.IsNotExist(err) {
				return nil
			}
			return err
		}
		for _, e := range entries {
			rel := e.Name()
			if runtimeState(rel) {
				continue
			}
			fi, err := os.Stat(filepath.Join(skillsDir, rel))
			if err != nil || !fi.IsDir() {
				continue
			}
			if selfOrSubtree(dirs, rel) {
				continue
			}
			problems = append(problems, scope+"/"+rel+": missing SKILL.md")
		}
		return nil
	}
	for _, sc := range scopes {
		skillsDir := filepath.Join(r.Shared, "agents", sc.Machine, sc.Harness, sc.Agent, "skills")
		dirs, err := skillDirs(skillsDir)
		if err != nil {
			return nil, err
		}
		for _, name := range dirs {
			check(filepath.Join(skillsDir, name), name, sc.String())
		}
		if err := orphans(skillsDir, sc.String(), dirs); err != nil {
			return nil, err
		}
	}
	legacyRoot := filepath.Join(r.Shared, "skills")
	ldirs, err := skillDirs(legacyRoot)
	if err != nil {
		return nil, err
	}
	for _, name := range ldirs {
		check(filepath.Join(legacyRoot, name), name, LegacyScope)
	}
	if err := orphans(legacyRoot, LegacyScope, ldirs); err != nil {
		return nil, err
	}
	sort.Strings(problems)
	return problems, nil
}

// ---------------------------------------------------------------------------
// S4: cross-agent adopt — copy a skill from one scope into another, with a
// provenance record (.adopt.json) and a staleness check. Copy only: the
// source is never moved or deleted.
// ---------------------------------------------------------------------------

// adoptRecord is one entry of a scope's .adopt.json provenance file.
type adoptRecord struct {
	Name          string `json:"name"`
	FromScope     string `json:"from_scope"`
	FromPath      string `json:"from_path"`
	SkillMDSha256 string `json:"skill_md_sha256"`
	AdoptedAt     string `json:"adopted_at"`
	Files         int    `json:"files"`
	Bytes         int64  `json:"bytes"`
}

// adoptFile is the on-disk shape of .adopt.json: a map keyed by skill name.
type adoptFile struct {
	Records map[string]adoptRecord `json:"records"`
}

// adoptPath returns the .adopt.json path for a scope's skills directory.
func adoptPath(skillsDir string) string {
	return filepath.Join(skillsDir, ".adopt.json")
}

// readAdopt reads a scope's .adopt.json. A missing or empty file yields an
// empty (non-nil) record map; a corrupt file is an error (never silently
// reset — provenance must not be lost by accident).
func readAdopt(skillsDir string) (map[string]adoptRecord, error) {
	p := adoptPath(skillsDir)
	b, err := os.ReadFile(p)
	if err != nil {
		if os.IsNotExist(err) {
			return map[string]adoptRecord{}, nil
		}
		return nil, err
	}
	if len(strings.TrimSpace(string(b))) == 0 {
		return map[string]adoptRecord{}, nil
	}
	var af adoptFile
	if err := json.Unmarshal(b, &af); err != nil {
		return nil, fmt.Errorf("corrupt %s: %w", p, err)
	}
	if af.Records == nil {
		af.Records = map[string]adoptRecord{}
	}
	return af.Records, nil
}

// writeAdopt atomically writes the record map via the domain policy +
// atomicio pipeline (same gate as skill bodies).
func writeAdopt(r *root.Roots, skillsDir string, recs map[string]adoptRecord) error {
	if recs == nil {
		recs = map[string]adoptRecord{}
	}
	b, err := json.MarshalIndent(adoptFile{Records: recs}, "", "  ")
	if err != nil {
		return err
	}
	b = append(b, '\n')
	abs := adoptPath(skillsDir)
	target, _, err := domain.CheckWritePath(r, domain.KindSkill, abs)
	if err != nil {
		return fmt.Errorf("policy for %s: %w", abs, err)
	}
	if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
		return err
	}
	relPath, err := filepath.Rel(r.Root, target)
	if err != nil {
		return err
	}
	return atomicio.Write(target, b, atomicio.Options{
		BackupDir: filepath.Join(r.Sys, "var", "backup"),
		BackupRel: relPath,
	})
}

// sha256File returns the hex sha256 of a file's content.
// sha256File hashes a file with the shared streaming hasher.
func sha256File(p string) (string, error) {
	sha, _, err := hashx.File(p)
	return sha, err
}

// scopeSkillsDir resolves a scope string to its skills directory.
func scopeSkillsDir(r *root.Roots, scope string) (string, Scope, error) {
	sc, err := parseScope(scope)
	if err != nil {
		return "", Scope{}, err
	}
	return filepath.Join(r.Shared, "agents", sc.Machine, sc.Harness, sc.Agent, "skills"), sc, nil
}

// AdoptResult is what one Adopt call did (for --json output).
type AdoptResult struct {
	Name      string `json:"name"`
	FromScope string `json:"from_scope"`
	IntoScope string `json:"into_scope"`
	Status    string `json:"status"` // WROTE | SKIP | DRY-RUN
	Files     int    `json:"files"`
	Bytes     int64  `json:"bytes"`
}

// Adopt copies skill `name` (a tree-relative path under fromScope's skills
// dir, e.g. "alpha" or "creative/foo") from fromScope into intoScope. The
// source is never moved or deleted. Every file passes domain.CheckWritePath
// (KindSkill) + atomicio.Write. Collision semantics reuse the S3 gate:
// same-scope same-name with identical content => SKIP (idempotent, record
// refreshed); different content => REJECT (no silent overwrite). On success
// the target scope's .adopt.json gains/refreshes one provenance record.
func Adopt(r *root.Roots, fromScope, name, intoScope string, dryRun bool, w io.Writer) (AdoptResult, error) {
	res := AdoptResult{Name: name, FromScope: fromScope, IntoScope: intoScope}
	if name == "" {
		return res, fmt.Errorf("skill name required")
	}
	for _, seg := range strings.Split(name, "/") {
		if seg == "" || seg == "." || seg == ".." {
			return res, fmt.Errorf("invalid skill name %q", name)
		}
	}
	fromDir, fromSc, err := scopeSkillsDir(r, fromScope)
	if err != nil {
		return res, err
	}
	intoDir, intoSc, err := scopeSkillsDir(r, intoScope)
	if err != nil {
		return res, err
	}
	srcDir := filepath.Join(fromDir, filepath.FromSlash(name))
	srcFiles, err := filesUnder(srcDir)
	if err != nil {
		if os.IsNotExist(err) {
			return res, fmt.Errorf("source skill %q not found in scope %s", name, fromSc)
		}
		return res, err
	}
	if len(srcFiles) == 0 {
		return res, fmt.Errorf("source skill %q in scope %s has no content files", name, fromSc)
	}
	var srcBytes int64
	for _, rel := range srcFiles {
		if fi, err := os.Stat(filepath.Join(srcDir, rel)); err == nil {
			srcBytes += fi.Size()
		}
	}
	srcSha, err := sha256File(filepath.Join(srcDir, "SKILL.md"))
	if err != nil {
		return res, fmt.Errorf("source skill %q in scope %s has no readable SKILL.md: %w", name, fromSc, err)
	}
	dstDir := filepath.Join(intoDir, filepath.FromSlash(name))
	// collision gate (S3 semantics), before any write
	if _, err := os.Stat(dstDir); err == nil {
		dstFiles, err := filesUnder(dstDir)
		if err != nil {
			return res, err
		}
		if strings.Join(srcFiles, ",") != strings.Join(dstFiles, ",") {
			return res, fmt.Errorf("REJECT: skill %q exists in scope %s with a different file set (adopt from %s); no silent overwrite", name, intoSc, fromSc)
		}
		for _, rel := range srcFiles {
			a, err := os.ReadFile(filepath.Join(srcDir, rel))
			if err != nil {
				return res, err
			}
			b, err := os.ReadFile(filepath.Join(dstDir, rel))
			if err != nil {
				return res, err
			}
			if string(a) != string(b) {
				return res, fmt.Errorf("REJECT: skill %q exists in scope %s with different content in %s (adopt from %s); no silent overwrite", name, intoSc, rel, fromSc)
			}
		}
		res.Files = len(srcFiles)
		res.Bytes = srcBytes
		if dryRun {
			res.Status = "DRY-RUN"
			fmt.Fprintf(w, "DRY-RUN skill %q already in scope %s, byte-identical (would SKIP; record refresh)\n", name, intoSc)
			return res, nil
		}
		res.Status = "SKIP"
		recs, err := readAdopt(intoDir)
		if err != nil {
			return res, err
		}
		recs[name] = adoptRecord{
			Name: name, FromScope: fromSc.String(), FromPath: name,
			SkillMDSha256: srcSha, AdoptedAt: time.Now().UTC().Format(time.RFC3339),
			Files: len(srcFiles), Bytes: srcBytes,
		}
		if err := writeAdopt(r, intoDir, recs); err != nil {
			return res, err
		}
		fmt.Fprintf(w, "SKIP   skill %q already in scope %s, byte-identical; provenance record refreshed\n", name, intoSc)
		return res, nil
	}
	res.Status = "DRY-RUN"
	res.Files = len(srcFiles)
	res.Bytes = srcBytes
	if dryRun {
		fmt.Fprintf(w, "DRY-RUN would adopt %q from %s into %s (%d files, %d bytes)\n", name, fromSc, intoSc, len(srcFiles), srcBytes)
		return res, nil
	}
	// read the provenance file BEFORE writing bodies: a corrupt record must
	// fail the adopt without leaving a half-adopted skill behind.
	recs, err := readAdopt(intoDir)
	if err != nil {
		return res, err
	}
	for _, rel := range srcFiles {
		relPath := filepath.Join("shared", "agents", intoSc.Machine, intoSc.Harness, intoSc.Agent, "skills", name, rel)
		abs := filepath.Join(r.Root, relPath)
		target, _, err := domain.CheckWritePath(r, domain.KindSkill, abs)
		if err != nil {
			return res, writeAborted(dstDir, false, fmt.Errorf("policy for %s: %w", relPath, err))
		}
		content, err := os.ReadFile(filepath.Join(srcDir, rel))
		if err != nil {
			return res, writeAborted(dstDir, false, err)
		}
		// Same content rule as MCP hub_shared_write (audit 06 M8).
		if err := domain.SharedContentGuard(r, content); err != nil {
			return res, writeAborted(dstDir, false, fmt.Errorf("content policy for %s: %w", relPath, err))
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
			return res, writeAborted(dstDir, false, err)
		}
		if err := atomicio.Write(target, content, atomicio.Options{
			BackupDir: filepath.Join(r.Sys, "var", "backup"),
			BackupRel: relPath,
		}); err != nil {
			return res, writeAborted(dstDir, false, err)
		}
		fmt.Fprintf(w, "WROTE  %s (%d bytes)\n", target, len(content))
	}
	recs[name] = adoptRecord{
		Name: name, FromScope: fromSc.String(), FromPath: name,
		SkillMDSha256: srcSha, AdoptedAt: time.Now().UTC().Format(time.RFC3339),
		Files: len(srcFiles), Bytes: srcBytes,
	}
	if err := writeAdopt(r, intoDir, recs); err != nil {
		return res, err
	}
	res.Status = "WROTE"
	fmt.Fprintf(w, "ADOPTED %q from %s into %s (%d files, %d bytes); record in .adopt.json\n", name, fromSc, intoSc, len(srcFiles), srcBytes)
	return res, nil
}

// AdoptCheckLine is one row of the staleness report.
type AdoptCheckLine struct {
	Name      string `json:"name"`
	FromScope string `json:"from_scope"`
	Status    string `json:"status"` // CURRENT | STALE | MISSING | INVALID
	Recorded  string `json:"recorded"`
	Now       string `json:"now"`
	Detail    string `json:"detail,omitempty"` // why INVALID (untrusted record diagnostics)
}

// safeUnder resolves rel under base and proves the result stays inside base.
// .adopt.json is untrusted on-disk input (peer-deliverable): FromPath must
// not be absolute, must not contain empty/./.. segments, and the cleaned
// path must remain under base (audit 06 M9).
func safeUnder(base, rel string) (string, error) {
	if rel == "" {
		return "", fmt.Errorf("empty from_path")
	}
	if filepath.IsAbs(rel) {
		return "", fmt.Errorf("absolute from_path %q not allowed", rel)
	}
	for _, seg := range strings.Split(filepath.ToSlash(rel), "/") {
		if seg == "" || seg == "." || seg == ".." {
			return "", fmt.Errorf("from_path %q has an invalid segment", rel)
		}
	}
	p := filepath.Join(base, filepath.FromSlash(rel))
	if p != base && !strings.HasPrefix(p, base+string(os.PathSeparator)) {
		return "", fmt.Errorf("from_path %q escapes %s", rel, base)
	}
	return p, nil
}

// AdoptCheck compares every recorded skill_md_sha256 against the source's
// current value (read-only). Missing sources are reported, never deleted —
// neither the record nor the adopted copy is touched (hard rule: no data
// deletion). Returns lines sorted by scope/name; empty input yields
// []AdoptCheckLine{} — never nil.
func AdoptCheck(r *root.Roots) ([]AdoptCheckLine, error) {
	out := []AdoptCheckLine{}
	scopes, err := AgentSkillRoots(r)
	if err != nil {
		return nil, err
	}
	for _, sc := range scopes {
		skillsDir := filepath.Join(r.Shared, "agents", sc.Machine, sc.Harness, sc.Agent, "skills")
		recs, err := readAdopt(skillsDir)
		if err != nil {
			return nil, err
		}
		names := make([]string, 0, len(recs))
		for n := range recs {
			names = append(names, n)
		}
		sort.Strings(names)
		for _, n := range names {
			rec := recs[n]
			line := AdoptCheckLine{Name: n, FromScope: rec.FromScope, Recorded: rec.SkillMDSha256}
			fromDir, _, err := scopeSkillsDir(r, rec.FromScope)
			if err != nil {
				// Untrusted record: diagnose it and keep the report going.
				line.Status = "INVALID"
				line.Detail = fmt.Sprintf("bad from_scope: %v", err)
				out = append(out, line)
				continue
			}
			skillMD, perr := safeUnder(fromDir, rec.FromPath)
			if perr != nil {
				line.Status = "INVALID"
				line.Detail = perr.Error()
				out = append(out, line)
				continue
			}
			skillMD = filepath.Join(skillMD, "SKILL.md")
			// Symlink containment: a from_path whose target resolves outside
			// the source scope is a hostile record, never a read.
			if resolved, rerr := filepath.EvalSymlinks(skillMD); rerr == nil {
				base, berr := filepath.EvalSymlinks(fromDir)
				if berr == nil && resolved != base && !strings.HasPrefix(resolved, base+string(os.PathSeparator)) {
					line.Status = "INVALID"
					line.Detail = "from_path resolves outside the source scope"
					out = append(out, line)
					continue
				}
				skillMD = resolved
			}
			now, err := sha256File(skillMD)
			switch {
			case err != nil:
				if os.IsNotExist(err) {
					line.Status = "MISSING"
				} else {
					return nil, err
				}
			case now == rec.SkillMDSha256:
				line.Status = "CURRENT"
			default:
				line.Status = "STALE"
				line.Now = now
			}
			out = append(out, line)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].FromScope != out[j].FromScope {
			return out[i].FromScope < out[j].FromScope
		}
		return out[i].Name < out[j].Name
	})
	return out, nil
}
