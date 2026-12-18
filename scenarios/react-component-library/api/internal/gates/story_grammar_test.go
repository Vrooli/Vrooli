package gates

import (
	"testing"

	"react-component-library/internal/components"
)

func TestStoryGrammarAllowsDocumentedInvisibleStoryWithoutExpectation(t *testing.T) {
	contract := &components.StoryContract{Stories: []components.StoryDefinition{
		{ID: "portal", Role: "anatomy", RendersNothing: true, RendersNothingReason: "The host supplies children after hydration."},
	}}
	if storyNeedsExpectation(contract.Stories[0]) {
		t.Fatal("an explicitly invisible story must not require a visual expectation")
	}
	if !storyNeedsExpectation(components.StoryDefinition{ID: "rendered", Role: "anatomy"}) {
		t.Fatal("a rendered story without an expectation must remain a finding")
	}
}

func TestStoryGrammarPreservesBoundaryWithExplicitStateMetadata(t *testing.T) {
	story := components.StoryDefinition{Role: "boundary", States: []string{"error"}}
	if !storyGrammarBoundaryHasExplicitState(story) {
		t.Fatal("boundary state metadata should preserve a meaningful boundary frame")
	}
}

func TestStoryGrammarReportsMoreThanOneAnatomy(t *testing.T) {
	root := t.TempDir()
	writeStoryGateAsset(t, root)
	writeStoryVersion(t, root, "Card", "1.0.0", `"latest":"1.0.0"`, map[string]string{"story.json": storyContractJSON("", `
		{"id":"one","name":"One","role":"anatomy","args":{},"expect":[{"kind":"role","role":"button"}]},
		{"id":"two","name":"Two","role":"anatomy","args":{},"expect":[{"kind":"role","role":"button"}]}`)})
	result, err := ValidateStoryGrammar(Scope{Root: root})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Findings) != 1 || result.Findings[0].Code != "catalog.story_anatomy_duplicate" {
		t.Fatalf("findings = %+v, want one story_anatomy_duplicate", result.Findings)
	}
}
