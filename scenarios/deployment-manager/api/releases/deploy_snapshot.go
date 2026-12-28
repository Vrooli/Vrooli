package releases

import (
	"context"
	"encoding/json"
	"fmt"
)

// durableDeployRequest is the restart-safe subset of DeployRequest. Function
// values and other process-local execution hooks are restored by the handler
// after decoding this snapshot.
type durableDeployRequest struct {
	ProfileID                         string                `json:"profile_id"`
	ReleaseID                         string                `json:"release_id"`
	Channel                           string                `json:"channel"`
	Platforms                         []string              `json:"platforms"`
	GitCommitHash                     string                `json:"git_commit_hash"`
	ArtifactDigest                    string                `json:"artifact_digest"`
	ReleaseVersion                    string                `json:"release_version"`
	ReleaseNotes                      string                `json:"release_notes,omitempty"`
	CandidateID                       string                `json:"candidate_id,omitempty"`
	DestinationRevisionID             string                `json:"destination_revision_id,omitempty"`
	AuthorizationEpoch                uint64                `json:"authorization_epoch,omitempty"`
	IdempotencyKey                    string                `json:"idempotency_key,omitempty"`
	ReadinessReviewKey                string                `json:"readiness_review_key,omitempty"`
	ReadinessPolicyVersion            int                   `json:"readiness_policy_version,omitempty"`
	CloudManifest                     json.RawMessage       `json:"cloud_manifest,omitempty"`
	CloudExistingDeploymentID         string                `json:"cloud_existing_deployment_id,omitempty"`
	CloudTargetID                     string                `json:"cloud_target_id,omitempty"`
	CloudDataCompatibility            string                `json:"cloud_data_compatibility,omitempty"`
	CloudExpectedTargetFingerprint    string                `json:"cloud_expected_target_fingerprint,omitempty"`
	CloudExpectedDeploymentFence      uint64                `json:"cloud_expected_deployment_fence,omitempty"`
	CloudExpectedCurrentBundleSHA256  string                `json:"cloud_expected_current_bundle_sha256,omitempty"`
	CloudExpectedCurrentReleaseDigest string                `json:"cloud_expected_current_release_digest,omitempty"`
	CloudDeploymentName               string                `json:"cloud_deployment_name,omitempty"`
	CloudBundlePath                   string                `json:"cloud_bundle_path,omitempty"`
	CloudBundleSHA256                 string                `json:"cloud_bundle_sha256,omitempty"`
	CloudBundleSizeBytes              int64                 `json:"cloud_bundle_size_bytes,omitempty"`
	CloudReviewedPlanDigest           string                `json:"cloud_reviewed_plan_digest,omitempty"`
	CloudCandidateReleaseDigest       string                `json:"cloud_candidate_release_digest,omitempty"`
	CloudCandidateSourceRevision      string                `json:"cloud_candidate_source_revision,omitempty"`
	CloudRunPreflight                 bool                  `json:"cloud_run_preflight,omitempty"`
	CloudSpendQuoteIdempotencyKey     string                `json:"cloud_spend_quote_idempotency_key,omitempty"`
	CloudComputeManagerInstanceID     string                `json:"cloud_compute_manager_instance_id,omitempty"`
	CloudQualificationReceiptID       string                `json:"cloud_qualification_receipt_id,omitempty"`
	CloudAcquireCompute               bool                  `json:"cloud_acquire_compute,omitempty"`
	CloudAcquireRegion                string                `json:"cloud_acquire_region,omitempty"`
	CloudAcquireIdempotencyKey        string                `json:"cloud_acquire_idempotency_key,omitempty"`
	CloudAcquirePlan                  *CloudAcquirePlan     `json:"cloud_acquire_plan,omitempty"`
	CloudEnrollmentIdempotencyKey     string                `json:"cloud_enrollment_idempotency_key,omitempty"`
	CloudOrderRefusal                 json.RawMessage       `json:"cloud_order_refusal,omitempty"`
	CloudAcquireReceipt               *CloudAcquireReceipt  `json:"cloud_acquire_receipt,omitempty"`
	CloudTeardownReceipt              *CloudTeardownReceipt `json:"cloud_teardown_receipt,omitempty"`
	// Original order read again after the rental ended. This audit evidence
	// never enters an executable DeployRequest.
	CloudRetirementObservation json.RawMessage           `json:"cloud_retirement_observation,omitempty"`
	CloudLeaseRenewalReceipt   *CloudLeaseRenewalReceipt `json:"cloud_lease_renewal_receipt,omitempty"`
	CloudEnrollmentReceipt     json.RawMessage           `json:"cloud_enrollment_receipt,omitempty"`
}

