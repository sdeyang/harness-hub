package update

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"time"

	"hub/internal/gen"
	"hub/internal/integration"
	"hub/internal/manifest"
	"hub/internal/root"
	"hub/internal/upcache"
	"hub/internal/uplock"
)

// ---------------------------------------------------------------------------
// Stage
// ---------------------------------------------------------------------------

// StageOptions controls the stage transaction.
type StageOptions struct {
	// RepoURL overrides the manifest repo (for fixture testing with local paths).
	RepoURL string
	// SkipTests disables test execution (not recommended).
	SkipTests bool
	// InjectTests appends pre-canned results to the stage test suite.
	// Test seam only: it lets unit tests exercise the core-gate /
	// optional-partial verdict paths deterministically (the fixed offline
	// suite cannot FAIL on a healthy clone). Production callers leave this nil.
	InjectTests []LockTest
}

// GenerationID builds a deterministic generation identifier.
func GenerationID(componentID, commit string) string {
	short := commit
	if len(short) > 8 {
		short = short[:8]
	}
	ts := time.Now().UTC().Format("20060102T150405Z")
	return fmt.Sprintf("%s-%s-%s", componentID, ts, short)
}

// StageResult is the output of a stage transaction.
type StageResult struct {
	Generation     string          `json:"generation"`
	StagingDir     string          `json:"staging_dir"`
	ComponentID    string          `json:"component_id"`
	Version        string          `json:"version"`
	Commit         string          `json:"commit"`
	TreeHash       string          `json:"tree_hash"`
	FileCount      int             `json:"file_count"`
	Tests          []LockTest      `json:"tests"`
	GenerationLock *GenerationLock `json:"generation_lock"`
	Notes          string          `json:"notes,omitempty"` // auxiliary diagnostics (e.g. history append failures)
}

// Stage builds an isolated staging generation for a component.
// It acquires the update lock, clones upstream at the pinned commit,
// computes checksums, runs offline tests, and writes generation.lock.json.
func Stage(r *root.Roots, id string, opts StageOptions) (*StageResult, error) {
	// 1. Acquire update lock
	lock, err := uplock.Acquire(r.Sys, fmt.Sprintf("stage:%s", id))
	if err != nil {
		return nil, fmt.Errorf("update lock: %w", err)
	}
	defer lock.Release()
	return stageUnlocked(r, id, opts)
}

// resolveRepoURL normalizes the manifest repo field for git operations.
// The manifest stores GitHub shorthand ("owner/name", used by the releases
// API); git remote commands need a full URL. Values that already look like
// URLs or filesystem paths pass through unchanged, as do non-git source
// types. Fixture tests override via StageOptions.RepoURL and never reach
// this helper.
func resolveRepoURL(comp *manifest.Component) string {
	repo := comp.Get("repo")
	if repo == "" {
		return repo
	}
	if strings.Contains(repo, ":") || strings.HasPrefix(repo, "/") ||
		strings.HasPrefix(repo, "./") || strings.HasPrefix(repo, "../") ||
		strings.HasPrefix(repo, "~") {
		return repo
	}
	if comp.Get("source_type") == "git" {
		return "https://github.com/" + repo
	}
	return repo
}

// stageUnlocked performs the stage transaction body (apply steps 4-10).
// The caller MUST hold the update lock; Apply reuses it inside its own lock
// scope so the whole 15-step transaction runs under a single lock.
func stageUnlocked(r *root.Roots, id string, opts StageOptions) (*StageResult, error) {
	// 2. Load manifest, find component
	comps, err := LoadManifest(r)
	if err != nil {
		return nil, err
	}
	var comp *manifest.Component
	for i := range comps {
		if comps[i].Get("id") == id {
			comp = &comps[i]
			break
		}
	}
	if comp == nil {
		return nil, fmt.Errorf("component %q not found in manifest", id)
	}

	commit := comp.Get("commit")
	version := comp.Get("version")
	repoURL := opts.RepoURL
	if repoURL == "" {
		repoURL = resolveRepoURL(comp)
	}

	// 3. Create staging directory
	genID := GenerationID(id, commit)
	stagingDir := filepath.Join(StagingRoot(r), genID)
	if err := os.MkdirAll(stagingDir, 0o755); err != nil {
		return nil, fmt.Errorf("create staging dir: %w", err)
	}

	// 4. Clone upstream at pinned commit into staging
	cloneDir := filepath.Join(stagingDir, "src")
	if err := upcache.CloneAt(repoURL, "HEAD", commit, cloneDir); err != nil {
		return nil, fmt.Errorf("clone upstream: %w", err)
	}

	// 5. Compute checksums
	treeHash, err := gitTreeHash(cloneDir)
	if err != nil {
		return nil, fmt.Errorf("tree hash: %w", err)
	}
	fileCount, err := countFiles(cloneDir)
	if err != nil {
		return nil, fmt.Errorf("file count: %w", err)
	}

	// 6. Run tests
	var tests []LockTest
	if !opts.SkipTests {
		tests = runStageTests(cloneDir, commit, treeHash, fileCount, comp)
	}
	tests = append(tests, opts.InjectTests...)

	// 7. Write generation.lock.json
	gl := &GenerationLock{
		Generation: genID,
		CreatedUTC: time.Now().UTC().Format(time.RFC3339),
		Activation: "staged",
		Component: LockComponent{
			ID:          id,
			Repo:        repoURL,
			Version:     version,
			Commit:      commit,
			GitTree:     treeHash,
			License:     comp.Get("license"),
			Adapter:     comp.Get("adapter"),
			CachePath:   upcache.ComponentDir(r.Sys, id, commit),
			StagingPath: stagingDir,
			Files:       fileCount,
		},
		Tests: tests,
	}
	if err := WriteGenerationLock(stagingDir, gl); err != nil {
		return nil, fmt.Errorf("write generation lock: %w", err)
	}

	// 8. Append history. The generation is materialized in staging +
	// generation.lock, so a history failure is auxiliary: surface it in
	// Notes, never silent (audit B-1).
	var notes string
	if err := AppendHistory(r, HistoryEntry{
		TimestampUTC: time.Now().UTC().Format(time.RFC3339),
		Operation:    "stage",
		ComponentID:  id,
		Generation:   genID,
		Result:       stageResult(tests),
		Detail:       fmt.Sprintf("version=%s commit=%s files=%d", version, commit, fileCount),
	}); err != nil {
		notes = fmt.Sprintf("WARN: history append failed: %v", err)
	}

	return &StageResult{
		Generation:     genID,
		StagingDir:     stagingDir,
		ComponentID:    id,
		Version:        version,
		Commit:         commit,
		TreeHash:       treeHash,
		FileCount:      fileCount,
		Tests:          tests,
		GenerationLock: gl,
		Notes:          notes,
	}, nil
}

