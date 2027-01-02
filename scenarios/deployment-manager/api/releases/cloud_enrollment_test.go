package releases

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gorilla/mux"
)

func TestAcquireCloudComputeWaitsForPersistedEnrollmentReadiness(t *testing.T) {
	for _, tc := range []struct {
		name, state, stage string
		err                error
	}{
		{name: "awaiting enrollment", state: "awaiting_enrollment", stage: "awaiting_enrollment", err: ErrCloudEnrollmentPending},
		{name: "enrolling", state: "enrolling", stage: "enrolling", err: ErrCloudEnrollmentInProgress},
		{name: "ambiguous readback", state: "ambiguous", stage: "enrollment-reconcile", err: ErrCloudEnrollmentAmbiguous},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db, repo := newAcquireSQLRepo(t)
			defer db.Close()
			ctx := context.Background()
			request := acquireDeployRequest()
			seedAcquireOperation(t, ctx, repo, request)
			lease, acquired, err := repo.AcquireOperationLease(ctx, operationIDForRelease(request.ReleaseID), "worker-enrollment-test", time.Minute)
			if err != nil || !acquired {
				t.Fatalf("lease acquired=%v err=%v", acquired, err)
			}
			ctx = WithOperationLease(ctx, lease.OperationID, lease.Owner, lease.Fence)
			acquirer := &acquireFixture{repo: repo, result: fixtureAcquireResult(request)}
			enroller := &enrollFixture{repo: repo, result: fixtureEnrollmentResult(tc.state), err: tc.err}
			orch := &acquireOrchestrator{repo: repo}
			h := NewHandler(repo, nil, nil, orch, nil).WithCloudComputeAdmissionVerifier(alwaysCloudAdmission{}).WithCloudComputeAcquirer(acquirer).WithCloudComputeEnroller(enroller).WithDurableOperations(true)
			h.executeReleaseWithLease(ctx, operationIDForRelease(request.ReleaseID), request.ReleaseID, "", request, nil)
			op, err := repo.GetOperation(ctx, operationIDForRelease(request.ReleaseID))
			if err != nil {
				t.Fatal(err)
			}
			var snap durableDeployRequest
			if err := json.Unmarshal(op.RequestSnapshot, &snap); err != nil {
				t.Fatal(err)
			}
			if op.Status != OperationAmbiguous || op.ActiveStage != tc.stage || orch.calls != 0 || snap.CloudComputeManagerInstanceID != "cm-fixture-1" || len(snap.CloudEnrollmentReceipt) == 0 || enroller.calls != 1 {
				t.Fatalf("operation=%+v target=%q orchestrator=%d enrollment=%d", op, snap.CloudComputeManagerInstanceID, orch.calls, enroller.calls)
			}
		})
	}
}

func TestResumePendingEnrollmentReusesAcquisitionAndEnrollmentKeys(t *testing.T) {
	base := newMockRepo()
	request := acquireDeployRequest()
	request.CloudComputeManagerInstanceID = "cm-fixture-1"
	request.CloudSpendQuoteIdempotencyKey = request.CloudAcquireIdempotencyKey
	request.CloudManifest, _ = bindCloudManifestInstance(request.CloudManifest, "cm-fixture-1")
	request.CloudAcquireReceipt, _ = newCloudAcquireReceipt(operationIDForRelease(request.ReleaseID), request, fixtureAcquireResult(request).Receipt, time.Date(2026, 11, 24, 12, 0, 0, 0, time.UTC))
	snapshot, err := snapshotForDeployRequest(request)
	if err != nil {
		t.Fatal(err)
	}
	base.store[request.ReleaseID] = &Release{ID: request.ReleaseID, ProfileID: request.ProfileID, Status: StatusAmbiguous}
	repo := &resumableOperationRepoFake{mockRepo: base, operation: &Operation{ID: operationIDForRelease(request.ReleaseID), ReleaseID: request.ReleaseID, ProfileID: request.ProfileID, Status: OperationAmbiguous, ActiveStage: "awaiting_enrollment", RequestSnapshot: snapshot}}
	acquirer := &resumeAcquireFixture{result: fixtureAcquireResult(request)}
	enroller := &resumeEnrollmentFixture{repo: repo, result: fixtureEnrollmentResult("ready")}
	orch := &resumeReadyOrchestrator{called: make(chan DeployRequest, 1)}
	h := NewHandler(repo, nil, nil, orch, nil).WithExecutionAuthorization(func(context.Context) error { return nil }).WithCloudComputeAdmissionVerifier(alwaysCloudAdmission{}).WithCloudComputeAcquirer(acquirer).WithCloudComputeEnroller(enroller).WithDurableOperations(true)
	req := mux.SetURLVars(httptest.NewRequest(http.MethodPost, "/api/v1/release-operations/"+repo.operation.ID+"/resume-cloud", nil), map[string]string{"operation_id": repo.operation.ID})
	response := httptest.NewRecorder()
	h.ResumeCloudOperation(response, req)
	if response.Code != http.StatusAccepted {
		t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
	}
	select {
	case got := <-orch.called:
		if got.CloudAcquireIdempotencyKey != request.CloudAcquireIdempotencyKey || got.CloudEnrollmentIdempotencyKey != request.CloudEnrollmentIdempotencyKey || got.CloudComputeManagerInstanceID != request.CloudComputeManagerInstanceID {
			t.Fatalf("resumed request=%+v", got)
		}
	case <-time.After(time.Second):
		t.Fatalf("resume did not pass the saved target to downstream; operation=%+v", repo.operation)
	}
}

type resumeEnrollmentFixture struct {
	repo   *resumableOperationRepoFake
	result *CloudEnrollmentResult
}

func (f *resumeEnrollmentFixture) EnrollCloudCompute(ctx context.Context, request CloudEnrollmentRequest) (*CloudEnrollmentResult, error) {
	if request.IdempotencyKey != "dm-enroll:release-op-release-acquire" || request.AcquisitionIdempotencyKey != "dm-acquire:release-op-release-acquire" || request.InstanceID != "cm-fixture-1" {
		return nil, errors.New("resume changed enrollment identity")
	}
	var snap durableDeployRequest
	if json.Unmarshal(f.repo.operation.RequestSnapshot, &snap) != nil || snap.CloudComputeManagerInstanceID != request.InstanceID {
		return nil, errors.New("resume enrolled before restoring exact target")
	}
	return f.result, nil
}

type resumeAcquireFixture struct{ result *CloudAcquireResult }

func (f *resumeAcquireFixture) AcquireCloudCompute(_ context.Context, request CloudAcquireRequest) (*CloudAcquireResult, error) {
	if request.IdempotencyKey != f.result.QuoteIdempotencyKey {
		return nil, errors.New("resume changed acquisition key")
	}
	return f.result, nil
}

type resumeReadyOrchestrator struct{ called chan DeployRequest }

func (f *resumeReadyOrchestrator) RunDeploy(_ context.Context, request DeployRequest) (*DeployResult, error) {
	f.called <- request
	return &DeployResult{Status: "complete"}, nil
}
