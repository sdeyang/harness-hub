// Package doctor implements `hub doctor`: health checks over the three
// domains, git boundaries, machine identity and config drift.
// Exit codes: 0 = all pass, 1 = warnings, 2 = blocking failures.
package doctor

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"hub/internal/config"
	"hub/internal/gc"
	"hub/internal/gen"
	"hub/internal/kbindex"
	"hub/internal/manifest"
	"hub/internal/root"
)

// Check is one doctor result.
type Check struct {
	Name     string `json:"name"`
	Status   string `json:"status"`   // pass | warn | fail
	Severity string `json:"severity"` // info | warn | block
	Detail   string `json:"detail,omitempty"`
}

// existsDir/existsAny delegate to root (audit 07 B7: single definition).
func existsDir(p string) bool { return root.ExistsDir(p) }
func existsAny(p string) bool { return root.ExistsAny(p) }

// dirProbe distinguishes the three states required by audit 03 D2:
// present, absent (ErrNotExist), and unreadable (permission/IO error).
// Callers must never treat "unreadable" as "absent" — that conflation
// produced fake passes and one data-risk remediation hint.
func dirProbe(p string) (present bool, err error) {
	fi, serr := os.Stat(p)
	if serr == nil {
		return fi.IsDir(), nil
	}
	if errors.Is(serr, os.ErrNotExist) {
		return false, nil
	}
	return false, serr
}

type report struct {
	checks []Check
}

func (rep *report) add(name, status, sev, detail string) {
	rep.checks = append(rep.checks, Check{Name: name, Status: status, Severity: sev, Detail: detail})
}

