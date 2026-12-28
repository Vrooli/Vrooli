package releases

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gorilla/mux"
	instancev1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/instance"
	"google.golang.org/protobuf/encoding/protojson"
)

// Keep the original order and Bridge identity visible during retirement.
type admittedRental struct{ *rentalReadback }

func (a admittedRental) VerifyCloudComputeAdmission(_ context.Context, quoteKey, instance string) error {
	if quoteKey == "" || instance != "cm-fixture-1" {
		return errors.New("wrong admission target")
	}
	a.admissions.Add(1)
	return nil
}

func (a admittedRental) AcquireCloudCompute(ctx context.Context, req CloudAcquireRequest) (*CloudAcquireResult, error) {
	result, err := a.rentalReadback.AcquireCloudCompute(ctx, req)
	if err != nil || a.reads.Load() <= 3 {
		return result, err
	}
	if !req.ObserveOnly || !req.ReceiptExpected {
		return nil, errors.New("retirement must only read the saved order")
	}
	live := new(instancev1.GetAcquireReceiptResponse)
	if err := protojson.Unmarshal(result.Receipt, live); err != nil {
		return nil, err
	}
	live.Instance.BridgeMachineId = "machine-198.51.100.1"
	result.Receipt, err = protojson.Marshal(live)
	return result, err
}

func stoppedDispatch(t *testing.T, mutate func(*DeployResult), wantStage string) (*SQLRepository, *Handler, *releaseConsumerFixture, string) {
	t.Helper()
	owner := admittedRental{&rentalReadback{expiry: time.Now().UTC().Add(time.Hour)}}
	repo, h, id := startRentalReadback(t, owner)
	rentalReadbackSnapshot(t, repo, id, "enrolling")
	resumeRentalReadback(t, h, id)
	snapshot := rentalReadbackSnapshot(t, repo, id, "enrolling")
	result := &DeployResult{Status: "blocked", ReleaseID: snapshot.ReleaseID, CloudDispatchRefusal: &CloudDispatchRefusal{
		OperationID: id, InstanceID: snapshot.CloudComputeManagerInstanceID, TargetKey: "machine:machine-198.51.100.1",
	}, Steps: []Step{{Status: "failed", Name: "Deploy cloud target", Error: "current release authorization failed before cloud deployment: approval lapsed"}}}
	if mutate != nil {
		mutate(result)
	}
	h.orch = &mockOrch{result: result}
	cm := &releaseConsumerFixture{result: retirementResponse(t, id, instancev1.ReleaseState_RELEASE_STATE_RELEASED)}
	h.WithCloudComputeReleaser(cm)
	resumeRentalReadback(t, h, id)
	saved := rentalReadbackSnapshot(t, repo, id, wantStage)
	if owner.enrollments.Load() != 3 || owner.admissions.Load() != 1 || saved.CloudTargetID != "machine:machine-198.51.100.1" || len(saved.CloudEnrollmentReceipt) == 0 {
		t.Fatal("missing ready server at deployment admission")
	}
	return repo, h, cm, id
}

func TestCloudDispatchRefusalPermitsConfirmedRetirement(t *testing.T) {
	repo, h, cm, id := stoppedDispatch(t, nil, deploymentUnsent)
	ctx := t.Context()
	// Restart over the exact persisted worker history and invalidate approval.
	h.repo = NewSQLRepository(repo.db)
	h.WithReadinessLookup(func(context.Context, string) (*ReadinessApproval, error) { return nil, nil })
	w := httptest.NewRecorder()
	h.ResumeCloudOperation(w, mux.SetURLVars(httptest.NewRequest(http.MethodPost, "/", nil), map[string]string{"operation_id": id}))
	if w.Code != http.StatusConflict {
		t.Fatalf("unexpected replay %d %s", w.Code, w.Body)
	}
	retirementCall(t, h, id, "", 409)
	h.WithRecoveryAuthorization(func(context.Context) error { return errors.New("missing decision") })
	retirementCall(t, h, id, "?intent=cancel-reservation", 401)
	if cm.calls != 0 {
		t.Fatal("retired without a separate decision")
	}
	h.WithRecoveryAuthorization(func(context.Context) error { return nil })
	op := retirementCall(t, h, id, "?intent=cancel-reservation", 200)
	assertRetiredAfterRefusal(t, op, cm)
	retirementCall(t, h, id, "?intent=cancel-reservation", 200)
	if cm.calls != 1 || h.cloudComputeAcquirer.(admittedRental).reads.Load() != 4 {
		t.Fatal("expected one read-only server confirmation and one retirement")
	}
	tx, err := repo.db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if pending, err := outstandingStagingOrder(ctx, tx, "next-review"); err != nil || pending != "" {
		t.Fatal("released server still blocks a newly reviewed order", err)
	}
}

