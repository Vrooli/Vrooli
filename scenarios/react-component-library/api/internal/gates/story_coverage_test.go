package gates

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"react-component-library/internal/components"
)

func TestRenderableStoryAssetKindMatchesGateDeclaration(t *testing.T) {
	for _, assetKind := range []string{"primitive", "component", "pattern", "page-template", "navigation"} {
		if !renderableStoryAssetKind(assetKind) {
			t.Errorf("asset kind %q should be included", assetKind)
		}
	}
	for _, assetKind := range []string{"foundation", "runtime-hook", "runtime-service", "resource"} {
		if renderableStoryAssetKind(assetKind) {
			t.Errorf("asset kind %q should be excluded", assetKind)
		}
	}
}

func TestBoundaryAxisFindingsRejectEnumOnlyBoundary(t *testing.T) {
	contract := &components.StoryContract{
		Stories: []components.StoryDefinition{
			{ID: "tone", Role: "axis", Covers: map[string][]json.RawMessage{
				"tone": {json.RawMessage(`"success"`), json.RawMessage(`"error"`)},
			}},
			{ID: "dark", Role: "boundary", Args: json.RawMessage(`{"tone":"error"}`)},
		},
	}
	findings := boundaryAxisFindings("/repo", "/repo/story.json", "feedback.card", contract, []components.StoryField{
		{Path: "tone", Kind: components.StoryFieldEnum},
	})
	if len(findings) != 1 || findings[0].Finding.Code != "catalog.story_boundary_is_axis_value" {
		t.Fatalf("findings = %#v, want one axis-value finding", findings)
	}
}

func TestStoryGrammarAssetScopeUsesCatalogIdentity(t *testing.T) {
	root, err := filepath.Abs("../../../../..")
	if err != nil {
		t.Fatal(err)
	}
	// Older previewable releases also receive raw-node checks. Pin the active
	// release for this identity assertion, independently of retained history.
	raw, err := os.ReadFile(filepath.Join(root, "scenarios", "react-component-library", "library", "primitives", "Badge", "component.json"))
	if err != nil {
		t.Fatal(err)
	}
	var badge releasePointers
	if err := json.Unmarshal(raw, &badge); err != nil || badge.Latest == "" {
		t.Fatalf("missing Badge release pointer: %v", err)
	}
	result, err := ValidateStoryGrammar(Scope{Root: root, Assets: []string{"react-component-library:Badge"}, Version: badge.Latest})
	if err != nil {
		t.Fatal(err)
	}
	if result.Inspected != 1 {
		t.Fatalf("asset-scoped story grammar inspected %d files, want the active Badge version", result.Inspected)
	}
	if len(result.Findings) != 0 {
		t.Fatalf("asset-scoped story grammar findings = %#v", result.Findings)
	}
}

func TestValidateStoryCoverageUsesActiveImplementationAndContract(t *testing.T) {
	root := t.TempDir()
	assetDir := filepath.Join(root, "scenarios", "react-component-library", "library", "components", "Card")
	versionDir := filepath.Join(assetDir, "versions", "1.0.0")
	if err := os.MkdirAll(versionDir, 0o755); err != nil {
		t.Fatal(err)
	}
	manifest := `{"catalogId":"components.card","assetKind":"component","latest":"1.0.0"}`
	if err := os.WriteFile(filepath.Join(assetDir, "component.json"), []byte(manifest), 0o600); err != nil {
		t.Fatal(err)
	}
	source := `type CardProps = { label?: string; disabled?: boolean; tone?: "quiet" | "loud"; }; export function Card(props: CardProps) { return props.label; }`
	if err := os.WriteFile(filepath.Join(versionDir, "Card.tsx"), []byte(source), 0o600); err != nil {
		t.Fatal(err)
	}
	story := `{"schemaVersion":5,"kind":"component","args":{"fields":[]},"environment":{"fixtures":[]},"stories":[{"id":"default","name":"Default","role":"anatomy","args":{}}]}`
	if err := os.WriteFile(filepath.Join(versionDir, "story.json"), []byte(story), 0o600); err != nil {
		t.Fatal(err)
	}

	result, err := ValidateStoryCoverage(Scope{Root: root})
	if err != nil {
		t.Fatal(err)
	}
	if result.Inspected != 1 {
		t.Fatalf("inspected = %d, want the active renderable asset", result.Inspected)
	}
	if len(result.Findings) == 0 {
		t.Fatal("expected missing axis and boundary stories to be reported")
	}
	for _, finding := range result.Findings {
		if finding.Code != "catalog.story_coverage_missing" {
			t.Fatalf("unexpected finding: %+v", finding)
		}
	}
}

