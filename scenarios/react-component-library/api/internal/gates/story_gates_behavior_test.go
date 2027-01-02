package gates

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// writeStoryAsset lays out one renderable asset whose latest version holds the
// given files, and returns the story.json path.
func writeStoryAsset(t *testing.T, root, name string, files map[string]string) string {
	t.Helper()
	return writeStoryVersion(t, root, name, "1.0.0", `"latest":"1.0.0"`, files)
}

// writeStoryVersion writes one version of an asset whose manifest carries the
// given release pointers (a JSON fragment such as `"latest":"2.0.0","draft":"2.1.0-draft.1"`).
func writeStoryVersion(t *testing.T, root, name, version, pointers string, files map[string]string) string {
	t.Helper()
	assetDir := filepath.Join(root, "scenarios", "react-component-library", "library", "components", name)
	versionDir := filepath.Join(assetDir, "versions", version)
	if err := os.MkdirAll(versionDir, 0o755); err != nil {
		t.Fatal(err)
	}
	manifest := fmt.Sprintf(`{"catalogId":"components.%s","assetKind":"component",%s}`, strings.ToLower(name), pointers)
	if err := os.WriteFile(filepath.Join(assetDir, "component.json"), []byte(manifest), 0o600); err != nil {
		t.Fatal(err)
	}
	for file, content := range files {
		if err := os.WriteFile(filepath.Join(versionDir, file), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return filepath.Join(versionDir, "story.json")
}

func storyContractJSON(header, stories string) string {
	return fmt.Sprintf(`{"schemaVersion":5,"kind":"component","args":{"fields":[]},"environment":{"fixtures":[]}%s,"stories":[%s]}`, header, stories)
}

func findingMessages(findings []Finding) string {
	messages := make([]string, 0, len(findings))
	for _, finding := range findings {
		messages = append(messages, finding.Message)
	}
	return strings.Join(messages, "\n")
}

func TestStoryDistinctnessFingerprintsTheRenderNotTheAssertion(t *testing.T) {
	root := t.TempDir()
	writeStoryAsset(t, root, "Badge", map[string]string{"story.json": storyContractJSON("", `
		{"id":"default","name":"Default","role":"anatomy","args":{"label":"Hi"},"expect":[{"kind":"text","value":"Hi"}]},
		{"id":"loading","name":"Loading","role":"boundary","states":["loading"],"args":{"label":"Hi"},"expect":[{"kind":"role","role":"status"}]}`)})

	result, err := ValidateStoryDistinctness(Scope{Root: root})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Findings) != 1 {
		t.Fatalf("findings = %+v, want the renamed duplicate reported once", result.Findings)
	}
	message := result.Findings[0].Message
	if !strings.Contains(message, `"loading"`) || !strings.Contains(message, `"default"`) {
		t.Fatalf("message %q must name the duplicate and its survivor", message)
	}
	remediation := result.Findings[0].Remediation
	if !strings.Contains(remediation, "Delete") || !strings.Contains(remediation, "notApplicable") || strings.Contains(remediation, "Merge") {
		t.Fatalf("remediation %q must offer deleting the duplicate or waiving the state, never merging states", remediation)
	}
}

func TestStoryDistinctnessAcceptsSharedSpecimenWithDifferentArgs(t *testing.T) {
	root := t.TempDir()
	specimen := `"composition":{"specimen":{"module":"./story.tsx","export":"Shared"}}`
	writeStoryAsset(t, root, "Badge", map[string]string{"story.json": storyContractJSON("", fmt.Sprintf(`
		{"id":"one","name":"One","role":"anatomy",%[1]s,"args":{"label":"a"}},
		{"id":"two","name":"Two","role":"boundary",%[1]s,"args":{"label":"b"}},
		{"id":"three","name":"Three","role":"boundary",%[1]s,"args":{"label":"c"}}`, specimen))})

	result, err := ValidateStoryDistinctness(Scope{Root: root})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Findings) != 0 {
		t.Fatalf("stories with different args render differently: %+v", result.Findings)
	}
}

