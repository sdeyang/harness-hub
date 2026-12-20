package doctor

// Phase-3 3C (R-05): the 320-line doctor.Run was split by check domain.
// Run is now a scheduler; each group below appends checks in exactly the
// order the monolith did (batch9 snapshot pins name+status+order).
// Group boundaries follow the production baseline: 27 PASS + 2 WARN, rc=1.

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"hub/internal/config"
	"hub/internal/gc"
	"hub/internal/gitcmd"
	"hub/internal/hubinit"
	"hub/internal/kbindex"
	"hub/internal/manifest"
	"hub/internal/root"
)

func coreChecks(rep *report, r *root.Roots, fix bool) {
	rep.add("root", "pass", "info", fmt.Sprintf("root=%s source=%s", r.Root, r.Source))

	// three domains exist
	for _, dp := range []struct{ name, p string }{{"hub-domain", r.Sys}, {"shared-domain", r.Shared}, {"projects-domain", r.Projects}} {
		name, p := dp.name, dp.p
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
			// audit 03 D6 / 3A P2-A3: the old guard tested project.toml with
			// existsDir (always false: it is a file) so it never fired and stray
			// directories got false "no repo/.git" WARNs. Skip non-projects.
			if !existsAny(filepath.Join(r.Projects, e.Name(), "project.toml")) {
				continue
			}
			if existsDir(filepath.Join(repo, ".git")) {
				rep.add("project-repo", "pass", "warn", e.Name())
			} else {
				rep.add("project-repo", "warn", "warn", e.Name()+" has no repo/.git")
			}
		}
	}
}

func configChecks(rep *report, r *root.Roots, fix bool) {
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
}

func hygieneChecks(rep *report, r *root.Roots, fix bool) {
	// gitignore contents
	checkGitignore(rep, r.Sys, hubinit.HubIgnoredDirs)
	checkGitignore(rep, r.Shared, hubinit.SharedIgnoredDirs)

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
		if b, err := gitcmd.Run(repoRoot, "ls-files"); err == nil {
			for _, line := range strings.Split(b, "\n") {
				if line == "" {
					continue
				}
				if isIgnoredPrefix(line) {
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
			if b, err := gitcmd.Run(repo, "ls-files"); err == nil && strings.Contains(b, "project.toml") {
				rep.add("git-tracking", "warn", "warn", e.Name()+"/repo tracks project.toml (must stay outside git)")
			}
			if _, err := gitcmd.Run(repo, "check-ignore", "-q", ".hub"); err != nil {
				rep.add("git-tracking", "warn", "warn", e.Name()+"/repo does not ignore .hub/")
			}
		}
	}
}

func knowledgeChecks(rep *report, r *root.Roots) {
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
}

func finish(rep *report, jsonOut bool, out io.Writer) int {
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

// isIgnoredPrefix reports a tracked file under a hub-repo ignored dir
// (single list source: hubinit.HubIgnoredDirs, audit P3 D-07).
func isIgnoredPrefix(line string) bool {
	for _, d := range hubinit.HubIgnoredDirs {
		if strings.HasPrefix(line, d) {
			return true
		}
	}
	return false
}
