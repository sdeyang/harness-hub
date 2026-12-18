// Activation dry-run plans (P4). This file RENDERS the steps a user must
// approve before any Harness is touched; it never executes, installs, writes
// or links anything. The zero-activation invariant (hub/var/integrations/
// current absent) is reported, not changed.
package integration

import (
	"encoding/json"
	"fmt"
	"hub/internal/gitcmd"
	"io"
	"os"
	"path/filepath"
	"strings"

	"hub/internal/gen"
	"hub/internal/manifest"
	"hub/internal/root"
	"hub/internal/upcache"
)

// Precheck is one verified precondition of an activation.
type Precheck struct {
	Name   string `json:"name"`
	OK     bool   `json:"ok"`
	Detail string `json:"detail"`
}

// Step is one ordered activation step. Executed is always false: this command
// is a plan renderer, activation itself is a user-approved action.
type Step struct {
	N                    int    `json:"n"`
	Action               string `json:"action"`
	Command              string `json:"command"`
	Effect               string `json:"effect"`
	Rollback             string `json:"rollback"`
	RequiresUserApproval bool   `json:"requires_user_approval"`
}

// PlanDocument is the machine-readable output of `hub integration plan <id>`.
type PlanDocument struct {
	ID            string            `json:"id"`
	Version       string            `json:"version"`
	Commit        string            `json:"commit"`
	License       string            `json:"license"`
	Adapter       string            `json:"adapter"`
	Status        string            `json:"status"`
	Executed      bool              `json:"executed"`
	Note          string            `json:"note"`
	Generation    string            `json:"generation,omitempty"`
	Preconditions []Precheck        `json:"preconditions"`
	Steps         []Step            `json:"steps"`
	RollbackOrder []string          `json:"rollback_order"`
	Invariants    map[string]string `json:"invariants"`
}

// OverlayDir is where the Hub-side flattened install package (a local git repo
// whose root carries plugin.yaml) is built for a pinned component.
func OverlayDir(r *root.Roots, id, commit string) string {
	short := commit
	if len(short) > 8 {
		short = short[:8]
	}
	return filepath.Join(r.Sys, "var", "integrations", "overlay", id+"-"+short)
}

// gitHead returns the HEAD sha of a git repo, or "" when absent/broken.
// gitHead delegates to the shared wrapper; a failing rev-parse means "no
// head" and is reported as the empty string (callers treat "" as absent).
func gitHead(repo string) string {
	out, err := gitcmd.Run(repo, "rev-parse", "HEAD")
	if err != nil {
		return ""
	}
	return out
}

// stagingGeneration finds the staging generation directory whose lock file
// names this component, returning the directory and its recorded commit.
func stagingGeneration(r *root.Roots, id string) (dir string, commit string) {
	l := gen.ForSys(r.Sys)
	entries, err := os.ReadDir(l.Staging)
	if err != nil {
		return "", ""
	}
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		lock := filepath.Join(l.Staging, e.Name(), "generation.lock.json")
		raw, err := os.ReadFile(lock)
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
			if c.ID == id {
				return filepath.Join(l.Staging, e.Name()), c.Commit
			}
		}
	}
	return "", ""
}

// countSkills counts skills/<name>/SKILL.md entries under a component staging tree.
func countSkills(componentDir string) int {
	if componentDir == "" { // never resolve relative to the process CWD (audit 3A P2-7)
		return 0
	}
	entries, err := os.ReadDir(filepath.Join(componentDir, "skills"))
	if err != nil {
		return 0
	}
	n := 0
	for _, e := range entries {
		if e.IsDir() {
			if st, err := os.Stat(filepath.Join(componentDir, "skills", e.Name(), "SKILL.md")); err == nil && !st.IsDir() {
				n++
			}
		}
	}
	return n
}