func TestStoryDistinctnessResolvesDefaultsBeforeComparing(t *testing.T) {
	root := t.TempDir()
	header := `,"args":{"fields":[{"path":"tone","kind":"enum","options":["quiet","loud"],"default":"quiet"}]}`
	contract := strings.Replace(storyContractJSON("", `
		{"id":"default","name":"Default","role":"anatomy","args":{}},
		{"id":"quiet","name":"Quiet","role":"axis","axis":"tone","args":{"tone":"quiet"}}`), `"args":{"fields":[]}`, header[1:], 1)
	writeStoryAsset(t, root, "Badge", map[string]string{"story.json": contract})

	result, err := ValidateStoryDistinctness(Scope{Root: root})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Findings) != 1 || !strings.Contains(result.Findings[0].Message, `"quiet"`) {
		t.Fatalf("an explicit default value renders what omitting it renders: %+v", result.Findings)
	}
}

func TestStoryCoverageDoesNotCountARenderDuplicate(t *testing.T) {
	root := t.TempDir()
	source := `type BadgeProps = { label?: string; }; export function Badge(props: BadgeProps) { return props.label; }`
	writeStoryAsset(t, root, "Badge", map[string]string{
		"Badge.tsx": source,
		"story.json": storyContractJSON("", `
			{"id":"default","name":"Default","role":"anatomy","args":{"label":"Hi"}},
			{"id":"empty","name":"Empty","role":"boundary","args":{"label":"Hi"}},
			{"id":"overflow","name":"Overflow","role":"boundary","args":{"label":"A very long label that keeps going well past the width of any reasonable container so that it must wrap or truncate"}}`),
	})

	result, err := ValidateStoryCoverage(Scope{Root: root})
	if err != nil {
		t.Fatal(err)
	}
	messages := findingMessages(result.Findings)
	if len(result.Findings) != 1 || !strings.Contains(messages, `"empty"`) {
		t.Fatalf("findings = %q, want only the empty state missing", messages)
	}
	for _, want := range []string{`prop "label"`, `story "empty" names it but renders exactly what story "default" renders`} {
		if !strings.Contains(messages, want) {
			t.Errorf("finding %q must mention %q", messages, want)
		}
	}
}

func TestStoryCoverageHonoursExplicitWaivers(t *testing.T) {
	root := t.TempDir()
	source := `type PanelProps = { error?: string; }; export function Panel(props: PanelProps) { return null; }`
	waiver := `,"notApplicable":{"error":"The panel cannot fail, so its error prop is never set by the panel itself."}`
	writeStoryAsset(t, root, "Panel", map[string]string{
		"Panel.tsx":  source,
		"story.json": storyContractJSON(waiver, `{"id":"default","name":"Default","role":"anatomy","args":{}}`),
	})
	waived, err := ValidateStoryCoverage(Scope{Root: root})
	if err != nil {
		t.Fatal(err)
	}
	if len(waived.Findings) != 0 {
		t.Fatalf("a waived state must not be required: %+v", waived.Findings)
	}

	writeStoryAsset(t, root, "Panel", map[string]string{"story.json": storyContractJSON("", `{"id":"default","name":"Default","role":"anatomy","args":{}}`)})
	unwaived, err := ValidateStoryCoverage(Scope{Root: root})
	if err != nil {
		t.Fatal(err)
	}
	if len(unwaived.Findings) != 1 || !strings.Contains(unwaived.Findings[0].Remediation, "notApplicable") {
		t.Fatalf("findings = %+v, want one loading finding that offers the waiver", unwaived.Findings)
	}
}

