package update

import (
	"encoding/json"
	"errors"
	"fmt"
	genpkg "hub/internal/gen"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"hub/internal/manifest"
	"hub/internal/root"
)

func TestResolveRepoURL(t *testing.T) {
	cases := []struct {
		name string
		comp manifest.Component
		want string
	}{
		{"github shorthand becomes full URL",
			manifest.Component{Fields: map[string]string{"repo": "obra/superpowers", "source_type": "git"}},
			"https://github.com/obra/superpowers"},
		{"https URL passthrough",
			manifest.Component{Fields: map[string]string{"repo": "https://github.com/obra/superpowers", "source_type": "git"}},
			"https://github.com/obra/superpowers"},
		{"scp-style URL passthrough",
			manifest.Component{Fields: map[string]string{"repo": "git@github.com:obra/superpowers.git", "source_type": "git"}},
			"git@github.com:obra/superpowers.git"},
		{"absolute path passthrough",
			manifest.Component{Fields: map[string]string{"repo": "/tmp/local-upstream", "source_type": "git"}},
			"/tmp/local-upstream"},
		{"relative path passthrough",
			manifest.Component{Fields: map[string]string{"repo": "./local", "source_type": "git"}},
			"./local"},
		{"non-git source type passthrough",
			manifest.Component{Fields: map[string]string{"repo": "obra/superpowers", "source_type": "archive"}},
			"obra/superpowers"},
		{"empty passthrough",
			manifest.Component{Fields: map[string]string{}},
			""},
	}
	for _, tc := range cases {
		comp := tc.comp
		if got := resolveRepoURL(&comp); got != tc.want {
			t.Errorf("%s: resolveRepoURL() = %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestSmokeVerdict(t *testing.T) {
	exitErr := func(code int) error {
		cmd := exec.Command("sh", "-c", fmt.Sprintf("exit %d", code))
		_, err := cmd.CombinedOutput()
		return err
	}
	clean := "PASS check-a       detail\nPASS check-b       detail\nRESULT exit=0\n"
	warnReadiness := "PASS check-a       detail\nWARN superpowers-readiness current pointer present -> /x (Hub must not activate)\nRESULT exit=1\n"
	warnOther := "PASS check-a       detail\nWARN some-other-check detail\nRESULT exit=1\n"

	if !smokeVerdict(clean, nil) {
		t.Error("clean doctor run must pass smoke")
	}
	if !smokeVerdict(warnReadiness, exitErr(1)) {
		t.Error("post-activation readiness warn (rc=1) must pass smoke")
	}
	if smokeVerdict(warnOther, exitErr(1)) {
		t.Error("unrelated warn (rc=1) must fail smoke")
	}
	if smokeVerdict(clean, exitErr(2)) {
		t.Error("doctor hard fail (rc=2) must fail smoke")
	}
	if smokeVerdict("BLOCK something\nRESULT exit=2\n", exitErr(2)) {
		t.Error("BLOCK line must fail smoke")
	}
	if smokeVerdict(clean, errors.New("boom")) {
		t.Error("non-exit error must fail smoke")
	}
}

// fixtureRoot creates a temporary root with a manifest and a local git upstream.
func fixtureRoot(t *testing.T) (*root.Roots, string) {
	return fixtureRootStatus(t, "admitted")
}

// fixtureRootStatus builds a fixture root with a controllable component status.
func fixtureRootStatus(t *testing.T, status string) (*root.Roots, string) {
	t.Helper()
	hubRoot := t.TempDir()
	for _, d := range []string{"hub/integrations", "hub/var/integrations/staging", "hub/var/integrations/releases", "hub/var/integrations/state", "hub/var/lock", "hub/var/backup", "shared", "projects"} {
		if err := os.MkdirAll(filepath.Join(hubRoot, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	r, err := root.ResolveRoot(hubRoot)
	if err != nil {
		t.Fatal(err)
	}
	// Create a local git repo as "upstream"
	upstream := filepath.Join(hubRoot, "upstream.git")
	run := func(dir string, args ...string) string {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %s: %v: %s", strings.Join(args, " "), err, out)
		}
		return strings.TrimSpace(string(out))
	}
	// Init a work repo, add content, commit, then create bare clone
	work := filepath.Join(hubRoot, "work")
	os.MkdirAll(work, 0o755)
	run(work, "init", "-q")
	run(work, "config", "user.email", "test@localhost")
	run(work, "config", "user.name", "test")
	os.WriteFile(filepath.Join(work, "README.md"), []byte("# test component\n"), 0o644)
	os.MkdirAll(filepath.Join(work, "skills"), 0o755)
	os.WriteFile(filepath.Join(work, "skills", "test-skill.md"), []byte("---\nname: test\n---\n"), 0o644)
	run(work, "add", "-A")
	run(work, "commit", "-q", "-m", "initial")
	commit := run(work, "rev-parse", "HEAD")
	treeHash := run(work, "rev-parse", "HEAD^{tree}")
	// Create bare clone
	run(hubRoot, "clone", "-q", "--bare", work, upstream)

	// Write manifest pointing to local upstream
	manifest := filepath.Join(hubRoot, "hub", "integrations", "manifest.lock.toml")
	content := `[[component]]
id = "test-component"
repo = "` + upstream + `"
source_type = "git"
version = "v1.0.0"
commit = "` + commit + `"
tree = "` + treeHash + `"
archive_sha256 = "not_applicable"
license = "MIT"
role = "test"
status = "` + status + `"
update_channel = "stable"
adapter = "harness_plugin"
component_type = "test"
supported_harnesses = ["hermes"]
bootstrap_contract = "test"
required_tests = ["commit-match"]
verified_at = "2026-12-13"
`
	if err := os.WriteFile(manifest, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return r, commit
}

func TestCheckOffline(t *testing.T) {
	r, _ := fixtureRoot(t)
	report, err := Check(r, true)
	if err != nil {
		t.Fatalf("check offline: %v", err)
	}
	if !report.Offline {
		t.Error("report should be marked offline")
	}
	if len(report.Results) != 1 {
		t.Fatalf("expected 1 component, got %d", len(report.Results))
	}
	cr := report.Results[0]
	if cr.Status != StatusOffline {
		t.Errorf("status = %s, want OFFLINE", cr.Status)
	}
	if cr.ID != "test-component" {
		t.Errorf("id = %s, want test-component", cr.ID)
	}
}

func TestPlanOffline(t *testing.T) {
	r, commit := fixtureRoot(t)
	doc, err := Plan(r, "test-component", true)
	if err != nil {
		t.Fatalf("plan: %v", err)
	}
	if doc.ComponentID != "test-component" {
		t.Errorf("component = %s", doc.ComponentID)
	}
	if doc.CurrentCommit != commit {
		t.Errorf("commit = %s, want %s", doc.CurrentCommit, commit)
	}
	if doc.License != "MIT" {
		t.Errorf("license = %s", doc.License)
	}
	// MIT + admitted + offline: no MAJOR bump detected, no copyleft, no system packages
	// => requires_user_approval is false at plan level. The zero-activation gate
	// is enforced at apply time (approval marker), not at plan time.
	if doc.RequiresUserApproval {
		t.Error("MIT offline plan should not require user approval (no MAJOR/copyleft/system-pkg trigger)")
	}
	if len(doc.ReplayChecklist) == 0 {
		t.Error("replay checklist should not be empty")
	}
}

func TestPlanNotFound(t *testing.T) {
	r, _ := fixtureRoot(t)
	_, err := Plan(r, "nonexistent", true)
	if err == nil {
		t.Fatal("plan for nonexistent component should fail")
	}
}

func TestStage(t *testing.T) {
	r, commit := fixtureRoot(t)
	result, err := Stage(r, "test-component", StageOptions{})
	if err != nil {
		t.Fatalf("stage: %v", err)
	}
	if result.ComponentID != "test-component" {
		t.Errorf("component = %s", result.ComponentID)
	}
	if result.Commit != commit {
		t.Errorf("commit = %s, want %s", result.Commit, commit)
	}
	if result.FileCount < 2 {
		t.Errorf("file count = %d, want >= 2", result.FileCount)
	}
	if result.TreeHash == "" {
		t.Error("tree hash should not be empty")
	}
	// generation.lock.json exists
	glPath := filepath.Join(result.StagingDir, "generation.lock.json")
	raw, err := os.ReadFile(glPath)
	if err != nil {
		t.Fatalf("read generation.lock.json: %v", err)
	}
	var gl GenerationLock
	if err := json.Unmarshal(raw, &gl); err != nil {
		t.Fatalf("parse generation.lock.json: %v", err)
	}
	if gl.Generation != result.Generation {
		t.Errorf("generation = %s, want %s", gl.Generation, result.Generation)
	}
	if gl.Activation != "staged" {
		t.Errorf("activation = %s, want staged", gl.Activation)
	}
	// Tests ran
	if len(gl.Tests) == 0 {
		t.Error("tests should not be empty")
	}
	for _, ts := range gl.Tests {
		if ts.Name == "commit-match" && ts.Result != "PASS" {
			t.Errorf("commit-match = %s (%s), want PASS", ts.Result, ts.Detail)
		}
	}
	// History recorded
	history, err := ReadHistory(r)
	if err != nil {
		t.Fatal(err)
	}
	if len(history) == 0 {
		t.Error("history should have stage entry")
	}
}

func TestStageLockMutualExclusion(t *testing.T) {
	r, _ := fixtureRoot(t)
	// Acquire lock externally, then stage should fail
	lockDir := filepath.Join(r.Sys, "var", "lock")
	os.MkdirAll(lockDir, 0o700)
	lockFile := filepath.Join(lockDir, "update.lock")
	f, err := os.OpenFile(lockFile, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	// Hold flock externally
	syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
	defer func() {
		syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
		f.Close()
	}()
	_, err = Stage(r, "test-component", StageOptions{})
	if err == nil {
		t.Fatal("stage should fail when lock is held")
	}
	if !strings.Contains(err.Error(), "lock") {
		t.Errorf("error should mention lock: %v", err)
	}
}

func TestApplyDryRun(t *testing.T) {
	r, _ := fixtureRoot(t)
	report, err := Apply(r, "test-component", ApplyOptions{})
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	if !report.DryRun {
		t.Error("apply without approval should be dry-run")
	}
	if report.Result != "DRY_RUN" {
		t.Errorf("result = %s, want DRY_RUN", report.Result)
	}
	if !report.ApprovalRequired {
		t.Error("approval should be required")
	}
	if len(report.Steps) != 15 {
		t.Errorf("steps = %d, want 15", len(report.Steps))
	}
	if len(report.ImpactList) == 0 {
		t.Error("impact list should not be empty")
	}
	// current should still be absent
	if _, err := os.Stat(CurrentPath(r)); !os.IsNotExist(err) {
		t.Error("current should be absent after dry-run apply")
	}
}

// ---------------------------------------------------------------------------
// Apply execution tests (full 15-step transaction with approval marker)
// ---------------------------------------------------------------------------

// writeApproval places a user approval marker for a component, exactly as a
// user would per UPDATE-POLICY.md §3 / activation item A12.
func writeApproval(t *testing.T, r *root.Roots, id string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(ApprovalPath(r, id)), 0o700); err != nil {
		t.Fatal(err)
	}
	m := ApprovalMarker{
		ComponentID: id,
		ApprovedUTC: time.Now().UTC().Format(time.RFC3339),
		Approver:    "test",
		Scope:       "activate",
	}
	raw, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(ApprovalPath(r, id), raw, 0o600); err != nil {
		t.Fatal(err)
	}
}

// userFiles returns the user-data files that apply must never delete.
func userFiles(r *root.Roots) map[string]string {
	return map[string]string{
		filepath.Join(r.Shared, "memory", "m.md"):        "# memory\n",
		filepath.Join(r.Shared, "knowledge", "k.md"):     "# knowledge\n",
		filepath.Join(r.Projects, "p1", "data", "d.txt"): "data\n",
	}
}

func writeUserFiles(t *testing.T, r *root.Roots) {
	t.Helper()
	for p, content := range userFiles(r) {
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func assertUserFiles(t *testing.T, r *root.Roots) {
	t.Helper()
	for p, content := range userFiles(r) {
		raw, err := os.ReadFile(p)
		if err != nil {
			t.Errorf("user data deleted: %s: %v", p, err)
			continue
		}
		if string(raw) != content {
			t.Errorf("user data modified: %s", p)
		}
	}
}

// seedPreviousGeneration plants an already-active generation under releases/
// and points current at it, simulating a prior successful apply.
func seedPreviousGeneration(t *testing.T, r *root.Roots, gen string) {
	t.Helper()
	dir := filepath.Join(ReleasesRoot(r), gen)
	gl := &GenerationLock{
		Generation: gen,
		CreatedUTC: time.Now().UTC().Format(time.RFC3339),
		Activation: "active",
		Component:  LockComponent{ID: "old-component", Version: "v0.9.0", Commit: strings.Repeat("0", 40), Files: 1},
		Tests:      []LockTest{{Name: "commit-match", Result: "PASS"}},
	}
	if err := WriteGenerationLock(dir, gl); err != nil {
		t.Fatal(err)
	}
	if err := genpkg.AtomicSwitch(CurrentPath(r), dir); err != nil {
		t.Fatal(err)
	}
}

func TestApplyActivatesWithApproval(t *testing.T) {
	r, _ := fixtureRoot(t)
	writeUserFiles(t, r)
	before, err := snapshotUserData(r)
	if err != nil {
		t.Fatal(err)
	}
	writeApproval(t, r, "test-component")

	report, err := Apply(r, "test-component", ApplyOptions{
		SmokeFn: func(*root.Roots) bool { return true },
	})
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	if report.DryRun {
		t.Error("apply with approval marker must execute, not dry-run")
	}
	if report.Result != "ACTIVATED" {
		t.Fatalf("result = %s, want ACTIVATED (detail: %s)", report.Result, report.Detail)
	}
	if report.Generation == "" {
		t.Fatal("generation must be set")
	}

	// current exists and points into releases/<gen>
	link, err := os.Readlink(CurrentPath(r))
	if err != nil {
		t.Fatalf("current pointer: %v", err)
	}
	if filepath.Base(link) != report.Generation || filepath.Dir(link) != ReleasesRoot(r) {
		t.Errorf("current -> %s, want %s", link, filepath.Join(ReleasesRoot(r), report.Generation))
	}

	// Promoted release carries an active lock; the staging original stays staged.
	gl, err := ReadGenerationLock(filepath.Join(ReleasesRoot(r), report.Generation))
	if err != nil {
		t.Fatalf("read release lock: %v", err)
	}
	if gl.Activation != "active" {
		t.Errorf("release activation = %s, want active", gl.Activation)
	}
	sgl, err := ReadGenerationLock(filepath.Join(StagingRoot(r), report.Generation))
	if err != nil {
		t.Fatalf("read staging lock: %v", err)
	}
	if sgl.Activation != "staged" {
		t.Errorf("staging activation = %s, want staged (original must be kept)", sgl.Activation)
	}

	// The staged clone was promoted (src copied into the release).
	if _, err := os.Stat(filepath.Join(ReleasesRoot(r), report.Generation, "src", "README.md")); err != nil {
		t.Errorf("promoted src missing: %v", err)
	}

	// History records apply/ACTIVATED (plus the stage entry from steps 4-10).
	history, err := ReadHistory(r)
	if err != nil {
		t.Fatal(err)
	}
	var found bool
	for _, h := range history {
		if h.Operation == "apply" && h.Result == "ACTIVATED" && h.Generation == report.Generation {
			found = true
		}
	}
	if !found {
		t.Error("history should record apply/ACTIVATED")
	}

	// Backup directory created (step 3).
	entries, err := os.ReadDir(filepath.Join(r.Sys, "var", "backup"))
	if err != nil || len(entries) == 0 {
		t.Error("backup directory should be created by step 3")
	}

	// User data never deleted (impact-list contract).
	after, err := snapshotUserData(r)
	if err != nil {
		t.Fatal(err)
	}
	if before != after {
		t.Error("user data snapshot changed across activation")
	}
	assertUserFiles(t, r)
}

func TestApplyDryRunForcedWithApproval(t *testing.T) {
	r, _ := fixtureRoot(t)
	writeApproval(t, r, "test-component")

	report, err := Apply(r, "test-component", ApplyOptions{DryRun: true})
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	if !report.DryRun || report.Result != "DRY_RUN" {
		t.Errorf("result = %s (dry_run=%v), want DRY_RUN", report.Result, report.DryRun)
	}
	// Zero writes even with approval present when dry-run is forced.
	if _, err := os.Stat(CurrentPath(r)); !os.IsNotExist(err) {
		t.Error("current must stay absent in forced dry-run")
	}
	history, err := ReadHistory(r)
	if err != nil {
		t.Fatal(err)
	}
	if len(history) != 0 {
		t.Errorf("forced dry-run must be zero-write, history has %d entries", len(history))
	}
	gens, err := ListGenerations(r)
	if err != nil {
		t.Fatal(err)
	}
	if len(gens) != 0 {
		t.Error("forced dry-run must not create staging generations")
	}
}

func TestApplyPartialOptionalKeepsOldVersion(t *testing.T) {
	// deferred => OPTIONAL; injected FAIL test trips the optional-partial path.
	r, _ := fixtureRootStatus(t, "deferred")
	seedPreviousGeneration(t, r, "old-gen")
	writeApproval(t, r, "test-component")

	report, err := Apply(r, "test-component", ApplyOptions{
		SmokeFn:     func(*root.Roots) bool { return true }, // must not be reached
		InjectTests: []LockTest{{Name: "injected-failure", Result: "FAIL", Detail: "test seam"}},
	})
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	if report.Result != "PARTIAL" {
		t.Fatalf("result = %s, want PARTIAL (detail: %s)", report.Result, report.Detail)
	}

	// Old version kept: current still points at the seeded generation.
	link, err := os.Readlink(CurrentPath(r))
	if err != nil {
		t.Fatalf("current pointer: %v", err)
	}
	if filepath.Base(link) != "old-gen" {
		t.Errorf("current -> %s, want old-gen (old version kept)", link)
	}

	// No promotion happened.
	if _, err := os.Stat(filepath.Join(ReleasesRoot(r), report.Generation)); !os.IsNotExist(err) {
		t.Error("failed OPTIONAL component must not be promoted to releases/")
	}

	// The staging generation exists and records the failing test.
	gl, err := ReadGenerationLock(filepath.Join(StagingRoot(r), report.Generation))
	if err != nil {
		t.Fatalf("read staging lock: %v", err)
	}
	var hasFail bool
	for _, ts := range gl.Tests {
		if ts.Result == "FAIL" {
			hasFail = true
		}
	}
	if !hasFail {
		t.Error("generation lock should record a FAIL test")
	}

	// History records apply/PARTIAL.
	history, err := ReadHistory(r)
	if err != nil {
		t.Fatal(err)
	}
	var found bool
	for _, h := range history {
		if h.Operation == "apply" && h.Result == "PARTIAL" {
			found = true
		}
	}
	if !found {
		t.Error("history should record apply/PARTIAL")
	}
}

func TestApplyCoreGateBlocksOnTestFailure(t *testing.T) {
	// admitted => CORE; injected FAIL test trips the core-gate.
	r, _ := fixtureRootStatus(t, "admitted")
	writeApproval(t, r, "test-component")

	report, err := Apply(r, "test-component", ApplyOptions{
		SmokeFn:     func(*root.Roots) bool { return true },
		InjectTests: []LockTest{{Name: "injected-failure", Result: "FAIL", Detail: "test seam"}},
	})
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	if report.Result != "FAILED" {
		t.Fatalf("result = %s, want FAILED (detail: %s)", report.Result, report.Detail)
	}
	if _, err := os.Stat(CurrentPath(r)); !os.IsNotExist(err) {
		t.Error("current must stay absent when core-gate blocks")
	}
	if _, err := os.Stat(filepath.Join(ReleasesRoot(r), report.Generation)); !os.IsNotExist(err) {
		t.Error("blocked CORE component must not be promoted to releases/")
	}
	history, err := ReadHistory(r)
	if err != nil {
		t.Fatal(err)
	}
	var found bool
	for _, h := range history {
		if h.Operation == "apply" && h.Result == "FAILED" {
			found = true
		}
	}
	if !found {
		t.Error("history should record apply/FAILED")
	}
}

func TestApplyRolledBackOnSmokeFailure(t *testing.T) {
	r, _ := fixtureRoot(t)
	writeApproval(t, r, "test-component")

	report, err := Apply(r, "test-component", ApplyOptions{
		SmokeFn: func(*root.Roots) bool { return false },
	})
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	if report.Result != "ROLLED_BACK" {
		t.Fatalf("result = %s, want ROLLED_BACK (detail: %s)", report.Result, report.Detail)
	}
	// First activation with no previous generation: current must be removed
	// (zero-activation state restored).
	if _, err := os.Stat(CurrentPath(r)); !os.IsNotExist(err) {
		t.Error("current should be absent after a failed first activation")
	}
	// The promoted generation is marked rolled-back.
	gl, err := ReadGenerationLock(filepath.Join(ReleasesRoot(r), report.Generation))
	if err != nil {
		t.Fatalf("read release lock: %v", err)
	}
	if gl.Activation != "rolled-back" {
		t.Errorf("release activation = %s, want rolled-back", gl.Activation)
	}
	history, err := ReadHistory(r)
	if err != nil {
		t.Fatal(err)
	}
	var found bool
	for _, h := range history {
		if h.Operation == "apply" && h.Result == "ROLLED_BACK" {
			found = true
		}
	}
	if !found {
		t.Error("history should record apply/ROLLED_BACK")
	}
}

func TestApplyRolledBackSwitchesToPrevious(t *testing.T) {
	r, _ := fixtureRoot(t)
	seedPreviousGeneration(t, r, "old-gen")
	writeApproval(t, r, "test-component")

	report, err := Apply(r, "test-component", ApplyOptions{
		SmokeFn: func(*root.Roots) bool { return false },
	})
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	if report.Result != "ROLLED_BACK" {
		t.Fatalf("result = %s, want ROLLED_BACK (detail: %s)", report.Result, report.Detail)
	}
	link, err := os.Readlink(CurrentPath(r))
	if err != nil {
		t.Fatalf("current pointer: %v", err)
	}
	if filepath.Base(link) != "old-gen" {
		t.Errorf("current -> %s, want old-gen (switched back)", link)
	}
}

func TestApplyRespectsUpdateLock(t *testing.T) {
	r, _ := fixtureRoot(t)
	writeApproval(t, r, "test-component")
	lockDir := filepath.Join(r.Sys, "var", "lock")
	if err := os.MkdirAll(lockDir, 0o700); err != nil {
		t.Fatal(err)
	}
	f, err := os.OpenFile(filepath.Join(lockDir, "update.lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		t.Fatal(err)
	}
	defer func() {
		syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
		f.Close()
	}()
	_, err = Apply(r, "test-component", ApplyOptions{
		SmokeFn: func(*root.Roots) bool { return true },
	})
	if err == nil {
		t.Fatal("apply should fail when the update lock is held")
	}
	if !strings.Contains(err.Error(), "lock") {
		t.Errorf("error should mention lock: %v", err)
	}
}

func TestStatus(t *testing.T) {
	r, _ := fixtureRoot(t)
	// Stage one generation first
	_, err := Stage(r, "test-component", StageOptions{})
	if err != nil {
		t.Fatal(err)
	}
	report, err := Status(r)
	if err != nil {
		t.Fatal(err)
	}
	if report.CurrentPresent {
		t.Error("current should not be present")
	}
	if len(report.Generations) != 1 {
		t.Errorf("generations = %d, want 1", len(report.Generations))
	}
	if report.HealthyCount != 1 {
		t.Errorf("healthy = %d, want 1", report.HealthyCount)
	}
	// Warning about < 2 healthy generations
	found := false
	for _, w := range report.Warnings {
		if strings.Contains(w, "healthy") {
			found = true
		}
	}
	if !found {
		t.Error("should warn about < 2 healthy generations")
	}
}

func TestHistory(t *testing.T) {
	r, _ := fixtureRoot(t)
	// Initially empty
	entries, err := ReadHistory(r)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Errorf("expected empty history, got %d", len(entries))
	}
	// After stage (writes history); dry-run apply does NOT write (zero writes)
	Stage(r, "test-component", StageOptions{})
	Apply(r, "test-component", ApplyOptions{})
	entries, err = ReadHistory(r)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		t.Errorf("expected 1 history entry (stage only; dry-run apply is zero-write), got %d", len(entries))
	}
	if entries[0].Operation != "stage" {
		t.Errorf("expected stage operation, got %s", entries[0].Operation)
	}
}

func TestRollbackNoCurrent(t *testing.T) {
	r, _ := fixtureRoot(t)
	// Rollback when current is absent should succeed (nothing to rollback)
	result, err := Rollback(r, RollbackOptions{})
	if err != nil {
		t.Fatalf("rollback: %v", err)
	}
	if !result.UserDataPreserved {
		t.Error("user data should be preserved")
	}
	// Smoke test may fail in test env (no hub binary), that's ok
	t.Logf("rollback detail: %s", result.Detail)
}

func TestNormalizeVersion(t *testing.T) {
	tests := []struct{ in, want string }{
		{"v7.1.0", "7.1.0"},
		{"1.10.1", "1.10.1"},
		{"v0.16.0+build", "0.16.0"},
		{"  v2.0.0  ", "2.0.0"},
	}
	for _, tt := range tests {
		got := NormalizeVersion(tt.in)
		if got != tt.want {
			t.Errorf("NormalizeVersion(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}

func TestCompareSemver(t *testing.T) {
	if CompareSemver("v1.0.0", "1.0.0") != 0 {
		t.Error("v1.0.0 == 1.0.0")
	}
	if CompareSemver("1.0.0", "1.0.1") != -1 {
		t.Error("1.0.0 < 1.0.1")
	}
	if CompareSemver("2.0.0", "1.9.9") != 1 {
		t.Error("2.0.0 > 1.9.9")
	}
}

func TestBumpType(t *testing.T) {
	if BumpType("1.0.0", "2.0.0") != "MAJOR" {
		t.Error("1->2 major")
	}
	if BumpType("1.0.0", "1.1.0") != "MINOR" {
		t.Error("1.0->1.1 minor")
	}
	if BumpType("1.0.0", "1.0.1") != "PATCH" {
		t.Error("1.0.0->1.0.1 patch")
	}
	if BumpType("1.0.0", "1.0.0") != "NONE" {
		t.Error("same = none")
	}
}

func TestSelfUpdateOffline(t *testing.T) {
	r, _ := fixtureRoot(t)
	result, err := SelfUpdate(r, true)
	if err != nil {
		t.Fatalf("self update: %v", err)
	}
	if len(result.Components) != 1 {
		t.Errorf("components = %d, want 1", len(result.Components))
	}
	// Offline: should be skipped
	if len(result.Skipped) == 0 {
		t.Error("offline component should be skipped")
	}
}
