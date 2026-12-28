package server

import (
	"context"
	"fmt"
	"strings"
	"time"

	"connectrpc.com/connect"
	"deployment-manager/releases"
	instancev1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/instance"

	instanceconnect "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/instance/instance_v1connect"
	"google.golang.org/protobuf/encoding/protojson"
)

func (a *cloudComputeLifecycle) AcquireCloudCompute(ctx context.Context, request releases.CloudAcquireRequest) (*releases.CloudAcquireResult, error) {
	plan, err := releases.A2CloudAcquirePlan(request.Region, request.IdempotencyKey)
	if err != nil || request.Provider != plan.Provider || request.Region != plan.Region || request.Size != plan.Size || request.CapCurrency != plan.CapCurrency || request.CapMonthlyMinor != plan.CapMonthlyMinor || request.CapTaxBasis != plan.CapTaxBasis {
		return nil, fmt.Errorf("acquire request does not match the approved A2 provider, offer, region, key, and cap")
	}

	if request.ObserveOnly {
		return a.observeStagingOrder(ctx, request, plan)
	}
	return a.acquireApproved(ctx, request, plan)
}

func (a *cloudComputeLifecycle) acquireApproved(ctx context.Context, request releases.CloudAcquireRequest, plan releases.CloudAcquirePlan) (*releases.CloudAcquireResult, error) {
	service, err := a.cmClient(ctx, 20*time.Second)
	if err != nil {
		return nil, acquisitionReadError(err, request.ReceiptExpected)
	}

	persistedReceipt, err := acquireReceipt(ctx, service, request, plan)
	if err != nil {
		return nil, err
	}
	if err := checkAcquisitionState(persistedReceipt); err != nil {
		return nil, err
	}
	instance, receipt := persistedReceipt.GetInstance(), persistedReceipt.GetSpendReceipt()
	instanceID := strings.TrimSpace(instance.GetId())
	if instanceID == "" || receipt.GetIdempotencyKey() != request.IdempotencyKey || receipt.GetInstanceId() != instanceID || !spendApproved(receipt) {
		return nil, fmt.Errorf("Compute Manager blocked or mismatched the persisted acquisition receipt: %s", receipt.GetAdmissionReason())
	}
	if err := a.verifyAdmission(ctx, service, request.IdempotencyKey, instanceID); err != nil {
		return nil, fmt.Errorf("%w: persisted receipt or exact instance readback failed: %v", releases.ErrCloudAcquireAmbiguous, err)
	}
	return acquiredResult(persistedReceipt)
}

func acquiredResult(persistedReceipt *instancev1.GetAcquireReceiptResponse) (*releases.CloudAcquireResult, error) {
	receiptJSON, err := protojson.Marshal(persistedReceipt)
	if err != nil {
		return nil, fmt.Errorf("%w: encode persisted acquisition receipt: %v", releases.ErrCloudAcquireAmbiguous, err)
	}
	return &releases.CloudAcquireResult{QuoteIdempotencyKey: persistedReceipt.GetSpendReceipt().GetIdempotencyKey(), InstanceID: persistedReceipt.GetInstance().GetId(), Receipt: receiptJSON}, nil
}

func acquireReceipt(ctx context.Context, service instanceconnect.InstanceServiceClient, request releases.CloudAcquireRequest, plan releases.CloudAcquirePlan) (*instancev1.GetAcquireReceiptResponse, error) {
	read := func() (*instancev1.GetAcquireReceiptResponse, error) {
		prior, err := service.GetAcquireReceipt(ctx, connect.NewRequest(&instancev1.GetAcquireReceiptRequest{IdempotencyKey: request.IdempotencyKey}))
		if err != nil || prior == nil {
			return nil, err
		}
		return prior.Msg, nil
	}
	receipt, err := read()
	attempted := connect.CodeOf(err) == connect.CodeNotFound
	if attempted {
		if request.ReceiptExpected {
			return nil, fmt.Errorf("%w: the saved acquisition is missing at Compute Manager", releases.ErrCloudAcquireAmbiguous)
		}
		if err := request.AuthorizationCheck.Check(ctx); err != nil {
			return nil, err
		}
		_, err = service.AcquireInstance(ctx, connect.NewRequest(&instancev1.AcquireInstanceRequest{
			IdempotencyKey: plan.AcquireIdempotencyKey, ProfileId: plan.ProfileID, Region: plan.Region, LifetimeSeconds: plan.LifetimeSeconds,
		}))

		// Only a persisted receipt establishes acquisition.
		if err == nil {
			receipt, err = read()
		}
	}
	if err == nil {
		return receipt, nil
	}
	// A lost reply can follow a committed operation. Retry only the exact read.
	receipt, err = read()
	if err != nil {
		return nil, acquisitionReadError(err, attempted || request.ReceiptExpected)
	}
	return receipt, nil
}

