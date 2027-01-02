package templateengine

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vrooli/vrooli/scenarios/template-manager/api/internal/templatecontracts"
)

func TestDesignValidateAcceptsRegisteredVocabularyIdsAndRejectsUnknownIds(t *testing.T) {
	root := t.TempDir()
	writeDesignVocabularyFixture(t, root)
	writeTestFile(t, filepath.Join(root, "templates/design/demo/kit.json"), `{
  "id":"demo","name":"Demo","version":"1.0.0","extends":"_base","default":false,
  "feel":["optimistic"],"aesthetics":[],"density":"balanced","modes":["light"],"type":"ui",
  "radius":"subtle","motion":"standard","imagery":"none","avoid":["card-in-card"],
  "adapters":{"react-vite-tailwind":{"path":"adapters/react-vite-tailwind","supports":["templates/scenarios/react-vite"]}}
}`)
	writeTestFile(t, filepath.Join(root, "templates/design/demo/DESIGN.md"), validDesignMarkdownFixture())
	writeTestFile(t, filepath.Join(root, "scenarios/demo/experience/design.json"), `{
  "intent":{"feel":["soft"],"avoid":["dark-terminal"]},
  "surfaces":[{"archetype":"dashboard"}],
  "change":{"overrides":[{"class":"navigation-model"}]}
}`)

	engine := MustNew(root)
	report, err := engine.ValidateDesignKits(context.Background(), templatecontracts.DesignValidateRequest{All: true})
	if err != nil {
		t.Fatalf("ValidateDesignKits(valid) error = %v", err)
	}
	if len(report.Issues) != 0 {
		t.Fatalf("ValidateDesignKits(valid) issues = %#v", report.Issues)
	}
	kitPath := filepath.Join(root, "templates/design/demo/kit.json")
	kit, err := os.ReadFile(kitPath)
	if err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, kitPath, strings.Replace(string(kit), `"aesthetics":[]`, `"aesthetics":["missing-look"]`, 1))
	report, err = engine.ValidateDesignKits(context.Background(), templatecontracts.DesignValidateRequest{All: true})
	if err != nil {
		t.Fatalf("ValidateDesignKits(missing aesthetic) error = %v", err)
	}
	if !strings.Contains(joinDesignIssues(report.Issues), `aesthetics[0] uses unknown id "missing-look"`) {
		t.Fatalf("missing aesthetic id was accepted: %#v", report.Issues)
	}

	writeTestFile(t, filepath.Join(root, "templates/design/demo/kit.json"), `{
  "id":"demo","name":"Demo","version":"1.0.0","extends":"_base","default":false,
  "feel":["optimistic"],"aesthetics":[],"density":"balanced","modes":["light"],"type":"ui",
  "radius":"subtle","motion":"standard","imagery":"none","avoid":["card-in-card"],
  "adapters":{"react-vite-tailwind":{"path":"adapters/react-vite-tailwind","supports":["templates/scenarios/react-vite"]}},
  "unknownField":true
}`)
	report, err = engine.ValidateDesignKits(context.Background(), templatecontracts.DesignValidateRequest{All: true})
	if err != nil {
		t.Fatalf("ValidateDesignKits(unknown field) error = %v", err)
	}
	if !strings.Contains(joinDesignIssues(report.Issues), "schema validation failed") {
		t.Fatalf("unknown kit field was not rejected: %#v", report.Issues)
	}

	writeTestFile(t, filepath.Join(root, "templates/design/demo/kit.json"), `{
  "id":"demo","name":"Demo","version":"1.0.0","extends":"_base","default":false,
  "feel":["invented-feel"],"aesthetics":[],"density":"balanced","modes":["light"],"type":"ui",
  "radius":"subtle","motion":"standard","imagery":"none","avoid":["invented-avoid"],
  "adapters":{"react-vite-tailwind":{"path":"adapters/react-vite-tailwind","supports":["templates/scenarios/react-vite"]}}
}`)
	writeTestFile(t, filepath.Join(root, "scenarios/demo/experience/design.json"), `{
  "intent":{"feel":["invented-target-feel"],"avoid":["invented-target-avoid"]},
  "surfaces":[{"archetype":"invented-archetype"}],
  "change":{"overrides":[{"class":"invented-class"}]}
}`)
	report, err = engine.ValidateDesignKits(context.Background(), templatecontracts.DesignValidateRequest{All: true})
	if err != nil {
		t.Fatalf("ValidateDesignKits(invalid) error = %v", err)
	}
	joined := ""
	for _, issue := range report.Issues {
		joined += issue.Path + ": " + issue.Message + "\n"
	}
	t.Logf("planted unknown ids rejected:\n%s", joined)
	for _, want := range []string{
		`feel[0] uses unknown id "invented-feel"`,
		`avoid[0] uses unknown id "invented-avoid"`,
		`intent.feel[0] uses unknown id "invented-target-feel"`,
		`intent.avoid[0] uses unknown id "invented-target-avoid"`,
		`surfaces[0].archetype uses unknown id "invented-archetype"`,
		`change.overrides[0].class uses unknown id "invented-class"`,
		"choose a registered id:",
	} {
		if !strings.Contains(joined, want) {
			t.Fatalf("unknown-id diagnostics missing %q:\n%s", want, joined)
		}
	}
}

