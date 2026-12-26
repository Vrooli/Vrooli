package releases

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	instancev1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/instance"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
)

func hydrateOperationCloudComputeRefs(operation *Operation) {
	if operation == nil || len(operation.RequestSnapshot) == 0 {
		return
	}
	var request durableDeployRequest
	if json.Unmarshal(operation.RequestSnapshot, &request) != nil {
		return
	}
	operation.CloudSpendQuoteIdempotencyKey = request.CloudSpendQuoteIdempotencyKey
	operation.CloudComputeManagerInstanceID = request.CloudComputeManagerInstanceID
	operation.CloudAcquireCompute = request.CloudAcquireCompute
	operation.CloudAcquireRegion = request.CloudAcquireRegion
	operation.CloudAcquireReceipt = cloneCloudAcquireReceipt(request.CloudAcquireReceipt)
	operation.CloudTeardownReceipt = cloneCloudTeardownReceipt(request.CloudTeardownReceipt)
	operation.CloudLeaseRenewalReceipt = cloneCloudLeaseRenewalReceipt(request.CloudLeaseRenewalReceipt)
	if operation.CloudLeaseRenewalReceipt == nil {
		operation.CloudLeaseRenewalReceipt = cloudLeaseRenewalDueStanding(operation.ID, request, time.Now().UTC())
	}
}

func cloneCloudAcquireReceipt(value *CloudAcquireReceipt) *CloudAcquireReceipt {
	if value == nil {
		return nil
	}
	copy := *value
	copy.SourceReceipt = append(json.RawMessage(nil), value.SourceReceipt...)
	return &copy
}

func cloneCloudTeardownReceipt(value *CloudTeardownReceipt) *CloudTeardownReceipt {
	if value == nil {
		return nil
	}
	copy := *value
	return &copy
}

func cloneCloudLeaseRenewalReceipt(value *CloudLeaseRenewalReceipt) *CloudLeaseRenewalReceipt {
	if value == nil {
		return nil
	}
	copy := *value
	copy.OwnerReceipt = append(json.RawMessage(nil), value.OwnerReceipt...)
	return &copy
}

func pendingCloudTeardown(operationID string, request durableDeployRequest, persistedAt time.Time) (*CloudTeardownReceipt, error) {
	if request.CloudAcquireReceipt == nil {
		return nil, fmt.Errorf("exact typed Compute Manager acquisition receipt is unavailable")
	}
	if err := validateCloudAcquireReceipt(operationID, request); err != nil {
		return nil, fmt.Errorf("exact acquisition target cannot authorize teardown: %w", err)
	}
	source := &instancev1.GetAcquireReceiptResponse{}
	if err := protojson.Unmarshal(request.CloudAcquireReceipt.SourceReceipt, source); err != nil {
		return nil, fmt.Errorf("decode exact acquisition source for teardown: %w", err)
	}
	instance := source.GetInstance()
	if instance == nil || strings.TrimSpace(instance.GetProvider()) == "" || strings.TrimSpace(instance.GetProviderInstanceId()) == "" {
		return nil, fmt.Errorf("Compute Manager receipt has no exact provider-owned target identity")
	}
	return &CloudTeardownReceipt{
		SchemaVersion: 1, OperationID: operationID, ReleaseID: request.ReleaseID, ProfileID: request.ProfileID,
		TeardownKey: "dm-release:" + operationID, AcquisitionReceiptFingerprint: request.CloudAcquireReceipt.SourceFingerprint,
		InstanceID: request.CloudAcquireReceipt.InstanceID, Provider: instance.GetProvider(), ProviderInstanceID: instance.GetProviderInstanceId(),
		TargetManifestSHA256: request.CloudAcquireReceipt.TargetManifestSHA256, State: "pending", Reason: "release intent persisted; awaiting exact Compute Manager release receipt", PersistedAt: persistedAt.UTC(),
	}, nil
}

