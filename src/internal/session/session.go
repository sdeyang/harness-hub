// Package session implements per-device session shards and an append-only
// event inbox (ADR-0002 §6): every machine writes exactly one shard, shards
// are sealed (immutable) before exchange, and the import side deduplicates by
// stable event_id so re-importing the same shard is a no-op.
//
// Layout (shared domain, exchange data, deliberately NOT in Git):
//
//	shared/artifacts/sessions/<harness>/<machine-id>/open-<machine-id>.jsonl
//	shared/artifacts/sessions/<harness>/<machine-id>/NNNN-<machine-id>.sealed.jsonl
//	shared/artifacts/sessions/<harness>/<machine-id>/NNNN-<machine-id>.sealed.json
//
// Machine-local bookkeeping (hub/var, never synced):
//
//	hub/var/state/session-seen.json   event_id -> first seen
//	hub/var/state/session-shards.json shard key -> sha256 of shard content
package session

import (
	"bufio"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"hub/internal/hashx"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"time"

	"hub/internal/atomicio"
	"hub/internal/config"
	"hub/internal/root"
)

const (
	openPrefix = "open-"
	// SealedExt is the immutable shard file suffix.
	SealedExt = ".sealed.jsonl"
	// ManifestExt is the sealed shard manifest suffix.
	ManifestExt  = ".sealed.json"
	sessionsRel  = "artifacts/sessions"
	stateRel     = "var/state"
	seenFile     = "session-seen.json"
	shardIdxFile = "session-shards.json"
)

// Event is one append-only session record.
type Event struct {
	EventID   string          `json:"event_id"`
	Harness   string          `json:"harness"`
	MachineID string          `json:"machine_id"`
	Seq       int             `json:"seq"`
	TS        string          `json:"ts"`
	Kind      string          `json:"kind"`
	Payload   json.RawMessage `json:"payload,omitempty"`
}

// Shard is one JSONL file (open or sealed).
type Shard struct {
	Harness   string `json:"harness"`
	MachineID string `json:"machine_id"`
	Name      string `json:"shard"`
	State     string `json:"state"` // open | sealed
	Events    int    `json:"events"`
	Size      int64  `json:"size"`
	SHA256    string `json:"sha256"`
}

// Report is the outcome of an import.
type Report struct {
	From            string   `json:"from"`
	ShardsSeen      int      `json:"shards_seen"`
	ShardsCopied    int      `json:"shards_copied"`
	ShardsSkipped   int      `json:"shards_skipped_existing"`
	ShardConflicts  int      `json:"shard_conflicts"`
	EventsTotal     int      `json:"events_total"`
	EventsNew       int      `json:"events_new"`
	EventsDuplicate int      `json:"events_duplicate"`
	Notes           []string `json:"notes,omitempty"`
}

// SessionsRoot returns shared/artifacts/sessions.
func SessionsRoot(r *root.Roots) string {
	return filepath.Join(r.Shared, filepath.FromSlash(sessionsRel))
}

func stateDir(sys string) string { return filepath.Join(sys, filepath.FromSlash(stateRel)) }

func uuid() string {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return fmt.Sprintf("e%016x", time.Now().UnixNano())
	}
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

// HashFile returns the sha256 and size of a file (shared streaming hasher).
func HashFile(p string) (string, int64, error) { return hashx.File(p) }

// hashAndCount streams a shard ONCE and returns (sha256, byte size, non-blank
// line count). List used to open every shard twice — HashFile then countLines —
// so each `hub session list` / `hub session inbox` / hub_session_list call read
// the whole sessions tree twice. The line count uses the identical Scanner
// configuration as countLines, so counts are byte-for-byte the same; any bytes
// past a scanner stop (oversized token) are still fed to the hash, so the sha
// always covers the whole file.
func hashAndCount(p string) (string, int64, int, error) {
	f, err := os.Open(p)
	if err != nil {
		return "", 0, 0, err
	}
	defer f.Close()
	st, serr := f.Stat()
	if serr != nil {
		return "", 0, 0, serr
	}
	h := sha256.New()
	tee := io.TeeReader(f, h)
	sc := bufio.NewScanner(tee)
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	n := 0
	for sc.Scan() {
		if strings.TrimSpace(sc.Text()) != "" {
			n++
		}
	}
	if _, derr := io.Copy(io.Discard, tee); derr != nil {
		return "", 0, 0, derr
	}
	return hex.EncodeToString(h.Sum(nil)), st.Size(), n, nil
}

