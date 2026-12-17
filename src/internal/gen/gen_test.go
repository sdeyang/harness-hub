package gen

import (
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
)

func newLayout(t *testing.T) Layout {
	t.Helper()
	l := ForSys(t.TempDir())
	if err := l.Ensure(); err != nil {
		t.Fatalf("ensure: %v", err)
	}
	return l
}

func TestActivateAtomicVisibility(t *testing.T) {
	l := newLayout(t)
	a := filepath.Join(l.Releases, "genA")
	b := filepath.Join(l.Releases, "genB")
	for _, d := range []string{a, b} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	// Concurrent switchers A<->B while a reader samples: the link must
	// always resolve to an existing directory (never missing, never partial).
	// Seed the pointer first: the invariant is about switches, not boot.
	if err := l.Activate(a); err != nil {
		t.Fatal(err)
	}
	stop := make(chan struct{})
	var wwg sync.WaitGroup
	var rwg sync.WaitGroup
	var seen sync.Map // target -> true
	for i := 0; i < 4; i++ {
		wwg.Add(1)
		go func(i int) {
			defer wwg.Done()
			for j := 0; j < 200; j++ {
				target := a
				if (i+j)%2 == 0 {
					target = b
				}
				if err := l.Activate(target); err != nil {
					t.Errorf("activate: %v", err)
					return
				}
			}
		}(i)
	}
	rwg.Add(1)
	go func() {
		defer rwg.Done()
		for {
			select {
			case <-stop:
				return
			default:
			}
			tgt, had := l.ReadCurrent()
			if !had {
				t.Errorf("current link momentarily missing")
				return
			}
			if tgt != a && tgt != b {
				t.Errorf("current resolves to unexpected %q", tgt)
				return
			}
			if _, err := os.Stat(tgt); err != nil {
				t.Errorf("current points at missing dir %q: %v", tgt, err)
				return
			}
			seen.Store(tgt, true)
		}
	}()
	wwg.Wait()
	close(stop)
	rwg.Wait()
}

func TestTryActivateFailureKeepsPointer(t *testing.T) {
	l := newLayout(t)
	good := filepath.Join(l.Releases, "good")
	bad := filepath.Join(l.Releases, "bad")
	for _, d := range []string{good, bad} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := l.Activate(good); err != nil {
		t.Fatal(err)
	}
	err := l.TryActivate(bad, func() error { return errors.New("tests failed") })
	if err == nil {
		t.Fatal("expected error from failing health check")
	}
	cur, _ := l.ReadCurrent()
	if cur != good {
		t.Fatalf("pointer changed on failure: %q != %q", cur, good)
	}
	// success path switches
	if err := l.TryActivate(bad, func() error { return nil }); err != nil {
		t.Fatal(err)
	}
	cur, _ = l.ReadCurrent()
	if cur != bad {
		t.Fatalf("pointer not switched on success: %q", cur)
	}
}

func TestInterruptedActivationLeavesSweepableTemp(t *testing.T) {
	// Simulate a crash between symlink and rename by creating the temp
	// link manually, then verify sweep cleans it and current is untouched.
	l := newLayout(t)
	// Activate now validates the target exists (audit 06 M4).
	if err := os.MkdirAll(filepath.Join(l.Releases, "x"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := l.Activate(filepath.Join(l.Releases, "x")); err != nil {
		t.Fatal(err)
	}
	before, _ := l.ReadCurrent()
	orphan := filepath.Join(l.Integrations, ".tmp-current-deadbeef")
	if err := os.Symlink(filepath.Join(l.Releases, "y"), orphan); err != nil {
		t.Fatal(err)
	}
	n, err := l.SweepOrphanLinkTemp()
	if err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("swept %d, want 1", n)
	}
	after, _ := l.ReadCurrent()
	if after != before {
		t.Fatalf("current changed by sweep: %q -> %q", before, after)
	}
	if _, err := os.Lstat(orphan); !os.IsNotExist(err) {
		t.Fatal("orphan not removed")
	}
}

func TestDeactivate(t *testing.T) {
	l := newLayout(t)
	// Activate now validates the target exists (audit 06 M4).
	if err := os.MkdirAll(filepath.Join(l.Releases, "z"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := l.Activate(filepath.Join(l.Releases, "z")); err != nil {
		t.Fatal(err)
	}
	if err := l.Deactivate(); err != nil {
		t.Fatal(err)
	}
	if _, had := l.ReadCurrent(); had {
		t.Fatal("current still present after deactivate")
	}
	// idempotent
	if err := l.Deactivate(); err != nil {
		t.Fatalf("deactivate idempotent: %v", err)
	}
	// refuses non-symlink
	f := filepath.Join(l.Integrations, "current")
	if err := os.WriteFile(f, []byte("not a link"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := l.Deactivate(); err == nil {
		t.Fatal("expected refusal on non-symlink current")
	}
}
