package synclayer

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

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
	if err := os.MkdirAll(filepath.Join(r.Sys, "integrations"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(TemplatePathFor(r), []byte(Template), 0o644); err != nil {
		t.Fatal(err)
	}
	return r
}

func TestTemplateCoversEveryRequiredExclusion(t *testing.T) {
	for _, need := range []string{".git/", ".hub/", "hub/var/", "hub/dist/", "hub/etc/",
		"*.db", "*-wal", "*-shm", "index", "cache", "tmp", "*.log", "*.pid", "*.socket", "*.lock"} {
		if !strings.Contains(Template, need) {
			t.Errorf("template is missing %q", need)
		}
	}
}

func TestTemplateIsPortable(t *testing.T) {
	for _, bad := range []string{"/home/", "user", "C:\\", "~"} {
		if strings.Contains(Template, bad) {
			t.Errorf("template contains machine-specific token %q", bad)
		}
	}
}

func TestTemplatePresentAndDescribeIsReadOnly(t *testing.T) {
	r := newRoots(t)
	p := TemplatePathFor(r)
	data, err := os.ReadFile(p)
	if err != nil {
		t.Fatalf("hub init must create %s: %v", p, err)
	}
	if string(data) != Template {
		t.Error("committed template drifted from the built-in contract")
	}
	// a pre-existing .stignore is only surveyed, never touched
	if err := os.MkdirAll(r.Shared, 0o700); err != nil {
		t.Fatal(err)
	}
	st := filepath.Join(r.Shared, ".stignore")
	if err := os.WriteFile(st, []byte(".git/\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	b, err := Describe(r)
	if err != nil {
		t.Fatal(err)
	}
	if len(b.StignoreFiles) != 1 || b.StignoreFiles[0] != "shared/.stignore" {
		t.Errorf("stignore survey=%v", b.StignoreFiles)
	}
	if !b.TemplateFound {
		t.Error("template not found by Describe")
	}
	keep, err := os.ReadFile(st)
	if err != nil || string(keep) != ".git/\n" {
		t.Errorf("Describe modified .stignore: %q %v", keep, err)
	}
	var buf bytes.Buffer
	WriteText(&buf, b)
	if !bytes.Contains(buf.Bytes(), []byte("never sync")) {
		t.Errorf("text render: %s", buf.String())
	}
	if err := WriteJSON(io.Discard, b); err != nil {
		t.Errorf("json render: %v", err)
	}
}
