package components

import (
	"strings"
	"testing"
)

func retirementContract(t *testing.T, header string, stories ...string) *StoryContract {
	t.Helper()
	contract, diagnostics := ParseStoryContract([]byte(`{"schemaVersion":5,"kind":"component","args":{"fields":[]},"environment":{"fixtures":[]}` + header + `,"stories":[` + strings.Join(stories, ",") + `]}`))
	if contract == nil {
		t.Fatalf("contract did not parse: %v", diagnostics)
	}
	return contract
}

const (
	plainStory       = `{"id":"plain","name":"Plain","args":{},"expect":[{"kind":"visible"}]}`
	expectingStory   = `{"id":"expecting","name":"Expecting","args":{},"expect":[{"kind":"role","role":"img"}]}`
	interactiveStory = `{"id":"interactive","name":"Interactive","args":{},"interactions":[{"kind":"click","target":{"role":"button","name":"Go"}}]}`
	specimenStory    = `{"id":"specimen","name":"Specimen","args":{},"composition":{"specimen":{"module":"./story.tsx","export":"Rig"}}}`
	keptStory        = `{"id":"kept","name":"Kept","args":{}}`
)

func TestStorySubstanceNamesWhatAStoryTested(t *testing.T) {
	contract := retirementContract(t, "", plainStory, expectingStory, interactiveStory, specimenStory)
	got := map[string]string{}
	for _, story := range contract.Stories {
		got[story.ID] = strings.Join(StorySubstance(story), "+")
	}
	want := map[string]string{"plain": "", "expecting": "expectations", "interactive": "interactions", "specimen": "a specimen"}
	for id, substance := range want {
		if got[id] != substance {
			t.Errorf("substance of %s = %q, want %q", id, got[id], substance)
		}
	}
}

func TestUnexplainedStoryRemovalsReportsOnlyStoriesThatTestedSomething(t *testing.T) {
	previous := retirementContract(t, "", keptStory, plainStory, expectingStory, interactiveStory, specimenStory)
	cases := []struct {
		name string
		next *StoryContract
		want []string
	}{
		{"nothing removed", previous, nil},
		{"only a story that tested nothing is removed", retirementContract(t, "", keptStory, expectingStory, interactiveStory, specimenStory), nil},
		{"substantive stories removed without a record", retirementContract(t, "", keptStory),
			[]string{"expecting (tested expectations)", "interactive (tested interactions)", "specimen (tested a specimen)"}},
		{"a retired record explains the removal", retirementContract(t,
			`,"retired":[{"id":"expecting","reason":"asserted a role the component no longer has"},{"id":"interactive","reason":"the click moved into the specimen story","replacedBy":"kept"},{"id":"specimen","reason":"the provider is no longer required"}]`, keptStory), nil},
		{"only the unexplained removals remain reported", retirementContract(t,
			`,"retired":[{"id":"expecting","reason":"asserted a role the component no longer has"}]`, keptStory),
			[]string{"interactive (tested interactions)", "specimen (tested a specimen)"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := UnexplainedStoryRemovals(previous, tc.next)
			if strings.Join(got, "|") != strings.Join(tc.want, "|") {
				t.Fatalf("removals = %v, want %v", got, tc.want)
			}
		})
	}
	if got := UnexplainedStoryRemovals(nil, previous); got != nil {
		t.Fatalf("a first release has nothing to lose: %v", got)
	}
}

func TestRetiredListIsValidated(t *testing.T) {
	cases := []struct {
		name   string
		header string
		rule   string
	}{
		{"valid", `,"retired":[{"id":"old","reason":"the old story rendered the default twice","replacedBy":"kept"}]`, ""},
		{"reason too short", `,"retired":[{"id":"old","reason":"gone"}]`, "retired_reason"},
		{"bad id", `,"retired":[{"id":"Not An Id","reason":"the old story rendered the default twice"}]`, "retired_id"},
		{"duplicate", `,"retired":[{"id":"old","reason":"the old story rendered the default twice"},{"id":"old","reason":"the old story rendered the default twice"}]`, "retired_duplicate"},
		{"still declared", `,"retired":[{"id":"kept","reason":"the old story rendered the default twice"}]`, "retired_present"},
		{"replacement missing", `,"retired":[{"id":"old","reason":"the old story rendered the default twice","replacedBy":"nowhere"}]`, "retired_replacement"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, diagnostics := ParseStoryContract([]byte(`{"schemaVersion":5,"kind":"component","args":{"fields":[]},"environment":{"fixtures":[]}` + tc.header + `,"stories":[` + keptStory + `]}`))
			errors := diagnosticRules(diagnostics, StoryDiagnosticError)
			if tc.rule == "" {
				if len(errors) != 0 {
					t.Fatalf("valid retired list rejected: %v", diagnostics)
				}
				return
			}
			found := false
			for _, rule := range errors {
				found = found || rule == tc.rule
			}
			if !found {
				t.Fatalf("rules = %v, want %s", errors, tc.rule)
			}
		})
	}
}