func countLines(p string) int {
	f, err := os.Open(p)
	if err != nil {
		return 0
	}
	defer f.Close()
	n := 0
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	for sc.Scan() {
		if strings.TrimSpace(sc.Text()) != "" {
			n++
		}
	}
	return n
}

// Append adds one event to this machine's open shard for the harness.
// Single-writer per machine: the shard is append-only under a flock.
func Append(r *root.Roots, harness, kind string, payload []byte) (*Event, error) {
	mid, err := config.MachineID(r.Sys)
	if err != nil {
		return nil, err
	}
	dir := filepath.Join(SessionsRoot(r), harness, mid)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	name := openPrefix + mid + ".jsonl"
	p := filepath.Join(dir, name)
	lf, err := os.OpenFile(filepath.Join(dir, "."+name+".lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	defer lf.Close()
	if err := syscall.Flock(int(lf.Fd()), syscall.LOCK_EX); err != nil {
		return nil, fmt.Errorf("flock: %w", err)
	}
	defer syscall.Flock(int(lf.Fd()), syscall.LOCK_UN)

	ev := &Event{
		EventID:   uuid(),
		Harness:   harness,
		MachineID: mid,
		Seq:       countLines(p) + 1,
		TS:        time.Now().UTC().Format(time.RFC3339Nano),
		Kind:      kind,
	}
	if len(payload) > 0 {
		if !json.Valid(payload) {
			return nil, fmt.Errorf("payload is not valid JSON")
		}
		ev.Payload = json.RawMessage(payload)
	}
	line, err := json.Marshal(ev)
	if err != nil {
		return nil, err
	}
	f, err := os.OpenFile(p, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	if _, err := f.Write(append(line, '\n')); err != nil {
		return nil, err
	}
	return ev, nil
}

// Seal closes the open shard: it is renamed to a numbered sealed shard plus a
// manifest carrying the content hash and the event_id list, then made
// read-only. Sealed shards are never edited in place.
func Seal(r *root.Roots, harness string) (*Shard, error) {
	mid, err := config.MachineID(r.Sys)
	if err != nil {
		return nil, err
	}
	dir := filepath.Join(SessionsRoot(r), harness, mid)
	open := filepath.Join(dir, openPrefix+mid+".jsonl")
	if _, err := os.Stat(open); err != nil {
		return nil, fmt.Errorf("no open shard for harness %q (hub session append --harness %s)", harness, harness)
	}
	// Seal joins Append's single-writer protocol: without this lock an
	// in-flight Append writes into the shard mid-seal and the manifest hash
	// desyncs forever (peers then reject every future export of this machine).
	lf, err := os.OpenFile(filepath.Join(dir, "."+openPrefix+mid+".jsonl.lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	defer lf.Close()
	if err := syscall.Flock(int(lf.Fd()), syscall.LOCK_EX); err != nil {
		return nil, fmt.Errorf("flock: %w", err)
	}
	defer syscall.Flock(int(lf.Fd()), syscall.LOCK_UN)
	ents, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	// number from the HIGHEST existing sealed shard, not from the count:
	// post-import cleanup removes shards, and count+1 then silently renames
	// over a surviving sealed shard, destroying published content.
	n := 0
	for _, e := range ents {
		if strings.HasSuffix(e.Name(), SealedExt) {
			var k int
			if _, perr := fmt.Sscanf(e.Name(), "%4d-", &k); perr == nil && k > n {
				n = k
			}
		}
	}
	base := fmt.Sprintf("%04d-%s", n+1, mid)
	target := filepath.Join(dir, base+SealedExt)
	if _, err := os.Stat(target); err == nil {
		return nil, fmt.Errorf("sealed shard %s already exists (refusing to overwrite published content)", base+SealedExt)
	}
	if err := os.Rename(open, target); err != nil {
		return nil, err
	}
	if err := os.Chmod(target, 0o444); err != nil {
		return nil, err
	}
	sha, size, err := HashFile(target)
	if err != nil {
		return nil, err
	}
	evs := readEvents(target)
	ids := make([]string, 0, len(evs))
	for _, e := range evs {
		ids = append(ids, e.EventID)
	}
	man := map[string]any{
		"schema":     "1",
		"harness":    harness,
		"machine_id": mid,
		"shard":      base + SealedExt,
		"sha256":     sha,
		"size":       size,
		"events":     len(evs),
		"event_ids":  ids,
		"sealed_at":  time.Now().UTC().Format(time.RFC3339Nano),
	}
	mb, err := json.MarshalIndent(man, "", "  ")
	if err != nil {
		return nil, err
	}
	if err := os.WriteFile(filepath.Join(dir, base+ManifestExt), mb, 0o444); err != nil {
		return nil, err
	}
	// sealing publishes this shard locally: record its hash and event ids so
	// the inbox never re-offers it and an import stays idempotent.
	if err := withIndexLock(r, func() error {
		sidx := shardIndex{}
		if err := loadIndex(ShardIndexPath(r), &sidx); err != nil {
			return err
		}
		if sidx == nil {
			sidx = shardIndex{}
		}
		sidx[harness+"/"+mid+"/"+base+SealedExt] = sha
		if err := saveIndex(ShardIndexPath(r), sidx); err != nil {
			return err
		}
		seen := seenIndex{}
		if err := loadIndex(SeenPath(r), &seen); err != nil {
			return err
		}
		if seen == nil {
			seen = seenIndex{}
		}
		hm := seen[harness]
		if hm == nil {
			hm = map[string]string{}
			seen[harness] = hm
		}
		for _, e := range evs {
			hm[e.EventID] = e.TS
		}
		return saveIndex(SeenPath(r), seen)
	}); err != nil {
		return nil, err
	}
	return &Shard{Harness: harness, MachineID: mid, Name: base + SealedExt,
		State: "sealed", Events: len(evs), Size: size, SHA256: sha}, nil
}

func readEvents(p string) []Event {
	f, err := os.Open(p)
	if err != nil {
		return nil
	}
	defer f.Close()
	var out []Event
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var e Event
		if err := json.Unmarshal([]byte(line), &e); err == nil {
			out = append(out, e)
		}
	}
	return out
}

// List returns the shards under the sessions root. A tree that cannot be fully
// read must never read as "no shards": the walk used to swallow every
// WalkDir/hash failure with a bare `return nil`, so a corrupted or unreadable
// shard vanished from `hub session list`, from `hub session inbox`, and from
// the hub_session_list MCP tool with no trace — the same invisibility class as
// the sealed-shard losses fixed in 3A. Failures are collected and surfaced as a
// partial-scan error while the shards that WERE read stay available.
//
// External behavior change (authorized 2026-12-21): callers hard-fail on
// error, so a damaged tree now yields rc=1 / MCP failure with the offending
// paths named, instead of a clean-looking short list. Only damage changes
// behavior: a healthy tree is byte-for-byte unchanged, and a machine with no
// sessions root yet keeps answering an empty list with no error.
func List(r *root.Roots, harness string) ([]Shard, error) {
	base := SessionsRoot(r)
	if _, serr := os.Lstat(base); serr != nil {
		// A machine that has never appended has NO sessions root at all, and
		// `hub session list` / `inbox` answered shards=0 / rc=0 there before this
		// change (probe on the pre-change binary). Absence is normal, not damage:
		// keep the empty-success contract. Any other Lstat failure (EACCES,
		// ENOTDIR on the path) is damage and must surface.
		if os.IsNotExist(serr) {
			return []Shard{}, nil
		}
		return nil, serr
	}
	out := []Shard{}
	var partial []string
	err := filepath.WalkDir(base, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			partial = append(partial, filepath.ToSlash(p)+": "+err.Error())
			return nil // keep scanning; a partial list beats a fabricated empty one
		}
		if d.IsDir() || !strings.HasSuffix(d.Name(), ".jsonl") {
			return nil
		}
		rel, rerr := filepath.Rel(base, p)
		if rerr != nil {
			partial = append(partial, filepath.ToSlash(p)+": "+rerr.Error())
			return nil
		}
		segs := strings.Split(filepath.ToSlash(rel), "/")
		if len(segs) != 3 {
			return nil
		}
		if harness != "" && segs[0] != harness {
			return nil
		}
		state := "open"
		if strings.HasSuffix(d.Name(), SealedExt) {
			state = "sealed"
		}
		sha, size, events, herr := hashAndCount(p)
		if herr != nil {
			partial = append(partial, filepath.ToSlash(p)+": "+herr.Error())
			return nil
		}
		out = append(out, Shard{Harness: segs[0], MachineID: segs[1], Name: segs[2],
			State: state, Events: events, Size: size, SHA256: sha})
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Harness != out[j].Harness {
			return out[i].Harness < out[j].Harness
		}
		if out[i].MachineID != out[j].MachineID {
			return out[i].MachineID < out[j].MachineID
		}
		return out[i].Name < out[j].Name
	})
	if len(partial) > 0 {
		return out, fmt.Errorf("partial scan (results incomplete): %s", strings.Join(partial, "; "))
	}
	return out, nil
}

type seenIndex map[string]map[string]string // harness -> event_id -> ts
type shardIndex map[string]string           // harness/machine/shard -> sha256

func loadIndex(path string, v any) error {
	b, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	return json.Unmarshal(b, v)
}

func saveIndex(path string, v any) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	return atomicio.Write(path, b, atomicio.Options{})
}

// withIndexLock serializes the seen/shard index read-modify-write cycles
// (audit 02 D-S2): Append only ever flocked the open shard file, Seal and
// Import had no protection at all — probe S4: 8 concurrent imports left 1
// index key and 4/8 rename failures.
func withIndexLock(r *root.Roots, fn func() error) error {
	if err := os.MkdirAll(stateDir(r.Sys), 0o700); err != nil {
		return err
	}
	f, err := os.OpenFile(filepath.Join(stateDir(r.Sys), "session.lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX); err != nil {
		return err
	}
	defer syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
	return fn()
}

func SeenPath(r *root.Roots) string { return filepath.Join(stateDir(r.Sys), seenFile) }

// ShardIndexPath returns the machine-local imported-shard index path.
func ShardIndexPath(r *root.Roots) string { return filepath.Join(stateDir(r.Sys), shardIdxFile) }

// Inbox lists sealed shards that arrived from other machines and have not been
// ingested into this machine's event index yet.
func Inbox(r *root.Roots) ([]Shard, error) {
	mid, err := config.MachineID(r.Sys)
	if err != nil {
		return nil, err
	}
	idx := shardIndex{}
	if err := loadIndex(ShardIndexPath(r), &idx); err != nil {
		return nil, err
	}
	shards, err := List(r, "")
	if err != nil {
		return nil, err
	}
	out := []Shard{}
	for _, s := range shards {
		if s.State != "sealed" || s.MachineID == mid {
			continue
		}
		if _, ok := idx[s.Harness+"/"+s.MachineID+"/"+s.Name]; !ok {
			out = append(out, s)
		}
	}
	return out, nil
}

// Import copies sealed shards found under fromDir (a sessions root or a
// HUB_ROOT) into this machine's sessions tree and deduplicates events by
// event_id. Re-running with the same input changes nothing.
func Import(r *root.Roots, fromDir string) (*Report, error) {
	rep := &Report{From: fromDir, Notes: []string{}}
	localMid, _ := config.MachineID(r.Sys)
	src, err := resolveSessionsRoot(fromDir)
	if err != nil {
		return nil, err
	}
	// D-S2: seen/shard indexes are read-modify-write; serialize Seal/Import
	// under an exclusive flock.
	if err := withIndexLock(r, func() error {
		seen := seenIndex{}
		if err := loadIndex(SeenPath(r), &seen); err != nil {
			return err
		}
		if seen == nil {
			seen = seenIndex{}
		}
		sidx := shardIndex{}
		if err := loadIndex(ShardIndexPath(r), &sidx); err != nil {
			return err
		}
		if sidx == nil {
			sidx = shardIndex{}
		}

		werr := filepath.WalkDir(src, func(p string, d os.DirEntry, err error) error {
			if err != nil {
				// D-S4: an unreadable subtree must be visible in the report,
				// not a clean "imported nothing" success (probe S2).
				rep.Notes = append(rep.Notes, "unreadable: "+filepath.ToSlash(p)+": "+err.Error())
				return nil
			}
			if d.IsDir() {
				return nil
			}
			name := d.Name()
			if !strings.HasSuffix(name, SealedExt) {
				return nil
			}
			rel, rerr := filepath.Rel(src, p)
			if rerr != nil {
				return nil
			}
			segs := strings.Split(filepath.ToSlash(rel), "/")
			if len(segs) != 3 {
				rep.Notes = append(rep.Notes, "skip (layout): "+filepath.ToSlash(rel))
				return nil
			}
			harness, srcMid := segs[0], segs[1]
			if localMid != "" && srcMid == localMid {
				rep.Notes = append(rep.Notes, "skip (own device shard, indexed at seal): "+harness+"/"+srcMid+"/"+segs[2])
				return nil
			}
			rep.ShardsSeen++
			sha, _, herr := HashFile(p)
			if herr != nil {
				rep.Notes = append(rep.Notes, "skip (unreadable): "+filepath.ToSlash(rel))
				return nil
			}
			// D-S3: the received manifest's sha256 had no consumer anywhere — a
			// manifest claiming all zeros imported clean (probe S1). Verify the
			// payload against the claim before trusting the shard at all.
			if mb, merr := os.ReadFile(strings.TrimSuffix(p, SealedExt) + ManifestExt); merr == nil {
				var man struct {
					SHA256 string `json:"sha256"`
				}
				if json.Unmarshal(mb, &man) == nil && man.SHA256 != "" && man.SHA256 != sha {
					rep.Notes = append(rep.Notes, "skip (manifest sha mismatch): "+filepath.ToSlash(rel))
					return nil
				}
			}
			key := harness + "/" + srcMid + "/" + segs[2]
			target := filepath.Join(SessionsRoot(r), harness, srcMid, segs[2])
			if st, serr := os.Stat(target); serr == nil && st.Mode().IsRegular() {
				tsha, _, _ := HashFile(target)
				if tsha == sha {
					rep.ShardsSkipped++
				} else {
					// D-S1 (Critical): the incoming payload must not be dropped
					// while its events are marked ingested — land it under a
					// disambiguated name so peer events stay reachable, and
					// never touch the local sealed shard (immutability).
					rep.ShardConflicts++
					ckey := harness + "/" + srcMid + "/" +
						strings.TrimSuffix(segs[2], SealedExt) + ".conflict-" + sha[:8] + SealedExt
					ctarget := filepath.Join(SessionsRoot(r), harness, srcMid, filepath.Base(ckey))
					data, rerr := os.ReadFile(p)
					if rerr != nil {
						rep.Notes = append(rep.Notes, "skip (read): "+key)
						return nil
					}
					if werr := atomicio.Write(ctarget, data, atomicio.Options{Mode: 0o444}); werr != nil {
						rep.Notes = append(rep.Notes, "skip (conflict-copy): "+ckey)
						return nil
					}
					cMan := strings.TrimSuffix(p, SealedExt) + ManifestExt
					if mb, merr := os.ReadFile(cMan); merr == nil && mb != nil {
						if werr := os.WriteFile(strings.TrimSuffix(ctarget, SealedExt)+ManifestExt, mb, 0o444); werr != nil {
							rep.Notes = append(rep.Notes, "note (conflict manifest copy failed): "+ckey)
						}
					}
					rep.Notes = append(rep.Notes, "CONFLICT (same shard name, different content, incoming kept as "+ckey+"): "+key)
					key = ckey
				}
			} else {
				if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
					rep.Notes = append(rep.Notes, "skip (mkdir): "+key)
					return nil
				}
				data, rerr := os.ReadFile(p)
				if rerr != nil {
					rep.Notes = append(rep.Notes, "skip (read): "+key)
					return nil
				}
				// atomicio: unique temp name + flock + fsync + verify (audit 02:
				// fixed-name .tmp renames raced under concurrent imports).
				if err := atomicio.Write(target, data, atomicio.Options{Mode: 0o444}); err != nil {
					rep.Notes = append(rep.Notes, "skip (write): "+key)
					return nil
				}
				// carry the manifest along when present
				manSrc := strings.TrimSuffix(p, SealedExt) + ManifestExt
				if _, err := os.Stat(manSrc); err == nil {
					mb, _ := os.ReadFile(manSrc)
					if mb != nil {
						if werr := os.WriteFile(strings.TrimSuffix(target, SealedExt)+ManifestExt, mb, 0o444); werr != nil {
							// shard landed without its manifest: peers' export validation
							// will skip it, so the failure must be loud (audit 3A P2-1)
							rep.Notes = append(rep.Notes, "warn (manifest copy failed): "+key)
						}
					}
				}
				rep.ShardsCopied++
			}
			sidx[key] = sha
			hm := seen[harness]
			if hm == nil {
				hm = map[string]string{}
				seen[harness] = hm
			}
			for _, ev := range readEvents(p) {
				rep.EventsTotal++
				if _, ok := hm[ev.EventID]; ok {
					rep.EventsDuplicate++
					continue
				}
				hm[ev.EventID] = ev.TS
				rep.EventsNew++
			}
			return nil
		})
		if werr != nil {
			return werr
		}
		if err := saveIndex(SeenPath(r), seen); err != nil {
			return err
		}
		if err := saveIndex(ShardIndexPath(r), sidx); err != nil {
			return err
		}
		return nil
	}); err != nil {
		return nil, err
	}
	return rep, nil
}

func resolveSessionsRoot(dir string) (string, error) {
	cands := []string{
		dir,
		filepath.Join(dir, "shared", filepath.FromSlash(sessionsRel)),
	}
	for _, c := range cands {
		if fi, err := os.Stat(c); err == nil && fi.IsDir() && filepath.Base(c) == "sessions" {
			return c, nil
		}
	}
	return "", fmt.Errorf("%s is neither a sessions root nor a HUB_ROOT (expected %s)", dir, filepath.Join(dir, filepath.FromSlash(sessionsRel)))
}

// DuplicateEventIDs reports event_ids that appear more than once across all
// local shards of a harness (doctor check: append-only discipline).
func DuplicateEventIDs(r *root.Roots) (map[string][]string, error) {
	base := SessionsRoot(r)
	out := map[string][]string{}
	perHarness := map[string]map[string]int{}
	err := filepath.WalkDir(base, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(d.Name(), ".jsonl") {
			return nil
		}
		rel, rerr := filepath.Rel(base, p)
		if rerr != nil {
			return nil
		}
		segs := strings.Split(filepath.ToSlash(rel), "/")
		if len(segs) != 3 {
			return nil
		}
		m := perHarness[segs[0]]
		if m == nil {
			m = map[string]int{}
			perHarness[segs[0]] = m
		}
		for _, ev := range readEvents(p) {
			m[ev.EventID]++
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	for h, m := range perHarness {
		var dups []string
		for id, n := range m {
			if n > 1 {
				dups = append(dups, fmt.Sprintf("%s x%d", id, n))
			}
		}
		if len(dups) > 0 {
			sort.Strings(dups)
			out[h] = dups
		}
	}
	return out, nil
}
