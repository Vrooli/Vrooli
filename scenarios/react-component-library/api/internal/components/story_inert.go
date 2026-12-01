package components

import (
	"fmt"
	"strings"
)

// StoryInert declares that a story's condition draws the same DOM as another
// story's: the component does not render this enum option, value or state any
// differently, so the story records that the condition was exercised without
// pretending to show something new. The draft-publish preflight demands that every
// enum option appears in some story; without this declaration a worker pads a
// story that renders what the default renders and nothing says so.
//
// The declaration is a claim the component test checks: the gates compare the two
// stories' measured DOM, and a declaration whose stories draw different DOM is a
// false claim, while two identical stories without it are padding.
type StoryInert struct {
	// SameAs is the id of the story this one draws identically.
	SameAs string `json:"sameAs"`
	// Reason says why the component draws the condition the same way.
	Reason string `json:"reason"`
}

// validateStoryInerts checks every inert declaration against the contract's
// stories: it points at a different, non-inert story, carries a reason, and
// cannot be the anatomy or claim a state (a story that draws the same as another
// shows no state of its own).
func validateStoryInerts(contract *StoryContract) []StoryDiagnostic {
	byID := map[string]StoryDefinition{}
	for _, story := range contract.Stories {
		byID[story.ID] = story
	}
	var diagnostics []StoryDiagnostic
	for index, story := range contract.Stories {
		if story.Inert == nil {
			continue
		}
		pointer := fmt.Sprintf("/stories/%d/inert", index)
		add := func(rule, detail string) { diagnostics = append(diagnostics, storyDiagnostic(pointer, rule, detail)) }
		if len(strings.TrimSpace(story.Inert.Reason)) < storyReasonMinLength {
			add("inert_reason", fmt.Sprintf("an inert story needs a reason of at least %d characters saying why the component draws this condition the same way", storyReasonMinLength))
		}
		target, found := byID[story.Inert.SameAs]
		switch {
		case story.Role == "anatomy":
			add("inert_anatomy", "the anatomy story is the default render and cannot be inert")
		case !found:
			add("inert_same_as", fmt.Sprintf("sameAs %q is not a story of this contract", story.Inert.SameAs))
		case story.Inert.SameAs == story.ID:
			add("inert_same_as", "a story cannot be inert relative to itself")
		case target.Inert != nil:
			add("inert_same_as", fmt.Sprintf("sameAs %q is itself inert; name the story it is inert relative to", story.Inert.SameAs))
		}
		if len(story.States) > 0 {
			add("inert_states", "a story that draws the same as another shows no state of its own; delete states, or delete inert if the story really renders differently")
		}
	}
	return diagnostics
}
