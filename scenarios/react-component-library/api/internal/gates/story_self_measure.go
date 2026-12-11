package gates

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"react-component-library/internal/components"
	"react-component-library/internal/storymodule"
)

// selfMeasureRE names the browser APIs a specimen uses to inspect or annotate its
// own render. Measuring is the fixture check's and the component test's job, run
// against every fixture by the same code; a specimen that measures itself ships
// a private verdict nothing else can audit.
var selfMeasureRE = regexp.MustCompile(`\b(getComputedStyle|querySelectorAll|querySelector|getBoundingClientRect|setAttribute)\s*\(|\.dataset\b`)

// storySelfMeasureFindings reports each specimen export that measures its own
// render, once per export however many stories share it.
func storySelfMeasureFindings(root, storyPath, assetID string, contract *components.StoryContract) []Finding {
	source, err := os.ReadFile(filepath.Join(filepath.Dir(storyPath), "story.tsx"))
	if err != nil {
		return nil
	}
	module := storymodule.Parse(string(source))
	reported := map[string]bool{}
	var findings []Finding
	for _, story := range contract.Stories {
		export := specimenExport(contract, story)
		if export == "" || reported[export] {
			continue
		}
		reported[export] = true
		apis := map[string]bool{}
		for _, match := range selfMeasureRE.FindAllStringSubmatch(module.ReachableSource(export), -1) {
			name := strings.TrimSuffix(strings.TrimSpace(match[0]), "(")
			apis[strings.TrimSpace(name)] = true
		}
		if len(apis) == 0 {
			continue
		}
		names := make([]string, 0, len(apis))
		for name := range apis {
			names = append(names, name)
		}
		sort.Strings(names)
		findings = append(findings, Finding{
			Code: "catalog.story_self_measuring", AssetID: assetID, File: repoRel(root, storyPath),
			Message:     fmt.Sprintf("specimen %q measures its own render (%s)", export, strings.Join(names, ", ")),
			Remediation: "A fixture only renders the component. Move the measurement into the component test or a fixture check, which run the same assertion against every fixture; delete the probe from story.tsx.",
			DocsRef:     "docs/concepts/STORY-CONTRACT.md#fixture-principle",
		})
	}
	return findings
}