func validateCloudTeardownReceipt(operationID string, request durableDeployRequest) error {
	receipt := request.CloudTeardownReceipt
	if receipt == nil {
		return nil
	}
	acquire := request.CloudAcquireReceipt
	if !receipt.bindsAcquire(operationID, request) || !receipt.validStanding() {
		return fmt.Errorf("cloud teardown receipt does not bind the exact operation and acquisition receipt")
	}
	source := &instancev1.GetAcquireReceiptResponse{}
	if err := protojson.Unmarshal(acquire.SourceReceipt, source); err != nil {
		return fmt.Errorf("decode acquisition source in teardown receipt: %w", err)
	}
	instance := source.GetInstance()
	if instance == nil || receipt.Provider != instance.GetProvider() || receipt.ProviderInstanceID != instance.GetProviderInstanceId() || receipt.ProviderInstanceID == "" {
		return fmt.Errorf("cloud teardown receipt changed the provider-owned target identity")
	}
	return receipt.validateOwner(instance.GetTenant())
}

func (receipt *CloudTeardownReceipt) bindsAcquire(operationID string, request durableDeployRequest) bool {
	acquire := request.CloudAcquireReceipt
	return acquire != nil &&
		receipt.SchemaVersion == 1 &&
		receipt.OperationID == operationID &&
		receipt.ReleaseID == request.ReleaseID &&
		receipt.ProfileID == request.ProfileID &&
		receipt.TeardownKey == "dm-release:"+operationID &&
		receipt.AcquisitionReceiptFingerprint == acquire.SourceFingerprint &&
		receipt.InstanceID == acquire.InstanceID &&
		receipt.TargetManifestSHA256 == acquire.TargetManifestSHA256
}

func (receipt *CloudTeardownReceipt) validStanding() bool {
	return (receipt.State == "pending" || receipt.State == "released" || receipt.State == "refused" || receipt.State == "failed" || receipt.State == "ambiguous") &&
		strings.TrimSpace(receipt.Reason) != "" &&
		!receipt.PersistedAt.IsZero()
}

func (receipt *CloudTeardownReceipt) validateOwner(tenant string) error {
	if len(receipt.OwnerReceipt) > 0 {
		owner := &instancev1.ReleaseReceipt{}
		if err := protojson.Unmarshal(receipt.OwnerReceipt, owner); err != nil || !receipt.matchesOwner(owner, tenant) || owner.GetState() == instancev1.ReleaseState_RELEASE_STATE_UNSPECIFIED {
			return fmt.Errorf("CM release receipt is absent, pending, or mismatched")
		}
		want := map[string]string{"pending": "RELEASE_STATE_PENDING", "released": "RELEASE_STATE_RELEASED", "refused": "RELEASE_STATE_REFUSED", "failed": "RELEASE_STATE_FAILED", "ambiguous": "RELEASE_STATE_AMBIGUOUS"}[receipt.State]
		if want == "" || owner.GetState().String() != want {
			return fmt.Errorf("DM teardown state does not match exact CM receipt state")
		}
	} else if receipt.State != "pending" && receipt.State != "ambiguous" {
		return fmt.Errorf("terminal teardown state requires the exact CM owner receipt")
	}
	return nil
}

func (receipt *CloudTeardownReceipt) matchesOwner(owner *instancev1.ReleaseReceipt, tenant string) bool {
	return owner.GetIdempotencyKey() == receipt.TeardownKey &&
		owner.GetOwner() == tenant &&
		owner.GetInstanceId() == receipt.InstanceID &&
		owner.GetProvider() == receipt.Provider &&
		owner.GetProviderInstanceId() == receipt.ProviderInstanceID &&
		owner.GetAction() == "release"
}

