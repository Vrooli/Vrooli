package components

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCompatibleTypeArgumentsHonorsExpectedTypeVariables(t *testing.T) {
	if !CompatibleTypeArguments([]string{"TRecord", "Route"}, []string{"Model", "Route"}) {
		t.Fatal("a T-prefixed expected argument should accept a concrete fixture type")
	}
	if CompatibleTypeArguments([]string{"TRecord", "Route"}, []string{"Model", "Path"}) {
		t.Fatal("concrete expected arguments must still match")
	}
}

func TestPublishedSchemasAgreeWithContractStructSurface(t *testing.T) {
	repoRoot := repositoryRootWithMarker(t, filepath.Join(".vrooli", "schemas", "story-contract.schema.json"))
	readSchema := func(name string) map[string]any {
		raw, err := os.ReadFile(filepath.Join(repoRoot, ".vrooli", "schemas", name))
		if err != nil {
			t.Fatalf("read published schema %s: %v", name, err)
		}
		var schema map[string]any
		if err := json.Unmarshal(raw, &schema); err != nil {
			t.Fatalf("parse published schema %s: %v", name, err)
		}
		return schema
	}
	storySchema := readSchema("story-contract.schema.json")
	properties := storySchema["properties"].(map[string]any)
	for _, field := range []string{"schemaVersion", "kind", "args", "environment", "composition", "stories"} {
		if _, ok := properties[field]; !ok {
			t.Fatalf("story contract field %q is absent from published schema", field)
		}
	}
	if properties["schemaVersion"].(map[string]any)["const"] != float64(5) {
		t.Fatal("published story schema does not pin schemaVersion to 5")
	}
	defs := storySchema["$defs"].(map[string]any)
	for _, removed := range []string{"nodeValue", "iconValue", "handlerValue", "rowKeyValue", "columnsValue", "filtersValue"} {
		if _, ok := defs[removed]; ok {
			t.Fatalf("removed structured tag definition %q remains in the published schema", removed)
		}
	}
	story := defs["story"].(map[string]any)
	if _, ok := story["properties"].(map[string]any)["frame"]; ok {
		t.Fatal("story-level frame remains in the published schema")
	}
	manifestSchema := readSchema("component-manifest.schema.json")
	manifestProperties := manifestSchema["properties"].(map[string]any)
	if _, ok := manifestProperties["requiredTokens"]; ok {
		t.Fatal("derived requiredTokens must not be an authored manifest field")
	}
}

func repositoryRootWithMarker(t *testing.T, marker string) string {
	t.Helper()
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatalf("get working directory: %v", err)
	}
	for dir := filepath.Clean(cwd); ; dir = filepath.Dir(dir) {
		if _, err := os.Stat(filepath.Join(dir, marker)); err == nil {
			return dir
		} else if !os.IsNotExist(err) {
			t.Fatalf("stat repository marker %q: %v", filepath.Join(dir, marker), err)
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
	}
	t.Fatalf("repository marker %q not found above %q", marker, cwd)
	return ""
}

func TestParseStoryContractAcceptsV4Composition(t *testing.T) {
	contract, diagnostics := ParseStoryContract([]byte(`{
  "schemaVersion": 5,
  "kind": "component",
  "args": {"fields": []},
  "environment": {"fixtures": []},
  "stories": [{"id":"default","name":"Default","description":"A specimen.","composition":{"specimen":{"module":"./story.tsx","export":"DefaultStory"},"fixture":{"asset":"fixtures.data","version":"1.0.0"},"frame":{"asset":"navigation.page","version":"1.0.0","region":"content","fixture":"fixtures.data"}},"args":{}}]
}`))
	if len(diagnostics) != 0 {
		t.Fatalf("unexpected diagnostics: %v", diagnostics)
	}
	composition := contract.Stories[0].Composition
	if composition == nil || composition.Specimen.Export != "DefaultStory" || composition.Frame.Version != "1.0.0" {
		t.Fatalf("composition = %#v", composition)
	}
}

