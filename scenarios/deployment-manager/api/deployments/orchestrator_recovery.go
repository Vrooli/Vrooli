package deployments

import (
	"context"
	"fmt"
	"strings"

	"deployment-manager/releases"
)

// Recover routes an exact release recovery request to its owner.
// A preview checks the same target as execution and carries no effect receipt.
func (o *Orchestrator) Recover(ctx context.Context, request *releases.RecoveryRequest, deploymentID, expectedBundleSHA string) (*releases.RecoveryReceipt, error) {
	client, ok := o.cloudClient.(CloudRecoveryClient)
	if request == nil {
		return nil, fmt.Errorf("recovery request is required")
	}
	if o.releaseIdentity != nil && request.DestinationRevisionID != "" {
		record, err := o.releaseIdentity.GetDestinationRevision(ctx, request.DestinationRevisionID)
		if err != nil || record == nil {
			return nil, fmt.Errorf("load recovery destination %q: %w", request.DestinationRevisionID, err)
		}
		if strings.EqualFold(record.Revision.Kind, "lpbs") {
			lpbsRecovery, supported := o.lpbsClient.(LPBSRecoveryClient)
			if !supported {
				return nil, fmt.Errorf("lpbs recovery owner is unavailable")
			}
			if o.lpbsConfigRepo == nil {
				return nil, fmt.Errorf("lpbs release configuration is unavailable")
			}
			config, err := o.lpbsConfigRepo.Get(ctx, request.ProfileID)
			if err != nil || config == nil || strings.TrimSpace(config.LPBSAppKey) == "" {
				return nil, fmt.Errorf("lpbs release configuration is unavailable: %w", err)
			}
			revision, err := parseChannelRevision(record.Revision.ExpectedChannelRevision)
			if err != nil {
				return nil, fmt.Errorf("lpbs destination revision has no numeric expected channel revision: %w", err)
			}
			if config.LPBSRemoteProfile != "" {
				if config.LPBSRemoteProfile != record.Revision.DestinationID || request.Channel != record.Revision.Channel {
					return nil, fmt.Errorf("website destination changed since approval")
				}
				// The approved destination fences the predecessor. A published release
				// owns exactly its successor, and only while the staged IDs still match.
				revision++
				if err := o.verifyRecoveryHead(ctx, config, request, revision); err != nil {
					return nil, err
				}
			}
			ownerRequest := &LPBSRecoveryRequest{RemoteProfile: config.LPBSRemoteProfile, AppKey: config.LPBSAppKey, VariantKey: lpbsVariantKey(request.Channel), ExpectedRevision: revision, ExpectedPredecessor: request.ExpectedPredecessor, Action: request.Action, DataCompatibility: request.DataCompatibility, ArtifactIDs: request.RepairArtifactIDs, CandidateID: request.CandidateID, DestinationRevisionID: request.DestinationRevisionID, Halted: true, Reason: request.Confirmation, Confirmation: request.Confirmation, DryRun: request.DryRun}
			var ownerReceipt *LPBSRecoveryReceipt
			operation := "recover"
			if request.Action == "halt" {
				operation = "halt"
				ownerReceipt, err = lpbsRecovery.HaltChannel(ctx, ownerRequest)
			} else {
				recoveryOwner, supported := o.lpbsClient.(LPBSChannelRecoveryClient)
				if !supported {
					return nil, fmt.Errorf("lpbs recovery action %q is unsupported by the owner", request.Action)
				}
				ownerReceipt, err = recoveryOwner.RecoverChannel(ctx, ownerRequest)
			}
			if err != nil {
				return nil, err
			}
			if ownerReceipt == nil || !ownerReceipt.provesChange(ownerRequest, operation) {
				return nil, fmt.Errorf("lpbs recovery owner returned an incomplete or mismatched receipt")
			}
			if request.Action != "halt" && (ownerReceipt.CandidateID != request.CandidateID || ownerReceipt.DestinationRevisionID != request.DestinationRevisionID) {
				return nil, fmt.Errorf("lpbs recovery receipt does not preserve candidate and destination identity")
			}
			var receiptID string
			if !request.DryRun {
				receiptID = fmt.Sprintf("%s:lpbs:%s", request.ReleaseID, ownerReceipt.ExternalReceipt)
			}
			return &releases.RecoveryReceipt{ReceiptID: receiptID, ReleaseID: request.ReleaseID, CandidateID: request.CandidateID, DestinationRevisionID: request.DestinationRevisionID, DeploymentID: record.Revision.DestinationID, Action: request.Action, Outcome: ownerReceipt.Outcome, Health: ownerReceipt.Health, ExternalReceipt: ownerReceipt.ExternalReceipt, ObservedAt: ownerReceipt.ObservedAt, DryRun: ownerReceipt.DryRun}, nil
		}
	}
	if !ok {
		return nil, fmt.Errorf("cloud recovery owner is unavailable")
	}
	idempotencyKey := strings.TrimSpace(request.IdempotencyKey)
	if idempotencyKey == "" {
		idempotencyKey = strings.Join([]string{request.ReleaseID, request.Action, expectedBundleSHA, request.RepairBundleSHA256}, ":")
	}
	ownerReceipt, err := client.RecoverCloud(ctx, &CloudRecoveryRequest{
		DeploymentID: deploymentID, Action: request.Action, ExpectedBundleSHA: expectedBundleSHA,
		RepairBundleSHA: request.RepairBundleSHA256, DataCompatibility: request.DataCompatibility,
		IdempotencyKey: idempotencyKey, Confirmation: request.Confirmation, DryRun: request.DryRun,
		ReviewKey: request.ReviewKey, PreviewRef: request.PreviewRef,
	})
	if err != nil {
		return nil, err
	}
	if ownerReceipt == nil {
		return nil, fmt.Errorf("cloud recovery owner returned no receipt")
	}
	if request.Action != "halt" && strings.TrimSpace(ownerReceipt.BundleSHA256) == "" {
		return nil, fmt.Errorf("cloud recovery owner returned no repaired bundle identity")
	}
	receipt := &releases.RecoveryReceipt{
		ReceiptID: fmt.Sprintf("%s:%s", request.ReleaseID, ownerReceipt.ExternalReceipt), ReleaseID: request.ReleaseID,
		CandidateID: request.CandidateID, DestinationRevisionID: request.DestinationRevisionID, DeploymentID: ownerReceipt.DeploymentID,
		Action: ownerReceipt.Action, Outcome: ownerReceipt.Outcome, Health: ownerReceipt.Health,
		BundleSHA256: ownerReceipt.BundleSHA256, ExternalReceipt: ownerReceipt.ExternalReceipt, ObservedAt: ownerReceipt.ObservedAt, DryRun: ownerReceipt.DryRun,
		PreviewRef: ownerReceipt.PreviewRef, ReleaseDigest: ownerReceipt.ReleaseDigest,
	}
	return receipt, nil
}

