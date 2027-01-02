package gates

import (
	"fmt"
	"slices"
	"strings"

	"react-component-library/internal/components"
)

// nestedEnumFindings reports the enum options of array item props that no story
// renders. An item type such as `{ tone: "info" | "danger" }` is as much a public
// axis as a top-level enum, but it cannot take an axis story (the axis is a whole
// prop), so the requirement is that some story's args carry an item with each
// option. The finding is informational: it lists what no fixture exercises.
func nestedEnumFindings(root, storyPath, assetID, version string, surface components.PropSurface, evidence storyEvidence) []Finding {
	var findings []Finding
	for _, field := range surface.Fields {
		if field.Kind != components.StoryFieldArray || field.Item == nil {
			continue
		}
		for _, item := range field.Item.Fields {
			if item.Kind != components.StoryFieldEnum {
				continue
			}
			seen := map[string]bool{}
			for _, story := range evidence.stories {
				for _, value := range itemValues(evidence.renders.Render(story.ID).Args[field.Path], item.Path) {
					seen[value] = true
				}
			}
			var missing []string
			for _, option := range item.Options {
				if !seen[option] {
					missing = append(missing, option)
				}
			}
			if len(missing) == 0 {
				continue
			}
			findings = append(findings, Finding{
				Code: "catalog.story_nested_enum_uncovered", AssetID: assetID, File: repoRel(root, storyPath),
				Message:     fmt.Sprintf("%s: no story renders %s.%s as %s (options: %s)", version, field.Path, item.Path, strings.Join(quoted(missing), ", "), strings.Join(quoted(item.Options), ", ")),
				Remediation: fmt.Sprintf("Add an item with each missing %q value to the args of a story that renders %q, or to a specimen that does.", item.Path, field.Path),
				DocsRef:     "docs/concepts/STORY-CONTRACT.md#derived-requirements",
			})
		}
	}
	return findings
}

// itemValues returns the string values of one key across the items of an array
// arg.
func itemValues(array any, key string) []string {
	items, ok := array.([]any)
	if !ok {
		return nil
	}
	var values []string
	for _, item := range items {
		if object, ok := item.(map[string]any); ok {
			if value, ok := object[key].(string); ok && !slices.Contains(values, value) {
				values = append(values, value)
			}
		}
	}
	return values
}

func quoted(values []string) []string {
	out := make([]string, len(values))
	for i, value := range values {
		out[i] = fmt.Sprintf("%q", value)
	}
	return out
}
