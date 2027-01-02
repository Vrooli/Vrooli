package releases

import (
	"context"
	"testing"

	instancev1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/instance"
)

func TestStagingOrderRestartPreservesRefusal(t *testing.T) {
	p := losePurchase(t)
	p.answer = func(_ context.Context, req CloudAcquireRequest) (*CloudAcquireResult, error) {
		return nil, refusedPurchase(req)
	}
	p.call(p.h.CheckStagingOrder, 200)
	op := restartStaging(t, p.h, p.repo, p.id, "acquire")
	if op.ActiveStage != refusedStage || op.Status != OperationFailed {
		t.Fatalf("lost refusal: %s %s", op.ActiveStage, op.Status)
	}
	p.onlyLookups(1)
	beginNextOrder(t, p.repo, true)
}

func restartStaging(t *testing.T, h *Handler, repo *SQLRepository, id, stage string) *Operation {
	t.Helper()
	ctx := t.Context()
	op, err := repo.GetOperation(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if err := repo.UpdateStatus(ctx, op.ReleaseID, StatusPending); err != nil {
		t.Fatal(err)
	}
	if err := repo.UpdateOperation(ctx, id, OperationRunning, stage, ""); err != nil {
		t.Fatal(err)
	}
	if err := h.ResumeOperations(ctx); err != nil {
		t.Fatal(err)
	}
	recovered, err := repo.GetOperation(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	return recovered
}

func TestStagingOrderRestartPreservesReservation(t *testing.T) {
	for _, stage := range []string{"acquire", "acquire-complete", "enrolling", "ready", "awaiting_enrollment", "enrollment-reconcile", "cloud_admission"} {
		t.Run(stage, func(t *testing.T) {
			cm := &releaseConsumerFixture{}
			h, repo, id := stoppedReservation(t, cm)
			op := restartStaging(t, h, repo, id, stage)
			if cm.calls != 0 || op.Status != OperationAmbiguous {
				t.Fatalf("automatic dispatch or wrong status: calls=%d status=%s", cm.calls, op.Status)
			}
			if op.ActiveStage != reservationConfirmed {
				t.Fatalf("lost reservation: %s %s", op.ActiveStage, op.Error)
			}
			cm.result = retirementResponse(t, id, instancev1.ReleaseState_RELEASE_STATE_RELEASED)
			retirementCall(t, h, id, "?intent=cancel-reservation", 200)
			if cm.calls != 1 || cm.request.IdempotencyKey != "dm-release:"+id {
				t.Fatal("wrong retirement after restart")
			}
		})
	}
}

func TestStagingOrderRestartProtectsUnknownDispatch(t *testing.T) {
	for _, stage := range []string{"orchestrate", "reconcile-cloud", "verify-cloud", "unknown-handoff"} {
		t.Run(stage, func(t *testing.T) {
			cm := &releaseConsumerFixture{}
			h, repo, id := stoppedReservation(t, cm)
			op := restartStaging(t, h, repo, id, stage)
			if op.Status != OperationAmbiguous || op.ActiveStage != "reconcile" {
				t.Fatalf("deployment treated as a reservation: %s %s", op.Status, op.ActiveStage)
			}
			serverOrderCall(t, h.CheckStagingOrder, id, 409)
			retirementCall(t, h, id, "?intent=cancel-reservation", 409)
			if cm.calls != 0 {
				t.Fatal("deployment could be retired as a reservation")
			}
		})
	}
}
