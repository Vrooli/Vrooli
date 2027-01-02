package components

import (
	"encoding/json"
	"strings"
	"testing"
)

func renderTestContract(t *testing.T, header, stories string) *StoryContract {
	t.Helper()
	contract, diagnostics := ParseStoryContract([]byte(`{"schemaVersion":5,"kind":"component","args":{"fields":[{"path":"tone","kind":"enum","options":["quiet","loud"],"default":"quiet"}]},"environment":{"fixtures":[{"key":"network","adapter":"network","options":["offline"]}]}` + header + `,"stories":[` + stories + `]}`))
	if errors := StoryContractErrors(diagnostics); len(errors) != 0 {
		t.Fatalf("invalid fixture contract: %v", errors)
	}
	return contract
}

func analyzeRenders(t *testing.T, contract *StoryContract) *StoryRenders {
	t.Helper()
	analysis, err := AnalyzeStoryRenders(contract, RenderBasis{})
	if err != nil {
		t.Fatal(err)
	}
	return analysis
}

func renderKeys(t *testing.T, contract *StoryContract) map[string]string {
	t.Helper()
	analysis := analyzeRenders(t, contract)
	keys := map[string]string{}
	for _, story := range contract.Stories {
		keys[story.ID] = analysis.Render(story.ID).Key()
	}
	return keys
}

func TestStoryRenderKeyIgnoresClaimsAndSeesRenderInputs(t *testing.T) {
	contract := renderTestContract(t, "", `
		{"id":"base","name":"Base","role":"anatomy","args":{"tone":"loud"},"expect":[{"kind":"text","value":"a"}]},
		{"id":"claims","name":"Other","role":"boundary","description":"prose","states":["loading"],"mode":"live","evidence":{"reviewSet":"x"},"args":{"tone":"loud"},"expect":[{"kind":"role","role":"status"}]},
		{"id":"args","name":"Args","role":"boundary","args":{"tone":"quiet","label":"x"}},
		{"id":"specimen","name":"Specimen","role":"boundary","args":{"tone":"loud"},"composition":{"specimen":{"module":"./story.tsx","export":"A"}}},
		{"id":"environment","name":"Environment","role":"boundary","args":{"tone":"loud"},"environment":{"network":"offline"}},
		{"id":"host","name":"Host","role":"boundary","args":{"tone":"loud"},"host":{"element":"ul","reason":"list items are only valid inside a list element"}},
		{"id":"geometry","name":"Geometry","role":"boundary","args":{"tone":"loud"},"geometry":{"archetype":"overlay"}}`)
	keys := renderKeys(t, contract)
	if keys["base"] != keys["claims"] {
		t.Error("id, name, role, description, states, mode, evidence, and expect must not affect the render key")
	}
	if keys["base"] != keys["host"] {
		t.Error("a declared host is a claim the story-grammar gate verifies against the specimen; it must not make a render look different")
	}
	for _, id := range []string{"args", "specimen", "environment", "geometry"} {
		if keys[id] == keys["base"] {
			t.Errorf("story %q renders differently from base but shares its key", id)
		}
	}
}

func TestStoryRenderKeyDropsWaitsAndKeepsInteractionsThatChangeTheRender(t *testing.T) {
	contract := renderTestContract(t, "", `
		{"id":"base","name":"Base","role":"anatomy","args":{"label":"x"}},
		{"id":"settled","name":"Settled","role":"boundary","args":{"label":"x"},"interactions":[{"kind":"settle"},{"kind":"waitFor"}]},
		{"id":"clicked","name":"Clicked","role":"boundary","args":{"label":"x"},"interactions":[{"kind":"click","target":{"role":"button"}},{"kind":"settle"}]},
		{"id":"focused","name":"Focused","role":"boundary","args":{"label":"x"},"interactions":[{"kind":"focus","target":{"role":"button"}}]}`)
	keys := renderKeys(t, contract)
	if keys["settled"] != keys["base"] {
		t.Error("settle and waitFor only wait; they must not distinguish a render")
	}
	for _, id := range []string{"clicked", "focused"} {
		if keys[id] == keys["base"] {
			t.Errorf("story %q interacts with the component but shares the base key", id)
		}
	}
	if keys["clicked"] == keys["focused"] {
		t.Error("click and focus leave the component in different states")
	}
}