func snapshotForDeployRequest(request DeployRequest) (json.RawMessage, error) {
	if request.CloudAcquireCompute && request.CloudAcquirePlan == nil {
		plan, err := canonicalCloudAcquirePlan(request.ProfileID, request.CloudAcquireRegion, request.CloudAcquireIdempotencyKey)
		if err != nil {
			return nil, fmt.Errorf("snapshot acquisition plan: %w", err)
		}
		request.CloudAcquirePlan = &plan
	}
	return json.Marshal(durableDeployRequest{
		ProfileID: request.ProfileID, ReleaseID: request.ReleaseID, Channel: request.Channel,
		Platforms: append([]string(nil), request.Platforms...), GitCommitHash: request.GitCommitHash,
		ArtifactDigest: request.ArtifactDigest, ReleaseVersion: request.ReleaseVersion,
		ReleaseNotes: request.ReleaseNotes, CandidateID: request.CandidateID,
		DestinationRevisionID: request.DestinationRevisionID, AuthorizationEpoch: request.AuthorizationEpoch,
		IdempotencyKey: request.IdempotencyKey, ReadinessReviewKey: request.ReadinessReviewKey, ReadinessPolicyVersion: request.ReadinessPolicyVersion, CloudManifest: append(json.RawMessage(nil), request.CloudManifest...),
		CloudExistingDeploymentID: request.CloudExistingDeploymentID,
		CloudTargetID:             request.CloudTargetID, CloudDataCompatibility: request.CloudDataCompatibility,
		CloudExpectedTargetFingerprint:    request.CloudExpectedTargetFingerprint,
		CloudExpectedDeploymentFence:      request.CloudExpectedDeploymentFence,
		CloudExpectedCurrentBundleSHA256:  request.CloudExpectedCurrentBundleSHA256,
		CloudExpectedCurrentReleaseDigest: request.CloudExpectedCurrentReleaseDigest,
		CloudDeploymentName:               request.CloudDeploymentName, CloudBundlePath: request.CloudBundlePath,
		CloudBundleSHA256: request.CloudBundleSHA256, CloudBundleSizeBytes: request.CloudBundleSizeBytes,
		CloudReviewedPlanDigest:       request.CloudReviewedPlanDigest,
		CloudCandidateReleaseDigest:   request.CloudCandidateReleaseDigest,
		CloudCandidateSourceRevision:  request.CloudCandidateSourceRevision,
		CloudRunPreflight:             request.CloudRunPreflight,
		CloudSpendQuoteIdempotencyKey: request.CloudSpendQuoteIdempotencyKey,
		CloudComputeManagerInstanceID: request.CloudComputeManagerInstanceID,
		CloudQualificationReceiptID:   request.CloudQualificationReceiptID, CloudAcquireCompute: request.CloudAcquireCompute, CloudAcquireRegion: request.CloudAcquireRegion,
		CloudAcquireIdempotencyKey:    request.CloudAcquireIdempotencyKey,
		CloudAcquirePlan:              cloneCloudAcquirePlan(request.CloudAcquirePlan),
		CloudEnrollmentIdempotencyKey: request.CloudEnrollmentIdempotencyKey,
		CloudAcquireReceipt:           cloneCloudAcquireReceipt(request.CloudAcquireReceipt),
		CloudTeardownReceipt:          cloneCloudTeardownReceipt(request.CloudTeardownReceipt),
		CloudLeaseRenewalReceipt:      cloneCloudLeaseRenewalReceipt(request.CloudLeaseRenewalReceipt),
		CloudEnrollmentReceipt:        append(json.RawMessage(nil), request.CloudEnrollmentReceipt...),
	})
}

