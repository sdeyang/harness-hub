package memseal

import (
	"os"
	"path/filepath"
	"testing"

	"hub/internal/root"
)

func mkRoot(t *testing.T) *root.Roots {
	t.Helper()
	base := t.TempDir()
	for _, d := range []string{"hub/var", "shared/memory", "projects"} {
		if err := os.MkdirAll(filepath.Join(base, d), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	return &root.Roots{Root: base, Sys: filepath.Join(base, "hub"), Shared: filepath.Join(base, "shared"), Projects: filepath.Join(base, "projects")}
}

func writeMem(t *testing.T, r *root.Roots, name, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(r.Shared, "memory", name), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestSealAndVerify(t *testing.T) {
	r := mkRoot(t)
	writeMem(t, r, "a.md", "alpha")
	writeMem(t, r, "b.md", "beta")

	rec, err := Seal(r)
	if err != nil {
		t.Fatal(err)
	}
	if rec.Count != 2 || len(rec.Entries) != 2 || rec.RootDigest == "" {
		t.Fatalf("unexpected record: %+v", rec)
	}
	if _, err := os.Stat(SealPath(r)); err != nil {
		t.Fatalf("seal record not written: %v", err)
	}
	_, drift, err := Verify(r)
	if err != nil {
		t.Fatal(err)
	}
	if len(drift) != 0 {
		t.Fatalf("unexpected drift: %v", drift)
	}
}

func TestVerifyDetectsChange(t *testing.T) {
	r := mkRoot(t)
	writeMem(t, r, "a.md", "alpha")
	if _, err := Seal(r); err != nil {
		t.Fatal(err)
	}
	writeMem(t, r, "a.md", "alpha-changed")
	_, drift, err := Verify(r)
	if err != nil {
		t.Fatal(err)
	}
	if len(drift) != 1 {
		t.Fatalf("want 1 drift, got %v", drift)
	}
}

func TestVerifyDetectsAddAndRemove(t *testing.T) {
	r := mkRoot(t)
	writeMem(t, r, "a.md", "alpha")
	writeMem(t, r, "b.md", "beta")
	if _, err := Seal(r); err != nil {
		t.Fatal(err)
	}
	os.Remove(filepath.Join(r.Shared, "memory", "b.md"))
	writeMem(t, r, "c.md", "gamma")
	_, drift, err := Verify(r)
	if err != nil {
		t.Fatal(err)
	}
	if len(drift) != 2 {
		t.Fatalf("want 2 drift (added+missing), got %v", drift)
	}
}

func TestVerifyNoRecord(t *testing.T) {
	r := mkRoot(t)
	_, _, err := Verify(r)
	if err == nil {
		t.Fatal("want error when no seal record")
	}
}

func TestSealDoesNotTouchShared(t *testing.T) {
	r := mkRoot(t)
	writeMem(t, r, "a.md", "alpha")
	before, err := os.ReadFile(filepath.Join(r.Shared, "memory", "a.md"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Seal(r); err != nil {
		t.Fatal(err)
	}
	after, err := os.ReadFile(filepath.Join(r.Shared, "memory", "a.md"))
	if err != nil {
		t.Fatal(err)
	}
	if string(before) != string(after) {
		t.Fatal("seal mutated shared/memory")
	}
	// seal record must live under hub/var, never inside shared/
	if _, err := os.Stat(filepath.Join(r.Shared, "memory-seal.json")); err == nil {
		t.Fatal("seal record leaked into shared/")
	}
}
