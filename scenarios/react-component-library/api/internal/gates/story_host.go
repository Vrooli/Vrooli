package gates

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"react-component-library/internal/components"
	"react-component-library/internal/storymodule"
)

var providerTagRE = regexp.MustCompile(`<[A-Z][\w$]*Provider[\s/>.]`)

// storyHostFindings verifies every declared host. A host is a claim that the
// component cannot render without one semantic element, so the claim must name
// an element from the allowlist and the specimen must actually render it; a
// host that is neither is a free pass around the context-wrapper detector.
func storyHostFindings(root, storyPath, assetID string, contract *components.StoryContract) []Finding {
	var module storymodule.Module
	if source, err := os.ReadFile(filepath.Join(filepath.Dir(storyPath), "story.tsx")); err == nil {
		module = storymodule.Parse(string(source))
	}
	var findings []Finding
	report := func(story components.StoryDefinition, message string) {
		findings = append(findings, Finding{
			Code: "catalog.story_host_invalid", AssetID: assetID, File: repoRel(root, storyPath),
			Message:     fmt.Sprintf("story %q declares host %q: %s", story.ID, story.Host.Element, message),
			Remediation: fmt.Sprintf("A host is the one semantic element the component cannot render without (%s). Delete `host` when the component renders on its own; a story that needs more composes it in story.tsx without declaring a host.", strings.Join(components.StoryHostElements, ", ")),
			DocsRef:     "docs/concepts/STORY-CONTRACT.md#story-host",
		})
	}
	for _, story := range contract.Stories {
		if story.Host == nil {
			continue
		}
		if !slices.Contains(components.StoryHostElements, story.Host.Element) {
			report(story, "the element is not an allowed host")
			continue
		}
		export := specimenExport(contract, story)
		if export == "" {
			report(story, "a host needs a specimen that renders it, and the story has none")
			continue
		}
		rendered := module.ReachableSource(export)
		if story.Host.Element == "provider" {
			if !providerTagRE.MatchString(rendered) {
				report(story, fmt.Sprintf("specimen %q renders no *Provider element", export))
			}
			continue
		}
		if !regexp.MustCompile(`<` + regexp.QuoteMeta(story.Host.Element) + `[\s/>]`).MatchString(rendered) {
			report(story, fmt.Sprintf("specimen %q renders no <%s> element", export, story.Host.Element))
		}
	}
	return findings
}
