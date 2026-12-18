package doctor

// Phase-3 3C batch9 (P2-A3 / audit 03 D6 carryover): the project-repo loop's
// stray-directory guard was dead code — !existsDir(project.toml) is always
// true (project.toml is a FILE, existsDir requires a directory), so the &&
// chain could never fire and every stray directory under projects/ produced
// a false "has no repo/.git" WARN. Fix: skip directories without a
// project.toml file.

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestStrayProjectsDirIgnored(t *testing.T) {
	r := setupHealthy(t)
	if err := os.MkdirAll(filepath.Join(r.Projects, "notes-scratch"), 0o755); err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	Run(r, false, true, &buf)
	var payload struct {
		Checks []Check `json:"checks"`
	}
	if err := json.Unmarshal(buf.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	for _, c := range payload.Checks {
		if c.Name == "project-repo" && strings.Contains(c.Detail, "notes-scratch") {
			t.Fatalf("stray directory (no project.toml) produced a project-repo check: %+v", c)
		}
	}
}
