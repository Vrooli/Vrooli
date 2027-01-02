package server

import (
	"context"
	"errors"
	"time"

	"deployment-manager/releases"

	"connectrpc.com/connect"
	instancev1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/instance"
)

type stagingComputeReader interface {
	GetEnrollmentReceipt(context.Context, *connect.Request[instancev1.GetEnrollmentReceiptRequest]) (*connect.Response[instancev1.GetEnrollmentReceiptResponse], error)
	GetInstance(context.Context, *connect.Request[instancev1.GetInstanceRequest]) (*connect.Response[instancev1.GetInstanceResponse], error)
}

func (a *cloudComputeLifecycle) ReadStagingTarget(ctx context.Context, enrollmentKey, instanceID string) (*instancev1.GetEnrollmentReceiptResponse, error) {
	service, err := a.cmClient(ctx, 8*time.Second)
	if err != nil {
		return nil, err
	}
	return readStagingTarget(ctx, service, enrollmentKey, instanceID)
}

func readStagingTarget(ctx context.Context, service stagingComputeReader, key, id string) (*instancev1.GetEnrollmentReceiptResponse, error) {
	join, err := service.GetEnrollmentReceipt(ctx, connect.NewRequest(&instancev1.GetEnrollmentReceiptRequest{IdempotencyKey: key}))
	if err != nil || join == nil || join.Msg.GetReceipt().GetIdempotencyKey() != key || join.Msg.GetInstance().GetId() != id {
		return nil, errors.New("staging enrollment is unavailable or mismatched")
	}
	current, err := service.GetInstance(ctx, connect.NewRequest(&instancev1.GetInstanceRequest{Id: id}))
	if err != nil || current == nil || current.Msg.GetReleaseReceipt() != nil {
		return nil, errors.New("staging server is unavailable or marked for retirement")
	}
	live := current.Msg.GetInstance()
	if !releases.SameProviderReservation(join.Msg.GetInstance(), live) || live.BridgeMachineId != join.Msg.Instance.BridgeMachineId {
		return nil, errors.New("staging server changed during verification")
	}
	return &instancev1.GetEnrollmentReceiptResponse{Receipt: join.Msg.Receipt, Instance: live}, nil
}
