package components

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func enumSurface(path string, options ...string) PropSurface {
	return PropSurface{Status: PropSurfaceResolved, Fields: []PropField{{Path: path, Kind: StoryFieldEnum, Options: options, Default: options[0]}}}
}

func parseCoverageContract(t *testing.T, stories string) *StoryContract {
	t.Helper()
	contract, diagnostics := ParseStoryContract([]byte(`{"schemaVersion":5,"kind":"component","environment":{"fixtures":[]},"stories":[` + stories + `]}`))
	if len(StoryContractErrors(diagnostics)) > 0 || contract == nil {
		t.Fatalf("contract invalid: %v", diagnostics)
	}
	return contract
}

// The compiler's options, not the hand-authored args.fields, decide what must be
// rendered: an option the author never listed is still a gap.
func TestStoryCoverageGapsUseTheCompilerSurface(t *testing.T) {
	contract := parseCoverageContract(t, `
		{"id":"default","name":"Default","role":"anatomy","args":{}},
		{"id":"primary","name":"Primary","role":"axis","axis":"tone","args":{"tone":"primary"}}`)
	gaps, err := StoryCoverageGaps(contract, enumSurface("tone", "default", "primary", "danger"), nil, "")
	if err != nil {
		t.Fatal(err)
	}
	want := []StoryCoverageGap{{Path: "tone", Value: "danger"}}
	if !reflect.DeepEqual(gaps, want) {
		t.Fatalf("gaps = %v, want %v (the anatomy renders the default, the axis story renders primary)", gaps, want)
	}
}

