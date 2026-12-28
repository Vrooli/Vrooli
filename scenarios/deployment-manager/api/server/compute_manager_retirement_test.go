package server

import (
	"context"
	"testing"

	"connectrpc.com/connect"
	instancev1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/instance"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
)

type expiredOwner struct {
	*savedOrderOwner
	release *instancev1.ReleaseReceipt
}

func (o *expiredOwner) GetInstance(ctx context.Context, req *connect.Request[instancev1.GetInstanceRequest]) (*connect.Response[instancev1.GetInstanceResponse], error) {
	result, err := o.computeAdmissionFixture.GetInstance(ctx, req)
	if err == nil {
		result.Msg.ReleaseReceipt = o.release
	}
	return result, err
}

func TestTerminalRetirementReadsTheOwnerEnd(t *testing.T) {
	owner, plan := savedOrder(t)
	owner.instance.State = instancev1.InstanceState_INSTANCE_STATE_DESTROYED
	owner.instance.RemainingSeconds = 0
	owner.instance.DestroyedAt = timestamppb.Now()
	owner.order.Instance = proto.CloneOf(owner.instance)
	end := &instancev1.ReleaseReceipt{InstanceId: owner.instance.Id, Provider: owner.instance.Provider, ProviderInstanceId: owner.instance.ProviderInstanceId, Action: "release", Owner: "deployment-manager", State: instancev1.ReleaseState_RELEASE_STATE_RELEASED}
	reader := &expiredOwner{owner, end}
	order, err := readStagingOrder(t.Context(), reader, plan)
	if err != nil || owner.quoteCalls != 1 || owner.instanceCalls != 1 {
		t.Fatalf("expected one order, price and server read, got %v", err)
	}
	var observed instancev1.ReleaseReceipt
	if protojson.Unmarshal(order.InstanceRelease, &observed) != nil || !proto.Equal(&observed, end) {
		t.Fatal("GetInstance release receipt altered or caller key invented")
	}
	owner.instance.RemainingSeconds = 90
	if _, err := readStagingOrder(t.Context(), reader, plan); err == nil {
		t.Fatal("inconsistent terminal rental")
	}
	owner.instance.RemainingSeconds = 0
	owner.order.SpendReceipt.TotalMinorPerMonth = plan.CapMonthlyMinor + 1
	owner.quote = proto.CloneOf(owner.order.SpendReceipt)
	if _, err := readStagingOrder(t.Context(), reader, plan); err == nil {
		t.Fatal("unapproved monthly price")
	}
}