func TestParseStoryContractAcceptsSameRowLayoutExpectation(t *testing.T) {
	contract, diagnostics := ParseStoryContract([]byte(`{
  "schemaVersion": 5,
  "kind": "component",
  "stories": [{"id":"phone-actions","name":"Phone actions","role":"boundary","expect":[{"kind":"layout","selector":"[data-actions]","sameRow":true}]}]
}`))
	if len(diagnostics) != 0 {
		t.Fatalf("unexpected diagnostics: %v", diagnostics)
	}
	if !contract.Stories[0].Expect[0].SameRow {
		t.Fatalf("sameRow expectation was not retained: %#v", contract.Stories[0].Expect[0])
	}
}

func TestParseStoryContractRetainsContentLayoutExpectations(t *testing.T) {
	contract, diagnostics := ParseStoryContract([]byte(`{
  "schemaVersion": 5,
  "kind": "component",
  "stories": [{"id":"long-label","name":"Long label","role":"boundary","expect":[
    {"kind":"layout","selector":"button","contentSelector":"span","centered":true,"minInset":3},
    {"kind":"layout","selector":"span","ellipsized":true}
  ]}]
}`))
	if len(diagnostics) != 0 {
		t.Fatalf("unexpected diagnostics: %v", diagnostics)
	}
	layout, label := contract.Stories[0].Expect[0], contract.Stories[0].Expect[1]
	if layout.ContentSelector != "span" || !layout.Centered || layout.MinInset == nil || *layout.MinInset != 3 || !label.Ellipsized {
		t.Fatalf("layout expectations were not retained: %#v, %#v", layout, label)
	}
}

func TestParseStoryContractDefaultsOmittedStoryArgs(t *testing.T) {
	contract, diagnostics := ParseStoryContract([]byte(`{
  "schemaVersion": 5,
  "kind": "component",
  "stories": [{"id":"static","name":"Static"}]
}`))
	if len(diagnostics) != 0 || string(contract.Stories[0].Args) != `{}` {
		t.Fatalf("contract=%#v diagnostics=%v", contract, diagnostics)
	}
}

func TestParseStoryContractRejectsUnsupportedSchemaVersion(t *testing.T) {
	contract, diagnostics := ParseStoryContract([]byte(`{
  "schemaVersion": 3,
  "kind": "component",
  "stories": [{"id":"legacy","name":"Legacy","args":{}}]
}`))
	if contract == nil || len(diagnostics) != 1 || diagnostics[0].Rule != "supported_version" {
		t.Fatalf("contract=%#v diagnostics=%v", contract, diagnostics)
	}
	if !strings.Contains(diagnostics[0].Detail, "schemaVersion must be 5") {
		t.Fatalf("rejection does not identify the required schema version: %q", diagnostics[0].Detail)
	}
}

func TestStoryCoverageGapsAcceptsMatrixCovers(t *testing.T) {
	contract, diagnostics := ParseStoryContract([]byte(`{
  "schemaVersion": 5,
  "kind": "component",
  "args": {"fields": [{"path":"style","kind":"enum","options":["default","primary","secondary","danger","success","warning","muted","ghost"]}]},
  "environment": {"fixtures": []},
  "stories": [{"id":"styles","name":"Style matrix","role":"axis","axis":"style","covers":{"style":["default","primary","secondary","danger","success","warning","muted","ghost"]},"args":{},"composition":{"specimen":{"module":"./story.tsx","export":"Styles"}}}]
}`))
	if len(diagnostics) != 0 {
		t.Fatalf("unexpected diagnostics: %v", diagnostics)
	}
	surface := PropSurface{Status: PropSurfaceResolved, Fields: []PropField{{Path: "style", Kind: StoryFieldEnum, Options: []string{"default", "primary", "secondary", "danger", "success", "warning", "muted", "ghost"}}}}
	storyDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(storyDir, "story.tsx"), []byte("const STYLES = [\"default\", \"primary\", \"secondary\", \"danger\", \"success\", \"warning\", \"muted\", \"ghost\"];\nexport function Styles() { return STYLES.map((style) => <Button key={style} style={style} />); }\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if gaps, err := StoryCoverageGaps(contract, surface, nil, storyDir); err != nil || len(gaps) != 0 {
		t.Fatalf("matrix covers left enum gaps: %v (err %v)", gaps, err)
	}
}

