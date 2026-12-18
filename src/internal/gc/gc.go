// Package gc implements `hub gc` (F5): an aggregate janitor that reports what
// is reclaimable across the system domain and performs exactly ONE real action
// — sweeping hub-owned orphan temp files inside hub/var/tmp (names matching
// .tmp-* / .hub-tmp-*, same precedent as `internal sweep`, reusing
// atomicio.Sweep).
//
// Everything else is report-only by design: deleting data is a hard boundary
// (STATE "功能收口链" 硬边界), and CAS blob reachability across peers cannot be
// proven while peers are offline (ADR-0002 §6), so `hub gc` never removes
// shared/, hub/var/backup/, releases, staging generations, CAS blobs or lock
// files. It reports counts, bytes and the suggested action for each class.
package gc

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"hub/internal/atomicio"
	"hub/internal/cas"
	"hub/internal/gen"
	"hub/internal/root"
)

// TmpRel is the only directory `hub gc` may ever delete files from.
const TmpRel = "var/tmp"

// orphanPrefixes are the hub-owned temp file name shapes (atomicio writes
// same-directory temp files; interrupted writers leave them behind).
var orphanPrefixes = []string{".tmp-", ".hub-tmp-"}

// Entry is one reported item (generation, backup dir, ...).
type Entry struct {
	Name     string  `json:"name"`
	Bytes    int64   `json:"bytes"`
	MTime    string  `json:"mtime"`
	AgeDays  float64 `json:"age_days"`
	Stale    bool    `json:"stale"`
	Reason   string  `json:"reason,omitempty"`
	Children int     `json:"children,omitempty"`
}

// TmpReport covers hub/var/tmp: the only class with a real (allowed) action.
type TmpReport struct {
	Dir            string   `json:"dir"`
	Patterns       []string `json:"patterns"`
	DirsScanned    int      `json:"dirs_scanned"`
	FilesScanned   int      `json:"files_scanned"`
	Orphans        int      `json:"orphans"`
	OrphanBytes    int64    `json:"orphan_bytes"`
	Swept          int      `json:"swept"`
	SweptBytes     int64    `json:"swept_bytes"`
	LocksPreserved int      `json:"locks_preserved"`
	Policy         string   `json:"policy"`
}

// CASReport reuses cas.GC: report-only, never deletes.
type CASReport struct {
	DataRoot          string   `json:"data_root"`
	Blobs             int      `json:"blobs"`
	Referenced        int      `json:"referenced"`
	Unreferenced      int      `json:"unreferenced"`
	UnreferencedBytes int64    `json:"unreferenced_bytes"`
	UnreferencedSHAs  []string `json:"unreferenced_shas"`
	Policy            string   `json:"policy"`
}

// StagingReport enumerates staging generations and flags the stale ones
// (not the current pointer target, not promoted into releases/).
type StagingReport struct {
	Dir        string  `json:"dir"`
	Total      int     `json:"total"`
	Stale      int     `json:"stale"`
	StaleBytes int64   `json:"stale_bytes"`
	Current    string  `json:"current"`
	Releases   int     `json:"releases"`
	Entries    []Entry `json:"entries"`
	Policy     string  `json:"policy"`
}

// ReleasesReport enumerates release generations (retention policy, report-only).
type ReleasesReport struct {
	Dir     string  `json:"dir"`
	Total   int     `json:"total"`
	Keep    int     `json:"keep"`
	Retired int     `json:"retired"`
	Entries []Entry `json:"entries"`
	Policy  string  `json:"policy"`
}

// BackupReport aggregates hub/var/backup (rollback evidence: never pruned here).
type BackupReport struct {
	Dir        string  `json:"dir"`
	Entries    int     `json:"entries"`
	Bytes      int64   `json:"bytes"`
	Oldest     string  `json:"oldest"`
	Newest     string  `json:"newest"`
	OldestDays float64 `json:"oldest_age_days"`
	Items      []Entry `json:"oldest_items"`
	Policy     string  `json:"policy"`
}