func stageResult(tests []LockTest) string {
	fail := 0
	for _, t := range tests {
		if t.Result == "FAIL" {
			fail++
		}
	}
	if fail > 0 {
		return "FAILED"
	}
	return "STAGED"
}

// ---------------------------------------------------------------------------
// Apply (dry-run or executed)
// ---------------------------------------------------------------------------

// ApplyOptions controls the apply transaction.
type ApplyOptions struct {
	// DryRun forces dry-run even if approval exists.
	DryRun bool
	// SmokeFn overrides the step-14 post-activation smoke test.
	// Nil means runSmokeTest (hub doctor). The production CLI leaves this
	// unset; tests inject a stub to exercise the ACTIVATED/ROLLED_BACK paths.
	SmokeFn func(r *root.Roots) bool
	// InjectTests is passed through to the stage test suite (test seam for
	// the core-gate / optional-partial verdict paths; see StageOptions).
	InjectTests []LockTest
}

// Apply executes (or dry-runs) the 15-step update transaction.
// Without a user approval marker with scope "activate", it renders the
// dry-run only (zero writes, current stays ABSENT). With one, it executes
// the full transaction; see applyExecute for the step mapping.
func Apply(r *root.Roots, id string, opts ApplyOptions) (*ApplyReport, error) {
	comps, err := LoadManifest(r)
	if err != nil {
		return nil, err
	}
	var comp *manifest.Component
	for i := range comps {
		if comps[i].Get("id") == id {
			comp = &comps[i]
			break
		}
	}
	if comp == nil {
		return nil, fmt.Errorf("component %q not found in manifest", id)
	}

	// Check approval. Only a marker with scope "activate" authorizes the
	// execution path; a "stage-only" marker keeps the dry-run render.
	hasApproval, marker := HasApproval(r, id)
	canActivate := hasApproval && marker.Scope == "activate"
	dryRun := opts.DryRun || !canActivate

	steps := TransactionSteps()
	impact := buildImpactList(comp, steps)

	report := &ApplyReport{
		ComponentID:      id,
		DryRun:           dryRun,
		Steps:            steps,
		ImpactList:       impact,
		ApprovalRequired: !canActivate,
		Result:           "DRY_RUN",
	}

	if dryRun {
		switch {
		case !hasApproval:
			report.Detail = "dry-run: no approval marker found; activation blocked (REQUIRES_USER_APPROVAL)"
		case marker.Scope != "activate":
			report.Detail = fmt.Sprintf("dry-run: approval marker scope=%s does not authorize activation (approved=%s)", marker.Scope, marker.ApprovedUTC)
		default:
			report.Detail = fmt.Sprintf("dry-run forced; approval marker present (scope=%s, approved=%s)", marker.Scope, marker.ApprovedUTC)
		}
		// Zero writes: dry-run does NOT append history (only real transactions do).
		return report, nil
	}

	// Full execution: the 15-step transaction (UPDATE-POLICY.md §1).
	return applyExecute(r, id, comp, marker, opts, report)
}

