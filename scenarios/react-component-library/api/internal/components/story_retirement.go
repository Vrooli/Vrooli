package components

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// Story coverage is only ever added to by a migration, never silently lost. A
// release that drops a story its predecessor carried must say so in the
// contract's `retired` list; a story that tested something (an interaction, an
// expectation beyond bare visibility, or a specimen) cannot disappear without
// that record. A story that only rendered the component (visible, no
// interactions, no specimen) tested nothing a successor cannot re-derive, so
// it may be dropped without a note.

// StorySubstance names what a story tested beyond rendering the component, in
// the order a removal is reported. Empty means the story tested nothing a
// retirement would have to account for.
func StorySubstance(story StoryDefinition) []string {
	var substance []string
	if len(story.Interactions) > 0 {
		substance = append(substance, "interactions")
	}
	for _, expectation := range story.Expect {
		if expectation.Kind != "visible" {
			substance = append(substance, "expectations")
			break
		}
	}
	if story.Composition != nil && story.Composition.Specimen != nil {
		substance = append(substance, "a specimen")
	}
	return substance
}

// UnexplainedStoryRemovals is the story ids the previous contract carried, that
// the next one no longer has and does not list as retired, each with what it
// tested. Only stories that tested something are reported.
func UnexplainedStoryRemovals(previous, next *StoryContract) []string {
	if previous == nil || next == nil {
		return nil
	}
	kept := make(map[string]bool, len(next.Stories)+len(next.Retired))
	for _, story := range next.Stories {
		kept[story.ID] = true
	}
	for _, retired := range next.Retired {
		kept[retired.ID] = true
	}
	var removed []string
	for _, story := range previous.Stories {
		if kept[story.ID] {
			continue
		}
		if substance := StorySubstance(story); len(substance) > 0 {
			removed = append(removed, fmt.Sprintf("%s (tested %s)", story.ID, strings.Join(substance, ", ")))
		}
	}
	sort.Strings(removed)
	return removed
}

// validateRetiredStories checks the `retired` list itself: well-formed ids, a
// reason that says why, no duplicates, no story both retired and present, and
// a replacement that exists.
func validateRetiredStories(contract *StoryContract) []StoryDiagnostic {
	var diagnostics []StoryDiagnostic
	live := make(map[string]bool, len(contract.Stories))
	for _, story := range contract.Stories {
		live[story.ID] = true
	}
	seen := map[string]bool{}
	for index, retired := range contract.Retired {
		pointer := fmt.Sprintf("/retired/%d", index)
		switch {
		case !validStoryID(retired.ID):
			diagnostics = append(diagnostics, storyDiagnostic(pointer+"/id", "retired_id", "a retired story needs the id the earlier release gave it"))
		case seen[retired.ID]:
			diagnostics = append(diagnostics, storyDiagnostic(pointer+"/id", "retired_duplicate", fmt.Sprintf("story %q is retired twice", retired.ID)))
		case live[retired.ID]:
			diagnostics = append(diagnostics, storyDiagnostic(pointer+"/id", "retired_present", fmt.Sprintf("story %q is both retired and still declared", retired.ID)))
		}
		seen[retired.ID] = true
		if len(strings.TrimSpace(retired.Reason)) < storyReasonMinLength {
			diagnostics = append(diagnostics, storyDiagnostic(pointer+"/reason", "retired_reason", fmt.Sprintf("a retired story needs a reason of at least %d characters saying why it is gone", storyReasonMinLength)))
		}
		if retired.ReplacedBy != "" && !live[retired.ReplacedBy] {
			diagnostics = append(diagnostics, storyDiagnostic(pointer+"/replacedBy", "retired_replacement", fmt.Sprintf("replacedBy %q is not a story in this contract", retired.ReplacedBy)))
		}
	}
	return diagnostics
}

// draftStoryRetirement compares a draft's story contract with the component's
// latest release. It returns the unexplained removals, or nil when there is
// nothing to compare (no previous release, no readable previous contract).
func draftStoryRetirement(root string, c Component, next *StoryContract) []string {
	previousVersion := strings.TrimSpace(c.LatestVersion)
	if previousVersion == "" || next == nil {
		return nil
	}
	raw, err := os.ReadFile(filepath.Join(root, componentAssetRoot(c), c.Slug, "versions", previousVersion, "story.json"))
	if err != nil {
		return nil
	}
	previous, diagnostics := ParseStoryContract(raw)
	if previous == nil || len(StoryContractErrors(diagnostics)) > 0 {
		return nil
	}
	return UnexplainedStoryRemovals(previous, next)
}
