package server

import (
	"context"
	"errors"
	"testing"
	"time"

	"connectrpc.com/connect"
	"deployment-manager/releases"
	instancev1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/instance"
	"google.golang.org/protobuf/proto"
)

type savedOrderOwner struct {
	computeAdmissionFixture
	order *instancev1.GetAcquireReceiptResponse
}

func (s *savedOrderOwner) GetAcquireReceipt(_ context.Context, req *connect.Request[instancev1.GetAcquireReceiptRequest]) (*connect.Response[instancev1.GetAcquireReceiptResponse], error) {
	if req.Msg.GetIdempotencyKey() != s.order.GetSpendReceipt().GetIdempotencyKey() {
		return nil, connect.NewError(connect.CodeNotFound, nil)
	}
	return connect.NewResponse(s.order), nil
}

func savedOrder(t *testing.T) (*savedOrderOwner, releases.CloudAcquirePlan) {
	t.Helper()
	plan, err := releases.A2CloudAcquirePlan("nbg1", "dm-acquire:release-op-test")
	if err != nil {
		t.Fatal(err)
	}
	fixture, now := newAcquireCMFixture()
	// The order was approved. Its historical price can no longer authorize deployment.
	quote := approvedAcquireReceipt(plan.AcquireIdempotencyKey, fixture.instance.Id, now.Add(-10*time.Minute))
	quote.RequestState = "fulfilled"
	server := fixture.instance
	server.SpendIdempotencyKey = quote.IdempotencyKey
	server.ProviderInstanceId = "server-1"
	server.RemainingSeconds = 3000
	source := &instancev1.GetAcquireReceiptResponse{State: "acquired", Instance: server, SpendReceipt: quote}
	return &savedOrderOwner{computeAdmissionFixture: computeAdmissionFixture{quote: proto.CloneOf(quote), instance: proto.CloneOf(server)}, order: source}, plan
}

func TestCheckStagingOrderReadOnlyOwner(t *testing.T) {
	owner, plan := savedOrder(t)
	owner.instance.RemainingSeconds--
	order, err := readStagingOrder(t.Context(), owner, plan)
	if err != nil || order.InstanceID != owner.instance.Id || owner.instanceCalls != 1 || owner.quoteCalls != 1 {
		t.Fatalf("order=%v error=%v", order, err)
	}
	for label, alter := range map[string]func(*savedOrderOwner){
		"wrong offer":      func(o *savedOrderOwner) { o.order.SpendReceipt.OfferId = "cx33-nbg1"; o.quote.OfferId = "cx33-nbg1" },
		"missing validity": func(o *savedOrderOwner) { o.order.SpendReceipt.ExpiresAt = nil; o.quote.ExpiresAt = nil },
		"another server":   func(o *savedOrderOwner) { o.instance.ProviderInstanceId = "server-2" },
		"another price":    func(o *savedOrderOwner) { o.quote.TotalMinorPerMonth++ },
		"same server but different key": func(o *savedOrderOwner) {
			o.order.Instance.SpendIdempotencyKey = "other"
			o.instance.SpendIdempotencyKey = "other"
		},
		"owner does not have the original key": func(o *savedOrderOwner) { o.order.SpendReceipt.IdempotencyKey = "other" },
		"request not fulfilled": func(o *savedOrderOwner) {
			o.quote.RequestState = "pending"
			o.order.SpendReceipt.RequestState = "pending"
		},
	} {
		t.Run(label, func(t *testing.T) {
			o, plan := savedOrder(t)
			alter(o)
			if _, err := readStagingOrder(t.Context(), o, plan); err == nil {
				t.Fatal("accepted a conflicting answer")
			}
		})
	}
}

func TestCheckStagingOrderOwnerRefusal(t *testing.T) {
	owner, plan := savedOrder(t)
	owner.order.State = "blocked"
	owner.order.Instance = nil
	owner.order.SpendReceipt.RequestState = "refused"
	owner.order.SpendReceipt.InstanceId = ""
	var refusal *releases.CloudOrderRefusal
	if _, err := readStagingOrder(t.Context(), owner, plan); !errors.Is(err, releases.ErrCloudAcquireAmbiguous) {
		t.Fatal("a conflicting receipt settled an order")
	}
	owner.quote = proto.CloneOf(owner.order.SpendReceipt)
	_, err := readStagingOrder(t.Context(), owner, plan)
	if !errors.As(err, &refusal) || len(refusal.Receipt) == 0 || owner.instanceCalls != 0 {
		t.Fatalf("expected refusal before target lookup, got %v", err)
	}
}
