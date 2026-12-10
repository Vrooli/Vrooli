package studio

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"connectrpc.com/connect"

	"experience-manager/internal/authoring"
	"experience-manager/internal/reconcile"

	contractv1 "github.com/vrooli/vrooli/packages/proto/gen/go/experience-manager/v1/contract"
)

type fakeEvidenceRepository struct {
	filter reconcile.EvidenceFilter
	rows   []reconcile.Evidence
}

func (r *fakeEvidenceRepository) SaveEvidence(context.Context, reconcile.Evidence) error {
	return nil
}

func (r *fakeEvidenceRepository) ListEvidence(_ context.Context, filter reconcile.EvidenceFilter) ([]reconcile.Evidence, error) {
	r.filter = filter
	return r.rows, nil
}

func TestStartAuthoringSessionRequiresRepository(t *testing.T) {
	h := &handler{service: authoring.Service{RepoRoot: t.TempDir()}}

	_, err := h.StartAuthoringSession(context.Background(), connect.NewRequest(&contractv1.StartAuthoringSessionRequest{
		Scenario: "demo",
	}))
	if err == nil {
		t.Fatal("StartAuthoringSession succeeded without repository")
	}
	if got := connect.CodeOf(err); got != connect.CodeInternal {
		t.Fatalf("code = %s, want internal", got)
	}
}

func TestListSpecReturnsParsedPages(t *testing.T) {
	root := t.TempDir()
	scenarioDir := filepath.Join(root, "scenarios", "demo")
	writeStudioFixture(t, scenarioDir)
	h := &handler{service: authoring.Service{RepoRoot: root}}

	resp, err := h.ListSpec(context.Background(), connect.NewRequest(&contractv1.ListSpecRequest{
		Scenario: "demo",
	}))
	if err != nil {
		t.Fatalf("ListSpec: %v", err)
	}
	if resp.Msg.GetScenario() != "demo" || len(resp.Msg.GetPages()) != 1 || len(resp.Msg.GetComponents()) != 1 {
		t.Fatalf("response = %+v", resp.Msg)
	}
	source := resp.Msg.GetSourceValidation()
	if source.GetStatus() != "FAILED" || source.GetSummary() != "Checked source contract files only." || source.GetAssessment() != nil {
		t.Fatalf("source-only validation = %+v", source)
	}
	foundMissingExamples := false
	for _, finding := range source.GetReport().GetFindings() {
		if finding.GetCode() == "experience.ref_unresolved" && finding.GetLocation() == "experience/components/button.json" {
			foundMissingExamples = true
		}
	}
	if !foundMissingExamples {
		t.Fatalf("missing example should appear as a source finding: %+v", source)
	}
	page := resp.Msg.GetPages()[0]
	if page.GetId() != "home" || page.GetPath() != "pages/home.json" || page.GetStatus() != "active" {
		t.Fatalf("page = %+v", page)
	}
	component := resp.Msg.GetComponents()[0]
	if component.GetId() != "button" || component.GetPath() != "components/button.json" || component.GetStatus() != "active" {
		t.Fatalf("component = %+v", component)
	}
}

func TestListEvidenceReturnsRepositoryRows(t *testing.T) {
	root := t.TempDir()
	scenarioDir := filepath.Join(root, "scenarios", "demo")
	writeStudioFixture(t, scenarioDir)
	repo := &fakeEvidenceRepository{rows: []reconcile.Evidence{{
		ID:              "ev-1",
		Scenario:        "demo",
		PageID:          "home",
		Route:           "/",
		StateID:         "default",
		ClaimID:         "primary-present",
		ClaimType:       "element-present",
		Verdict:         "passed",
		CaptureRef:      "scenario=demo,path=/",
		AXNodeJSON:      `{"role":"button"}`,
		MeasurementJSON: `{"metric":"inline-gap","observed":2,"required":8,"unit":"px","comparator":"gte","subjects":[{"elementId":"start-icon","testId":"button-start-icon","bounds":{"x":8,"y":4,"width":16,"height":16}}]}`,
		Message:         "claim proven",
		CheckedAt:       "2026-07-05T12:00:00Z",
	}}}
	h := &handler{service: authoring.Service{RepoRoot: root, Evidence: repo}}

	resp, err := h.ListEvidence(context.Background(), connect.NewRequest(&contractv1.ListEvidenceRequest{
		Scenario:   "demo",
		Page:       "home",
		Claim:      "primary-present",
		Limit:      5,
		EvidenceId: "ev-1",
	}))
	if err != nil {
		t.Fatalf("ListEvidence: %v", err)
	}
	if repo.filter.Scenario != "demo" || repo.filter.PageID != "home" || repo.filter.ClaimID != "primary-present" || repo.filter.Limit != 5 || repo.filter.ID != "ev-1" {
		t.Fatalf("filter = %+v", repo.filter)
	}
	if len(resp.Msg.GetEvidence()) != 1 {
		t.Fatalf("evidence rows = %d", len(resp.Msg.GetEvidence()))
	}
	got := resp.Msg.GetEvidence()[0]
	if got.GetId() != "ev-1" || got.GetVerdict() != "passed" || got.GetAxNodeJson() == "" {
		t.Fatalf("evidence = %+v", got)
	}
	if got.GetMeasurement() == nil || got.GetMeasurement().GetMetric() != "inline-gap" || got.GetMeasurement().GetObserved() != 2 || len(got.GetMeasurement().GetSubjects()) != 1 || got.GetMeasurement().GetSubjects()[0].GetBounds().GetWidth() != 16 {
		t.Fatalf("measurement = %+v, want typed numeric evidence and bounds", got.GetMeasurement())
	}
}