// The component's default is rendered by any story that omits the prop.
func TestStoryCoverageGapsCreditTheDefaultToStoriesThatOmitTheProp(t *testing.T) {
	contract := parseCoverageContract(t, `
		{"id":"default","name":"Default","role":"anatomy","args":{"label":"x"}},
		{"id":"loose","name":"Loose","role":"boundary","args":{"label":"y"}}`)
	gaps, err := StoryCoverageGaps(contract, enumSurface("tone", "plain", "bold"), nil, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(gaps) != 1 || gaps[0].Value != "bold" {
		t.Fatalf("gaps = %v, want only bold (plain is what a story renders when it omits the prop)", gaps)
	}
}

// The preflight reads the options with the compiler, so a component whose props
// cannot be read fails closed instead of passing for "no gaps".
func TestEnumCoverageGapsReadsThePropsWithTheCompilerAndFailsClosed(t *testing.T) {
	library := t.TempDir()
	versionDir := filepath.Join(library, "components", "Pill", "versions", "1.0.0")
	if err := os.MkdirAll(versionDir, 0o755); err != nil {
		t.Fatal(err)
	}
	component := Component{LibraryID: "react-component-library:Pill", Slug: "Pill", ManifestPath: "components/Pill/component.json"}
	contract := parseCoverageContract(t, `{"id":"default","name":"Default","role":"anatomy","args":{"tone":"calm"}}`)

	write := func(source string) {
		if err := os.WriteFile(filepath.Join(versionDir, "Pill.tsx"), []byte(source), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(`type PillProps = { tone?: "calm" | "alert" }; export function Pill(props: PillProps) { return props.tone; }`)
	gaps, err := EnumCoverageGaps(context.Background(), library, component, "1.0.0", contract)
	if err != nil || len(gaps) != 1 || gaps[0].Value != "alert" {
		t.Fatalf("gaps = %v err = %v, want the unrendered option alert", gaps, err)
	}

	write(`export function Pill(props: any) { return null; }`)
	_, err = EnumCoverageGaps(context.Background(), library, component, "1.0.0", contract)
	var underived ErrPropsUnderived
	if !errors.As(err, &underived) {
		t.Fatalf("err = %v, want ErrPropsUnderived for a component the compiler cannot read", err)
	}
}

// A specimen's `covers` is a claim, and the same claim is judged the same way by
// the gate and by the draft-publish preflight: an option counts only when the
// specimen's story.tsx names it or receives it through the story's args.
func TestStoryCoverageGapsCreditASpecimensCoversOnlyForOptionsItDraws(t *testing.T) {
	contract := parseCoverageContract(t, `
		{"id":"default","name":"Default","role":"anatomy","args":{}},
		{"id":"matrix","name":"Matrix","role":"axis","axis":"tone","args":{},"covers":{"tone":["primary","danger"]},"composition":{"specimen":{"module":"./story.tsx","export":"Matrix"}}}`)
	surface := enumSurface("tone", "default", "primary", "danger")

	drawsOnlyPrimary := t.TempDir()
	if err := os.WriteFile(filepath.Join(drawsOnlyPrimary, "story.tsx"), []byte("export function Matrix() { return <Chip tone=\"primary\" />; }\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	gaps, err := StoryCoverageGaps(contract, surface, nil, drawsOnlyPrimary)
	if err != nil {
		t.Fatal(err)
	}
	if want := []StoryCoverageGap{{Path: "tone", Value: "danger"}}; !reflect.DeepEqual(gaps, want) {
		t.Fatalf("gaps = %v, want %v: the specimen claims danger but never draws it", gaps, want)
	}

	gaps, err = StoryCoverageGaps(contract, surface, nil, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(gaps) != 2 {
		t.Fatalf("gaps = %v, want primary and danger: with no story.tsx a covers claim has nothing behind it", gaps)
	}
}

// A specimen draws the option its story's args set when it receives the arg: the
// anatomy of a component whose specimen only supplies a store needs no `covers`
// to count for the mode its args name, while a specimen that never reads the arg
// draws nothing for it.
func TestStoryCoverageGapsCreditTheArgsASpecimenReceives(t *testing.T) {
	contract := parseCoverageContract(t, `
		{"id":"default","name":"Default","role":"anatomy","args":{"tone":"danger"},"composition":{"specimen":{"module":"./story.tsx","export":"Spreads"}}},
		{"id":"blind","name":"Blind","role":"boundary","args":{"tone":"primary"},"composition":{"specimen":{"module":"./story.tsx","export":"Blind"}}}`)
	surface := enumSurface("tone", "default", "primary", "danger")
	storyDir := t.TempDir()
	source := "export function Spreads({ args }) { return <Chip {...args} />; }\nexport function Blind() { return <Chip tone=\"default\" />; }\n"
	if err := os.WriteFile(filepath.Join(storyDir, "story.tsx"), []byte(source), 0o600); err != nil {
		t.Fatal(err)
	}
	gaps, err := StoryCoverageGaps(contract, surface, nil, storyDir)
	if err != nil {
		t.Fatal(err)
	}
	if want := []StoryCoverageGap{{Path: "tone", Value: "default"}, {Path: "tone", Value: "primary"}}; !reflect.DeepEqual(gaps, want) {
		t.Fatalf("gaps = %v, want %v: the spreading specimen draws danger, the blind one draws nothing its args say", gaps, want)
	}
}

// An open set's options are a vocabulary: one rendered option meets the prop,
// and a prop with none rendered reports a single open gap, not one per option.
func TestStoryCoverageGapsAskAnOpenSetForOneRenderedOption(t *testing.T) {
	surface := enumSurface("icon", "check", "close", "menu", "plus")
	surface.Fields[0].Default = ""
	surface.Fields[0].OpenSet = "registry-key"

	none := parseCoverageContract(t, `{"id":"default","name":"Default","role":"anatomy","args":{}}`)
	gaps, err := StoryCoverageGaps(none, surface, nil, "")
	if err != nil {
		t.Fatal(err)
	}
	if want := []StoryCoverageGap{{Path: "icon", Value: "check", Open: true}}; !reflect.DeepEqual(gaps, want) {
		t.Fatalf("gaps = %v, want one open gap %v", gaps, want)
	}

	one := parseCoverageContract(t, `
		{"id":"default","name":"Default","role":"anatomy","args":{}},
		{"id":"icon","name":"Icon","role":"axis","axis":"icon","args":{"icon":"menu"}}`)
	if gaps, err = StoryCoverageGaps(one, surface, nil, ""); err != nil || len(gaps) != 0 {
		t.Fatalf("one rendered option meets an open set, got gaps %v (err %v)", gaps, err)
	}

	closed := surface
	closed.Fields = []PropField{surface.Fields[0]}
	closed.Fields[0].OpenSet = ""
	if gaps, _ = StoryCoverageGaps(one, closed, nil, ""); len(gaps) != 3 {
		t.Fatalf("a closed enum still needs every option, got %v", gaps)
	}
}
