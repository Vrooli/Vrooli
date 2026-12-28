package releases

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/gorilla/mux"
)

type resumableOperationRepoFake struct {
	*mockRepo
	mu        sync.Mutex
	operation *Operation
	step      *CloudStep
}

func (f *resumableOperationRepoFake) GetOperation(context.Context, string) (*Operation, error) {
	// Match the SQL repository: the HTTP response owns its snapshot even
	// when the resumed worker immediately records a new stage.
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.operation == nil {
		return nil, nil
	}
	snapshot := *f.operation
	return &snapshot, nil
}
func (f *resumableOperationRepoFake) GetCloudStep(context.Context, string) (*CloudStep, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.step == nil {
		return nil, nil
	}
	step := *f.step
	return &step, nil
}
func (f *resumableOperationRepoFake) RecordCloudStep(_ context.Context, step CloudStep) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.step = &step
	return nil
}
func (f *resumableOperationRepoFake) AcquireOperationLease(_ context.Context, operationID, owner string, _ time.Duration) (*OperationLease, bool, error) {
	return &OperationLease{OperationID: operationID, Owner: owner, Fence: 8, ExpiresAt: time.Now().Add(time.Minute)}, true, nil
}
func (f *resumableOperationRepoFake) ReleaseOperationLease(context.Context, *OperationLease) error {
	return nil
}
func (f *resumableOperationRepoFake) UpdateOperationFenced(_ context.Context, _ *OperationLease, status, stage, message string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.operation.Status, f.operation.ActiveStage, f.operation.Error = status, stage, message
	return nil
}
func (f *resumableOperationRepoFake) AppendOperationEvent(context.Context, *OperationLease, string, string, string) error {
	return nil
}

type resumeOperationOrchFake struct{ called chan DeployRequest }

func (f resumeOperationOrchFake) RunDeploy(_ context.Context, request DeployRequest) (*DeployResult, error) {
	f.called <- request
	return &DeployResult{Status: "failed"}, nil
}

func TestResumeCloudOperationReattachesSavedRequest(t *testing.T) {
	base := newMockRepo()
	request := DeployRequest{ProfileID: "web-console/staging", ReleaseID: "rel-resume", CandidateID: "candidate-1", DestinationRevisionID: "destination-1", CloudSpendQuoteIdempotencyKey: "quote-1", CloudComputeManagerInstanceID: "cm-1", CloudManifest: json.RawMessage(`{"scenario":{"id":"demo"},"target":{"vps":{"compute_manager_instance_id":"cm-1"}}}`)}
	snapshot, err := snapshotForDeployRequest(request)
	if err != nil {
		t.Fatal(err)
	}
	base.store[request.ReleaseID] = &Release{ID: request.ReleaseID, ProfileID: request.ProfileID, Status: StatusFailed}
	repo := &resumableOperationRepoFake{mockRepo: base, operation: &Operation{ID: "release-op-rel-resume", ReleaseID: request.ReleaseID, ProfileID: request.ProfileID, Status: OperationFailed, RequestSnapshot: snapshot}, step: &CloudStep{OperationID: "release-op-rel-resume", RequestKey: "dm-cloud:release-op-rel-resume", RequestDigest: "sha256:request", State: "operation_admitted", DeploymentID: "dep-1", OwnerOperationID: "s2c-op-1"}}
	orch := resumeOperationOrchFake{called: make(chan DeployRequest, 1)}
	handler := NewHandler(repo, nil, nil, orch, nil).WithExecutionAuthorization(func(context.Context) error { return nil }).WithCloudComputeAdmissionVerifier(&cloudComputeAdmissionFixture{})
	req := mux.SetURLVars(httptest.NewRequest(http.MethodPost, "/api/v1/release-operations/release-op-rel-resume/resume-cloud", nil), map[string]string{"operation_id": repo.operation.ID})
	response := httptest.NewRecorder()
	handler.ResumeCloudOperation(response, req)
	if response.Code != http.StatusAccepted {
		t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
	}
	select {
	case resumed := <-orch.called:
		if resumed.OperationID != repo.operation.ID || resumed.ReleaseID != request.ReleaseID || resumed.CloudBundleSHA256 != request.CloudBundleSHA256 {
			t.Fatalf("resumed request identity = %+v", resumed)
		}
	case <-time.After(time.Second):
		t.Fatal("durable cloud operation was not resumed")
	}
}

func TestResumeCloudOperationRefusesAfterDownstreamStart(t *testing.T) {
	base := newMockRepo()
	base.store["rel-downstream"] = &Release{ID: "rel-downstream", ProfileID: "p1", Status: StatusAmbiguous}
	repo := &resumableOperationRepoFake{mockRepo: base, operation: &Operation{ID: "release-op-rel-downstream", ReleaseID: "rel-downstream", ProfileID: "p1", Status: OperationAmbiguous}, step: &CloudStep{OperationID: "release-op-rel-downstream", State: "downstream_started"}}
	orch := resumeOperationOrchFake{called: make(chan DeployRequest, 1)}
	handler := NewHandler(repo, nil, nil, orch, nil).WithExecutionAuthorization(func(context.Context) error { return nil })
	req := mux.SetURLVars(httptest.NewRequest(http.MethodPost, "/api/v1/release-operations/op-downstream/resume-cloud", nil), map[string]string{"operation_id": repo.operation.ID})
	response := httptest.NewRecorder()
	handler.ResumeCloudOperation(response, req)
	if response.Code != http.StatusConflict {
		t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
	}
	select {
	case <-orch.called:
		t.Fatal("downstream release was replayed")
	default:
	}
}