// Report is the whole gc snapshot.
type Report struct {
	Root         string         `json:"root"`
	Built        string         `json:"built"`
	DryRun       bool           `json:"dry_run"`
	Tmp          TmpReport      `json:"tmp"`
	CAS          CASReport      `json:"cas"`
	Staging      StagingReport  `json:"staging"`
	Releases     ReleasesReport `json:"releases"`
	Backup       BackupReport   `json:"backup"`
	Deleted      int            `json:"deleted_files"`
	DeletedBytes int64          `json:"deleted_bytes"`
	Recommended  []string       `json:"recommended_actions"`
	Protected    []string       `json:"protected_never_deleted"`
}

// isOrphan reports whether name is a hub-owned orphan temp file shape.
func isOrphan(name string) bool {
	for _, p := range orphanPrefixes {
		if strings.HasPrefix(name, p) {
			return true
		}
	}
	return false
}

// isLock reports whether name is a flock lock file (must survive a sweep).
func isLock(name string) bool {
	return strings.HasPrefix(name, ".") && strings.HasSuffix(name, ".lock")
}

// dirStat walks dir and returns file count, total bytes, newest mtime.
func dirStat(dir string) (files int, bytes int64, newest time.Time, err error) {
	err = filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return nil // unreadable subtree: report what we can
		}
		if d.IsDir() {
			return nil
		}
		fi, ierr := d.Info()
		if ierr != nil {
			return nil
		}
		files++
		bytes += fi.Size()
		if fi.ModTime().After(newest) {
			newest = fi.ModTime()
		}
		return nil
	})
	return files, bytes, newest, err
}

// SweepTmp reports (and optionally sweeps) orphan temp files inside the
// single deletion-whitelist directory (hub/var/tmp). Exported for
// `hub doctor --fix`: the deletion hard boundary must have exactly ONE
// implementation — doctor's own sweep deleted user .tmp-* files from
// backup/, dist/, kb/ and project working trees (audit 03 D1, Critical).
func SweepTmp(r *root.Roots, doSweep bool) (found int, swept int, err error) {
	rep, err := sweepTmp(filepath.Join(r.Sys, TmpRel), doSweep)
	if err != nil {
		return 0, 0, err
	}
	return rep.Orphans, rep.Swept, nil
}

// sweepTmp counts (and with doSweep, removes) orphan temp files under dir.
// Removal is limited to files whose name matches orphanPrefixes; lock files
// and every directory are preserved.
func sweepTmp(dir string, doSweep bool) (TmpReport, error) {
	rep := TmpReport{
		Dir:      dir,
		Patterns: append([]string{}, orphanPrefixes...),
		Policy:   "sweep removes only hub-owned .tmp-*/.hub-tmp-* files under " + TmpRel + "; locks and directories are preserved",
	}
	if _, err := os.Stat(dir); os.IsNotExist(err) {
		return rep, nil
	}
	var dirs []string
	var sweepErrs []string
	err := filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			// A partial scan must never masquerade as a clean tree
			// (audit 03 D2/D3).
			return err
		}
		if d.IsDir() {
			dirs = append(dirs, p)
			return nil
		}
		rep.FilesScanned++
		if isLock(d.Name()) {
			rep.LocksPreserved++
			return nil
		}
		if isOrphan(d.Name()) {
			if fi, ierr := d.Info(); ierr == nil {
				rep.Orphans++
				rep.OrphanBytes += fi.Size()
			}
		}
		return nil
	})
	if err != nil {
		return rep, err
	}
	rep.DirsScanned = len(dirs)
	if !doSweep {
		return rep, nil
	}
	for _, d := range dirs {
		ents, rerr := os.ReadDir(d)
		if rerr != nil {
			sweepErrs = append(sweepErrs, fmt.Sprintf("readdir %s: %v", d, rerr))
			continue
		}
		// Delete set must match the count phase exactly: isLock files are
		// advertised as preserved, so they are NEVER removed — the old
		// atomicio.Sweep call deleted ".tmp-*.lock" names (audit 03).
		// The age threshold (atomicio.SweepMinAge) protects temps whose
		// write is in flight (audit 06 M1).
		for _, e := range ents {
			if e.IsDir() || !isOrphan(e.Name()) || isLock(e.Name()) {
				continue
			}
			full := filepath.Join(d, e.Name())
			fi, ierr := e.Info()
			if ierr != nil {
				sweepErrs = append(sweepErrs, fmt.Sprintf("%s: %v", full, ierr))
				continue
			}
			if time.Since(fi.ModTime()) < atomicio.SweepMinAge {
				continue // a write may be in flight
			}
			if rerr := os.Remove(full); rerr != nil && !os.IsNotExist(rerr) {
				sweepErrs = append(sweepErrs, fmt.Sprintf("remove %s: %v", full, rerr))
				continue
			}
			rep.Swept++
			rep.SweptBytes += fi.Size()
		}
	}
	if len(sweepErrs) > 0 {
		return rep, fmt.Errorf("gc: sweep failures: %s", strings.Join(sweepErrs, "; "))
	}
	return rep, nil
}

