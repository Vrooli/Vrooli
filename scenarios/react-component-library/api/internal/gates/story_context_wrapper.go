package gates

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"react-component-library/internal/components"
	"react-component-library/internal/storymodule"
)

// storyContextMeasuredFindings reports every story the harness measured as not the
// component itself: page chrome around it, or none of what it painted its own
// (the `context` fixture check of the current report). This is the measurement;
// storyContextWrapperFindings below only reads names in source text and stays
// advisory.
func storyContextMeasuredFindings(root, storyPath, assetID string, contract *components.StoryContract, measured map[string]StoryMeasurement) []Finding {
	var findings []Finding
	for _, story := range contract.Stories {
		fault := measured[story.ID].ContextFault
		if fault == "" || validStoryHost(story) {
			continue
		}
		findings = append(findings, Finding{
			Code: "catalog.story_context_measured", AssetID: assetID, File: repoRel(root, storyPath),
			Message:     fmt.Sprintf("%s: story %q is not the component itself in the measured render: %s", filepath.Base(filepath.Dir(storyPath)), story.ID, fault),
			Remediation: "A fixture is the component itself. Render it directly, or declare the smallest semantic host it requires with `host`; page and scene context belong to the In Context tab.",
			DocsRef:     "docs/concepts/STORY-CONTRACT.md#fixture-principle",
		})
	}
	return findings
}

// storyContextWrapperFindings reports every story whose specimen wraps the
// component in a chrome helper, except a story that declares the required host
// it renders. The findings are informational: the detector
// reads source text, so it names a likely scene rather than proving one.
func storyContextWrapperFindings(root, storyPath, assetID string, contract *components.StoryContract) []Finding {
	source, err := os.ReadFile(filepath.Join(filepath.Dir(storyPath), "story.tsx"))
	if err != nil {
		return nil
	}
	module := storymodule.Parse(string(source))
	var findings []Finding
	for _, story := range contract.Stories {
		export := specimenExport(contract, story)
		if export == "" || validStoryHost(story) {
			continue
		}
		helper := module.ChromeHelperAround(export)
		if helper == "" {
			continue
		}
		findings = append(findings, Finding{
			Code: "catalog.story_context_wrapper", AssetID: assetID, File: repoRel(root, storyPath),
			Message:     fmt.Sprintf("story %q renders specimen %q inside the page-chrome helper <%s>", story.ID, export, helper),
			Remediation: "A fixture is the component itself. Render it directly, or declare the smallest semantic host it requires with `host`; page and scene context belong to the In Context tab.",
			DocsRef:     "docs/concepts/STORY-CONTRACT.md#fixture-principle",
		})
	}
	return findings
}

// specimenExport returns the story.tsx export a story renders, honouring the
// file-level composition when the story declares none, or "" when it renders
// the component directly.
func specimenExport(contract *components.StoryContract, story components.StoryDefinition) string {
	for _, composition := range []*components.StoryComposition{story.Composition, contract.Composition} {
		if composition != nil && composition.Specimen != nil {
			return composition.Specimen.Export
		}
	}
	return ""
}

// storyDeprecationFindings relays the parser's deprecation warnings, one
// finding per deprecated field per contract.
func storyDeprecationFindings(root, storyPath, assetID string, diagnostics []components.StoryDiagnostic) []Finding {
	counts := map[string]int{}
	first := map[string]components.StoryDiagnostic{}
	for _, diagnostic := range diagnostics {
		if diagnostic.Severity != components.StoryDiagnosticWarning || !strings.HasPrefix(diagnostic.Rule, "deprecated_") {
			continue
		}
		if counts[diagnostic.Rule] == 0 {
			first[diagnostic.Rule] = diagnostic
		}
		counts[diagnostic.Rule]++
	}
	rules := make([]string, 0, len(counts))
	for rule := range counts {
		rules = append(rules, rule)
	}
	sort.Strings(rules)
	findings := make([]Finding, 0, len(rules))
	for _, rule := range rules {
		findings = append(findings, Finding{
			Code: "catalog.story_deprecated_field", AssetID: assetID, File: repoRel(root, storyPath),
			Message:     fmt.Sprintf("%s (%d stories, first at %s)", first[rule].Detail, counts[rule], first[rule].Pointer),
			Remediation: "Remove the field in the next draft; released versions are immutable and keep it.",
			DocsRef:     "docs/concepts/STORY-CONTRACT.md#deprecated-vocabulary",
		})
	}
	return findings
}

// validStoryHost reports a story whose declared host passes verification, the
// only kind that exempts a specimen from the context-wrapper detector.
func validStoryHost(story components.StoryDefinition) bool {
	return story.Host != nil && slices.Contains(components.StoryHostElements, story.Host.Element)
}