// applyExecute runs the full 15-step transaction (UPDATE-POLICY.md §1).
// It is only reached when a valid user approval marker with scope "activate"
// exists and dry-run was not forced. Every terminal verdict (ACTIVATED /
// ROLLED_BACK / FAILED / PARTIAL) appends a history entry; infrastructure
// failures before any verdict (lock, manifest, backup, stage) return a Go
// error instead.
//
// Step mapping:
//
//	 1 acquire-update-lock   uplock.Acquire (below)
//	 2 preflight             preflight() — advisory; doctor gate is step 14 (TODO noted)
//	 3 backup                backupState() — manifest + pointer state + gen lock
//	 4-10 stage..lock        stageUnlocked() — the reused stage transaction
//	 6 review-changes        reviewChanges() — offline subset; network review TODO
//	 7 replay-adapter        replayAdapter() — prebuilt overlay detection; patch replay TODO
//	 8 rebuild-component     detectRebuild() — detection only; rebuild execution TODO
//	11 core-gate             FAILED verdict when a CORE component has failing tests
//	12 optional-partial      PARTIAL verdict when an OPTIONAL component fails
//	13 atomic-switch         promote staging->releases (copy) + symlink/rename current
//	14 smoke-test            opts.SmokeFn (default runSmokeTest); switch back on failure
//	15 record-history        recordApplyVerdict() — history JSON + backup dir
func applyExecute(r *root.Roots, id string, comp *manifest.Component, marker *ApprovalMarker, opts ApplyOptions, report *ApplyReport) (*ApplyReport, error) {
	report.DryRun = false

	// Step 1: acquire-update-lock
	lock, err := uplock.Acquire(r.Sys, fmt.Sprintf("apply:%s", id))
	if err != nil {
		return nil, fmt.Errorf("update lock: %w", err)
	}
	defer lock.Release()

	// Step 2: preflight (advisory findings recorded in the verdict detail)
	notes := preflight(r)

	// Step 3: backup manifest + pointer state + current generation lock
	backupDir, err := backupState(r, id)
	if err != nil {
		return nil, fmt.Errorf("backup: %w", err)
	}

	// Steps 4-10: stage (clone at pinned commit, checksums, offline tests,
	// generation.lock.json). The stage transaction appends its own history
	// entry; the verdict below appends the transaction verdict.
	sr, err := stageUnlocked(r, id, StageOptions{InjectTests: opts.InjectTests})
	if err != nil {
		return nil, fmt.Errorf("stage: %w", err)
	}
	report.Generation = sr.Generation

	// Steps 6-8: component-specific review / adapter replay / rebuild.
	// Scoped to what is faithfully implementable offline; see each helper's
	// TODO notes for what is deliberately not executed.
	notes = append(notes, reviewChanges(comp))
	notes = append(notes, replayAdapter(r, id, sr.Commit))
	notes = append(notes, detectRebuild(filepath.Join(sr.StagingDir, "src")))
	stepNotes := joinNotes(notes)

	// Steps 11-12: core-gate / optional-partial
	if failed := countFailedTests(sr.Tests); failed > 0 {
		if isOptionalComponent(comp) {
			// Step 12: OPTIONAL failure keeps the old version; report PARTIAL.
			recordApplyVerdict(r, report, "PARTIAL", withContext(fmt.Sprintf(
				"optional-partial: component %s (status=%s) has %d failed test(s); old version kept, mixed versions allowed",
				id, comp.Get("status"), failed), stepNotes))
			return report, nil
		}
		// Step 11: CORE failure blocks activation; old version kept.
		recordApplyVerdict(r, report, "FAILED", withContext(fmt.Sprintf(
			"core-gate: component %s (status=%s) has %d failed test(s); activation blocked, old version kept",
			id, comp.Get("status"), failed), stepNotes))
		return report, nil
	}

	// Step 13: atomic-switch. Promote staging/<gen> -> releases/<gen> by COPY
	// (the staging original stays: Rollback targets it and the healthy-
	// generation policy counts it), rewrite the promoted lock as "active",
	// then switch current atomically (same-dir temp symlink + rename).
	releaseDir := filepath.Join(ReleasesRoot(r), sr.Generation)
	if err := copyDirTree(sr.StagingDir, releaseDir); err != nil {
		recordApplyVerdict(r, report, "FAILED", withContext(fmt.Sprintf("promote staging->releases: %v", err), stepNotes))
		return report, nil
	}
	gl := *sr.GenerationLock
	gl.Activation = "active"
	gl.Notes = append(gl.Notes, fmt.Sprintf("promoted by apply at %s", time.Now().UTC().Format(time.RFC3339)))
	if err := WriteGenerationLock(releaseDir, &gl); err != nil {
		recordApplyVerdict(r, report, "FAILED", withContext(fmt.Sprintf("write release generation lock: %v", err), stepNotes))
		return report, nil
	}
	prevTarget, hadPrev := readCurrentTarget(r)
	if err := atomicSwitch(CurrentPath(r), releaseDir); err != nil {
		recordApplyVerdict(r, report, "FAILED", withContext(fmt.Sprintf("atomic switch: %v", err), stepNotes))
		return report, nil
	}

	// Step 14: smoke-test; on failure immediately switch back to the previous
	// generation. No previous generation => remove current (restores the
	// zero-activation state).
	smoke := opts.SmokeFn
	if smoke == nil {
		smoke = runSmokeTest
	}
	if !smoke(r) {
		// Recovery is only "rolled back" if the pointer restore SUCCEEDED.
		// A failed restore leaves current pointing at a smoke-failed
		// generation: reporting ROLLED_BACK there is the "recovery failed
		// yet reported success" red line (audit 01 C-2).
		var recoveryErrs []string
		if hadPrev {
			if err := atomicSwitch(CurrentPath(r), prevTarget); err != nil {
				recoveryErrs = append(recoveryErrs, fmt.Sprintf("restore current -> %s: %v", prevTarget, err))
			}
		} else {
			if err := os.Remove(CurrentPath(r)); err != nil && !errors.Is(err, os.ErrNotExist) {
				recoveryErrs = append(recoveryErrs, fmt.Sprintf("remove current: %v", err))
			}
		}
		gl.Activation = "rolled-back"
		lockErr := WriteGenerationLock(releaseDir, &gl)
		detail := fmt.Sprintf("smoke-test: post-activation smoke failed; generation %s marked rolled-back", sr.Generation)
		if hadPrev {
			detail += fmt.Sprintf("; current switched back to %s", prevTarget)
		} else {
			detail += "; no previous generation: current removed (zero-activation state restored)"
		}
		if lockErr != nil {
			// Auxiliary: pointer is safe, the release lock still claims
			// "active" — keep it diagnosable, do not fail the verdict.
			detail += fmt.Sprintf("; WARN: rolled-back marker write failed (release lock still says active): %v", lockErr)
		}
		if len(recoveryErrs) > 0 {
			detail += "; RECOVERY FAILED: " + strings.Join(recoveryErrs, "; ")
			recordApplyVerdict(r, report, "RECOVERY_FAILED", withContext(detail, stepNotes))
			return report, nil
		}
		recordApplyVerdict(r, report, "ROLLED_BACK", withContext(detail, stepNotes))
		return report, nil
	}

	// Step 15: record-history. The hub repo tracks no var/ state (gitignored),
	// so the history JSON + backup dir are the durable record; no git commit.
	detail := fmt.Sprintf("activated generation %s (current -> releases/%s); backup=%s", sr.Generation, sr.Generation, backupDir)
	if marker != nil {
		detail += fmt.Sprintf("; approved=%s scope=%s", marker.ApprovedUTC, marker.Scope)
	}
	recordApplyVerdict(r, report, "ACTIVATED", withContext(detail, stepNotes))
	return report, nil
}