func TestStoryRenderKeyResolvesDefaultsAndArgOrder(t *testing.T) {
	contract := renderTestContract(t, "", `
		{"id":"omitted","name":"Omitted","args":{"label":"x"}},
		{"id":"explicit","name":"Explicit","args":{"tone":"quiet","label":"x"}},
		{"id":"nested-a","name":"A","args":{"label":"x","tone":"loud","meta":{"a":1,"b":2}}},
		{"id":"nested-b","name":"B","args":{"meta":{"b":2,"a":1},"tone":"loud","label":"x"}}`)
	keys := renderKeys(t, contract)
	if keys["omitted"] != keys["explicit"] {
		t.Error("an explicit default value renders what omitting it renders")
	}
	if keys["nested-a"] != keys["nested-b"] {
		t.Error("key order inside args must not change the render key")
	}
}

func TestStoryRenderKeyAppliesFileCompositionPerRole(t *testing.T) {
	header := `,"composition":{"frame":{"asset":"navigation.page","version":"1.0.0","region":"content","fixture":"fixtures.data"}}`
	contract := renderTestContract(t, header, `
		{"id":"inherits","name":"Inherits"},
		{"id":"restates","name":"Restates","composition":{"frame":{"asset":"navigation.page","version":"1.0.0","region":"content","fixture":"fixtures.data"}}},
		{"id":"overrides","name":"Overrides","composition":{"frame":{"asset":"navigation.page","version":"1.0.0","region":"aside","fixture":"fixtures.data"}}}`)
	keys := renderKeys(t, contract)
	if keys["inherits"] != keys["restates"] {
		t.Error("a story repeating the file-level frame renders what inheriting it renders")
	}
	if keys["inherits"] == keys["overrides"] {
		t.Error("a story-level frame replaces the file-level role")
	}
}

func TestStoryRenderDuplicatesKeepAnatomyThenAxisThenBoundary(t *testing.T) {
	contract := renderTestContract(t, "", `
		{"id":"loading","name":"Loading","role":"boundary","args":{"label":"x"}},
		{"id":"tone","name":"Tone","role":"axis","axis":"tone","args":{"label":"x"}},
		{"id":"default","name":"Default","role":"anatomy","args":{"label":"x"}},
		{"id":"distinct","name":"Distinct","role":"boundary","args":{"label":"y"}}`)
	analysis := analyzeRenders(t, contract)
	want := map[string]string{"loading": "default", "tone": "default", "default": "", "distinct": ""}
	for id, survivor := range want {
		if got := analysis.DuplicateOf(id); got != survivor {
			t.Errorf("DuplicateOf(%q) = %q, want %q", id, got, survivor)
		}
	}
}

func TestStoryRenderComparesArgsAndOtherInputsSeparately(t *testing.T) {
	contract := renderTestContract(t, "", `
		{"id":"base","name":"Base","role":"anatomy","args":{"label":"x","count":1}},
		{"id":"label","name":"Label","args":{"label":"y","count":1}},
		{"id":"specimen","name":"Specimen","args":{"label":"x","count":1},"composition":{"specimen":{"module":"./story.tsx","export":"A"}}}`)
	analysis := analyzeRenders(t, contract)
	base, label, specimen := analysis.Render("base"), analysis.Render("label"), analysis.Render("specimen")
	if !label.ArgDiffers(base, "label") || label.ArgDiffers(base, "count") {
		t.Error("ArgDiffers must compare only the named prop")
	}
	if label.DiffersOutsideArgs(base) {
		t.Error("an args-only change does not differ outside args")
	}
	if !specimen.DiffersOutsideArgs(base) {
		t.Error("a different specimen differs outside args")
	}
	if !label.ArgDiffers(base, "missing") && base.ArgDiffers(base, "missing") {
		t.Error("an absent prop on both sides is equal")
	}
}

