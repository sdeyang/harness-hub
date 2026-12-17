package doctor

// Phase-2 batch-6 regression tests (audit 03 D2): "absent" and "unreadable"
// are systematically conflated — integrity checks go GREEN on directories
// they cannot read, and one remediation hint points at a destructive
// re-init of an existing repository.

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"hub/internal/session"
)

func chmod6Restore(t *testing.T, dir string, mode os.FileMode) {
	t.Helper()
	if err := os.Chmod(dir, mode); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(dir, 0o755) })
}

func checkOf(t *testing.T, out bytes.Buffer, name string) (status, detail string) {
	t.Helper()
	var payload struct {
		Checks []struct {
			Name   string `json:"name"`
			Status string `json:"status"`
			Detail string `json:"detail"`
		} `json:"checks"`
	}
	if err := json.Unmarshal(out.Bytes(), &payload); err != nil {
		t.Fatalf("json doctor output: %v\n%s", err, out.String())
	}
	for _, c := range payload.Checks {
		if c.Name == name {
			return c.Status, c.Detail
		}
	}
	t.Fatalf("check %q missing from output", name)
	return "", ""
}

func TestUnreadableStagingNotFakePass(t *testing.T) {
	r := setupHealthy(t)
	staging := filepath.Join(r.Sys, "var", "integrations", "staging")
	if err := os.MkdirAll(filepath.Join(staging, "gen-1"), 0o700); err != nil {
		t.Fatal(err)
	}
	chmod6Restore(t, staging, 0o000)
	var out bytes.Buffer
	Run(r, false, true, &out)
	status, detail := checkOf(t, out, "staging-integrity")
	if status == "pass" {
		t.Fatalf("D2: unreadable staging dir reported pass (%q) — integrity check green on a tree it cannot read", detail)
	}
	if !strings.Contains(detail, "unreadable") {
		t.Fatalf("detail must say unreadable: %q", detail)
	}
}

func TestUnreadableSessionsNotFakePass(t *testing.T) {
	r := setupHealthy(t)
	base := session.SessionsRoot(r)
	if err := os.MkdirAll(filepath.Join(base, "hermes"), 0o700); err != nil {
		t.Fatal(err)
	}
	chmod6Restore(t, base, 0o000)
	var out bytes.Buffer
	Run(r, false, true, &out)
	status, detail := checkOf(t, out, "session-shards")
	if status == "pass" {
		t.Fatalf("D2: unreadable sessions root reported pass (%q)", detail)
	}
	if !strings.Contains(detail, "unreadable") {
		t.Fatalf("detail must say unreadable: %q", detail)
	}
}

func TestRepoBoundaryUnreadableNoDangerousHint(t *testing.T) {
	r := setupHealthy(t)
	chmod6Restore(t, r.Shared, 0o000)
	var out bytes.Buffer
	Run(r, false, true, &out)
	var payload struct {
		Checks []struct {
			Name   string `json:"name"`
			Status string `json:"status"`
			Detail string `json:"detail"`
		} `json:"checks"`
	}
	if err := json.Unmarshal(out.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	var sharedSeen bool
	for _, c := range payload.Checks {
		if c.Name != "repo-boundary" {
			continue
		}
		if strings.Contains(c.Detail, "run hub init") {
			t.Fatalf("D2: unreadable shared/ advised 'run hub init' — re-init of an EXISTING repo is a data-risk instruction: %q", c.Detail)
		}
		if strings.Contains(c.Detail, r.Shared) {
			sharedSeen = true
			if c.Status == "pass" {
				t.Fatalf("D2: unreadable shared/ reported pass: %q", c.Detail)
			}
			if !strings.Contains(c.Detail, "unreadable") {
				t.Fatalf("detail must say unreadable: %q", c.Detail)
			}
		}
	}
	if !sharedSeen {
		t.Fatal("no repo-boundary entry for shared/.git")
	}
}

func TestTmpOrphanUnreadableNotFakePass(t *testing.T) {
	r := setupHealthy(t)
	sub := filepath.Join(r.Sys, "var", "tmp", "sealed-sub")
	if err := os.MkdirAll(sub, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sub, ".tmp-hidden"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	chmod6Restore(t, sub, 0o000)
	var out bytes.Buffer
	Run(r, false, true, &out)
	status, detail := checkOf(t, out, "tmp-orphans")
	if status == "pass" {
		t.Fatalf("D2: unreadable dir inside sweep root reported pass (%q) — hidden .tmp-* invisible", detail)
	}
}
