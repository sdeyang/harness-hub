package doctor

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"hub/internal/config"
	"hub/internal/hubinit"
	"hub/internal/root"
)

func setupHealthy(t *testing.T) *root.Roots {
	t.Helper()
	hubRoot := t.TempDir()
	if err := os.MkdirAll(filepath.Join(hubRoot, "hub"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", t.TempDir())
	t.Setenv("HUB_ROOT", "")
	r, err := root.ResolveRoot(hubRoot)
	if err != nil {
		t.Fatal(err)
	}
	if err := hubinit.Run(r, os.Stdout, false); err != nil {
		t.Fatal(err)
	}
	// dist binary present => healthy
	dist := filepath.Join(r.Sys, "dist", "bin")
	if err := os.MkdirAll(dist, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dist, "hub"), []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return r
}

func parseExit(t *testing.T, out string) (int, []Check) {
	t.Helper()
	var payload struct {
		Exit   int     `json:"exit"`
		Checks []Check `json:"checks"`
	}
	if err := json.Unmarshal([]byte(out), &payload); err != nil {
		t.Fatalf("json parse: %v\n%s", err, out)
	}
	return payload.Exit, payload.Checks
}

func TestHealthyExit0(t *testing.T) {
	r := setupHealthy(t)
	var buf bytes.Buffer
	if code := Run(r, false, true, &buf); code != 0 {
		t.Fatalf("healthy doctor exit=%d\n%s", code, buf.String())
	}
	exit, checks := parseExit(t, buf.String())
	if exit != 0 || len(checks) < 10 {
		t.Errorf("exit=%d checks=%d", exit, len(checks))
	}
}

func TestPermDriftExit1AndFix(t *testing.T) {
	r := setupHealthy(t)
	if err := os.Chmod(r.Shared, 0o755); err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if code := Run(r, false, true, &buf); code != 1 {
		t.Fatalf("perm drift exit=%d want 1\n%s", code, buf.String())
	}
	if code := Run(r, true, true, &buf); code != 0 {
		t.Fatalf("after --fix exit=%d want 0\n%s", code, buf.String())
	}
	if st, _ := os.Stat(r.Shared); st.Mode().Perm() != 0o700 {
		t.Errorf("shared perms=%o want 700 after fix", st.Mode().Perm())
	}
}

func TestMissingMachineIDExit2(t *testing.T) {
	r := setupHealthy(t)
	if err := os.Remove(config.MachinePath(r.Sys)); err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	code := Run(r, false, true, &buf)
	if code != 2 {
		t.Fatalf("missing machine.toml exit=%d want 2\n%s", code, buf.String())
	}
	_, checks := parseExit(t, buf.String())
	found := false
	for _, c := range checks {
		if c.Name == "machine-id" && c.Status == "fail" {
			found = true
		}
	}
	if !found {
		t.Error("machine-id check did not fail")
	}
}

func TestTextOutputHasResultLine(t *testing.T) {
	r := setupHealthy(t)
	var buf bytes.Buffer
	Run(r, false, false, &buf)
	if !strings.Contains(buf.String(), "RESULT exit=0") {
		t.Errorf("text output:\n%s", buf.String())
	}
}
