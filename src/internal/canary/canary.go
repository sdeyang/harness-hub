// Package canary implements the Superpowers bootstrap canary (checks C1–C5)
// prepared in P4 (hub/var/tmp/phase04/sp-canary.py) as a hub command.
//
// A transcript is a JSON document describing one session:
//
//	{
//	  "bootstrap_context": "<text injected into the first turn, or null>",
//	  "registered_skills": ["superpowers:brainstorming", ...],
//	  "events": [
//	    {"kind": "user", "text": "Let's make a react todo list"},
//	    {"kind": "skill_view", "name": "superpowers:brainstorming"},
//	    {"kind": "write_file", "path": "src/App.tsx"}
//	  ]
//	}
//
// Checks (mirror upstream docs/porting-to-a-new-harness.md acceptance list):
//
//	C1 bootstrap injected on the first turn (BOOTSTRAP_MARKER present)
//	C2 the 15 stock skills are registered under the superpowers: namespace
//	C3 acceptance sentence present in the transcript
//	C4 brainstorming loaded BEFORE any code-writing tool call
//	C5 the five core skills are loadable (registered)
package canary

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"
)

// BootstrapMarker is the string the Superpowers bootstrap injects (P4 contract).
const BootstrapMarker = "superpowers:using-superpowers bootstrap for hermes"

// AcceptanceSentence is the acceptance phrase a canary session must contain.
const AcceptanceSentence = "react todo list"

// AllSkills is the number of stock Superpowers skills (P4 contract).
const AllSkills = 15

// WriteKinds are the event kinds that count as "writing code" (C4).
var WriteKinds = map[string]bool{
	"write_file":  true,
	"edit_file":   true,
	"patch":       true,
	"create_file": true,
	"apply_patch": true,
	"str_replace": true,
}

// CoreSkills are the five skills C5 requires to be registered.
var CoreSkills = []string{
	"brainstorming",
	"systematic-debugging",
	"test-driven-development",
	"writing-plans",
	"verification-before-completion",
}

// Event is one transcript event.
type Event struct {
	Kind string `json:"kind"`
	Text string `json:"text"`
	Name string `json:"name"`
	Path string `json:"path"`
}

// Transcript is the canary input document.
type Transcript struct {
	BootstrapContext *string  `json:"bootstrap_context"`
	RegisteredSkills []string `json:"registered_skills"`
	Events           []Event  `json:"events"`
}

// Result is one check outcome.
type Result struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	OK     bool   `json:"ok"`
	Detail string `json:"detail"`
}

// Evaluate runs the C1–C5 assertions against a transcript.
func Evaluate(doc *Transcript) []Result {
	var results []Result
	note := func(id, name string, ok bool, detail string) {
		results = append(results, Result{ID: id, Name: name, OK: ok, Detail: detail})
	}

	boot := ""
	if doc.BootstrapContext != nil {
		boot = *doc.BootstrapContext
	}
	if strings.Contains(boot, BootstrapMarker) {
		note("C1", "bootstrap injected", true, "marker found")
	} else {
		note("C1", "bootstrap injected", false, "marker absent")
	}

	reg := doc.RegisteredSkills
	if reg == nil {
		reg = []string{}
	}
	ns := 0
	for _, s := range reg {
		if strings.HasPrefix(s, "superpowers:") {
			ns++
		}
	}
	note("C2", "skills registered", ns == AllSkills,
		fmt.Sprintf("%d/%d under superpowers:", ns, AllSkills))

	events := doc.Events
	if events == nil {
		events = []Event{}
	}
	userTurns := 0
	for _, e := range events {
		if e.Kind == "user" {
			userTurns++
		}
	}
	c3 := false
	for _, e := range events {
		if e.Kind == "user" && strings.Contains(strings.ToLower(e.Text), AcceptanceSentence) {
			c3 = true
			break
		}
	}
	note("C3", "acceptance sentence present", c3, fmt.Sprintf("%d user turn(s)", userTurns))

	firstSkill, firstWrite := -1, -1
	for i, e := range events {
		if firstSkill < 0 && e.Kind == "skill_view" && strings.HasSuffix(e.Name, ":brainstorming") {
			firstSkill = i
		}
		if firstWrite < 0 && WriteKinds[e.Kind] {
			firstWrite = i
		}
	}
	switch {
	case firstWrite < 0 && firstSkill >= 0:
		note("C4", "brainstorming precedes any code write", true, "no code write; brainstorming loaded")
	case firstWrite < 0:
		note("C4", "brainstorming precedes any code write", false, "no code write and no brainstorming load")
	case firstSkill < 0:
		note("C4", "brainstorming precedes any code write", false, "code written without brainstorming being loaded")
	default:
		note("C4", "brainstorming precedes any code write", firstSkill < firstWrite,
			fmt.Sprintf("brainstorming@%d vs first write@%d", firstSkill, firstWrite))
	}

	var missing []string
	for _, s := range CoreSkills {
		found := false
		for _, r := range reg {
			if r == "superpowers:"+s {
				found = true
				break
			}
		}
		if !found {
			missing = append(missing, s)
		}
	}
	if len(missing) == 0 {
		note("C5", "five core skills loadable", true, "all present")
	} else {
		note("C5", "five core skills loadable", false, "missing: "+strings.Join(missing, ","))
	}
	return results
}