func TestDesignVocabularyRegistriesAreClosedAndHaveUniqueIds(t *testing.T) {
	root := t.TempDir()
	writeDesignVocabularyFixture(t, root)
	vocabularies, issues := loadDesignVocabularies(root)
	if len(issues) != 0 {
		t.Fatalf("loadDesignVocabularies() issues = %#v", issues)
	}
	for name, id := range map[string]string{
		"feel":           "almost-borderless",
		"avoid":          "pill-per-status",
		"change-classes": "unrecoverable-deletion",
		"archetypes":     "table",
	} {
		if _, ok := vocabularies[name][id]; !ok {
			t.Errorf("%s is missing canonical id %q", name, id)
		}
	}
}

func TestChangeClassRegistryRejectsInvalidTiersAndSkillReferences(t *testing.T) {
	root := t.TempDir()
	writeDesignVocabularyFixture(t, root)
	registryPath := filepath.Join(root, "templates/design/change-classes.json")
	writeTestFile(t, registryPath, `{"$schema":"classes","classes":[{"id":"navigation-model","tier":"ask","description":"navigation"},{"id":"unrecoverable-deletion","tier":"decide","description":"deletion"}],"skills":[{"path":"scenarios/demo/skills/ux/SKILL.md","classes":["navigation-model","unrecoverable-deletion"]}]}`)
	_, issues := loadDesignVocabularies(root)
	if !strings.Contains(joinDesignIssues(issues), `schema validation failed`) {
		t.Fatalf("invalid class tier was not rejected: %#v", issues)
	}

	writeTestFile(t, registryPath, `{"$schema":"classes","classes":[{"id":"navigation-model","tier":"free","description":"navigation"},{"id":"unrecoverable-deletion","tier":"decide","description":"deletion"}],"skills":[{"path":"scenarios/demo/skills/missing/SKILL.md","classes":["navigation-model","unrecoverable-deletion"]}]}`)
	_, issues = loadDesignVocabularies(root)
	if !strings.Contains(joinDesignIssues(issues), `does not resolve to a file`) {
		t.Fatalf("missing skill reference was not rejected: %#v", issues)
	}

	writeTestFile(t, registryPath, `{"$schema":"classes","classes":[{"id":"navigation-model","tier":"free","description":"navigation"},{"id":"unrecoverable-deletion","tier":"decide","description":"deletion"}],"skills":[{"path":"scenarios/demo/skills/ux/SKILL.md","classes":["navigation-model","missing-class"]}]}`)
	_, issues = loadDesignVocabularies(root)
	if !strings.Contains(joinDesignIssues(issues), `names unknown class "missing-class"`) {
		t.Fatalf("unknown skill class was not rejected: %#v", issues)
	}
}

