package pathsec

import (
	"os"
	"path/filepath"
	"testing"
)

func TestWithin(t *testing.T) {
	cases := []struct {
		child, parent string
		want          bool
	}{
		{"/a/b/c", "/a/b", true},
		{"/a/b", "/a/b", true},
		{"/a", "/a/b", false},
		{"/ab", "/a", false},
		{"/a/../c", "/a", false}, // not cleaned here; Rel cleans
	}
	for _, c := range cases {
		got := Within(filepath.Clean(c.child), filepath.Clean(c.parent))
		if got != c.want {
			t.Errorf("Within(%q,%q)=%v want %v", c.child, c.parent, got, c.want)
		}
	}
}

func TestSafeJoin(t *testing.T) {
	if _, err := SafeJoin("/dom", "../out"); err == nil {
		t.Error("expected reject for ..")
	}
	if _, err := SafeJoin("/dom", "/abs"); err == nil {
		t.Error("expected reject for absolute")
	}
	if _, err := SafeJoin("/dom", "a/../../out"); err == nil {
		t.Error("expected reject for nested ..")
	}
	p, err := SafeJoin("/dom", "a/b/../c.txt")
	if err != nil || p != "/dom/a/c.txt" {
		t.Errorf("SafeJoin=%q,%v", p, err)
	}
}

func TestCheckNoEscape(t *testing.T) {
	dom := t.TempDir()
	// plain new file inside domain: ok
	if err := CheckNoEscape(filepath.Join(dom, "sub", "new.txt"), dom); err != nil {
		t.Errorf("plain path rejected: %v", err)
	}
	// symlink inside domain pointing outside: reject (target exists and not)
	link := filepath.Join(dom, "link-out")
	if err := os.Symlink("/etc", link); err != nil {
		t.Fatal(err)
	}
	if err := CheckNoEscape(filepath.Join(link, "passwd"), dom); err == nil {
		t.Error("expected reject for existing external target")
	}
	if err := CheckNoEscape(filepath.Join(link, "does-not-exist"), dom); err == nil {
		t.Error("expected reject for non-existing target under escaping symlink")
	}
	// directory symlink inside domain to inside domain: ok
	inner := filepath.Join(dom, "inner")
	if err := os.MkdirAll(inner, 0o755); err != nil {
		t.Fatal(err)
	}
	inlink := filepath.Join(dom, "link-in")
	if err := os.Symlink(inner, inlink); err != nil {
		t.Fatal(err)
	}
	if err := CheckNoEscape(filepath.Join(inlink, "f.txt"), dom); err != nil {
		t.Errorf("internal symlink rejected: %v", err)
	}
}

func TestCheckDevice(t *testing.T) {
	dom := t.TempDir() // inside user tree (home device)
	if err := CheckDevice(filepath.Join(dom, "f"), dom); err != nil {
		t.Errorf("same-device rejected: %v", err)
	}
	// /dev/shm is a separate tmpfs device on this host
	const other = "/dev/shm"
	if _, err := os.Stat(other); err != nil {
		t.Skip("no /dev/shm")
	}
	if err := CheckDevice(filepath.Join(other, "x"), dom); err == nil {
		t.Error("expected cross-device rejection for /dev/shm")
	}
}
