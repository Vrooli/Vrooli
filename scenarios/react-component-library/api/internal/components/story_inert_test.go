package components

import (
	"slices"
	"testing"
)

func TestInertDeclarationsPointAtARealStoryAndSayWhy(t *testing.T) {
	reason := `"reason":"this option only sets a CSS variable the fixture never draws"`
	cases := []struct {
		name, stories string
		want          []string
	}{
		{"valid", `{"id":"default","name":"Default","role":"anatomy","args":{}},
			{"id":"quiet","name":"Quiet","role":"boundary","args":{},"inert":{"sameAs":"default",` + reason + `}}`, nil},
		{"unknown target", `{"id":"default","name":"Default","role":"anatomy","args":{}},
			{"id":"quiet","name":"Quiet","role":"boundary","args":{},"inert":{"sameAs":"nowhere",` + reason + `}}`, []string{"inert_same_as"}},
		{"self", `{"id":"default","name":"Default","role":"anatomy","args":{}},
			{"id":"quiet","name":"Quiet","role":"boundary","args":{},"inert":{"sameAs":"quiet",` + reason + `}}`, []string{"inert_same_as"}},
		{"chain", `{"id":"default","name":"Default","role":"anatomy","args":{}},
			{"id":"a","name":"A","role":"boundary","args":{},"inert":{"sameAs":"default",` + reason + `}},
			{"id":"b","name":"B","role":"boundary","args":{},"inert":{"sameAs":"a",` + reason + `}}`, []string{"inert_same_as"}},
		{"anatomy", `{"id":"default","name":"Default","role":"anatomy","args":{},"inert":{"sameAs":"default",` + reason + `}}`, []string{"inert_anatomy"}},
		{"short reason", `{"id":"default","name":"Default","role":"anatomy","args":{}},
			{"id":"quiet","name":"Quiet","role":"boundary","args":{},"inert":{"sameAs":"default","reason":"no change"}}`, []string{"inert_reason"}},
		{"claims a state", `{"id":"default","name":"Default","role":"anatomy","args":{}},
			{"id":"quiet","name":"Quiet","role":"boundary","states":["loading"],"args":{},"inert":{"sameAs":"default",` + reason + `}}`, []string{"inert_states"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, diagnostics := parseStoryFixture(t, "", tc.stories)
			got := diagnosticRules(diagnostics, StoryDiagnosticError)
			if !slices.Equal(got, tc.want) {
				t.Fatalf("rules = %v, want %v (%v)", got, tc.want, diagnostics)
			}
		})
	}
}
