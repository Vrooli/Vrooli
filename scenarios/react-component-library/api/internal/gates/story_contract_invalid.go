package gates

import (
	"fmt"

	"react-component-library/internal/components"
)

// contractInvalidFindings relays the parser's errors for a story contract the
// other story gates cannot measure (coverage, distinctness and args-fields skip
// an invalid contract). It is the one place they are reported, in the parser's
// own words, so an author error never reads as a runner fault or as silence.
// raw_node_tag_name has its own code and is reported for every version.
func contractInvalidFindings(root, storyPath, assetID string, diagnostics []components.StoryDiagnostic) []Finding {
	var findings []Finding
	for _, diagnostic := range components.StoryContractErrors(diagnostics) {
		if diagnostic.Rule == "raw_node_tag_name" {
			continue
		}
		findings = append(findings, Finding{
			Code: "catalog.story_contract_invalid", AssetID: assetID, File: repoRel(root, storyPath),
			Message:     fmt.Sprintf("story.json %s: %s (%s)", diagnostic.Pointer, diagnostic.Detail, diagnostic.Rule),
			Remediation: "Fix story.json so it parses and validates; until it does, no story gate can measure this version and it cannot be previewed or published.",
			DocsRef:     "docs/concepts/STORY-CONTRACT.md#diagnostics-and-authoring",
		})
	}
	return findings
}
