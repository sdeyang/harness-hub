// Package cas implements the content-addressed blob store in the shared
// domain (ADR-0002 §6): blobs are named by their sha256, every read is
// re-verified against the name, and a reference whose blob has not arrived
// yet is reported as SYNC_PENDING instead of being fabricated or repaired.
//
// Layout (exchange data, deliberately NOT in Git):
//
//	shared/data/cas/<first2hex>/<sha256>   blob
//	shared/data/refs/<name>.json           reference: name -> sha256
//
// GC is report-only: cross-peer reachability cannot be proven offline, so the
// Hub never deletes a blob.
package cas

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"hub/internal/config"
	"hub/internal/root"
)

// ErrPending means a reference is valid but its blob has not arrived yet.
var ErrPending = errors.New("blob not present (SYNC_PENDING)")

const (
	dataRel     = "data"
	casRel      = "data/cas"
	refsRel     = "data/refs"
	maxBlobSize = 1 << 30
)

var nameRe = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,127}$`)
var shaRe = regexp.MustCompile(`^[0-9a-f]{64}$`)

// Ref is a named pointer to a content hash.
type Ref struct {
	Name      string `json:"name"`
	SHA256    string `json:"sha256"`
	Size      int64  `json:"size"`
	CreatedBy string `json:"created_by"`
	CreatedAt string `json:"created_at"`
}

// Status is the store snapshot.
type Snapshot struct {
	Blobs    int      `json:"blobs"`
	Bytes    int64    `json:"bytes"`
	Refs     int      `json:"refs"`
	Pending  []string `json:"pending_refs,omitempty"`
	Corrupt  []string `json:"corrupt_blobs,omitempty"`
	DataRoot string   `json:"data_root"`
}

// GCReport is the (report-only) garbage collection result.
type GCReport struct {
	Blobs        int      `json:"blobs"`
	Referenced   int      `json:"referenced"`
	Unreferenced []string `json:"unreferenced,omitempty"`
	Deleted      int      `json:"deleted"`
	Policy       string   `json:"policy"`
}

// DataRoot returns shared/data.
func DataRoot(r *root.Roots) string { return filepath.Join(r.Shared, filepath.FromSlash(dataRel)) }

func casRoot(r *root.Roots) string { return filepath.Join(r.Shared, filepath.FromSlash(casRel)) }
func refRoot(r *root.Roots) string { return filepath.Join(r.Shared, filepath.FromSlash(refsRel)) }

// BlobPath maps a content hash to its expected path.
func BlobPath(r *root.Roots, sha string) string {
	return filepath.Join(casRoot(r), sha[:2], sha)
}

func refPath(r *root.Roots, name string) string {
	return filepath.Join(refRoot(r), name+".json")
}

// HashBytes returns the hex sha256 of b.
func HashBytes(b []byte) string {
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

// Put stores content under its own hash. When expectSHA is supplied the
// content is rejected unless it hashes to exactly that value: a blob is never
// stored under a hash it does not match.
func Put(r *root.Roots, fromPath, expectSHA, name string) (sha string, size int64, existed bool, err error) {
	data, err := os.ReadFile(fromPath)
	if err != nil {
		return "", 0, false, err
	}
	if len(data) > maxBlobSize {
		return "", 0, false, fmt.Errorf("blob too large (%d bytes)", len(data))
	}
	sha = HashBytes(data)
	size = int64(len(data))
	if expectSHA != "" {
		if !shaRe.MatchString(expectSHA) {
			return "", 0, false, fmt.Errorf("expect-sha must be 64 hex chars")
		}
		if expectSHA != sha {
			return sha, size, false, fmt.Errorf("REJECT: hash mismatch (claimed %s, actual %s) — blob not stored", expectSHA, sha)
		}
	}
	if name != "" && !nameRe.MatchString(name) {
		return sha, size, false, fmt.Errorf("invalid ref name %q (use [a-z0-9][a-z0-9._-]{0,127})", name)
	}

	target := BlobPath(r, sha)
	if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
		return sha, size, false, err
	}
	if st, err := os.Stat(target); err == nil && st.Size() == size {
		existed = true
	} else {
		tmp := filepath.Join(filepath.Dir(target), ".tmp-"+sha)
		if err := os.WriteFile(tmp, data, 0o444); err != nil {
			return sha, size, false, err
		}
		// verify before rename: never publish a blob whose content disagrees
		back, err := os.ReadFile(tmp)
		if err != nil {
			os.Remove(tmp)
			return sha, size, false, err
		}
		if HashBytes(back) != sha {
			os.Remove(tmp)
			return sha, size, false, fmt.Errorf("REJECT: post-write verification failed for %s", sha)
		}
		if err := os.Rename(tmp, target); err != nil {
			os.Remove(tmp)
			return sha, size, false, err
		}
		if err := os.Chmod(target, 0o444); err != nil {
			return sha, size, false, err
		}
	}

	if name != "" {
		mid, err := config.MachineID(r.Sys)
		if err != nil {
			return sha, size, existed, err
		}
		ref := Ref{Name: name, SHA256: sha, Size: size, CreatedBy: mid,
			CreatedAt: time.Now().UTC().Format(time.RFC3339Nano)}
		b, err := json.MarshalIndent(ref, "", "  ")
		if err != nil {
			return sha, size, existed, err
		}
		if err := os.MkdirAll(refRoot(r), 0o700); err != nil {
			return sha, size, existed, err
		}
		tmp := filepath.Join(refRoot(r), ".tmp-"+name+".json")
		if err := os.WriteFile(tmp, b, 0o600); err != nil {
			return sha, size, existed, err
		}
		if err := os.Rename(tmp, refPath(r, name)); err != nil {
			os.Remove(tmp)
			return sha, size, existed, err
		}
	}
	return sha, size, existed, nil
}

// resolveRef returns the sha a name points at.
func resolveRef(r *root.Roots, name string) (*Ref, error) {
	if !nameRe.MatchString(name) {
		return nil, fmt.Errorf("invalid ref name %q", name)
	}
	b, err := os.ReadFile(refPath(r, name))
	if err != nil {
		if os.IsNotExist(err) {
			return nil, fmt.Errorf("no such ref: %s", name)
		}
		return nil, err
	}
	var ref Ref
	if err := json.Unmarshal(b, &ref); err != nil {
		return nil, fmt.Errorf("ref %s unreadable: %w", name, err)
	}
	if !shaRe.MatchString(ref.SHA256) {
		return nil, fmt.Errorf("ref %s has no valid sha256", name)
	}
	return &ref, nil
}

// Get returns the blob content for --name or --sha. A reference whose blob is
// absent yields ErrPending: the caller must report SYNC_PENDING, and nothing
// is created, filled in or deleted on the way out.
func Get(r *root.Roots, name, sha string) (blob []byte, resolvedSHA string, err error) {
	switch {
	case name != "":
		ref, err := resolveRef(r, name)
		if err != nil {
			return nil, "", err
		}
		sha = ref.SHA256
	case sha != "":
		if !shaRe.MatchString(sha) {
			return nil, "", fmt.Errorf("sha must be 64 hex chars")
		}
	default:
		return nil, "", fmt.Errorf("get requires --name or --sha")
	}
	b, err := os.ReadFile(BlobPath(r, sha))
	if err != nil {
		if os.IsNotExist(err) {
			return nil, sha, fmt.Errorf("%w: %s", ErrPending, sha)
		}
		return nil, sha, err
	}
	if HashBytes(b) != sha {
		return nil, sha, fmt.Errorf("REJECT: blob content does not match its name (%s)", sha)
	}
	return b, sha, nil
}

// Verify recomputes every blob hash. A blob whose content disagrees with its
// filename is reported, never rewritten.
func Verify(r *root.Roots) (checked int, corrupt []string, err error) {
	rootDir := casRoot(r)
	err = filepath.WalkDir(rootDir, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			if os.IsNotExist(err) {
				return nil
			}
			return err
		}
		if d.IsDir() || strings.HasPrefix(d.Name(), ".tmp-") {
			return nil
		}
		checked++
		want := filepath.Base(p)
		if !shaRe.MatchString(want) {
			corrupt = append(corrupt, p+" (name is not a sha256)")
			return nil
		}
		f, oerr := os.Open(p)
		if oerr != nil {
			corrupt = append(corrupt, p+" (unreadable)")
			return nil
		}
		h := sha256.New()
		_, rerr := io.Copy(h, f)
		f.Close()
		if rerr != nil {
			corrupt = append(corrupt, p+" (read error)")
			return nil
		}
		if hex.EncodeToString(h.Sum(nil)) != want {
			corrupt = append(corrupt, p+" (content != name)")
		}
		return nil
	})
	return checked, corrupt, err
}

// Status counts blobs, bytes and refs, and lists refs whose blob is missing.
func Status(r *root.Roots) (*Snapshot, error) {
	st := &Snapshot{DataRoot: DataRoot(r), Pending: []string{}, Corrupt: []string{}}
	checked, corrupt, err := Verify(r)
	if err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	st.Blobs = checked
	st.Corrupt = corrupt
	filepath.WalkDir(casRoot(r), func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || strings.HasPrefix(d.Name(), ".tmp-") {
			return nil
		}
		if fi, err := d.Info(); err == nil {
			st.Bytes += fi.Size()
		}
		return nil
	})
	ents, err := os.ReadDir(refRoot(r))
	if err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	for _, e := range ents {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		name := strings.TrimSuffix(e.Name(), ".json")
		st.Refs++
		ref, err := resolveRef(r, name)
		if err != nil {
			st.Pending = append(st.Pending, name+" (unread ref)")
			continue
		}
		if _, err := os.Stat(BlobPath(r, ref.SHA256)); err != nil {
			st.Pending = append(st.Pending, name+" -> "+ref.SHA256+" SYNC_PENDING")
		}
	}
	sort.Strings(st.Pending)
	sort.Strings(st.Corrupt)
	return st, nil
}

// GC reports blobs that no ref points at. It never deletes: cross-peer
// references cannot be confirmed while peers are offline (ADR-0002 §6).
func GC(r *root.Roots) (*GCReport, error) {
	rep := &GCReport{Policy: "report-only: the Hub never deletes CAS blobs; cross-peer reachability is unprovable offline"}
	refs, err := os.ReadDir(refRoot(r))
	if err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	live := map[string]bool{}
	for _, e := range refs {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		name := strings.TrimSuffix(e.Name(), ".json")
		if ref, err := resolveRef(r, name); err == nil {
			live[ref.SHA256] = true
		}
	}
	checked, _, err := Verify(r)
	if err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	rep.Blobs = checked
	filepath.WalkDir(casRoot(r), func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || strings.HasPrefix(d.Name(), ".tmp-") {
			return nil
		}
		sha := filepath.Base(p)
		if live[sha] {
			rep.Referenced++
		} else {
			rep.Unreferenced = append(rep.Unreferenced, sha)
		}
		return nil
	})
	sort.Strings(rep.Unreferenced)
	rep.Deleted = 0
	return rep, nil
}
