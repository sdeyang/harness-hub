// Package gen implements the integration generation layout and the atomic
// `current` pointer: hub/var/integrations/{staging,releases,state} plus a
// `current` symlink switched only via same-directory temp symlink + rename.
// rename(2) within one directory is atomic on POSIX, so readers always see
// either the old or the new target, never a missing or half-written link.
package gen

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// Layout returns the generation roots under the system domain.
type Layout struct {
	Integrations string // hub/var/integrations
	Staging      string // hub/var/integrations/staging
	Releases     string // hub/var/integrations/releases
	State        string // hub/var/integrations/state
	Current      string // hub/var/integrations/current (symlink)
}

// ForRoots derives the layout from the system domain path.
func ForSys(sysRoot string) Layout {
	base := filepath.Join(sysRoot, "var", "integrations")
	return Layout{
		Integrations: base,
		Staging:      filepath.Join(base, "staging"),
		Releases:     filepath.Join(base, "releases"),
		State:        filepath.Join(base, "state"),
		Current:      filepath.Join(base, "current"),
	}
}

// Ensure creates staging/releases/state if missing (0700, var is not synced).
func (l Layout) Ensure() error {
	for _, d := range []string{l.Staging, l.Releases, l.State} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			return fmt.Errorf("mkdir %s: %w", d, err)
		}
	}
	return nil
}

// NewStagingID builds a deterministic-ish staging generation id.
func NewStagingID(name string) string {
	b := make([]byte, 4)
	_, _ = rand.Read(b)
	return fmt.Sprintf("%s-%s-%s", time.Now().UTC().Format("20060102T150405Z"), name, hex.EncodeToString(b))
}

// NewStagingDir creates staging/<id> and returns its path.
func (l Layout) NewStagingDir(id string) (string, error) {
	if err := l.Ensure(); err != nil {
		return "", err
	}
	d := filepath.Join(l.Staging, id)
	if err := os.Mkdir(d, 0o700); err != nil {
		return "", fmt.Errorf("mkdir staging: %w", err)
	}
	return d, nil
}

// randSuffix returns a hex suffix for temp link names.
func randSuffix() string {
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// AtomicSwitch points currentPath at target atomically: a unique temp
// symlink in the SAME directory, then rename over currentPath, then fsync
// the parent directory (crash-persist the new pointer). Single
// implementation for gen AND update (audit 06 M5: two implementations with
// diverging temp-name conventions; the update side also used a fixed name
// that collided under concurrency). A crash before rename leaves only an
// orphan .tmp-current-* link (swept); there is no window where current is
// absent.
func AtomicSwitch(currentPath, target string) error {
	dir := filepath.Dir(currentPath)
	if _, err := os.Stat(dir); err != nil {
		return fmt.Errorf("directory missing for %s: %w", currentPath, err)
	}
	tmp := filepath.Join(dir, ".tmp-current-"+randSuffix())
	if err := os.Symlink(target, tmp); err != nil {
		return fmt.Errorf("temp symlink: %w", err)
	}
	if err := os.Rename(tmp, currentPath); err != nil {
		os.Remove(tmp)
		return fmt.Errorf("rename: %w", err)
	}
	if d, derr := os.Open(dir); derr == nil {
		_, _ = d.Sync(), d.Close()
	}
	return nil
}

// Activate atomically points `current` at target (an absolute path inside
// the same integrations tree by convention). The target must exist:
// pointing current at a missing generation turns every consumer into a
// failure after the switch (audit 06 M4).
func (l Layout) Activate(target string) error {
	if fi, err := os.Stat(target); err != nil || !fi.IsDir() {
		return fmt.Errorf("activate target missing: %s", target)
	}
	return AtomicSwitch(l.Current, target)
}

// TryActivate runs health() first and switches only when it passes.
// A failing health check must leave `current` exactly as it was.
func (l Layout) TryActivate(target string, health func() error) error {
	if health == nil {
		return fmt.Errorf("health function required")
	}
	before, hadBefore := l.ReadCurrent()
	if err := health(); err != nil {
		after, hadAfter := l.ReadCurrent()
		if after != before || hadAfter != hadBefore {
			return fmt.Errorf("health failed AND current changed (%q -> %q): invariant violated", before, after)
		}
		return fmt.Errorf("health check failed, not switching: %w", err)
	}
	return l.Activate(target)
}

// ReadCurrent returns the current pointer target and whether it exists.
func (l Layout) ReadCurrent() (string, bool) {
	t, err := os.Readlink(l.Current)
	if err != nil {
		return "", false
	}
	return t, true
}

// Deactivate removes the current pointer (P2 must end with no activation).
func (l Layout) Deactivate() error {
	fi, err := os.Lstat(l.Current)
	if err != nil {
		if os.IsNotExist(err) {
			return nil // idempotent
		}
		return err
	}
	if fi.Mode()&os.ModeSymlink == 0 {
		return fmt.Errorf("refusing to remove non-symlink %s", l.Current)
	}
	return os.Remove(l.Current)
}

// SweepOrphanLinkTemp removes .tmp-current-* leftovers, returns count.
func (l Layout) SweepOrphanLinkTemp() (int, error) {
	entries, err := os.ReadDir(l.Integrations)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, e := range entries {
		if len(e.Name()) >= 12 && e.Name()[:12] == ".tmp-current" {
			if err := os.Remove(filepath.Join(l.Integrations, e.Name())); err == nil {
				n++
			}
		}
	}
	return n, nil
}
