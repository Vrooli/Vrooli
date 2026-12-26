package httpserver

import (
	"encoding/json"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"test-genie/internal/execution"
	"test-genie/internal/orchestrator"
	"test-genie/internal/orchestrator/applicability"
	"test-genie/internal/orchestrator/phases"

	"github.com/gorilla/mux"
)

func TestHandleListPhases(t *testing.T) {
	tmp := t.TempDir()
	if spec, ok := phases.NewDefaultCatalog(time.Minute).Lookup("structure"); !ok || spec.Determinism.Default != "file-determined" {
		t.Fatalf("default catalog determinism = %#v, ok=%t", spec.Determinism, ok)
	}
	orchestratorSvc, err := orchestrator.NewSuiteOrchestrator(tmp)
	if err != nil {
		t.Fatalf("failed to initialize orchestrator: %v", err)
	}
	server := &Server{
		config:       Config{Port: "0", ServiceName: "Test Genie API"},
		router:       mux.NewRouter(),
		phaseCatalog: orchestratorSvc,
		logger:       log.New(io.Discard, "", 0),
	}
	server.setupRoutes()

	req := httptest.NewRequest(http.MethodGet, "/api/v1/phases", nil)
	rec := httptest.NewRecorder()
	server.router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected status 200, got %d", rec.Code)
	}
	body := rec.Body.String()
	var payload struct {
		Items []orchestrator.PhaseDescriptor `json:"items"`
		Count int                            `json:"count"`
	}
	if err := json.Unmarshal([]byte(body), &payload); err != nil {
		t.Fatalf("failed to decode response: %v", err)
	}
	if payload.Count == 0 || len(payload.Items) == 0 {
		t.Fatalf("expected phase descriptors in response")
	}
	var structure *orchestrator.PhaseDescriptor
	for i := range payload.Items {
		if payload.Items[i].Name == "structure" {
			structure = &payload.Items[i]
			break
		}
	}
	if structure == nil || structure.Determinism.Default != "file-determined" || len(structure.Determinism.Inputs) == 0 {
		t.Fatalf("phase list omitted determinism projection: %#v", structure)
	}

	aliasReq := httptest.NewRequest(http.MethodGet, "/api/v1/phases/settings", nil)
	aliasRec := httptest.NewRecorder()
	server.router.ServeHTTP(aliasRec, aliasReq)
	if aliasRec.Code != rec.Code || aliasRec.Body.String() != body {
		t.Fatalf("phase settings alias response differs: status=%d body=%s", aliasRec.Code, aliasRec.Body.String())
	}
}

func TestHandleInspectPhase(t *testing.T) {
	tmp := t.TempDir()
	orchestratorSvc, err := orchestrator.NewSuiteOrchestrator(tmp)
	if err != nil {
		t.Fatalf("failed to initialize orchestrator: %v", err)
	}
	server := &Server{
		config:       Config{Port: "0", ServiceName: "Test Genie API"},
		router:       mux.NewRouter(),
		phaseCatalog: orchestratorSvc,
		logger:       log.New(io.Discard, "", 0),
	}
	server.setupRoutes()

	req := httptest.NewRequest(http.MethodGet, "/api/v1/phases/unit", nil)
	rec := httptest.NewRecorder()
	server.router.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected status 200, got %d: %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"provider":"unit-health"`) {
		t.Fatalf("expected provider metadata in response, got %s", rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"policy"`) || !strings.Contains(rec.Body.String(), `"runnability"`) {
		t.Fatalf("expected policy and runnability metadata in response, got %s", rec.Body.String())
	}
	for _, want := range []string{`"descriptorPath"`, `"docPath"`, `"freshnessRequirement"`, `"phaseClass"`, `"runtimeClass"`, `"dimensions"`} {
		if !strings.Contains(rec.Body.String(), want) {
			t.Fatalf("expected %s metadata in response, got %s", want, rec.Body.String())
		}
	}
}

