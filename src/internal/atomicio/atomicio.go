// Package atomicio implements the hub write pipeline:
// normalize -> boundary checks (caller) -> flock -> backup existing ->
// same-directory temp file -> verify -> fsync file -> rename -> fsync dir.
// Interruption never leaves a half-written target; orphan temp files are
// prefixed .tmp- and swept by Sweep.
package atomicio

import (
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

// Options controls a single atomic write.
type Options struct {
	DryRun     bool
	BackupDir  string        // if non-empty, existing target is copied under BackupDir/<UTC ts>/
	BackupRel  string        // relative layout inside the backup timestamp dir
	Mode       os.FileMode   // target permissions; zero means 0600 (use 0444 for read-only artifacts)
	ChunkDelay time.Duration // test hook: pause between chunks
	KillAfter  int           // test hook: SIGKILL self after this many bytes written
	FailVerify bool          // test hook: force post-write verification failure
}

// normalize makes the path absolute and clean.
func normalize(p string) (string, error) {
	abs, err := filepath.Abs(p)
	if err != nil {
		return "", err
	}
	return filepath.Clean(abs), nil
}

// Write atomically replaces target with content.
func Write(target string, content []byte, opt Options) error {
	p, err := normalize(target)
	if err != nil {
		return err
	}
	dir := filepath.Dir(p)
	base := filepath.Base(p)
	if base == "." || base == "/" || base == string(filepath.Separator) {
		return fmt.Errorf("invalid target %q", target)
	}
	if di, err := os.Stat(dir); err != nil || !di.IsDir() {
		return fmt.Errorf("target directory %s does not exist (no implicit mkdir)", dir)
	}
	if fi, err := os.Lstat(p); err == nil && fi.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("refusing to write through symlink: %s", p)
	}
	if opt.DryRun {
		fmt.Printf("DRY-RUN would write %s (%d bytes)\n", p, len(content))
		return nil
	}

	lockPath := filepath.Join(dir, "."+base+".lock")
	lf, err := os.OpenFile(lockPath, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return fmt.Errorf("open lock: %w", err)
	}
	defer lf.Close()
	if err := syscall.Flock(int(lf.Fd()), syscall.LOCK_EX); err != nil {
		return fmt.Errorf("flock: %w", err)
	}
	defer syscall.Flock(int(lf.Fd()), syscall.LOCK_UN)

	// backup existing content
	if fi, err := os.Lstat(p); err == nil && fi.Mode().IsRegular() && opt.BackupDir != "" {
		rel := opt.BackupRel
		if rel == "" {
			rel = base
		}
		ts := time.Now().UTC().Format("20060102T150405.000000000Z")
		bdir := filepath.Join(opt.BackupDir, ts)
		bpath := filepath.Join(bdir, rel)
		if err := os.MkdirAll(filepath.Dir(bpath), 0o700); err != nil {
			return fmt.Errorf("backup mkdir: %w", err)
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return fmt.Errorf("backup read: %w", err)
		}
		if err := os.WriteFile(bpath, data, 0o600); err != nil {
			return fmt.Errorf("backup write: %w", err)
		}
	}

	tmp, err := os.CreateTemp(dir, ".tmp-"+base+"-*")
	if err != nil {
		return fmt.Errorf("create temp: %w", err)
	}
	tmpName := tmp.Name()
	committed := false
	defer func() {
		if !committed {
			os.Remove(tmpName)
		}
	}()

	if err := writeAll(tmp, content, opt); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return fmt.Errorf("fsync file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close temp: %w", err)
	}

	if opt.FailVerify {
		return fmt.Errorf("injected verification failure for %s", tmpName)
	}
	got, err := fileSHA(tmpName)
	if err != nil {
		return fmt.Errorf("verify read: %w", err)
	}
	want := sha256.Sum256(content)
	if got != want {
		return fmt.Errorf("verify mismatch: temp %s sha %x != content sha %x", tmpName, got, want)
	}
	mode := os.FileMode(0o600)
	if opt.Mode != 0 {
		mode = opt.Mode
	}
	if mode != 0o600 {
		if err := os.Chmod(tmpName, mode); err != nil {
			return fmt.Errorf("chmod temp: %w", err)
		}
	}
	if err := os.Rename(tmpName, p); err != nil {
		return fmt.Errorf("rename: %w", err)
	}
	committed = true
	d, err := os.Open(dir)
	if err != nil {
		return fmt.Errorf("open dir for fsync: %w", err)
	}
	if err := d.Sync(); err != nil {
		d.Close()
		return fmt.Errorf("fsync dir: %w", err)
	}
	d.Close()
	return nil
}

func writeAll(f *os.File, content []byte, opt Options) error {
	const chunk = 4096
	written := 0
	for off := 0; off < len(content); off += chunk {
		end := off + chunk
		if end > len(content) {
			end = len(content)
		}
		n, err := f.Write(content[off:end])
		written += n
		if err != nil {
			return fmt.Errorf("write: %w", err)
		}
		if opt.KillAfter > 0 && written >= opt.KillAfter {
			f.Sync()
			syscall.Kill(os.Getpid(), syscall.SIGKILL)
			for {
				time.Sleep(time.Second)
			}
		}
		if opt.ChunkDelay > 0 {
			time.Sleep(opt.ChunkDelay)
		}
	}
	return nil
}

func fileSHA(path string) ([32]byte, error) {
	var z [32]byte
	f, err := os.Open(path)
	if err != nil {
		return z, err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return z, err
	}
	copy(z[:], h.Sum(nil))
	return z, nil
}

// Sweep removes orphan .tmp-* files in dir and returns how many were deleted.
// SweepMinAge is the minimum age a .tmp-* file must reach before Sweep
// deletes it (audit 06 M1: with no threshold, a temp belonging to a
// CONCURRENT Write was removed mid-flight, hard-failing that write).
// Tests lower this to 0 to exercise immediate sweeps.
var SweepMinAge = time.Hour

func Sweep(dir string) (int, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".tmp-") {
			if fi, ierr := e.Info(); ierr == nil && time.Since(fi.ModTime()) < SweepMinAge {
				continue // a write may be in flight
			}
			if err := os.Remove(filepath.Join(dir, e.Name())); err == nil {
				n++
			}
		}
	}
	return n, nil
}

// ListBackups returns all backup files under backupDir (sorted relative paths).
func ListBackups(backupDir string) ([]string, error) {
	var out []string
	err := filepath.Walk(backupDir, func(p string, fi os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if !fi.IsDir() {
			rel, err := filepath.Rel(backupDir, p)
			if err != nil {
				return err
			}
			out = append(out, rel)
			return nil
		}
		return nil
	})
	if os.IsNotExist(err) {
		return nil, nil
	}
	return out, err
}
