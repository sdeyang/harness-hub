// Package update implements the P6 update transaction family:
// check / plan / stage / apply / status / history / rollback and self update.
//
// Design contract (docs/UPDATE-POLICY.md + PHASE-06-PROMPT.md):
//   - Every transaction takes the machine-local update lock (internal/uplock).
//   - check is strictly read-only; offline => OFFLINE, never a state change.
//   - plan renders a candidate plan; zero side effects.
//   - stage builds an isolated staging generation and writes generation.lock.json.
//   - apply executes the 15-step transaction ONLY with a user approval marker;
//     without it apply is a dry-run render (zero writes, current stays ABSENT).
//   - rollback restores original pins/config and preserves user data.
//   - The current pointer is only ever created by an executed apply carrying
//     a user approval marker with scope "activate" (hub/var/integrations/
//     approvals/<id>.json); sessions without such a marker can never
//     activate (zero-activation gate).
package update

import (
	"bytes"
	"encoding/json"
	"fmt"

	"hub/internal/atomicio"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"hub/internal/integration"
	"hub/internal/manifest"
	"hub/internal/root"
)

// ---------------------------------------------------------------------------
// Types
// ---------------------------------------------------------------------------

// CheckStatus is the per-component result of an update check.
type CheckStatus string

const (
	StatusCurrent         CheckStatus = "CURRENT"
	StatusUpdateAvailable CheckStatus = "UPDATE_AVAILABLE"
	StatusOffline         CheckStatus = "OFFLINE"
	StatusDrift           CheckStatus = "DRIFT"
)

// CheckResult is one component's check outcome.
type CheckResult struct {
	ID     string      `json:"id"`
	Status CheckStatus `json:"status"`
	Pinned string      `json:"pinned_version"`
	Latest string      `json:"latest_version,omitempty"`
	Detail string      `json:"detail,omitempty"`
}

// CheckReport is the full check output.
type CheckReport struct {
	CheckedUTC string        `json:"checked_utc"`
	Offline    bool          `json:"offline"`
	Results    []CheckResult `json:"results"`
}

// PlanDocument is the candidate plan rendered by `update plan`.
type PlanDocument struct {
	ComponentID          string   `json:"component_id"`
	CurrentVersion       string   `json:"current_version"`
	CurrentCommit        string   `json:"current_commit"`
	TargetVersion        string   `json:"target_version,omitempty"`
	TargetCommit         string   `json:"target_commit,omitempty"`
	Bump                 string   `json:"bump,omitempty"` // MAJOR|MINOR|PATCH|UNKNOWN
	License              string   `json:"license"`
	Adapter              string   `json:"adapter"`
	AdapterAPI           string   `json:"adapter_api,omitempty"`
	ReplayChecklist      []string `json:"adapter_replay_checklist"`
	DependencyNotes      []string `json:"dependency_notes"`
	MigrationNotes       []string `json:"data_migration_notes"`
	RequiresUserApproval bool     `json:"requires_user_approval"`
	ApprovalReasons      []string `json:"approval_reasons"`
	CandidateOnly        bool     `json:"candidate_only"`
	Offline              bool     `json:"offline"`
	Notes                []string `json:"notes"`
}

// LockComponent is one component entry in generation.lock.json.
type LockComponent struct {
	ID            string `json:"id"`
	Repo          string `json:"repo"`
	Version       string `json:"version"`
	Commit        string `json:"commit"`
	GitTree       string `json:"git_tree,omitempty"`
	ArchiveSHA256 string `json:"archive_sha256,omitempty"`
	License       string `json:"license,omitempty"`
	Adapter       string `json:"adapter,omitempty"`
	CachePath     string `json:"cache_path,omitempty"`
	StagingPath   string `json:"staging_path,omitempty"`
	Files         int    `json:"files"`
}

// LockTest is one test result in generation.lock.json.
type LockTest struct {
	Name   string `json:"name"`
	Result string `json:"result"` // PASS|FAIL|SKIP
	Detail string `json:"detail,omitempty"`
}

// GenerationLock is the generation.lock.json document written by stage/apply.
type GenerationLock struct {
	Generation string        `json:"generation"`
	CreatedUTC string        `json:"created_utc"`
	Activation string        `json:"activation"` // none|staged|active|rolled-back
	Component  LockComponent `json:"component"`
	Tests      []LockTest    `json:"tests"`
	Notes      []string      `json:"notes,omitempty"`
}