func TestParseStoryContractRejectsLegacyFields(t *testing.T) {
	_, diagnostics := ParseStoryContract([]byte(`{
  "schemaVersion": 5,
  "kind": "component",
  "stories": [{"id":"legacy","name":"Legacy","harness":"Local","args":{}}]
}`))
	if len(diagnostics) != 1 || diagnostics[0].Rule != "valid_json" {
		t.Fatalf("diagnostics=%v", diagnostics)
	}
}

func TestParseStoryContractRejectsRawTextNodes(t *testing.T) {
	_, diagnostics := ParseStoryContract([]byte(`{
		"schemaVersion": 5,
		"kind": "component",
		"args": {"fields": [{"path": "label", "kind": "text"}]},
		"environment": {"fixtures": []},
		"stories": [{"id": "default", "name": "Default", "args": {"label": {"$text": "hello"}}}]
	}`))

	for _, diagnostic := range diagnostics {
		if diagnostic.Rule == "raw_text_node" {
			return
		}
	}
	t.Fatalf("diagnostics did not include raw_text_node: %v", diagnostics)
}

func TestParseStoryContractNamesRemovedStructuredTags(t *testing.T) {
	_, diagnostics := ParseStoryContract([]byte(`{
  "schemaVersion": 5,
  "kind": "component",
  "args": {"fields": [{"path":"getRowKey","kind":"structured","default":{"$rowKey":"id"}}]},
  "environment": {"fixtures": []},
  "stories": [{"id":"legacy","name":"Legacy","args":{"getRowKey":{"$rowKey":"id"}}}]
}`))
	if len(diagnostics) != 2 || diagnostics[0].Rule != "removed_structured_tag" || diagnostics[1].Rule != "removed_structured_tag" {
		t.Fatalf("diagnostics=%v", diagnostics)
	}
	if !strings.Contains(diagnostics[0].Detail, "$rowKey") || !strings.Contains(diagnostics[0].Detail, "story.tsx") {
		t.Fatalf("diagnostic does not name tag and replacement: %v", diagnostics)
	}
}

func TestParseStoryContractRejectsUnpinnedCompositionReferences(t *testing.T) {
	_, diagnostics := ParseStoryContract([]byte(`{
  "schemaVersion": 5,
  "kind": "component",
  "composition": {"specimen":{"module":"./other.tsx","export":"not-valid"},"fixture":{"asset":"fixture.data","version":"latest"}},
  "stories": [{"id":"default","name":"Default","args":{}}]
}`))
	if len(diagnostics) != 4 {
		t.Fatalf("diagnostics = %v", diagnostics)
	}
}

func TestParseStoryContractRejectsTwoCompositionRenderers(t *testing.T) {
	_, diagnostics := ParseStoryContract([]byte(`{
  "schemaVersion": 5,
  "kind": "component",
  "stories": [{"id":"invalid","name":"Invalid","composition":{"specimen":{"module":"./story.tsx","export":"Local"},"harness":{"asset":"preview.showcase","version":"1.0.0","export":"Showcase"}},"args":{}}]
}`))
	if len(StoryContractErrors(diagnostics)) != 1 || diagnostics[0].Rule != "exclusive_renderer" {
		t.Fatalf("diagnostics = %v", diagnostics)
	}
}

type frameRegistry map[string]CatalogFrameAsset

func (r frameRegistry) LookupCatalogFrameAsset(id string) (CatalogFrameAsset, bool) {
	asset, ok := r[id]
	return asset, ok
}

