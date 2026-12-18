// Package conflict implements the concurrency discipline for mutable
// documents that travel by file sync (ADR-0002 §6): each machine records the
// hash it last saw in its OWN record file (never a shared read-modify-write
// file), and a scan compares those records three ways against a base hash.
// Last-write-wins is explicitly refused: a genuine two-sided change is
// reported as CONFLICT and both versions stay on disk.
//
// Layout (exchange data, deliberately NOT in Git):
//
//	shared/artifacts/sync-base/<machine-id>.json
//
// Syncthing's own conflict artifacts (`*.sync-conflict-*`) are only detected,
// listed, diffed and backed up — never deleted.
package conflict

import (
	"encoding/json"
	"fmt"
	"hub/internal/hashx"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"hub/internal/atomicio"
	"hub/internal/config"
	"hub/internal/root"
)

// Verdicts.
const (
	Clean      = "CLEAN"
	Changed    = "CHANGED"
	Conflicted = "CONFLICT"

	// absentValue is the three-way comparison value for "this machine's
	// recorded document is gone from disk": a deletion is a real change, not
	// a missing side.
	absentValue = "absent"
)

// DocRef is one machine's view of a document. BaseSHA is the value this
// machine last saw as the shared/agreed state: it survives re-records, which
// is what makes a three-way comparison possible without a central lock file.
type DocRef struct {
	Path     string `json:"path"`
	SHA256   string `json:"sha256"`
	BaseSHA  string `json:"base_sha256"`
	Size     int64  `json:"size"`
	SeenAt   string `json:"seen_at"`
	RebaseAt string `json:"rebased_at,omitempty"`
}

// Record is one machine's record file content.
type MachineRecord struct {
	Schema    string             `json:"schema"`
	MachineID string             `json:"machine_id"`
	UpdatedAt string             `json:"updated_at"`
	Docs      map[string]*DocRef `json:"docs"`
}

// Finding is the outcome for one document path.
type Finding struct {
	Path     string   `json:"path"`
	Verdict  string   `json:"verdict"`
	BaseSHA  string   `json:"base_sha256"`
	LocalSHA string   `json:"local_sha256"`
	Machines []string `json:"machines"` // machine ids holding a value different from base
	Values   []string `json:"distinct_values"`
	Action   string   `json:"action"`
}

// ScanReport is the whole three-way comparison.
type ScanReport struct {
	BaseDir   string    `json:"base_dir"`
	Docs      []Finding `json:"docs"`
	Conflicts int       `json:"conflicts"`
	Changed   int       `json:"changed"`
	Clean     int       `json:"clean"`
}