// HistoryEntry is one row in the update history.
type HistoryEntry struct {
	TimestampUTC string `json:"timestamp_utc"`
	Operation    string `json:"operation"` // check|plan|stage|apply|rollback|self-update
	ComponentID  string `json:"component_id,omitempty"`
	Generation   string `json:"generation,omitempty"`
	Result       string `json:"result"`
	Detail       string `json:"detail,omitempty"`
}

// TransactionStep is one rendered step of the 15-step apply sequence.
type TransactionStep struct {
	N      int    `json:"n"`
	Action string `json:"action"`
	Detail string `json:"detail"`
}

// ApplyReport is the dry-run or executed apply output.
type ApplyReport struct {
	ComponentID      string            `json:"component_id"`
	DryRun           bool              `json:"dry_run"`
	Steps            []TransactionStep `json:"steps"`
	ImpactList       []string          `json:"impact_list"`
	ApprovalRequired bool              `json:"approval_required"`
	Generation       string            `json:"generation,omitempty"`
	Result           string            `json:"result"` // DRY_RUN|ACTIVATED|ROLLED_BACK|FAILED|PARTIAL
	Detail           string            `json:"detail,omitempty"`
}

// StatusReport is the `update status` output.
type StatusReport struct {
	CurrentPresent bool     `json:"current_present"`
	CurrentTarget  string   `json:"current_target,omitempty"`
	Generations    []string `json:"generations"`
	HealthyCount   int      `json:"healthy_generations"`
	Releases       []string `json:"releases"`
	HistoryEntries int      `json:"history_entries"`
	Warnings       []string `json:"warnings"`
}

// ---------------------------------------------------------------------------
// Transaction step sequence (UPDATE-POLICY.md §1)
// ---------------------------------------------------------------------------

// TransactionSteps returns the canonical 15-step apply sequence.
func TransactionSteps() []TransactionStep {
	return []TransactionStep{
		{1, "acquire-update-lock", "machine-local flock under hub/var/lock/; a second instance is rejected"},
		{2, "preflight", "git repo health, disk space, hub doctor pass, no conflicting transaction"},
		{3, "backup", "snapshot current pins/config/generation state before any mutation"},
		{4, "stage", "build isolated staging generation dir; lock commit/tag/checksum"},
		{5, "fetch-upstream", "fetch upstream at the locked commit into staging (never in-place pull)"},
		{6, "review-changes", "changelog, license SPDX, dependency delta, data migration needs"},
		{7, "replay-adapter", "re-apply Hub Adapter/overlay on the staged content; patch conflict => mark stale"},
		{8, "rebuild-component", "component-specific rebuild (npm ci / uv sync / plugin manifest) inside staging"},
		{9, "run-tests", "upstream tests + Adapter contract tests + offline tests inside staging"},
		{10, "write-generation-lock", "generation.lock.json: version/commit/hash/adapter/test results"},
		{11, "core-gate", "CORE components: all tests must pass before activation is allowed"},
		{12, "optional-partial", "OPTIONAL components: failure keeps old version and reports PARTIAL"},
		{13, "atomic-switch", "same-dir temp symlink + rename to switch current (requires user approval marker)"},
		{14, "smoke-test", "post-activation smoke; on failure immediately switch back to previous generation"},
		{15, "record-history", "append history entry, commit hub state, report result"},
	}
}

// ---------------------------------------------------------------------------
// Manifest + upstream helpers
// ---------------------------------------------------------------------------

// LoadManifest loads and validates the integration manifest for a root.
func LoadManifest(r *root.Roots) ([]manifest.Component, error) {
	return integration.Load(r)
}

var httpTimeout = 15 * time.Second

