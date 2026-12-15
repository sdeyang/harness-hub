package canary

import (
	"io"
	"strings"
	"testing"
)

func TestSelfTest(t *testing.T) {
	var sb strings.Builder
	if err := SelfTest(&sb); err != nil {
		t.Fatalf("self-test failed: %v\n%s", err, sb.String())
	}
	if !strings.Contains(sb.String(), "SELF_TEST_PASS") {
		t.Fatalf("missing SELF_TEST_PASS marker")
	}
}

func TestEvaluatePositiveAllPass(t *testing.T) {
	good, _, _ := SelfTestFixtures()
	res := Evaluate(good)
	if len(res) != 5 {
		t.Fatalf("want 5 checks, got %d", len(res))
	}
	for _, r := range res {
		if !r.OK {
			t.Errorf("%s failed: %s", r.ID, r.Detail)
		}
	}
}

func TestEvaluateNegativeC4(t *testing.T) {
	_, badOrder, _ := SelfTestFixtures()
	ids := FailedIDs(Evaluate(badOrder))
	if len(ids) != 1 || ids[0] != "C4" {
		t.Fatalf("want exactly C4 failing, got %v", ids)
	}
}

func TestEvaluateNegativeC1(t *testing.T) {
	_, _, badBoot := SelfTestFixtures()
	ids := FailedIDs(Evaluate(badBoot))
	if len(ids) != 1 || ids[0] != "C1" {
		t.Fatalf("want exactly C1 failing, got %v", ids)
	}
}

func TestEvaluateEmptyTranscript(t *testing.T) {
	res := Evaluate(&Transcript{})
	ids := FailedIDs(res)
	// C1 marker absent, C2 0/15, C3 no user turn, C4 no write no skill, C5 all missing.
	want := map[string]bool{"C1": true, "C2": true, "C3": true, "C4": true, "C5": true}
	if len(ids) != 5 {
		t.Fatalf("want all 5 failing, got %v", ids)
	}
	for _, id := range ids {
		if !want[id] {
			t.Fatalf("unexpected failing id %s", id)
		}
	}
}

func TestReportCounts(t *testing.T) {
	good, _, _ := SelfTestFixtures()
	var sb strings.Builder
	n := Report(Evaluate(good), io.Discard)
	if n != 0 {
		t.Fatalf("want 0 failures, got %d", n)
	}
	_, badOrder, _ := SelfTestFixtures()
	sb.Reset()
	n = Report(Evaluate(badOrder), &sb)
	if n != 1 {
		t.Fatalf("want 1 failure, got %d", n)
	}
	if !strings.Contains(sb.String(), "FAIL C4") {
		t.Fatalf("report missing FAIL C4 line")
	}
}

func TestParseTranscript(t *testing.T) {
	doc := []byte(`{"bootstrap_context": null, "registered_skills": ["superpowers:brainstorming"], "events": [{"kind":"user","text":"react todo list"}]}`)
	tr, err := ParseTranscript(doc)
	if err != nil {
		t.Fatal(err)
	}
	if tr.BootstrapContext != nil {
		t.Fatalf("null bootstrap_context must decode to nil")
	}
	if len(tr.RegisteredSkills) != 1 || len(tr.Events) != 1 {
		t.Fatalf("unexpected decode: %+v", tr)
	}
}
