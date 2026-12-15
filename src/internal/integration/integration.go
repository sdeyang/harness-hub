// Package integration implements `hub integration list|verify`: manifest
// reading and cache-vs-pin consistency checks. Update/apply/canary remain
// later phases (NOT_IMPLEMENTED at the CLI layer).
package integration

import (
	"fmt"
	"io"
	"path/filepath"

	"hub/internal/manifest"
	"hub/internal/root"
	"hub/internal/upcache"
)

// ManifestPath returns hub/integrations/manifest.lock.toml.
func ManifestPath(r *root.Roots) string {
	return filepath.Join(r.Sys, "integrations", "manifest.lock.toml")
}

// Load reads and validates the manifest.
func Load(r *root.Roots) ([]manifest.Component, error) {
	comps, err := manifest.ReadFile(ManifestPath(r))
	if err != nil {
		return nil, err
	}
	if err := manifest.Validate(*comps); err != nil {
		return nil, err
	}
	return *comps, nil
}

// List prints one line per component.
func List(r *root.Roots, w io.Writer) error {
	comps, err := Load(r)
	if err != nil {
		return err
	}
	for _, c := range comps {
		fmt.Fprintf(w, "%-20s %-14s %-10s %-12s %s\n",
			c.Get("id"), c.Get("version"), c.Get("status"),
			c.Get("update_channel"), c.Get("commit"))
	}
	fmt.Fprintf(w, "components=%d manifest=%s\n", len(comps), ManifestPath(r))
	return nil
}

// Verify checks every cached component against its pin and returns the
// number of failures.
func Verify(r *root.Roots, w io.Writer) int {
	comps, err := Load(r)
	if err != nil {
		fmt.Fprintf(w, "MANIFEST_INVALID: %v\n", err)
		return 1
	}
	fail := 0
	for _, c := range comps {
		// Only admitted components must be cached in P2; conditional ones
		// are validated in their own phase, deferred/experimental are not
		// installed by design -> reported SKIPPED, not failed.
		if c.Get("status") != "admitted" {
			fmt.Fprintf(w, "SKIP     %-20s status=%s (not cached by design)\n", c.Get("id"), c.Get("status"))
			continue
		}
		res := upcache.Verify(r.Sys, c.Get("id"), c.Get("commit"), c.Get("tree"))
		switch {
		case res.Pass():
			fmt.Fprintf(w, "OK       %-20s commit=%s tree=%s worktree=clean\n",
				res.ID, res.HeadCommit, res.HeadTree)
		case len(res.Errors) > 0:
			fail++
			fmt.Fprintf(w, "MISSING  %-20s %v\n", res.ID, res.Errors)
		default:
			fail++
			if !res.CommitOK {
				fmt.Fprintf(w, "FAIL     %-20s commit %s != pin %s\n", res.ID, res.HeadCommit, c.Get("commit"))
			}
			if !res.TreeOK {
				fmt.Fprintf(w, "FAIL     %-20s tree %s != pinned tree %s\n", res.ID, res.HeadTree, res.ManifestTree)
			}
			if !res.WorktreeClean {
				fmt.Fprintf(w, "MODIFIED %-20s worktree differs from pinned tree: %v\n", res.ID, res.WorktreeDirty)
			}
		}
	}
	fmt.Fprintf(w, "verify: components=%d failures=%d\n", len(comps), fail)
	if fail > 0 {
		return 1
	}
	return 0
}