// fetchLatestRelease queries the GitHub releases/latest endpoint for a repo.
// Returns the tag name. On network failure returns an error (=> OFFLINE).
func fetchLatestRelease(client *http.Client, repo string) (string, error) {
	url := fmt.Sprintf("https://api.github.com/repos/%s/releases/latest", repo)
	req, err := http.NewRequest("GET", url, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "harness-hub-update-check")
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode == 404 {
		return "", fmt.Errorf("release not found (404)")
	}
	if resp.StatusCode != 200 {
		return "", fmt.Errorf("github api returned %d", resp.StatusCode)
	}
	var doc struct {
		TagName string `json:"tag_name"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&doc); err != nil {
		return "", fmt.Errorf("decode release: %w", err)
	}
	if doc.TagName == "" {
		return "", fmt.Errorf("empty tag_name")
	}
	return doc.TagName, nil
}

// NormalizeVersion strips a leading "v" and any build metadata for comparison.
func NormalizeVersion(v string) string {
	v = strings.TrimSpace(v)
	v = strings.TrimPrefix(v, "v")
	if i := strings.IndexByte(v, '+'); i >= 0 {
		v = v[:i]
	}
	return v
}

// firstNumber returns the value of the first digit run in s, or 0 when s has
// no digits (previously FieldsFunc(...)[0], which panicked on digit-less
// segments — remote GitHub tags are untrusted input) or when the run
// overflows int (previously silently 0 via the ignored Atoi error).
func firstNumber(s string) int {
	i := strings.IndexFunc(s, func(r rune) bool { return r >= '0' && r <= '9' })
	if i < 0 {
		return 0
	}
	j := i
	for j < len(s) && s[j] >= '0' && s[j] <= '9' {
		j++
	}
	n, err := strconv.Atoi(s[i:j])
	if err != nil {
		return 0
	}
	return n
}

// CompareSemver compares two normalized versions. Returns -1/0/1.
func CompareSemver(a, b string) int {
	pa := strings.SplitN(NormalizeVersion(a), ".", 3)
	pb := strings.SplitN(NormalizeVersion(b), ".", 3)
	for i := 0; i < 3; i++ {
		var na, nb int
		if i < len(pa) {
			na = firstNumber(pa[i])
		}
		if i < len(pb) {
			nb = firstNumber(pb[i])
		}
		if na != nb {
			if na < nb {
				return -1
			}
			return 1
		}
	}
	return 0
}

// BumpType classifies the version delta.
func BumpType(current, target string) string {
	c := CompareSemver(current, target)
	if c == 0 {
		return "NONE"
	}
	pa := strings.SplitN(NormalizeVersion(current), ".", 3)
	pt := strings.SplitN(NormalizeVersion(target), ".", 3)
	getM := func(parts []string, idx int) int {
		if idx < len(parts) {
			return firstNumber(parts[idx])
		}
		return 0
	}
	if getM(pa, 0) != getM(pt, 0) {
		return "MAJOR"
	}
	if getM(pa, 1) != getM(pt, 1) {
		return "MINOR"
	}
	return "PATCH"
}

var sha40 = regexp.MustCompile(`^[0-9a-f]{40}$`)

// Check runs the update check for all components in the manifest.
// When offline is true (or the network fails), results are OFFLINE.
func Check(r *root.Roots, offline bool) (*CheckReport, error) {
	comps, err := LoadManifest(r)
	if err != nil {
		return nil, err
	}
	report := &CheckReport{
		CheckedUTC: time.Now().UTC().Format(time.RFC3339),
		Offline:    offline,
		Results:    []CheckResult{},
	}
	client := &http.Client{Timeout: httpTimeout}
	for _, c := range comps {
		cr := CheckResult{
			ID:     c.Get("id"),
			Pinned: c.Get("version"),
			Status: StatusOffline,
		}
		if offline {
			cr.Detail = "offline mode: upstream not queried"
			report.Results = append(report.Results, cr)
			continue
		}
		tag, err := fetchLatestRelease(client, c.Get("repo"))
		if err != nil {
			cr.Detail = fmt.Sprintf("upstream unreachable: %v", err)
			report.Results = append(report.Results, cr)
			continue
		}
		cr.Latest = NormalizeVersion(tag)
		if CompareSemver(cr.Pinned, tag) == 0 {
			cr.Status = StatusCurrent
			cr.Detail = "pinned version matches upstream latest"
		} else {
			cr.Status = StatusUpdateAvailable
			cr.Detail = fmt.Sprintf("upstream latest %s != pinned %s", tag, cr.Pinned)
		}
		report.Results = append(report.Results, cr)
	}
	return report, nil
}

// Plan renders the candidate plan for one component. Zero side effects.
func Plan(r *root.Roots, id string, offline bool) (*PlanDocument, error) {
	comps, err := LoadManifest(r)
	if err != nil {
		return nil, err
	}
	var c *manifest.Component
	for i := range comps {
		if comps[i].Get("id") == id {
			c = &comps[i]
			break
		}
	}
	if c == nil {
		return nil, fmt.Errorf("component %q not found in manifest", id)
	}
	doc := &PlanDocument{
		ComponentID:     c.Get("id"),
		CurrentVersion:  c.Get("version"),
		CurrentCommit:   c.Get("commit"),
		License:         c.Get("license"),
		Adapter:         c.Get("adapter"),
		AdapterAPI:      c.Get("adapter_api"),
		Offline:         offline,
		ReplayChecklist: adapterChecklist(c.Get("adapter")),
		DependencyNotes: []string{},
		MigrationNotes:  []string{},
		Notes:           []string{},
	}
	if c.Get("status") != "admitted" {
		doc.Notes = append(doc.Notes, fmt.Sprintf("component status is %q (not admitted): plan is informational only", c.Get("status")))
	}
	// Query upstream for target version (unless offline).
	target := ""
	if !offline {
		client := &http.Client{Timeout: httpTimeout}
		tag, err := fetchLatestRelease(client, c.Get("repo"))
		if err != nil {
			doc.Notes = append(doc.Notes, fmt.Sprintf("upstream unreachable (%v): plan uses pinned version only", err))
		} else {
			target = NormalizeVersion(tag)
			doc.TargetVersion = target
			doc.Bump = BumpType(doc.CurrentVersion, target)
			if doc.Bump == "NONE" {
				doc.Notes = append(doc.Notes, "already at upstream latest: no update needed")
			}
		}
	} else {
		doc.Notes = append(doc.Notes, "offline mode: target version unknown")
	}
	// Approval flags per UPDATE-POLICY.md §3.
	if doc.Bump == "MAJOR" {
		doc.RequiresUserApproval = true
		doc.CandidateOnly = true
		doc.ApprovalReasons = append(doc.ApprovalReasons, "MAJOR version bump: candidate only, user approval required")
	}
	lic := strings.ToLower(doc.License)
	if strings.Contains(lic, "agpl") || strings.Contains(lic, "gpl") {
		doc.RequiresUserApproval = true
		doc.ApprovalReasons = append(doc.ApprovalReasons, fmt.Sprintf("copyleft license (%s): license boundary review required before activation", doc.License))
	}
	if im := c.Get("install_mode"); strings.Contains(im, "system package") || strings.Contains(im, "apt") || strings.Contains(im, "pacman") {
		doc.RequiresUserApproval = true
		doc.ApprovalReasons = append(doc.ApprovalReasons, "install_mode requires system package installation")
	}
	if len(doc.ApprovalReasons) == 0 && doc.Bump != "NONE" && doc.Bump != "" {
		doc.RequiresUserApproval = true
		doc.ApprovalReasons = append(doc.ApprovalReasons, "any activation requires explicit user approval (P6 gate: zero activation)")
	}
	return doc, nil
}

func adapterChecklist(adapter string) []string {
	switch adapter {
	case "harness_plugin":
		return []string{
			"rebuild flattened overlay from staged content",
			"verify plugin.yaml schema and tool mapping",
			"verify skill count and SKILL.md frontmatter",
			"confirm no live config writes (dry-run only)",
		}
	case "skills_pipeline":
		return []string{
			"verify skills-lock.json consistency",
			"verify install/restore pipeline idempotency",
			"confirm isolated component dir (no global npm)",
		}
	case "mcp_stdio_process":
		return []string{
			"verify uv environment and dependency lock",
			"MCP stdio smoke (list_tools roundtrip)",
			"confirm FASTMCP_SHOW_SERVER_BANNER=0 (no PyPI banner hang)",
		}
	default:
		return []string{"not-admitted: no adapter replay required"}
	}
}

// ---------------------------------------------------------------------------
// Paths
// ---------------------------------------------------------------------------

// StagingRoot returns the staging directory for a root.
func StagingRoot(r *root.Roots) string {
	return filepath.Join(r.Sys, "var", "integrations", "staging")
}

// ReleasesRoot returns the releases directory for a root.
func ReleasesRoot(r *root.Roots) string {
	return filepath.Join(r.Sys, "var", "integrations", "releases")
}

// StateRoot returns the state directory for a root.
func StateRoot(r *root.Roots) string {
	return filepath.Join(r.Sys, "var", "integrations", "state")
}

// CurrentPath returns the current pointer path for a root.
func CurrentPath(r *root.Roots) string {
	return filepath.Join(r.Sys, "var", "integrations", "current")
}

// HistoryPath returns the update history file path.
func HistoryPath(r *root.Roots) string {
	return filepath.Join(StateRoot(r), "update-history.json")
}

// ApprovalPath returns the approval marker path for a component.
func ApprovalPath(r *root.Roots, id string) string {
	return filepath.Join(r.Sys, "var", "integrations", "approvals", id+".json")
}

// ---------------------------------------------------------------------------
// Generation lock I/O
// ---------------------------------------------------------------------------

// WriteGenerationLock writes generation.lock.json into a staging dir.
func WriteGenerationLock(dir string, gl *GenerationLock) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(gl, "", "  ")
	if err != nil {
		return err
	}
	// atomicio: unique temp name + fsync (3A D-15; the old fixed-name temp
	// collided under concurrent writers and left recoverable garbage).
	return atomicio.Write(filepath.Join(dir, "generation.lock.json"), append(raw, '\n'), atomicio.Options{Mode: 0o644})
}

// ReadGenerationLock reads generation.lock.json from a dir.
func ReadGenerationLock(dir string) (*GenerationLock, error) {
	raw, err := os.ReadFile(filepath.Join(dir, "generation.lock.json"))
	if err != nil {
		return nil, err
	}
	var gl GenerationLock
	if err := json.Unmarshal(raw, &gl); err != nil {
		return nil, fmt.Errorf("parse generation.lock.json: %w", err)
	}
	return &gl, nil
}

// ListGenerations returns sorted generation dir names under staging.
func ListGenerations(r *root.Roots) ([]string, error) {
	entries, err := os.ReadDir(StagingRoot(r))
	if err != nil {
		if os.IsNotExist(err) {
			return []string{}, nil
		}
		return nil, err
	}
	var out []string
	for _, e := range entries {
		if e.IsDir() {
			out = append(out, e.Name())
		}
	}
	sort.Strings(out)
	if out == nil {
		out = []string{}
	}
	return out, nil
}

// ---------------------------------------------------------------------------
// History I/O
// ---------------------------------------------------------------------------

// AppendHistory appends an entry to the update history file.
//
// A non-empty file that fails to parse is reported as corrupt: the entry is
// NOT appended and the file is NOT rewritten. Silently resetting the log on
// parse errors would destroy the audit trail that Rollback relies on to find
// the current/previous generations. An empty (or whitespace-only) file is a
// legitimate empty history.
func AppendHistory(r *root.Roots, entry HistoryEntry) error {
	path := HistoryPath(r)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	var entries []HistoryEntry
	raw, err := os.ReadFile(path)
	switch {
	case err == nil:
		if len(bytes.TrimSpace(raw)) > 0 {
			if err := json.Unmarshal(raw, &entries); err != nil {
				return fmt.Errorf("update history %s is corrupt: %w (refusing to overwrite; repair manually)", path, err)
			}
		}
	case os.IsNotExist(err):
		// starting fresh
	default:
		return fmt.Errorf("read update history: %w", err)
	}
	if entries == nil {
		entries = []HistoryEntry{}
	}
	entries = append(entries, entry)
	raw, err = json.MarshalIndent(entries, "", "  ")
	if err != nil {
		return err
	}
	return atomicio.Write(path, append(raw, '\n'), atomicio.Options{Mode: 0o600})
}

// ReadHistory reads the update history.
func ReadHistory(r *root.Roots) ([]HistoryEntry, error) {
	raw, err := os.ReadFile(HistoryPath(r))
	if err != nil {
		if os.IsNotExist(err) {
			return []HistoryEntry{}, nil
		}
		return nil, err
	}
	var entries []HistoryEntry
	if err := json.Unmarshal(raw, &entries); err != nil {
		return nil, fmt.Errorf("parse history: %w", err)
	}
	if entries == nil {
		entries = []HistoryEntry{}
	}
	return entries, nil
}

// ---------------------------------------------------------------------------
// Approval marker
// ---------------------------------------------------------------------------

// ApprovalMarker is the user-placed approval file.
type ApprovalMarker struct {
	ComponentID string `json:"component_id"`
	ApprovedUTC string `json:"approved_utc"`
	Approver    string `json:"approver"`
	Scope       string `json:"scope"` // activate|stage-only
	Signature   string `json:"signature,omitempty"`
}

// HasApproval checks whether a valid approval marker exists for a component.
func HasApproval(r *root.Roots, id string) (bool, *ApprovalMarker) {
	raw, err := os.ReadFile(ApprovalPath(r, id))
	if err != nil {
		return false, nil
	}
	var m ApprovalMarker
	if err := json.Unmarshal(raw, &m); err != nil {
		return false, nil
	}
	if m.ComponentID != id || m.Scope == "" {
		return false, nil
	}
	return true, &m
}
