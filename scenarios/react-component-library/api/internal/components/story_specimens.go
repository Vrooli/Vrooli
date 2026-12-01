package components

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"

	"react-component-library/internal/storymodule"
)

// readStoryModule reads the story.tsx beside a story.json; ok is false when
// there is none, so a story that composes a specimen has nothing to compose.
func readStoryModule(storyDir string) (module storymodule.Module, source string, ok bool) {
	data, err := os.ReadFile(filepath.Join(storyDir, "story.tsx"))
	if err != nil {
		return storymodule.Module{}, "", false
	}
	return storymodule.Parse(string(data)), string(data), true
}

// SpecimenIdentityOf returns the specimen identity function the render analysis
// keys on, read from the story.tsx in storyDir: two exports with the same code
// are one specimen whatever they are called. Specimens from other modules, or
// whose export the file does not declare, keep their name. Nil when there is no
// story.tsx.
func SpecimenIdentityOf(storyDir string) SpecimenIdentity {
	module, _, ok := readStoryModule(storyDir)
	if !ok {
		return nil
	}
	return func(specimen StorySpecimenRef) string {
		if filepath.Base(specimen.Module) != "story.tsx" {
			return ""
		}
		return module.BodyIdentity(specimen.Export)
	}
}

// specimenDrawn returns, per specimen story, the options of each prop the
// story's specimen draws: story id, prop path, option text. A specimen story
// passes its args to the specimen, not to the component, so the options it draws
// are of two kinds, both read from story.tsx rather than trusted:
//
//   - an option the story's own args set, when the specimen receives that arg
//     (reads it as `args.name`, destructures it, or uses `args` whole); a
//     specimen that never reads the arg draws nothing for it;
//   - an option the story lists in `covers`, when the specimen names it as a
//     literal (or a list it maps over) or receives it as above. `covers` is a
//     declaration that a specimen draws a matrix of options; nothing else checks
//     it, so one specimen story could claim every option of an axis without
//     drawing any.
//
// Stories that render the component directly, or through a harness, are not in
// the result.
func specimenDrawn(storyDir string, contract *StoryContract, renders *StoryRenders) map[string]map[string]map[string]bool {
	module, source, _ := readStoryModule(storyDir)
	text := storymodule.StripComments(source)
	drawn := map[string]map[string]map[string]bool{}
	for _, story := range contract.Stories {
		specimen := renders.Render(story.ID).Composition.Specimen
		if specimen == nil {
			continue
		}
		reads, readsAll := module.ArgReads(specimen.Export)
		received := func(path string) bool { return reads[path] || readsAll }
		options := map[string]map[string]bool{}
		draw := func(path, option string) {
			if options[path] == nil {
				options[path] = map[string]bool{}
			}
			options[path][option] = true
		}
		var args map[string]json.RawMessage
		_ = json.Unmarshal(story.Args, &args)
		for path, raw := range args {
			var value any
			if json.Unmarshal(raw, &value) != nil || !received(path) {
				continue
			}
			switch value.(type) {
			case string, float64, bool:
				draw(path, fmt.Sprint(value))
			}
		}
		for path, covered := range story.Covers {
			for _, option := range covered {
				if (received(path) && args[path] != nil && jsonValuesEqual(args[path], option)) || mentionsOption(text, option) {
					draw(path, strings.Trim(strings.TrimSpace(string(option)), `"`))
				}
			}
		}
		drawn[story.ID] = options
	}
	return drawn
}

// mentionsOption reports whether the source names the option as a string literal.
func mentionsOption(source string, option json.RawMessage) bool {
	var value any
	if json.Unmarshal(option, &value) != nil {
		return false
	}
	name, ok := value.(string)
	if !ok || name == "" {
		return true
	}
	for _, quote := range []string{`"`, `'`, "`"} {
		if strings.Contains(source, quote+name+quote) {
			return true
		}
	}
	return false
}

func jsonValuesEqual(left, right []byte) bool {
	var leftValue, rightValue any
	return json.Unmarshal(left, &leftValue) == nil && json.Unmarshal(right, &rightValue) == nil && reflect.DeepEqual(leftValue, rightValue)
}