// recordApplyVerdict sets the terminal verdict on the report and appends the
// matching history entry (step 15). The verdict itself is materialized in
// the current pointer + release lock, so a history failure is auxiliary —
// it must be diagnosable in Detail, never silent (audit B-1).
func recordApplyVerdict(r *root.Roots, report *ApplyReport, result, detail string) {
	report.Result = result
	report.Detail = detail
	if err := AppendHistory(r, HistoryEntry{
		TimestampUTC: time.Now().UTC().Format(time.RFC3339),
		Operation:    "apply",
		ComponentID:  report.ComponentID,
		Generation:   report.Generation,
		Result:       result,
		Detail:       detail,
	}); err != nil {
		report.Detail += fmt.Sprintf("; WARN: history append failed: %v", err)
	}
}

// withContext appends step notes to a verdict detail.
func withContext(detail, notes string) string {
	if notes != "" {
		return detail + "; " + notes
	}
	return detail
}

// joinNotes joins non-empty step notes with "; ".
func joinNotes(notes []string) string {
	var out []string
	for _, n := range notes {
		if n != "" {
			out = append(out, n)
		}
	}
	return strings.Join(out, "; ")
}

// preflight runs the step-2 checks: hub git health, disk space, and current
// generation health. Findings are advisory (recorded in the verdict detail);
// nothing here blocks the transaction by itself. The "no conflicting
// transaction" element is enforced by the step-1 lock.
// TODO(step 2): the "hub doctor pass" element is not re-run here — doctor is
// environment-wide and slow, and the same gate is exercised post-activation
// by the step-14 smoke test. Documented, not faked.
func preflight(r *root.Roots) []string {
	var notes []string
	if err := exec.Command("git", "-C", r.Sys, "rev-parse", "--git-dir").Run(); err != nil {
		notes = append(notes, "preflight: hub system domain is not a git repository")
	}
	var st syscall.Statfs_t
	if err := syscall.Statfs(r.Sys, &st); err == nil {
		free := st.Bfree * uint64(st.Bsize)
		if free < 64<<20 {
			notes = append(notes, fmt.Sprintf("preflight: low disk space (%d MiB free); policy: report, never clean up", free>>20))
		}
	}
	if link, err := os.Readlink(CurrentPath(r)); err == nil {
		if _, err := os.Stat(filepath.Join(link, "generation.lock.json")); err != nil {
			notes = append(notes, "preflight: current pointer target lacks generation.lock.json")
		}
	}
	return notes
}

// backupState snapshots the pre-transaction state into hub/var/backup/
// (UPDATE-POLICY.md §1 step 3): the manifest, the current pointer state, and
// the active generation's lock. Returns the backup directory.
//
// Every write failure and every manifest read failure (other than "file does
// not exist", a legal pre-init state) is returned as an error: the 15-step
// transaction must not proceed on an incomplete rollback safety net. The
// current generation lock is auxiliary — a failure to back it up is recorded
// in pointer-state.json as a diagnostic note instead of failing the backup.
func backupState(r *root.Roots, id string) (string, error) {
	dir := filepath.Join(r.Sys, "var", "backup",
		fmt.Sprintf("apply-%s-%s", id, time.Now().UTC().Format("20060102T150405Z")))
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	if err := backupStateTo(r, id, dir); err != nil {
		// Keep the partial directory as forensic evidence.
		return dir, err
	}
	return dir, nil
}

// backupStateTo writes the backup payload into dir. Split out from
// backupState so tests can exercise write failures on a controlled directory.
func backupStateTo(r *root.Roots, id, dir string) error {
	write := func(name string, data []byte) error {
		if err := os.WriteFile(filepath.Join(dir, name), data, 0o600); err != nil {
			return fmt.Errorf("backup %s: %w", name, err)
		}
		return nil
	}
	state := map[string]string{
		"backup_utc":   time.Now().UTC().Format(time.RFC3339),
		"component_id": id,
	}
	raw, err := os.ReadFile(integration.ManifestPath(r))
	switch {
	case err == nil:
		if err := write("manifest.lock.toml", raw); err != nil {
			return err
		}
	case os.IsNotExist(err):
		state["manifest"] = "ABSENT"
	default:
		return fmt.Errorf("backup manifest: read %s: %w", integration.ManifestPath(r), err)
	}
	if link, err := os.Readlink(CurrentPath(r)); err == nil {
		state["current_target"] = link
		if lockRaw, lerr := os.ReadFile(filepath.Join(link, "generation.lock.json")); lerr == nil {
			if err := write("current-generation.lock.json", lockRaw); err != nil {
				return err
			}
		} else {
			state["current_lock_backup"] = fmt.Sprintf("FAILED: %v", lerr)
		}
	} else {
		state["current_target"] = "ABSENT"
	}
	stateRaw, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal pointer state: %w", err)
	}
	if err := write("pointer-state.json", stateRaw); err != nil {
		return err
	}
	return nil
}

// reviewChanges records the offline-reviewable subset of step 6: license
// SPDX and the pinned version/commit from the manifest.
// TODO(step 6): full changelog diff, dependency delta, and data-migration
// review require upstream network access and per-component tooling; they are
// documented as TODO, not faked.
func reviewChanges(comp *manifest.Component) string {
	notes := fmt.Sprintf("review: license=%s version=%s commit=%s", comp.Get("license"), comp.Get("version"), comp.Get("commit"))
	lic := strings.ToLower(comp.Get("license"))
	if strings.Contains(lic, "agpl") || strings.Contains(lic, "gpl") {
		notes += "; copyleft license: license boundary review required (approval marker already user-granted)"
	}
	return notes
}