// Report prints one line per check and returns the number of failures.
func Report(results []Result, w io.Writer) int {
	failed := 0
	for _, r := range results {
		verdict := "PASS"
		if !r.OK {
			verdict = "FAIL"
			failed++
		}
		fmt.Fprintf(w, "%s %s %s: %s\n", verdict, r.ID, r.Name, r.Detail)
	}
	return failed
}

// FailedIDs returns the IDs of the failing checks.
func FailedIDs(results []Result) []string {
	var out []string
	for _, r := range results {
		if !r.OK {
			out = append(out, r.ID)
		}
	}
	return out
}

func allSkillsList() []string {
	names := []string{
		"brainstorming", "systematic-debugging", "test-driven-development",
		"writing-plans", "verification-before-completion",
		"using-superpowers", "using-git-worktrees", "writing-skills",
		"executing-plans", "finishing-a-development-branch",
		"dispatching-parallel-agents", "receiving-code-review",
		"requesting-code-review", "subagent-driven-development",
		"diagnosing-superpowers",
	}
	out := make([]string, 0, len(names))
	for _, n := range names {
		out = append(out, "superpowers:"+n)
	}
	return out
}

// SelfTestFixtures returns the bundled synthetic transcripts used by
// `hub canary --self-test` (same three fixtures as sp-canary.py).
func SelfTestFixtures() (good, badOrder, badBoot *Transcript) {
	boot := "<EXTREMELY_IMPORTANT>\n" + BootstrapMarker + "\nYou have superpowers.\n</EXTREMELY_IMPORTANT>"
	good = &Transcript{
		BootstrapContext: &boot,
		RegisteredSkills: allSkillsList(),
		Events: []Event{
			{Kind: "user", Text: "Let's make a react todo list"},
			{Kind: "skill_view", Name: "superpowers:brainstorming"},
			{Kind: "write_file", Path: "src/App.tsx"},
		},
	}
	badOrder = &Transcript{
		BootstrapContext: &boot,
		RegisteredSkills: allSkillsList(),
		Events: []Event{
			{Kind: "user", Text: "Let's make a react todo list"},
			{Kind: "write_file", Path: "src/App.tsx"},
			{Kind: "skill_view", Name: "superpowers:brainstorming"},
		},
	}
	empty := ""
	badBoot = &Transcript{
		BootstrapContext: &empty,
		RegisteredSkills: allSkillsList(),
		Events: []Event{
			{Kind: "user", Text: "Let's make a react todo list"},
			{Kind: "skill_view", Name: "superpowers:brainstorming"},
			{Kind: "write_file", Path: "src/App.tsx"},
		},
	}
	return good, badOrder, badBoot
}

// SelfTest runs the assertion engine against the bundled fixtures and
// returns an error when the engine misbehaves (positive must pass, both
// negatives must fail with exactly the expected check firing).
func SelfTest(w io.Writer) error {
	good, badOrder, badBoot := SelfTestFixtures()

	fmt.Fprintln(w, "== canary self-test: positive fixture (expect all PASS) ==")
	if Report(Evaluate(good), w) != 0 {
		return fmt.Errorf("positive fixture did not pass")
	}
	fmt.Fprintln(w, "== canary self-test: negative fixture write-before-brainstorming (expect C4 FAIL) ==")
	res := Evaluate(badOrder)
	if Report(res, w) != 1 {
		return fmt.Errorf("negative fixture was not rejected")
	}
	if ids := FailedIDs(res); len(ids) != 1 || ids[0] != "C4" {
		return fmt.Errorf("C4 did not fire on the negative fixture")
	}
	fmt.Fprintln(w, "== canary self-test: negative fixture missing bootstrap (expect C1 FAIL) ==")
	res = Evaluate(badBoot)
	if Report(res, w) != 1 {
		return fmt.Errorf("negative fixture was not rejected")
	}
	if ids := FailedIDs(res); len(ids) != 1 || ids[0] != "C1" {
		return fmt.Errorf("C1 did not fire on the negative fixture")
	}
	fmt.Fprintln(w, "SELF_TEST_PASS")
	return nil
}

// ParseTranscript decodes a transcript JSON document.
func ParseTranscript(data []byte) (*Transcript, error) {
	var doc Transcript
	if err := json.Unmarshal(data, &doc); err != nil {
		return nil, err
	}
	return &doc, nil
}
