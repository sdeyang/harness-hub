// Package memseal seals and verifies the integrity of shared/memory.
//
// The seal is a read-only operation against shared/: it hashes every memory
// entry (via kbindex.ListMemory) and records the digests in a hub-owned
// derived file under hub/var (never inside shared/). `--verify` recomputes
// and compares; nothing is ever deleted or modified in shared/memory.
package memseal

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"hub/internal/atomicio"
	"hub/internal/kbindex"
	"hub/internal/root"
)

// Entry is one sealed memory entry.
type Entry struct {
	Path   string `json:"path"`
	SHA256 string `json:"sha256"`
	Size   int64  `json:"size"`
}

// Record is the on-disk seal document (hub/var/memory-seal.json).
type Record struct {
	SealedAt   string  `json:"sealed_at"`
	Count      int     `json:"count"`
	RootDigest string  `json:"root_digest"`
	Entries    []Entry `json:"entries"`
}

// SealPath returns the seal record location (hub-owned derived data).
func SealPath(r *root.Roots) string {
	return filepath.Join(r.Sys, "var", "memory-seal.json")
}

func rootDigest(entries []Entry) string {
	lines := make([]string, 0, len(entries))
	for _, e := range entries {
		lines = append(lines, fmt.Sprintf("%s:%s:%d", e.Path, e.SHA256, e.Size))
	}
	sort.Strings(lines)
	h := sha256.Sum256([]byte(strings.Join(lines, "\n")))
	return hex.EncodeToString(h[:])
}

func toEntries(mem []kbindex.MemoryEntry) []Entry {
	out := make([]Entry, 0, len(mem))
	for _, m := range mem {
		out = append(out, Entry{Path: m.Path, SHA256: m.SHA256, Size: m.Size})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	return out
}

// Seal hashes every shared/memory entry and atomically writes the seal
// record under hub/var. Read-only against shared/; never deletes.
func Seal(r *root.Roots) (*Record, error) {
	mem, err := kbindex.ListMemory(r)
	if err != nil {
		return nil, err
	}
	rec := &Record{
		SealedAt: time.Now().UTC().Format(time.RFC3339),
		Count:    len(mem),
		Entries:  toEntries(mem),
	}
	if rec.Entries == nil {
		rec.Entries = []Entry{}
	}
	rec.RootDigest = rootDigest(rec.Entries)
	data, err := json.MarshalIndent(rec, "", "  ")
	if err != nil {
		return nil, err
	}
	target := SealPath(r)
	if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
		return nil, err
	}
	if err := atomicio.Write(target, append(data, '\n'), atomicio.Options{}); err != nil {
		return nil, err
	}
	return rec, nil
}

// Verify recomputes the memory hashes and compares against the seal record.
// drift lists per-entry differences (missing now / added since / hash
// mismatch). A missing seal record is an error, not drift.
func Verify(r *root.Roots) (*Record, []string, error) {
	data, err := os.ReadFile(SealPath(r))
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil, fmt.Errorf("no seal record at %s; run `hub memory seal` first", SealPath(r))
		}
		return nil, nil, err
	}
	var rec Record
	if err := json.Unmarshal(data, &rec); err != nil {
		return nil, nil, fmt.Errorf("seal record corrupt: %w", err)
	}
	mem, err := kbindex.ListMemory(r)
	if err != nil {
		return nil, nil, err
	}
	now := toEntries(mem)

	byPath := make(map[string]Entry, len(rec.Entries))
	for _, e := range rec.Entries {
		byPath[e.Path] = e
	}
	drift := []string{} // never nil: JSON consumers must see [], not null
	for _, e := range now {
		old, ok := byPath[e.Path]
		if !ok {
			drift = append(drift, fmt.Sprintf("added since seal: %s", e.Path))
			continue
		}
		if old.SHA256 != e.SHA256 || old.Size != e.Size {
			drift = append(drift, fmt.Sprintf("changed since seal: %s", e.Path))
		}
		delete(byPath, e.Path)
	}
	for p := range byPath {
		drift = append(drift, fmt.Sprintf("missing now: %s", p))
	}
	sort.Strings(drift)
	return &rec, drift, nil
}