func TestValidateStoryCoverageSkipsOutOfScopeAndUnrenderableAssets(t *testing.T) {
	root := t.TempDir()
	for name, assetKind := range map[string]string{"Card": "component", "Token": "resource"} {
		assetDir := filepath.Join(root, "scenarios", "react-component-library", "library", "components", name)
		versionDir := filepath.Join(assetDir, "versions", "1.0.0")
		if err := os.MkdirAll(versionDir, 0o755); err != nil {
			t.Fatal(err)
		}
		manifest := fmt.Sprintf(`{"catalogId":"components.%s","assetKind":%q,"latest":"1.0.0"}`, strings.ToLower(name), assetKind)
		if err := os.WriteFile(filepath.Join(assetDir, "component.json"), []byte(manifest), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	result, err := ValidateStoryCoverage(Scope{Root: root, Assets: []string{"components.unknown"}})
	if err != nil {
		t.Fatal(err)
	}
	if result.Inspected != 0 || len(result.Findings) != 1 || result.Findings[0].Code != "catalog.gate_inspected_nothing" {
		t.Fatalf("out-of-scope assets should report an empty measurement: %+v", result)
	}
}

func TestValidateStoryCoverageAcceptsCompleteCapabilityStories(t *testing.T) {
	root := t.TempDir()
	assetDir := filepath.Join(root, "scenarios", "react-component-library", "library", "components", "Badge")
	versionDir := filepath.Join(assetDir, "versions", "1.0.0")
	if err := os.MkdirAll(versionDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(assetDir, "component.json"), []byte(`{"catalogId":"components.badge","assetKind":"component","latest":"1.0.0"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	source := `type BadgeProps = { label?: string; disabled?: boolean; tone?: "quiet" | "loud"; }; export function Badge(props: BadgeProps) { return props.label; }`
	if err := os.WriteFile(filepath.Join(versionDir, "Badge.tsx"), []byte(source), 0o600); err != nil {
		t.Fatal(err)
	}
	story := `{"schemaVersion":5,"kind":"component","args":{"fields":[]},"environment":{"fixtures":[]},"stories":[{"id":"anatomy","name":"Anatomy","role":"anatomy","args":{"label":"Badge","tone":"quiet"}},{"id":"tone","name":"Tone","role":"axis","axis":"tone","args":{"tone":"loud"},"covers":{"tone":["loud"]}},{"id":"empty","name":"Empty","role":"boundary","args":{"label":""}},{"id":"overflow","name":"Overflow","role":"boundary","args":{"label":"A very long label that overflows the container because it keeps going well past any reasonable width"}},{"id":"disabled","name":"Disabled","role":"boundary","args":{"disabled":true}}]}`
	if err := os.WriteFile(filepath.Join(versionDir, "story.json"), []byte(story), 0o600); err != nil {
		t.Fatal(err)
	}

	result, err := ValidateStoryCoverage(Scope{Root: root})
	if err != nil {
		t.Fatal(err)
	}
	if result.Inspected != 1 || len(result.Findings) != 0 {
		t.Fatalf("complete story capability coverage should pass: %+v", result)
	}
}

func TestValidateStoryCoverageSkipsMissingAndMalformedContracts(t *testing.T) {
	root := t.TempDir()
	for name, story := range map[string]string{"Missing": "", "Malformed": "{"} {
		assetDir := filepath.Join(root, "scenarios", "react-component-library", "library", "components", name)
		versionDir := filepath.Join(assetDir, "versions", "1.0.0")
		if err := os.MkdirAll(versionDir, 0o755); err != nil {
			t.Fatal(err)
		}
		manifest := fmt.Sprintf(`{"catalogId":"components.%s","assetKind":"component","latest":"1.0.0"}`, strings.ToLower(name))
		if err := os.WriteFile(filepath.Join(assetDir, "component.json"), []byte(manifest), 0o600); err != nil {
			t.Fatal(err)
		}
		if story != "" {
			if err := os.WriteFile(filepath.Join(versionDir, "story.json"), []byte(story), 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}

	result, err := ValidateStoryCoverage(Scope{Root: root})
	if err != nil {
		t.Fatal(err)
	}
	if result.Inspected != 1 || len(result.Findings) != 0 {
		t.Fatalf("a missing contract is not measured and a malformed one is read but left to story-grammar, never reported as a runner fault: %+v", result)
	}
}

func TestBoundaryAxisFindingsAllowAnEnumOnlyStoryThatNamesAState(t *testing.T) {
	contract := &components.StoryContract{
		Stories: []components.StoryDefinition{
			{ID: "status", Role: "axis", Covers: map[string][]json.RawMessage{"status": {json.RawMessage(`"loading"`)}}},
			{ID: "loading", Role: "boundary", Args: json.RawMessage(`{"status":"loading"}`)},
			{ID: "offline", Role: "boundary", States: []string{"error"}, Args: json.RawMessage(`{"status":"offline"}`)},
		},
	}
	findings := boundaryAxisFindings("/repo", "/repo/story.json", "feedback.panel", contract, []components.StoryField{{Path: "status", Kind: components.StoryFieldEnum}})
	if len(findings) != 0 {
		t.Fatalf("a boundary that names the state it renders is a condition, not an axis value: %#v", findings)
	}
}

// An axis story that exists but leaves an option undrawn is still a gap: the
// gate and the draft-publish preflight share one enum rule (components.StoryCoverageGaps).
func TestValidateStoryCoverageNamesTheUnrenderedEnumOption(t *testing.T) {
	root := t.TempDir()
	source := `type BadgeProps = { label?: string; tone?: "quiet" | "loud" | "alert"; }; export function Badge(props: BadgeProps) { return props.label; }`
	stories := storyContractJSON("", `
		{"id":"anatomy","name":"Anatomy","role":"anatomy","args":{"label":"Badge","tone":"quiet"}},
		{"id":"tone","name":"Tone","role":"axis","axis":"tone","args":{"tone":"loud"},"covers":{"tone":["loud"]}}`)
	writeStoryAsset(t, root, "Badge", map[string]string{"story.json": stories, "Badge.tsx": source})

	result, err := ValidateStoryCoverage(Scope{Root: root})
	if err != nil {
		t.Fatal(err)
	}
	var named bool
	for _, finding := range result.Findings {
		named = named || (finding.Code == "catalog.story_coverage_missing" && strings.Contains(finding.Message, `"alert"`) && !strings.Contains(finding.Message, `"loud"`))
	}
	if !named {
		t.Fatalf("want a coverage finding naming only the unrendered option alert, got %s", findingMessages(result.Findings))
	}
}

// A story that spells out the component's code default renders what the anatomy
// renders, so it can neither be a distinct axis frame nor a state of its own.
func TestStoryGatesTreatAnExplicitCodeDefaultAsTheSameRenderAsOmittingIt(t *testing.T) {
	root := t.TempDir()
	source := `type PanelProps = { label?: string; tone?: "quiet" | "loud" }; export function Panel({ label, tone = "quiet" }: PanelProps) { return <p data-tone={tone}>{label}</p>; }`
	stories := storyContractJSON("", `
		{"id":"anatomy","name":"Anatomy","role":"anatomy","args":{"label":"Panel"},"expect":[{"kind":"text","value":"Panel"}]},
		{"id":"tone","name":"Tone","role":"axis","axis":"tone","args":{"label":"Panel","tone":"quiet"},"covers":{"tone":["quiet"]},"expect":[{"kind":"text","value":"Panel"}]}`)
	writeStoryAsset(t, root, "Panel", map[string]string{"story.json": stories, "Panel.tsx": source})

	distinct, err := ValidateStoryDistinctness(Scope{Root: root})
	if err != nil {
		t.Fatal(err)
	}
	if len(distinct.Findings) != 1 || distinct.Findings[0].Code != "catalog.story_sibling_duplicate" {
		t.Fatalf("distinctness = %s, want the explicit-default axis story reported as a duplicate of the anatomy", findingMessages(distinct.Findings))
	}
	coverage, err := ValidateStoryCoverage(Scope{Root: root})
	if err != nil {
		t.Fatal(err)
	}
	var axisMissing, loudNamed bool
	for _, finding := range coverage.Findings {
		axisMissing = axisMissing || strings.Contains(finding.Message, `axis story covers prop "tone"`)
		loudNamed = loudNamed || strings.Contains(finding.Message, `"loud"`)
	}
	if !axisMissing || !loudNamed {
		t.Fatalf("coverage = %s, want tone uncovered and the loud option named", findingMessages(coverage.Findings))
	}
}