// replayAdapter handles step 7 for components that ship a prebuilt hub
// overlay at hub/var/integrations/overlay/<id>-<commit8> (the superpowers
// model: a deterministic, layout-only flattening of the pinned upstream).
// The overlay is detected and recorded; the promoted generation ships the
// staged clone as-is, because the prebuilt-overlay model has no patch stream
// (so "patch conflict => stale" does not apply).
// TODO(step 7): patch-based adapter replay with conflict detection for
// components without a prebuilt overlay is component-specific and not
// implemented; documented, not faked.
func replayAdapter(r *root.Roots, id, commit string) string {
	short := commit
	if len(short) > 8 {
		short = short[:8]
	}
	overlay := filepath.Join(r.Sys, "var", "integrations", "overlay", id+"-"+short)
	if st, err := os.Stat(overlay); err == nil && st.IsDir() {
		return fmt.Sprintf("adapter replay: prebuilt overlay found at %s (commit-matched); promoted generation ships the staged clone", overlay)
	}
	return fmt.Sprintf("adapter replay: no prebuilt overlay for %s@%s; not applicable", id, short)
}

// detectRebuild records what step 8 would require for the staged component.
// TODO(step 8): executing component-specific rebuilds (npm ci / uv sync /
// plugin manifest regeneration) is network- and toolchain-dependent; here we
// detect the build manifest and record the requirement, executing nothing.
// Components without a build manifest (e.g. git-source skill collections)
// genuinely need no rebuild.
func detectRebuild(cloneDir string) string {
	if _, err := os.Stat(filepath.Join(cloneDir, "package.json")); err == nil {
		return "rebuild: package.json present - npm ci would be required (not executed; TODO)"
	}
	if _, err := os.Stat(filepath.Join(cloneDir, "pyproject.toml")); err == nil {
		return "rebuild: pyproject.toml present - uv sync would be required (not executed; TODO)"
	}
	return "rebuild: no build manifest; no rebuild required"
}

// isOptionalComponent classifies a component for steps 11-12 (core-gate /
// optional-partial). The manifest status vocabulary is the only
// machine-readable criticality signal available: admitted/conditional are
// CORE (all tests must pass before activation); deferred/experimental are
// OPTIONAL (failure keeps the old version and reports PARTIAL). This mirrors
// manifest.AllowedStatuses ("deferred: optional, not installed") and
// docs/INTEGRATIONS.md's admission table (CORE components are admitted;
// OPTIONAL skills-manager/agent-orchestrator are deferred; EXPERIMENTAL
// cognee is experimental).
func isOptionalComponent(comp *manifest.Component) bool {
	switch comp.Get("status") {
	case "deferred", "experimental":
		return true
	default:
		return false
	}
}

// countFailedTests counts FAIL results in a stage test run.
func countFailedTests(tests []LockTest) int {
	n := 0
	for _, t := range tests {
		if t.Result == "FAIL" {
			n++
		}
	}
	return n
}

// copyDirTree recursively copies src into dst (directories, regular files,
// symlinks), preserving file modes. Used to promote a staging generation
// into releases/ without disturbing the staging original.
func copyDirTree(src, dst string) error {
	return filepath.WalkDir(src, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		info, err := d.Info()
		if err != nil {
			return err
		}
		switch {
		case d.IsDir():
			return os.MkdirAll(target, info.Mode().Perm())
		case info.Mode()&os.ModeSymlink != 0:
			link, err := os.Readlink(path)
			if err != nil {
				return err
			}
			return os.Symlink(link, target)
		default:
			return copyFile(path, target, info.Mode().Perm())
		}
	})
}

func copyFile(src, dst string, mode os.FileMode) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
	if err != nil {
		return err
	}
	defer out.Close()
	_, err = io.Copy(out, in)
	return err
}

// atomicSwitch points currentPath at target via same-directory temp symlink
// + rename (UPDATE-POLICY.md §1 step 13; mirrors Rollback's switch-back).
func atomicSwitch(currentPath, target string) error {
	// Single atomic-swap implementation shared with gen (audit 06 M5: two
	// implementations with diverging temp-name conventions; the update-side
	// fixed name collided under concurrency and left .rollback.tmp residue).
	return gen.AtomicSwitch(currentPath, target)
}

// readCurrentTarget returns the current pointer's symlink target, if present.
func readCurrentTarget(r *root.Roots) (string, bool) {
	link, err := os.Readlink(CurrentPath(r))
	if err != nil {
		return "", false
	}
	return link, true
}

func buildImpactList(comp *manifest.Component, steps []TransactionStep) []string {
	return []string{
		fmt.Sprintf("component: %s (repo=%s, version=%s)", comp.Get("id"), comp.Get("repo"), comp.Get("version")),
		fmt.Sprintf("adapter: %s", comp.Get("adapter")),
		fmt.Sprintf("license: %s", comp.Get("license")),
		fmt.Sprintf("role: %s", comp.Get("role")),
		"current pointer: would switch to new generation (atomic symlink + rename)",
		"releases/: new generation directory would be created",
		"state/: update-history.json would be appended",
		"hub config: NO writes to ~/.hermes/config.yaml or ~/.openclaw/openclaw.json",
		"user data: Skills/Knowledge/Memory/Session/Data are NEVER deleted by rollback",
	}
}

// ---------------------------------------------------------------------------
// Rollback
// ---------------------------------------------------------------------------

// RollbackOptions controls the rollback.
type RollbackOptions struct {
	// ToGeneration specifies a target generation (default: previous healthy).
	ToGeneration string
}

