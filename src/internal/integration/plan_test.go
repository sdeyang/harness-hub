package integration

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"hub/internal/gen"
	"hub/internal/root"
)

const planManifest = `[[component]]
id = "superpowers"
repo = "obra/superpowers"
source_type = "git"
version = "v7.1.0"
commit = "522986dabe61efd8bee711a6ffe30df679cf6195"
tree = "b8e2f53fa53e93aa5e7c6372770a9ad97ec6cf33"
archive_sha256 = "not_applicable"
license = "MIT"
role = "agent-development-methodology"
status = "admitted"
update_channel = "stable"
adapter = "harness_plugin"
component_type = "harness_plugin"
supported_harnesses = ["hermes"]
bootstrap_contract = "pre_llm_call first-turn injection"
required_tests = ["skills-count-15"]
verified_at = "2026-12-12"

[[component]]
id = "cognee"
repo = "topoteretes/cognee"
source_type = "git"
version = "v1.6.12"
commit = "ceca6179974e606842d07c1c8f3d09a676303f78"
archive_sha256 = "not_applicable"
license = "Apache-2.0"
role = "experimental-knowledge-graph"
status = "experimental"
update_channel = "stable"
adapter = "not-admitted"
component_type = "knowledge_backend"
supported_harnesses = []
bootstrap_contract = "not admitted"
required_tests = ["re-verify-before-admission"]
verified_at = "2026-12-12"
`

func planRoot(t *testing.T) *root.Roots {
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
	// staging generation with a full superpowers component tree
	staging := filepath.Join(l.Staging, "gen1")
	comp := filepath.Join(staging, "superpowers")
	if err := os.MkdirAll(filepath.Join(comp, ".hermes-plugin"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(comp, ".hermes-plugin", "plugin.yaml"),
		[]byte("name: superpowers\nversion: 7.1.0\nprovides_hooks: [pre_llm_call]\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(comp, ".hermes-plugin", "__init__.py"), []byte("def register(ctx):\n    pass\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 15; i++ {
		name := "skill" + string(rune('a'+i))
		dir := filepath.Join(comp, "skills", name)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte("---\ndescription: d\n---\nbody\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	tools := filepath.Join(comp, "skills", "using-superpowers", "references")
	if err := os.MkdirAll(tools, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tools, "hermes-tools.md"), []byte("mapping\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	lock := `{
  "generation": "gen1",
  "components": [{"id": "superpowers", "commit": "522986dabe61efd8bee711a6ffe30df679cf6195"}]
}`
	if err := os.WriteFile(filepath.Join(staging, "generation.lock.json"), []byte(lock), 0o644); err != nil {
		t.Fatal(err)
	}
	return r
}

func snapshotTree(t *testing.T, dir string) string {
	t.Helper()
	var b bytes.Buffer
	filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		b.WriteString(strings.TrimPrefix(p, dir) + "\n")
		return nil
	})
	return b.String()
}

func TestPlanRendersWithoutSideEffects(t *testing.T) {
	r := planRoot(t)
	before := snapshotTree(t, filepath.Join(r.Sys, "var"))

	var out bytes.Buffer
	if rc := Plan(r, "superpowers", &out); rc != 0 {
		t.Fatalf("plan rc=%d out=%s", rc, out.String())
	}
	var doc PlanDocument
	if err := json.Unmarshal(out.Bytes(), &doc); err != nil {
		t.Fatalf("plan output is not valid JSON: %v\n%s", err, out.String())
	}
	if doc.Executed {
		t.Error("plan must report executed=false")
	}
	if doc.Commit != "522986dabe61efd8bee711a6ffe30df679cf6195" {
		t.Errorf("commit not taken from manifest: %q", doc.Commit)
	}
	if doc.Generation != "gen1" {
		t.Errorf("generation=%q want gen1", doc.Generation)
	}
	if doc.Invariants["current_pointer"] != "ABSENT (expected at end of P0-P4)" {
		t.Errorf("current pointer invariant: %q", doc.Invariants["current_pointer"])
	}
	have := map[string]bool{}
	for _, p := range doc.Preconditions {
		have[p.Name] = p.OK
	}
	for _, name := range []string{"staging-generation", "manifest-plugin-yaml", "plugin-entry-init", "skills-count-15", "hermes-tools-mapping"} {
		if !have[name] {
			t.Errorf("precondition %s should be satisfied", name)
		}
	}
	if have["upstream-cache-pin"] {
		t.Error("upstream-cache-pin must be false in this fixture (no cache dir)")
	}
	if len(doc.Steps) == 0 {
		t.Fatal("no steps rendered")
	}
	for _, s := range doc.Steps {
		if s.N == 0 || s.Command == "" {
			t.Errorf("malformed step: %+v", s)
		}
	}
	// side effects: nothing may be created, and the current pointer must stay absent
	after := snapshotTree(t, filepath.Join(r.Sys, "var"))
	if before != after {
		t.Errorf("plan mutated the var tree:\nbefore:\n%s\nafter:\n%s", before, after)
	}
	if _, had := gen.ForSys(r.Sys).ReadCurrent(); had {
		t.Error("plan must not create the current pointer")
	}
	if _, err := os.Stat(OverlayDir(r, "superpowers", "522986dabe61efd8bee711a6ffe30df679cf6195")); !os.IsNotExist(err) {
		t.Error("plan must not build the overlay repo")
	}
}

func TestPlanRejectsUnknownAndUnadmitted(t *testing.T) {
	r := planRoot(t)
	var out bytes.Buffer
	if rc := Plan(r, "nope", &out); rc != 1 || !strings.Contains(out.String(), "UNKNOWN_COMPONENT") {
		t.Fatalf("unknown id: rc=%d out=%s", rc, out.String())
	}
	out.Reset()
	if rc := Plan(r, "cognee", &out); rc != 1 || !strings.Contains(out.String(), "NOT_ADMITTED") {
		t.Fatalf("unadmitted id: rc=%d out=%s", rc, out.String())
	}
}