// ConflictFile is a Syncthing-style conflict artifact.
type ConflictFile struct {
	Path   string `json:"path"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
	Origin string `json:"origin_may_be"`
}

// BaseDir returns shared/artifacts/sync-base.
func BaseDir(r *root.Roots) string {
	return filepath.Join(r.Shared, "artifacts", "sync-base")
}

// hashFile is the package spelling of the shared streaming hasher.
func hashFile(p string) (string, int64, error) { return hashx.File(p) }

// resolveDoc turns a user path into a HUB_ROOT-relative path.
func resolveDoc(r *root.Roots, arg string) (string, string, error) {
	p := arg
	if !filepath.IsAbs(p) {
		p = filepath.Join(r.Root, filepath.Clean(p))
	}
	p = filepath.Clean(p)
	rel, err := filepath.Rel(r.Root, p)
	if err != nil || strings.HasPrefix(rel, "..") {
		return "", "", fmt.Errorf("%s is outside HUB_ROOT %s", p, r.Root)
	}
	if fi, err := os.Stat(p); err != nil {
		return "", "", err
	} else if fi.IsDir() {
		return "", "", fmt.Errorf("%s is a directory", p)
	}
	return p, filepath.ToSlash(rel), nil
}

func recordPath(r *root.Roots, mid string) string {
	return filepath.Join(BaseDir(r), mid+".json")
}

func loadRecord(r *root.Roots, mid string) (*MachineRecord, error) {
	b, err := os.ReadFile(recordPath(r, mid))
	if err != nil {
		if os.IsNotExist(err) {
			return &MachineRecord{Schema: "1", MachineID: mid, Docs: map[string]*DocRef{}}, nil
		}
		return nil, err
	}
	var rec MachineRecord
	if err := json.Unmarshal(b, &rec); err != nil {
		return nil, fmt.Errorf("record %s unreadable: %w", mid, err)
	}
	if rec.Docs == nil {
		rec.Docs = map[string]*DocRef{}
	}
	return &rec, nil
}

// Record stores this machine's current hash for one mutable document. The
// base hash is preserved across re-records unless rebase is requested.
func Record(r *root.Roots, docArg string, rebase bool) (*DocRef, error) {
	mid, err := config.MachineID(r.Sys)
	if err != nil {
		return nil, err
	}
	abs, rel, err := resolveDoc(r, docArg)
	if err != nil {
		return nil, err
	}
	sha, size, err := hashFile(abs)
	if err != nil {
		return nil, err
	}
	rec, err := loadRecord(r, mid)
	if err != nil {
		return nil, err
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	ref := &DocRef{Path: rel, SHA256: sha, BaseSHA: sha, Size: size, SeenAt: now}
	if old, ok := rec.Docs[rel]; ok && !rebase {
		ref.BaseSHA = old.BaseSHA // keep the agreed base for three-way compare
	} else if rebase {
		ref.RebaseAt = now
	}
	rec.Docs[rel] = ref
	rec.UpdatedAt = ref.SeenAt
	if err := writeRecord(r, rec); err != nil {
		return nil, err
	}
	return ref, nil
}

func writeRecord(r *root.Roots, rec *MachineRecord) error {
	if err := os.MkdirAll(BaseDir(r), 0o700); err != nil {
		return err
	}
	b, err := json.MarshalIndent(rec, "", "  ")
	if err != nil {
		return err
	}
	return atomicio.Write(recordPath(r, rec.MachineID), b, atomicio.Options{})
}

// Scan performs the three-way comparison over every recorded document.
// base = the value recorded earliest; a document is CONFLICTED when two or
// more machines moved away from base to different values. Nothing is written
// back and no content file is touched.
func Scan(r *root.Roots) (*ScanReport, error) {
	rep := &ScanReport{BaseDir: BaseDir(r)}
	ents, err := os.ReadDir(BaseDir(r))
	if err != nil {
		if os.IsNotExist(err) {
			return rep, nil
		}
		return nil, err
	}
	var recs []*MachineRecord
	for _, e := range ents {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") || strings.HasPrefix(e.Name(), ".tmp-") {
			continue
		}
		mid := strings.TrimSuffix(e.Name(), ".json")
		rec, err := loadRecord(r, mid)
		if err != nil {
			return nil, err
		}
		recs = append(recs, rec)
	}
	mid, err := config.MachineID(r.Sys)
	if err != nil {
		// The three-way judgement (base / peer / local) needs this
		// machine's identity to place the local disk truth. Swallowing
		// this error silently drops the local side and lets real
		// conflicts pass as peer-only updates (audit 07).
		return nil, fmt.Errorf("conflict scan: machine identity unreadable: %w", err)
	}
	paths := map[string]bool{}
	for _, rec := range recs {
		for p := range rec.Docs {
			paths[p] = true
		}
	}
	for p := range paths {
		// base = the agreed value the earliest record started from
		base, baseAt := "", ""
		for _, rec := range recs {
			d, ok := rec.Docs[p]
			if !ok {
				continue
			}
			b := d.BaseSHA
			if b == "" {
				b = d.SHA256
			}
			if baseAt == "" || d.SeenAt < baseAt {
				base, baseAt = b, d.SeenAt
			}
		}
		// current values: peer records as recorded, local machine from disk
		localAbs := filepath.Join(r.Root, filepath.FromSlash(p))
		localSHA := ""
		if sha, _, err := hashFile(localAbs); err == nil {
			localSHA = sha
		}
		current := map[string]string{} // machine_id -> value
		for _, rec := range recs {
			d, ok := rec.Docs[p]
			if !ok {
				continue
			}
			current[rec.MachineID] = d.SHA256
		}
		if mid != "" {
			// A recorded document absent locally is a DELETION, a real change
			// value: dropping the side here made deletions scan as CLEAN and
			// Syncthing propagated them invisibly.
			if localSHA != "" {
				current[mid] = localSHA // this machine's truth is the file on disk
			} else {
				current[mid] = absentValue
			}
		}
		var changed []string
		vals := map[string]bool{}
		for m, v := range current {
			if v != base {
				changed = append(changed, m)
				vals[v] = true
			}
		}
		sort.Strings(changed)
		distinct := make([]string, 0, len(vals))
		for v := range vals {
			distinct = append(distinct, v)
		}
		sort.Strings(distinct)

		f := Finding{Path: p, BaseSHA: base, LocalSHA: localSHA, Machines: changed,
			Values: distinct, Action: "none"}
		switch {
		case len(changed) >= 2 && len(distinct) >= 2:
			f.Verdict = Conflicted
			f.Action = "keep both versions; resolve by hand (no automatic overwrite, no last-write-wins)"
			rep.Conflicts++
		case len(changed) >= 1:
			f.Verdict = Changed
			if localSHA == "" {
				f.Action = "local copy deleted: restore it, or accept the deletion with `conflict record --rebase`"
			} else {
				f.Action = "single-sided change: let it arrive, then `conflict record --rebase`"
			}
			rep.Changed++
		default:
			f.Verdict = Clean
			rep.Clean++
		}
		rep.Docs = append(rep.Docs, f)
	}
	sort.Slice(rep.Docs, func(i, j int) bool { return rep.Docs[i].Path < rep.Docs[j].Path })
	return rep, nil
}

// Find lists Syncthing conflict artifacts under the synced roots. Detection
// only: the files are never renamed or deleted here.
func Find(r *root.Roots) ([]ConflictFile, error) {
	out := []ConflictFile{}
	var walkErrs []string
	for _, base := range []string{r.Shared, r.Projects} {
		filepath.WalkDir(base, func(p string, d os.DirEntry, err error) error {
			if err != nil {
				// a swallowed walk error made "found nothing" indistinguishable
				// from "could not look" (audit 3A P2-6)
				walkErrs = append(walkErrs, fmt.Sprintf("%s: %v", p, err))
				return nil
			}
			if d.IsDir() && d.Name() == ".git" {
				return filepath.SkipDir
			}
			if d.IsDir() || !strings.Contains(d.Name(), ".sync-conflict-") {
				return nil
			}
			sha, size, herr := hashFile(p)
			if herr != nil {
				return nil
			}
			rel, rerr := filepath.Rel(r.Root, p)
			if rerr != nil {
				rel = p
			}
			origin := ""
			if seg := strings.SplitN(d.Name(), ".sync-conflict-", 2); len(seg) == 2 {
				origin = seg[1]
			}
			out = append(out, ConflictFile{Path: filepath.ToSlash(rel), Size: size, SHA256: sha, Origin: origin})
			return nil
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	if len(walkErrs) > 0 {
		return out, fmt.Errorf("partial scan (results incomplete): %s", strings.Join(walkErrs, "; "))
	}
	return out, nil
}

// Backup copies every detected conflict artifact into hub/var/backup and
// keeps the original in place (report + preserve, never auto-delete).
func Backup(r *root.Roots) (string, int, error) {
	files, err := Find(r)
	if err != nil {
		return "", 0, err
	}
	ts := root.UTCStamp()
	dir := filepath.Join(r.Sys, "var", "backup", "sync-conflicts-"+ts)
	n := 0
	for _, f := range files {
		src := filepath.Join(r.Root, filepath.FromSlash(f.Path))
		dst := filepath.Join(dir, filepath.FromSlash(f.Path))
		if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
			return dir, n, err
		}
		data, err := os.ReadFile(src)
		if err != nil {
			return dir, n, err
		}
		if err := os.WriteFile(dst, data, 0o600); err != nil {
			return dir, n, err
		}
		n++
	}
	return dir, n, nil
}
