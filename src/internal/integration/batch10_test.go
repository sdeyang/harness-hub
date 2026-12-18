package integration

// Phase-3 3E batch10 (P2-7): with no staging generation the component dir is
// empty, and countSkills("") resolved "skills" RELATIVE TO THE PROCESS CWD —
// a stray ./skills tree (15 SKILL.md) produced a fake pass. Empty component
// dir must never touch the CWD.

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"hub/internal/gen"
	"hub/internal/root"
)

// bareManifestRoot: manifest admits superpowers, no staging generation, so
// the plan resolves compDir == "" (the CWD-leak path of audit 3A P2-7).
func bareManifestRoot(t *testing.T) *root.Roots {
	t.Helper()
	hubRoot := t.TempDir()
	if err := os.MkdirAll(filepath.Join(hubRoot, "hub"), 0o755); err != nil {
		t.Fatal(err)
	}
	r, err := root.ResolveRoot(hubRoot)
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range []string{r.Sys, r.Shared, r.Projects} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.MkdirAll(filepath.Join(r.Sys, "integrations"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(ManifestPath(r), []byte(planManifest), 0o644); err != nil {
		t.Fatal(err)
	}
	l := gen.ForSys(r.Sys)
	if err := l.Ensure(); err != nil {
		t.Fatal(err)
	}
	return r
}

func TestPlanEmptyCompDirIgnoresCWD(t *testing.T) {
	r := bareManifestRoot(t) // manifest admits superpowers, NO staging -> compDir == ""
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	decoy := t.TempDir()
	skills := filepath.Join(decoy, "skills")
	for i := 0; i < 15; i++ {
		d := filepath.Join(skills, "sk"+string(rune('a'+i)))
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(d, "SKILL.md"), []byte("---\nname: x\n---\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Chdir(decoy); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(cwd) })

	var buf bytes.Buffer
	Plan(r, "superpowers", &buf)
	out := buf.String()
	var plan struct {
		Preconditions []struct {
			Name   string `json:"name"`
			OK     bool   `json:"ok"`
			Detail string `json:"detail"`
		} `json:"preconditions"`
	}
	if err := json.Unmarshal(buf.Bytes(), &plan); err != nil {
		t.Fatalf("plan not json: %v\n%s", err, out)
	}
	found := false
	for _, c := range plan.Preconditions {
		if c.Name == "skills-count-15" {
			found = true
			if c.OK || c.Detail != "skills=0" {
				t.Fatalf("plan read the process CWD for skills count: %+v", c)
			}
		}
	}
	if !found {
		t.Fatalf("skills-count-15 check missing:\n%s", out)
	}
}