// RecoveryControls reports the controls supported by the owner bound to an
// exact destination revision. It is deliberately capability based: a route
// must not advertise an action merely because the request type accepts it.
func (o *Orchestrator) RecoveryControls(ctx context.Context, destinationRevisionID string) ([]string, error) {
	if o == nil || o.releaseIdentity == nil {
		return nil, fmt.Errorf("release identity repository is unavailable")
	}
	record, err := o.releaseIdentity.GetDestinationRevision(ctx, strings.TrimSpace(destinationRevisionID))
	if err != nil || record == nil {
		if err != nil {
			return nil, fmt.Errorf("load recovery destination %q: %w", destinationRevisionID, err)
		}
		return nil, fmt.Errorf("load recovery destination %q: not found", destinationRevisionID)
	}
	if strings.EqualFold(record.Revision.Kind, "lpbs") {
		controls := make([]string, 0, 4)
		if _, supported := o.lpbsClient.(LPBSRecoveryClient); supported {
			controls = append(controls, "halt")
		}
		if _, supported := o.lpbsClient.(LPBSChannelRecoveryClient); supported {
			controls = append(controls, "withdraw", "rollback", "forward_repair")
		}
		return controls, nil
	}
	if _, supported := o.cloudClient.(CloudRecoveryClient); supported {
		return []string{"halt", "rollback", "forward_repair"}, nil
	}
	return nil, nil
}

