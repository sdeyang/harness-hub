// Package hubinit implements `hub init`: create/validate the three-domain
// layout, the two git repos, hub/etc configs, machine identity, the XDG
// pointer config and the ~/.local/bin/hub symlink. Idempotent: a second run
// performs no changes. Commits are intentionally left to the operator/phase
// (init never commits user content automatically).
package hubinit

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"hub/internal/atomicio"
	"hub/internal/config"
	"hub/internal/root"
	"hub/internal/synclayer"
	"hub/internal/tomlmini"
	"hub/internal/version"
)

// HubIgnoredDirs / SharedIgnoredDirs are the single source of truth for
// the repo .gitignore contents (audit P3 D-07: the lists were encoded in
// three places; hubinit writes, doctor validates, both consume these).
// The generated file bytes are pinned by TestGitignoreBytes.
var HubIgnoredDirs = []string{"dist/", "var/", "etc/"}
var SharedIgnoredDirs = []string{"data/", "artifacts/"}

var hubGitignore = strings.Join(append(append([]string{}, HubIgnoredDirs...), "*.lock"), "\n") + "\n"
var sharedGitignore = strings.Join(append(append([]string{}, SharedIgnoredDirs...), "*.lock"), "\n") + "\n"

const sharedReadme = `# shared — cross-machine shared domain (git repo #2)

Version-controlled shared assets:

    skills/     Hub-owned skills (Agent Skills format)
    knowledge/  shared knowledge notes
    memory/     global memory conclusions
    rules/      shared rules
    prompts/    shared prompts

Exchange data is deliberately NOT versioned here (gitignored; moved
out-of-band via Syncthing per ADR-0002):

    data/       content-addressed store (CAS)
    artifacts/  sealed sessions, inbox bundles, git bundles

Never store machine-specific absolute paths, usernames or credentials
in this repository.
`

// existsDir/existsAny delegate to root (audit 07 B7: single definition).
func existsDir(p string) bool { return root.ExistsDir(p) }
func existsAny(p string) bool { return root.ExistsAny(p) }

type reporter struct {
	out     io.Writer
	changed int
}

func (rep *reporter) act(path, state string) {
	fmt.Fprintf(rep.out, "%-9s %s\n", state, path)
	if state != "skip" {
		rep.changed++
	}
}

func (rep *reporter) dry(what string) {
	fmt.Fprintf(rep.out, "dry       %s\n", what)
}