func TestStoryReadModelCarriesRenderKeyAndDuplicateOf(t *testing.T) {
	contract := renderTestContract(t, "", `
		{"id":"default","name":"Default","role":"anatomy","args":{"label":"x"}},
		{"id":"empty","name":"Empty","role":"boundary","states":["empty"],"args":{"label":"x"}},
		{"id":"long","name":"Long","role":"boundary","args":{"label":"xxxxxxxx"}}`)
	raw, err := StoryReadModelJSON(contract)
	if err != nil {
		t.Fatal(err)
	}
	var entries []map[string]any
	if err := json.Unmarshal(raw, &entries); err != nil {
		t.Fatal(err)
	}
	analysis := analyzeRenders(t, contract)
	if len(entries) != 3 {
		t.Fatalf("entries = %d, want 3", len(entries))
	}
	for _, entry := range entries {
		id := entry["id"].(string)
		if entry["renderKey"] != analysis.Render(id).Key() {
			t.Errorf("story %q renderKey = %v, want the analysis key", id, entry["renderKey"])
		}
	}
	if _, present := entries[0]["duplicateOf"]; present {
		t.Error("a story that is its own survivor must not carry duplicateOf")
	}
	if entries[1]["duplicateOf"] != "default" {
		t.Errorf("duplicate story duplicateOf = %v, want default", entries[1]["duplicateOf"])
	}
	if _, present := entries[2]["duplicateOf"]; present {
		t.Error("a distinct story must not carry duplicateOf")
	}
	if entries[0]["name"] != "Default" || entries[1]["states"] == nil {
		t.Error("the read model must keep the authored definition fields")
	}
}

func TestStoryContractErrorSummaryIgnoresWarnings(t *testing.T) {
	diagnostics := []StoryDiagnostic{
		{Pointer: "/a", Rule: "required", Detail: "broken", Severity: StoryDiagnosticError},
		{Pointer: "/b", Rule: DeprecatedStoryMode, Detail: "deprecated", Severity: StoryDiagnosticWarning},
	}
	summary := StoryContractErrorSummary(diagnostics)
	if !strings.Contains(summary, "broken") || strings.Contains(summary, "deprecated") {
		t.Fatalf("summary = %q, want only the blocking diagnostic", summary)
	}
}

func TestStoryRenderKeyIgnoresInputsThatChangeNothing(t *testing.T) {
	contract := renderTestContract(t, "", `
		{"id":"base","name":"Base","role":"anatomy","args":{"label":"Hello"}},
		{"id":"trailing-space","name":"Trailing space","role":"boundary","args":{"label":"Hello "}},
		{"id":"leading-space","name":"Leading space","role":"boundary","args":{"label":"\n  Hello"}},
		{"id":"modifier-key","name":"Modifier key","role":"boundary","args":{"label":"Hello"},"interactions":[{"kind":"key","text":"Shift"}]},
		{"id":"focus-blur","name":"Focus then blur","role":"boundary","args":{"label":"Hello"},"interactions":[{"kind":"focus","target":{"role":"button"}},{"kind":"blur","target":{"role":"button"}}]},
		{"id":"real-key","name":"Real key","role":"boundary","args":{"label":"Hello"},"interactions":[{"kind":"key","text":"Enter"}]},
		{"id":"unpaired-blur","name":"Unpaired blur","role":"boundary","args":{"label":"Hello"},"interactions":[{"kind":"focus","target":{"role":"button"}},{"kind":"blur","target":{"role":"textbox"}}]},
		{"id":"inner-space","name":"Inner space","role":"boundary","args":{"label":"Hel lo"}}`)
	keys := renderKeys(t, contract)
	for _, id := range []string{"trailing-space", "leading-space", "modifier-key", "focus-blur"} {
		if keys[id] != keys["base"] {
			t.Errorf("story %q changes nothing the user sees but has its own key", id)
		}
	}
	for _, id := range []string{"real-key", "unpaired-blur", "inner-space"} {
		if keys[id] == keys["base"] {
			t.Errorf("story %q changes the render but shares the base key", id)
		}
	}
}