func TestValidateStoryFramesReportsNamedCatalogDiagnostics(t *testing.T) {
	contract, parseDiagnostics := ParseStoryContract([]byte(`{
  "schemaVersion": 5,
  "kind": "component",
  "stories": [{"id":"primary","name":"Primary","composition":{"frame":{"asset":"navigation.page","version":"1.0.0","region":"missing","fixture":"fixtures.bad"}},"args":{}}]
}`))
	if len(parseDiagnostics) != 0 {
		t.Fatalf("unexpected parse diagnostics: %v", parseDiagnostics)
	}
	diagnostics := ValidateStoryFrames(contract, frameRegistry{
		"navigation.page": {ID: "navigation.page", Kind: "navigation", Targets: []string{"react-vite"}, Regions: []string{"navigation"}, Expects: []CatalogFramePort{{Capability: "data-source", TypeArguments: []string{"TRecord"}}}},
		"fixtures.bad":    {ID: "fixtures.bad", Kind: "fixture", FixtureSatisfies: &CatalogFramePort{Capability: "router-adapter", TypeArguments: []string{"Bad"}}},
	})
	if len(diagnostics) != 2 || diagnostics[0].Rule != "frame_fixture_data_source" || diagnostics[1].Rule != "frame_region_exists" {
		t.Fatalf("diagnostics = %v", diagnostics)
	}
}

func TestValidateStoryCompositionRejectsNonFixtureCatalogAsset(t *testing.T) {
	contract, parseDiagnostics := ParseStoryContract([]byte(`{
  "schemaVersion": 5,
  "kind": "component",
  "stories": [{"id":"primary","name":"Primary","composition":{"fixture":{"asset":"fixtures.data","version":"1.0.0"}},"args":{}}]
}`))
	if len(parseDiagnostics) != 0 {
		t.Fatalf("unexpected parse diagnostics: %v", parseDiagnostics)
	}
	diagnostics := ValidateStoryFrames(contract, frameRegistry{"fixtures.data": {ID: "fixtures.data", Kind: "component"}})
	if len(diagnostics) != 1 || diagnostics[0].Rule != "fixture_asset_kind" {
		t.Fatalf("diagnostics = %v", diagnostics)
	}
}

func TestStoryRegionPortsRejectDuplicatesAndOverlaps(t *testing.T) {
	contract := &StoryContract{SchemaVersion: 5, Kind: StoryKindComponent, Stories: []StoryDefinition{{ID: "default", Name: "Default", Role: "anatomy", Args: json.RawMessage(`{}`)}}}
	for _, fields := range [][]StoryField{
		{{Path: "regions.main", Region: "main", Kind: StoryFieldText}, {Path: "regions.other", Region: "main", Kind: StoryFieldText}},
		{{Path: "regions", Region: "main", Kind: StoryFieldObject}, {Path: "regions.child", Region: "child", Kind: StoryFieldText}},
	} {
		contract.Args.Fields = fields
		found := false
		for _, d := range ValidateStoryContract(contract) {
			if d.Rule == "unique_region_port" || d.Rule == "overlapping_region_ports" {
				found = true
			}
		}
		if !found {
			t.Fatal("ambiguous semantic region ports accepted")
		}
	}
	contract.Args.Fields = []StoryField{{Path: "regions.main", Region: "main", Kind: StoryFieldText}}
	if diagnostics := ValidateStoryContract(contract); len(diagnostics) != 0 {
		t.Fatalf("valid port rejected: %+v", diagnostics)
	}
}

func TestResolveStoryArgsDefaultsPreserveExplicitValues(t *testing.T) {
	contract, diagnostics := ParseStoryContract([]byte(`{"schemaVersion":5,"kind":"component","args":{"fields":[{"path":"content.title","kind":"text","required":true,"default":"Default title"},{"path":"enabled","kind":"boolean","default":true},{"path":"count","kind":"number","default":5},{"path":"children","kind":"text","default":"Fallback"}]},"environment":{"fixtures":[]},"stories":[{"id":"ready","name":"Ready","role":"anatomy","args":{"enabled":false,"count":0,"children":""}}]}`))
	if failures := StoryContractErrors(diagnostics); len(failures) != 0 {
		t.Fatal(failures)
	}
	props, err := ResolveStoryArgs(contract, "ready")
	if err != nil {
		t.Fatal(err)
	}
	if props["enabled"] != false || props["count"] != float64(0) || props["children"] != "" || props["content"].(map[string]any)["title"] != "Default title" {
		t.Fatalf("defaults overwrote explicit values or omitted nested field: %#v", props)
	}
	props["content"].(map[string]any)["title"] = "Mutated"
	again, err := ResolveStoryArgs(contract, "ready")
	if err != nil || again["content"].(map[string]any)["title"] != "Default title" {
		t.Fatalf("resolved props alias contract: %#v %v", again, err)
	}
	contract.Stories[0].Args = json.RawMessage(`{"content":null}`)
	if _, err := ResolveStoryArgs(contract, "ready"); err == nil {
		t.Fatal("default overwrote an explicit null ancestor")
	}
	if _, err := ResolveStoryArgs(contract, "missing"); err == nil {
		t.Fatal("unknown story accepted")
	}
}

