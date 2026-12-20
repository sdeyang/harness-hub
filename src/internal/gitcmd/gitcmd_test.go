package gitcmd

// gitcmd had zero tests before this batch, and it is the fan-in wrapper for
// doctor/status/machine/integration/bundle/update — including the NETWORK
// calls (upcache ls-remote/fetch/clone) that run inside the update
// transaction's flock against a manifest repo URL that travels through peer
// sync. A hung upstream used to wedge every update op indefinitely; Run and
// RunCombined are now bounded by Timeout. These tests pin the bound, the
// wording, the non-hanging normal path, and the refusal of interactive
// credential prompts.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// shimGit installs a fake `git` on PATH. It consumes the `-C <repo>` prefix
// and dispatches on the first remaining argument.
func shimGit(t *testing.T, body string) {
	t.Helper()
	dir := t.TempDir()
	p := filepath.Join(dir, "git")
	script := "#!/bin/sh\n[ \"$1\" = \"-C\" ] && shift 2\n" + body + "\n"
	if err := os.WriteFile(p, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
}

// shrinkTimeout lowers the package bound for the duration of a test.
func shrinkTimeout(t *testing.T, d time.Duration) {
	t.Helper()
	old := Timeout
	Timeout = d
	t.Cleanup(func() { Timeout = old })
}

func TestRunTimesOutOnHungGit(t *testing.T) {
	shimGit(t, "exec sleep 30")
	shrinkTimeout(t, 200*time.Millisecond)
	start := time.Now()
	out, err := Run("/nonexistent", "ls-remote", "https://upstream.invalid/repo.git", "refs/heads/main")
	elapsed := time.Since(start)
	if err == nil {
		t.Fatalf("hung git ls-remote returned no error (out=%q)", out)
	}
	if !strings.Contains(err.Error(), "timed out after") {
		t.Fatalf("want bounded 'timed out' error, got: %v", err)
	}
	if elapsed > 10*time.Second {
		t.Fatalf("timeout not enforced: took %s", elapsed)
	}
}

func TestRunCombinedTimesOutOnHungGit(t *testing.T) {
	shimGit(t, "exec sleep 30")
	shrinkTimeout(t, 200*time.Millisecond)
	start := time.Now()
	_, err := RunCombined("/nonexistent", "fetch", "-q", "origin", "main")
	if err == nil {
		t.Fatal("hung git fetch returned no error")
	}
	if !strings.Contains(err.Error(), "timed out after") {
		t.Fatalf("want bounded 'timed out' error, got: %v", err)
	}
	if time.Since(start) > 10*time.Second {
		t.Fatal("timeout not enforced for RunCombined")
	}
}

// TestRunNormalPathUnchanged locks the pre-existing contract: trimmed stdout
// on success, and the "git <args>: <err>: <stderr>" shape on failure. The
// timeout work must not disturb either.
func TestRunNormalPathUnchanged(t *testing.T) {
	shimGit(t, `echo "  spaced out  "; exit 0`)
	got, err := Run("/any", "rev-parse", "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	if got != "spaced out" {
		t.Fatalf("stdout not trimmed: %q", got)
	}

	shimGit(t, `echo "boom" >&2; exit 7`)
	_, err = Run("/any", "status", "--porcelain")
	if err == nil {
		t.Fatal("failing git returned no error")
	}
	msg := err.Error()
	if !strings.HasPrefix(msg, "git status --porcelain: ") {
		t.Fatalf("error prefix changed: %q", msg)
	}
	if !strings.HasSuffix(msg, ": boom") {
		t.Fatalf("stderr not folded into error: %q", msg)
	}
	if strings.Contains(msg, "timed out") {
		t.Fatalf("normal failure must not read as a timeout: %q", msg)
	}
}

func TestRunCombinedNormalPathUnchanged(t *testing.T) {
	shimGit(t, `echo one; echo two >&2; exit 0`)
	got, err := RunCombined("/any", "log", "-1")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got, "one") || !strings.Contains(got, "two") {
		t.Fatalf("combined output lost a stream: %q", got)
	}
}

// TestTerminalPromptDisabled: hub runs headless. GIT_TERMINAL_PROMPT=0 makes
// git fail fast instead of blocking on a credential prompt.
func TestTerminalPromptDisabled(t *testing.T) {
	shimGit(t, `echo "prompt=${GIT_TERMINAL_PROMPT:-unset}"`)
	got, err := Run("/any", "clone", "https://upstream.invalid/repo.git")
	if err != nil {
		t.Fatal(err)
	}
	if got != "prompt=0" {
		t.Fatalf("GIT_TERMINAL_PROMPT not forced off: %q", got)
	}
}

// TestDefaultTimeoutIsBounded guards the constant itself: it must stay far
// above a healthy network op and far below an indefinite wedge.
func TestDefaultTimeoutIsBounded(t *testing.T) {
	if DefaultTimeout < 10*time.Second || DefaultTimeout > 15*time.Minute {
		t.Fatalf("DefaultTimeout = %s is outside the sane band", DefaultTimeout)
	}
	if Timeout != DefaultTimeout {
		t.Fatalf("package Timeout drifted from DefaultTimeout: %s", Timeout)
	}
}
