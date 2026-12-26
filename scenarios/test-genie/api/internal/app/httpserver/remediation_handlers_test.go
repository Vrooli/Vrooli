package httpserver

import (
	"context"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/mux"
	"test-genie/internal/orchestrator"
	"test-genie/internal/remediation"
	sharedartifacts "test-genie/internal/shared/artifacts"
	sharedruns "test-genie/internal/shared/runs"

	architecturev1 "github.com/vrooli/vrooli/packages/proto/gen/go/architecture/v1"
	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
)

type remediationStub struct{}

func (remediationStub) Create(context.Context, remediation.Plan, []string, []string, string) (remediation.Job, error) {
	return remediation.Job{}, nil
}

func (remediationStub) Get(context.Context, string) (remediation.Job, error) {
	return remediation.Job{}, remediation.ErrNotFound
}
func (remediationStub) List(context.Context, string, int) ([]remediation.Job, error) { return nil, nil }
func (remediationStub) Cancel(context.Context, string) (remediation.Job, error) {
	return remediation.Job{}, nil
}

func (remediationStub) PrepareLaunch(context.Context, string, string) (remediation.Job, error) {
	return remediation.Job{}, nil
}

func (remediationStub) RetryLaunch(context.Context, string) (remediation.Job, error) {
	return remediation.Job{}, nil
}

func (remediationStub) RecordLaunchFailure(context.Context, string, string) (remediation.Job, error) {
	return remediation.Job{}, nil
}

func (remediationStub) MarkRunning(context.Context, string, remediation.Attribution) (remediation.Job, error) {
	return remediation.Job{}, nil
}

func (remediationStub) MarkAgentCompleted(context.Context, string, string) (remediation.Job, error) {
	return remediation.Job{}, nil
}

func (remediationStub) StartVerification(context.Context, string, remediation.Verification) (remediation.Job, error) {
	return remediation.Job{}, nil
}

func (remediationStub) ReserveVerification(context.Context, string) (remediation.Job, error) {
	return remediation.Job{}, nil
}

func (remediationStub) SetVerificationRun(context.Context, string, remediation.Verification) (remediation.Job, error) {
	return remediation.Job{}, nil
}

func (remediationStub) ReleaseVerificationReservation(context.Context, string) (remediation.Job, error) {
	return remediation.Job{}, nil
}

func (remediationStub) CompleteVerification(context.Context, string, remediation.Verification, remediation.FindingDelta, remediation.RequirementDelta, string) (remediation.Job, error) {
	return remediation.Job{}, nil
}

func (remediationStub) Fail(context.Context, string, string) (remediation.Job, error) {
	return remediation.Job{}, nil
}

type launcherStub struct{}

func (launcherStub) Launch(context.Context, remediation.Job, string) (remediation.Attribution, error) {
	return remediation.Attribution{}, nil
}
func (launcherStub) Cancel(context.Context, remediation.Job) error { return nil }

func TestCreateRemediationJobRejectsGenericAgentPayload(t *testing.T) {
	server := &Server{remediationService: remediationStub{}, remediationLauncher: launcherStub{}}
	req := httptest.NewRequest(http.MethodPost, "/api/v1/scenarios/demo/remediation/jobs", strings.NewReader(`{"sourceExecutionId":"00000000-0000-0000-0000-000000000001","findingIds":["afid:1"],"roleRef":"developer","prompts":["write tests"],"networkEnabled":true}`))
	res := httptest.NewRecorder()
	server.handleCreateRemediationJob(res, req)
	if res.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want %d: %s", res.Code, http.StatusBadRequest, res.Body.String())
	}
	if !strings.Contains(res.Body.String(), "unsupported remediation payload") {
		t.Fatalf("response = %s", res.Body.String())
	}
}

func TestGetRemediationPlanFiltersByTriageStatus(t *testing.T) {
	server, executionID := remediationPlanQueryServer(t)

	response := httptest.NewRecorder()
	server.router.ServeHTTP(response, planQueryRequest(executionID, "unbound"))
	if response.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", response.Code, response.Body.String())
	}
	var plan remediation.Plan
	if err := json.Unmarshal(response.Body.Bytes(), &plan); err != nil {
		t.Fatalf("decode plan: %v", err)
	}
	if len(plan.Findings) != 1 || plan.Findings[0].StableID != "afid:unbound" || plan.Findings[0].Triage.Status != remediation.TriageStatusUnbound {
		t.Fatalf("filtered plan findings = %+v, want only explicit unbound finding", plan.Findings)
	}

	invalid := httptest.NewRecorder()
	server.router.ServeHTTP(invalid, planQueryRequest(executionID, "not-a-status"))
	if invalid.Code != http.StatusBadRequest {
		t.Fatalf("invalid triage_status = %d, want 400: %s", invalid.Code, invalid.Body.String())
	}
}

func remediationPlanQueryServer(t *testing.T) (*Server, uuid.UUID) {
	t.Helper()
	root := t.TempDir()
	scenarioDir := filepath.Join(root, "demo")
	runID := "run-triage-query"
	executionID := uuid.MustParse("00000000-0000-0000-0000-000000000001")
	if err := os.MkdirAll(filepath.Join(scenarioDir, "requirements"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(scenarioDir, "requirements", "index.json"), []byte(`{"requirements":[],"imports":[]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	findingsPath := sharedartifacts.RunFindingsArtifactPath(scenarioDir, runID)
	if err := os.MkdirAll(filepath.Dir(findingsPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(findingsPath, []byte(`{"phases":[]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	snapshot, err := sharedruns.NewDescriptorSnapshot([]sharedruns.PhaseDescriptorSnapshot{{Phase: "unit"}})
	if err != nil {
		t.Fatal(err)
	}
	if err := sharedruns.WriteDescriptorSnapshot(scenarioDir, runID, snapshot); err != nil {
		t.Fatal(err)
	}
	result := &orchestrator.SuiteExecutionResult{
		ExecutionID: executionID, RunID: runID, ScenarioName: "demo", CompletedAt: time.Now().UTC(),
		Phases: []orchestrator.PhaseExecutionResult{{
			Name: "unit", Status: "failed",
			Findings: []*architecturev1.ArchitectureFinding{
				{StableId: "afid:unbound", Code: "explicit.unbound"},
				{StableId: "afid:unknown", Code: "legacy.unknown"},
			},
			Assessment: &commonv1.MaturityAssessment{Findings: []*commonv1.AssessmentFinding{
				{Code: "explicit.unbound", Maturity: &commonv1.FindingMaturity{TriageBinding: &commonv1.FindingTriageBinding{SchemaVersion: remediation.TriageBindingV1}}},
			}},
		}},
	}
	server := &Server{
		router:           mux.NewRouter(),
		executionHistory: &fakeExecutionHistory{getResult: result},
		scenarios:        &stubScenarioDirectory{scenarioRoot: root},
		logger:           log.New(io.Discard, "", 0),
	}
	server.setupRoutes()
	return server, executionID
}

func planQueryRequest(executionID uuid.UUID, status string) *http.Request {
	return httptest.NewRequest(http.MethodGet, "/api/v1/scenarios/demo/remediation/plans/"+executionID.String()+"?triage_status="+status, nil)
}
