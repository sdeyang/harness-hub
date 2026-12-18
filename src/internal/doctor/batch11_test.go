package doctor

// Phase-3 3F batch11 (R-13, C 类,用户授权): doctor --fix mutates shared
// perms, the ~/.local/bin symlink and hub/var/tmp sweeps. While an update
// transaction holds its lock, those mutations must be skipped, not raced.

import (
	"bytes"
	"os"
	"strings"
	"testing"

	"hub/internal/uplock"
)

func TestFixSkippedWhileUpdateLockHeld(t *testing.T) {
	r := setupHealthy(t)
	if err := os.Chmod(r.Shared, 0o755); err != nil { // drift that --fix repairs
		t.Fatal(err)
	}
	l, err := uplock.Acquire(r.Sys, "stage")
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	Run(r, true, false, &buf)
	st, err := os.Stat(r.Shared)
	if err != nil {
		t.Fatal(err)
	}
	if st.Mode().Perm() == 0o700 {
		l.Release()
		t.Fatal("--fix mutated shared perms while the update lock was held")
	}
	if !strings.Contains(buf.String(), "fix-lock-coordination") {
		t.Fatalf("coordination warning missing:\n%s", buf.String())
	}
	// control: after release, --fix repairs as before
	l.Release()
	var buf2 bytes.Buffer
	Run(r, true, false, &buf2)
	if st, err := os.Stat(r.Shared); err != nil || st.Mode().Perm() != 0o700 {
		t.Fatalf("--fix must repair once the lock is released (mode=%o err=%v)", st.Mode().Perm(), err)
	}
	if strings.Contains(buf2.String(), "fix-lock-coordination") {
		t.Fatal("coordination warning must not appear without the lock")
	}
}
