package releases

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gorilla/mux"
	instancev1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/instance"
)

// Lose a later lookup while enrollment is pending, after the first receipt
// has been committed. Only the explicit read-only path can reach the owner.
type enrollmentLookup struct {
	rentalReadback
	resumeError error
	checks      atomic.Int32
	orders      atomic.Int32
	answer      string
}

func (o *enrollmentLookup) AcquireCloudCompute(ctx context.Context, req CloudAcquireRequest) (*CloudAcquireResult, error) {
	if !req.ReceiptExpected {
		o.orders.Add(1)
		return o.rentalReadback.AcquireCloudCompute(ctx, req)
	}
	if !req.ObserveOnly {
		return nil, o.resumeError
	}
	lease, ok := operationLeaseFromContext(ctx)
	if !ok || req.IdempotencyKey != "dm-acquire:"+lease.OperationID || req.AuthorizationCheck != nil {
		return nil, errors.New("lookup needs the original key, current lease and no dispatch authority")
	}
	o.checks.Add(1)
	switch o.answer {
	case "outage":
		return nil, ErrCloudAcquireAmbiguous
	case "refusal":
		return nil, refusedPurchase(req)
	case "absent":
		return nil, nil
	}
	return o.rentalReadback.AcquireCloudCompute(ctx, req)
}

func serverOrderCall(t *testing.T, fn http.HandlerFunc, id string, status int) {
	t.Helper()
	w := httptest.NewRecorder()
	fn(w, mux.SetURLVars(httptest.NewRequest(http.MethodPost, "/", nil), map[string]string{"operation_id": id}))
	if w.Code != status {
		t.Fatalf("got %d, want %d: %s", w.Code, status, w.Body)
	}
}

func startEnrollmentLookup(t *testing.T, stage string) (*enrollmentLookup, *SQLRepository, *Handler, string) {
	t.Helper()
	owner := &enrollmentLookup{resumeError: ErrCloudAcquireAmbiguous}
	owner.expiry = time.Now().UTC().Add(time.Hour)
	if stage == "acquire-blocked" {
		owner.resumeError = errors.New("no owner reply")
	}
	repo, h, id := startRentalReadback(t, owner)
	rentalReadbackSnapshot(t, repo, id, "enrolling")
	resumeRentalReadback(t, h, id)
	rentalReadbackSnapshot(t, repo, id, stage)
	return owner, repo, h, id
}

func changeOrderEvidence(h *Handler) {
	approval := h.readiness
	h.WithReadinessLookup(func(ctx context.Context, key string) (*ReadinessApproval, error) {
		result, err := approval(ctx, key)
		result.EvidenceSetDigest = "sha256:refreshed"
		return result, err
	})
}

func TestSavedOrderAfterEnrollmentLookupFailure(t *testing.T) {
	for _, stage := range []string{"acquire-reconcile", "acquire-blocked"} {
		t.Run(stage, func(t *testing.T) {
			owner, repo, h, id := startEnrollmentLookup(t, stage)
			saved := rentalReadbackSnapshot(t, repo, id, stage)
			changeOrderEvidence(h)
			cm := &releaseConsumerFixture{result: retirementResponse(t, id, instancev1.ReleaseState_RELEASE_STATE_RELEASED)}
			h.WithCloudComputeReleaser(cm)
			retirementCall(t, h, id, "?intent=cancel-reservation", 409)
			serverOrderCall(t, h.CheckStagingOrder, id, 200)
			actual := rentalReadbackSnapshot(t, repo, id, reservationConfirmed)
			if !reflect.DeepEqual(saved, actual) || owner.checks.Load() != 1 || cm.calls != 0 {
				t.Fatal("check changed the receipt, enrollment, or server")
			}
			serverOrderCall(t, h.ResumeCloudOperation, id, 412)
			beginNextOrder(t, repo, false)
			retired := retirementCall(t, h, id, "?intent=cancel-reservation", 200)
			owner.assertOnlyReservationRetired(t, cm, retired, saved.CloudComputeManagerInstanceID)
			if h.orch.(*mockOrch).called != 0 {
				t.Fatal("checking or retiring an order authorized deployment")
			}
			beginNextOrder(t, repo, true)
		})
	}
}

func (o *enrollmentLookup) assertOnlyReservationRetired(t *testing.T, cm *releaseConsumerFixture, retired *Operation, server string) {
	t.Helper()
	if retired.Status != OperationCanceled || retired.CloudTeardownReceipt.State != "released" || cm.calls != 1 || cm.request.InstanceID != server {
		t.Fatal("failed to retire the original reservation")
	}
	if o.checks.Load() != 2 || o.orders.Load() != 1 || o.enrollments.Load() != 1 || o.admissions.Load() != 0 {
		t.Fatal("expected one original purchase and enrollment, two read-only checks and no deployment")
	}
}