func TestListEvidenceReturnsComponentRows(t *testing.T) {
	root := t.TempDir()
	scenarioDir := filepath.Join(root, "scenarios", "demo")
	writeStudioFixture(t, scenarioDir)
	repo := &fakeEvidenceRepository{rows: []reconcile.Evidence{{ID: "ev-component", Scenario: "demo", DocumentKind: "component", PageID: "button", ComponentID: "button", ExampleName: "primary", ClaimID: "action-present", Verdict: "passed"}}}
	h := &handler{service: authoring.Service{RepoRoot: root, Evidence: repo}}

	resp, err := h.ListEvidence(context.Background(), connect.NewRequest(&contractv1.ListEvidenceRequest{Scenario: "demo", Component: "button", Limit: 5}))
	if err != nil {
		t.Fatalf("ListEvidence: %v", err)
	}
	if repo.filter.ComponentID != "button" || repo.filter.PageID != "" {
		t.Fatalf("filter = %+v", repo.filter)
	}
	if len(resp.Msg.GetEvidence()) != 1 || resp.Msg.GetEvidence()[0].GetExampleName() != "primary" || resp.Msg.GetEvidence()[0].GetComponentId() != "button" {
		t.Fatalf("response = %+v", resp.Msg)
	}
}

func TestListEvidenceRequiresEvidenceRepository(t *testing.T) {
	h := &handler{service: authoring.Service{RepoRoot: t.TempDir()}}

	_, err := h.ListEvidence(context.Background(), connect.NewRequest(&contractv1.ListEvidenceRequest{
		Scenario: "demo",
		Page:     "home",
	}))
	if err == nil {
		t.Fatal("ListEvidence succeeded without repository")
	}
	if got := connect.CodeOf(err); got != connect.CodeInternal {
		t.Fatalf("code = %s, want internal", got)
	}
}

func TestModuleExposesStudioEndpoints(t *testing.T) {
	mod := Module(nil, t.TempDir())
	if mod.Name != "studio" {
		t.Fatalf("module name = %q", mod.Name)
	}
	if len(mod.Endpoints) != 12 {
		t.Fatalf("endpoints = %d", len(mod.Endpoints))
	}
	for _, endpoint := range mod.Endpoints {
		if endpoint.Path == "" || endpoint.Method != "POST" {
			t.Fatalf("invalid endpoint descriptor: %+v", endpoint)
		}
	}
}

func writeStudioFixture(t *testing.T, scenarioDir string) {
	t.Helper()
	files := map[string]string{
		"PRD.md": "## Operational Targets\n- [ ] OT-P0-001 | Demo | Build demo.\n",
		"experience/index.json": `{
  "kind": "experience-index",
  "contract": {"kind": "scenario-experience", "schema": "scenario-experience-spec/v1"},
  "schemaVersion": "1.0.0",
  "scenario": "demo",
  "pages": [{"id":"home","path":"pages/home.json","title":"Home","status":"active"}],
  "journeys": [],
  "components": [{"id":"button","path":"components/button.json","title":"Button","status":"active"}]
}`,
		"experience/pages/home.json": `{
  "kind": "experience-page",
  "schemaVersion": "1.0.0",
  "page": {"id":"home","title":"Home","routes":["/"],"purpose":"Home page proves studio handler mapping.","prd_refs":["OT-P0-001"]},
  "states": [{"id":"default","description":"Default state."}],
  "elements": [{"id":"primary","role":"button","name":"Primary","description":"Primary action."}],
  "claims": [{"id":"primary-present","type":"element-present","statement":"Primary action is visible.","tier":"machine","elements":["primary"],"states":["default"]}],
  "bindings": {"elements": {"primary": {"testid":"primary-action"}}}
}`,
		"experience/components/button.json": `{
  "kind": "experience-component",
  "schemaVersion": "1.1.0",
  "component": {"id":"button","title":"Button","purpose":"Button component proves studio handler mapping.","examplesRef":"../../library/components/Button/versions/1.2.0/examples.json","prd_refs":["OT-P0-001"]},
  "states": [{"id":"primary","example":"primary","description":"Primary state."}],
  "elements": [{"id":"action","role":"button","name":"Primary","description":"Button action."}],
  "claims": [{"id":"action-present","type":"element-present","statement":"Button action is visible.","tier":"machine","elements":["action"],"states":["primary"]}],
  "bindings": {"elements": {"action": {"selector":"button"}}}
}`,
	}
	for rel, content := range files {
		path := filepath.Join(scenarioDir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func TestEvidenceResponsePreservesProducerIdentity(t *testing.T) {
	const hash = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	got := protoEvidence(reconcile.Evidence{MeasurementJSON: `{"evidenceIdentity":{"contractHash":"` + hash + `","snapshotHash":"` + hash + `","evaluatorVersion":"experience-reconcile/1"}}`})
	if got.ContractHash != hash || got.SnapshotHash != hash || got.EvaluatorVersion != reconcile.EvaluatorVersion {
		t.Fatalf("producer identity missing from response: %+v", got)
	}
	legacy := protoEvidence(reconcile.Evidence{MeasurementJSON: `{}`})
	if legacy.ContractHash != "" || legacy.SnapshotHash != "" || legacy.EvaluatorVersion != "" {
		t.Fatal("legacy evidence was assigned invented identity")
	}
}
