package tomlmini

import (
	"strings"
	"testing"
)

func TestParseAndGet(t *testing.T) {
	in := "# comment\nschema = 1\nroot = \"/some/path\" # trailing comment\nmachine_id = \"abc-def\"\n"
	tbl, err := Parse(strings.NewReader(in))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	for k, want := range map[string]string{
		"schema":     "1",
		"root":       "/some/path",
		"machine_id": "abc-def",
	} {
		got, ok := tbl.Get(k)
		if !ok || got != want {
			t.Errorf("Get(%q)=%q,%v want %q", k, got, ok, want)
		}
	}
}

func TestRoundTripEscapes(t *testing.T) {
	tbl := New()
	tbl.Set("p", `a "quoted" path\nwith\back`)
	out := tbl.Render()
	back, err := Parse(strings.NewReader(out))
	if err != nil {
		t.Fatalf("reparse: %v (out=%q)", err, out)
	}
	got, _ := back.Get("p")
	if got != `a "quoted" path\nwith\back` {
		t.Errorf("roundtrip got %q", got)
	}
}

func TestParseErrors(t *testing.T) {
	for _, bad := range []string{"no equals here", `"quoted key" = 1`, `k = "unterminated`} {
		if _, err := Parse(strings.NewReader(bad)); err == nil {
			t.Errorf("expected error for %q", bad)
		}
	}
}

func TestSectionsIgnored(t *testing.T) {
	tbl, err := Parse(strings.NewReader("[sec]\nkey = \"v\"\n"))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if v, ok := tbl.Get("key"); !ok || v != "v" {
		t.Errorf("key=%q,%v", v, ok)
	}
}
