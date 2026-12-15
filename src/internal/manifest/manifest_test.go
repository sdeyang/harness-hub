package manifest

import (
	"strings"
	"testing"
)

const goodDoc = `
# manifest
[[component]]
id = "superpowers"
repo = "obra/superpowers"
source_type = "git"
version = "v7.1.0"
commit = "522986dabe61efd8bee711a6ffe30df679cf6195"
tree = "1a2b3c4d5e6f708192a3b4c5d6e7f8091a2b3c4d"
archive_sha256 = "not_applicable"
license = "MIT"
role = "agent-development-methodology"
status = "admitted"
update_channel = "stable"
adapter = "harness_plugin"
component_type = "harness_plugin"
supported_harnesses = ["hermes"]
bootstrap_contract = "pre_llm_call first-turn injection"
required_tests = ["skills-count", "plugin-manifest"]
verified_at = "2026-12-12"
`

func TestParseAndValidateGood(t *testing.T) {
	comps, err := Parse(strings.NewReader(goodDoc))
	if err != nil {
		t.Fatal(err)
	}
	if len(*comps) != 1 {
		t.Fatalf("want 1 component, got %d", len(*comps))
	}
	c := (*comps)[0]
	if c.Get("id") != "superpowers" || c.Get("commit")[:7] != "522986d" {
		t.Fatalf("bad parse: %+v", c.Fields)
	}
	if len(c.List("supported_harnesses")) != 1 || c.List("supported_harnesses")[0] != "hermes" {
		t.Fatalf("bad list parse: %+v", c.Lists)
	}
	if err := Validate(*comps); err != nil {
		t.Fatalf("validate: %v", err)
	}
}

func TestRejectShortCommit(t *testing.T) {
	doc := strings.Replace(goodDoc, "522986dabe61efd8bee711a6ffe30df679cf6195", "522986da", 1)
	comps, err := Parse(strings.NewReader(doc))
	if err != nil {
		t.Fatal(err)
	}
	if err := Validate(*comps); err == nil {
		t.Fatal("expected short commit rejection")
	}
}

func TestRejectPlaceholder(t *testing.T) {
	for _, ph := range []string{"TBD", "TODO", "change_me", "<fill in>"} {
		doc := strings.Replace(goodDoc, `role = "agent-development-methodology"`, `role = "`+ph+`"`, 1)
		comps, err := Parse(strings.NewReader(doc))
		if err != nil {
			t.Fatal(err)
		}
		if err := Validate(*comps); err == nil {
			t.Fatalf("expected placeholder rejection for %q", ph)
		}
	}
}

func TestRejectMissingField(t *testing.T) {
	doc := strings.Replace(goodDoc, `license = "MIT"`+"\n", "", 1)
	comps, err := Parse(strings.NewReader(doc))
	if err != nil {
		t.Fatal(err)
	}
	if err := Validate(*comps); err == nil {
		t.Fatal("expected missing-field rejection")
	}
}

func TestRejectBadArchiveSha(t *testing.T) {
	doc := strings.Replace(goodDoc, `archive_sha256 = "not_applicable"`, `archive_sha256 = "zz"`, 1)
	comps, err := Parse(strings.NewReader(doc))
	if err != nil {
		t.Fatal(err)
	}
	if err := Validate(*comps); err == nil {
		t.Fatal("expected archive_sha256 rejection")
	}
}

func TestRejectBadDateAndStatus(t *testing.T) {
	doc := strings.Replace(goodDoc, `verified_at = "2026-12-12"`, `verified_at = "yesterday"`, 1)
	comps, _ := Parse(strings.NewReader(doc))
	if err := Validate(*comps); err == nil {
		t.Fatal("expected date rejection")
	}
	doc = strings.Replace(goodDoc, `status = "admitted"`, `status = "yes-please"`, 1)
	comps, _ = Parse(strings.NewReader(doc))
	if err := Validate(*comps); err == nil {
		t.Fatal("expected status rejection")
	}
}

func TestRejectDuplicateID(t *testing.T) {
	comps, err := Parse(strings.NewReader(goodDoc + goodDoc))
	if err != nil {
		t.Fatal(err)
	}
	if err := Validate(*comps); err == nil {
		t.Fatal("expected duplicate id rejection")
	}
}
