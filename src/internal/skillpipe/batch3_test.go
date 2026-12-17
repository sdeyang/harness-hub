package skillpipe

// Phase-2 batch-3 regression tests: skill content entering the shared
// domain must pass the shared-content guard (audit 06 M8: machine-local
// absolute paths / host identity reached git + Syncthing through Import).

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestImportRejectsMachineIdentityContent(t *testing.T) {
	r := mkRoots(t)
	src := t.TempDir()
	// The skill body carries the machine-local HUB_ROOT path — the exact
	// token class the MCP hub_shared_write guard rejects.
	dir := mkSkillRet(t, src, "leaky", "config lives at "+r.Root+" on my box")
	_ = dir
	err := Import(r, src, "testbox/hermes/main", false, io.Discard)
	if err == nil {
		t.Fatal("Import must reject content carrying machine-local identity (shared files sync across machines)")
	}
	if !strings.Contains(err.Error(), "machine-local identity") {
		t.Fatalf("error must name the guard, got: %v", err)
	}
	dest := filepath.Join(r.Shared, "agents", "testbox", "hermes", "main", "skills", "leaky")
	if _, statErr := os.Stat(dest); !os.IsNotExist(statErr) {
		t.Fatal("rejected skill must leave no partial residue")
	}
}

func TestImportCleanSkillUnaffectedByGuard(t *testing.T) {
	r := mkRoots(t)
	src := t.TempDir()
	mkSkillRet(t, src, "clean", "relative paths like shared/knowledge/x.md are fine")
	if err := Import(r, src, "testbox/hermes/main", false, io.Discard); err != nil {
		t.Fatalf("clean skill must import: %v", err)
	}
}

func TestAdoptRejectsMachineIdentityContent(t *testing.T) {
	r := mkRoots(t)
	treeSkill(t, r, "testbox/hermes/agent-a", "leaky", "home dir is "+r.Root)
	_, err := Adopt(r, "testbox/hermes/agent-a", "leaky", "testbox/hermes/agent-b", false, io.Discard)
	if err == nil {
		t.Fatal("Adopt must reject content carrying machine-local identity")
	}
	dst := filepath.Join(r.Shared, "agents", "testbox", "hermes", "agent-b", "skills", "leaky")
	if _, statErr := os.Stat(dst); !os.IsNotExist(statErr) {
		t.Fatal("rejected adopt must leave no residue")
	}
}