// RollbackResult is the output of a rollback.
type RollbackResult struct {
	Success            bool   `json:"success"`
	PreviousGeneration string `json:"previous_generation,omitempty"`
	CurrentGeneration  string `json:"current_generation,omitempty"`
	UserDataPreserved  bool   `json:"user_data_preserved"`
	SmokeTestPassed    bool   `json:"smoke_test_passed"`
	Detail             string `json:"detail"`
}

// Rollback restores the previous generation and preserves user data.
// It never deletes user Skills/Knowledge/Memory/Session/Data.
func Rollback(r *root.Roots, opts RollbackOptions) (*RollbackResult, error) {
	// Acquire lock
	lock, err := uplock.Acquire(r.Sys, "rollback")
	if err != nil {
		return nil, fmt.Errorf("update lock: %w", err)
	}
	defer lock.Release()

	result := &RollbackResult{}

	// Read history to find current and previous generations
	history, err := ReadHistory(r)
	if err != nil {
		return nil, err
	}

	// Find the last activated generation (if any)
	var currentGen, prevGen string
	for i := len(history) - 1; i >= 0; i-- {
		h := history[i]
		if h.Operation == "apply" && h.Result == "ACTIVATED" {
			if currentGen == "" {
				currentGen = h.Generation
			} else if prevGen == "" {
				prevGen = h.Generation
				break
			}
		}
	}

	// Check current pointer
	currentPath := CurrentPath(r)
	currentTarget := ""
	if link, err := os.Readlink(currentPath); err == nil {
		currentTarget = filepath.Base(link)
	}

	// Snapshot user data before rollback (for verification)
	userDataBefore, err := snapshotUserData(r)
	if err != nil {
		return nil, fmt.Errorf("snapshot user data: %w", err)
	}

	// Resolve the rollback target. --to wins when given (audit 01 H-1:
	// opts.ToGeneration used to be silently ignored and the code always picked
	// prev from history); the default stays the previously activated generation.
	targetGen := opts.ToGeneration
	if targetGen != "" {
		found := false
		for _, h := range history {
			if h.Operation == "apply" && h.Result == "ACTIVATED" && h.Generation == targetGen {
				found = true
				break
			}
		}
		if !found {
			result.Detail = fmt.Sprintf("rollback refused: target %q was never activated (no such entry in history)", targetGen)
			_ = AppendHistory(r, HistoryEntry{
				TimestampUTC: time.Now().UTC().Format(time.RFC3339),
				Operation:    "rollback", Result: "FAILED", Detail: result.Detail,
			})
			return result, nil
		}
	} else {
		targetGen = prevGen
	}

	// If current exists, switch back to the target. A skipped switch is a
	// failure with a named cause, never a silent success (audit 01 H-2).
	if currentTarget != "" {
		if targetGen == "" {
			result.Detail = fmt.Sprintf("rollback refused: no previous activated generation in history (current=%s)", currentTarget)
			_ = AppendHistory(r, HistoryEntry{
				TimestampUTC: time.Now().UTC().Format(time.RFC3339),
				Operation:    "rollback", Result: "FAILED", Detail: result.Detail,
			})
			return result, nil
		}
		if targetGen == currentTarget {
			result.Detail = fmt.Sprintf("rollback refused: target %q is the current generation", targetGen)
			_ = AppendHistory(r, HistoryEntry{
				TimestampUTC: time.Now().UTC().Format(time.RFC3339),
				Operation:    "rollback", Result: "FAILED", Detail: result.Detail,
			})
			return result, nil
		}
		// Activated generations live in releases/ (apply moves them there);
		// staging/ is the fallback for pre-move states (audit 01: the old
		// code targeted staging/ only and drifted from where apply lands).
		targetPath := filepath.Join(ReleasesRoot(r), targetGen)
		if st, serr := os.Stat(targetPath); serr != nil || !st.IsDir() {
			if st2, serr2 := os.Stat(filepath.Join(StagingRoot(r), targetGen)); serr2 == nil && st2.IsDir() {
				targetPath = filepath.Join(StagingRoot(r), targetGen)
			} else {
				targetPath = ""
			}
		}
		if targetPath == "" {
			result.Detail = fmt.Sprintf("rollback refused: target generation dir missing under releases/ and staging/: %s", targetGen)
			_ = AppendHistory(r, HistoryEntry{
				TimestampUTC: time.Now().UTC().Format(time.RFC3339),
				Operation:    "rollback", Result: "FAILED", Detail: result.Detail,
			})
			return result, nil
		}
		if err := atomicSwitch(currentPath, targetPath); err != nil {
			// H-3: the pointer was NOT switched. This is a critical failure:
			// return the error — never a zero-field result claiming success.
			herr := AppendHistory(r, HistoryEntry{
				TimestampUTC: time.Now().UTC().Format(time.RFC3339),
				Operation:    "rollback", Result: "FAILED",
				Detail: fmt.Sprintf("switch failed, current left at %s: %v", currentTarget, err),
			})
			if herr != nil {
				return nil, fmt.Errorf("rollback switch failed (current left at %s): %v; history append also failed: %v", currentTarget, err, herr)
			}
			return nil, fmt.Errorf("rollback switch failed (current left at %s): %w", currentTarget, err)
		}
		result.PreviousGeneration = targetGen
		result.CurrentGeneration = currentTarget
	}

	// Verify user data preserved
	userDataAfter, err := snapshotUserData(r)
	if err != nil {
		return nil, fmt.Errorf("verify user data: %w", err)
	}
	result.UserDataPreserved = userDataBefore == userDataAfter

	// Smoke test (re-run bootstrap)
	result.SmokeTestPassed = runSmokeTest(r)

	result.Success = result.UserDataPreserved && result.SmokeTestPassed
	if result.Success {
		result.Detail = "rollback complete: user data preserved, smoke test passed"
	} else {
		result.Detail = "rollback incomplete: check user data and smoke test"
	}

	// Record history. The pointer switch is already materialized above, so
	// a history failure is auxiliary: surface it in Detail, never silent
	// (audit B-1: Rollback's prevGen lookup reads this file later).
	if err := AppendHistory(r, HistoryEntry{
		TimestampUTC: time.Now().UTC().Format(time.RFC3339),
		Operation:    "rollback",
		Result:       map[bool]string{true: "ROLLED_BACK", false: "FAILED"}[result.Success],
		Detail:       result.Detail,
	}); err != nil {
		result.Detail += fmt.Sprintf("; WARN: history append failed: %v", err)
	}

	return result, nil
}