func acquisitionReadError(readErr error, orderMayExist bool) error {
	if !orderMayExist {
		return fmt.Errorf("%w: %v", releases.ErrCloudAcquireUnsent, readErr)
	}
	if connect.CodeOf(readErr) == connect.CodeNotFound {
		return fmt.Errorf("%w: AcquireInstance reply was lost and no persisted acquisition receipt is visible yet", releases.ErrCloudAcquireAmbiguous)
	}
	return fmt.Errorf("%w: acquisition reply and exact receipt readback unavailable: %v", releases.ErrCloudAcquireAmbiguous, readErr)
}

func checkAcquisitionState(persistedReceipt *instancev1.GetAcquireReceiptResponse) error {
	instance, receipt := persistedReceipt.GetInstance(), persistedReceipt.GetSpendReceipt()
	acquireState, acquireReason := persistedReceipt.GetState(), persistedReceipt.GetReason()
	if acquireState == "blocked" {
		if receipt != nil && receipt.GetAdmissionReason() != "" {
			acquireReason = receipt.GetAdmissionReason()
		}
		raw, err := protojson.Marshal(persistedReceipt)
		if err != nil {
			return fmt.Errorf("%w: unreadable refusal: %v", releases.ErrCloudAcquireAmbiguous, err)
		}
		return &releases.CloudOrderRefusal{Reason: acquireReason, Receipt: raw}
	}
	if acquireState != "acquired" {
		return fmt.Errorf("%w: Compute Manager persisted acquisition state %q: %s", releases.ErrCloudAcquireAmbiguous, acquireState, acquireReason)
	}
	if instance == nil || receipt == nil {
		return fmt.Errorf("%w: Compute Manager acquisition response lacks the persisted target or spend receipt", releases.ErrCloudAcquireAmbiguous)
	}

	return nil
}

func (a *cloudComputeLifecycle) EnrollCloudCompute(ctx context.Context, request releases.CloudEnrollmentRequest) (*releases.CloudEnrollmentResult, error) {
	if !allPresent(request.IdempotencyKey, request.AcquisitionIdempotencyKey, request.InstanceID) {
		return nil, fmt.Errorf("exact persisted acquisition and enrollment keys are required")
	}
	service, err := a.cmClient(ctx, 20*time.Second)
	if err != nil {
		return nil, err
	}

	receipt, instance, err := enrollmentReceipt(ctx, service, request)
	if err != nil {
		return nil, err
	}
	return enrollmentResult(request, receipt, instance)
}

func enrollmentReceipt(ctx context.Context, service instanceconnect.InstanceServiceClient, request releases.CloudEnrollmentRequest) (*instancev1.EnrollmentReceipt, *instancev1.Instance, error) {
	prior, readErr := service.GetEnrollmentReceipt(ctx, connect.NewRequest(&instancev1.GetEnrollmentReceiptRequest{IdempotencyKey: request.IdempotencyKey}))

	if connect.CodeOf(readErr) == connect.CodeNotFound {
		if request.ReceiptExpected {
			return nil, nil, fmt.Errorf("%w: the saved enrollment is missing at Compute Manager", releases.ErrCloudEnrollmentAmbiguous)
		}
		if err := request.AuthorizationCheck.Check(ctx); err != nil {
			return nil, nil, err
		}
		created, createErr := service.EnrollInstance(ctx, connect.NewRequest(&instancev1.EnrollInstanceRequest{
			IdempotencyKey: request.IdempotencyKey, AcquisitionIdempotencyKey: request.AcquisitionIdempotencyKey, InstanceId: request.InstanceID,
		}))
		if createErr == nil {
			if created == nil {
				return nil, nil, nil
			}
			return created.Msg.GetReceipt(), created.Msg.GetInstance(), nil
		}
		readErr = createErr
	}
	if readErr != nil {
		prior, readErr = service.GetEnrollmentReceipt(ctx, connect.NewRequest(&instancev1.GetEnrollmentReceiptRequest{IdempotencyKey: request.IdempotencyKey}))
		if readErr != nil {
			return nil, nil, fmt.Errorf("%w: enrollment reply and exact receipt readback unavailable: %v", releases.ErrCloudEnrollmentAmbiguous, readErr)
		}

	}
	if prior == nil {
		return nil, nil, nil
	}
	return prior.Msg.GetReceipt(), prior.Msg.GetInstance(), nil
}

