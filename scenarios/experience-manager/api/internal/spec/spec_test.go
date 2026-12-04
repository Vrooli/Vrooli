package spec

import (
	"bytes"
	"encoding/json"
	"fmt"
	"github.com/vrooli/repo-contract-go/repocontracttest"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"

	"experience-manager/internal/testutil"
	"github.com/santhosh-tekuri/jsonschema/v5"
)

func TestReportCarriesParserContractFields(t *testing.T) {
	report := Report{
		Scenario:   "demo",
		TargetPath: "/tmp/demo",
		Findings: []Finding{{
			Code:       "experience.schema_invalid",
			Severity:   "SEVERITY_ERROR",
			Message:    "invalid",
			Locations:  []string{"experience/index.json"},
			Suggestion: "repair schema",
		}},
		DegradedReason: "design contract absent",
	}

	if report.Scenario != "demo" || report.TargetPath == "" {
		t.Fatalf("report identity not preserved: %+v", report)
	}
	if got := report.Findings[0].Code; got != "experience.schema_invalid" {
		t.Fatalf("finding code = %q", got)
	}
	if report.DegradedReason == "" {
		t.Fatal("degraded reason should be preserved")
	}
}

func TestParseScenarioFixturesReportsContractAndDraftDebt(t *testing.T) { // [REQ:EXPERIEN-P0-001]
	root := testutil.RepoRoot(t)
	for _, scenario := range []string{"experience-manager", "business-health", "web-console", "react-component-library"} {
		t.Run(scenario, func(t *testing.T) {
			report, err := ParseScenario(filepath.Join(root, "scenarios", scenario))
			if err != nil {
				t.Fatalf("ParseScenario: %v", err)
			}
			if scenario == "web-console" {
				if len(report.Findings) != 6 {
					t.Fatalf("expected six honest draft specimen gaps, got %+v", report.Findings)
				}
				for _, finding := range report.Findings {
					if finding.Code != CodeClaimUnverifiable || finding.Severity != SeverityInfo {
						t.Fatalf("unexpected Web Console finding: %+v", finding)
					}
				}
			} else if scenario != "react-component-library" && len(report.Findings) > 0 {
				t.Fatalf("expected contract-green fixture, got findings: %+v", report.Findings)
			}
			if scenario == "react-component-library" {
				if hasCode(report.Findings, CodeVacuousContract) {
					t.Fatalf("portable library contracts should use the canonical experience authority: %+v", report.Findings)
				}
			}
			if report.Spec == nil || report.Spec.Index.Scenario != scenario {
				t.Fatalf("parsed spec identity mismatch: %+v", report.Spec)
			}
		})
	}
}

