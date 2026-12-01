package gates

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const aliasChipSource = `type ChipProps = { tone?: "primary" | "danger" | "destructive" | "default" };
export function Chip(props: ChipProps) { return <span data-tone={props.tone}>Plans</span>; }`

func aliasStories(extra string) string {
	return storyContractJSON(withComma(extra), `
		{"id":"default","name":"Default","role":"anatomy","args":{"tone":"primary"},"expect":[{"kind":"visible"}]},
		{"id":"danger","name":"Danger","role":"axis","axis":"tone","covers":{"tone":["danger"]},"args":{"tone":"danger"},"expect":[{"kind":"visible"}]}`)
}

func coverageMessages(t *testing.T, stories string, source string) (blocking, informational []string) {
	t.Helper()
	root := t.TempDir()
	writeStoryAsset(t, root, "Chip", map[string]string{"story.json": stories, "Chip.tsx": source})
	result, err := ValidateStoryCoverage(Scope{Root: root})
	if err != nil {
		t.Fatal(err)
	}
	for _, finding := range result.Findings {
		blocking = append(blocking, finding.Code+": "+finding.Message)
	}
	for _, finding := range result.InformationalFindings {
		informational = append(informational, finding.Code+": "+finding.Message)
	}
	return blocking, informational
}

func withComma(header string) string {
	if header == "" {
		return ""
	}
	return "," + header
}

func joined(lines []string) string { return strings.Join(lines, "\n") }

func TestAliasedOptionsAreRenderedWhenTheirTargetIs(t *testing.T) {
	without, _ := coverageMessages(t, aliasStories(""), aliasChipSource)
	if !strings.Contains(joined(without), `"default"`) || !strings.Contains(joined(without), `"destructive"`) {
		t.Fatalf("without aliases the unrendered options are gaps, got: %v", without)
	}
	aliases := `"aliases":[{"prop":"tone","options":["destructive"],"sameAs":"danger","reason":"The component maps destructive to the danger style"},{"prop":"tone","options":["default"],"sameAs":"primary","reason":"The code default is the primary style"}]`
	with, informational := coverageMessages(t, aliasStories(aliases), aliasChipSource)
	if len(with) != 0 {
		t.Fatalf("aliased options should need no story, got blocking: %v", with)
	}
	if !strings.Contains(joined(informational), "catalog.story_alias:") || !strings.Contains(joined(informational), "danger style") {
		t.Fatalf("each alias is reported with its reason, got: %v", informational)
	}
}

func TestAnAliasDoesNotRenderItsTarget(t *testing.T) {
	stories := storyContractJSON(`,"aliases":[{"prop":"tone","options":["destructive"],"sameAs":"danger","reason":"The component maps destructive to the danger style"}]`, `
		{"id":"default","name":"Default","role":"anatomy","args":{"tone":"primary"},"expect":[{"kind":"visible"}]}`)
	blocking, _ := coverageMessages(t, stories, aliasChipSource)
	if !strings.Contains(joined(blocking), `"danger"`) {
		t.Fatalf("the target still needs its own story, got: %v", blocking)
	}
}

func TestAnAliasMustNameOptionsTheComponentDeclares(t *testing.T) {
	aliases := `"aliases":[{"prop":"tone","options":["ghost"],"sameAs":"danger","reason":"The component maps ghost to the danger style"},{"prop":"label","options":["x"],"sameAs":"y","reason":"Label is not an enum of the component"}]`
	blocking, _ := coverageMessages(t, aliasStories(aliases), aliasChipSource)
	text := joined(blocking)
	if !strings.Contains(text, `catalog.story_alias_invalid: alias of "tone" names "ghost"`) || !strings.Contains(text, `prop "label", which is not an enum`) {
		t.Fatalf("an alias naming options or props the component lacks is invalid, got: %v", blocking)
	}
}