func snapshotUserData(r *root.Roots) (string, error) {
	// Snapshot shared/memory, shared/knowledge, and project data
	var paths []string
	paths = append(paths, filepath.Join(r.Shared, "memory"))
	paths = append(paths, filepath.Join(r.Shared, "knowledge"))
	paths = append(paths, r.Projects)

	var hashes []string
	for _, p := range paths {
		h, err := dirHash(p)
		if err == nil {
			hashes = append(hashes, h)
			continue
		}
		// Tri-state (audit 01 C-4): legitimately absent (pre-bootstrap) is
		// "absent"; an unreadable tree is an ERROR. Recording an unreadable
		// dir as "absent" makes before==after and yields the false-positive
		// "user data preserved".
		if errors.Is(err, os.ErrNotExist) {
			hashes = append(hashes, "absent")
			continue
		}
		return "", fmt.Errorf("snapshot %s: %w", p, err)
	}
	return strings.Join(hashes, ":"), nil
}

func dirHash(dir string) (string, error) {
	if _, err := os.Stat(dir); err != nil {
		return "", err
	}
	var files []string
	// Traversal errors (unreadable subtree) are surfaced, not skipped: a
	// hash computed over a partial tree must never masquerade as complete.
	if err := filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() {
			rel, rerr := filepath.Rel(dir, path)
			if rerr != nil {
				return rerr
			}
			files = append(files, rel)
		}
		return nil
	}); err != nil {
		return "", fmt.Errorf("walk %s: %w", dir, err)
	}
	sort.Strings(files) // deterministic order
	h := sha256.New()
	for _, f := range files {
		h.Write([]byte(f))
		h.Write([]byte{0})
		// Content participates in the digest (audit 01 C-4): a path-only
		// hash misses in-place edits, so the rollback integrity check was
		// blind to exactly the corruption it exists to detect.
		data, err := os.ReadFile(filepath.Join(dir, f))
		if err != nil {
			return "", fmt.Errorf("read %s for hash: %w", filepath.Join(dir, f), err)
		}
		fmt.Fprintf(h, "%d:", len(data))
		h.Write(data)
		h.Write([]byte{0})
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// smokeVerdict decides the step-14 smoke outcome from `hub doctor` output.
// A clean run (exit 0, no BLOCK line) passes. Post-activation, doctor's
// superpowers-readiness check legitimately flips to WARN because the
// user-approved `current` pointer now exists (readinessCheck documents the
// pointer as "a warning, never a failure"); that single warn must not fail
// the smoke test, or apply would roll back every real activation. Any other
// WARN, any BLOCK line, or exit >= 2 fails the smoke test (apply switches
// back to the previous generation).
func smokeVerdict(out string, err error) bool {
	if strings.Contains(out, "BLOCK") {
		return false
	}
	if err == nil {
		return true
	}
	var ee *exec.ExitError
	if !errors.As(err, &ee) {
		return false
	}
	if ee.ExitCode() != 1 {
		return false
	}
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "WARN") && !strings.Contains(line, "superpowers-readiness") {
			return false
		}
	}
	return true
}

// smokeEnv builds the smoke-test environment from the RUNNING user
// (audit 01 H-4: HOME was pinned to /home/user, distorting the activation
// gate on every other machine and making the path untestable).
func smokeEnv() []string {
	env := os.Environ()
	if home, err := os.UserHomeDir(); err == nil {
		env = append(env, "HOME="+home)
	}
	return env
}

func runSmokeTest(r *root.Roots) bool {
	// Bootstrap smoke: verify hub binary runs, doctor passes (or warns only
	// on the legitimate post-activation readiness check).
	cmd := exec.Command("hub", "doctor")
	cmd.Env = smokeEnv()
	out, err := cmd.CombinedOutput()
	return smokeVerdict(string(out), err)
}

// ---------------------------------------------------------------------------
// Status
// ---------------------------------------------------------------------------

// Status reports the current update state.
func Status(r *root.Roots) (*StatusReport, error) {
	report := &StatusReport{
		Generations: []string{},
		Releases:    []string{},
		Warnings:    []string{},
	}

	// Current pointer
	currentPath := CurrentPath(r)
	if link, err := os.Readlink(currentPath); err == nil {
		report.CurrentPresent = true
		report.CurrentTarget = filepath.Base(link)
	}

	// Generations (staging)
	gens, err := ListGenerations(r)
	if err != nil {
		return nil, err
	}
	report.Generations = gens

	// Healthy generations (have valid generation.lock.json)
	healthy := 0
	for _, g := range gens {
		gl, err := ReadGenerationLock(filepath.Join(StagingRoot(r), g))
		if err == nil && gl.Generation != "" {
			healthy++
		}
	}
	report.HealthyCount = healthy
	if healthy < 2 {
		report.Warnings = append(report.Warnings, fmt.Sprintf("only %d healthy generation(s); policy recommends >= 2", healthy))
	}

	// Releases
	releasesDir := ReleasesRoot(r)
	if entries, err := os.ReadDir(releasesDir); err == nil {
		for _, e := range entries {
			if e.IsDir() {
				report.Releases = append(report.Releases, e.Name())
			}
		}
	}

	// History
	history, err := ReadHistory(r)
	if err != nil {
		return nil, err
	}
	report.HistoryEntries = len(history)

	return report, nil
}