func TestHandlePreviewPhaseApplicabilityFiltersPhase(t *testing.T) {
	planner := &fakeExecutionPlanner{
		result: &execution.ExecutionPlanPreview{
			ScenarioName: "demo",
			Phases: []execution.PlannedPhase{{
				Name:                "unit",
				Provider:            "unit-health",
				DocPath:             "scenarios/test-genie/docs/phases/unit/README.md",
				PhaseClass:          "runtime",
				RuntimeClass:        "execution",
				ApplicabilityStatus: applicability.StatusApplies,
			}},
			NotApplicablePhases: []execution.PlannedPhase{{
				Name:                "search",
				Provider:            "search-hub",
				DocPath:             "scenarios/test-genie/docs/phases/search/README.md",
				PhaseClass:          "quality",
				RuntimeClass:        "static",
				ApplicabilityStatus: applicability.StatusNotApplicable,
				ApplicabilityReasons: []applicability.Reason{{
					Code:    "applicability.default_not_applicable",
					Message: "phase does not apply by default",
				}},
			}},
		},
	}
	server := &Server{
		config:           Config{Port: "0", ServiceName: "Test Genie API"},
		executionPlanner: planner,
		logger:           log.New(io.Discard, "", 0),
	}

	req := httptest.NewRequest(http.MethodGet, "/api/v1/phases/applicability?target=demo&phase=search", nil)
	rec := httptest.NewRecorder()
	server.handlePreviewPhaseApplicability(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected status 200, got %d: %s", rec.Code, rec.Body.String())
	}
	if planner.lastRequest.ScenarioName != "demo" || len(planner.lastRequest.Phases) != 0 {
		t.Fatalf("expected full target preview without explicit phase selection, got %#v", planner.lastRequest)
	}
	if !strings.Contains(rec.Body.String(), `"status":"not_applicable"`) {
		t.Fatalf("expected not applicable status, got %s", rec.Body.String())
	}
	for _, want := range []string{`"provider":"search-hub"`, `"docPath"`, `"phaseClass":"quality"`, `"runtimeClass":"static"`} {
		if !strings.Contains(rec.Body.String(), want) {
			t.Fatalf("expected %s in applicability preview, got %s", want, rec.Body.String())
		}
	}
}

func TestHandlePreviewPhaseApplicabilityRetainsOmittedPhase(t *testing.T) {
	server := &Server{executionPlanner: &fakeExecutionPlanner{result: &execution.ExecutionPlanPreview{
		OmittedPhases: []execution.PlannedPhase{{Name: "performance", ApplicabilityStatus: applicability.StatusApplies,
			SelectionStatus: "omitted", OmissionReasons: []string{"fleet_default_disabled"}}},
	}}}
	for _, filter := range []string{"", "&phase=performance"} {
		rec := httptest.NewRecorder()
		server.handlePreviewPhaseApplicability(rec, httptest.NewRequest(http.MethodGet, "/api/v1/phases/applicability?target=demo"+filter, nil))
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"selectionStatus":"omitted"`) ||
			!strings.Contains(rec.Body.String(), `"fleet_default_disabled"`) {
			t.Fatalf("filter %q: status=%d payload=%s", filter, rec.Code, rec.Body.String())
		}
	}
}

type recordingPhaseSettings struct {
	phaseCatalog
	saves []orchestrator.PhaseToggleConfig
}

func (*recordingPhaseSettings) DescribePhases() []phases.Descriptor {
	return []phases.Descriptor{{Name: "unit"}}
}

func (catalog *recordingPhaseSettings) SaveGlobalPhaseToggles(cfg orchestrator.PhaseToggleConfig) (orchestrator.PhaseToggleConfig, error) {
	catalog.saves = append(catalog.saves, cfg)
	return cfg, nil
}

func TestHandleUpdatePhaseSettingsRejectsInvalidReplacement(t *testing.T) {
	catalog := &recordingPhaseSettings{}
	server := &Server{phaseCatalog: catalog}
	for _, body := range []string{
		`{}`, `{"phases":null}`, `{"phase":{"unit":{"disabled":true}}}`,
		`{"phases":{"unit":{"disabled":true},"typo":{"disabled":true}}}`,
		`{"phases":{"unit":{"disabled":true},"UNIT":{"disabled":false}}}`, `{"phases":{"unit":null}}`,
		`{"phases":{"unit":{"reason":"missing boolean"}}}`, `{"phases":{"unit":{"disabled":null}}}`,
		`{"phases":{"unit":{"disabld":true}}}`, `{"phases":{}} {}`,
	} {
		rec := httptest.NewRecorder()
		server.handleUpdatePhaseSettings(rec, httptest.NewRequest(http.MethodPut, "/api/v1/phases/settings", strings.NewReader(body)))
		if rec.Code != http.StatusBadRequest || len(catalog.saves) != 0 {
			t.Fatalf("body %s: status=%d saves=%+v", body, rec.Code, catalog.saves)
		}
	}
	for _, body := range []string{`{"phases":{" UNIT ":{"disabled":true}}}`, `{"phases":{}}`} {
		rec := httptest.NewRecorder()
		server.handleUpdatePhaseSettings(rec, httptest.NewRequest(http.MethodPut, "/api/v1/phases/settings", strings.NewReader(body)))
		if rec.Code != http.StatusOK {
			t.Fatalf("body %s: status=%d response=%s", body, rec.Code, rec.Body.String())
		}
	}
	if len(catalog.saves) != 2 || !catalog.saves[0].Phases["unit"].Disabled || len(catalog.saves[1].Phases) != 0 {
		t.Fatalf("valid replacement was not stored as requested: %+v", catalog.saves)
	}
}
