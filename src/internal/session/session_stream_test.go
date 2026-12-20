package session

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"hub/internal/root"
)

// shardPath returns (and creates) sessionsRoot/<harness>/<machine> for <name>.
func shardPath(t *testing.T, r *root.Roots, harness, machine, name string) string {
	t.Helper()
	dir := filepath.Join(SessionsRoot(r), harness, machine)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	return filepath.Join(dir, name)
}

// TestHashAndCountEquivalence pins the single-pass helper against the two
// functions it replaces: the sha must equal HashFile's and the count must equal
// countLines' on every shape a shard can take, including the one shape where a
// 1 MiB Scanner stops early (an oversized line) — there the count stops with
// countLines' count while the hash must still cover the WHOLE file.
func TestHashAndCountEquivalence(t *testing.T) {
	mk := func(t *testing.T, body []byte) string {
		t.Helper()
		p := filepath.Join(t.TempDir(), "shard.jsonl")
		if err := os.WriteFile(p, body, 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	long := bytes.Repeat([]byte("x"), 2<<20) // > 1 MiB scanner token cap
	cases := []struct {
		name string
		body []byte
	}{
		{"empty", nil},
		{"single line", []byte(`{"e":1}` + "\n")},
		{"no trailing newline", []byte(`{"e":1}`)},
		{"blank lines counted out", []byte("{\"e\":1}\n\n   \n" + "\t\n" + `{"e":2}` + "\n")},
		{"crlf", []byte("{\"e\":1}\r\n\r\n" + `{"e":2}` + "\r\n")},
		{"oversized token last", append([]byte("{\"e\":1}\n"), append(long, '\n')...)},
		{"oversized token first", append(append(long, '\n'), []byte("{\"e\":1}\n")...)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := mk(t, tc.body)
			wantSHA, wantSize, err := HashFile(p)
			if err != nil {
				t.Fatal(err)
			}
			wantCount := countLines(p)
			sha, size, n, err := hashAndCount(p)
			if err != nil {
				t.Fatalf("hashAndCount: %v", err)
			}
			if sha != wantSHA {
				t.Errorf("sha=%s want %s (hash must cover the whole file)", sha, wantSHA)
			}
			if size != wantSize {
				t.Errorf("size=%d want %d", size, wantSize)
			}
			if n != wantCount {
				t.Errorf("events=%d want %d (countLines parity)", n, wantCount)
			}
		})
	}
}

func TestHashAndCountMissingFile(t *testing.T) {
	p := filepath.Join(t.TempDir(), "nope.jsonl")
	if _, _, _, err := hashAndCount(p); err == nil {
		t.Fatal("missing shard must report an error")
	}
}

// TestListUnreadableShardIsSurfaced: the old walk swallowed hash failures, so a
// corrupted shard silently disappeared from `hub session list`. A damaged tree
// must now report an error AND keep the shards that were readable.
func TestListUnreadableShardIsSurfaced(t *testing.T) {
	r := newRoots(t)
	good := shardPath(t, r, "hermes", "machA", "000001.jsonl")
	bad := shardPath(t, r, "hermes", "machA", "000002.jsonl")
	if err := os.WriteFile(good, []byte(`{"e":1}`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(bad, []byte(`{"e":2}`+"\n"), 0o000); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(bad, 0o644) })

	out, err := List(r, "")
	if err == nil {
		t.Fatalf("unreadable shard must surface: got %d shards, nil error", len(out))
	}
	if len(out) != 1 || out[0].Name != "000001.jsonl" {
		t.Errorf("readable shards must survive a partial scan: %+v", out)
	}
	if !strings.Contains(err.Error(), "partial scan") {
		t.Errorf("error must say partial scan: %v", err)
	}
	if !strings.Contains(err.Error(), filepath.ToSlash(bad)) {
		t.Errorf("error must name the offending path %s: %v", bad, err)
	}
}

// TestListUnreadableDirectoryIsSurfaced: WalkDir hands the callback a directory
// error; the old code returned nil there, hiding a whole subtree.
func TestListUnreadableDirectoryIsSurfaced(t *testing.T) {
	r := newRoots(t)
	good := shardPath(t, r, "hermes", "machA", "000001.jsonl")
	if err := os.WriteFile(good, []byte(`{"e":1}`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	locked := filepath.Join(SessionsRoot(r), "codex", "machB")
	inner := filepath.Join(locked, "000009.jsonl")
	if err := os.MkdirAll(locked, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(inner, []byte(`{"e":9}`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(locked, 0o000); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(locked, 0o755) })

	out, err := List(r, "")
	if err == nil {
		t.Fatalf("unreadable directory must surface, got %+v", out)
	}
	if len(out) != 1 || out[0].Name != "000001.jsonl" {
		t.Errorf("shards outside the locked dir must survive: %+v", out)
	}
	if !strings.Contains(err.Error(), filepath.ToSlash(locked)) {
		t.Errorf("error must name the locked directory: %v", err)
	}
}

// TestListHealthyTreeIsUnchanged: the authorized external-behavior change must
// not touch the good path — no error, same fields, same order.
func TestListHealthyTreeIsUnchanged(t *testing.T) {
	r := newRoots(t)
	for _, n := range []string{"000002.jsonl", "000001.jsonl"} {
		p := shardPath(t, r, "hermes", "machA", n)
		if err := os.WriteFile(p, []byte("{\"e\":1}\n\n{\"e\":2}\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	p := shardPath(t, r, "codex", "machZ", "000001.sealed.jsonl")
	if err := os.WriteFile(p, []byte("{\"e\":1}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// non-shard noise must stay ignored
	if err := os.WriteFile(filepath.Join(SessionsRoot(r), "README.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	// depth != 3 must stay ignored: one shallow and one nested .jsonl
	shallow := filepath.Join(SessionsRoot(r), "stray.jsonl")
	nested := filepath.Join(SessionsRoot(r), "hermes", "machA", "sub", "000003.jsonl")
	for _, p := range []string{shallow, nested} {
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("{\"e\":1}\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	out, err := List(r, "")
	if err != nil {
		t.Fatalf("healthy tree must not error: %v", err)
	}
	if len(out) != 3 {
		t.Fatalf("shards=%+v", out)
	}
	// sorted harness, machine, name
	if out[0].Harness != "codex" || out[1].Name != "000001.jsonl" || out[2].Name != "000002.jsonl" {
		t.Errorf("order=%+v", out)
	}
	if out[0].State != "sealed" {
		t.Errorf("sealed state=%q", out[0].State)
	}
	if out[1].Events != 2 {
		t.Errorf("events=%d want 2 (blank line not counted)", out[1].Events)
	}
	sha, size, err := HashFile(filepath.Join(SessionsRoot(r), "hermes", "machA", "000001.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	if out[1].SHA256 != sha || out[1].Size != size {
		t.Errorf("sha/size=%s/%d want %s/%d", out[1].SHA256, out[1].Size, sha, size)
	}
	// harness filter keeps working
	only, err := List(r, "codex")
	if err != nil || len(only) != 1 || only[0].Harness != "codex" {
		t.Errorf("filtered list=%+v err=%v", only, err)
	}
}

// TestListNoSessionsRootIsNormal: a machine that has never appended has no
// sessions root. The pre-change binary answered shards=0 / pending_shards=0 at
// rc=0 there (probe on hub/dist/bin/hub), so absence must stay an empty
// success — the authorized change covers DAMAGE only.
func TestListNoSessionsRootIsNormal(t *testing.T) {
	r := newRoots(t)
	base := SessionsRoot(r)
	if err := os.RemoveAll(base); err != nil {
		t.Fatal(err)
	}
	out, err := List(r, "")
	if err != nil {
		t.Errorf("missing sessions root is normal state, got err=%v", err)
	}
	if len(out) != 0 {
		t.Errorf("missing root must list nothing: %+v", out)
	}
	in, ierr := Inbox(r)
	if ierr != nil || len(in) != 0 {
		t.Errorf("Inbox on a fresh machine=%+v err=%v (want 0, nil)", in, ierr)
	}
}

// TestListUnreadableRootIsSurfaced: the same root made unreadable (not absent)
// is damage, and the whole tree going missing must not read as an empty one.
func TestListUnreadableRootIsSurfaced(t *testing.T) {
	r := newRoots(t)
	p := shardPath(t, r, "hermes", "machA", "000001.jsonl")
	if err := os.WriteFile(p, []byte(`{"e":1}`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	base := SessionsRoot(r)
	if err := os.Chmod(base, 0o000); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(base, 0o755) })
	out, err := List(r, "")
	if err == nil {
		t.Fatalf("unreadable sessions root must surface, got %+v", out)
	}
	if _, ierr := Inbox(r); ierr == nil {
		t.Error("Inbox must propagate an unreadable sessions root")
	}
}