func TestStoryGrammarSurfacesDeprecationsAndContextWrappersAsInformational(t *testing.T) {
	root := t.TempDir()
	writeStoryGateAsset(t, root)
	tsx := `import { Card } from "./Card";
function Showcase({ children }: { children: React.ReactNode }) { return <section><h2>Title</h2>{children}</section>; }
export const Default = () => (<Showcase><Card /></Showcase>);
export const Bare = () => <Card />;
`
	writeStoryAsset(t, root, "Card", map[string]string{
		"story.tsx": tsx,
		"story.json": storyContractJSON("", `
			{"id":"default","name":"Default","role":"anatomy","mode":"live","evidence":{"reviewSet":"core"},"composition":{"specimen":{"module":"./story.tsx","export":"Default"}},"expect":[{"kind":"role","role":"region"}]},
			{"id":"bare","name":"Bare","role":"boundary","mode":"live","composition":{"specimen":{"module":"./story.tsx","export":"Bare"}},"expect":[{"kind":"role","role":"button"}]}`),
	})

	result, err := ValidateStoryGrammar(Scope{Root: root})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Findings) != 0 {
		t.Fatalf("deprecations and wrappers must not block: %+v", result.Findings)
	}
	codes := map[string][]string{}
	for _, finding := range result.InformationalFindings {
		codes[finding.Code] = append(codes[finding.Code], finding.Message)
	}
	if got := len(codes["catalog.story_deprecated_field"]); got != 2 {
		t.Errorf("deprecated-field findings = %v, want one for mode and one for evidence", codes["catalog.story_deprecated_field"])
	}
	wrapped := codes["catalog.story_context_wrapper"]
	if len(wrapped) != 1 || !strings.Contains(wrapped[0], `story "default"`) || !strings.Contains(wrapped[0], "<Showcase>") {
		t.Errorf("context-wrapper findings = %v, want only the Showcase-wrapped default story", wrapped)
	}
}

func TestStoryDistinctnessReportsArgsThatCannotResolve(t *testing.T) {
	root := t.TempDir()
	contract := strings.Replace(storyContractJSON("", `
		{"id":"default","name":"Default","role":"anatomy","args":{"theme":"plain"}},
		{"id":"other","name":"Other","role":"boundary","args":{}}`), `"args":{"fields":[]}`, `"args":{"fields":[{"path":"theme.accent","kind":"text","default":"blue"}]}`, 1)
	writeStoryAsset(t, root, "Badge", map[string]string{"story.json": contract})

	result, err := ValidateStoryDistinctness(Scope{Root: root})
	if err != nil {
		t.Fatalf("an unresolvable contract is an authoring finding, not a runner error: %v", err)
	}
	if len(result.Findings) != 1 || result.Findings[0].Code != "catalog.story_args_unresolvable" {
		t.Fatalf("findings = %+v, want one unresolvable-args finding", result.Findings)
	}
}

func TestStoryGatesCheckOnlyTheVersionsThatCanStillChange(t *testing.T) {
	root := t.TempDir()
	pointers := `"latest":"2.0.0","draft":"2.1.0-draft.1"`
	duplicate := storyContractJSON("", `
		{"id":"default","name":"Default","role":"anatomy","args":{"label":"x"}},
		{"id":"empty","name":"Empty","role":"boundary","args":{"label":"x"}}`)
	distinct := storyContractJSON("", `
		{"id":"default","name":"Default","role":"anatomy","args":{"label":"x"}},
		{"id":"empty","name":"Empty","role":"boundary","args":{"label":""}}`)
	writeStoryVersion(t, root, "Badge", "1.0.0", pointers, map[string]string{"story.json": duplicate})
	writeStoryVersion(t, root, "Badge", "2.0.0", pointers, map[string]string{"story.json": distinct})
	writeStoryVersion(t, root, "Badge", "2.1.0-draft.1", pointers, map[string]string{"story.json": duplicate})

	result, err := ValidateStoryDistinctness(Scope{Root: root})
	if err != nil {
		t.Fatal(err)
	}
	if result.Inspected != 2 {
		t.Fatalf("inspected = %d, want the latest release and the draft", result.Inspected)
	}
	if len(result.Findings) != 1 || !strings.Contains(result.Findings[0].Message, "2.1.0-draft.1") || !strings.Contains(result.Findings[0].File, "2.1.0-draft.1") {
		t.Fatalf("findings = %+v, want one finding on the draft that names its version", result.Findings)
	}
}

