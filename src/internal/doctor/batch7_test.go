package doctor

// Phase-2 batch-7 regression test (audit 03 D5): the package documented
// "All read-only" wrote a probe file (.p6-write-test) into hub/var/backup —
// amplified via status and hub_doctor, racing concurrent runs and polluting
// gc's backup statistics.

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBackupProbeIsReadOnly(t *testing.T) {
	r := setupHealthy(t)
	backup := filepath.Join(r.Sys, "var", "backup")
	if err := os.Chmod(backup, 0o555); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(backup, 0o755)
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
	var found bool
	for _, c := range payload.Checks {
		if c.Name != "backup-availability" {
			continue
		}
		found = true
		if c.Status == "pass" {
			t.Fatalf("read-only backup dir reported pass: %q", c.Detail)
		}
		if strings.Contains(c.Detail, ".p6-write-test") {
			t.Fatalf("D5: the read-only doctor writes %q into the rollback-evidence dir: %q", ".p6-write-test", c.Detail)
		}
	}
	if !found {
		t.Fatal("backup-availability check missing")
	}
	ents, err := os.ReadDir(backup)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range ents {
		if strings.HasPrefix(e.Name(), ".p6") {
			t.Fatalf("probe residue in backup dir: %s", e.Name())
		}
	}
}