// Run executes all checks and returns the process exit code.
func Run(r *root.Roots, fix, jsonOut bool, out io.Writer) int {
	rep := &report{}
	rep.add("root", "pass", "info", fmt.Sprintf("root=%s source=%s", r.Root, r.Source))

	// three domains exist
	for name, p := range map[string]string{"hub-domain": r.Sys, "shared-domain": r.Shared, "projects-domain": r.Projects} {
		if existsDir(p) {
			rep.add(name, "pass", "block", p)
		} else {
			rep.add(name, "fail", "block", p+" missing")
		}
	}

	// shared domain mode 0700
	if st, err := os.Stat(r.Shared); err == nil {
		if st.Mode().Perm() == 0o700 {
			rep.add("shared-perm", "pass", "warn", "0700")
		} else if fix {
			if err := os.Chmod(r.Shared, 0o700); err != nil {
				rep.add("shared-perm", "fail", "warn", "chmod failed: "+err.Error())
			} else {
				rep.add("shared-perm", "pass", "warn", "fixed to 0700")
			}
		} else {
			rep.add("shared-perm", "warn", "warn", fmt.Sprintf("mode %o != 0700 (hub doctor --fix)", st.Mode().Perm()))
		}
	}

	// HUB_ROOT and projects root must not be git repos
	for _, p := range []string{filepath.Join(r.Root, ".git"), filepath.Join(r.Projects, ".git")} {
		if existsAny(p) {
			rep.add("root-not-git", "fail", "block", p+" exists (forbidden)")
		}
	}
	if !existsAny(filepath.Join(r.Root, ".git")) && !existsAny(filepath.Join(r.Projects, ".git")) {
		rep.add("root-not-git", "pass", "block", "no .git at HUB_ROOT or projects root")
	}

	// repo boundaries: hub and shared are repos; every project repo is its own repo
	for _, p := range []string{filepath.Join(r.Sys, ".git"), filepath.Join(r.Shared, ".git")} {
		present, perr := dirProbe(p)
		switch {
		case perr != nil:
			// "cannot read" is NOT "missing": advising `hub init` here would
			// re-initialize an existing repository (audit 03 D2).
			rep.add("repo-boundary", "warn", "block", fmt.Sprintf("%s unreadable: %v (cannot verify; do not initialize over an existing repo)", p, perr))
		case present:
			rep.add("repo-boundary", "pass", "block", p)
		default:
			rep.add("repo-boundary", "fail", "block", p+" missing (run hub init)")
		}
	}
	if dirs, err := os.ReadDir(r.Projects); err == nil {
		for _, e := range dirs {
			if !e.IsDir() {
				continue
			}
			repo := filepath.Join(r.Projects, e.Name(), "repo")
			if !existsDir(filepath.Join(r.Projects, e.Name(), "project.toml")) && !existsDir(filepath.Join(r.Projects, e.Name())) {
				continue
			}
			if existsDir(filepath.Join(repo, ".git")) {
				rep.add("project-repo", "pass", "warn", e.Name())
			} else {
				rep.add("project-repo", "warn", "warn", e.Name()+" has no repo/.git")
			}
		}
	}

	// machine-id exists, is a UUID and is unique inside hub/etc
	if id, err := config.MachineID(r.Sys); err == nil {
		dup := false
		if ents, err := os.ReadDir(filepath.Join(r.Sys, "etc")); err == nil {
			hits := 0
			for _, e := range ents {
				if e.IsDir() || !strings.HasSuffix(e.Name(), ".toml") {
					continue
				}
				if t, err := config.LoadTable(filepath.Join(r.Sys, "etc", e.Name())); err == nil {
					if v, ok := t.Get("machine_id"); ok && v == id {
						hits++
					}
				}
			}
			dup = hits > 1
		}
		if dup {
			rep.add("machine-id", "fail", "block", id+" appears in multiple hub/etc files")
		} else {
			rep.add("machine-id", "pass", "block", id)
		}
	} else {
		rep.add("machine-id", "fail", "block", err.Error())
	}

	// config drift: XDG pointer and hub/etc/config.toml must match the active root
	if up, err := root.UserConfigPath(); err == nil {
		if t, err := config.LoadTable(up); err == nil {
			if v, _ := t.Get("root"); v == r.Root {
				rep.add("xdg-config", "pass", "warn", up)
			} else {
				rep.add("xdg-config", "warn", "warn", up+" root="+v+" != active "+r.Root)
			}
		} else {
			rep.add("xdg-config", "warn", "warn", up+" missing/unreadable (run hub init)")
		}
	}
	if t, err := config.LoadTable(config.HubConfigPath(r.Sys)); err == nil {
		if v, _ := t.Get("root"); v == r.Root {
			rep.add("hub-config", "pass", "warn", config.HubConfigPath(r.Sys))
		} else {
			rep.add("hub-config", "warn", "warn", "root="+v+" != active "+r.Root)
		}
	} else {
		rep.add("hub-config", "warn", "warn", config.HubConfigPath(r.Sys)+" missing/unreadable")
	}

	// dist binary and ~/.local/bin/hub pointer
	distBin := filepath.Join(r.Sys, "dist", "bin", "hub")
	if existsAny(distBin) {
		rep.add("dist-binary", "pass", "warn", distBin)
	} else {
		rep.add("dist-binary", "warn", "warn", distBin+" missing (build it)")
	}
	if home, err := os.UserHomeDir(); err == nil {
		link := filepath.Join(home, ".local", "bin", "hub")
		if cur, err := os.Readlink(link); err == nil && cur == distBin {
			rep.add("bin-symlink", "pass", "warn", link)
		} else if fix && !existsAny(link) {
			if err := os.MkdirAll(filepath.Dir(link), 0o755); err == nil {
				err = os.Symlink(distBin, link)
			}
			if err != nil {
				rep.add("bin-symlink", "warn", "warn", "fix failed: "+err.Error())
			} else {
				rep.add("bin-symlink", "pass", "warn", "recreated "+link)
			}
		} else {
			rep.add("bin-symlink", "warn", "warn", link+" missing or points elsewhere")
		}
	}

	// gitignore contents
	checkGitignore(rep, r.Sys, []string{"dist/", "var/", "etc/"})
	checkGitignore(rep, r.Shared, []string{"data/", "artifacts/"})

	// orphan temp files: the gc whitelist (hub/var/tmp) is the ONLY place
	// the Hub may delete files (gc.go package doc, AGENTS.md, ADR-0002 §6).
	// The old implementation swept every directory under hub/var and every
	// project working tree — Critical data-loss boundary violation
	// (audit 03 D1). Single policy now: gc.SweepTmp.
	found, swept, terr := gc.SweepTmp(r, fix)
	switch {
	case terr != nil:
		rep.add("tmp-orphans", "warn", "warn", fmt.Sprintf("scan of %s failed: %v", gc.TmpRel, terr))
	case found == 0:
		rep.add("tmp-orphans", "pass", "warn", "none")
	case fix:
		rep.add("tmp-orphans", "pass", "warn", fmt.Sprintf("swept %d", swept))
	default:
		rep.add("tmp-orphans", "warn", "warn", fmt.Sprintf("%d .tmp-*/.hub-tmp-* orphan(s) (hub doctor --fix)", found))
	}

	// project.toml must not be tracked; repo/.hub must be ignored
	for _, repoRoot := range []string{r.Sys, r.Shared} {
		if b, err := exec.Command("git", "-C", repoRoot, "ls-files").Output(); err == nil {
			for _, line := range strings.Split(strings.TrimSpace(string(b)), "\n") {
				if line == "" {
					continue
				}
				if strings.HasPrefix(line, "etc/") || strings.HasPrefix(line, "var/") || strings.HasPrefix(line, "dist/") {
					rep.add("git-tracking", "warn", "warn", repoRoot+" tracks forbidden path "+line)
				}
			}
		}
	}
	if dirs, err := os.ReadDir(r.Projects); err == nil {
		for _, e := range dirs {
			repo := filepath.Join(r.Projects, e.Name(), "repo")
			if !existsDir(filepath.Join(repo, ".git")) {
				continue
			}
			if b, err := exec.Command("git", "-C", repo, "ls-files").Output(); err == nil && strings.Contains(string(b), "project.toml") {
				rep.add("git-tracking", "warn", "warn", e.Name()+"/repo tracks project.toml (must stay outside git)")
			}
			if err := exec.Command("git", "-C", repo, "check-ignore", "-q", ".hub").Run(); err != nil {
				rep.add("git-tracking", "warn", "warn", e.Name()+"/repo does not ignore .hub/")
			}
		}
	}

	// P3: knowledge index health — shared/knowledge markdown is the SSOT,
	// the FTS5 index under hub/var/kb is derived and must track the content.
	knContent := 0
	filepath.WalkDir(filepath.Join(r.Shared, "knowledge"), func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() && strings.HasSuffix(strings.ToLower(d.Name()), ".md") {
			knContent++
		}
		return nil
	})
	if n, err := kbindex.Count(r); err != nil {
		rep.add("knowledge-index", "warn", "warn", err.Error())
	} else if n > 0 {
		rep.add("knowledge-index", "pass", "warn", fmt.Sprintf("docs=%d db=%s", n, kbindex.DBPath(r)))
	} else if knContent > 0 {
		rep.add("knowledge-index", "warn", "warn", fmt.Sprintf("%d markdown file(s) but index empty (hub knowledge index)", knContent))
	} else {
		rep.add("knowledge-index", "pass", "warn", "no knowledge content yet")
	}

	// P3: basic-memory isolated environment (only enforced when admitted in
	// the manifest; a missing manifest is not a doctor concern in P1 roots).
	mpath := filepath.Join(r.Sys, "integrations", "manifest.lock.toml")
	if _, err := os.Stat(mpath); err == nil {
		if comps, err := manifest.ReadFile(mpath); err != nil {
			rep.add("basic-memory-env", "warn", "warn", "manifest unreadable: "+err.Error())
		} else {
			status := "absent"
			ver := ""
			for i := range *comps {
				if (*comps)[i].Get("id") == "basic-memory" {
					status = (*comps)[i].Get("status")
					ver = strings.TrimPrefix((*comps)[i].Get("version"), "v")
				}
			}
			switch status {
			case "admitted":
				dir := filepath.Join(r.Sys, "var", "components", "basic-memory-"+ver)
				if existsDir(filepath.Join(dir, ".venv")) {
					rep.add("basic-memory-env", "pass", "warn", dir)
				} else {
					rep.add("basic-memory-env", "warn", "warn", "admitted but isolated env missing: "+dir)
				}
			case "absent":
				rep.add("basic-memory-env", "pass", "info", "not in manifest")
			default:
				rep.add("basic-memory-env", "pass", "info", "status="+status+" (no env required)")
			}
		}
	}

	// P3: second-SSOT probe — no sqlite artifacts inside shared/, and no
	// basic-memory default data dir (~/.basic-memory) outside hub/var.
	var dbHits []string
	var walkErrs []string
	werr := filepath.WalkDir(r.Shared, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			walkErrs = append(walkErrs, fmt.Sprintf("%s: %v", p, err))
			return nil
		}
		if d.IsDir() && d.Name() == ".git" {
			return filepath.SkipDir
		}
		if !d.IsDir() {
			n := strings.ToLower(d.Name())
			if strings.HasSuffix(n, ".db") || strings.HasSuffix(n, ".db-wal") || strings.HasSuffix(n, ".db-shm") {
				dbHits = append(dbHits, p)
			}
		}
		return nil
	})
	if werr != nil {
		walkErrs = append(walkErrs, werr.Error())
	}
	if len(walkErrs) > 0 {
		// Probe over a partially unreadable tree is not a clean result
		// (audit 03 D2: shared chmod 000 previously produced "no DB/WAL" pass).
		rep.add("second-ssot", "warn", "warn", "shared/ partially unreadable, probe incomplete: "+strings.Join(walkErrs, "; "))
	} else if len(dbHits) > 0 {
		rep.add("second-ssot", "warn", "warn", "sqlite artifacts inside shared/: "+strings.Join(dbHits, " "))
	} else if home, err := os.UserHomeDir(); err == nil && existsDir(filepath.Join(home, ".basic-memory")) {
		rep.add("second-ssot", "warn", "warn", filepath.Join(home, ".basic-memory")+" exists outside hub/var (unredirected basic-memory state)")
	} else {
		rep.add("second-ssot", "pass", "warn", "no DB/WAL in shared/, no ~/.basic-memory state")
	}

	// P4: superpowers activation readiness — the staging generation must be
	// complete while `current` stays absent (zero-activation invariant). A
	// present pointer is reported, never created or removed here.
	readinessCheck(rep, r)

	// P5: multi-device exchange health (shards, CAS, sync boundary).
	p5Checks(rep, r)

	// P6: update transaction health (lock, staging, generation, backup).
	p6Checks(rep, r)

	// exit code
	exit := 0
	for _, c := range rep.checks {
		if c.Status == "fail" {
			exit = 2
			break
		}
	}
	if exit == 0 {
		for _, c := range rep.checks {
			if c.Status == "warn" {
				exit = 1
				break
			}
		}
	}

	if jsonOut {
		payload := struct {
			Exit   int     `json:"exit"`
			Checks []Check `json:"checks"`
		}{exit, rep.checks}
		enc := json.NewEncoder(out)
		enc.SetIndent("", "  ")
		enc.Encode(payload)
		return exit
	}
	for _, c := range rep.checks {
		fmt.Fprintf(out, "%-4s %-14s %s\n", strings.ToUpper(c.Status), c.Name, c.Detail)
	}
	fmt.Fprintf(out, "RESULT exit=%d\n", exit)
	return exit
}

