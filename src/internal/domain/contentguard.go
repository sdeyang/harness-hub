package domain

// Shared-domain content guard (moved verbatim from internal/mcp/policy.go in
// phase-2 batch 3): the rule belongs to the domain policy, not the MCP
// transport, so every writer into shared/ enforces it — MCP hub_shared_write
// and skillpipe Import/Adopt alike (audit 06 M8).

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"hub/internal/root"
)

// machineIdentityTokens returns strings that must never appear in synced
// shared content: this machine's HUB_ROOT, home directory, username in a path
// context, and hostname.
func machineIdentityTokens(r *root.Roots) []string {
	out := []string{r.Root}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		out = append(out, home)
		if user := filepath.Base(home); user != "" && user != "/" && user != "." {
			out = append(out, "/home/"+user+"/", "C:\\Users\\"+user)
		}
	}
	if hn, err := os.Hostname(); err == nil && hn != "" {
		out = append(out, hn)
	}
	return out
}

// SharedContentGuard enforces the shared-domain content rule: files that
// travel between machines must not carry machine-local absolute paths,
// usernames or host identity.
func SharedContentGuard(r *root.Roots, content []byte) error {
	s := string(content)
	for _, tok := range machineIdentityTokens(r) {
		if tok == "" {
			continue
		}
		if strings.Contains(s, tok) {
			return fmt.Errorf("shared content must not contain machine-local identity %q: shared files are synced across machines (use paths relative to HUB_ROOT)", tok)
		}
	}
	return nil
}