func TestStoryDistinctnessTreatsPureWaitsAsNoDifference(t *testing.T) {
	root := t.TempDir()
	writeStoryAsset(t, root, "Badge", map[string]string{"story.json": storyContractJSON("", `
		{"id":"default","name":"Default","role":"anatomy","args":{"label":"x"}},
		{"id":"loading","name":"Loading","role":"boundary","args":{"label":"x"},"interactions":[{"kind":"settle"}],"expect":[{"kind":"role","role":"status"}]}`)})
	result, err := ValidateStoryDistinctness(Scope{Root: root})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Findings) != 1 {
		t.Fatalf("a story that only settles renders what the default renders: %+v", result.Findings)
	}
}

func TestStoryCoverageReportsUnresolvableArgsInsteadOfSkipping(t *testing.T) {
	root := t.TempDir()
	contract := strings.Replace(storyContractJSON("", `
		{"id":"default","name":"Default","role":"anatomy","args":{"theme":"plain"}}`), `"args":{"fields":[]}`, `"args":{"fields":[{"path":"theme.accent","kind":"text","default":"blue"}]}`, 1)
	writeStoryAsset(t, root, "Badge", map[string]string{
		"Badge.tsx":  `type BadgeProps = { label?: string; }; export function Badge(props: BadgeProps) { return <b>{props.label}</b>; }`,
		"story.json": contract,
	})
	result, err := ValidateStoryCoverage(Scope{Root: root})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Findings) != 1 || result.Findings[0].Code != "catalog.story_args_unresolvable" {
		t.Fatalf("findings = %+v, want the unresolvable-args finding rather than a silent skip", result.Findings)
	}
}

func TestStoryCoverageFlagsStaleAndContradictedWaivers(t *testing.T) {
	root := t.TempDir()
	waivers := `,"notApplicable":{"loading":"The badge renders synchronously and never waits.","error":"The badge cannot fail to render anything."}`
	writeStoryAsset(t, root, "Badge", map[string]string{
		"Badge.tsx": `type BadgeProps = { errorMessage?: string; }; export function Badge(props: BadgeProps) { return <b>{props.errorMessage}</b>; }`,
		"story.json": storyContractJSON(waivers, `
			{"id":"default","name":"Default","role":"anatomy","args":{}},
			{"id":"error","name":"Error","role":"boundary","args":{"errorMessage":"nope"}}`),
	})
	result, err := ValidateStoryCoverage(Scope{Root: root})
	if err != nil {
		t.Fatal(err)
	}
	codes := map[string]string{}
	for _, finding := range result.InformationalFindings {
		codes[finding.Code] = finding.Message
	}
	if !strings.Contains(codes["catalog.story_waiver_stale"], `"loading"`) {
		t.Errorf("a waiver for a state no prop requires must be flagged stale: %v", codes)
	}
	if !strings.Contains(codes["catalog.story_waiver_contradicted"], `story "error"`) {
		t.Errorf("a waiver that a story names must be flagged: %v", codes)
	}
}