// superpowersPreconditions verifies the harness_plugin adapter readiness.
func superpowersPreconditions(r *root.Roots, c manifest.Component) ([]Precheck, string, string) {
	var pre []Precheck
	add := func(name string, ok bool, detail string) {
		pre = append(pre, Precheck{Name: name, OK: ok, Detail: detail})
	}
	res := upcache.Verify(r.Sys, c.Get("id"), c.Get("commit"), c.Get("tree"))
	add("upstream-cache-pin", res.Pass(), fmt.Sprintf("commit=%s tree=%s worktree_clean=%v", res.HeadCommit, res.HeadTree, res.WorktreeClean))

	stagingDir, lockCommit := stagingGeneration(r, c.Get("id"))
	add("staging-generation", stagingDir != "" && lockCommit == c.Get("commit"),
		fmt.Sprintf("dir=%s lock_commit=%s pin=%s", stagingDir, lockCommit, c.Get("commit")))

	var compDir string
	if stagingDir != "" {
		compDir = filepath.Join(stagingDir, c.Get("id"))
	}
	add("manifest-plugin-yaml", compDir != "" && fileExists(filepath.Join(compDir, ".hermes-plugin", "plugin.yaml")),
		filepath.Join(compDir, ".hermes-plugin", "plugin.yaml"))
	add("plugin-entry-init", compDir != "" && fileExists(filepath.Join(compDir, ".hermes-plugin", "__init__.py")),
		filepath.Join(compDir, ".hermes-plugin", "__init__.py"))
	n := countSkills(compDir)
	add("skills-count-15", n == 15, fmt.Sprintf("skills=%d", n))
	tools := filepath.Join(compDir, "skills", "using-superpowers", "references", "hermes-tools.md")
	add("hermes-tools-mapping", compDir != "" && fileExists(tools), tools)

	overlay := OverlayDir(r, c.Get("id"), c.Get("commit"))
	sha := gitHead(overlay)
	add("flattened-overlay-repo", len(sha) == 40, fmt.Sprintf("path=%s head=%s", overlay, sha))
	return pre, stagingDir, overlay
}

// basicMemoryPreconditions verifies the mcp_stdio_process adapter readiness.
func basicMemoryPreconditions(r *root.Roots, c manifest.Component) []Precheck {
	var pre []Precheck
	add := func(name string, ok bool, detail string) {
		pre = append(pre, Precheck{Name: name, OK: ok, Detail: detail})
	}
	res := upcache.Verify(r.Sys, c.Get("id"), c.Get("commit"), c.Get("tree"))
	add("upstream-cache-pin", res.Pass(), fmt.Sprintf("commit=%s tree=%s worktree_clean=%v", res.HeadCommit, res.HeadTree, res.WorktreeClean))

	ver := strings.TrimPrefix(c.Get("version"), "v")
	comp := filepath.Join(r.Sys, "var", "components", c.Get("id")+"-"+ver)
	add("isolated-uv-env", fileExists(filepath.Join(comp, ".venv", "bin", c.Get("id"))), comp+"/.venv/bin/"+c.Get("id"))
	state := filepath.Join(comp, "state")
	add("state-dir", fileExists(filepath.Join(state, "config.json")), state)

	// The markdown SSOT must stay inside shared/knowledge (no second source).
	ssotOK, ssotDetail := false, "config.json unreadable"
	if raw, err := os.ReadFile(filepath.Join(state, "config.json")); err == nil {
		ssotDetail = "no project path under shared/knowledge"
		if strings.Contains(string(raw), filepath.Join("shared", "knowledge")) {
			ssotOK = true
			ssotDetail = "project path under " + filepath.Join("shared", "knowledge")
		}
	}
	add("markdown-ssot-in-shared", ssotOK, ssotDetail)

	home, _ := os.UserHomeDir()
	add("no-second-ssot-in-home", home == "" || !root.ExistsDir(filepath.Join(home, ".basic-memory")), filepath.Join(home, ".basic-memory"))
	return pre
}

func fileExists(p string) bool {
	st, err := os.Stat(p)
	return err == nil && !st.IsDir()
}

// superpowersSteps renders the Hermes plugin activation sequence.
func superpowersSteps(r *root.Roots, c manifest.Component, overlay string) []Step {
	install := fmt.Sprintf("hermes plugins install file://%s --ref <overlay-head-sha>", overlay)
	return []Step{
		{N: 1, Action: "admission check of the flattened package (read-only)",
			Command:  fmt.Sprintf("hermes plugins validate --json %s", overlay),
			Effect:   "Hermes' own gate: manifest, loadable entry, capability probe, security scan",
			Rollback: "none (read-only)", RequiresUserApproval: false},
		{N: 2, Action: "install pinned plugin package, disabled",
			Command:  install + " --no-deps",
			Effect:   "writes the plugin tree under ~/.hermes/plugins/<name>; provenance recorded out-of-tree",
			Rollback: "hermes plugins remove superpowers", RequiresUserApproval: true},
		{N: 3, Action: "enable plugin and start a NEW session",
			Command:  "hermes plugins enable superpowers",
			Effect:   "pre_llm_call bootstrap on the first turn of a new session; Hermes has no post-compaction hook",
			Rollback: "hermes plugins disable superpowers", RequiresUserApproval: true},
		{N: 4, Action: "run the bootstrap canary (see hub/docs/APPROVAL-P4.md)",
			Command:  "bash hub/var/tmp/phase04/sp-canary.sh --live",
			Effect:   "asserts using-superpowers injection and brainstorming-before-code in a real session",
			Rollback: "hermes plugins disable superpowers", RequiresUserApproval: true},
	}
}

