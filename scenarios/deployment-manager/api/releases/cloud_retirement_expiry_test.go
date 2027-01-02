package releases

import (
	"context"
	instancev1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/instance"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/types/known/timestamppb"
	"testing"
	"time"
)

func expiredOrderReadback(id string, purchase *instancev1.GetAcquireReceiptResponse) *endedOrder {
	i := purchase.Instance
	i.State = instancev1.InstanceState_INSTANCE_STATE_DESTROYED
	i.RemainingSeconds = 0
	i.DestroyedAt = timestamppb.Now()
	i.ExpiresAt = i.DestroyedAt
	return &endedOrder{id: id, original: purchase, release: &instancev1.ReleaseReceipt{
		InstanceId: i.Id, Provider: i.Provider, ProviderInstanceId: i.ProviderInstanceId,
		Owner: "deployment-manager", Action: "release", State: instancev1.ReleaseState_RELEASE_STATE_RELEASED,
		CreatedAt: i.DestroyedAt, UpdatedAt: i.DestroyedAt,
	}}
}

func TestTerminalRetirementPendingEnrollment(t *testing.T) {
	active := &rentalReadback{expiry: time.Now().UTC().Add(time.Hour)}
	repo, h, id := startRentalReadback(t, active)
	saved := rentalReadbackSnapshot(t, repo, id, "enrolling")
	original, err := saved.acquisitionSource(id)
	if err != nil {
		t.Fatal(err)
	}
	owner := expiredOrderReadback(id, original)
	cm := &releaseConsumerFixture{result: retirementResponse(t, id, instancev1.ReleaseState_RELEASE_STATE_RELEASED)}
	h.WithCloudComputeAcquirer(owner).WithCloudComputeReleaser(cm).WithRecoveryAuthorization(func(context.Context) error { return nil })
	changeOrderEvidence(h)
	serverOrderCall(t, h.ResumeCloudOperation, id, 412)
	retirementCall(t, h, id, "?intent=cancel-reservation", 409)
	beginNextOrder(t, repo, false)
	closed := retirementCall(t, h, id, importQuery, 200)
	if closed.Status != OperationCanceled || closed.ActiveStage != reservationRetired || closed.CloudTeardownReceipt.State != "released" || closed.CloudStep != nil {
		t.Fatal("expired reservation was not closed as unused")
	}
	h.WithCloudComputeAcquirer(nil)
	retirementCall(t, h, id, importQuery, 200)
	retirementCall(t, h, id, "?intent=retry", 200)
	serverOrderCall(t, h.ResumeCloudOperation, id, 409)
	if cm.calls != 0 || owner.reads != 2 || active.enrollments.Load() != 1 {
		t.Fatal("retirement must only observe the server")
	}
	beginNextOrder(t, repo, true)
}

func recoveredExpiredOrder(t *testing.T, p *lostPurchase) *endedOrder {
	t.Helper()
	key := "dm-acquire:" + p.id
	receipt := fixtureAcquireResult(DeployRequest{CloudAcquireIdempotencyKey: key})
	purchase := new(instancev1.GetAcquireReceiptResponse)
	if err := protojson.Unmarshal(receipt.Receipt, purchase); err != nil {
		t.Fatal(err)
	}
	purchase.Instance.SpendIdempotencyKey = key
	purchase.SpendReceipt.RequestState = "fulfilled"
	owner := expiredOrderReadback(p.id, purchase)
	p.answer = owner.AcquireCloudCompute
	return owner
}

func TestTerminalRetirementFirstReadAfterExpiry(t *testing.T) {
	p := losePurchase(t)
	owner := recoveredExpiredOrder(t, p)
	// A missing receipt cannot turn a destroyed server into a live reservation.
	receipt := owner.release
	owner.release = nil
	p.call(p.h.CheckStagingOrder, 409)
	owner.release = receipt
	got := p.call(p.h.CheckStagingOrder, 200)
	if got.ActiveStage != reservationEnded || got.CloudTeardownReceipt != nil || got.CloudAcquireReceipt == nil {
		t.Fatal("lookup alone must leave retirement unconfirmed")
	}
	p.call(p.h.CheckStagingOrder, 200)
	p.changed.Store(false)
	p.call(p.h.ResumeCloudOperation, 409)
	retirementCall(t, p.h, p.id, "?intent=cancel-reservation", 409)
	p.onlyLookups(2)
	beginNextOrder(t, p.repo, false)
	// A new end time would break the link to the first observed purchase.
	prior := owner.original.Instance.DestroyedAt
	owner.original.Instance.DestroyedAt = timestamppb.Now()
	retirementCall(t, p.h, p.id, importQuery, 409)
	beginNextOrder(t, p.repo, false)
	owner.original.Instance.DestroyedAt = prior
	closed := retirementCall(t, p.h, p.id, importQuery, 200)
	if closed.ActiveStage != reservationRetired || closed.Status != OperationCanceled {
		t.Fatal("verified order still awaits retirement")
	}
	p.onlyLookups(4)
	beginNextOrder(t, p.repo, true)
}
