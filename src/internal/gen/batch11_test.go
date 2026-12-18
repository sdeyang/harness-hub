package gen

// Phase-3 3F batch11 (R-12): generation.lock.json has ONE parser now.
// It must tolerate both historical schemas: P2 multi (components[]) and
// P6 single (component{}), with byte-identical writes for the P6 schema.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLockToleratesP2AndP6(t *testing.T) {
	dir := t.TempDir()
	p2 := `{"generation":"g2","created_utc":"x","activation":"staged","component":{"id":""},"tests":[],"components":[{"id":"superpowers","commit":"abc"}]}`
	p6 := `{"generation":"g6","created_utc":"x","activation":"staged","component":{"id":"superpowers","commit":"def"},"tests":[]}`
	for _, tc := range []struct{ name, raw string }{{"p2", p2}, {"p6", p6}} {
		if err := os.WriteFile(filepath.Join(dir, "generation.lock.json"), []byte(tc.raw), 0o644); err != nil {
			t.Fatal(err)
		}
		gl, err := ReadGenerationLock(dir)
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		if !gl.Complete() {
			t.Fatalf("%s: must be complete", tc.name)
		}
		var found bool
		for _, c := range gl.AllComponents() {
			if c.ID == "superpowers" {
				found = true
			}
		}
		if !found {
			t.Fatalf("%s: component id not merged", tc.name)
		}
	}
}

func TestLockRoundTripBytes(t *testing.T) {
	dir := t.TempDir()
	gl := &GenerationLock{Generation: "g1", CreatedUTC: "2026-12-18T00:00:00Z", Activation: "staged",
		Component: LockComponent{ID: "superpowers", Commit: "abc"}, Tests: []LockTest{}}
	if err := WriteGenerationLock(dir, gl); err != nil {
		t.Fatal(err)
	}
	back, err := ReadGenerationLock(dir)
	if err != nil {
		t.Fatal(err)
	}
	if back.Generation != "g1" || back.Component.Commit != "abc" || back.Components != nil {
		t.Fatalf("round trip: %+v", back)
	}
	// writer never emits the legacy field
	raw, _ := os.ReadFile(filepath.Join(dir, "generation.lock.json"))
	if strings.Contains(string(raw), "components") {
		t.Fatalf("writer emitted legacy components[]: %s", raw)
	}
}