func TestResolveStoryArgsParentDefaultsAndUnsafePaths(t *testing.T) {
	contract, diagnostics := ParseStoryContract([]byte(`{"schemaVersion":5,"kind":"component","args":{"fields":[{"path":"content.title","kind":"text","default":"Nested fallback"},{"path":"content","kind":"object","default":{"title":"Parent title","count":2}},{"path":"optional","kind":"object","default":{"label":"Fallback"}}]},"environment":{"fixtures":[]},"stories":[{"id":"ready","name":"Ready","role":"anatomy","args":{"optional":null}}]}`))
	if failures := StoryContractErrors(diagnostics); len(failures) != 0 {
		t.Fatal(failures)
	}
	props, err := ResolveStoryArgs(contract, "ready")
	if err != nil {
		t.Fatal(err)
	}
	if props["content"].(map[string]any)["title"] != "Parent title" || props["optional"] != nil {
		t.Fatalf("default precedence or explicit null lost: %#v", props)
	}
	contract.Args.Fields[0].Path = "__proto__.title"
	if _, err := ResolveStoryArgs(contract, "ready"); err == nil {
		t.Fatal("unsafe default path accepted")
	}
}

func TestAliasShapeIsValidatedByTheContractParser(t *testing.T) {
	contractWith := func(aliases string) []StoryDiagnostic {
		_, diagnostics := ParseStoryContract([]byte(`{"schemaVersion":5,"kind":"component","args":{"fields":[]},"environment":{"fixtures":[]},"aliases":` + aliases + `,"stories":[{"id":"default","name":"Default","role":"anatomy","args":{},"expect":[{"kind":"visible"}]}]}`))
		return diagnostics
	}
	valid := `[{"prop":"tone","options":["destructive"],"sameAs":"danger","reason":"The component maps destructive to danger"}]`
	if errs := StoryContractErrors(contractWith(valid)); len(errs) != 0 {
		t.Fatalf("a well-formed alias is accepted, got %v", errs)
	}
	for name, test := range map[string]struct{ aliases, rule string }{
		"chain":      {`[{"prop":"tone","options":["default"],"sameAs":"destructive","reason":"Default draws like destructive here"},{"prop":"tone","options":["destructive"],"sameAs":"danger","reason":"The component maps destructive to danger"}]`, "alias_chain"},
		"reasonless": {`[{"prop":"tone","options":["destructive"],"sameAs":"danger","reason":"same"}]`, "alias_reason"},
		"self":       {`[{"prop":"tone","options":["danger"],"sameAs":"danger","reason":"An option cannot alias itself here"}]`, "alias_self"},
		"duplicate":  {`[{"prop":"tone","options":["destructive"],"sameAs":"danger","reason":"The component maps destructive to danger"},{"prop":"tone","options":["destructive"],"sameAs":"primary","reason":"Mapped twice with a different target"}]`, "alias_duplicate"},
		"no target":  {`[{"prop":"tone","options":["destructive"],"reason":"The component maps destructive to danger"}]`, "alias_shape"},
		"no option":  {`[{"prop":"tone","options":[],"sameAs":"danger","reason":"The component maps nothing to danger"}]`, "alias_shape"},
	} {
		found := false
		for _, diagnostic := range StoryContractErrors(contractWith(test.aliases)) {
			found = found || strings.Contains(fmt.Sprint(diagnostic), test.rule)
		}
		if !found {
			t.Errorf("%s: want a %s diagnostic, got %v", name, test.rule, contractWith(test.aliases))
		}
	}
}