// ObserveRelease obtains current health from the owner bound to a cloud
// destination. LPBS keeps its dedicated byte-and-version verifier; cloud
// reconciliation must use the cloud health contract instead of pretending
// that an LPBS check applies to every destination kind.
func (o *Orchestrator) ObserveRelease(ctx context.Context, release *releases.Release) (*releases.OwnerObservation, error) {
	if o == nil || release == nil {
		return nil, fmt.Errorf("release observation requires a release")
	}
	if o.releaseIdentity == nil {
		return nil, fmt.Errorf("release identity repository is unavailable")
	}
	record, err := o.releaseIdentity.GetDestinationRevision(ctx, strings.TrimSpace(release.DestinationRevisionID))
	if err != nil || record == nil {
		if err != nil {
			return nil, fmt.Errorf("load release destination %q: %w", release.DestinationRevisionID, err)
		}
		return nil, fmt.Errorf("load release destination %q: not found", release.DestinationRevisionID)
	}
	if strings.EqualFold(record.Revision.Kind, "lpbs") {
		return nil, fmt.Errorf("LPBS releases require the LPBS verifier")
	}
	client, ok := o.cloudClient.(CloudHealthClient)
	if !ok || strings.TrimSpace(release.DeploymentID) == "" {
		return nil, fmt.Errorf("cloud health owner or deployment identity is unavailable")
	}
	expected := expectedCloudReleaseDigest(release)
	result, err := client.CheckDeploymentHealth(ctx, DeploymentHealthRequest{DeploymentID: release.DeploymentID, ExpectedReleaseDigest: expected})
	if err != nil {
		return nil, err
	}
	if result == nil {
		return nil, fmt.Errorf("cloud health owner returned no observation")
	}
	if strings.TrimSpace(result.DeploymentID) != strings.TrimSpace(release.DeploymentID) {
		return nil, fmt.Errorf("cloud health owner observed deployment %q, expected %q", result.DeploymentID, release.DeploymentID)
	}
	if result.ObservedAt.IsZero() {
		return nil, fmt.Errorf("cloud health owner observation has no observed_at")
	}
	return &releases.OwnerObservation{
		DeploymentID:          result.DeploymentID,
		TargetID:              "cloud:" + result.DeploymentID,
		ExpectedReleaseDigest: expected,
		ObservedReleaseDigest: result.ObservedReleaseDigest,
		Healthy:               result.Healthy,
		ObservedAt:            result.ObservedAt,
		Detail:                result.Explain(),
	}, nil
}

func expectedCloudReleaseDigest(release *releases.Release) string {
	if release == nil {
		return ""
	}
	for i := len(release.PublicationReceipts) - 1; i >= 0; i-- {
		receipt := release.PublicationReceipts[i]
		if (strings.HasPrefix(receipt.TargetID, "cloud:") || receipt.Producer == cloudReceiptProducerRef) && strings.TrimSpace(receipt.ArtifactDigest) != "" {
			return receipt.ArtifactDigest
		}
	}
	return release.ArtifactDigest
}

// GetCloudRecoveryOperation performs an exact, read-only lookup through the
// configured S2C client. It is used only to reconcile an operation already
// started by an authorized human.
func (o *Orchestrator) GetCloudRecoveryOperation(ctx context.Context, deploymentID, operationID string) (*releases.CloudRecoveryOperation, error) {
	reader, ok := o.cloudClient.(releases.CloudRecoveryOperationReader)
	if !ok {
		return nil, fmt.Errorf("cloud recovery readback is unavailable")
	}
	return reader.GetCloudRecoveryOperation(ctx, deploymentID, operationID)
}

// FindCloudRecoveryOperation reconciles a lost first read by DM's durable key.
func (o *Orchestrator) FindCloudRecoveryOperation(ctx context.Context, deploymentID, idempotencyKey string) (*releases.CloudRecoveryOperation, error) {
	reader, ok := o.cloudClient.(releases.CloudRecoveryOperationReader)
	if !ok {
		return nil, fmt.Errorf("cloud recovery readback is unavailable")
	}
	return reader.FindCloudRecoveryOperation(ctx, deploymentID, idempotencyKey)
}
