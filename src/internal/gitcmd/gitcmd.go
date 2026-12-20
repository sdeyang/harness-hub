// Package gitcmd centralizes the `git -C <repo> …` exec wrappers that used
// to exist as five near-identical copies in bundle/project/machine/upcache/
// integration (audit 07 B6). Direct exec sites with special needs (env,
// stdin, long-running ops) intentionally stay as-is.
package gitcmd

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"
)

// DefaultTimeout bounds every git invocation. Local read-only ops finish in
// milliseconds, but the network callers — upcache `ls-remote`/`fetch`/`clone`
// against the manifest `repo` URL — run from inside the update transaction's
// flock (update.stageUnlocked → CloneAt). The manifest travels through peer
// sync, so that URL is semi-trusted, and a slow upstream or an ssh host-key
// prompt wedged `hub update stage` / `hub integration verify` indefinitely
// while holding the lock, blocking every other update op. 120 s is far above
// any healthy op on this network and far below a wedge.
const DefaultTimeout = 120 * time.Second

// Timeout is the per-invocation bound; a var so tests can shrink it.
var Timeout = DefaultTimeout

// baseEnv returns the inherited environment plus git's own knob for refusing
// interactive credential prompts. hub runs headless (cron, agent sessions,
// systemd); a prompt there is a hang, not a prompt.
func baseEnv() []string {
	return append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
}

// timedOut reports whether the context deadline is what ended the run, so the
// caller gets "timed out" instead of "signal: killed".
func timedOut(ctx context.Context) bool {
	return ctx.Err() == context.DeadlineExceeded
}

// Run executes git in repo and returns trimmed stdout; stderr content is
// folded into the returned error.
func Run(repo string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), Timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", append([]string{"-C", repo}, args...)...)
	cmd.WaitDelay = 5 * time.Second
	cmd.Env = baseEnv()
	var stdout, stderr strings.Builder
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if timedOut(ctx) {
			if msg == "" {
				return "", fmt.Errorf("git %s: timed out after %s", strings.Join(args, " "), Timeout)
			}
			return "", fmt.Errorf("git %s: timed out after %s: %s", strings.Join(args, " "), Timeout, msg)
		}
		if msg == "" {
			return "", fmt.Errorf("git %s: %w", strings.Join(args, " "), err)
		}
		return "", fmt.Errorf("git %s: %v: %s", strings.Join(args, " "), err, msg)
	}
	return strings.TrimSpace(stdout.String()), nil
}

// RunCombined executes git in repo and returns trimmed combined output
// (stdout+stderr), for callers that surface the transcript itself.
func RunCombined(repo string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), Timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", append([]string{"-C", repo}, args...)...)
	cmd.WaitDelay = 5 * time.Second
	cmd.Env = baseEnv()
	b, err := cmd.CombinedOutput()
	s := strings.TrimSpace(string(b))
	if err != nil {
		if timedOut(ctx) {
			if s == "" {
				return s, fmt.Errorf("git %s: timed out after %s", strings.Join(args, " "), Timeout)
			}
			return s, fmt.Errorf("git %s: timed out after %s: %s", strings.Join(args, " "), Timeout, s)
		}
		return s, fmt.Errorf("git %s: %w: %s", strings.Join(args, " "), err, s)
	}
	return s, nil
}