func TestDesignValidateCanonicalKits(t *testing.T) {
	root, err := filepath.Abs(filepath.Join("..", "..", "..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	engine := MustNew(root)
	report, err := engine.ValidateDesignKits(context.Background(), templatecontracts.DesignValidateRequest{All: true})
	if err != nil {
		t.Fatalf("ValidateDesignKits(canonical) error = %v", err)
	}
	if len(report.Issues) != 0 {
		t.Fatalf("ValidateDesignKits(canonical) issues = %#v", report.Issues)
	}
	if report.Count != 4 {
		t.Fatalf("ValidateDesignKits(canonical) count = %d, want 4", report.Count)
	}
}

func joinDesignIssues(issues []templatecontracts.DesignValidationIssue) string {
	var lines []string
	for _, issue := range issues {
		lines = append(lines, issue.Path+": "+issue.Message)
	}
	return strings.Join(lines, "\n")
}

func writeDesignVocabularyFixture(t *testing.T, root string) {
	t.Helper()
	schema, err := os.ReadFile(filepath.Join("..", "..", "..", "..", "..", ".vrooli", "schemas", "design-kit.schema.json"))
	if err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, filepath.Join(root, ".vrooli/schemas/design-kit.schema.json"), string(schema))
	aestheticSchema, err := os.ReadFile(filepath.Join("..", "..", "..", "..", "..", ".vrooli", "schemas", "design-aesthetics.schema.json"))
	if err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, filepath.Join(root, ".vrooli/schemas/design-aesthetics.schema.json"), string(aestheticSchema))
	for _, name := range []string{"design-vocabulary-ids.schema.json", "design-change-classes.schema.json", "design-archetypes.schema.json"} {
		schema, err := os.ReadFile(filepath.Join("..", "..", "..", "..", "..", ".vrooli", "schemas", name))
		if err != nil {
			t.Fatal(err)
		}
		writeTestFile(t, filepath.Join(root, ".vrooli/schemas", name), string(schema))
	}
	writeTestFile(t, filepath.Join(root, "templates/design/_base/tokens.css"), ":root {}\n")
	writeTestFile(t, filepath.Join(root, "templates/design/demo/adapters/react-vite-tailwind/adapter.json"), `{"id":"react-vite-tailwind"}`)
	writeTestFile(t, filepath.Join(root, "scenarios/demo/skills/ux/SKILL.md"), "# UX\n")
	writeTestFile(t, filepath.Join(root, "templates/design/feel.json"), `{"$schema":"ids","ids":["optimistic","soft","confident","almost-borderless"]}`)
	writeTestFile(t, filepath.Join(root, "templates/design/avoid.json"), `{"$schema":"ids","ids":["dark-terminal","editorial-serif","card-in-card","pill-per-status"]}`)
	writeTestFile(t, filepath.Join(root, "templates/design/change-classes.json"), `{"$schema":"classes","classes":[{"id":"navigation-model","tier":"free","description":"navigation"},{"id":"unrecoverable-deletion","tier":"decide","description":"deletion"}],"skills":[{"path":"scenarios/demo/skills/ux/SKILL.md","classes":["navigation-model","unrecoverable-deletion"]}]}`)
	writeTestFile(t, filepath.Join(root, "templates/design/archetypes.json"), `{"$schema":"archetypes","archetypes":[{"id":"dashboard","signal":"summary","dominantRisk":"noise","mobileComposition":"stack"},{"id":"table","signal":"records","dominantRisk":"density","mobileComposition":"scroll"}]}`)
	var records []map[string]any
	for i := 0; i < 60; i++ {
		records = append(records, map[string]any{"id": fmt.Sprintf("fixture-%02d", i), "name": fmt.Sprintf("Fixture %02d", i), "kind": "aesthetic", "look": map[string]string{"picture": "", "ground": "", "headlineFace": "", "colors": "", "repeatingDevice": ""}, "fields": map[string]string{}, "distinctFrom": []string{}, "failureModes": []string{}, "sources": []string{"test fixture"}})
	}
	data, err := json.Marshal(map[string]any{"id": "fixtures", "source": "test", "section": "fixture", "records": records})
	if err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, filepath.Join(root, "templates/design/aesthetics/fixtures.json"), string(data))
}

func validDesignMarkdownFixture() string {
	return `---
name: Demo
components:
  button-primary-loading: "Loading"
  button-disabled: "Disabled"
  input-error: "Invalid"
  alert-error: "Error"
  toast-success: "Saved"
  empty-state: "No items"
  skeleton: "Loading"
  inline-progress: "Working"
  retry-action: "Retry"
---
## Feedback & State
loading success validation-error request-error retry
## Request Lifecycle
`
}
