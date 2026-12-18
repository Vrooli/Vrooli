package gates

import (
	"encoding/json"
	"fmt"

	"react-component-library/internal/components"
)

// inheritedExpectationFindings reports a non-anatomy story whose expectations
// are all ones the anatomy already makes. A story exists to show a condition the
// default render does not; if everything it asserts is true of the default render
// too, the assertions prove nothing about the condition, and the story can pass
// while the condition is broken. A story that declares no expectation at all is
// reported by the tautological-expectation rule, and a story that renders nothing
// asserts nothing by design.
func inheritedExpectationFindings(root, storyPath, assetID string, contract *components.StoryContract) []Finding {
	anatomy := map[string]bool{}
	for _, story := range contract.Stories {
		if story.Role != "anatomy" {
			continue
		}
		for _, expectation := range story.Expect {
			anatomy[expectationKey(expectation)] = true
		}
	}
	if len(anatomy) == 0 {
		return nil
	}
	var findings []Finding
	for _, story := range contract.Stories {
		if story.Role == "anatomy" || story.RendersNothing || len(story.Expect) == 0 {
			continue
		}
		inherited := true
		for _, expectation := range story.Expect {
			if !anatomy[expectationKey(expectation)] {
				inherited = false
				break
			}
		}
		if !inherited {
			continue
		}
		findings = append(findings, Finding{
			Code: "catalog.story_expectation_inherited", AssetID: assetID, File: repoRel(root, storyPath),
			Message:     fmt.Sprintf("story %q asserts only what the anatomy story already asserts", story.ID),
			Remediation: fmt.Sprintf("Add an expectation that holds for story %q and not for the default render: the text, count, attribute or layout that shows its condition (an empty story expects the empty message or a zero count; an overflow story expects no overflow).", story.ID),
			DocsRef:     "docs/concepts/STORY-CONTRACT.md#story-roles",
		})
	}
	return findings
}

// expectationKey identifies an expectation by its whole content.
func expectationKey(expectation components.StoryExpectation) string {
	data, _ := json.Marshal(expectation)
	return string(data)
}
