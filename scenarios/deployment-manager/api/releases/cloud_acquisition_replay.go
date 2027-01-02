package releases

import (
	"fmt"
	"time"

	instancev1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/instance"
	"google.golang.org/protobuf/proto"
)

// Use the same receipt validator before reusing a saved order and before
// writing a snapshot. No new plan is inferred from the owner's response.
func (req DeployRequest) acquisitionSnapshot() durableDeployRequest {
	return durableDeployRequest{
		ReleaseID: req.ReleaseID, ProfileID: req.ProfileID, CloudAcquireCompute: req.CloudAcquireCompute, CloudAcquirePlan: req.CloudAcquirePlan,
		CloudAcquireRegion: req.CloudAcquireRegion, CloudAcquireIdempotencyKey: req.CloudAcquireIdempotencyKey,
		CloudSpendQuoteIdempotencyKey: req.CloudSpendQuoteIdempotencyKey, CloudComputeManagerInstanceID: req.CloudComputeManagerInstanceID,
		CloudManifest: req.CloudManifest, CloudTargetID: req.CloudTargetID, CloudAcquireReceipt: req.CloudAcquireReceipt,
	}
}

// Compare the order and the actual provider server. The saved response
// retains its complete v1 digest, including its original clock reading.
func (snapshot durableDeployRequest) confirmAcquisition(operationID string, current *instancev1.GetAcquireReceiptResponse, now time.Time) error {
	original, err := snapshot.acquisitionSource(operationID)
	if err != nil {
		return err
	}
	if original.GetReason() != current.GetReason() || !proto.Equal(original.GetSpendReceipt(), current.GetSpendReceipt()) {
		return fmt.Errorf("Compute Manager changed the approved spend receipt for this order")
	}
	prior, live := original.GetInstance(), current.GetInstance()
	if err := validateRentalLease(prior, live, now); err != nil {
		return err
	}
	if !SameProviderReservation(prior, live) {
		return fmt.Errorf("Compute Manager returned a different provider server or lease for this order")
	}
	return validateRentalBridge(prior, live, snapshot.CloudTargetID)
}

// SameProviderReservation requires two owner reads to name the same server
// and lease. The current deployment admission check remains independent.
func SameProviderReservation(a, b *instancev1.Instance) bool {
	return a != nil && b != nil && proto.Equal(providerReservation(a), providerReservation(b))
}

// CM projects elapsed time, cost and enrollment onto each GetAcquireReceipt.
// Preserve all other fields, including the provider ID, expiry and SSH target.
func providerReservation(instance *instancev1.Instance) *instancev1.Instance {
	reservation := proto.CloneOf(instance)
	reservation.RemainingSeconds = 0
	reservation.ElapsedCost = 0
	reservation.BridgeMachineId = ""
	return reservation
}

func validateRentalLease(prior, live *instancev1.Instance, now time.Time) error {
	// Older owner projections omit lease and lifecycle fields. The lifecycle
	// adapter independently requires a running, unexpired GetInstance result.
	if state := live.GetState(); state != instancev1.InstanceState_INSTANCE_STATE_UNSPECIFIED && state != instancev1.InstanceState_INSTANCE_STATE_RUNNING {
		return fmt.Errorf("Compute Manager reports the reserved server is no longer running")
	}
	expiry := live.GetExpiresAt()
	if expiry != nil && (!expiry.IsValid() || !now.Before(expiry.AsTime())) {
		return fmt.Errorf("Compute Manager reports an expired or invalid server lease")
	}
	if live.GetDestroyedAt() != nil || live.GetRemainingSeconds() < 0 || prior.GetRemainingSeconds() > 0 && live.GetRemainingSeconds() == 0 {
		return fmt.Errorf("Compute Manager reports no time left on the reserved server")
	}
	return nil
}

func validateRentalBridge(prior, live *instancev1.Instance, target string) error {
	machine := live.GetBridgeMachineId()
	if prior.GetBridgeMachineId() != "" && prior.GetBridgeMachineId() != machine {
		return fmt.Errorf("Compute Manager changed the original Bridge assignment")
	}
	if target != "" && (machine == "" || target != "machine:"+machine) {
		return fmt.Errorf("Compute Manager no longer confirms the enrolled Bridge machine")
	}
	return nil
}
