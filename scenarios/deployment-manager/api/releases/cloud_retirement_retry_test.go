package releases

import (
	"context"
	"errors"
	"testing"

	instancev1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/instance"
)

func TestRetirementRetryAfterDiscoveryFailure(t *testing.T) {
	cm := &releaseConsumerFixture{err: errors.New("owner discovery unavailable")}
	h, _, id := stoppedReservation(t, cm)
	retirementCall(t, h, id, "?intent=retry", 409)
	initial := retirementCall(t, h, id, "?intent=cancel-reservation", 200)
	if initial.CloudTeardownReceipt.State != "ambiguous" || len(initial.CloudTeardownReceipt.OwnerReceipt) != 0 {
		t.Fatal("discovery failure claimed an owner receipt")
	}
	target := cm.request
	cm.err = ErrRetirementMissing
	for _, query := range []string{"?intent=check", "?intent=cancel-reservation", ""} {
		retirementCall(t, h, id, query, 409)
		if cm.request.AllowRelease {
			t.Fatal("ordinary request reauthorized a release")
		}
	}
	h.WithRecoveryAuthorization(func(context.Context) error { return context.Canceled })
	retirementCall(t, h, id, "?intent=retry", 401)
	if cm.calls != 4 {
		t.Fatal("retry was not independently authorized")
	}
	h.WithRecoveryAuthorization(func(context.Context) error { return nil })
	confirmSameRetirement(t, h, id, cm, target)
}

func confirmSameRetirement(t *testing.T, h *Handler, id string, cm *releaseConsumerFixture, target CloudReleaseRequest) {
	t.Helper()
	cm.result = retirementResponse(t, id, instancev1.ReleaseState_RELEASE_STATE_RELEASED)
	cm.err = nil
	before := cm.calls
	op := retirementCall(t, h, id, "?intent=retry", 200)
	if !cm.request.AllowRelease || cm.request != target || op.CloudTeardownReceipt.State != "released" || cm.calls != before+1 {
		t.Fatalf("wrong retry target: %+v, expected %+v", cm.request, target)
	}
	retirementCall(t, h, id, "?intent=retry", 200)
	if cm.calls != before+1 {
		t.Fatal("terminal replay contacted Compute Manager")
	}
}

func TestRetirementRetryAfterSavingIntent(t *testing.T) {
	cm := &releaseConsumerFixture{}
	h, _, id := stoppedReservation(t, cm)
	h.WithCloudComputeReleaser(nil)
	op := retirementCall(t, h, id, "?intent=cancel-reservation", 200)
	if op.CloudTeardownReceipt.State != "pending" || cm.calls != 0 {
		t.Fatal("expected a durable intent without owner contact")
	}
	h.WithCloudComputeReleaser(cm)
	confirmSameRetirement(t, h, id, cm, CloudReleaseRequest{AllowRelease: true, IdempotencyKey: "dm-release:" + id, InstanceID: "cm-fixture-1", Provider: "hetzner", ProviderInstanceID: "hetzner-server-fixture-1"})
}

func TestRetirementRetryRejectsExistingOwnerProof(t *testing.T) {
	for _, state := range []instancev1.ReleaseState{instancev1.ReleaseState_RELEASE_STATE_PENDING, instancev1.ReleaseState_RELEASE_STATE_AMBIGUOUS} {
		cm := &releaseConsumerFixture{}
		h, _, id := stoppedReservation(t, cm)
		cm.result = retirementResponse(t, id, state)
		saved := retirementCall(t, h, id, "?intent=cancel-reservation", 200)
		retirementCall(t, h, id, "?intent=retry", 409)
		if cm.calls != 1 {
			t.Fatal("retry attempted despite owner receipt")
		}
		read := retirementCall(t, h, id, "?intent=check", 200)
		if !sameCloudTeardownReceipt(saved.CloudTeardownReceipt, read.CloudTeardownReceipt) || cm.request.AllowRelease {
			t.Fatal("the owner receipt changed or a lookup authorized release")
		}
	}
}

func TestRetirementRetryProtectsChangedTarget(t *testing.T) {
	for _, change := range []string{
		`UPDATE release_operations SET request_snapshot=json_set(request_snapshot,'$.cloud_teardown_receipt.compute_manager_instance_id','other') WHERE id=?`,
		`UPDATE release_operations SET request_snapshot=json_set(request_snapshot,'$.cloud_teardown_receipt.teardown_idempotency_key','other') WHERE id=?`,
		`INSERT INTO release_operation_cloud_steps (operation_id,fence,request_key,request_digest,state) VALUES (?,1,'step','digest','intent')`,
		`UPDATE releases SET deployment_id='active' WHERE id=(SELECT release_id FROM release_operations WHERE id=?)`,
	} {
		cm := &releaseConsumerFixture{err: context.DeadlineExceeded}
		h, repo, id := stoppedReservation(t, cm)
		retirementCall(t, h, id, "?intent=cancel-reservation", 200)
		if _, err := repo.db.ExecContext(context.Background(), change, id); err != nil {
			t.Fatal(err)
		}
		retirementCall(t, h, id, "?intent=retry", 409)
		if cm.calls != 1 {
			t.Fatal("retry reached owner with a changed target")
		}
	}
}