func TestStoryGrammarSkipsContextWrapperForDeclaredHostsAndForwardingHelpers(t *testing.T) {
	root := t.TempDir()
	tsx := `import { Item } from "./Item";
function Showcase({ children }: { children: React.ReactNode }) { return <section><h2>Title</h2>{children}</section>; }
function Specimen({ args }: { args: object }) { return <Item {...args} />; }
export const Hosted = () => (<Showcase><ul><Item /></ul></Showcase>);
export const Forwarded = () => <Specimen args={{}} />;
`
	writeStoryAsset(t, root, "Item", map[string]string{
		"story.tsx": tsx,
		"story.json": storyContractJSON("", `
			{"id":"hosted","name":"Hosted","role":"anatomy","host":{"element":"ul","reason":"A list item is only valid inside a list element."},"composition":{"specimen":{"module":"./story.tsx","export":"Hosted"}},"expect":[{"kind":"role","role":"listitem"}]},
			{"id":"forwarded","name":"Forwarded","role":"boundary","composition":{"specimen":{"module":"./story.tsx","export":"Forwarded"}},"expect":[{"kind":"role","role":"listitem"}]}`),
	})
	result, err := ValidateStoryGrammar(Scope{Root: root})
	if err != nil {
		t.Fatal(err)
	}
	for _, finding := range result.InformationalFindings {
		if finding.Code == "catalog.story_context_wrapper" {
			t.Fatalf("unexpected context-wrapper finding: %s", finding.Message)
		}
	}
}

func TestStoryGrammarAuthoringRulesSkipImmutableReleases(t *testing.T) {
	root := t.TempDir()
	writeStoryGateAsset(t, root)
	pointers := `"latest":"2.0.0"`
	unexpecting := storyContractJSON("", `{"id":"loose","name":"Loose","role":"boundary","args":{}}`)
	writeStoryVersion(t, root, "Card", "1.0.0", pointers, map[string]string{"story.json": unexpecting})
	writeStoryVersion(t, root, "Card", "2.0.0", pointers, map[string]string{"story.json": unexpecting})

	result, err := ValidateStoryGrammar(Scope{Root: root})
	if err != nil {
		t.Fatal(err)
	}
	if result.Inspected != 2 {
		t.Fatalf("inspected = %d, want both versions read", result.Inspected)
	}
	if len(result.Findings) != 1 || !strings.Contains(result.Findings[0].File, "2.0.0") || result.Findings[0].Code != "catalog.story_tautological_expectation" {
		t.Fatalf("findings = %+v, want the missing expectation reported on the latest release only", result.Findings)
	}
}

// A one-asset check pins the version it was asked about; the immutable release
// beside a draft under migration must not reach that verdict.
func TestStoryGatesHonourTheRequestedVersion(t *testing.T) {
	root := t.TempDir()
	writeStoryGateAsset(t, root)
	pointers := `"latest":"1.0.0","draft":"1.0.1-draft.1"`
	source := `type CardProps = { label?: string; }; export function Card(props: CardProps) { return props.label; }`
	broken := storyContractJSON("", `
		{"id":"loose","name":"Loose","role":"boundary","args":{"label":"Hi"},"expect":[{"kind":"text","value":"Hi"}]},
		{"id":"bare","name":"Bare","role":"boundary","args":{"label":"Hi"}},
		{"id":"empty","name":"Empty","role":"boundary","args":{"label":"Hi"},"expect":[{"kind":"text","value":"Hi"}]}`)
	for _, version := range []string{"1.0.0", "1.0.1-draft.1"} {
		writeStoryVersion(t, root, "Card", version, pointers, map[string]string{"story.json": broken, "Card.tsx": source})
	}
	gates := map[string]func(Scope) (Result, error){
		"story-coverage": ValidateStoryCoverage, "story-distinctness": ValidateStoryDistinctness, "story-grammar": ValidateStoryGrammar,
	}
	for name, run := range gates {
		for _, tc := range []struct{ pin, want, other string }{
			{"1.0.1-draft.1", "1.0.1-draft.1", "/1.0.0/"},
			{"1.0.0", "/1.0.0/", "1.0.1-draft.1"},
		} {
			result, err := run(Scope{Root: root, Version: tc.pin})
			if err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			if len(result.Findings) == 0 {
				t.Fatalf("%s pinned to %s: no findings, want the broken contract reported", name, tc.pin)
			}
			for _, finding := range result.Findings {
				if !strings.Contains(finding.File+finding.Message, tc.want) || strings.Contains(finding.File, tc.other) {
					t.Errorf("%s pinned to %s reported %s (%s)", name, tc.pin, finding.File, finding.Message)
				}
			}
		}
		unpinned, err := run(Scope{Root: root})
		if err != nil {
			t.Fatal(err)
		}
		if files := map[string]bool{}; len(unpinned.Findings) > 0 {
			for _, finding := range unpinned.Findings {
				files[finding.File] = true
			}
			if len(files) != 2 {
				t.Errorf("%s unpinned must report both authored versions, got %v", name, files)
			}
		}
	}
}