// Run executes hub init.
func Run(r *root.Roots, out io.Writer, dryRun bool) error {
	rep := &reporter{out: out}

	if !existsDir(r.Sys) {
		return fmt.Errorf("system domain missing: %s", r.Sys)
	}

	// shared domain (mode 0700)
	if !existsDir(r.Shared) {
		if dryRun {
			rep.dry("create " + r.Shared + " (0700)")
		} else {
			if err := os.MkdirAll(r.Shared, 0o700); err != nil {
				return err
			}
			if err := os.Chmod(r.Shared, 0o700); err != nil {
				return err
			}
			rep.act(r.Shared, "create")
		}
	} else if st, err := os.Stat(r.Shared); err == nil && st.Mode().Perm() != 0o700 {
		if !dryRun {
			if err := os.Chmod(r.Shared, 0o700); err != nil {
				return err
			}
		}
		rep.act(r.Shared, "chmod700")
	} else {
		rep.act(r.Shared, "skip")
	}

	// projects root (never a git repo)
	if !existsDir(r.Projects) {
		if !dryRun {
			if err := os.MkdirAll(r.Projects, 0o755); err != nil {
				return err
			}
		}
		rep.act(r.Projects, "create")
	} else {
		rep.act(r.Projects, "skip")
	}

	// hub runtime dirs
	for _, d := range []string{"var", "var/log", "var/tmp", "var/backup", "var/lock", "etc"} {
		p := filepath.Join(r.Sys, d)
		if !existsDir(p) {
			if !dryRun {
				if err := os.MkdirAll(p, 0o700); err != nil {
					return err
				}
			}
			rep.act(p, "create")
		} else {
			rep.act(p, "skip")
		}
	}

	// git repos (init only; commits are an explicit operator step)
	if err := initRepo(r.Sys, hubGitignore, rep, dryRun); err != nil {
		return err
	}
	if err := initRepo(r.Shared, sharedGitignore, rep, dryRun); err != nil {
		return err
	}

	// hub/etc configs
	hubcfg := config.HubConfigPath(r.Sys)
	if existsAny(hubcfg) {
		rep.act(hubcfg, "skip")
	} else {
		if dryRun {
			rep.dry("create " + hubcfg)
		} else {
			t := tomlmini.New()
			t.Set("schema", config.Schema)
			t.Set("root", r.Root)
			t.Set("created_by", "hub "+version.Version)
			t.Set("created_at", time.Now().UTC().Format(time.RFC3339))
			if err := config.WriteTable(hubcfg, t); err != nil {
				return err
			}
			rep.act(hubcfg, "create")
		}
	}

	mpath := config.MachinePath(r.Sys)
	if existsAny(mpath) {
		rep.act(mpath, "skip")
	} else {
		if dryRun {
			rep.dry("create " + mpath + " (new machine-id)")
		} else {
			id, err := config.NewMachineID()
			if err != nil {
				return err
			}
			hn, _ := os.Hostname()
			t := tomlmini.New()
			t.Set("schema", config.Schema)
			t.Set("machine_id", id)
			t.Set("hostname", hn)
			t.Set("created_at", time.Now().UTC().Format(time.RFC3339))
			if err := config.WriteTable(mpath, t); err != nil {
				return err
			}
			rep.act(mpath, "create")
		}
	}

	if err := ensureUserConfig(r, rep, dryRun); err != nil {
		return err
	}
	if err := ensureSyncTemplate(r, rep, dryRun); err != nil {
		return err
	}
	if err := ensureBinLink(r, rep, dryRun); err != nil {
		return err
	}
	if err := ensureSharedSkeleton(r, rep, dryRun); err != nil {
		return err
	}

	if rep.changed == 0 {
		fmt.Fprintln(out, "no changes")
	}
	return nil
}

func initRepo(repo, gitignore string, rep *reporter, dryRun bool) error {
	if !existsDir(filepath.Join(repo, ".git")) {
		if dryRun {
			rep.dry("git init " + repo)
		} else {
			cmd := exec.Command("git", "-C", repo, "init", "-b", "main")
			if b, err := cmd.CombinedOutput(); err != nil {
				return fmt.Errorf("git init %s: %v: %s", repo, err, b)
			}
			rep.act(repo, "gitinit")
		}
	} else {
		rep.act(filepath.Join(repo, ".git"), "skip")
	}
	gi := filepath.Join(repo, ".gitignore")
	if !existsAny(gi) {
		if dryRun {
			rep.dry("create " + gi)
		} else {
			if err := atomicio.Write(gi, []byte(gitignore), atomicio.Options{}); err != nil {
				return err
			}
			rep.act(gi, "create")
		}
	} else {
		rep.act(gi, "skip")
	}
	return nil
}

