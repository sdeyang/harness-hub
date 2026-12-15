// Package pathsec centralizes path safety: normalization, '..' rejection,
// symlink-escape detection and device-boundary checks. Every write path in
// hub must pass through these helpers.
package pathsec

import (
	"fmt"
	"path/filepath"
	"strings"
	"syscall"
)

// Within reports whether child is inside parent (equal counts as inside).
func Within(child, parent string) bool {
	rel, err := filepath.Rel(parent, child)
	if err != nil {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, "../")
}

// SafeJoin joins rel under domainRoot, rejecting absolute rel and '..' escapes.
func SafeJoin(domainRoot, rel string) (string, error) {
	if rel == "" {
		return "", fmt.Errorf("empty relative path")
	}
	if filepath.IsAbs(rel) {
		return "", fmt.Errorf("absolute path not allowed: %s", rel)
	}
	cleaned := filepath.Clean(rel)
	if cleaned == ".." || strings.HasPrefix(cleaned, "../") {
		return "", fmt.Errorf("path escapes domain via '..': %s", rel)
	}
	p := filepath.Clean(filepath.Join(domainRoot, cleaned))
	if !Within(p, domainRoot) {
		return "", fmt.Errorf("path escapes domain: %s", rel)
	}
	return p, nil
}

// ResolveNearest resolves symlinks on the deepest existing ancestor of p and
// returns that resolved ancestor plus the not-yet-existing remainder.
func ResolveNearest(p string) (ancestor string, remainder string, err error) {
	cur := filepath.Clean(p)
	var suffix []string
	for {
		if r, err := filepath.EvalSymlinks(cur); err == nil {
			rem := ""
			for i := len(suffix) - 1; i >= 0; i-- {
				rem = filepath.Join(suffix[i], rem)
			}
			return filepath.Clean(r), rem, nil
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return "", "", fmt.Errorf("cannot resolve path %s", p)
		}
		suffix = append(suffix, filepath.Base(cur))
		cur = parent
	}
}

// CheckNoEscape verifies that p (which may not exist yet) stays inside
// domainRoot after symlink resolution of every existing component.
func CheckNoEscape(p, domainRoot string) error {
	rd, err := filepath.EvalSymlinks(domainRoot)
	if err != nil {
		return fmt.Errorf("domain root %s: %v", domainRoot, err)
	}
	rp, err := fullResolved(p)
	if err != nil {
		return err
	}
	if !Within(rp, rd) {
		return fmt.Errorf("symlink escape rejected: %s resolves to %s, outside domain %s", p, rp, rd)
	}
	return nil
}

func fullResolved(p string) (string, error) {
	anc, rem, err := ResolveNearest(p)
	if err != nil {
		return "", err
	}
	return filepath.Clean(filepath.Join(anc, rem)), nil
}

// CheckDevice verifies p lives on the same filesystem device as domainRoot.
// Cross-device targets are rejected (hardlink/rename guarantees).
func CheckDevice(p, domainRoot string) error {
	rd, err := filepath.EvalSymlinks(domainRoot)
	if err != nil {
		return fmt.Errorf("domain root %s: %v", domainRoot, err)
	}
	var sd syscall.Stat_t
	if err := syscall.Stat(rd, &sd); err != nil {
		return fmt.Errorf("stat domain %s: %v", rd, err)
	}
	anc, _, err := ResolveNearest(p)
	if err != nil {
		return err
	}
	var sp syscall.Stat_t
	if err := syscall.Stat(anc, &sp); err != nil {
		return fmt.Errorf("stat %s: %v", anc, err)
	}
	if sd.Dev != sp.Dev {
		return fmt.Errorf("cross-device boundary: %s (dev %d) vs domain %s (dev %d)", anc, sp.Dev, rd, sd.Dev)
	}
	return nil
}