func TestAnAliasedErrorOptionDerivesNoErrorState(t *testing.T) {
	source := `type P = { tone?: "primary" | "error" };
export function Chip(props: P) { return <span data-tone={props.tone}>Plans</span>; }`
	stories := func(aliases string) string {
		return storyContractJSON(withComma(aliases), `
		{"id":"default","name":"Default","role":"anatomy","args":{"tone":"primary"},"expect":[{"kind":"visible"}]}`)
	}
	blocking, _ := coverageMessages(t, stories(""), source)
	if !strings.Contains(joined(blocking), `"error" state`) {
		t.Fatalf("an enum error option derives the error state, got: %v", blocking)
	}
	aliased := `"aliases":[{"prop":"tone","options":["error"],"sameAs":"primary","reason":"error is drawn as the primary style here"}]`
	blocking, _ = coverageMessages(t, stories(aliased), source)
	if strings.Contains(joined(blocking), `"error" state`) {
		t.Fatalf("an aliased error option shows no error state of its own, got: %v", blocking)
	}
}

func TestAnAliasIsContradictedByStoriesMeasuredDrawingDifferently(t *testing.T) {
	aliases := `"aliases":[{"prop":"tone","options":["destructive"],"sameAs":"danger","reason":"The component maps destructive to the danger style"},{"prop":"tone","options":["default"],"sameAs":"primary","reason":"The code default is the primary style"}]`
	stories := storyContractJSON(","+aliases, `
		{"id":"default","name":"Default","role":"anatomy","args":{"tone":"primary"},"expect":[{"kind":"visible"}]},
		{"id":"danger","name":"Danger","role":"axis","axis":"tone","args":{"tone":"danger"},"expect":[{"kind":"visible"}]},
		{"id":"destructive","name":"Destructive","role":"boundary","args":{"tone":"destructive"},"expect":[{"kind":"visible"}]}`)
	for name, test := range map[string]struct {
		hashes     map[string]string
		contradict bool
	}{
		"same drawing":      {map[string]string{"default": "a", "danger": "b", "destructive": "b"}, false},
		"different drawing": {map[string]string{"default": "a", "danger": "b", "destructive": "c"}, true},
		"unmeasured":        {map[string]string{"default": "a", "danger": "b"}, false},
	} {
		root := t.TempDir()
		pointers := `"latest":"1.0.0"`
		storyPath := writeStoryVersion(t, root, "Chip", "1.0.0", pointers, map[string]string{"story.json": stories, "Chip.tsx": aliasChipSource})
		manifest := `{"libraryId":"react-component-library:Chip","catalogId":"components.chip","assetKind":"component",` + pointers + `}`
		if err := os.WriteFile(filepath.Join(filepath.Dir(filepath.Dir(filepath.Dir(storyPath))), "component.json"), []byte(manifest), 0o600); err != nil {
			t.Fatal(err)
		}
		result, err := ValidateStoryCoverage(Scope{Root: root, StoryMeasurements: func(string, string) (map[string]StoryMeasurement, error) { return measurementsOf(test.hashes), nil }})
		if err != nil {
			t.Fatal(err)
		}
		contradicted := strings.Contains(findingMessages(result.Findings), `draws as "danger", but stories`)
		if contradicted != test.contradict {
			t.Errorf("%s: contradicted = %v, want %v; findings: %s", name, contradicted, test.contradict, findingMessages(result.Findings))
		}
	}
}

// The compiler marks the enums whose options are a vocabulary, and the gate then
// asks one rendered option of them, from whichever story renders it.
func TestOpenSetsReadFromTheCompilerNeedOneRenderedOption(t *testing.T) {
	source := `export type IconName = "check" | "close" | "menu" | "plus";
export const ICON_REGISTRY: Record<IconName, string> = { check: "c", close: "x", menu: "m", plus: "p" };
type Align = "start" | "center" | "end" | (string & {});
type ChipProps = { icon?: IconName; align?: Align; tone?: "primary" | "danger" };
export function Chip(props: ChipProps) { return <span data-icon={props.icon} data-align={props.align} data-tone={props.tone}>Plans</span>; }`
	anatomy := `{"id":"default","name":"Default","role":"anatomy","args":{"tone":"primary"},"expect":[{"kind":"visible"}]}`
	tone := `{"id":"tone","name":"Tone","role":"axis","axis":"tone","covers":{"tone":["danger"]},"args":{"tone":"danger"},"expect":[{"kind":"visible"}]}`
	blocking, _ := coverageMessages(t, storyContractJSON("", anatomy+","+tone), source)
	text := joined(blocking)
	for _, prop := range []string{`"icon"`, `"align"`} {
		if !strings.Contains(text, "no story renders any option of prop "+prop) {
			t.Errorf("an open set with no rendered option is one gap, got: %v", blocking)
		}
	}
	icon := `{"id":"icon","name":"Icon","role":"axis","axis":"icon","covers":{"icon":["menu"]},"args":{"tone":"primary","icon":"menu"},"expect":[{"kind":"visible"}]}`
	align := `{"id":"align","name":"Align","role":"axis","axis":"align","covers":{"align":["center"]},"args":{"tone":"primary","align":"center"},"expect":[{"kind":"visible"}]}`
	blocking, _ = coverageMessages(t, storyContractJSON("", anatomy+","+tone+","+icon+","+align), source)
	if len(blocking) != 0 {
		t.Fatalf("one story rendering one option of each open set meets them, got: %v", blocking)
	}
}