// basicMemorySteps renders the MCP STDIO wiring sequence.
func basicMemorySteps(r *root.Roots, c manifest.Component) []Step {
	ver := strings.TrimPrefix(c.Get("version"), "v")
	comp := filepath.Join(r.Sys, "var", "components", c.Get("id")+"-"+ver)
	state := filepath.Join(comp, "state")
	bin := filepath.Join(comp, ".venv", "bin", c.Get("id"))
	add := fmt.Sprintf("hermes mcp add basic-memory --env DISABLE_TELEMETRY=1 FASTMCP_SHOW_SERVER_BANNER=0 HF_HUB_OFFLINE=1 BASIC_MEMORY_CONFIG_DIR=%s --command %s --args mcp --transport stdio", state, bin)
	return []Step{
		{N: 1, Action: "offline STDIO smoke (already proven, re-runnable)",
			Command:  fmt.Sprintf("python3 %s", filepath.Join(r.Sys, "var", "tmp", "phase03", "mcp_stdio_smoke.py")),
			Effect:   "starts the server over pipes, lists tools, calls bm_search; no listener opened",
			Rollback: "none (child process exits)", RequiresUserApproval: false},
		{N: 2, Action: "register the MCP server in Hermes config",
			Command:  add,
			Effect:   "writes mcp_servers.basic-memory into ~/.hermes/config.yaml and probes it live",
			Rollback: "hermes mcp remove basic-memory", RequiresUserApproval: true},
		{N: 3, Action: "verify the wired server from the Harness side",
			Command:  "hermes mcp get basic-memory --probe",
			Effect:   "lists tools through the saved config; bm_search needs an explicit scope argument",
			Rollback: "hermes mcp remove basic-memory", RequiresUserApproval: false},
	}
}

// Plan renders the dry-run activation plan for one manifest component.
// Exit codes: 0 plan rendered, 1 unknown/unadmitted component.
func Plan(r *root.Roots, id string, w io.Writer) int {
	comps, err := Load(r)
	if err != nil {
		fmt.Fprintf(w, "MANIFEST_INVALID: %v\n", err)
		return 1
	}
	var found *manifest.Component
	for i := range comps {
		if comps[i].Get("id") == id {
			found = &comps[i]
			break
		}
	}
	if found == nil {
		fmt.Fprintf(w, "UNKNOWN_COMPONENT: %s (see hub integration list)\n", id)
		return 1
	}
	c := *found
	if c.Get("status") != "admitted" {
		fmt.Fprintf(w, "NOT_ADMITTED: %s status=%s (no activation plan)\n", id, c.Get("status"))
		return 1
	}

	doc := PlanDocument{
		ID:       c.Get("id"),
		Version:  c.Get("version"),
		Commit:   c.Get("commit"),
		License:  c.Get("license"),
		Adapter:  c.Get("adapter"),
		Status:   c.Get("status"),
		Executed: false,
		Note:     "rendered plan; nothing was installed, enabled, linked or written. Activation requires explicit user approval (hub/docs/APPROVAL-P4.md).",
		Invariants: map[string]string{
			"zero_activation": "hub/var/integrations/current must stay absent until the user approves activation",
			"license_boundary": func() string {
				if strings.Contains(c.Get("license"), "AGPL") {
					return "AGPL component: process isolation only, never linked into the hub binary"
				}
				return c.Get("license")
			}(),
		},
	}

	l := gen.ForSys(r.Sys)
	if _, had := l.ReadCurrent(); had {
		doc.Invariants["current_pointer"] = "PRESENT (activation already performed)"
	} else {
		doc.Invariants["current_pointer"] = "ABSENT (expected at end of P0-P4)"
	}

	switch c.Get("adapter") {
	case "harness_plugin":
		pre, stagingDir, overlay := superpowersPreconditions(r, c)
		doc.Generation = filepath.Base(stagingDir)
		doc.Preconditions = pre
		doc.Steps = superpowersSteps(r, c, overlay)
		doc.RollbackOrder = []string{"hermes plugins disable superpowers", "hermes plugins remove superpowers",
			"verify: hermes plugins list --plain --no-bundled matches the pre-activation snapshot"}
	case "mcp_stdio_process":
		doc.Preconditions = basicMemoryPreconditions(r, c)
		doc.Steps = basicMemorySteps(r, c)
		doc.RollbackOrder = []string{"hermes mcp remove basic-memory",
			"verify: hermes mcp list shows no basic-memory entry"}
	default:
		doc.Note = "no activation recipe for adapter=" + c.Get("adapter")
	}

	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	if err := enc.Encode(doc); err != nil {
		fmt.Fprintf(w, "ENCODE_ERROR: %v\n", err)
		return 1
	}
	return 0
}