func TestPortableExperienceReferenceDelegatesToCanonicalSpec(t *testing.T) {
	scenarioDir := t.TempDir()
	contractPath := filepath.Join(scenarioDir, "library", "components", "Button", "versions", "1.0.0", "experience-contract.json")
	canonicalPath := filepath.Join(scenarioDir, "experience", "components", "button.json")
	if err := os.MkdirAll(filepath.Dir(contractPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(canonicalPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(contractPath, []byte(`{"kind":"experience-reference","ref":"../../../../../experience/components/button.json"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(canonicalPath, []byte(`{"kind":"experience-component"}`), 0o600); err != nil {
		t.Fatal(err)
	}

	report := &Report{}
	checkPortableContract(report, scenarioDir, contractPath, nil)
	if len(report.Findings) != 0 {
		t.Fatalf("valid experience reference produced findings: %+v", report.Findings)
	}

	if err := os.Remove(canonicalPath); err != nil {
		t.Fatal(err)
	}
	report = &Report{}
	checkPortableContract(report, scenarioDir, contractPath, nil)
	if !hasCode(report.Findings, CodeRefUnresolved) {
		t.Fatalf("missing canonical target did not produce ref finding: %+v", report.Findings)
	}
}

func TestDraftComponentWithoutSpecimensIsHonestButCannotBePromoted(t *testing.T) {
	component := ComponentDocument{Kind: "experience-component", SchemaVersion: "1.1.0", Component: ComponentIdentity{ID: "example", Title: "Example", Purpose: "Describe the intended component experience."}, States: []ComponentState{{ID: "ready"}}}
	check := func(component ComponentDocument, status string) Report {
		var report Report
		checkComponentShape(&report, "component.json", component, DocumentRef{ID: "example", Status: status})
		evidence := assessComponentSpecimens(t.TempDir(), component.Component)
		checkComponentReferences(&report, "component.json", t.TempDir(), component, status, evidence)
		return report
	}
	draft := check(component, "draft")
	if len(draft.Findings) != 1 || draft.Findings[0].Code != CodeClaimUnverifiable || ValidationStatus(draft.Findings) != "DEGRADED" {
		t.Fatalf("unanchored draft must be visibly unverified: %+v", draft.Findings)
	}
	active := check(component, "active")
	if !hasCode(active.Findings, CodeSchemaInvalid) || ValidationStatus(active.Findings) != "FAILED" {
		t.Fatalf("unanchored active component must fail: %+v", active.Findings)
	}
	component.States[0].Example = "ready"
	if dangling := check(component, "draft"); !hasCode(dangling.Findings, CodeRefUnresolved) {
		t.Fatalf("a draft cannot claim a named specimen without a source: %+v", dangling.Findings)
	}
	component.Component.StoryRef = "missing/story.json"
	broken := check(component, "draft")
	if !hasCode(broken.Findings, CodeRefUnresolved) || ValidationStatus(broken.Findings) != "FAILED" {
		t.Fatalf("a declared but missing story must not be excused by draft status: %+v", broken.Findings)
	}
	component.States[0].Example = ""
	if anchored := check(component, "active"); !hasCode(anchored.Findings, CodeSchemaInvalid) {
		t.Fatalf("active state without an example must fail even when a source is declared: %+v", anchored.Findings)
	}
	component.States = nil
	if noStates := check(component, "draft"); !hasCode(noStates.Findings, CodeRefUnresolved) {
		t.Fatalf("a declared missing source must fail even without states: %+v", noStates.Findings)
	}
}

func TestUnrelatedCatalogSpecimenDoesNotProveComponent(t *testing.T) {
	identity := ComponentIdentity{ID: "import-panel", StoryRef: "../../library/components/TreeView/versions/1.2.3/story.json"}
	if asset, mismatch := unrelatedCatalogSpecimen(identity); !mismatch || asset != "TreeView" {
		t.Fatalf("mismatch = %q, %v", asset, mismatch)
	}
	identity.Extends = &LibraryComponentRef{Component: "tree-view", Version: "1.2.2"}
	if _, mismatch := unrelatedCatalogSpecimen(identity); !mismatch {
		t.Fatal("a different canonical version must not justify the specimen")
	}
	identity.Extends.Version = "1.2.3"
	if _, mismatch := unrelatedCatalogSpecimen(identity); mismatch {
		t.Fatal("an explicit exact-version extension should be accepted")
	}
	identity = ComponentIdentity{ID: "tree-view", StoryRef: "../../library/components/TreeView/versions/1.2.3/story.json"}
	if _, mismatch := unrelatedCatalogSpecimen(identity); mismatch {
		t.Fatal("the component's own specimen should be accepted")
	}
	identity.ID = "data-display-tree-view"
	if _, mismatch := unrelatedCatalogSpecimen(identity); mismatch {
		t.Fatal("a category prefix must not be treated as an unrelated specimen")
	}
	identity = ComponentIdentity{ID: "drawer", StoryRef: "../../library/components/FullPageDrawer/versions/1.2.3/story.json"}
	if _, mismatch := unrelatedCatalogSpecimen(identity); mismatch {
		t.Fatal("a conventional short name must not be treated as unrelated")
	}
	identity.StoryRef = "../../ui/src/example/Local.story.json"
	if _, mismatch := unrelatedCatalogSpecimen(identity); mismatch {
		t.Fatal("a local story is not a catalog identity assertion")
	}
}

func TestParseScenarioRejectsFalseSpecimenDepth(t *testing.T) {
	root := t.TempDir()
	repocontracttest.WriteFile(t, filepath.Join(root, "experience", "index.json"), `{"kind":"experience-index","contract":{"kind":"scenario-experience","schema":"scenario-experience-spec/v1"},"schemaVersion":"1.0.0","scenario":"demo","pages":[],"components":[{"id":"import-panel","path":"components/import-panel.json","status":"draft"}]}`)
	repocontracttest.WriteFile(t, filepath.Join(root, "experience", "components", "import-panel.json"), `{"kind":"experience-component","schemaVersion":"1.1.0","component":{"id":"import-panel","title":"Import","purpose":"Describe the import panel experience.","storyRef":"../../library/components/TreeView/versions/1.2.3/story.json"},"states":[{"id":"ready","example":"default"}],"elements":[],"claims":[],"bindings":{}}`)
	repocontracttest.WriteFile(t, filepath.Join(root, "library", "components", "TreeView", "versions", "1.2.3", "story.json"), `{"stories":[{"id":"default"}]}`)
	report, err := ParseScenario(root)
	if err != nil {
		t.Fatal(err)
	}
	if !hasCode(report.Findings, CodeClaimUnverifiable) || report.ComponentDepths["import-panel"] >= 3 {
		t.Fatalf("unrelated but readable story must not establish L3: findings=%+v depth=%d", report.Findings, report.ComponentDepths["import-panel"])
	}
}

func TestV11AsyncPageStatesRequireARequiredAsyncRegion(t *testing.T) {
	page := PageDocument{
		SchemaVersion: "1.1.0",
		States:        []State{{ID: "loading"}, {ID: "request-error"}},
	}
	if !pageRequiresRuntimeReadiness(page) || !pageDeclaresAsyncLifecycle(page) || pageHasRequiredAsyncRegion(page) {
		t.Fatalf("fixture does not represent a v1.1 page with unowned async lifecycle: %+v", page)
	}

	page.Regions = []ExperienceRegion{{Required: true, Lifecycle: RegionLifecycle{Kind: "async", States: []string{"loading", "ready"}}}}
	if !pageHasRequiredAsyncRegion(page) {
		t.Fatal("required async region must satisfy the runtime-readiness invariant")
	}

	legacy := page
	legacy.SchemaVersion = "1.0.0"
	if pageRequiresRuntimeReadiness(legacy) {
		t.Fatal("legacy v1.0 contract must remain descriptive until explicitly migrated")
	}
}

func TestScenarioExperienceDocumentsValidateAgainstJSONSchema(t *testing.T) { // [REQ:EXPERIEN-P0-001]
	root := testutil.RepoRoot(t)
	schemaBytes, err := os.ReadFile(filepath.Join(root, ".vrooli", "schemas", "scenario-experience-spec.schema.json"))
	if err != nil {
		t.Fatalf("read experience schema: %v", err)
	}
	compiler := jsonschema.NewCompiler()
	if err := compiler.AddResource("scenario-experience-spec/v1", bytes.NewReader(schemaBytes)); err != nil {
		t.Fatalf("add schema resource: %v", err)
	}
	schema, err := compiler.Compile("scenario-experience-spec/v1")
	if err != nil {
		t.Fatalf("compile experience schema: %v", err)
	}

	for _, scenario := range []string{"experience-manager", "business-health", "web-console", "react-component-library"} {
		experienceRoot := filepath.Join(root, "scenarios", scenario, "experience")
		err := filepath.WalkDir(experienceRoot, func(path string, entry os.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if entry.IsDir() || !strings.HasSuffix(path, ".json") {
				return nil
			}
			raw, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			var doc any
			if err := json.Unmarshal(raw, &doc); err != nil {
				t.Fatalf("%s is not JSON: %v", path, err)
			}
			if err := schema.Validate(doc); err != nil {
				t.Fatalf("%s fails scenario-experience-spec.schema.json: %v", path, err)
			}
			return nil
		})
		if err != nil {
			t.Fatalf("walk %s experience docs: %v", scenario, err)
		}
	}
}

func TestParseScenarioPreservesSpikeExtensions(t *testing.T) {
	report, err := ParseScenario(filepath.Join(testutil.RepoRoot(t), "scenarios", "business-health"))
	if err != nil {
		t.Fatalf("ParseScenario: %v", err)
	}
	matrix := report.Spec.Pages["matrix"]
	if _, ok := matrix.Extensions["x-spike"]; !ok {
		t.Fatalf("matrix x-spike extension was not preserved: %#v", matrix.Extensions)
	}
}

func TestParseScenarioPreservesClaimExtensions(t *testing.T) {
	report, err := ParseScenario(filepath.Join(testutil.RepoRoot(t), "scenarios", "web-console"))
	if err != nil {
		t.Fatalf("ParseScenario: %v", err)
	}
	workspace := report.Spec.Pages["workspace"]
	for _, claim := range workspace.Claims {
		if _, ok := claim.Extensions["x-display-mode"]; !ok {
			continue
		}
		var mode string
		if err := json.Unmarshal(claim.Extensions["x-display-mode"], &mode); err != nil {
			t.Fatalf("x-display-mode is not a string: %v", err)
		}
		if mode != "tabs" {
			t.Fatalf("x-display-mode = %q, want tabs", mode)
		}
		return
	}
	t.Fatalf("workspace claim-level x-display-mode extension was not preserved")
}

func TestParseScenarioComputesDepths(t *testing.T) {
	report, err := ParseScenario(filepath.Join(testutil.RepoRoot(t), "scenarios", "experience-manager"))
	if err != nil {
		t.Fatalf("ParseScenario: %v", err)
	}
	if got := report.PageDepths["studio"]; got != 4 {
		t.Fatalf("studio depth = L%d, want L4", got)
	}
	if got := report.PageDepths["findings"]; got < 3 {
		t.Fatalf("findings depth = L%d, want at least L3", got)
	}
}

func TestInvalidIndexedPathsCannotLoadOutsideDocuments(t *testing.T) {
	for _, tc := range []struct {
		name, ref string
		symlink   bool
	}{
		{name: "traversal", ref: "pages/../../outside.json"},
		{name: "symlink", ref: "pages/outside.json", symlink: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			experience := filepath.Join(root, "experience")
			testutilPath := filepath.Join(root, "outside.json")
			repocontracttest.WriteFile(t, testutilPath, `{"kind":"experience-page","schemaVersion":"1.0.0","page":{"id":"outside","title":"Outside","routes":["/"],"purpose":"A page outside the experience directory."}}`)
			index := fmt.Sprintf(`{"kind":"experience-index","contract":{"kind":"scenario-experience","schema":"scenario-experience-spec/v1"},"schemaVersion":"1.0.0","scenario":"demo","pages":[{"id":"outside","path":%q,"status":"draft"}]}`, tc.ref)
			repocontracttest.WriteFile(t, filepath.Join(experience, "index.json"), index)
			if tc.symlink {
				if err := os.MkdirAll(filepath.Join(experience, "pages"), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(testutilPath, filepath.Join(experience, "pages", "outside.json")); err != nil {
					t.Skipf("symlink unavailable: %v", err)
				}
			}
			report, err := ParseScenario(root)
			if err != nil {
				t.Fatal(err)
			}
			if !hasCode(report.Findings, CodeSchemaInvalid) || len(report.Spec.Pages) != 0 {
				t.Fatalf("invalid path loaded a page: findings=%+v pages=%+v", report.Findings, report.Spec.Pages)
			}
		})
	}
}

func TestParseScenarioParsesComponentDocuments(t *testing.T) {
	report, err := ParseScenario(filepath.Join(testutil.RepoRoot(t), "scenarios", "react-component-library"))
	if err != nil {
		t.Fatalf("ParseScenario: %v", err)
	}
	if hasCode(report.Findings, CodeVacuousContract) {
		t.Fatalf("expected canonical component documents without vacuous contract findings, got: %+v", report.Findings)
	}
	button, ok := report.Spec.Components["button"]
	if !ok {
		t.Fatalf("button component not parsed: %+v", report.Spec.Components)
	}
	if button.Kind != kindComponent || button.Component.StoryRef == "" {
		t.Fatalf("button component identity not preserved: %+v", button)
	}
	if got := report.ComponentDepths["button"]; got != 3 {
		t.Fatalf("button component depth = L%d, want L3", got)
	}
}

func TestPortableLibraryContractsIgnoreRetiredBackups(t *testing.T) {
	root := t.TempDir()
	retired := filepath.Join(root, "library", ".retired", "archive", "experience-contract.json")
	repocontracttest.WriteFile(t, retired, `{"claims":[]}`)

	var report Report
	checkPortableLibraryContracts(&report, root)
	if hasCode(report.Findings, CodeVacuousContract) {
		t.Fatalf("retired portable contracts must not enter active findings: %+v", report.Findings)
	}
}

func TestParseScenarioFindsContractViolations(t *testing.T) { // [REQ:EXPERIEN-P0-001]
	root := t.TempDir()
	scenario := filepath.Join(root, "demo")
	repocontracttest.WriteFile(t, filepath.Join(scenario, "PRD.md"), "## Operational Targets\n- [ ] OT-P0-001 | Demo | Demo target\n")
	repocontracttest.WriteFile(t, filepath.Join(scenario, "experience", "index.json"), `{
  "kind": "experience-index",
  "contract": {"kind": "scenario-experience", "schema": "scenario-experience-spec/v1"},
  "schemaVersion": "1.0.0",
  "scenario": "demo",
  "pages": [{"id":"home","path":"pages/home.json","status":"active"}],
  "journeys": [{"id":"journey","path":"journeys/journey.json","status":"active"}],
  "components": [{"id":"button","path":"components/button.json","status":"active"}]
}`)
	repocontracttest.WriteFile(t, filepath.Join(scenario, "experience", "pages", "home.json"), `{
  "kind": "experience-page",
  "schemaVersion": "1.0.0",
  "page": {"id":"home","title":"Home","routes":["/"],"purpose":"A sufficiently long purpose.","prd_refs":["OT-P9-999"]},
  "states": [{"id":"default"}],
  "elements": [{"id":"known","role":"button"}],
  "claims": [
    {"id":"bad-custom","type":"custom","statement":"This custom claim is invalid as machine.","tier":"machine","elements":["known"]},
    {"id":"missing-ref","type":"element-present","statement":"This points at a missing element.","tier":"machine","elements":["ghost"],"states":["ghost-state"]}
  ],
  "bindings": {"elements": {"ghost-binding": {"testid":"ghost"}}}
}`)
	repocontracttest.WriteFile(t, filepath.Join(scenario, "experience", "journeys", "journey.json"), `{
  "kind": "experience-journey",
  "schemaVersion": "1.0.0",
  "journey": {"id":"journey","title":"Journey","purpose":"A sufficiently long journey purpose."},
  "steps": [{"page":"home","state":"missing","intent":"A sufficiently long step intent."}]
}`)
	repocontracttest.WriteFile(t, filepath.Join(scenario, "experience", "components", "button.json"), `{
  "kind": "experience-component",
  "schemaVersion": "1.1.0",
  "component": {"id":"button","title":"Button","purpose":"A sufficiently long component purpose.","examplesRef":"../../library/components/Button/versions/1.2.0/examples.json"},
  "states": [{"id":"default","example":"ghost-example"}],
  "elements": [{"id":"known","role":"button"}],
  "claims": [
    {"id":"component-missing-ref","type":"element-present","statement":"This points at missing component refs.","tier":"machine","elements":["ghost"],"states":["ghost-state"]}
  ],
  "bindings": {"elements": {"known": {"testid":"button"}}}
}`)

	report, err := ParseScenario(scenario)
	if err != nil {
		t.Fatalf("ParseScenario: %v", err)
	}
	for _, code := range []string{CodePRDRefUnmatched, CodeTierViolation, CodeRefUnresolved, CodeBindingOrphan} {
		if !hasCode(report.Findings, code) {
			t.Fatalf("missing %s in findings: %+v", code, report.Findings)
		}
	}
	if report.ComponentDepths["button"] >= 3 {
		t.Fatalf("missing specimen cannot establish L3 component depth: %+v", report.ComponentDepths)
	}
}

func TestPortableContractAdversarialFixtures(t *testing.T) {
	cases := []struct {
		name        string
		wantCode    string
		wantVacuous bool
	}{
		{name: "vacuous-contract", wantCode: CodeVacuousContract, wantVacuous: true},
		{name: "machine-custom", wantCode: CodeTierViolation, wantVacuous: true},
		{name: "automated-tier", wantCode: CodeSchemaInvalid, wantVacuous: false},
		{name: "real-machine", wantVacuous: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join("testdata", "portable", tc.name+".json")
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			var contract portableContract
			if err := json.Unmarshal(data, &contract); err != nil {
				t.Fatal(err)
			}
			report := &Report{}
			claims := make([]Claim, 0, len(contract.Claims))
			for _, raw := range contract.Claims {
				var claim Claim
				if err := json.Unmarshal(raw, &claim); err != nil {
					t.Fatal(err)
				}
				checkClaimShape(report, path, claim)
				claims = append(claims, claim)
			}
			if tc.wantCode != "" && !hasCode(report.Findings, tc.wantCode) && !(tc.wantVacuous && hasSubstantiveClaim(claims) == false && tc.wantCode == CodeVacuousContract) {
				t.Fatalf("findings = %+v, want %s", report.Findings, tc.wantCode)
			}
			if tc.wantVacuous != !hasSubstantiveClaim(claims) {
				t.Fatalf("hasSubstantiveClaim = %v, want vacuous=%v", hasSubstantiveClaim(claims), tc.wantVacuous)
			}
			if tc.name == "real-machine" && len(report.Findings) != 0 {
				t.Fatalf("real machine fixture produced findings: %+v", report.Findings)
			}
		})
	}
}

func TestSizeParityAcceptsControlFloorAndRejectsInvalidArity(t *testing.T) {
	tests := []struct {
		name     string
		elements []string
		wantFind bool
	}{
		{name: "control floor", elements: []string{"control"}},
		{name: "explicit pair", elements: []string{"control", "peer"}},
		{name: "missing elements", wantFind: true},
		{name: "too many elements", elements: []string{"control", "peer", "third"}, wantFind: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			claim := Claim{ID: "size-check", Type: "size-parity", Statement: "The control geometry stays within the documented size contract.", Tier: "machine", Elements: tc.elements}
			report := &Report{}
			checkClaimShape(report, "experience/components/button.json", claim)
			if got := hasCode(report.Findings, CodeSchemaInvalid); got != tc.wantFind {
				t.Fatalf("schema-invalid = %v, want %v; findings = %+v", got, tc.wantFind, report.Findings)
			}
		})
	}
}

func TestPageRegionsValidateCompositionLifecycleAndBindings(t *testing.T) {
	page := PageDocument{
		Regions: []ExperienceRegion{
			{ID: "results", Purpose: "Show the query results once the data is available.", Component: ComponentReference{Local: "result-table"}, Lifecycle: RegionLifecycle{Kind: "async", States: []string{"loading", "ready", "empty", "error"}}},
			{ID: "help", Purpose: "Provide static guidance for using this page.", Component: ComponentReference{Library: &LibraryComponentRef{Component: "help-panel", Version: "1.0.0"}}, Lifecycle: RegionLifecycle{Kind: "static", States: []string{"static"}}},
		},
		Bindings: Bindings{Regions: map[string]Binding{
			"results": {TestID: "results-surface"},
			"help":    {Selector: "[data-testid=help-surface]"},
		}},
	}
	report := &Report{}
	checkPageReferences(report, "experience/pages/home.json", page, map[string]ComponentDocument{"result-table": {}})
	if len(report.Findings) != 0 {
		t.Fatalf("valid regions produced findings: %+v", report.Findings)
	}
}

func TestExperienceRegionDefaultsToRequired(t *testing.T) {
	var region ExperienceRegion
	if err := json.Unmarshal([]byte(`{"id":"results","purpose":"Show meaningful results once the data is available.","component":{"local":"result-table"},"lifecycle":{"kind":"async","states":["ready"]}}`), &region); err != nil {
		t.Fatal(err)
	}
	if !region.Required {
		t.Fatal("omitted region.required must default to true")
	}
}

func TestPageRegionsRejectUnboundAndInvalidLifecycle(t *testing.T) {
	page := PageDocument{Regions: []ExperienceRegion{{
		ID:        "results",
		Purpose:   "Show the query results once the data is available.",
		Component: ComponentReference{Local: "missing-component"},
		Lifecycle: RegionLifecycle{Kind: "static", States: []string{"ready"}},
	}}}
	report := &Report{}
	checkPageReferences(report, "experience/pages/home.json", page, nil)
	if !hasCode(report.Findings, CodeBindingOrphan) || !hasCode(report.Findings, CodeRefUnresolved) || !hasCode(report.Findings, CodeSchemaInvalid) {
		t.Fatalf("invalid region findings = %+v", report.Findings)
	}
}

func TestPinnedLibraryRegionRequiresCanonicalVersionContract(t *testing.T) {
	root := t.TempDir()
	library := filepath.Join(root, "scenarios", "react-component-library", "library", "components", "data-table", "versions", "1.2.0")
	if err := os.MkdirAll(library, 0o755); err != nil {
		t.Fatal(err)
	}
	page := PageDocument{Regions: []ExperienceRegion{{
		ID: "table", Purpose: "Show the primary data needed to complete this task.",
		Component: ComponentReference{Library: &LibraryComponentRef{Component: "data-table", Version: "1.2.0"}},
		Lifecycle: RegionLifecycle{Kind: "static", States: []string{"static"}},
	}}}
	report := &Report{}
	checkPinnedLibraryContracts(report, "experience/pages/home.json", filepath.Join(root, "scenarios", "demo"), page)
	if !hasCode(report.Findings, CodeRefUnresolved) {
		t.Fatalf("missing canonical contract finding: %+v", report.Findings)
	}
	if err := os.WriteFile(filepath.Join(library, "experience-contract.json"), []byte(`{}`), 0o600); err != nil {
		t.Fatal(err)
	}
	report = &Report{}
	checkPinnedLibraryContracts(report, "experience/pages/home.json", filepath.Join(root, "scenarios", "demo"), page)
	if len(report.Findings) != 0 {
		t.Fatalf("canonical contract should resolve pin: %+v", report.Findings)
	}
}

func TestPinnedLibraryContractResolvesPascalCaseRCLFolder(t *testing.T) {
	root := t.TempDir()
	contract := filepath.Join(root, "DataTable", "versions", "1.2.0", "experience-contract.json")
	if err := os.MkdirAll(filepath.Dir(contract), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(contract, []byte(`{}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := pinnedLibraryContractPath(root, "data-table", "1.2.0"); got != contract {
		t.Fatalf("canonical contract path = %q, want %q", got, contract)
	}
}

func TestWrapperExtensionMustRemainAdditiveToCanonicalContract(t *testing.T) {
	root := t.TempDir()
	contract := filepath.Join(root, "scenarios", "react-component-library", "library", "components", "ExperienceSurface", "versions", "1.0.0", "experience-contract.json")
	if err := os.MkdirAll(filepath.Dir(contract), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(contract, []byte(`{"component":{"id":"experience-surface"},"states":[{"id":"ready"}],"claims":[{"id":"stable-identity"}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	component := ComponentDocument{Component: ComponentIdentity{
		ID: "scenario-surface", Extends: &LibraryComponentRef{Component: "experience-surface", Version: "1.0.0"},
		Extension: &ComponentExtension{Purpose: "Add scenario-specific retry guidance around the canonical surface."},
	}}
	report := &Report{}
	checkWrapperExtension(report, "experience/components/scenario-surface.json", filepath.Join(root, "scenarios", "demo"), component)
	if len(report.Findings) != 0 {
		t.Fatalf("additive wrapper findings = %+v", report.Findings)
	}

	component.States = []ComponentState{{ID: "ready"}}
	component.Claims = []Claim{{ID: "stable-identity"}}
	report = &Report{}
	checkWrapperExtension(report, "experience/components/scenario-surface.json", filepath.Join(root, "scenarios", "demo"), component)
	if !hasCode(report.Findings, CodeSchemaInvalid) {
		t.Fatalf("wrapper override findings = %+v", report.Findings)
	}
}

func TestIndexParityFindingHasGoldenAssertion(t *testing.T) {
	root := t.TempDir()
	scenario := filepath.Join(root, "demo")
	repocontracttest.WriteFile(t, filepath.Join(scenario, "experience", "index.json"), `{
  "kind": "experience-index",
  "contract": {"kind": "scenario-experience", "schema": "scenario-experience-spec/v1"},
  "schemaVersion": "1.0.0",
  "scenario": "demo",
  "pages": [],
  "journeys": []
}`)
	repocontracttest.WriteFile(t, filepath.Join(scenario, "experience", "pages", "home.json"), `{
  "kind": "experience-page",
  "schemaVersion": "1.0.0",
  "page": {"id":"home","title":"Home","routes":["/"],"purpose":"Home page."},
  "states": [{"id":"default"}],
  "elements": [],
  "claims": [],
  "bindings": {"elements": {}}
}`)

	report, err := ParseScenario(scenario)
	if err != nil {
		t.Fatalf("ParseScenario: %v", err)
	}
	if len(report.Findings) != 1 {
		t.Fatalf("findings = %d, want 1: %+v", len(report.Findings), report.Findings)
	}
	finding := report.Findings[0]
	if finding.Code != CodeIndexParity || finding.Severity != SeverityError {
		t.Fatalf("finding = %+v, want index_parity error", finding)
	}
	if !strings.Contains(finding.Message, "not listed in index") {
		t.Fatalf("message = %q", finding.Message)
	}
}

func TestDoctrineRegistryTableMatchesAllFindingCodes(t *testing.T) {
	doc, err := os.ReadFile(filepath.Join(testutil.RepoRoot(t), "docs", "reference", "experience-alignment.md"))
	if err != nil {
		t.Fatalf("read doctrine: %v", err)
	}
	re := regexp.MustCompile("`(experience\\.[a-z_]+)`")
	got := map[string]bool{}
	inRegistry := false
	for _, line := range strings.Split(string(doc), "\n") {
		if strings.HasPrefix(line, "## The invariants") {
			inRegistry = true
			continue
		}
		if inRegistry && strings.HasPrefix(line, "## ") {
			break
		}
		if !inRegistry || !strings.HasPrefix(line, "| `experience.") {
			continue
		}
		match := re.FindStringSubmatch(line)
		if len(match) == 2 {
			got[match[1]] = true
		}
	}
	assertCodeSet(t, "doctrine registry", keys(got), AllFindingCodes)
}

func TestFindingDocsMatchAllFindingCodes(t *testing.T) {
	dir := filepath.Join(testutil.RepoRoot(t), "scenarios", "experience-manager", "docs", "findings")
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("read finding docs: %v", err)
	}
	var got []string
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".md") {
			continue
		}
		code := strings.TrimSuffix(entry.Name(), ".md")
		if strings.HasPrefix(code, "experience.") {
			got = append(got, code)
		}
	}
	assertCodeSet(t, "finding docs", got, AllFindingCodes)
}

func TestAllFindingCodesAreUnique(t *testing.T) {
	assertCodeSet(t, "all finding codes", AllFindingCodes, AllFindingCodes)
}

func TestProductionExperienceFindingLiteralsAreRegistered(t *testing.T) {
	root := filepath.Join(testutil.RepoRoot(t), "scenarios", "experience-manager", "api", "internal")
	re := regexp.MustCompile(`"((?:experience)\.[a-z_]+)"`)
	err := filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		for _, match := range re.FindAllStringSubmatch(string(data), -1) {
			if !IsFindingCode(match[1]) {
				t.Fatalf("%s contains unregistered experience finding literal %q", path, match[1])
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk production sources: %v", err)
	}
}

func TestReportAddRejectsUnregisteredFindingCode(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Fatal("Report.add accepted unregistered finding code")
		}
	}()
	var report Report
	report.add("experience.not_registered", SeverityWarning, "bad", "experience/index.json", "register the code")
}

func hasCode(findings []Finding, code string) bool {
	for _, finding := range findings {
		if finding.Code == code {
			return true
		}
	}
	return false
}

func assertCodeSet(t *testing.T, label string, got, want []string) {
	t.Helper()
	got = append([]string(nil), got...)
	want = append([]string(nil), want...)
	sort.Strings(got)
	sort.Strings(want)
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("%s codes mismatch\n got: %v\nwant: %v", label, got, want)
	}
	for i := 1; i < len(got); i++ {
		if got[i] == got[i-1] {
			t.Fatalf("%s contains duplicate code %q", label, got[i])
		}
	}
}

func keys(in map[string]bool) []string {
	out := make([]string, 0, len(in))
	for key := range in {
		out = append(out, key)
	}
	return out
}