func TestSavedOrderInterruptedLookup(t *testing.T) {
	owner, repo, h, id := startEnrollmentLookup(t, "acquire-reconcile")
	cm := &releaseConsumerFixture{result: retirementResponse(t, id, instancev1.ReleaseState_RELEASE_STATE_RELEASED)}
	h.WithCloudComputeReleaser(cm)
	changeOrderEvidence(h)
	restarted := restartStaging(t, h, repo, id, "acquire-reconcile")
	if restarted.ActiveStage != "acquire-reconcile" || owner.checks.Load() != 0 || cm.calls != 0 {
		t.Fatal("restart should preserve the need for a fresh owner lookup")
	}
	serverOrderCall(t, h.CheckStagingOrder, id, 200)
	retired := retirementCall(t, h, id, "?intent=cancel-reservation", 200)
	owner.assertOnlyReservationRetired(t, cm, retired, "cm-fixture-1")
}

func TestSavedOrderLostTwice(t *testing.T) {
	_, repo, h, id := startEnrollmentLookup(t, "acquire-reconcile")
	serverOrderCall(t, h.CheckStagingOrder, id, 200)
	resumeRentalReadback(t, h, id)
	rentalReadbackSnapshot(t, repo, id, "acquire-reconcile")
	serverOrderCall(t, h.CheckStagingOrder, id, 200)
	var events int
	if err := repo.db.QueryRowContext(t.Context(), "SELECT count(*) FROM release_operation_events WHERE operation_id=? AND active_stage=? AND status='ambiguous'", id, reservationConfirmed).Scan(&events); err != nil || events != 2 {
		t.Fatalf("two independent confirmations need distinct audit events, got %d: %v", events, err)
	}
}

func TestSavedOrderFromBeforeExplicitPlans(t *testing.T) {
	cm := &releaseConsumerFixture{}
	h, repo, id := stoppedReservation(t, cm)
	if _, err := repo.db.ExecContext(t.Context(), "UPDATE release_operations SET request_snapshot=json_remove(request_snapshot,'$.cloud_acquire_plan') WHERE id=?", id); err != nil {
		t.Fatal(err)
	}
	cm.result = retirementResponse(t, id, instancev1.ReleaseState_RELEASE_STATE_RELEASED)
	operation := retirementCall(t, h, id, "?intent=cancel-reservation", 200)
	if operation.CloudTeardownReceipt.State != "released" || cm.calls != 1 || cm.request.InstanceID != "cm-fixture-1" {
		t.Fatal("could not retire the verified legacy reservation")
	}
}

func TestSavedOrderRequiresOwnerAtCheckAndAtCancellation(t *testing.T) {
	owner, repo, h, id := startEnrollmentLookup(t, "acquire-reconcile")
	cm := &releaseConsumerFixture{}
	h.WithCloudComputeReleaser(cm)
	for _, stage := range []string{"acquire-reconcile", reservationConfirmed} {
		before := settledOrder(t, repo, id, stage)
		for _, reply := range []string{"outage", "absent", "refusal", "changed provider server"} {
			owner.answer, owner.wrongServer = reply, reply == "changed provider server"
			if stage == reservationConfirmed {
				retirementCall(t, h, id, "?intent=cancel-reservation", 409)
			} else {
				serverOrderCall(t, h.CheckStagingOrder, id, 409)
			}
			after := settledOrder(t, repo, id, stage)
			if !bytes.Equal(before.RequestSnapshot, after.RequestSnapshot) || cm.calls != 0 {
				t.Fatalf("%s %s changed the order or authorized retirement", stage, reply)
			}
			beginNextOrder(t, repo, false)
		}
		owner.answer, owner.wrongServer = "", false
		serverOrderCall(t, h.CheckStagingOrder, id, 200)
	}
	if owner.checks.Load() != 9 || owner.orders.Load() != 1 {
		t.Fatal("each attempt must use a fresh lookup except replay after confirmation")
	}
}

func TestSavedOrderRejectsPriorDeployment(t *testing.T) {
	for name, statement := range map[string]string{
		"assigned":        "UPDATE releases SET deployment_id='live' WHERE id=(SELECT release_id FROM release_operations WHERE id=?)",
		"intent":          "INSERT INTO release_operation_cloud_steps(operation_id,fence,request_key,request_digest,state) VALUES (?,1,'key','digest','intent')",
		"orchestrated":    "INSERT INTO release_operation_events(event_id,operation_id,fence,status,active_stage) VALUES ('prior',?,1,'running','orchestrate')",
		"uncertain":       "INSERT INTO release_operation_events(event_id,operation_id,fence,status,active_stage) VALUES ('prior',?,1,'ambiguous','reconcile')",
		"altered receipt": "UPDATE release_operations SET request_snapshot=json_set(request_snapshot,'$.cloud_acquire_receipt.source_receipt_fingerprint','other') WHERE id=?",
	} {
		t.Run(name, func(t *testing.T) {
			_, repo, h, id := startEnrollmentLookup(t, "acquire-reconcile")
			cm := &releaseConsumerFixture{}
			h.WithCloudComputeReleaser(cm)
			if _, err := repo.db.ExecContext(t.Context(), statement, id); err != nil {
				t.Fatal(err)
			}
			before := settledOrder(t, repo, id, "acquire-reconcile")
			serverOrderCall(t, h.CheckStagingOrder, id, 409)
			retirementCall(t, h, id, "?intent=cancel-reservation", 409)
			after := settledOrder(t, repo, id, "acquire-reconcile")
			if !bytes.Equal(before.RequestSnapshot, after.RequestSnapshot) || cm.calls != 0 {
				t.Fatal("a protected order was changed")
			}
		})
	}
}
