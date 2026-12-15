// Package machine reports the local machine identity and the repo/generation
// state of this HUB_ROOT (P5 multi-device exchange). The machine-id lives only
// in hub/etc/machine.toml: never committed to Git, never part of synced data
// (ADR-0002). Status is read-only; it never mutates anything.
package machine

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"hub/internal/config"
	"hub/internal/gen"
	"hub/internal/root"
	"hub/internal/version"
)

// Repo is one version-controlled repository inside the three domains.
type Repo struct {
	Name   string `json:"name"`
	Path   string `json:"path"`
	Branch string `json:"branch"`
	Head   string `json:"head"`
	Dirty  bool   `json:"dirty"`
}

// Domains lists the three resolved domain roots.
type Domains struct {
	Hub      string `json:"hub"`
	Shared   string `json:"shared"`
	Projects string `json:"projects"`
}

// Generation summarizes integration state (zero-activation invariant visible).
type Generation struct {
	Current  string `json:"current"` // "ABSENT" or the pointer target
	Staging  int    `json:"staging"`
	Releases int    `json:"releases"`
}

// Status is the full machine snapshot.
type Status struct {
	HubVersion           string     `json:"hub_version"`
	MachineID            string     `json:"machine_id"`
	Hostname             string     `json:"hostname"`
	MachineFile          string     `json:"machine_file"`
	MachineConfigTracked bool       `json:"machine_config_tracked"` // must stay false
	Root                 string     `json:"root"`
	RootSource           string     `json:"root_source"`
	Domains              Domains    `json:"domains"`
	Repos                []Repo     `json:"repos"`
	Generation           Generation `json:"generation"`
}

func gitOut(repo string, args ...string) (string, error) {
	cmd := exec.Command("git", append([]string{"-C", repo}, args...)...)
	b, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("git %s in %s: %w", strings.Join(args, " "), repo, err)
	}
	return strings.TrimSpace(string(b)), nil
}

func countDirs(dir string) int {
	ents, err := os.ReadDir(dir)
	if err != nil {
		return 0
	}
	n := 0
	for _, e := range ents {
		if e.IsDir() {
			n++
		}
	}
	return n
}

// Collect reads the machine snapshot for r. A missing/invalid machine-id is a
// hard error: multi-device exchange is meaningless without it.
func Collect(r *root.Roots) (*Status, error) {
	id, err := config.MachineID(r.Sys)
	if err != nil {
		return nil, err
	}
	hn, _ := os.Hostname()
	st := &Status{
		HubVersion:  version.Version,
		MachineID:   id,
		Hostname:    hn,
		MachineFile: config.MachinePath(r.Sys),
		Root:        r.Root,
		RootSource:  r.Source,
		Domains:     Domains{Hub: r.Sys, Shared: r.Shared, Projects: r.Projects},
	}

	// machine.toml must not be tracked by the system-domain repo
	if out, err := gitOut(r.Sys, "ls-files", "--error-unmatch", "etc/machine.toml"); err == nil {
		st.MachineConfigTracked = out != ""
	}

	repos := []Repo{{Name: "hub", Path: r.Sys}, {Name: "shared", Path: r.Shared}}
	if dirs, err := os.ReadDir(r.Projects); err == nil {
		for _, e := range dirs {
			if !e.IsDir() {
				continue
			}
			repo := filepath.Join(r.Projects, e.Name(), "repo")
			if fi, err := os.Stat(filepath.Join(repo, ".git")); err == nil && fi.IsDir() {
				repos = append(repos, Repo{Name: "projects/" + e.Name() + "/repo", Path: repo})
			}
		}
	}
	for i := range repos {
		repo := repos[i].Path
		br, err := gitOut(repo, "symbolic-ref", "--short", "HEAD")
		if err != nil {
			br = "(detached)"
		}
		head, err := gitOut(repo, "rev-parse", "HEAD")
		if err != nil {
			head = "(no-commits)"
		}
		por, err := gitOut(repo, "status", "--porcelain")
		repos[i].Branch = br
		repos[i].Head = head
		repos[i].Dirty = err == nil && por != ""
		st.Repos = append(st.Repos, repos[i])
	}

	l := gen.ForSys(r.Sys)
	if target, had := l.ReadCurrent(); had {
		st.Generation.Current = target
	} else {
		st.Generation.Current = "ABSENT"
	}
	st.Generation.Staging = countDirs(l.Staging)
	st.Generation.Releases = countDirs(l.Releases)
	return st, nil
}

// Write renders the snapshot as text or JSON.
func Write(w io.Writer, st *Status, jsonOut bool) error {
	if jsonOut {
		enc := json.NewEncoder(w)
		enc.SetIndent("", "  ")
		return enc.Encode(st)
	}
	fmt.Fprintf(w, "machine_id=%s hostname=%s hub=%s\n", st.MachineID, st.Hostname, st.HubVersion)
	fmt.Fprintf(w, "machine_file=%s tracked_in_git=%v (must be false)\n", st.MachineFile, st.MachineConfigTracked)
	fmt.Fprintf(w, "root=%s source=%s\n", st.Root, st.RootSource)
	fmt.Fprintf(w, "domains: hub=%s shared=%s projects=%s\n", st.Domains.Hub, st.Domains.Shared, st.Domains.Projects)
	for _, rp := range st.Repos {
		fmt.Fprintf(w, "repo %-24s %-12s %s dirty=%v\n", rp.Name, rp.Branch, rp.Head, rp.Dirty)
	}
	fmt.Fprintf(w, "generation: current=%s staging=%d releases=%d\n",
		st.Generation.Current, st.Generation.Staging, st.Generation.Releases)
	return nil
}
