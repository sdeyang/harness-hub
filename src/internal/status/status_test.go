package status

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"hub/internal/config"
	"hub/internal/hubinit"
	"hub/internal/kbindex"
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

func TestCollectSummaryFields(t *testing.T) {
	r := newRoots(t)
	p := filepath.Join(r.Shared, "knowledge", "s1.md")
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte("# S1\nstatus probe doc.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := kbindex.Index(r, true); err != nil {
		t.Fatal(err)
	}

	s, err := Collect(r)
	if err != nil {
		t.Fatal(err)
	}
	if !config.ValidMachineID(s.MachineID) {
		t.Errorf("machine_id=%q", s.MachineID)
	}
	if s.Root != r.Root || s.RootSource != r.Source {
		t.Errorf("root=%s source=%s, want fixture roots", s.Root, s.RootSource)
	}
	names := map[string]RepoState{}
	for _, rp := range s.Repos {
		names[rp.Name] = rp
	}
	if _, ok := names["hub"]; !ok {
		t.Error("hub repo missing from summary")
	}
	if _, ok := names["shared"]; !ok {
		t.Error("shared repo missing from summary")
	}
	for n, rp := range names {
		if rp.Head == "" {
			t.Errorf("repo %s head empty", n)
		}
		if rp.Porcelain < 0 {
			t.Errorf("repo %s porcelain=%d (git failed)", n, rp.Porcelain)
		}
	}
	if s.Generation.Current != "ABSENT" {
		t.Errorf("generation=%+v, fresh fixture must be zero-activation", s.Generation)
	}
	if !s.Index.Present || s.Index.Total < 1 {
		t.Errorf("index=%+v, want present with >=1 doc", s.Index)
	}
	if s.Index.Domains["knowledge"] < 1 {
		t.Errorf("index domains=%v, want knowledge>=1", s.Index.Domains)
	}
	if s.DoctorExit > 1 {
		t.Errorf("doctor_exit=%d, fresh fixture must not be blocking", s.DoctorExit)
	}
	if s.Healthy != (s.DoctorExit <= 1) {
		t.Errorf("healthy=%v inconsistent with doctor_exit=%d", s.Healthy, s.DoctorExit)
	}
}

func TestIndexAbsentIsNotAnError(t *testing.T) {
	r := newRoots(t)
	s, err := Collect(r)
	if err != nil {
		t.Fatal(err)
	}
	if s.Index.Present {
		t.Errorf("fresh fixture has no built index, present=true")
	}
	if s.Index.Total != 0 || len(s.Index.Domains) != 0 {
		t.Errorf("absent index must render as empty: %+v", s.Index)
	}
}

func TestWriteJSONAndText(t *testing.T) {
	r := newRoots(t)
	s, err := Collect(r)
	if err != nil {
		t.Fatal(err)
	}
	var jb bytes.Buffer
	if err := Write(&jb, s, true); err != nil {
		t.Fatal(err)
	}
	var back Summary
	if err := json.Unmarshal(jb.Bytes(), &back); err != nil {
		t.Fatalf("json not parseable: %v", err)
	}
	if back.MachineID != s.MachineID || back.Healthy != s.Healthy {
		t.Error("json roundtrip mismatch")
	}
	var tb bytes.Buffer
	if err := Write(&tb, s, false); err != nil {
		t.Fatal(err)
	}
	out := tb.String()
	for _, want := range []string{"machine_id=" + s.MachineID, "doctor: exit=", "RESULT "} {
		if !strings.Contains(out, want) {
			t.Errorf("text output missing %q:\n%s", want, out)
		}
	}
}
