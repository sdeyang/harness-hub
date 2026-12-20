package cas

// Batch13 (streaming Put). Put used to hash and place blobs through memory:
// os.ReadFile + in-memory hash + a full post-write re-read, so peak RSS was
// ~2x the blob size — measured 2,113 MB for a 1 GiB blob against the deployed
// binary, versus 12.5 MB after streaming (hashx.File + io.Copy). Two guards
// had NO test at all before this batch: the size gate (maxBlobSize appeared in
// zero tests) and the streamed placement/verify paths. These tests pin both,
// plus the allocation bound that makes streaming worth having.

import (
	"crypto/sha256"
	"encoding/hex"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// streamHashOf hashes path without buffering it (independent of Put's code path).
func streamHashOf(t *testing.T, path string) string {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		t.Fatal(err)
	}
	return hex.EncodeToString(h.Sum(nil))
}

// patternFile writes n bytes of deterministic non-zero data (a sparse file of
// holes would let a zero-dropping bug pass).
func patternFile(t *testing.T, n int) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "pattern")
	buf := make([]byte, 64*1024)
	for i := range buf {
		buf[i] = byte(i % 251)
	}
	f, err := os.Create(p)
	if err != nil {
		t.Fatal(err)
	}
	for written := 0; written < n; {
		chunk := len(buf)
		if n-written < chunk {
			chunk = n - written
		}
		if _, err := f.Write(buf[:chunk]); err != nil {
			t.Fatal(err)
		}
		written += chunk
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	return p
}

// TestPutSizeGateRejectsOversized pins the gate that the 3A audit added: an
// oversized file must be rejected from stat, and the wording is load-bearing
// (callers surface it verbatim).
func TestPutSizeGateRejectsOversized(t *testing.T) {
	r := newRoots(t)
	src := filepath.Join(t.TempDir(), "oversized")
	f, err := os.Create(src) // sparse: no 1 GiB of data written
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Truncate(maxBlobSize + 1); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	sha, size, existed, err := Put(r, src, "", "")
	if err == nil {
		t.Fatal("oversized blob accepted")
	}
	if !strings.Contains(err.Error(), "blob too large") {
		t.Fatalf("size gate wording changed: %v", err)
	}
	if sha != "" || size != 0 || existed {
		t.Fatalf("oversized Put must return zero values, got sha=%q size=%d existed=%v", sha, size, existed)
	}
	if ent, rerr := os.ReadDir(casRoot(r)); rerr == nil && len(ent) > 0 {
		t.Fatalf("oversized Put stored %d entries under %s", len(ent), casRoot(r))
	}
}

// TestPutStreamedRoundTrip covers a blob far larger than io.Copy's 32 KiB
// buffer, so a truncated stream cannot pass.
func TestPutStreamedRoundTrip(t *testing.T) {
	r := newRoots(t)
	src := patternFile(t, 5*1024*1024)
	want := streamHashOf(t, src)
	got, size, existed, err := Put(r, src, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Fatalf("streamed hash mismatch: got %s want %s", got, want)
	}
	if size != 5*1024*1024 {
		t.Fatalf("size = %d, want %d", size, 5*1024*1024)
	}
	if existed {
		t.Fatal("fresh Put reports existed")
	}
	blob := BlobPath(r, got)
	a, err := os.ReadFile(src)
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(blob)
	if err != nil {
		t.Fatal(err)
	}
	if string(a) != string(b) {
		t.Fatal("placed blob bytes differ from source")
	}
	st, err := os.Stat(blob)
	if err != nil {
		t.Fatal(err)
	}
	if st.Mode().Perm() != 0o444 {
		t.Fatalf("blob mode = %v, want 444", st.Mode().Perm())
	}
	// No temp litter from the streamed placement.
	ents, err := os.ReadDir(filepath.Dir(blob))
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range ents {
		if strings.HasPrefix(e.Name(), ".tmp-") {
			t.Fatalf("temp litter left behind: %s", e.Name())
		}
	}
}

// TestPutAllocationsBoundedByStream is the regression gate for the streaming
// change: a 64 MiB blob must not be buffered. The old path allocated the blob
// twice (slurp + post-write re-read) = ~128 MiB; streaming allocates copy
// buffers only.
func TestPutAllocationsBoundedByStream(t *testing.T) {
	r := newRoots(t)
	src := patternFile(t, 64*1024*1024)
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	if _, _, _, err := Put(r, src, "", ""); err != nil {
		t.Fatal(err)
	}
	runtime.ReadMemStats(&after)
	allocated := after.TotalAlloc - before.TotalAlloc
	const budget = 8 * 1024 * 1024
	if allocated > budget {
		t.Fatalf("Put allocated %d bytes for a 64 MiB blob; streaming regressed (budget %d)", allocated, budget)
	}
}

// TestPutExistingBlobVerifiedStreamed covers the streamed re-hash of an
// existing blob: a size match is not identity, and the REJECT wording carries
// the recomputed hash.
func TestPutExistingBlobVerifiedStreamed(t *testing.T) {
	r := newRoots(t)
	src := patternFile(t, 1024*1024)
	sha, _, existed, err := Put(r, src, "", "")
	if err != nil || existed {
		t.Fatalf("first Put: existed=%v err=%v", existed, err)
	}
	blob := BlobPath(r, sha)
	// same content again -> hit
	if _, _, existed, err := Put(r, src, "", ""); err != nil || !existed {
		t.Fatalf("re-Put of same content: existed=%v err=%v", existed, err)
	}
	// corrupt the blob at the same size -> refuse, do not overwrite.
	// Must be content the source does NOT have (patternFile is deterministic,
	// so a second same-length pattern file would be byte-identical).
	bad := make([]byte, 1024*1024)
	for i := range bad {
		bad[i] = 'C'
	}
	if err := os.Chmod(blob, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(blob, bad, 0o600); err != nil {
		t.Fatal(err)
	}
	_, _, _, err = Put(r, src, "", "")
	if err == nil {
		t.Fatal("corrupt existing blob accepted")
	}
	if !strings.Contains(err.Error(), "is corrupt") {
		t.Fatalf("corrupt-blob wording changed: %v", err)
	}
	if !strings.Contains(err.Error(), streamHashOf(t, blob)) {
		t.Fatalf("REJECT wording must name the recomputed hash: %v", err)
	}
}

// TestPutNamedSuccessPath locks the return values on the streamed path: the
// refactor assigns the named returns (sha, size, err) from a streamed hash, so
// a dropped assignment would surface as an empty sha or size 0.
func TestPutNamedSuccessPath(t *testing.T) {
	r := newRoots(t)
	src := patternFile(t, 300*1024)
	want := streamHashOf(t, src)
	sha, size, existed, err := Put(r, src, want, "b13-ref")
	if err != nil {
		t.Fatal(err)
	}
	if sha != want || size != 300*1024 || existed {
		t.Fatalf("named success path: sha=%q size=%d existed=%v", sha, size, existed)
	}
	ref := filepath.Join(r.Shared, "data", "refs", "b13-ref.json")
	b, err := os.ReadFile(ref)
	if err != nil {
		t.Fatalf("ref not written: %v", err)
	}
	if !strings.Contains(string(b), want) {
		t.Fatalf("ref content %q lacks sha %s", string(b), want)
	}
}
