package server

import (
	"context"
	"errors"
	"testing"

	"connectrpc.com/connect"
	"deployment-manager/releases"
	instancev1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/instance"
	instanceconnect "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/instance/instance_v1connect"
)

type retirementOwner struct {
	instanceconnect.InstanceServiceClient
	instance   *instancev1.Instance
	receipt    *instancev1.ReleaseReceipt
	reads      []string
	dispatches []string
}

func (c *retirementOwner) GetInstance(_ context.Context, _ *connect.Request[instancev1.GetInstanceRequest]) (*connect.Response[instancev1.GetInstanceResponse], error) {
	return connect.NewResponse(&instancev1.GetInstanceResponse{Instance: c.instance}), nil
}

func (c *retirementOwner) GetDestroyReceipt(_ context.Context, r *connect.Request[instancev1.GetDestroyReceiptRequest]) (*connect.Response[instancev1.GetDestroyReceiptResponse], error) {
	c.reads = append(c.reads, r.Msg.GetIdempotencyKey())
	if c.receipt != nil {
		return connect.NewResponse(&instancev1.GetDestroyReceiptResponse{Receipt: c.receipt}), nil
	}
	return nil, connect.NewError(connect.CodeNotFound, nil)
}

func (c *retirementOwner) DestroyInstance(_ context.Context, r *connect.Request[instancev1.DestroyInstanceRequest]) (*connect.Response[instancev1.DestroyInstanceResponse], error) {
	c.dispatches = append(c.dispatches, r.Msg.GetIdempotencyKey())
	return nil, connect.NewError(connect.CodeUnavailable, nil)
}

func TestDestroyReceiptRequiresFreshDecision(t *testing.T) {
	c := &retirementOwner{instance: &instancev1.Instance{Tenant: "deployment-manager", Id: "reserved", Provider: "hetzner", ProviderInstanceId: "vm-1"}}
	const key = "dm-release:release-op-staging"
	request := releases.CloudReleaseRequest{IdempotencyKey: key, InstanceID: "reserved", Provider: "hetzner", ProviderInstanceID: "vm-1"}
	_, err := destroyReceipt(context.Background(), c, request)
	if !errors.Is(err, releases.ErrRetirementMissing) || len(c.reads) != 1 || len(c.dispatches) != 0 {
		t.Fatal("absent receipt triggered destruction from a lookup")
	}
	request.AllowRelease = true
	_, err = destroyReceipt(context.Background(), c, request)
	if !errors.Is(err, releases.ErrRetirementMissing) || len(c.reads) != 3 || len(c.dispatches) != 1 || c.dispatches[0] != key {
		t.Fatalf("missing initial request or exact readback, calls %+v", c)
	}
	for _, got := range c.reads {
		if got != key {
			t.Fatalf("lookup changed key: %s", got)
		}
	}
}

func TestDestroyReceiptRejectsChangedProviderTarget(t *testing.T) {
	c := &retirementOwner{instance: &instancev1.Instance{Tenant: "deployment-manager", Id: "reserved", Provider: "hetzner", ProviderInstanceId: "vm-2"}}
	request := releases.CloudReleaseRequest{AllowRelease: true, IdempotencyKey: "dm-release:release-op-staging", InstanceID: "reserved", Provider: "hetzner", ProviderInstanceID: "vm-1"}
	_, err := destroyReceipt(context.Background(), c, request)
	if !errors.Is(err, releases.ErrRetirementTarget) || len(c.dispatches) != 0 {
		t.Fatal("released the wrong provider instance")
	}
}

func TestDestroyReceiptRetrySeesExistingOwnerRequest(t *testing.T) {
	request := releases.CloudReleaseRequest{AllowRelease: true, IdempotencyKey: "dm-release:release-op-staging", InstanceID: "reserved", Provider: "hetzner", ProviderInstanceID: "vm-1"}
	c := &retirementOwner{receipt: &instancev1.ReleaseReceipt{
		IdempotencyKey: request.IdempotencyKey, Owner: "deployment-manager", InstanceId: request.InstanceID, Provider: request.Provider,
		ProviderInstanceId: request.ProviderInstanceID, Action: "release", State: instancev1.ReleaseState_RELEASE_STATE_PENDING,
	}}
	got, err := destroyReceipt(context.Background(), c, request)
	if err != nil || len(c.dispatches) != 0 || len(c.reads) != 1 {
		t.Fatalf("unexpected redispatch: %+v %v", c, err)
	}
	if _, err := releaseResult(request, got); err != nil {
		t.Fatal(err)
	}
	c.receipt.ProviderInstanceId = "wrong"
	if _, err := releaseResult(request, got); err == nil {
		t.Fatal("accepted wrong provider target")
	}
}