func newCloudAcquireReceipt(operationID string, request DeployRequest, sourceRaw json.RawMessage, persistedAt time.Time) (*CloudAcquireReceipt, error) {
	source := &instancev1.GetAcquireReceiptResponse{}
	if err := protojson.Unmarshal(sourceRaw, source); err != nil {
		return nil, fmt.Errorf("decode generated Compute Manager acquire receipt: %w", err)
	}
	if err := validateAcquireReadback(operationID, request, source); err != nil {
		return nil, err
	}
	if persistedAt.IsZero() {
		return nil, fmt.Errorf("DM receipt persistence time is required")
	}
	manifestDigest := sha256.Sum256(bytes.TrimSpace(request.CloudManifest))
	wire, err := (proto.MarshalOptions{Deterministic: true}).Marshal(source)
	if err != nil {
		return nil, fmt.Errorf("fingerprint generated CM acquire receipt: %w", err)
	}
	fingerprint := sha256.Sum256(wire)
	return &CloudAcquireReceipt{
		SchemaVersion: 1, OperationID: operationID, ReleaseID: request.ReleaseID, ProfileID: request.ProfileID,
		AcquireKey: request.CloudAcquireIdempotencyKey, InstanceID: source.GetInstance().GetId(),
		TargetManifestSHA256: "sha256:" + hex.EncodeToString(manifestDigest[:]),
		SourceFingerprint:    "sha256:" + hex.EncodeToString(fingerprint[:]), PersistedAt: persistedAt.UTC(),
		SourceReceipt: append(json.RawMessage(nil), sourceRaw...),
	}, nil
}

func validateAcquireReadback(operationID string, request DeployRequest, source *instancev1.GetAcquireReceiptResponse) error {
	if slices.Contains([]string{strings.TrimSpace(operationID), request.ReleaseID, request.ProfileID, request.CloudAcquireIdempotencyKey, request.CloudComputeManagerInstanceID}, "") {
		return fmt.Errorf("DM operation, release, profile, acquire key and exact CM instance are required")
	}
	if source.GetState() != "acquired" || source.GetInstance() == nil || source.GetSpendReceipt() == nil {
		return fmt.Errorf("generated CM acquire readback is not an acquired instance with a spend receipt")
	}
	if request.CloudAcquireCompute {
		if err := validateCloudAcquirePlan(request.CloudAcquirePlan, request.ProfileID, request.CloudAcquireRegion, request.CloudAcquireIdempotencyKey, request.CloudSpendQuoteIdempotencyKey); err != nil {
			return err
		}
	} else if request.CloudAcquirePlan != nil {
		return fmt.Errorf("generated CM receipt does not bind the selected source, offer and target")
	}
	return validateAcquireSource(source, request.CloudAcquirePlan, request.CloudComputeManagerInstanceID, request.CloudAcquireIdempotencyKey, request.CloudSpendQuoteIdempotencyKey)
}

func validateAcquireSource(source *instancev1.GetAcquireReceiptResponse, plan *CloudAcquirePlan, instanceID, key, quote string) error {
	if source.GetState() != "acquired" || source.GetInstance() == nil || source.GetSpendReceipt() == nil {
		return fmt.Errorf("missing acquired instance or spend receipt")
	}
	if err := validateAcquiredOffer(source, plan); err != nil {
		return err
	}
	return validateAcquiredTarget(source, instanceID, key, quote)
}

func validateAcquiredOffer(source *instancev1.GetAcquireReceiptResponse, plan *CloudAcquirePlan) error {
	instance, spend := source.GetInstance(), source.GetSpendReceipt()
	if plan == nil {
		if instance.GetProvider() == "" ||
			spend.GetProvider() != instance.GetProvider() ||
			spend.GetRegion() != instance.GetRegion() ||
			spend.GetSize() != instance.GetSize() {
			return fmt.Errorf("generated CM receipt does not bind the selected source, offer and target")
		}
		return nil
	}
	return validateAcquiredPlan(source, plan)
}

func validateAcquiredPlan(source *instancev1.GetAcquireReceiptResponse, plan *CloudAcquirePlan) error {
	instance, spend := source.GetInstance(), source.GetSpendReceipt()
	if instance.GetProvider() != plan.Provider || instance.GetRegion() != plan.Region || instance.GetSize() != plan.Size || spend.GetCapCurrency() != plan.CapCurrency || spend.GetCapMonthlyMinor() != plan.CapMonthlyMinor || spend.GetCapTaxBasis() != plan.CapTaxBasis {
		return fmt.Errorf("generated CM acquisition receipt differs from the snapshotted provider, offer, region, or cap")
	}
	return nil
}