// A one-asset check skips corpus-read gates, so a story gate that only
// reads the corpus would never reach it. All three judge one asset at a time.
func TestStoryGatesAreDeclaredAssetScoped(t *testing.T) {
	for _, id := range []string{"story-coverage", "story-distinctness", "story-grammar", "story-args-fields"} {
		definition, ok := Lookup(id)
		if !ok {
			t.Fatalf("%s is not registered", id)
		}
		if definition.Reads != ReadsAsset {
			t.Errorf("%s reads %v, want ReadsAsset so a one-asset check runs it", id, definition.Reads)
		}
	}
}

func TestStoryDistinctnessHonoursTheAssetScope(t *testing.T) {
	root := t.TempDir()
	duplicate := storyContractJSON("", `
		{"id":"default","name":"Default","role":"anatomy","args":{"label":"x"}},
		{"id":"empty","name":"Empty","role":"boundary","args":{"label":"x"}}`)
	for _, name := range []string{"Badge", "Card"} {
		writeStoryVersion(t, root, name, "1.0.0", `"latest":"1.0.0"`, map[string]string{"story.json": duplicate})
	}
	result, err := ValidateStoryDistinctness(Scope{Root: root, Assets: []string{"components.card"}})
	if err != nil {
		t.Fatal(err)
	}
	if result.Inspected != 1 || len(result.Findings) != 1 || !strings.Contains(result.Findings[0].File, "/Card/") {
		t.Fatalf("scoped distinctness inspected %d, findings %+v; want only Card", result.Inspected, result.Findings)
	}
}

func TestStoryGrammarVerifiesDeclaredHosts(t *testing.T) {
	const reason = `"reason":"The component cannot render without this semantic element."`
	tsx := `import { Item } from "./Item";
import { ThemeProvider } from "./theme";
export const InList = () => <ul><Item /></ul>;
export const Bare = () => <Item />;
export const Nested = () => <Wrapper />;
function Wrapper() { return <table><tbody><Row /></tbody></table>; }
export const Providing = () => <ThemeProvider><Item /></ThemeProvider>;
`
	story := func(id, element, export string) string {
		return fmt.Sprintf(`{"id":%q,"name":%q,"role":"boundary","host":{"element":%q,%s},"composition":{"specimen":{"module":"./story.tsx","export":%q}},"expect":[{"kind":"role","role":"listitem"}]}`, id, id, element, reason, export)
	}
	stories := strings.Join([]string{
		`{"id":"anatomy","name":"Anatomy","role":"anatomy","expect":[{"kind":"role","role":"listitem"}]}`,
		story("honest-ul", "ul", "InList"),
		story("honest-table-through-helper", "table", "Nested"),
		story("honest-provider", "provider", "Providing"),
		story("div-is-not-a-host", "div", "InList"),
		story("button-is-not-a-host", "button", "Bare"),
		story("claims-ul-renders-none", "ul", "Bare"),
		story("claims-provider-renders-none", "provider", "InList"),
	}, ",")
	story2 := `{"id":"no-specimen","name":"No specimen","role":"boundary","host":{"element":"ul",` + reason + `},"expect":[{"kind":"role","role":"listitem"}]}`
	root := t.TempDir()
	files := map[string]string{"story.tsx": tsx, "story.json": storyContractJSON("", stories+","+story2)}
	writeStoryVersion(t, root, "Item", "1.0.1-draft.1", `"latest":"1.0.0","draft":"1.0.1-draft.1"`, files)
	result, err := ValidateStoryGrammar(Scope{Root: root})
	if err != nil {
		t.Fatal(err)
	}
	var invalid []string
	for _, finding := range result.Findings {
		if finding.Code == "catalog.story_host_invalid" {
			invalid = append(invalid, finding.Message)
		}
	}
	joined := strings.Join(invalid, "\n")
	for _, id := range []string{"div-is-not-a-host", "button-is-not-a-host", "claims-ul-renders-none", "claims-provider-renders-none", "no-specimen"} {
		if !strings.Contains(joined, fmt.Sprintf("story %q declares host", id)) {
			t.Errorf("story %s should have an invalid-host finding; got:\n%s", id, joined)
		}
	}
	for _, id := range []string{"honest-ul", "honest-table-through-helper", "honest-provider"} {
		if strings.Contains(joined, fmt.Sprintf("story %q declares host", id)) {
			t.Errorf("story %s declares a verified host and must pass; got:\n%s", id, joined)
		}
	}
	if len(invalid) != 5 {
		t.Errorf("want exactly 5 invalid-host findings, got %d:\n%s", len(invalid), joined)
	}
}

