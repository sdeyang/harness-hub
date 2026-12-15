package machine

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"testing"

	"hub/internal/config"
	"hub/internal/hubinit"
	"hub/internal/root"
)

func newRoots(t *testing.T) *root.Roots {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("HUB_ROOT", "")
	base := t.TempDir()
	if err := os.MkdirAll(filepath.Join(base, "hub"), 0o755); err != nil {
		t.Fatal(err)
	}
	r, err := root.ResolveRoot(base)
	if err != nil {
		t.Fatal(err)
	}
	if err := hubinit.Run(r, io.Discard, false); err != nil {
		t.Fatal(err)
	}
	return r
}

func TestCollectReportsIdentityAndRepos(t *testing.T) {
	r := newRoots(t)
	st, err := Collect(r)
	if err != nil {
		t.Fatal(err)
	}
	if !config.ValidMachineID(st.MachineID) {
		t.Errorf("machine_id=%q", st.MachineID)
	}
	if st.MachineConfigTracked {
		t.Error("etc/machine.toml must not be tracked by git")
	}
	names := map[string]bool{}
	for _, rp := range st.Repos {
		names[rp.Name] = true
		if rp.Head == "" {
			t.Errorf("repo %s has no head", rp.Name)
		}
	}
	if !names["hub"] || !names["shared"] {
		t.Errorf("repos=%v", names)
	}
	if st.Generation.Current != "ABSENT" {
		t.Errorf("generation=%+v (zero-activation invariant)", st.Generation)
	}
	if st.Domains.Shared != r.Shared {
		t.Errorf("domains=%+v", st.Domains)
	}
}

func TestTwoRootsHaveDifferentMachineIDs(t *testing.T) {
	a, b := newRoots(t), newRoots(t)
	sa, _ := Collect(a)
	sb, _ := Collect(b)
	if sa.MachineID == sb.MachineID {
		t.Fatalf("simulated peers share a machine-id: %s", sa.MachineID)
	}
}

func TestWriteJSONAndText(t *testing.T) {
	r := newRoots(t)
	st, err := Collect(r)
	if err != nil {
		t.Fatal(err)
	}
	var jb bytes.Buffer
	if err := Write(&jb, st, true); err != nil {
		t.Fatal(err)
	}
	var back Status
	if err := json.Unmarshal(jb.Bytes(), &back); err != nil {
		t.Fatalf("json not parseable: %v", err)
	}
	if back.MachineID != st.MachineID {
		t.Errorf("roundtrip mismatch")
	}
	var tb bytes.Buffer
	if err := Write(&tb, st, false); err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(tb.Bytes(), []byte("machine_id="+st.MachineID)) {
		t.Errorf("text output: %s", tb.String())
	}
}