func enrollmentResult(request releases.CloudEnrollmentRequest, receipt *instancev1.EnrollmentReceipt, instance *instancev1.Instance) (*releases.CloudEnrollmentResult, error) {
	if receipt == nil {
		return nil, fmt.Errorf("%w: Compute Manager returned no persisted enrollment receipt", releases.ErrCloudEnrollmentAmbiguous)
	}
	if receipt.GetIdempotencyKey() != request.IdempotencyKey || receipt.GetAcquisitionIdempotencyKey() != request.AcquisitionIdempotencyKey || receipt.GetInstanceId() != request.InstanceID || instance == nil || instance.GetId() != request.InstanceID {
		return nil, fmt.Errorf("%w: enrollment receipt does not bind the exact saved target and acquisition key", releases.ErrCloudEnrollmentAmbiguous)
	}
	result := &releases.CloudEnrollmentResult{InstanceID: instance.GetId(), BridgeMachineID: receipt.GetBridgeMachineId(), BridgeOperationID: receipt.GetBridgeOperationId()}
	receiptJSON, marshalErr := protojson.Marshal(receipt)
	if marshalErr != nil {
		return nil, fmt.Errorf("%w: encode persisted enrollment receipt: %v", releases.ErrCloudEnrollmentAmbiguous, marshalErr)
	}
	result.Receipt = receiptJSON

	return enrollmentState(result, receipt, instance)
}

func enrollmentState(result *releases.CloudEnrollmentResult, receipt *instancev1.EnrollmentReceipt, instance *instancev1.Instance) (*releases.CloudEnrollmentResult, error) {
	switch receipt.GetState() {
	case instancev1.EnrollmentState_ENROLLMENT_STATE_READY:
		result.State = "ready"
		if result.BridgeMachineID == "" || instance.GetBridgeMachineId() != result.BridgeMachineID || result.BridgeOperationID == "" {
			return nil, fmt.Errorf("%w: ready receipt lacks matching persisted Bridge machine and operation evidence", releases.ErrCloudEnrollmentAmbiguous)
		}
		return result, nil
	case instancev1.EnrollmentState_ENROLLMENT_STATE_AWAITING_ENROLLMENT:
		result.State = "awaiting_enrollment"
		return result, fmt.Errorf("%w: persisted Compute Manager state is awaiting_enrollment", releases.ErrCloudEnrollmentPending)
	case instancev1.EnrollmentState_ENROLLMENT_STATE_ENROLLING:
		result.State = "enrolling"
		return result, fmt.Errorf("%w: persisted Compute Manager state is enrolling", releases.ErrCloudEnrollmentInProgress)
	case instancev1.EnrollmentState_ENROLLMENT_STATE_BLOCKED:
		return result, fmt.Errorf("Compute Manager blocked Bridge enrollment: %s", receipt.GetReason())
	case instancev1.EnrollmentState_ENROLLMENT_STATE_AMBIGUOUS:
		return result, fmt.Errorf("%w: %s", releases.ErrCloudEnrollmentAmbiguous, receipt.GetReason())
	default:
		return nil, fmt.Errorf("%w: persisted enrollment state is unspecified", releases.ErrCloudEnrollmentAmbiguous)
	}
}