func TestStoryDistinctnessIgnoresTheHostDeclaration(t *testing.T) {
	root := t.TempDir()
	tsx := `export const One = () => <ul><li /></ul>;`
	writeStoryAsset(t, root, "Item", map[string]string{"story.tsx": tsx, "story.json": storyContractJSON("", `
		{"id":"plain","name":"Plain","role":"anatomy","composition":{"specimen":{"module":"./story.tsx","export":"One"}},"expect":[{"kind":"role","role":"listitem"}]},
		{"id":"claims-host","name":"Claims host","role":"boundary","host":{"element":"ul","reason":"The component cannot render without this semantic element."},"composition":{"specimen":{"module":"./story.tsx","export":"One"}},"expect":[{"kind":"role","role":"listitem"}]}`)})
	result, err := ValidateStoryDistinctness(Scope{Root: root})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Findings) != 1 || !strings.Contains(result.Findings[0].Message, `renders exactly what story "plain" renders`) {
		t.Fatalf("a declared host must not make a duplicate render look different: %+v", result.Findings)
	}
}

func TestStoryDistinctnessSeesThroughRenamedSpecimenExports(t *testing.T) {
	root := t.TempDir()
	tsx := `import { Item } from "./Item";
// the shared body
export const Default = () => <Item label="a" />;
export const Empty = Default;
export const Copy = () => (
  <Item label="a" />
);
export const Other = () => <Item label="b" />;
function Frame() { return <Item label="a" />; }
export const ViaHelper = () => <Frame />;
`
	story := func(id, role, export string) string {
		return fmt.Sprintf(`{"id":%q,"name":%q,"role":%q,"composition":{"specimen":{"module":"./story.tsx","export":%q}},"expect":[{"kind":"role","role":"listitem"}]}`, id, id, role, export)
	}
	writeStoryAsset(t, root, "Item", map[string]string{"story.tsx": tsx, "story.json": storyContractJSON("", strings.Join([]string{
		story("default", "anatomy", "Default"),
		story("alias", "boundary", "Empty"),
		story("retyped", "boundary", "Copy"),
		story("different", "boundary", "Other"),
		story("helper", "boundary", "ViaHelper"),
	}, ","))})
	result, err := ValidateStoryDistinctness(Scope{Root: root})
	if err != nil {
		t.Fatal(err)
	}
	messages := findingMessages(result.Findings)
	for _, id := range []string{"alias", "retyped"} {
		if !strings.Contains(messages, fmt.Sprintf("story %q renders exactly what story \"default\" renders", id)) {
			t.Errorf("story %s is the default specimen under another name and must be reported:\n%s", id, messages)
		}
	}
	for _, id := range []string{"different", "helper"} {
		if strings.Contains(messages, fmt.Sprintf("story %q renders", id)) {
			t.Errorf("story %s has its own body and must not be reported:\n%s", id, messages)
		}
	}
}