type verifyOnlyOrchFake struct {
	runCalls, verifyCalls int
	request               DeployRequest
}

func (f *verifyOnlyOrchFake) RunDeploy(context.Context, DeployRequest) (*DeployResult, error) {
	f.runCalls++
	return nil, errors.New("full release replay is forbidden")
}
func (f *verifyOnlyOrchFake) ResumeCloudVerification(_ context.Context, request DeployRequest) (*CloudStep, error) {
	f.verifyCalls++
	f.request = request
	return &CloudStep{OperationID: request.OperationID, RequestKey: "dm-cloud:" + request.OperationID, RequestDigest: "sha256:request", State: "verification_passed", VerificationState: "passed", VerificationKey: CloudVerificationIdempotencyKey(request.OperationID)}, nil
}

func TestResumeCloudVerificationUsesOnlyReadOnlyOrchestratorPath(t *testing.T) {
	const releaseID = "rel-verify-only"
	base := newMockRepo()
	base.store[releaseID] = &Release{ID: releaseID, ProfileID: "web-console/staging", Status: StatusFailed}
	request := DeployRequest{ProfileID: "web-console/staging", ReleaseID: releaseID, CloudManifest: json.RawMessage(`{"scenario":{"id":"demo"}}`), CloudBundleSHA256: "sha256:bundle", CloudComputeManagerInstanceID: "cm-instance-1"}
	snapshot, err := snapshotForDeployRequest(request)
	if err != nil {
		t.Fatal(err)
	}
	operationID := operationIDForRelease(releaseID)
	step := &CloudStep{OperationID: operationID, RequestKey: "dm-cloud:" + operationID, RequestDigest: "sha256:request", State: "downstream_started", DeploymentID: "dep-1", Receipt: json.RawMessage(`{"deployment_id":"dep-1"}`)}
	repo := &resumableOperationRepoFake{mockRepo: base, operation: &Operation{ID: operationID, ReleaseID: releaseID, ProfileID: request.ProfileID, Status: OperationFailed, RequestSnapshot: snapshot}, step: step}
	orch := &verifyOnlyOrchFake{}
	handler := NewHandler(repo, nil, nil, orch, nil).WithExecutionAuthorization(func(context.Context) error { return nil })
	req := mux.SetURLVars(httptest.NewRequest(http.MethodPost, "/api/v1/release-operations/"+operationID+"/resume-cloud-verification", nil), map[string]string{"operation_id": operationID})
	response := httptest.NewRecorder()
	handler.ResumeCloudVerification(response, req)
	if response.Code != http.StatusOK || orch.verifyCalls != 1 || orch.runCalls != 0 || orch.request.OperationID != operationID || orch.request.CloudComputeManagerInstanceID != "cm-instance-1" || repo.operation.Status != OperationFailed {
		t.Fatalf("status=%d verify=%d run=%d request=%+v op=%+v body=%s", response.Code, orch.verifyCalls, orch.runCalls, orch.request, repo.operation, response.Body.String())
	}
}

func TestResumeCloudVerificationRefusesTerminalEvidenceAndPromotedExecution(t *testing.T) {
	const releaseID = "r"
	req := DeployRequest{ProfileID: "p", ReleaseID: releaseID, ReadinessReviewKey: "review", CloudManifest: json.RawMessage(`{"scenario":{"id":"web-console"}}`)}
	snapshot, err := snapshotForDeployRequest(req)
	if err != nil {
		t.Fatal(err)
	}
	base := newMockRepo()
	base.store[releaseID] = &Release{ID: releaseID, ProfileID: req.ProfileID, Status: StatusFailed, ReadinessReviewKey: req.ReadinessReviewKey}
	id := operationIDForRelease(releaseID)
	step := &CloudStep{OperationID: id, RequestKey: "dm-cloud:" + id, RequestDigest: "request", DeploymentID: "east", Receipt: json.RawMessage(`{"deployment_id":"east"}`)}
	repo := &resumableOperationRepoFake{mockRepo: base, operation: &Operation{ID: id, ReleaseID: releaseID, ProfileID: req.ProfileID, RequestSnapshot: snapshot}, step: step}
	orch := &verifyOnlyOrchFake{}
	now := time.Now()
	handler := NewHandler(repo, nil, nil, orch, nil).
		WithExecutionAuthorization(func(context.Context) error { return nil }).
		WithReadinessLookup(func(context.Context, string) (*ReadinessApproval, error) {
			return &ReadinessApproval{Key: req.ReadinessReviewKey, ProfileID: req.ProfileID, Status: "promoted", ApprovedAt: &now}, nil
		})
	for _, tc := range []struct {
		op, step, service, journey string
		want                       int
	}{
		{OperationComplete, "downstream_started", "", "", http.StatusConflict},
		{OperationFailed, "recovery_decision_required", "failed", "", http.StatusConflict},
		{OperationFailed, "verification_passed", "passed", "passed", http.StatusConflict},
		{OperationAmbiguous, "verification_pending", "pending", "", http.StatusPreconditionFailed},
	} {
		repo.operation.Status = tc.op
		step.State, step.VerificationState, step.TargetVerificationState = tc.step, tc.service, tc.journey
		response := httptest.NewRecorder()
		handler.ResumeCloudVerification(response, mux.SetURLVars(httptest.NewRequest(http.MethodPost, "/", nil), map[string]string{"operation_id": id}))
		if response.Code != tc.want || orch.verifyCalls != 0 || orch.runCalls != 0 {
			t.Fatalf("op=%s step=%s status=%d verify=%d deploy=%d", tc.op, tc.step, response.Code, orch.verifyCalls, orch.runCalls)
		}
	}
}