// collectCAS reuses cas.GC and adds byte accounting. Report-only.
func collectCAS(r *root.Roots) (CASReport, error) {
	rep := CASReport{
		DataRoot:         cas.DataRoot(r),
		Policy:           "report-only: CAS blobs are never deleted (cross-peer reachability is unprovable offline)",
		UnreferencedSHAs: []string{},
	}
	g, err := cas.GC(r)
	if err != nil {
		return rep, err
	}
	rep.Blobs = g.Blobs
	rep.Referenced = g.Referenced
	rep.Unreferenced = len(g.Unreferenced)
	for _, sha := range g.Unreferenced {
		if !cas.ValidSHA(sha) { // defense in depth: BlobPath slices sha[:2]
			continue
		}
		if fi, serr := os.Stat(cas.BlobPath(r, sha)); serr == nil {
			rep.UnreferencedBytes += fi.Size()
		}
		rep.UnreferencedSHAs = append(rep.UnreferencedSHAs, sha)
	}
	return rep, nil
}

// genEntries lists immediate children of dir with size/mtime/age metadata.
func genEntries(dir string, now time.Time) ([]Entry, error) {
	ents, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		return []Entry{}, nil
	}
	if err != nil {
		return nil, err
	}
	out := []Entry{}
	for _, e := range ents {
		full := filepath.Join(dir, e.Name())
		fi, ierr := e.Info()
		if ierr != nil {
			continue
		}
		it := Entry{Name: e.Name(), MTime: fi.ModTime().UTC().Format(time.RFC3339), AgeDays: now.Sub(fi.ModTime()).Hours() / 24}
		if e.IsDir() {
			_, b, _, werr := dirStat(full)
			if werr == nil {
				it.Bytes = b
			}
			it.Children = 1
		} else {
			it.Bytes = fi.Size()
		}
		out = append(out, it)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

// collectStaging flags staging generations that are neither the current
// pointer target nor promoted into releases/. Report-only.
func collectStaging(r *root.Roots, now time.Time) (StagingReport, error) {
	l := gen.ForSys(r.Sys)
	rep := StagingReport{
		Dir:     l.Staging,
		Policy:  "report-only: removing generations needs user approval (hard boundary: deleting data)",
		Entries: []Entry{},
	}
	cur, has := l.ReadCurrent()
	rep.Current = "ABSENT"
	if has {
		rep.Current = cur
	}
	relEnts, err := genEntries(l.Releases, now)
	if err != nil {
		return rep, err
	}
	rep.Releases = len(relEnts)
	inReleases := map[string]bool{}
	for _, e := range relEnts {
		inReleases[e.Name] = true
	}
	stEnts, err := genEntries(l.Staging, now)
	if err != nil {
		return rep, err
	}
	base := ""
	if has {
		base = filepath.Base(cur)
	}
	for _, e := range stEnts {
		if e.Name != base && !inReleases[e.Name] {
			e.Stale = true
			e.Reason = "not current pointer target and not promoted into releases/"
			rep.Stale++
			rep.StaleBytes += e.Bytes
		}
		rep.Entries = append(rep.Entries, e)
	}
	rep.Total = len(rep.Entries)
	return rep, nil
}

// collectReleases reports release generations (retention = 2 by policy).
func collectReleases(r *root.Roots, now time.Time) (ReleasesReport, error) {
	l := gen.ForSys(r.Sys)
	rep := ReleasesReport{
		Dir:     l.Releases,
		Keep:    2,
		Policy:  "report-only: releases are the rollback target set; pruning needs user approval",
		Entries: []Entry{},
	}
	ents, err := genEntries(l.Releases, now)
	if err != nil {
		return rep, err
	}
	rep.Total = len(ents)
	if rep.Total > rep.Keep {
		rep.Retired = rep.Total - rep.Keep
	}
	rep.Entries = ents
	return rep, nil
}

// collectBackup aggregates hub/var/backup. With ~1.8k rollback dirs the report
// is an aggregate plus the 10 oldest items — the list is never used to delete.
func collectBackup(r *root.Roots, now time.Time) (BackupReport, error) {
	dir := filepath.Join(r.Sys, "var", "backup")
	rep := BackupReport{
		Dir:    dir,
		Policy: "report-only: rollback evidence is never pruned by hub gc (deleting data = user approval)",
		Items:  []Entry{},
	}
	if _, err := os.Stat(dir); os.IsNotExist(err) {
		return rep, nil
	}
	ents, err := genEntries(dir, now)
	if err != nil {
		return rep, err
	}
	rep.Entries = len(ents)
	for _, e := range ents {
		rep.Bytes += e.Bytes
	}
	byAge := append([]Entry{}, ents...)
	sort.Slice(byAge, func(i, j int) bool { return byAge[i].MTime < byAge[j].MTime })
	if len(byAge) > 0 {
		rep.Oldest = byAge[0].Name
		rep.OldestDays = byAge[0].AgeDays
		rep.Newest = byAge[len(byAge)-1].Name
		rep.Items = byAge
		if len(rep.Items) > 10 {
			rep.Items = rep.Items[:10]
		}
	}
	return rep, nil
}

// Collect builds the report. sweep=true performs the single allowed real action
// (hub/var/tmp orphan sweep); every other class is report-only.
func Collect(r *root.Roots, sweep bool) (*Report, error) {
	now := time.Now().UTC()
	tmpDir := filepath.Join(r.Sys, TmpRel)
	// Defensive: the sweep root must stay inside the system domain.
	rel, err := filepath.Rel(r.Sys, tmpDir)
	if err != nil || strings.HasPrefix(rel, "..") {
		return nil, fmt.Errorf("gc: temp root %q escapes system domain %q", tmpDir, r.Sys)
	}
	rep := &Report{Root: r.Root, Built: now.Format(time.RFC3339), DryRun: !sweep}
	var ierr error
	rep.Tmp, ierr = sweepTmp(tmpDir, sweep)
	if ierr != nil {
		return nil, ierr
	}
	rep.Deleted = rep.Tmp.Swept
	rep.DeletedBytes = rep.Tmp.SweptBytes
	if rep.CAS, ierr = collectCAS(r); ierr != nil {
		return nil, ierr
	}
	if rep.Staging, ierr = collectStaging(r, now); ierr != nil {
		return nil, ierr
	}
	if rep.Releases, ierr = collectReleases(r, now); ierr != nil {
		return nil, ierr
	}
	if rep.Backup, ierr = collectBackup(r, now); ierr != nil {
		return nil, ierr
	}
	rep.Protected = []string{
		"shared/ (shared domain, synced)",
		"hub/var/backup/ (rollback evidence)",
		"hub/var/integrations/releases/ and staging/",
		"CAS blobs under shared/data/",
		"lock files (.<base>.lock, flock holders)",
	}
	rep.Recommended = recommend(rep)
	return rep, nil
}

// recommend renders the per-class suggested action, given the counts.
func recommend(rep *Report) []string {
	out := []string{}
	if rep.Tmp.Orphans > 0 {
		if rep.DryRun {
			out = append(out, fmt.Sprintf("tmp: %d orphan file(s), %d byte(s) reclaimable — run `hub gc` (no --dry-run) to sweep", rep.Tmp.Orphans, rep.Tmp.OrphanBytes))
		} else {
			out = append(out, fmt.Sprintf("tmp: swept %d orphan file(s), %d byte(s) reclaimed", rep.Tmp.Swept, rep.Tmp.SweptBytes))
		}
	} else {
		out = append(out, "tmp: no hub-owned orphan temp files — nothing to sweep")
	}
	out = append(out, fmt.Sprintf("cas: %d blob(s), %d unreferenced (%d byte(s)) — report-only, deletion needs cross-peer proof + user approval", rep.CAS.Blobs, rep.CAS.Unreferenced, rep.CAS.UnreferencedBytes))
	out = append(out, fmt.Sprintf("staging: %d generation(s), %d stale (%d byte(s)) — removal needs user approval", rep.Staging.Total, rep.Staging.Stale, rep.Staging.StaleBytes))
	out = append(out, fmt.Sprintf("releases: %d generation(s), retention %d, %d over retention — pruning needs user approval", rep.Releases.Total, rep.Releases.Keep, rep.Releases.Retired))
	out = append(out, fmt.Sprintf("backup: %d entr(ies), %d byte(s), oldest %.1f day(s) — pruning needs user approval", rep.Backup.Entries, rep.Backup.Bytes, rep.Backup.OldestDays))
	return out
}

// Write renders the report as JSON (machine-readable) or text.
func Write(w io.Writer, rep *Report, jsonOut bool) error {
	if jsonOut {
		enc := json.NewEncoder(w)
		enc.SetIndent("", "  ")
		return enc.Encode(rep)
	}
	fmt.Fprintf(w, "hub gc root=%s built=%s dry_run=%v\n", rep.Root, rep.Built, rep.DryRun)
	fmt.Fprintf(w, "tmp      dir=%s scanned=%d orphans=%d bytes=%d swept=%d swept_bytes=%d locks_preserved=%d\n",
		rep.Tmp.Dir, rep.Tmp.FilesScanned, rep.Tmp.Orphans, rep.Tmp.OrphanBytes, rep.Tmp.Swept, rep.Tmp.SweptBytes, rep.Tmp.LocksPreserved)
	fmt.Fprintf(w, "cas      blobs=%d referenced=%d unreferenced=%d unreferenced_bytes=%d\n",
		rep.CAS.Blobs, rep.CAS.Referenced, rep.CAS.Unreferenced, rep.CAS.UnreferencedBytes)
	fmt.Fprintf(w, "staging  dir=%s total=%d stale=%d stale_bytes=%d releases=%d current=%s\n",
		rep.Staging.Dir, rep.Staging.Total, rep.Staging.Stale, rep.Staging.StaleBytes, rep.Staging.Releases, rep.Staging.Current)
	fmt.Fprintf(w, "releases dir=%s total=%d keep=%d retired=%d\n", rep.Releases.Dir, rep.Releases.Total, rep.Releases.Keep, rep.Releases.Retired)
	fmt.Fprintf(w, "backup   dir=%s entries=%d bytes=%d oldest=%s (%.1f d)\n",
		rep.Backup.Dir, rep.Backup.Entries, rep.Backup.Bytes, rep.Backup.Oldest, rep.Backup.OldestDays)
	fmt.Fprintf(w, "deleted  files=%d bytes=%d\n", rep.Deleted, rep.DeletedBytes)
	for _, s := range rep.Protected {
		fmt.Fprintf(w, "protected: %s\n", s)
	}
	for _, s := range rep.Recommended {
		fmt.Fprintf(w, "action: %s\n", s)
	}
	fmt.Fprintf(w, "RESULT %s\n", verdict(rep))
	return nil
}

func verdict(rep *Report) string {
	if rep.DryRun {
		return "REPORT_ONLY"
	}
	return "SWEPT_TMP"
}

// TreeSHA hashes the file tree under root (path + content) so a caller can
// prove "nothing was deleted" across a gc run. Excludes are relative subtrees.
// The sum method is fixed and documented: sorted "relpath\x00sha256(content)\n"
// lines fed into one sha256 (same discipline as the gate baselines).
func TreeSHA(rootDir string, excludes ...string) (string, int, error) {
	var rels []string
	err := filepath.WalkDir(rootDir, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		rel, rerr := filepath.Rel(rootDir, p)
		if rerr != nil {
			return nil
		}
		for _, ex := range excludes {
			if rel == ex || strings.HasPrefix(rel, ex+string(os.PathSeparator)) {
				if d.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
		}
		if d.IsDir() {
			return nil
		}
		rels = append(rels, rel)
		return nil
	})
	if err != nil {
		return "", 0, err
	}
	sort.Strings(rels)
	h := sha256.New()
	for _, rel := range rels {
		f, oerr := os.Open(filepath.Join(rootDir, rel))
		if oerr != nil {
			return "", 0, oerr
		}
		ch := sha256.New()
		_, cerr := io.Copy(ch, f)
		f.Close()
		if cerr != nil {
			return "", 0, cerr
		}
		fmt.Fprintf(h, "%s\x00%s\n", rel, hex.EncodeToString(ch.Sum(nil)))
	}
	return hex.EncodeToString(h.Sum(nil)), len(rels), nil
}