func ensureUserConfig(r *root.Roots, rep *reporter, dryRun bool) error {
	up, err := root.UserConfigPath()
	if err != nil {
		return err
	}
	if !existsAny(up) {
		if dryRun {
			rep.dry("create " + up)
			return nil
		}
		if err := os.MkdirAll(filepath.Dir(up), 0o755); err != nil {
			return err
		}
		t := tomlmini.New()
		t.Set("schema", config.Schema)
		t.Set("root", r.Root)
		if err := config.WriteTable(up, t); err != nil {
			return err
		}
		rep.act(up, "create")
		return nil
	}
	// exists: never overwrite. If it drifts from the active root, back it up
	// and show the diff against what init would have written.
	curRoot := ""
	if t, err := config.LoadTable(up); err == nil {
		curRoot, _ = t.Get("root")
	}
	if curRoot == r.Root {
		rep.act(up, "skip")
		return nil
	}
	if dryRun {
		rep.dry("keep " + up + " (drift: existing root=" + curRoot + ", active=" + r.Root + ")")
		return nil
	}
	ts := time.Now().UTC().Format("20060102T150405.000000000Z")
	bdir := filepath.Join(r.Sys, "var", "backup", "user-config-"+ts)
	if err := os.MkdirAll(bdir, 0o700); err != nil {
		return err
	}
	data, err := os.ReadFile(up)
	if err != nil {
		return err
	}
	bpath := filepath.Join(bdir, "config.toml")
	if err := os.WriteFile(bpath, data, 0o600); err != nil {
		return err
	}
	desired := filepath.Join(bdir, "config.toml.desired")
	t := tomlmini.New()
	t.Set("schema", config.Schema)
	t.Set("root", r.Root)
	if err := os.WriteFile(desired, []byte(t.Render()), 0o600); err != nil {
		return err
	}
	rep.act(up, "kept")
	fmt.Fprintf(rep.out, "WARN %s exists with root=%q (active root=%q); kept, backup at %s\n", up, curRoot, r.Root, bpath)
	if b, err := exec.Command("diff", "-u", bpath, desired).CombinedOutput(); err != nil {
		fmt.Fprintf(rep.out, "diff (existing vs desired):\n%s", b)
	}
	return nil
}

func ensureSyncTemplate(r *root.Roots, rep *reporter, dryRun bool) error {
	p := synclayer.TemplatePathFor(r)
	if existsAny(p) {
		rep.act(p, "skip")
		return nil
	}
	if dryRun {
		rep.dry("create " + p)
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	if err := atomicio.Write(p, []byte(synclayer.Template), atomicio.Options{}); err != nil {
		return err
	}
	rep.act(p, "create")
	return nil
}

func ensureBinLink(r *root.Roots, rep *reporter, dryRun bool) error {
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	link := filepath.Join(home, ".local", "bin", "hub")
	target := filepath.Join(r.Sys, "dist", "bin", "hub")
	if cur, err := os.Readlink(link); err == nil {
		if cur == target {
			rep.act(link, "skip")
			return nil
		}
		rep.act(link, "kept")
		fmt.Fprintf(rep.out, "WARN existing symlink %s -> %s (expected %s); left untouched\n", link, cur, target)
		return nil
	}
	if _, err := os.Lstat(link); err == nil {
		rep.act(link, "kept")
		fmt.Fprintf(rep.out, "WARN %s exists but is not a symlink; left untouched\n", link)
		return nil
	}
	if dryRun {
		rep.dry("symlink " + link + " -> " + target)
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
		return err
	}
	if err := os.Symlink(target, link); err != nil {
		return fmt.Errorf("symlink %s: %w", link, err)
	}
	rep.act(link, "symlink")
	return nil
}

func ensureSharedSkeleton(r *root.Roots, rep *reporter, dryRun bool) error {
	for _, d := range []string{"skills", "knowledge", "memory", "rules", "prompts"} {
		p := filepath.Join(r.Shared, d)
		if !existsDir(p) {
			if dryRun {
				rep.dry("create " + p)
				continue
			}
			if err := os.MkdirAll(p, 0o755); err != nil {
				return err
			}
			if err := os.WriteFile(filepath.Join(p, ".gitkeep"), nil, 0o644); err != nil {
				return err
			}
			rep.act(p, "create")
		} else {
			rep.act(p, "skip")
		}
	}
	readme := filepath.Join(r.Shared, "README.md")
	if !existsAny(readme) {
		if dryRun {
			rep.dry("create " + readme)
			return nil
		}
		if err := atomicio.Write(readme, []byte(sharedReadme), atomicio.Options{}); err != nil {
			return err
		}
		rep.act(readme, "create")
	} else {
		rep.act(readme, "skip")
	}
	return nil
}