func TestStoryGrammarStagesNewFixtureRulesInformationalOnLatestAndBlockingOnDrafts(t *testing.T) {
	tsx := `export const Bare = () => <div ref={(node) => { node?.setAttribute("data-ok", String(getComputedStyle(node).display === "block")); }} />;`
	contract := storyContractJSON("", `{"id":"probe","name":"Probe","role":"anatomy","host":{"element":"div","reason":"The component cannot render without this wrapper."},"composition":{"specimen":{"module":"./story.tsx","export":"Bare"}},"expect":[{"kind":"role","role":"button"}]}`)
	codes := func(findings []Finding) string {
		var out []string
		for _, finding := range findings {
			out = append(out, finding.Code)
		}
		return strings.Join(out, ",")
	}
	for _, test := range []struct {
		name, version, pointers string
		blocking                bool
	}{
		{"latest", "1.0.0", `"latest":"1.0.0"`, false},
		{"draft", "1.0.1-draft.1", `"latest":"1.0.0","draft":"1.0.1-draft.1"`, true},
	} {
		root := t.TempDir()
		writeStoryVersion(t, root, "Probe", test.version, test.pointers, map[string]string{"story.tsx": tsx, "story.json": contract})
		result, err := ValidateStoryGrammar(Scope{Root: root, Version: test.version})
		if err != nil {
			t.Fatal(err)
		}
		blocking, informational := codes(result.Findings), codes(result.InformationalFindings)
		for _, code := range []string{"catalog.story_host_invalid", "catalog.story_self_measuring"} {
			if strings.Contains(blocking, code) != test.blocking || strings.Contains(informational, code) == test.blocking {
				t.Errorf("%s: %s must be %s; blocking=[%s] informational=[%s]", test.name, code, map[bool]string{true: "blocking", false: "informational"}[test.blocking], blocking, informational)
			}
		}
	}
}

func TestStoryGrammarFlagsSpecimensThatMeasureThemselves(t *testing.T) {
	root := t.TempDir()
	tsx := `import { Item } from "./Item";
export const Plain = () => <Item />;
export const Probing = () => <Probe />;
function Probe() { useEffect(() => { document.body.dataset.verdict = String(getBoundingClientRect().width > 0); }, []); return <Item />; }
export const Stateful = () => { const [open, setOpen] = useState(false); useEffect(() => setOpen(true), []); return <Item open={open} />; };
`
	story := func(id, role, export string) string {
		return fmt.Sprintf(`{"id":%q,"name":%q,"role":%q,"composition":{"specimen":{"module":"./story.tsx","export":%q}},"expect":[{"kind":"role","role":"button"}]}`, id, id, role, export)
	}
	writeStoryVersion(t, root, "Item", "1.0.1-draft.1", `"latest":"1.0.0","draft":"1.0.1-draft.1"`, map[string]string{"story.tsx": tsx, "story.json": storyContractJSON("", strings.Join([]string{
		story("plain", "anatomy", "Plain"), story("probing", "boundary", "Probing"), story("probing-again", "boundary", "Probing"), story("stateful", "boundary", "Stateful"),
	}, ","))})
	result, err := ValidateStoryGrammar(Scope{Root: root})
	if err != nil {
		t.Fatal(err)
	}
	var measured []string
	for _, finding := range result.Findings {
		if finding.Code == "catalog.story_self_measuring" {
			measured = append(measured, finding.Message)
		}
	}
	if len(measured) != 1 || !strings.Contains(measured[0], `"Probing"`) || !strings.Contains(measured[0], ".dataset") || !strings.Contains(measured[0], "getBoundingClientRect") {
		t.Fatalf("want one finding for Probing naming its probes (useEffect state alone is legitimate); got %v", measured)
	}
}
