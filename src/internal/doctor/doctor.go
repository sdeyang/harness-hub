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
	"path/filepath"
	"strings"

	"hub/internal/gen"
	"hub/internal/manifest"
	"hub/internal/root"
	"hub/internal/uplock"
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
	if fix {
		// R-13 (audit 3A P2-A2): shared-perm chmod, bin-symlink recreation
		// and tmp sweeps must not race an in-flight update transaction.
		// The mutations are skipped for this run; nothing is queued.
		if st := uplock.Probe(r.Sys); st.Held {
			fix = false
			rep.add("fix-lock-coordination", "warn", "warn", "update transaction in progress: --fix mutations skipped this run")
		}
	}
	coreChecks(rep, r, fix)
	configChecks(rep, r, fix)
	hygieneChecks(rep, r, fix)
	knowledgeChecks(rep, r)

	// P4: superpowers activation readiness — the staging generation must be
	// complete while `current` stays absent (zero-activation invariant). A
	// present pointer is reported, never created or removed here.
	readinessCheck(rep, r)

	// P5: multi-device exchange health (shards, CAS, sync boundary).
	p5Checks(rep, r)

	// P6: update transaction health (lock, staging, generation, backup).
	p6Checks(rep, r)

	return finish(rep, jsonOut, out)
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
