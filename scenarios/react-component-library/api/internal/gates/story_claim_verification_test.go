package gates

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// coverageAt runs story-coverage over a Panel version whose loading state is
// claimed only through an interaction, with the given measured drawn hashes.
func coverageAt(t *testing.T, version, pointers string, hashes map[string]string) Result {
	t.Helper()
	root := t.TempDir()
	source := `type PanelProps = { loading?: boolean }; export function Panel({ loading }: PanelProps) { return <p data-loading={loading}>Panel</p>; }`
	stories := storyContractJSON("", `
		{"id":"default","name":"Default","role":"anatomy","args":{},"expect":[{"kind":"text","value":"Panel"}]},
		{"id":"loading","name":"Loading","role":"boundary","states":["loading"],"args":{},"interactions":[{"kind":"click","target":{"role":"button","name":"Save"}}],"expect":[{"kind":"text","value":"Panel"}]}`)
	storyPath := writeStoryVersion(t, root, "Panel", version, pointers, map[string]string{"story.json": stories, "Panel.tsx": source})
	manifest := `{"libraryId":"react-component-library:Panel","catalogId":"components.panel","assetKind":"component",` + pointers + `}`
	if err := os.WriteFile(filepath.Join(filepath.Dir(filepath.Dir(filepath.Dir(storyPath))), "component.json"), []byte(manifest), 0o600); err != nil {
		t.Fatal(err)
	}
	result, err := ValidateStoryCoverage(Scope{Root: root, StoryMeasurements: func(string, string) (map[string]StoryMeasurement, error) { return measurementsOf(hashes), nil }})
	if err != nil {
		t.Fatal(err)
	}
	return result
}

func hasCode(findings []Finding, code string) bool {
	for _, finding := range findings {
		if finding.Code == code {
			return true
		}
	}
	return false
}

func TestStoryCoverageDoesNotTrustAStateClaimedOutsideArgsWithoutAMeasuredDifference(t *testing.T) {
	const draft, draftPointers = "1.0.1-draft.1", `"latest":"1.0.0","draft":"1.0.1-draft.1"`
	unmeasured := coverageAt(t, draft, draftPointers, nil)
	if !hasCode(unmeasured.Findings, "catalog.story_coverage_unverified") || hasCode(unmeasured.Findings, "catalog.story_coverage_missing") {
		t.Fatalf("an unmeasured claim on an open draft blocks as unverified, not missing: %s", findingMessages(unmeasured.Findings))
	}
	if !strings.Contains(findingMessages(unmeasured.Findings), "no current component test measured") {
		t.Fatalf("the finding says what is missing: %s", findingMessages(unmeasured.Findings))
	}

	identical := coverageAt(t, draft, draftPointers, map[string]string{"default": "aaaa", "loading": "aaaa"})
	if !strings.Contains(findingMessages(identical.Findings), "drawing the same thing as the anatomy") {
		t.Fatalf("a story measured identical to the anatomy names that: %s", findingMessages(identical.Findings))
	}

	different := coverageAt(t, draft, draftPointers, map[string]string{"default": "aaaa", "loading": "bbbb"})
	if hasCode(different.Findings, "catalog.story_coverage_unverified") || hasCode(different.Findings, "catalog.story_coverage_missing") {
		t.Fatalf("a measured different drawing confirms the claim: %s", findingMessages(different.Findings))
	}

	released := coverageAt(t, "1.0.0", `"latest":"1.0.0"`, nil)
	if len(released.Findings) != 0 || !hasCode(released.InformationalFindings, "catalog.story_coverage_unverified") {
		t.Fatalf("on a released version the unverified claim is routed, not blocking: %+v", released)
	}
}

