package doctor

// Phase-3 3C batch9 (R-05): doctor.Run is being split by check domain.
// This snapshot pins the EXACT check-name sequence and statuses so any
// reordering, renaming, or status drift fails the suite (the real-root twin
// of this baseline is 27 PASS + 2 WARN, rc=1).
//
// Note: the domain trio (hub/shared/projects) used to iterate a Go map, so
// its relative order was RANDOM per run; the split pins it deterministically
// in hub/shared/projects order. Everything else must stay byte-order stable.

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

var goldenHealthy = []string{
	"root/pass",
	"hub-domain/pass", "shared-domain/pass", "projects-domain/pass",
	"shared-perm/pass",
	"root-not-git/pass",
	"repo-boundary/pass", "repo-boundary/pass",
	"machine-id/pass",
	"xdg-config/pass",
	"hub-config/pass",
	"dist-binary/pass",
	"bin-symlink/pass",
	"gitignore-hub/pass", "gitignore-shared/pass",
	"tmp-orphans/pass",
	"knowledge-index/pass",
	"second-ssot/pass",
	"superpowers-readiness/pass",
	"session-shards/pass", "cas-blobs/pass", "sync-boundary/pass",
	"update-lock/pass", "staging-integrity/pass", "generation-consistency/pass",
	"backup-availability/pass",
}

func TestCheckSequenceSnapshot(t *testing.T) {
	r := setupHealthy(t)
	var buf bytes.Buffer
	code := Run(r, false, true, &buf)
	var payload struct {
		Exit   int     `json:"exit"`
		Checks []Check `json:"checks"`
	}
	if err := json.Unmarshal(buf.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	got := make([]string, 0, len(payload.Checks))
	for _, c := range payload.Checks {
		got = append(got, c.Name+"/"+c.Status)
	}
	if strings.Join(got, ",") != strings.Join(goldenHealthy, ",") {
		t.Fatalf("check sequence drifted:\ngot  =%s\nwant =%s", strings.Join(got, ","), strings.Join(goldenHealthy, ","))
	}
	if code != 0 {
		t.Fatalf("exit=%d want 0", code)
	}
}