func validateAcquiredTarget(source *instancev1.GetAcquireReceiptResponse, instanceID, key, quote string) error {
	instance, spend := source.GetInstance(), source.GetSpendReceipt()
	if instance.GetId() != instanceID || instance.GetTenant() != "deployment-manager" {
		return fmt.Errorf("generated CM receipt instance/owner does not match the DM target")
	}
	if spend.GetIdempotencyKey() != key || spend.GetInstanceId() != instance.GetId() || spend.GetAdmissionDecision() != "approved" || spend.GetQuoteState() != "approved" {
		return fmt.Errorf("generated CM spend receipt does not bind the admitted acquire key and exact instance")
	}
	if quote != key {
		return fmt.Errorf("DM quote reference does not match the generated CM acquire receipt key")
	}
	return nil
}

func validateCloudAcquireReceipt(operationID string, request durableDeployRequest) error {
	receipt := request.CloudAcquireReceipt
	if receipt == nil {
		return nil
	}
	if !receipt.matchesOperation(operationID, request) || !receipt.matchesTarget(request) {
		return fmt.Errorf("DM acquisition receipt does not bind operation, profile, acquire key, quote key and exact instance")
	}
	if request.CloudAcquireCompute {
		if err := validateCloudAcquirePlan(request.CloudAcquirePlan, request.ProfileID, request.CloudAcquireRegion, request.CloudAcquireIdempotencyKey, request.CloudSpendQuoteIdempotencyKey); err != nil {
			return err
		}
	} else if request.CloudAcquirePlan != nil {
		return fmt.Errorf("pre-existing Compute Manager target cannot carry a new-acquire plan")
	}
	manifestDigest := sha256.Sum256(bytes.TrimSpace(request.CloudManifest))
	if receipt.TargetManifestSHA256 != "sha256:"+hex.EncodeToString(manifestDigest[:]) {
		return fmt.Errorf("DM acquisition receipt target digest differs from the stored manifest")
	}
	return receipt.verifySource(request.CloudAcquirePlan)
}

func (receipt *CloudAcquireReceipt) matchesOperation(operationID string, request durableDeployRequest) bool {
	return receipt.SchemaVersion == 1 &&
		receipt.OperationID == operationID &&
		receipt.ReleaseID == request.ReleaseID &&
		receipt.ProfileID == request.ProfileID &&
		receipt.AcquireKey != "" &&
		receipt.AcquireKey == request.CloudAcquireIdempotencyKey
}

func (receipt *CloudAcquireReceipt) matchesTarget(request durableDeployRequest) bool {
	return receipt.InstanceID != "" &&
		receipt.InstanceID == request.CloudComputeManagerInstanceID &&
		receipt.AcquireKey == request.CloudSpendQuoteIdempotencyKey &&
		!receipt.PersistedAt.IsZero() &&
		len(bytes.TrimSpace(receipt.SourceReceipt)) != 0
}

func (receipt *CloudAcquireReceipt) verifySource(plan *CloudAcquirePlan) error {
	source := &instancev1.GetAcquireReceiptResponse{}
	if err := protojson.Unmarshal(receipt.SourceReceipt, source); err != nil {
		return fmt.Errorf("decode persisted generated CM acquisition receipt: %w", err)
	}
	if err := validateAcquireSource(source, plan, receipt.InstanceID, receipt.AcquireKey, receipt.AcquireKey); err != nil {
		return fmt.Errorf("persisted generated CM acquisition receipt does not match its DM envelope")
	}
	wire, err := (proto.MarshalOptions{Deterministic: true}).Marshal(source)
	if err != nil {
		return fmt.Errorf("fingerprint persisted generated CM acquisition receipt: %w", err)
	}
	fingerprint := sha256.Sum256(wire)
	if receipt.SourceFingerprint != "sha256:"+hex.EncodeToString(fingerprint[:]) {
		return fmt.Errorf("persisted generated CM acquisition receipt fingerprint mismatch")
	}
	return nil
}