func TestStoryGrammarBlocksAStoryTheHarnessMeasuredInsidePageChrome(t *testing.T) {
	for name, test := range map[string]struct {
		version, pointers string
		blocking          bool
	}{
		"open draft":       {"1.0.1-draft.1", `"latest":"1.0.0","draft":"1.0.1-draft.1"`, true},
		"released version": {"1.0.0", `"latest":"1.0.0"`, false},
	} {
		root := t.TempDir()
		storyPath := writeStoryVersion(t, root, "Card", test.version, test.pointers, map[string]string{"story.json": storyContractJSON("", `
			{"id":"default","name":"Default","role":"anatomy","args":{},"expect":[{"kind":"role","role":"region"}]},
			{"id":"scene","name":"Scene","role":"boundary","args":{},"expect":[{"kind":"role","role":"region"}]}`)})
		manifest := `{"libraryId":"react-component-library:Card","catalogId":"components.card","assetKind":"component",` + test.pointers + `}`
		if err := os.WriteFile(filepath.Join(filepath.Dir(filepath.Dir(filepath.Dir(storyPath))), "component.json"), []byte(manifest), 0o600); err != nil {
			t.Fatal(err)
		}
		result, err := ValidateStoryGrammar(Scope{Root: root, StoryMeasurements: func(string, string) (map[string]StoryMeasurement, error) {
			return map[string]StoryMeasurement{"scene": {ContextFault: `2 text and 0 box element(s) outside the component, e.g. "Dashboard"`}}, nil
		}})
		if err != nil {
			t.Fatal(err)
		}
		blocked, advised := hasCode(result.Findings, "catalog.story_context_measured"), hasCode(result.InformationalFindings, "catalog.story_context_measured")
		if blocked != test.blocking || advised == test.blocking {
			t.Errorf("%s: blocking=%v informational=%v, want blocking=%v: %+v", name, blocked, advised, test.blocking, result)
		}
	}
}

// One specimen story must not close every option of an axis by listing them in
// `covers`: the specimen file has to name the options it claims to draw.
func TestEnumCoverageDoesNotTrustACoversListTheSpecimenNeverMentions(t *testing.T) {
	source := `type BadgeProps = { tone?: "quiet" | "loud" | "alert" }; export function Badge({ tone }: BadgeProps) { return <p>{tone}</p>; }`
	stories := storyContractJSON("", `
		{"id":"anatomy","name":"Anatomy","role":"anatomy","args":{"tone":"quiet"},"expect":[{"kind":"role","role":"region"}]},
		{"id":"tones","name":"Tones","role":"axis","axis":"tone","args":{},"covers":{"tone":["quiet","loud","alert"]},"composition":{"specimen":{"module":"./story.tsx","export":"Tones"}},"expect":[{"kind":"role","role":"region"}]}`)
	missing := func(specimen string) string {
		root := t.TempDir()
		writeStoryAsset(t, root, "Badge", map[string]string{"story.json": stories, "Badge.tsx": source, "story.tsx": specimen})
		result, err := ValidateStoryCoverage(Scope{Root: root})
		if err != nil {
			t.Fatal(err)
		}
		return findingMessages(result.Findings)
	}
	idle := missing("import { Badge } from \"./Badge\";\nexport function Tones() { return <Badge />; }\n")
	if !strings.Contains(idle, `"loud"`) || !strings.Contains(idle, `"alert"`) {
		t.Fatalf("a specimen that never names the options it covers leaves them unrendered, got: %s", idle)
	}
	drawn := missing("import { Badge } from \"./Badge\";\nconst TONES = [\"quiet\", \"loud\", \"alert\"] as const;\nexport function Tones() { return <>{TONES.map((tone) => <Badge key={tone} tone={tone} />)}</>; }\n")
	if strings.Contains(drawn, "no story renders") {
		t.Fatalf("a specimen that names and maps its options closes the axis, got: %s", drawn)
	}
}

// A specimen that reads the story's own arg draws the option the story sets.
func TestEnumCoverageCreditsAnOptionASpecimenReceivesThroughArgs(t *testing.T) {
	source := `type BadgeProps = { size?: "sm" | "md" }; export function Badge({ size }: BadgeProps) { return <p>{size}</p>; }`
	stories := storyContractJSON("", `
		{"id":"anatomy","name":"Anatomy","role":"anatomy","args":{"size":"md"},"expect":[{"kind":"role","role":"region"}]},
		{"id":"small","name":"Small","role":"axis","axis":"size","args":{"size":"sm"},"covers":{"size":["sm"]},"composition":{"specimen":{"module":"./story.tsx","export":"Sized"}},"expect":[{"kind":"role","role":"region"}]}`)
	root := t.TempDir()
	writeStoryAsset(t, root, "Badge", map[string]string{"story.json": stories, "Badge.tsx": source, "story.tsx": "import { Badge } from \"./Badge\";\nexport function Sized({ args }) { return <Badge size={args.size} />; }\n"})
	result, err := ValidateStoryCoverage(Scope{Root: root})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(findingMessages(result.Findings), "no story renders") {
		t.Fatalf("the specimen reads args.size and the story sets it to sm: %s", findingMessages(result.Findings))
	}
}
