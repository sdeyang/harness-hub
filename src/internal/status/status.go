// Package status aggregates a read-only health summary of this HUB_ROOT
// (F4): identity, repo heads and porcelain counts, the current generation
// pointer, the derived knowledge index and the doctor exit code. It reuses
// machine.Collect, kbindex and doctor.Run — it never re-implements them and
// never mutates anything.
package status

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"

	"hub/internal/doctor"
	"hub/internal/kbindex"
	"hub/internal/machine"
	"hub/internal/root"
	"hub/internal/version"
)

// RepoState is one repo's git state: branch, head and the number of
// `git status --porcelain` entries (-1 = git failed for this repo).
type RepoState struct {
	Name      string `json:"name"`
	Branch    string `json:"branch"`
	Head      string `json:"head"`
	Porcelain int    `json:"porcelain"`
}

// IndexState is the derived FTS5 index snapshot (never rebuilt here).
type IndexState struct {
	Present bool           `json:"present"`
	Total   int            `json:"total"`
	Domains map[string]int `json:"domains"`
	DB      string         `json:"db"`
}

// Summary is the aggregated snapshot. Healthy = machine identity collected
// and doctor exit <= 1: rc=1 with WARN entries is the designed post-
// activation steady state and is reported truthfully as doctor_exit.
type Summary struct {
	HubVersion  string             `json:"hub_version"`
	MachineID   string             `json:"machine_id"`
	Hostname    string             `json:"hostname"`
	Root        string             `json:"root"`
	RootSource  string             `json:"root_source"`
	Repos       []RepoState        `json:"repos"`
	Generation  machine.Generation `json:"generation"`
	Index       IndexState         `json:"index"`
	DoctorExit  int                `json:"doctor_exit"`
	DoctorWarns int                `json:"doctor_warns"`
	DoctorFails int                `json:"doctor_fails"`
	Healthy     bool               `json:"healthy"`
}

// porcelainCount counts `git status --porcelain` entries.
func porcelainCount(repo string) int {
	cmd := exec.Command("git", "-C", repo, "status", "--porcelain")
	b, err := cmd.Output()
	if err != nil {
		return -1
	}
	n := 0
	for _, l := range strings.Split(string(b), "\n") {
		if strings.TrimSpace(l) != "" {
			n++
		}
	}
	return n
}

// Collect gathers the summary. A machine identity failure is a hard error
// (multi-device state is meaningless without it).
func Collect(r *root.Roots) (*Summary, error) {
	ms, err := machine.Collect(r)
	if err != nil {
		return nil, err
	}
	s := &Summary{
		HubVersion: version.Version,
		MachineID:  ms.MachineID,
		Hostname:   ms.Hostname,
		Root:       ms.Root,
		RootSource: ms.RootSource,
		Generation: ms.Generation,
	}
	s.Repos = []RepoState{}
	for _, rp := range ms.Repos {
		s.Repos = append(s.Repos, RepoState{
			Name: rp.Name, Branch: rp.Branch, Head: rp.Head,
			Porcelain: porcelainCount(rp.Path),
		})
	}

	s.Index = IndexState{DB: kbindex.DBPath(r), Domains: map[string]int{}}
	if _, err := os.Stat(kbindex.DBPath(r)); err == nil {
		s.Index.Present = true
		if total, err := kbindex.Count(r); err == nil {
			s.Index.Total = total
		}
		if by, err := kbindex.CountByDomain(r); err == nil {
			s.Index.Domains = by
		}
	}

	// Reuse doctor's own JSON; do not re-implement any check here.
	var dbuf bytes.Buffer
	s.DoctorExit = doctor.Run(r, false, true, &dbuf)
	var rep struct {
		Exit   int `json:"exit"`
		Checks []struct {
			Status string `json:"status"`
		} `json:"checks"`
	}
	if err := json.Unmarshal(dbuf.Bytes(), &rep); err == nil {
		for _, c := range rep.Checks {
			switch c.Status {
			case "warn":
				s.DoctorWarns++
			case "fail":
				s.DoctorFails++
			}
		}
	}
	s.Healthy = s.DoctorExit <= 1
	return s, nil
}

// Write renders the summary as text or JSON.
func Write(w io.Writer, s *Summary, jsonOut bool) error {
	if jsonOut {
		enc := json.NewEncoder(w)
		enc.SetIndent("", "  ")
		return enc.Encode(s)
	}
	fmt.Fprintf(w, "hub=%s machine_id=%s hostname=%s\n", s.HubVersion, s.MachineID, s.Hostname)
	fmt.Fprintf(w, "root=%s source=%s\n", s.Root, s.RootSource)
	for _, rp := range s.Repos {
		fmt.Fprintf(w, "repo %-24s %-12s %s porcelain=%d\n", rp.Name, rp.Branch, rp.Head, rp.Porcelain)
	}
	fmt.Fprintf(w, "generation: current=%s staging=%d releases=%d\n",
		s.Generation.Current, s.Generation.Staging, s.Generation.Releases)
	fmt.Fprintf(w, "index: present=%v total=%d domains=%v db=%s\n",
		s.Index.Present, s.Index.Total, s.Index.Domains, s.Index.DB)
	fmt.Fprintf(w, "doctor: exit=%d warns=%d fails=%d\n", s.DoctorExit, s.DoctorWarns, s.DoctorFails)
	verdict := "HEALTHY"
	if !s.Healthy {
		verdict = "UNHEALTHY"
	}
	fmt.Fprintf(w, "RESULT %s\n", verdict)
	return nil
}
