package upcache

// Phase-2 batch-2 regression tests: repo URL scheme gate (audit 06 M10).
// The manifest travels through peer sync, so its repo field is semi-trusted;
// ext:: / config:: style transports make git execute external programs.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAllowedRepoURL(t *testing.T) {
	allowed := []string{
		"https://github.com/obra/superpowers",
		"https://user@host.example/repo.git",
		"ssh://git@host.example/repo.git",
		"SSH://git@host.example/repo.git", // scheme case-insensitive
		"git@github.com:obra/superpowers.git",
		"/srv/git/local-upstream",
		"./local",
		"../sibling",
	}
	for _, u := range allowed {
		if err := allowedRepoURL(u); err != nil {
			t.Errorf("allowed transport rejected: %q: %v", u, err)
		}
	}
	rejected := []string{
		"ext::sh -c touch /tmp/hub-pwned",
		"ext::",
		"config::key=evil",
		"file:///srv/git/repo",
		"http://host/repo",
		"git://host/repo",
		"ftp://host/repo",
		"",
		"-bxx",
		"--upload-pack=touch /tmp/x",
		"host:path", // bare scp form without user@ is not a supported shape
	}
	for _, u := range rejected {
		if err := allowedRepoURL(u); err == nil {
			t.Errorf("forbidden transport accepted: %q", u)
		}
	}
}

func TestCloneAtRefusesExtTransport(t *testing.T) {
	pwned := filepath.Join(t.TempDir(), "PWNED")
	dir := filepath.Join(t.TempDir(), "clone")
	err := CloneAt("ext::sh -c touch "+pwned, "HEAD", strings.Repeat("0", 40), dir)
	if err == nil {
		t.Fatal("CloneAt must refuse ext:: transport")
	}
	if _, statErr := os.Stat(pwned); statErr == nil {
		t.Fatal("git executed the external command — ext:: reached the shell")
	}
	// No partial clone directory may be left behind by a refused URL.
	if _, statErr := os.Stat(dir); !os.IsNotExist(statErr) {
		t.Fatalf("refused clone left directory %s behind", dir)
	}
}