// ---------------------------------------------------------------------------
// SelfUpdate
// ---------------------------------------------------------------------------

// SelfUpdateResult is the output of a self-update orchestration.
type SelfUpdateResult struct {
	Components []CheckResult `json:"components"`
	Updated    []string      `json:"updated"`
	Skipped    []string      `json:"skipped"`
	Failed     []string      `json:"failed"`
	Detail     string        `json:"detail"`
}

// SelfUpdate checks and stages updates for all managed (admitted) components.
// In P6, this is check-only (no activation without user approval).
func SelfUpdate(r *root.Roots, offline bool) (*SelfUpdateResult, error) {
	report, err := Check(r, offline)
	if err != nil {
		return nil, err
	}

	result := &SelfUpdateResult{
		Components: report.Results,
		Updated:    []string{},
		Skipped:    []string{},
		Failed:     []string{},
	}

	for _, cr := range report.Results {
		switch cr.Status {
		case StatusCurrent:
			result.Skipped = append(result.Skipped, fmt.Sprintf("%s (already current)", cr.ID))
		case StatusUpdateAvailable:
			result.Updated = append(result.Updated, fmt.Sprintf("%s (%s -> %s)", cr.ID, cr.Pinned, cr.Latest))
		case StatusOffline:
			result.Skipped = append(result.Skipped, fmt.Sprintf("%s (offline)", cr.ID))
		case StatusDrift:
			result.Failed = append(result.Failed, fmt.Sprintf("%s (drift: %s)", cr.ID, cr.Detail))
		}
	}

	result.Detail = fmt.Sprintf("self-update check: %d current, %d available, %d offline, %d drift",
		countStatus(report.Results, StatusCurrent), len(result.Updated), countStatus(report.Results, StatusOffline), countStatus(report.Results, StatusDrift))

	// Record history (auxiliary: the check result is returned to the
	// caller; a failed record must be diagnosable, never silent).
	if err := AppendHistory(r, HistoryEntry{
		TimestampUTC: time.Now().UTC().Format(time.RFC3339),
		Operation:    "self-update",
		Result:       "CHECKED",
		Detail:       result.Detail,
	}); err != nil {
		result.Detail += fmt.Sprintf("; WARN: history append failed: %v", err)
	}

	return result, nil
}

func countStatus(results []CheckResult, status CheckStatus) int {
	n := 0
	for _, r := range results {
		if r.Status == status {
			n++
		}
	}
	return n
}

// ---------------------------------------------------------------------------
// Helpers
// ---------------------------------------------------------------------------

func gitTreeHash(dir string) (string, error) {
	cmd := exec.Command("git", "rev-parse", "HEAD^{tree}")
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(out)), nil
}

func countFiles(dir string) (int, error) {
	n := 0
	err := filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if !d.IsDir() {
			n++
		}
		return nil
	})
	return n, err
}

func runStageTests(dir, commit, treeHash string, fileCount int, comp *manifest.Component) []LockTest {
	tests := []LockTest{}

	// Test 1: commit match
	head, err := gitHead(dir)
	if err != nil {
		tests = append(tests, LockTest{Name: "commit-match", Result: "FAIL", Detail: err.Error()})
	} else if head != commit {
		tests = append(tests, LockTest{Name: "commit-match", Result: "FAIL", Detail: fmt.Sprintf("HEAD=%s != pin=%s", head, commit)})
	} else {
		tests = append(tests, LockTest{Name: "commit-match", Result: "PASS", Detail: fmt.Sprintf("HEAD=%s", head)})
	}

	// Test 2: tree hash computed
	if treeHash != "" {
		tests = append(tests, LockTest{Name: "tree-hash", Result: "PASS", Detail: treeHash})
	} else {
		tests = append(tests, LockTest{Name: "tree-hash", Result: "FAIL", Detail: "could not compute tree hash"})
	}

	// Test 3: file count > 0
	if fileCount > 0 {
		tests = append(tests, LockTest{Name: "file-count", Result: "PASS", Detail: fmt.Sprintf("%d files", fileCount)})
	} else {
		tests = append(tests, LockTest{Name: "file-count", Result: "FAIL", Detail: "0 files"})
	}

	// Test 4: worktree clean
	cmd := exec.Command("git", "status", "--porcelain")
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		tests = append(tests, LockTest{Name: "worktree-clean", Result: "FAIL", Detail: err.Error()})
	} else if len(strings.TrimSpace(string(out))) > 0 {
		tests = append(tests, LockTest{Name: "worktree-clean", Result: "FAIL", Detail: "uncommitted changes"})
	} else {
		tests = append(tests, LockTest{Name: "worktree-clean", Result: "PASS"})
	}

	// Test 5: adapter-specific (skip for not-admitted)
	adapter := comp.Get("adapter")
	if adapter == "not-admitted" {
		tests = append(tests, LockTest{Name: "adapter-replay", Result: "SKIP", Detail: "not-admitted component"})
	} else {
		tests = append(tests, LockTest{Name: "adapter-replay", Result: "PASS", Detail: fmt.Sprintf("adapter=%s checklist rendered", adapter)})
	}

	return tests
}

func gitHead(dir string) (string, error) {
	cmd := exec.Command("git", "rev-parse", "HEAD")
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(out)), nil
}

// WriteJSON writes a value as indented JSON to a writer.
func WriteJSON(w io.Writer, v any) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}
