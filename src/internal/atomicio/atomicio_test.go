package atomicio

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestWriteAndOverwriteWithBackup(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "f.txt")
	if err := Write(target, []byte("v1"), Options{}); err != nil {
		t.Fatal(err)
	}
	bdir := filepath.Join(dir, "backups")
	if err := Write(target, []byte("v2"), Options{BackupDir: bdir, BackupRel: "f.txt"}); err != nil {
		t.Fatal(err)
	}
	cur, _ := os.ReadFile(target)
	if string(cur) != "v2" {
		t.Errorf("target=%q", cur)
	}
	list, err := ListBackups(bdir)
	if err != nil || len(list) != 1 {
		t.Fatalf("backups=%v err=%v", list, err)
	}
	bdata, _ := os.ReadFile(filepath.Join(bdir, list[0]))
	if string(bdata) != "v1" {
		t.Errorf("backup=%q want v1", bdata)
	}
	// restore = write backup content back (backs up current v2)
	if err := Write(target, bdata, Options{BackupDir: bdir, BackupRel: "f.txt"}); err != nil {
		t.Fatal(err)
	}
	cur, _ = os.ReadFile(target)
	if string(cur) != "v1" {
		t.Errorf("after restore target=%q", cur)
	}
}

func TestWriteRequiresExistingDir(t *testing.T) {
	dir := t.TempDir()
	if err := Write(filepath.Join(dir, "nope", "f"), []byte("x"), Options{}); err == nil {
		t.Error("expected error for missing parent dir")
	}
}

func TestRefuseSymlinkTarget(t *testing.T) {
	dir := t.TempDir()
	outside := filepath.Join(dir, "real")
	os.WriteFile(outside, []byte("orig"), 0o644)
	link := filepath.Join(dir, "link")
	if err := os.Symlink(outside, link); err != nil {
		t.Fatal(err)
	}
	if err := Write(link, []byte("evil"), Options{}); err == nil {
		t.Error("expected refusal to write through symlink")
	}
	b, _ := os.ReadFile(outside)
	if string(b) != "orig" {
		t.Errorf("outside file modified: %q", b)
	}
}

func TestDryRun(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "f.txt")
	if err := Write(target, []byte("x"), Options{DryRun: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(target); !os.IsNotExist(err) {
		t.Error("dry-run created the file")
	}
}

func TestVerifyFailureLeavesNoTemp(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "f.txt")
	if err := Write(target, []byte("original"), Options{}); err != nil {
		t.Fatal(err)
	}
	err := Write(target, []byte("newcontent"), Options{FailVerify: true})
	if err == nil {
		t.Fatal("expected injected failure")
	}
	cur, _ := os.ReadFile(target)
	if string(cur) != "original" {
		t.Errorf("target corrupted: %q", cur)
	}
	ents, _ := os.ReadDir(dir)
	for _, e := range ents {
		if strings.HasPrefix(e.Name(), ".tmp-") {
			t.Errorf("orphan temp left: %s", e.Name())
		}
	}
}

func TestSweep(t *testing.T) {
	old := SweepMinAge
	SweepMinAge = 0
	defer func() { SweepMinAge = old }()
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, ".tmp-f-111"), []byte("x"), 0o600)
	os.WriteFile(filepath.Join(dir, ".tmp-f-222"), []byte("x"), 0o600)
	os.WriteFile(filepath.Join(dir, "keep.txt"), []byte("k"), 0o600)
	n, err := Sweep(dir)
	if err != nil || n != 2 {
		t.Fatalf("sweep=%d err=%v", n, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "keep.txt")); err != nil {
		t.Error("sweep removed a non-temp file")
	}
}

func TestConcurrentWritersSerialize(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "f.txt")
	var wg sync.WaitGroup
	errs := make([]error, 8)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			errs[i] = Write(target, bytes.Repeat([]byte(fmt.Sprintf("%d", i)), 4000), Options{ChunkDelay: time.Millisecond})
		}(i)
	}
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Fatalf("writer %d: %v", i, err)
		}
	}
	b, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	// final content must be exactly one writer's payload (no interleaving)
	ok := false
	for i := 0; i < 8; i++ {
		if bytes.Equal(b, bytes.Repeat([]byte(fmt.Sprintf("%d", i)), 4000)) {
			ok = true
		}
	}
	if !ok {
		t.Errorf("interleaved/corrupted content, len=%d", len(b))
	}
}
