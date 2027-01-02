package server

import (
	"context"
	"fmt"
	"strings"
	"time"

	"connectrpc.com/connect"
	"deployment-manager/releases"
	instancev1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/instance"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
)

// Deliberately exclude AcquireInstance and every other effect from this path.
type stagingOrderReader interface {
	GetAcquireReceipt(context.Context, *connect.Request[instancev1.GetAcquireReceiptRequest]) (*connect.Response[instancev1.GetAcquireReceiptResponse], error)
	GetSpendReceipt(context.Context, *connect.Request[instancev1.GetSpendReceiptRequest]) (*connect.Response[instancev1.GetSpendReceiptResponse], error)
	GetInstance(context.Context, *connect.Request[instancev1.GetInstanceRequest]) (*connect.Response[instancev1.GetInstanceResponse], error)
}

func (a *cloudComputeLifecycle) observeStagingOrder(ctx context.Context, req releases.CloudAcquireRequest, plan releases.CloudAcquirePlan) (*releases.CloudAcquireResult, error) {
	if !req.ReceiptExpected || req.AuthorizationCheck != nil {
		return nil, fmt.Errorf("checking an existing order requires a receipt and cannot carry dispatch authority")
	}
	service, err := a.cmClient(ctx, 20*time.Second)
	if err != nil {
		return nil, err
	}
	return readStagingOrder(ctx, service, plan)
}

// Reconcile historical spend even when its price has since expired. Starting
// enrollment or deployment still requires the normal live admission checks.
func readStagingOrder(ctx context.Context, service stagingOrderReader, plan releases.CloudAcquirePlan) (*releases.CloudAcquireResult, error) {
	order, err := service.GetAcquireReceipt(ctx, connect.NewRequest(&instancev1.GetAcquireReceiptRequest{IdempotencyKey: plan.AcquireIdempotencyKey}))
	if err != nil || order == nil || order.Msg == nil {
		return nil, releases.ErrCloudAcquireAmbiguous
	}
	return verifiedOrder(ctx, service, plan, order.Msg)
}

func verifiedOrder(ctx context.Context, service stagingOrderReader, plan releases.CloudAcquirePlan, order *instancev1.GetAcquireReceiptResponse) (*releases.CloudAcquireResult, error) {
	spend, err := service.GetSpendReceipt(ctx, connect.NewRequest(&instancev1.GetSpendReceiptRequest{IdempotencyKey: plan.QuoteIdempotencyKey}))
	if err != nil || spend == nil || !proto.Equal(order.GetSpendReceipt(), spend.Msg.GetReceipt()) {
		return nil, releases.ErrCloudAcquireAmbiguous
	}
	if err := checkAcquisitionState(order); err != nil {
		return nil, err
	}
	release, err := confirmStagingPurchase(ctx, service, plan, order)
	if err != nil {
		return nil, err
	}
	result, err := acquiredResult(order)
	if err == nil && release != nil {
		result.InstanceRelease, err = protojson.Marshal(release)
	}
	return result, err
}

func confirmStagingPurchase(ctx context.Context, service stagingOrderReader, plan releases.CloudAcquirePlan, order *instancev1.GetAcquireReceiptResponse) (*instancev1.ReleaseReceipt, error) {
	quote, server := order.GetSpendReceipt(), order.GetInstance()
	if err := historicalOrderPrice(quote, plan); err != nil {
		return nil, err
	}
	if quote.GetRequestState() != "fulfilled" || quote.GetInstanceId() != server.GetId() || server.GetId() == "" || server.GetSpendIdempotencyKey() != plan.AcquireIdempotencyKey {
		return nil, releases.ErrCloudAcquireAmbiguous
	}
	instance, err := service.GetInstance(ctx, connect.NewRequest(&instancev1.GetInstanceRequest{Id: server.GetId()}))
	if err != nil || instance == nil || !releases.SameProviderReservation(server, instance.Msg.GetInstance()) {
		return nil, releases.ErrCloudAcquireAmbiguous
	}
	return observedRelease(server, instance.Msg)
}

func observedRelease(server *instancev1.Instance, instance *instancev1.GetInstanceResponse) (*instancev1.ReleaseReceipt, error) {
	if release := instance.GetReleaseReceipt(); release != nil {
		// A terminal observation must agree on enrollment and remaining
		// time as well as provider identity across both owner reads.
		if !proto.Equal(server, instance.GetInstance()) {
			return nil, releases.ErrCloudAcquireAmbiguous
		}
		return release, nil
	}
	return nil, nil
}

// The original price needs a verifiable offer, source and validity period.
// The time at which an operator checks the order can fall outside that period.
func historicalOrderPrice(quote *instancev1.SpendReceipt, plan releases.CloudAcquirePlan) error {
	if err := approvedSpendReceipt(quote, plan.QuoteIdempotencyKey); err != nil {
		return err
	}
	if !allPresent(quote.GetSourceUrl(), quote.GetSourceVersion()) || !strings.Contains(strings.ToLower(quote.GetOfferId()), plan.Size) {
		return releases.ErrCloudAcquireAmbiguous
	}
	start, end := quote.GetObservedAt(), quote.GetExpiresAt()
	if !start.IsValid() || !end.IsValid() || !start.AsTime().Before(end.AsTime()) || start.AsTime().After(time.Now()) {
		return releases.ErrCloudAcquireAmbiguous
	}
	return checkQuoteCap(quote, plan)
}