func assertRetiredAfterRefusal(t *testing.T, op *Operation, cm *releaseConsumerFixture) {
	t.Helper()
	if op.Status != OperationCanceled || op.ActiveStage != reservationCanceled || op.CloudTeardownReceipt.State != "released" || op.CloudStep != nil {
		t.Fatal("unused deployment did not retire")
	}
	if !cm.request.AllowRelease || cm.request.IdempotencyKey != "dm-release:"+op.ID || cm.calls != 1 {
		t.Fatal("expected one request for the exact reservation")
	}
}

func TestCloudDispatchRefusalRequiresExactProof(t *testing.T) {
	for name, change := range map[string]func(*DeployResult){
		"same message only": func(result *DeployResult) { result.CloudDispatchRefusal = nil },
		"other target":      func(result *DeployResult) { result.CloudDispatchRefusal.TargetKey = "other" },
		"other rental":      func(result *DeployResult) { result.CloudDispatchRefusal.InstanceID = "other" },
		"other operation":   func(result *DeployResult) { result.CloudDispatchRefusal.OperationID = "other" },
		"other release":     func(result *DeployResult) { result.ReleaseID = "other" },
		"owner deployment":  func(result *DeployResult) { result.CloudDeploymentID = "assigned" },
		"generic failure":   func(result *DeployResult) { result.Status = "failed" },
	} {
		t.Run(name, func(t *testing.T) {
			_, h, cm, id := stoppedDispatch(t, change, "orchestrate")
			retirementCall(t, h, id, "?intent=cancel-reservation", 409)
			if cm.calls != 0 {
				t.Fatal("retired on an unrelated or ambiguous result")
			}
		})
	}
}

func TestCloudDispatchRefusalProtectsInterruptedDeployment(t *testing.T) {
	for name, statement := range map[string]string{
		"lost proof":            `DELETE FROM release_operation_events WHERE operation_id=? AND active_stage='deployment-unsent'`,
		"different worker":      `UPDATE release_operation_events SET fence=fence+1 WHERE operation_id=? AND active_stage='deployment-unsent'`,
		"prior orchestration":   `INSERT INTO release_operation_events(event_id,operation_id,fence,status,active_stage) VALUES('older',?,1,'running','orchestrate')`,
		"reconciliation needed": `INSERT INTO release_operation_events(event_id,operation_id,fence,status,active_stage) VALUES('resume',?,1,'ambiguous','reconcile')`,
		"cloud intent":          `INSERT INTO release_operation_cloud_steps(operation_id,fence,request_key,request_digest,state) VALUES(?,1,'key','digest','intent')`,
		"deployed":              `UPDATE releases SET deployment_id='assigned' WHERE id=(SELECT release_id FROM release_operations WHERE id=?)`,
	} {
		t.Run(name, func(t *testing.T) {
			repo, h, cm, id := stoppedDispatch(t, nil, deploymentUnsent)
			if _, err := repo.db.ExecContext(t.Context(), statement, id); err != nil {
				t.Fatal(err)
			}
			retirementCall(t, h, id, "?intent=cancel-reservation", 409)
			op, err := repo.GetOperation(t.Context(), id)
			if err != nil || op.Status != OperationFailed || cm.calls != 0 {
				t.Fatal("accepted an uncertain deployment")
			}
		})
	}
}
