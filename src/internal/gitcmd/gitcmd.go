// Package gitcmd centralizes the `git -C <repo> …` exec wrappers that used
// to exist as five near-identical copies in bundle/project/machine/upcache/
// integration (audit 07 B6). Direct exec sites with special needs (env,
// stdin, long-running ops) intentionally stay as-is.
package gitcmd

import (
	"fmt"
	"os/exec"
	"strings"
)

// Run executes git in repo and returns trimmed stdout; stderr content is
// folded into the returned error.
func Run(repo string, args ...string) (string, error) {
	cmd := exec.Command("git", append([]string{"-C", repo}, args...)...)
	var stdout, stderr strings.Builder
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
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
	cmd := exec.Command("git", append([]string{"-C", repo}, args...)...)
	b, err := cmd.CombinedOutput()
	s := strings.TrimSpace(string(b))
	if err != nil {
		return s, fmt.Errorf("git %s: %w: %s", strings.Join(args, " "), err, s)
	}
	return s, nil
}