// The harness tries each declared alias itself, drawing the real component with
// the prop at the option and at its target. That reading is the direct
// refutation or proof; two stories that happen to differ only in the prop are
// the fallback, and a claim nothing held blocks an open draft.
func TestAnAliasIsJudgedByTheHarnessTryBeforeAnyPairOfStories(t *testing.T) {
	aliases := `"aliases":[{"prop":"tone","options":["destructive"],"sameAs":"danger","reason":"The component maps destructive to the danger style"}]`
	// No story renders `destructive`, so only the harness can say what it draws.
	stories := storyContractJSON(","+aliases, `
		{"id":"default","name":"Default","role":"anatomy","args":{"tone":"primary"},"expect":[{"kind":"visible"}]},
		{"id":"danger","name":"Danger","role":"axis","axis":"tone","covers":{"tone":["danger"]},"args":{"tone":"danger"},"expect":[{"kind":"visible"}]}`)
	try := func(verdict, detail string) AliasReading {
		return AliasReading{Prop: "tone", Option: "destructive", SameAs: "danger", Verdict: verdict, Detail: detail}
	}
	for name, test := range map[string]struct {
		measurements map[string]StoryMeasurement
		contradicted bool
		unverified   bool
	}{
		"the harness drew both and they match":  {map[string]StoryMeasurement{"default": {Drawn: "a", Aliases: []AliasReading{try("pass", "")}}, "danger": {Drawn: "b"}}, false, false},
		"the harness drew both and they differ": {map[string]StoryMeasurement{"default": {Drawn: "a", Aliases: []AliasReading{try("fail", "the box is 12px taller")}}, "danger": {Drawn: "b"}}, true, false},
		"the harness could not try it":          {map[string]StoryMeasurement{"default": {Drawn: "a", Aliases: []AliasReading{try("unmeasured", "unstable render")}}, "danger": {Drawn: "b"}}, false, true},
		"the report predates the probe":         {map[string]StoryMeasurement{"default": {Drawn: "a"}, "danger": {Drawn: "b"}}, false, true},
		"no report at all":                      {nil, false, false},
	} {
		root := t.TempDir()
		pointers := `"latest":"1.0.0","draft":"1.0.1-draft.1"`
		storyPath := writeStoryVersion(t, root, "Chip", "1.0.1-draft.1", pointers, map[string]string{"story.json": stories, "Chip.tsx": aliasChipSource})
		manifest := `{"libraryId":"react-component-library:Chip","catalogId":"components.chip","assetKind":"component",` + pointers + `}`
		if err := os.WriteFile(filepath.Join(filepath.Dir(filepath.Dir(filepath.Dir(storyPath))), "component.json"), []byte(manifest), 0o600); err != nil {
			t.Fatal(err)
		}
		result, err := ValidateStoryCoverage(Scope{Root: root, StoryMeasurements: func(string, string) (map[string]StoryMeasurement, error) { return test.measurements, nil }})
		if err != nil {
			t.Fatal(err)
		}
		text := findingMessages(result.Findings)
		if got := strings.Contains(text, "the harness drew both and they differ: the box is 12px taller"); got != test.contradicted {
			t.Errorf("%s: contradicted = %v, want %v; findings: %s", name, got, test.contradicted, text)
		}
		if got := strings.Contains(text, "nothing in the current report shows it"); got != test.unverified {
			t.Errorf("%s: unverified = %v, want %v; findings: %s", name, got, test.unverified, text)
		}
	}
}
