package components

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func parseStoryFixture(t *testing.T, header, story string) (*StoryContract, []StoryDiagnostic) {
	t.Helper()
	contract, diagnostics := ParseStoryContract([]byte(`{"schemaVersion":5,"kind":"component","args":{"fields":[]},"environment":{"fixtures":[]}` + header + `,"stories":[` + story + `]}`))
	if contract == nil {
		t.Fatalf("contract did not parse: %v", diagnostics)
	}
	return contract, diagnostics
}

func diagnosticRules(diagnostics []StoryDiagnostic, severity StoryDiagnosticSeverity) []string {
	var rules []string
	for _, diagnostic := range diagnostics {
		if diagnostic.Severity == severity {
			rules = append(rules, diagnostic.Rule)
		}
	}
	return rules
}

func TestDeprecatedStoryFieldsWarnWithoutBlocking(t *testing.T) {
	_, diagnostics := parseStoryFixture(t, "", `{"id":"default","name":"Default","role":"anatomy","mode":"live","evidence":{"reviewSet":"core","states":["ready"]}}`)
	if errors := StoryContractErrors(diagnostics); len(errors) != 0 {
		t.Fatalf("released contracts using deprecated fields must still parse: %v", errors)
	}
	warnings := diagnosticRules(diagnostics, StoryDiagnosticWarning)
	slices.Sort(warnings)
	if !slices.Equal(warnings, []string{DeprecatedStoryEvidence, DeprecatedStoryMode}) {
		t.Fatalf("warnings = %v, want mode and evidence deprecations", warnings)
	}
}

func TestStoryModeStillRejectsUnknownValues(t *testing.T) {
	_, diagnostics := parseStoryFixture(t, "", `{"id":"default","name":"Default","mode":"hybrid"}`)
	if !slices.Contains(diagnosticRules(StoryContractErrors(diagnostics), StoryDiagnosticError), "story_mode") {
		t.Fatalf("diagnostics = %v, want story_mode error", diagnostics)
	}
}

func TestStoryHostRequiresElementAndReason(t *testing.T) {
	contract, diagnostics := parseStoryFixture(t, "", `{"id":"default","name":"Default","host":{"element":"ul","reason":"list items are only valid inside a list element"}}`)
	if len(diagnostics) != 0 || contract.Stories[0].Host.Element != "ul" {
		t.Fatalf("valid host rejected: contract=%+v diagnostics=%v", contract.Stories[0], diagnostics)
	}
	for name, host := range map[string]string{
		"short reason":   `{"element":"ul","reason":"needed"}`,
		"bad element":    `{"element":"<ul>","reason":"list items are only valid inside a list element"}`,
		"missing reason": `{"element":"ul"}`,
	} {
		_, diagnostics := parseStoryFixture(t, "", `{"id":"default","name":"Default","host":`+host+`}`)
		if len(StoryContractErrors(diagnostics)) == 0 {
			t.Errorf("%s: host %s was accepted", name, host)
		}
	}
}

func TestNotApplicableWaiverIsValidated(t *testing.T) {
	story := `{"id":"default","name":"Default","role":"anatomy"}`
	contract, diagnostics := parseStoryFixture(t, `,"notApplicable":{"loading":"The component renders synchronously."}`, story)
	if len(diagnostics) != 0 || contract.NotApplicable["loading"] == "" {
		t.Fatalf("valid waiver rejected: %v", diagnostics)
	}
	for name, waiver := range map[string]string{
		"short reason":   `{"loading":"n/a"}`,
		"underived name": `{"rtl":"Right-to-left is not derived from props."}`,
		"unknown name":   `{"hovering":"There is no hovering state in the vocabulary."}`,
	} {
		_, diagnostics := parseStoryFixture(t, `,"notApplicable":`+waiver, story)
		if len(StoryContractErrors(diagnostics)) == 0 {
			t.Errorf("%s: waiver %s was accepted", name, waiver)
		}
	}
}

func TestStoryStatesUseTheSharedVocabulary(t *testing.T) {
	_, diagnostics := parseStoryFixture(t, "", `{"id":"default","name":"Default","states":["one","many","loading","sparkly"]}`)
	errors := StoryContractErrors(diagnostics)
	if len(errors) != 1 || errors[0].Pointer != "/stories/0/states/3" {
		t.Fatalf("errors = %v, want only the unknown state", errors)
	}
}

func TestPublishedSchemaMatchesStoryDeclarationVocabulary(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join(repositoryRootWithMarker(t, filepath.Join(".vrooli", "schemas", "story-contract.schema.json")), ".vrooli", "schemas", "story-contract.schema.json"))
	if err != nil {
		t.Fatal(err)
	}
	var schema struct {
		Properties struct {
			NotApplicable struct {
				PropertyNames struct {
					Enum []string `json:"enum"`
				} `json:"propertyNames"`
				AdditionalProperties struct {
					MinLength int `json:"minLength"`
				} `json:"additionalProperties"`
			} `json:"notApplicable"`
		} `json:"properties"`
		Defs struct {
			Story struct {
				Properties map[string]json.RawMessage `json:"properties"`
			} `json:"story"`
			Host struct {
				Required   []string                   `json:"required"`
				Properties map[string]json.RawMessage `json:"properties"`
			} `json:"host"`
		} `json:"$defs"`
	}
	if err := json.Unmarshal(raw, &schema); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(schema.Properties.NotApplicable.PropertyNames.Enum, StoryDerivedStates) {
		t.Errorf("schema waivable states %v != StoryDerivedStates %v", schema.Properties.NotApplicable.PropertyNames.Enum, StoryDerivedStates)
	}
	if schema.Properties.NotApplicable.AdditionalProperties.MinLength != storyReasonMinLength {
		t.Errorf("schema waiver reason minLength = %d, want %d", schema.Properties.NotApplicable.AdditionalProperties.MinLength, storyReasonMinLength)
	}
	var states struct {
		Items struct {
			Enum []string `json:"enum"`
		} `json:"items"`
	}
	if err := json.Unmarshal(schema.Defs.Story.Properties["states"], &states); err != nil {
		t.Fatal(err)
	}
	if got, want := slices.Sorted(slices.Values(states.Items.Enum)), slices.Sorted(slices.Values(StoryStates)); !slices.Equal(got, want) {
		t.Errorf("schema story states %v != StoryStates %v", got, want)
	}
	if _, ok := schema.Defs.Story.Properties["host"]; !ok || !slices.Equal(schema.Defs.Host.Required, []string{"element", "reason"}) {
		t.Errorf("schema does not declare the required host: %v", strings.Join(schema.Defs.Host.Required, ","))
	}
}
