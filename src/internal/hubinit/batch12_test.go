package hubinit

import "testing"

// TestGitignoreBytes pins the exact .gitignore file contents generated from
// the exported dir lists (audit P3 D-07: lists unified into
// HubIgnoredDirs/SharedIgnoredDirs; the on-disk bytes must not drift).
func TestGitignoreBytes(t *testing.T) {
	if hubGitignore != "dist/\nvar/\netc/\n*.lock\n" {
		t.Errorf("hubGitignore bytes drifted: %q", hubGitignore)
	}
	if sharedGitignore != "data/\nartifacts/\n*.lock\n" {
		t.Errorf("sharedGitignore bytes drifted: %q", sharedGitignore)
	}
}
