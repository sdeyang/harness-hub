package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"hub/internal/hashx"
	"hub/internal/hubinit"
	"hub/internal/root"
)

// The CLI's stdout is a published contract: gate scripts, cron monitors and
// agent skills parse these lines and JSON keys. Audit 04 recorded that the rc
// table was pinned (rcbaseline_test.go) while the OUTPUT SHAPES of the command
// families had no Go test at all — a renamed key or a reflowed line breaks
// consumers with no test failing. This file pins the shapes of the families that
// carry data-safety or sync meaning. Assertions target the stable vocabulary
// (keys, prefixes, trailers, counts), not machine-specific values.

// captureOutput runs Run(args) with os.Stdout / os.Stderr redirected to pipes.
// Run writes synchronously, so the writers are closed before reading — no
// goroutine and no pipe-buffer deadlock.
func captureOutput(t *testing.T, args ...string) (rc int, stdout, stderr string) {
	t.Helper()
	outR, outW, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	errR, errW, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	oldOut, oldErr := os.Stdout, os.Stderr
	os.Stdout, os.Stderr = outW, errW
	rc = Run(args)
	os.Stdout, os.Stderr = oldOut, oldErr
	if err := outW.Close(); err != nil {
		t.Fatal(err)
	}
	if err := errW.Close(); err != nil {
		t.Fatal(err)
	}
	b, rerr := io.ReadAll(outR)
	e, rerr2 := io.ReadAll(errR)
	if rerr != nil || rerr2 != nil {
		t.Fatalf("read captured output: %v %v", rerr, rerr2)
	}
	_ = outR.Close()
	_ = errR.Close()
	return rc, string(b), string(e)
}

