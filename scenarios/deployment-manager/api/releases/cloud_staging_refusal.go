package releases

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	instancev1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/instance"
	"google.golang.org/protobuf/encoding/protojson"
)

const refusedStage = "acquire-refused"

// CloudOrderRefusal carries the actual response to the exact order lookup.
// A provider error or an absent receipt is never proof that nothing was rented.
type CloudOrderRefusal struct {
	Receipt json.RawMessage
	Reason  string
}

func (r *CloudOrderRefusal) Error() string {
	return "Compute Manager blocked the staging order: " + r.Reason
}

func (d durableDeployRequest) validateRefusal(id string) error {
	if len(d.CloudOrderRefusal) == 0 {
		return nil
	}
	if !d.CloudAcquireCompute || d.CloudComputeManagerInstanceID != "" || d.CloudAcquireReceipt != nil || d.CloudAcquireIdempotencyKey != "dm-acquire:"+id {
		return errors.New("refusal conflicts with the saved staging order")
	}
	if err := validateCloudAcquirePlan(d.CloudAcquirePlan, d.ProfileID, d.CloudAcquireRegion, d.CloudAcquireIdempotencyKey, d.CloudSpendQuoteIdempotencyKey); err != nil {
		return err
	}
	var response instancev1.GetAcquireReceiptResponse
	if err := protojson.Unmarshal(d.CloudOrderRefusal, &response); err != nil {
		return err
	}
	return d.CloudAcquirePlan.confirmRefusal(&response)
}

func (plan *CloudAcquirePlan) confirmRefusal(owner *instancev1.GetAcquireReceiptResponse) error {
	receipt := owner.GetSpendReceipt()
	if owner.GetState() != "blocked" || owner.GetInstance() != nil || receipt.GetRequestState() != "refused" || receipt.GetInstanceId() != "" {
		return errors.New("Compute Manager has not confirmed refusal without allocation")
	}
	if receipt.GetIdempotencyKey() != plan.AcquireIdempotencyKey || receipt.GetProvider() != plan.Provider || receipt.GetRegion() != plan.Region || receipt.GetSize() != plan.Size {
		return errors.New("refusal does not match the saved provider, offer, region and order key")
	}
	return nil
}

func (x *releaseExecution) saveOrderRefusal(ctx context.Context, refusal *CloudOrderRefusal) error {
	snapshots, ok := x.repo.(OperationSnapshotRepository)
	if !ok {
		return errors.New("durable order storage unavailable")
	}
	op, err := x.repo.GetOperation(ctx, x.OperationID)
	if err != nil || op == nil {
		return errors.New("cannot read the saved order")
	}
	var req durableDeployRequest
	if err := json.Unmarshal(op.RequestSnapshot, &req); err != nil {
		return fmt.Errorf("read saved order: %w", err)
	}
	req.CloudOrderRefusal = refusal.Receipt
	if err := req.validateRefusal(op.ID); err != nil {
		return err
	}
	snapshot, err := json.Marshal(req)
	if err != nil {
		return err
	}
	return snapshots.UpdateOperationSnapshot(ctx, x.OperationID, snapshot)
}
