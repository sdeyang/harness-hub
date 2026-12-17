// Package uplock implements the machine-local update lock under
// hub/var/lock/. The lock is a flock-protected file that serialises update
// transactions: a second instance must be rejected while the first holds it.
// A lock file whose holder process is gone (flock released by the kernel) is
// stale; doctor reports it, and a transaction may reclaim it.
package uplock

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
	"time"
)

// LockName is the file name inside hub/var/lock/.
const LockName = "update.lock"

// Holder is the metadata written inside the lock file while held.
type Holder struct {
	PID        int    `json:"pid"`
	Host       string `json:"host"`
	Operation  string `json:"operation"`
	StartedUTC string `json:"started_utc"`
}

// Lock is an acquired update lock.
type Lock struct {
	path string
	f    *os.File
}

// Path returns the lock file path for a system domain root.
func Path(sysRoot string) string {
	return filepath.Join(sysRoot, "var", "lock", LockName)
}

// Acquire tries to take the update lock (non-blocking). On success it writes
// holder metadata and returns the Lock; the caller must Release it. When the
// lock is already held by a live process it returns an error describing the
// holder (so the second instance can be rejected with a clear message).
func Acquire(sysRoot, operation string) (*Lock, error) {
	dir := filepath.Join(sysRoot, "var", "lock")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("lock dir: %w", err)
	}
	path := Path(sysRoot)
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, fmt.Errorf("open lock: %w", err)
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		f.Close()
		h := ReadHolder(path)
		who := "another process"
		if h != nil {
			who = fmt.Sprintf("pid=%d op=%s since=%s", h.PID, h.Operation, h.StartedUTC)
		}
		return nil, fmt.Errorf("update lock held by %s; a transaction is already in progress (%s)", who, path)
	}
	host, _ := os.Hostname()
	h := Holder{
		PID:        os.Getpid(),
		Host:       host,
		Operation:  operation,
		StartedUTC: time.Now().UTC().Format(time.RFC3339),
	}
	raw, _ := json.MarshalIndent(h, "", "  ")
	if err := f.Truncate(0); err != nil {
		syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
		f.Close()
		return nil, err
	}
	if _, err := f.WriteAt(append(raw, '\n'), 0); err != nil {
		syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
		f.Close()
		return nil, err
	}
	if err := f.Sync(); err != nil {
		syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
		f.Close()
		return nil, err
	}
	return &Lock{path: path, f: f}, nil
}

// Release drops the flock and closes the file. The lock FILE is intentionally
// left in place (like atomicio's .lock files): its presence with a released
// flock is what doctor reports as a reclaimable stale lock.
func (l *Lock) Release() {
	if l == nil || l.f == nil {
		return
	}
	syscall.Flock(int(l.f.Fd()), syscall.LOCK_UN)
	l.f.Close()
	l.f = nil
}

// ReadHolder reads holder metadata from a lock file (nil when absent/unparsable).
func ReadHolder(path string) *Holder {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var h Holder
	if err := json.Unmarshal(raw, &h); err != nil {
		return nil
	}
	return &h
}

// Status describes the current lock state without acquiring it.
type Status struct {
	Exists bool
	Held   bool // flock currently held by a live process
	Holder *Holder
	Stale  bool // file exists but flock is free (holder died)
}

// Probe inspects the lock file: it opens it read-only (never creating it),
// tries a non-blocking flock, and reports whether it is held or stale.
func Probe(sysRoot string) Status {
	path := Path(sysRoot)
	st := Status{}
	if _, err := os.Stat(path); err != nil {
		return st // not exists
	}
	st.Exists = true
	st.Holder = ReadHolder(path)
	f, err := os.OpenFile(path, os.O_RDWR, 0o600)
	if err != nil {
		// exists but unopenable: treat as held (conservative)
		st.Held = true
		return st
	}
	defer f.Close()
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		st.Held = true
		return st
	}
	// we just acquired and released the probe lock: the file is stale
	syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
	st.Stale = true
	return st
}

// RemoveStale deletes a stale lock file (holder dead, flock free). It refuses
// to remove a lock that is currently held. Returns true when removed.
// afterProbeHook is a test seam fired between the staleness probe and the
// removal (audit 06 M6 race injection). Nil in production.
var afterProbeHook func(path string)

// RemoveStale removes the lock file only when it is provably nobody's:
// an exclusive non-blocking flock on the OPEN fd must succeed, and the file
// at the path must still be the SAME inode we probed when we remove
// (probe→remove raced a fresh lock at the same path used to be deleted out
// from under its holder — double holders, audit 06 M6).
func RemoveStale(sysRoot string) (bool, error) {
	path := Path(sysRoot)
	f, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		if os.IsNotExist(err) {
			return false, nil
		}
		return false, err
	}
	defer f.Close()
	if ferr := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); ferr != nil {
		return false, fmt.Errorf("lock is held by a live process; refusing to remove")
	}
	if afterProbeHook != nil {
		afterProbeHook(path)
	}
	lst, lerr := os.Lstat(path)
	if lerr != nil {
		return false, lerr
	}
	fs, serr := f.Stat()
	if serr != nil {
		return false, serr
	}
	if !os.SameFile(fs, lst) {
		return false, fmt.Errorf("lock file was replaced after the probe; refusing to remove the new inode")
	}
	if err := os.Remove(path); err != nil {
		return false, err
	}
	return true, nil
}