// readinessCheck reports superpowers activation readiness: the staging
// generation must carry a complete Hermes plugin payload (manifest, loadable
// entry, 15 skills, tool mapping) while the `current` pointer stays absent.
// Presence of the pointer is a warning, never a failure: activation is a
// legitimate user-approved action, but the Hub must never perform it itself.
func readinessCheck(rep *report, r *root.Roots) {
	l := gen.ForSys(r.Sys)
	_, currentPresent := l.ReadCurrent()

	status := "absent"
	mpath := filepath.Join(r.Sys, "integrations", "manifest.lock.toml")
	if comps, err := manifest.ReadFile(mpath); err == nil {
		for i := range *comps {
			if (*comps)[i].Get("id") == "superpowers" {
				status = (*comps)[i].Get("status")
			}
		}
	}
	if status != "admitted" {
		rep.add("superpowers-readiness", "pass", "info", "manifest status="+status+" (no activation expected)")
		return
	}

	var problems []string
	genName := ""
	if ents, err := os.ReadDir(l.Staging); err == nil {
		for _, e := range ents {
			if !e.IsDir() {
				continue
			}
			raw, err := os.ReadFile(filepath.Join(l.Staging, e.Name(), "generation.lock.json"))
			if err != nil {
				continue
			}
			var doc struct {
				Generation string `json:"generation"`
				Components []struct {
					ID     string `json:"id"`
					Commit string `json:"commit"`
				} `json:"components"`
			}
			if err := json.Unmarshal(raw, &doc); err != nil {
				continue
			}
			for _, c := range doc.Components {
				if c.ID != "superpowers" {
					continue
				}
				genName = e.Name()
				if len(c.Commit) != 40 {
					problems = append(problems, "generation.lock.json has no 40-char commit")
				}
				comp := filepath.Join(l.Staging, e.Name(), c.ID)
				for _, f := range []string{
					filepath.Join(".hermes-plugin", "plugin.yaml"),
					filepath.Join(".hermes-plugin", "__init__.py"),
					filepath.Join("skills", "using-superpowers", "references", "hermes-tools.md"),
				} {
					if st, err := os.Stat(filepath.Join(comp, f)); err != nil || st.IsDir() {
						problems = append(problems, f+" missing")
					}
				}
				n := 0
				if sd, err := os.ReadDir(filepath.Join(comp, "skills")); err == nil {
					for _, s := range sd {
						if !s.IsDir() {
							continue
						}
						if st, err := os.Stat(filepath.Join(comp, "skills", s.Name(), "SKILL.md")); err == nil && !st.IsDir() {
							n++
						}
					}
				}
				if n != 15 {
					problems = append(problems, fmt.Sprintf("skills=%d (want 15)", n))
				}
			}
		}
	}
	if genName == "" {
		problems = append(problems, "no staging generation names superpowers")
	}
	if currentPresent {
		if t, had := l.ReadCurrent(); had {
			problems = append(problems, "current pointer present -> "+t+" (Hub must not activate)")
		}
	}
	if len(problems) == 0 {
		rep.add("superpowers-readiness", "pass", "warn",
			fmt.Sprintf("generation=%s payload complete; current=absent (expected: activation requires user approval)", genName))
		return
	}
	rep.add("superpowers-readiness", "warn", "warn", strings.Join(problems, "; "))
}

func checkGitignore(rep *report, repo string, need []string) {
	name := "gitignore-" + filepath.Base(repo)
	b, err := os.ReadFile(filepath.Join(repo, ".gitignore"))
	if err != nil {
		rep.add(name, "warn", "warn", ".gitignore missing in "+repo)
		return
	}
	var missing []string
	for _, n := range need {
		found := false
		for _, line := range strings.Split(string(b), "\n") {
			if strings.TrimSpace(line) == n {
				found = true
				break
			}
		}
		if !found {
			missing = append(missing, n)
		}
	}
	if len(missing) > 0 {
		rep.add(name, "warn", "warn", ".gitignore missing entries: "+strings.Join(missing, " "))
	} else {
		rep.add(name, "pass", "warn", strings.Join(need, " "))
	}
}
