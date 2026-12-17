package kbvec

// Phase-2 batch-3 regression tests: Search must refuse to mix vectors from
// different embedding models (audit 07: meta was never consulted).

import (
	"os/exec"
	"strings"
	"testing"

	"hub/internal/kbindex"
)

func TestSearchRejectsMissingModelMeta(t *testing.T) {
	r := setup(t)
	writeNote(t, r, "a.md", "quantum tunneling notes")
	if _, err := kbindex.Index(r, false); err != nil {
		t.Fatal(err)
	}
	ep := fakeEndpoint(t)
	defer ep.Close()
	if _, err := Embed(r, Options{Endpoint: ep.URL}); err != nil {
		t.Fatal(err)
	}
	// Wipe the meta table to simulate an index built by a pre-meta version.
	if out, err := exec.Command("sqlite3", VecDBPath(r), "DELETE FROM kb_vec_meta;").CombinedOutput(); err != nil {
		t.Fatalf("sqlite wipe: %v %s", err, out)
	}
	_, err := Search(r, "tunneling", 5, "all", ep.URL)
	if err == nil {
		t.Fatal("search on an index without model metadata must fail explicitly (reindex), not silently score")
	}
	if !strings.Contains(err.Error(), "embed") {
		t.Fatalf("error must point at remediation, got: %v", err)
	}
}

func TestSearchRejectsDimensionMismatch(t *testing.T) {
	r := setup(t)
	writeNote(t, r, "a.md", "quantum tunneling notes")
	if _, err := kbindex.Index(r, false); err != nil {
		t.Fatal(err)
	}
	ep := fakeEndpoint(t)
	defer ep.Close()
	if _, err := Embed(r, Options{Endpoint: ep.URL}); err != nil {
		t.Fatal(err)
	}
	// A different endpoint model returns a different dimensionality:
	// shrink the declared index dims to prove the gate compares identity.
	if out, err := exec.Command("sqlite3", VecDBPath(r), "UPDATE kb_vec_meta SET value='3' WHERE key='dims';").CombinedOutput(); err != nil {
		t.Fatalf("sqlite update: %v %s", err, out)
	}
	_, err := Search(r, "tunneling", 5, "all", ep.URL)
	if err == nil {
		t.Fatal("query dims != index dims must be an explicit model-mismatch error")
	}
	if !strings.Contains(err.Error(), "model") && !strings.Contains(err.Error(), "dims") {
		t.Fatalf("error must name the model/dims mismatch, got: %v", err)
	}
}

func TestSearchSameModelUnchanged(t *testing.T) {
	r := setup(t)
	writeNote(t, r, "a.md", "quantum tunneling notes")
	if _, err := kbindex.Index(r, false); err != nil {
		t.Fatal(err)
	}
	ep := fakeEndpoint(t)
	defer ep.Close()
	if _, err := Embed(r, Options{Endpoint: ep.URL}); err != nil {
		t.Fatal(err)
	}
	hits, err := Search(r, "tunneling", 5, "all", ep.URL)
	if err != nil {
		t.Fatalf("healthy same-model search must be unaffected by the gate: %v", err)
	}
	if len(hits) == 0 {
		t.Fatal("expected at least one hit")
	}
}