func deployRequestFromSnapshot(snapshot json.RawMessage, authorize func(context.Context) error) (DeployRequest, error) {
	var durable durableDeployRequest
	if len(snapshot) == 0 {
		return DeployRequest{}, fmt.Errorf("durable execution request snapshot is missing")
	}
	if err := json.Unmarshal(snapshot, &durable); err != nil {
		return DeployRequest{}, fmt.Errorf("decode durable execution request snapshot: %w", err)
	}
	request := DeployRequest{
		ProfileID: durable.ProfileID, ReleaseID: durable.ReleaseID, Channel: durable.Channel,
		Platforms: append([]string(nil), durable.Platforms...), GitCommitHash: durable.GitCommitHash,
		ArtifactDigest: durable.ArtifactDigest, ReleaseVersion: durable.ReleaseVersion,
		ReleaseNotes: durable.ReleaseNotes, CandidateID: durable.CandidateID,
		DestinationRevisionID: durable.DestinationRevisionID, AuthorizationEpoch: durable.AuthorizationEpoch,
		IdempotencyKey: durable.IdempotencyKey, ReadinessReviewKey: durable.ReadinessReviewKey, ReadinessPolicyVersion: durable.ReadinessPolicyVersion, AuthorizationCheck: authorize,
		CloudManifest: append(json.RawMessage(nil), durable.CloudManifest...), CloudExistingDeploymentID: durable.CloudExistingDeploymentID,
		CloudTargetID: durable.CloudTargetID, CloudDataCompatibility: durable.CloudDataCompatibility, CloudDeploymentName: durable.CloudDeploymentName,
		CloudExpectedTargetFingerprint:    durable.CloudExpectedTargetFingerprint,
		CloudExpectedDeploymentFence:      durable.CloudExpectedDeploymentFence,
		CloudExpectedCurrentBundleSHA256:  durable.CloudExpectedCurrentBundleSHA256,
		CloudExpectedCurrentReleaseDigest: durable.CloudExpectedCurrentReleaseDigest,
		CloudBundlePath:                   durable.CloudBundlePath, CloudBundleSHA256: durable.CloudBundleSHA256,
		CloudBundleSizeBytes: durable.CloudBundleSizeBytes, CloudRunPreflight: durable.CloudRunPreflight,
		CloudReviewedPlanDigest:       durable.CloudReviewedPlanDigest,
		CloudCandidateReleaseDigest:   durable.CloudCandidateReleaseDigest,
		CloudCandidateSourceRevision:  durable.CloudCandidateSourceRevision,
		CloudSpendQuoteIdempotencyKey: durable.CloudSpendQuoteIdempotencyKey,
		CloudComputeManagerInstanceID: durable.CloudComputeManagerInstanceID,
		CloudQualificationReceiptID:   durable.CloudQualificationReceiptID, CloudAcquireCompute: durable.CloudAcquireCompute, CloudAcquireRegion: durable.CloudAcquireRegion,
		CloudAcquireIdempotencyKey:    durable.CloudAcquireIdempotencyKey,
		CloudAcquirePlan:              cloneCloudAcquirePlan(durable.CloudAcquirePlan),
		CloudEnrollmentIdempotencyKey: durable.CloudEnrollmentIdempotencyKey,
		CloudAcquireReceipt:           cloneCloudAcquireReceipt(durable.CloudAcquireReceipt),
		CloudTeardownReceipt:          cloneCloudTeardownReceipt(durable.CloudTeardownReceipt),
		CloudLeaseRenewalReceipt:      cloneCloudLeaseRenewalReceipt(durable.CloudLeaseRenewalReceipt),
		CloudEnrollmentReceipt:        append(json.RawMessage(nil), durable.CloudEnrollmentReceipt...),
	}
	// Older durable snapshots predate the explicit plan. The approved A2
	// profile has one immutable provider/offer/cap policy, so reconstruct that
	// canonical plan from the saved profile, region, and stable request key.
	if request.CloudAcquireCompute && request.CloudAcquirePlan == nil {
		plan, err := canonicalCloudAcquirePlan(request.ProfileID, request.CloudAcquireRegion, request.CloudAcquireIdempotencyKey)
		if err != nil {
			return DeployRequest{}, fmt.Errorf("legacy acquisition snapshot cannot be upgraded safely: %w", err)
		}
		request.CloudAcquirePlan = &plan
	}
	return request, nil
}