// fixtureRoot builds a fresh initialized three-domain root and points the CLI at it.
func fixtureRoot(t *testing.T) string {
	t.Helper()
	hubRoot := t.TempDir()
	if err := os.MkdirAll(filepath.Join(hubRoot, "hub"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", t.TempDir())
	t.Setenv("HUB_ROOT", hubRoot)
	r, err := root.ResolveRoot("")
	if err != nil {
		t.Fatal(err)
	}
	if err := hubinit.Run(r, io.Discard, false); err != nil {
		t.Fatal(err)
	}
	return hubRoot
}

// decodeKeys unmarshals a JSON object and asserts its exact key set.
func decodeKeys(t *testing.T, out string) map[string]json.RawMessage {
	t.Helper()
	var m map[string]json.RawMessage
	if err := json.Unmarshal([]byte(out), &m); err != nil {
		t.Fatalf("output is not a JSON object: %v\n%s", err, out)
	}
	return m
}

func wantKeys(t *testing.T, m map[string]json.RawMessage, want ...string) {
	t.Helper()
	if len(m) != len(want) {
		t.Errorf("key set = %v, want exactly %v", keysOf(m), want)
		return
	}
	for _, k := range want {
		if _, ok := m[k]; !ok {
			t.Errorf("missing key %q (got %v)", k, keysOf(m))
		}
	}
}

// jsonStr decodes a JSON string value (empty string when it is not one).
func jsonStr(raw json.RawMessage) string {
	var s string
	_ = json.Unmarshal(raw, &s)
	return s
}

func keysOf(m map[string]json.RawMessage) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}

func TestOutputShapeSessionList(t *testing.T) {
	fixtureRoot(t)
	rc, out, _ := captureOutput(t, "session", "list")
	if rc != 0 || out != "shards=0\n" {
		t.Fatalf("empty list rc=%d out=%q, want rc=0 out=\"shards=0\\n\"", rc, out)
	}
	// Documented asymmetry (NOT fixed — shape change, needs approval): an empty
	// session list encodes as JSON null while session inbox encodes as [].
	rc, out, _ = captureOutput(t, "session", "list", "--json")
	if rc != 0 || strings.TrimSpace(out) != "null" {
		t.Errorf("empty list --json rc=%d out=%q, want null (see STATE.md 待批准)", rc, out)
	}

	rc, _, serr := captureOutput(t, "session", "append", "--harness", "hermes", "--payload", `{"i":1}`)
	if rc != 0 {
		t.Fatalf("append rc=%d stderr=%s", rc, serr)
	}
	rc, out, _ = captureOutput(t, "session", "list")
	if rc != 0 {
		t.Fatalf("list rc=%d", rc)
	}
	lines := strings.Split(strings.TrimSuffix(out, "\n"), "\n")
	if len(lines) != 2 {
		t.Fatalf("want 1 shard line + trailer, got %q", out)
	}
	// exact column contract: harness, machine-id, name, state, events=, sha8→12
	line := regexp.MustCompile(`^hermes +[0-9a-f-]{36} +open-[0-9a-f-]{36}\.jsonl open +events=1 +[0-9a-f]{12}$`)
	if !line.MatchString(lines[0]) {
		t.Errorf("shard line shape drifted:\n%s", lines[0])
	}
	if lines[1] != "shards=1" {
		t.Errorf("trailer=%q want shards=1", lines[1])
	}

	rc, out, _ = captureOutput(t, "session", "list", "--json")
	if rc != 0 {
		t.Fatalf("list --json rc=%d", rc)
	}
	var shards []map[string]json.RawMessage
	if err := json.Unmarshal([]byte(out), &shards); err != nil {
		t.Fatalf("list --json not an array: %v\n%s", err, out)
	}
	if len(shards) != 1 {
		t.Fatalf("shards=%d", len(shards))
	}
	wantKeys(t, shards[0], "harness", "machine_id", "shard", "state", "events", "size", "sha256")
	if sha := jsonStr(shards[0]["sha256"]); len(sha) != 64 {
		t.Errorf("sha256 field must be full-length, got %s", sha)
	}
	if jsonStr(shards[0]["state"]) != "open" {
		t.Errorf("state=%s", shards[0]["state"])
	}
}

func TestOutputShapeSessionInbox(t *testing.T) {
	fixtureRoot(t)
	rc, out, _ := captureOutput(t, "session", "inbox")
	if rc != 0 || out != "pending_shards=0\n" {
		t.Fatalf("empty inbox rc=%d out=%q, want rc=0 out=\"pending_shards=0\\n\"", rc, out)
	}
	rc, out, _ = captureOutput(t, "session", "inbox", "--json")
	if rc != 0 || strings.TrimSpace(out) != "[]" {
		t.Errorf("empty inbox --json rc=%d out=%q, want [] (never null)", rc, out)
	}
}

func TestOutputShapePathResolve(t *testing.T) {
	fix := fixtureRoot(t)
	rc, out, _ := captureOutput(t, "path", "resolve")
	if rc != 0 {
		t.Fatalf("rc=%d", rc)
	}
	got := map[string]string{}
	for _, l := range strings.Split(strings.TrimSuffix(out, "\n"), "\n") {
		k, v, ok := strings.Cut(l, "=")
		if !ok {
			t.Fatalf("line %q is not key=value", l)
		}
		got[k] = v
	}
	if len(got) != 5 {
		t.Fatalf("keys=%v want 5", keysOfStr(got))
	}
	if got["root"] != fix {
		t.Errorf("root=%q want %q", got["root"], fix)
	}
	if got["source"] != "env" && got["source"] != "flag" && got["source"] != "config" {
		t.Errorf("source=%q", got["source"])
	}
	for k, suffix := range map[string]string{"sys": "/hub", "shared": "/shared", "projects": "/projects"} {
		if !strings.HasSuffix(got[k], suffix) {
			t.Errorf("%s=%q want suffix %s", k, got[k], suffix)
		}
	}
}

func keysOfStr(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}

// TestOutputShapeAuditJSON guards the streaming rewrite of SummarizeAudit: the
// JSON envelope must keep every key, and `recent` must stay an array (never
// null) so consumers can iterate without a null check.
func TestOutputShapeAuditJSON(t *testing.T) {
	fixtureRoot(t)
	rc, out, _ := captureOutput(t, "audit", "--json")
	if rc != 0 {
		t.Fatalf("rc=%d", rc)
	}
	m := decodeKeys(t, out)
	wantKeys(t, m, "path", "exists", "total_lines", "filtered", "by_tool", "recent")
	if string(m["recent"]) != "[]" {
		t.Errorf("recent=%s want [] (null breaks consumers)", m["recent"])
	}
	if string(m["by_tool"]) != "{}" {
		t.Errorf("by_tool=%s want {}", m["by_tool"])
	}
	if string(m["exists"]) != "false" || string(m["total_lines"]) != "0" {
		t.Errorf("exists/total_lines=%s/%s", m["exists"], m["total_lines"])
	}
	rc, out, _ = captureOutput(t, "audit")
	if rc != 0 || !strings.Contains(out, "total_lines=0") || !strings.Contains(out, "by_tool:") {
		t.Errorf("text audit shape drifted: %q", out)
	}
}

func TestOutputShapeGC(t *testing.T) {
	fixtureRoot(t)
	rc, out, _ := captureOutput(t, "gc")
	if rc != 0 {
		t.Fatalf("gc rc=%d", rc)
	}
	for _, pre := range []string{"hub gc root=", "tmp ", "cas ", "staging ", "releases ", "backup ", "deleted "} {
		found := false
		for _, l := range strings.Split(out, "\n") {
			if strings.HasPrefix(l, pre) {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("gc text missing a line starting %q\n%s", pre, out)
		}
	}
	// the never-delete guarantees are part of the contract
	for _, want := range []string{"protected: shared/", "protected: hub/var/backup/",
		"action: cas:", "action: staging:", "action: releases:", "action: backup:"} {
		if !strings.Contains(out, want) {
			t.Errorf("gc text missing %q", want)
		}
	}
	if !strings.HasPrefix(out, "hub gc root=") {
		t.Errorf("gc text must start with the header line, got %q", out[:min(40, len(out))])
	}
	if !strings.Contains(out, "RESULT ") {
		t.Errorf("gc text must end with a RESULT line:\n%s", out)
	}

	rc, out, _ = captureOutput(t, "gc", "--json")
	if rc != 0 {
		t.Fatalf("gc --json rc=%d", rc)
	}
	m := decodeKeys(t, out)
	wantKeys(t, m, "root", "built", "dry_run", "tmp", "cas", "staging", "releases",
		"backup", "deleted_files", "deleted_bytes", "recommended_actions", "protected_never_deleted")
	tmp := decodeKeys(t, string(m["tmp"]))
	wantKeys(t, tmp, "dir", "patterns", "dirs_scanned", "files_scanned", "orphans",
		"orphan_bytes", "swept", "swept_bytes", "locks_preserved", "policy")
	cas := decodeKeys(t, string(m["cas"]))
	wantKeys(t, cas, "data_root", "blobs", "referenced", "unreferenced",
		"unreferenced_bytes", "unreferenced_shas", "policy")
}

func TestOutputShapeStatus(t *testing.T) {
	fixtureRoot(t)
	rc, out, _ := captureOutput(t, "status")
	if rc != 0 {
		t.Fatalf("rc=%d", rc)
	}
	lines := strings.Split(strings.TrimSuffix(out, "\n"), "\n")
	if len(lines) < 6 {
		t.Fatalf("status too short:\n%s", out)
	}
	first := lines[0]
	for _, k := range []string{"hub=", "machine_id=", "hostname="} {
		if !strings.Contains(first, k) {
			t.Errorf("status first line missing %q: %q", k, first)
		}
	}
	for _, pre := range []string{"repo hub", "repo shared", "generation:", "index:", "doctor:", "RESULT "} {
		found := false
		for _, l := range lines {
			if strings.HasPrefix(l, pre) {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("status missing a line starting %q\n%s", pre, out)
		}
	}
	if !strings.HasPrefix(lines[len(lines)-1], "RESULT ") {
		t.Errorf("status must end with RESULT, got %q", lines[len(lines)-1])
	}
}

// TestOutputShapeDoctorJSON pins the envelope consumed by cron/agents: exit
// must agree with the process rc, and every check keeps its 4 keys. The check
// COUNT is deliberately not pinned — it depends on which domains exist.
func TestOutputShapeDoctorJSON(t *testing.T) {
	fixtureRoot(t)
	rc, out, _ := captureOutput(t, "doctor", "--json")
	m := decodeKeys(t, out)
	wantKeys(t, m, "exit", "checks")
	var exit int
	if err := json.Unmarshal(m["exit"], &exit); err != nil {
		t.Fatalf("exit not a number: %v", err)
	}
	if exit != rc {
		t.Errorf("json exit=%d but rc=%d (must agree)", exit, rc)
	}
	var checks []map[string]json.RawMessage
	if err := json.Unmarshal(m["checks"], &checks); err != nil {
		t.Fatalf("checks not an array: %v", err)
	}
	if len(checks) == 0 {
		t.Fatal("doctor reported no checks")
	}
	// Check NAMES repeat by design (repo-boundary is emitted once per repo path,
	// pinned by doctor/batch9_test.go:24), so identity is the name+detail pair.
	seen := map[string]bool{}
	names := map[string]bool{}
	for i, c := range checks {
		wantKeys(t, c, "name", "status", "severity", "detail")
		st := jsonStr(c["status"])
		switch st {
		case "pass", "warn", "fail", "block":
		default:
			t.Errorf("check %d has unknown status %q", i, st)
		}
		id := jsonStr(c["name"]) + "\x00" + jsonStr(c["detail"])
		if seen[id] {
			t.Errorf("duplicate check entry %q", id)
		}
		seen[id] = true
		names[jsonStr(c["name"])] = true
	}
	for _, req := range []string{"root", "hub-domain", "shared-domain", "projects-domain",
		"session-shards", "cas-blobs", "sync-boundary", "update-lock"} {
		if !names[req] {
			t.Errorf("doctor must always run check %q", req)
		}
	}
	rc, out, _ = captureOutput(t, "doctor")
	if !strings.HasSuffix(out, fmt.Sprintf("RESULT exit=%d\n", rc)) {
		t.Errorf("doctor text must end with RESULT exit=<rc=%d>, got %q", rc, out[len(out)-40:])
	}
}

func TestOutputShapeCasPutJSON(t *testing.T) {
	fix := fixtureRoot(t)
	src := filepath.Join(t.TempDir(), "blob.txt")
	body := []byte("hello-shape")
	if err := os.WriteFile(src, body, 0o644); err != nil {
		t.Fatal(err)
	}
	rc, out, serr := captureOutput(t, "cas", "put", "--from", src, "--name", "shape.txt", "--json")
	if rc != 0 {
		t.Fatalf("cas put rc=%d stderr=%s", rc, serr)
	}
	m := decodeKeys(t, out)
	wantKeys(t, m, "existed", "ref", "sha256", "size")
	if string(m["existed"]) != "false" {
		t.Errorf("first put must report existed=false, got %s", m["existed"])
	}
	if jsonStr(m["ref"]) != "shape.txt" {
		t.Errorf("ref=%s", m["ref"])
	}
	var size int
	if err := json.Unmarshal(m["size"], &size); err != nil || size != len(body) {
		t.Errorf("size=%s want %d", m["size"], len(body))
	}
	sha := jsonStr(m["sha256"])
	if len(sha) != 64 || sha != hashx.Hex(body) {
		t.Errorf("sha256=%s must equal the content hash", sha)
	}
	// re-put of the same content: existed=true, identical envelope
	_, out2, _ := captureOutput(t, "cas", "put", "--from", src, "--name", "shape.txt", "--json")
	m2 := decodeKeys(t, out2)
	if string(m2["existed"]) != "true" {
		t.Errorf("second put must report existed=true, got %s", m2["existed"])
	}
	if string(m2["sha256"]) != string(m["sha256"]) {
		t.Errorf("sha changed on re-put: %s vs %s", m2["sha256"], m["sha256"])
	}
	// the blob physically lands at shared/data/cas/<sha[:2]>/<full sha> (cas.BlobPath)
	if _, err := os.Stat(filepath.Join(fix, "shared", "data", "cas", sha[:2], sha)); err != nil {
		t.Errorf("blob not at the documented CAS path: %v", err)
	}
}
