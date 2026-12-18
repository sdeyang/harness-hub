package cas

// Phase-3 3E batch10 (P2-3/P2-4): Put used a FIXED temp name ".tmp-<sha>"
// with O_EXCL — concurrent Puts of the same blob failed 23/24, and a crash
// leftover blocked that blob's Put forever. Temp names are now unique.

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func hashOf(b []byte) string {
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}

func TestPutSurvivesCrashLeftoverTemp(t *testing.T) {
	r := newRoots(t)
	src := filepath.Join(t.TempDir(), "blob")
	if err := os.WriteFile(src, []byte("payload-3e"), 0o644); err != nil {
		t.Fatal(err)
	}
	sha := hashOf([]byte("payload-3e"))
	// simulate a crash leftover under the OLD fixed name
	if err := os.MkdirAll(BlobPath(r, sha)[:len(BlobPath(r, sha))-len(filepath.Base(sha))], 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(filepath.Dir(BlobPath(r, sha)), ".tmp-"+sha), []byte("stale"), 0o444); err != nil {
		t.Fatal(err)
	}
	got, _, _, err := Put(r, src, "", "")
	if err != nil || got != sha {
		t.Fatalf("crash leftover blocked Put (old behavior): got=%s err=%v", got, err)
	}
}

func TestPutConcurrentSameBlob(t *testing.T) {
	r := newRoots(t)
	src := filepath.Join(t.TempDir(), "blob")
	if err := os.WriteFile(src, []byte("concurrent-3e"), 0o644); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	errs := make([]error, 8)
	for i := range errs {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, _, _, errs[i] = Put(r, src, "", "")
		}(i)
	}
	wg.Wait()
	for i, e := range errs {
		if e != nil {
			t.Fatalf("concurrent Put %d failed (old fixed-name O_EXCL lost 23/24 races): %v", i, e)
		}
	}
	// no temp litter left in the blob dir
	ents, err := os.ReadDir(filepath.Dir(BlobPath(r, hashOf([]byte("concurrent-3e")))))
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range ents {
		if strings.HasPrefix(e.Name(), ".tmp-") {
			t.Fatalf("temp litter left behind: %s", e.Name())
		}
	}
}
