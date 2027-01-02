package deployments

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"deployment-manager/releases"
)

// A service observation belongs to the caller. Only the release verifier may
// write the durable verdict and the evidence on which recovery depends.
type CloudServiceObservation struct {
	OperationID, ReleaseID, ProfileID, ExpectedReleaseDigest string
	CloudHealthResult
}

var ErrCloudObservationUnavailable = releases.ErrCloudObservationUnavailable

// ObserveCloudHealth contacts only the health owner. In particular, a passed
// service check cannot start a Test Genie journey or resolve an earlier failure.
func (o *Orchestrator) ObserveCloudHealth(ctx context.Context, operationID string) (*CloudServiceObservation, error) {
	if o.cloudClient == nil {
		return nil, ErrCloudObservationUnavailable
	}
	req, step, err := releases.CloudObservationTarget(ctx, o.releasesRepo, operationID)
	if err != nil {
		return nil, err
	}
	receipt, _, err := cloudVerificationReceipt(req, step)
	if err != nil {
		return nil, err
	}
	result, err := o.cloudClient.CheckDeploymentHealth(ctx, DeploymentHealthRequest{
		DeploymentID: receipt.DeploymentID, ExpectedReleaseDigest: receipt.BundleSHA256,
	})
	if err != nil || result == nil {
		return nil, ErrCloudObservationUnavailable
	}
	if result.DeploymentID != receipt.DeploymentID || result.ReasonCode == HealthReasonDeploymentMismatch {
		return nil, errors.New("the health observation does not match this deployment")
	}
	if result.ObservedAt.IsZero() || result.ReasonCode == HealthReasonMalformedReport || result.ReasonCode == HealthReasonUnsupportedSchema {
		return nil, fmt.Errorf("%w: %s", ErrCloudObservationUnavailable, result.ReasonCode)
	}
	if age := time.Since(result.ObservedAt); age > DefaultCloudHealthMaxAge || age < -DefaultCloudHealthMaxAge ||
		result.ReasonCode == HealthReasonStale || result.Freshness == "FRESHNESS_STALE" {
		return nil, errors.New("the cloud owner returned an out-of-date observation")
	}
	var original CloudHealthResult
	if json.Unmarshal(step.VerificationReceipt, &original) == nil && !result.ObservedAt.After(original.ObservedAt) {
		return nil, errors.New("the cloud owner has no newer observation for this deployment")
	}
	if result.Healthy && !sameCloudDigest(result.ObservedReleaseDigest, receipt.BundleSHA256) {
		return nil, errors.New("the service check did not confirm the expected bundle")
	}
	return &CloudServiceObservation{
		OperationID: operationID, ReleaseID: req.ReleaseID, ProfileID: req.ProfileID,
		ExpectedReleaseDigest: receipt.BundleSHA256, CloudHealthResult: *result,
	}, nil
}

// Both observation and resume resolve the exact deployment already validated
// by the release. The signed owner envelope and older bare receipts use the
// original owner operation ID.
func cloudVerificationReceipt(req releases.DeployRequest, step *releases.CloudStep) (CloudDeploymentReceipt, string, error) {
	var receipt CloudDeploymentReceipt
	if step.OperationID != req.OperationID || step.RequestKey != "dm-cloud:"+req.OperationID || step.RequestDigest == "" {
		return receipt, "", errors.New("cloud step does not match the saved operation")
	}
	var envelope struct {
		Receipt *CloudDeploymentReceipt `json:"receipt"`
	}
	if err := json.Unmarshal(step.Receipt, &envelope); err != nil {
		return receipt, "", errors.New("persisted cloud receipt is unreadable")
	}
	if envelope.Receipt != nil {
		receipt = *envelope.Receipt
	} else if err := json.Unmarshal(step.Receipt, &receipt); err != nil {
		return receipt, "", errors.New("persisted cloud receipt is unreadable")
	}
	if receipt.DeploymentID == "" || receipt.DeploymentID != step.DeploymentID || !receiptMatchesOperation(req.OperationID, step, receipt) ||
		(req.CloudExistingDeploymentID != "" && req.CloudExistingDeploymentID != receipt.DeploymentID) ||
		receipt.BundleSHA256 == "" || !sameCloudDigest(receipt.BundleSHA256, req.CloudBundleSHA256) ||
		(req.CloudCandidateReleaseDigest != "" && !sameCloudDigest(req.CloudCandidateReleaseDigest, receipt.ReleaseDigest)) ||
		receipt.TargetKey == "" || (req.CloudTargetID != "" && req.CloudTargetID != receipt.TargetKey) {
		return receipt, "", errors.New("persisted deployment receipt does not bind the canonical target and release")
	}
	digest, err := cloudVerificationRequestDigest(req, step, receipt)
	if err != nil {
		return receipt, "", err
	}
	if step.VerificationKey != "" && step.VerificationKey != releases.CloudVerificationIdempotencyKey(req.OperationID) {
		return receipt, "", errors.New("stored verification key conflicts with canonical operation")
	}
	if step.VerificationRequestDigest != "" && step.VerificationRequestDigest != digest {
		return receipt, "", errors.New("stored verification request does not match immutable release and target")
	}
	return receipt, digest, nil
}
