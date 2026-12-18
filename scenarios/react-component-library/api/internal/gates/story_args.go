package gates

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"

	"react-component-library/internal/components"
	"react-component-library/internal/storymodule"
)

// unknownArgFindings reports story args that reach no prop of the component. An
// arg the component does not take renders nothing, yet it changes the story's
// render key, so a duplicate story "differs" by `{"label": "x"}` when the prop is
// `title`. A story that renders through a harness passes its args to that
// composition, not to the component, and is not judged. A story that renders a
// specimen passes them to the specimen, which must read them (`args.name`, see
// ArgReads); an arg it never reads draws nothing. The accepted set includes props inherited from DOM attribute types (a button takes
// `disabled` and `aria-label`), and a surface the compiler could not read judges
// nothing: the underived finding already owns that.
func unknownArgFindings(root, storyPath, assetID, version string, surface components.PropSurface, contract *components.StoryContract, evidence storyEvidence) []keyedFinding {
	surfaceRead := surface.Status == components.PropSurfaceResolved || surface.Status == components.PropSurfacePartial
	var findings []keyedFinding
	reported := map[string]bool{}
	var module storymodule.Module
	if source, err := os.ReadFile(filepath.Join(filepath.Dir(storyPath), "story.tsx")); err == nil {
		module = storymodule.Parse(string(source))
	}
	for _, story := range contract.Stories {
		render := evidence.renders.Render(story.ID)
		if render.Composition.Harness != nil {
			continue
		}
		// accepts reports whether the arg reaches anything this story draws.
		accepts, reaches := surface.Accepts, "a prop of "+componentLabel(surface)
		if specimen := render.Composition.Specimen; specimen != nil {
			read, all := module.ArgReads(specimen.Export)
			if !module.Declared(specimen.Export) || all {
				continue
			}
			accepts, reaches = func(name string) bool { return read[name] }, fmt.Sprintf("read by specimen %q", specimen.Export)
		} else if !surfaceRead {
			continue
		}
		var args map[string]json.RawMessage
		if json.Unmarshal(story.Args, &args) != nil {
			continue
		}
		names := make([]string, 0, len(args))
		for name := range args {
			names = append(names, name)
		}
		sort.Strings(names)
		for _, name := range names {
			if accepts(name) || reported[name] {
				continue
			}
			reported[name] = true
			findings = append(findings, keyedFinding{
				Key: "arg:" + name,
				Finding: Finding{
					Code: "catalog.story_arg_unknown", AssetID: assetID, File: repoRel(root, storyPath),
					Message:     fmt.Sprintf("%s: story %q sets arg %q, which is not %s", version, story.ID, name, reaches),
					Remediation: "Rename the arg to the prop it means, or delete it. An arg no prop reads changes nothing on screen, so it cannot make a story distinct. If the story needs more than props, render it through a specimen.",
					DocsRef:     "docs/concepts/STORY-CONTRACT.md#arguments-and-safe-values",
				},
			})
		}
	}
	return findings
}

func componentLabel(surface components.PropSurface) string {
	if surface.Component != "" {
		return surface.Component
	}
	return "the component"
}
