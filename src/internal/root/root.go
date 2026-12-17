// Package root implements the Root Resolver and the unified path API.
// Resolution priority: --root flag > $HUB_ROOT > ~/.config/hub/config.toml
// > compiled default. The compiled default is only honored when the path
// actually exists (a peer machine without local config must get an error,
// never a silent fallback to the primary machine's path).
package root

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"time"

	"hub/internal/tomlmini"
)

// DefaultRoot is the compiled default for the primary machine.
// Overridable at link time via -ldflags "-X hub/internal/root.DefaultRoot=...".
var DefaultRoot = "/home/user/harness-hub"

// Resolution sources.
const (
	SourceFlag    = "flag"
	SourceEnv     = "env"
	SourceConfig  = "config"
	SourceDefault = "default"
)

// Roots carries the resolved three-domain layout.
type Roots struct {
	Root     string // HUB_ROOT
	Sys      string // HUB_ROOT/hub (system domain, git repo #1)
	Shared   string // HUB_ROOT/shared (shared domain, git repo #2)
	Projects string // HUB_ROOT/projects (not a git repo)
	Source   string // which source produced Root
}

var nameRe = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,63}$`)

// ValidateName checks a project name.
func ValidateName(name string) error {
	if !nameRe.MatchString(name) {
		return fmt.Errorf("invalid project name %q: use [a-z0-9][a-z0-9._-]{0,63}", name)
	}
	return nil
}

// UserConfigPath returns ~/.config/hub/config.toml.
func UserConfigPath() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("cannot determine home dir: %w", err)
	}
	return filepath.Join(home, ".config", "hub", "config.toml"), nil
}

func validate(p, src string) error {
	st, err := os.Stat(p)
	if err != nil {
		if src == SourceDefault {
			return fmt.Errorf("no hub root configured on this machine: compiled default %q is not present; set --root, $HUB_ROOT or ~/.config/hub/config.toml", p)
		}
		return fmt.Errorf("hub root %q (from %s) is not accessible: %v", p, src, err)
	}
	if !st.IsDir() {
		return fmt.Errorf("hub root %q (from %s) is not a directory", p, src)
	}
	if st2, err := os.Stat(filepath.Join(p, "hub")); err != nil || !st2.IsDir() {
		return fmt.Errorf("hub root %q (from %s) lacks system domain directory hub/", p, src)
	}
	return nil
}

// ResolveRoot applies the four-level priority and validates the result.
func ResolveRoot(flagRoot string) (*Roots, error) {
	chosen, src := "", ""
	switch {
	case flagRoot != "":
		chosen, src = flagRoot, SourceFlag
	case os.Getenv("HUB_ROOT") != "":
		chosen, src = os.Getenv("HUB_ROOT"), SourceEnv
	}
	if chosen == "" {
		if p, err := UserConfigPath(); err == nil {
			if t, err := tomlmini.ReadFile(p); err == nil {
				if v, ok := t.Get("root"); ok && v != "" {
					chosen, src = v, SourceConfig
				}
			}
		}
	}
	if chosen == "" {
		chosen, src = DefaultRoot, SourceDefault
	}
	abs, err := filepath.Abs(chosen)
	if err != nil {
		return nil, err
	}
	abs = filepath.Clean(abs)
	if err := validate(abs, src); err != nil {
		return nil, err
	}
	return &Roots{
		Root:     abs,
		Sys:      filepath.Join(abs, "hub"),
		Shared:   filepath.Join(abs, "shared"),
		Projects: filepath.Join(abs, "projects"),
		Source:   src,
	}, nil
}

// SysRoot returns the system domain root.
func (r *Roots) SysRoot() string { return r.Sys }

// SharedRoot returns the shared domain root.
func (r *Roots) SharedRoot() string { return r.Shared }

// ProjectsRoot returns the projects domain root.
func (r *Roots) ProjectsRoot() string { return r.Projects }

// ProjectRoot returns projects/<name>.
func (r *Roots) ProjectRoot(name string) (string, error) {
	if err := ValidateName(name); err != nil {
		return "", err
	}
	return filepath.Join(r.Projects, name), nil
}

// ProjectRepo returns projects/<name>/repo.
func (r *Roots) ProjectRepo(name string) (string, error) {
	p, err := r.ProjectRoot(name)
	if err != nil {
		return "", err
	}
	return filepath.Join(p, "repo"), nil
}

// ProjectData returns projects/<name>/data.
func (r *Roots) ProjectData(name string) (string, error) {
	p, err := r.ProjectRoot(name)
	if err != nil {
		return "", err
	}
	return filepath.Join(p, "data"), nil
}

// ProjectVar returns projects/<name>/var.
func (r *Roots) ProjectVar(name string) (string, error) {
	p, err := r.ProjectRoot(name)
	if err != nil {
		return "", err
	}
	return filepath.Join(p, "var"), nil
}

// ExistsDir reports whether p is an existing directory (audit 07 B7: this
// predicate existed byte-identically in project/doctor/hubinit).
func ExistsDir(p string) bool { st, err := os.Stat(p); return err == nil && st.IsDir() }

// ExistsAny reports whether p exists at all, including symlinks (dangling
// links count: Lstat succeeds).
func ExistsAny(p string) bool { _, err := os.Lstat(p); return err == nil }

// UTCStamp is the canonical compact UTC timestamp used in generation,
// archive and backup directory names.
func UTCStamp() string { return time.Now().UTC().Format("20060102T150405Z") }
