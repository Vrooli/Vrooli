package deployments

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"connectrpc.com/connect"
	s2cdeploymentsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-to-cloud/v1/deployments"
)

// GetCloudRecoveryOperation reads one exact human-started S2C recovery. This
// path is read-only: DM never invokes the owner's Start RPC.
// PreviewCloudDeploymentUpdate asks S2C to compile a proposed update against
// an existing deployment. The call is read-only and returns owner-produced
// target, candidate and plan identity for a later review flow.
func (c *HTTPCloudHealthClient) PreviewCloudDeploymentUpdate(ctx context.Context, request CloudDeploymentUpdatePreviewRequest) (*CloudDeploymentUpdatePreview, error) {
	if strings.TrimSpace(request.DeploymentID) == "" || strings.TrimSpace(request.TargetID) == "" || strings.TrimSpace(request.CandidateID) == "" || strings.TrimSpace(request.CandidateReleaseDigest) == "" || strings.TrimSpace(request.CandidateSourceRevision) == "" || strings.TrimSpace(request.DataCompatibility) == "" {
		return nil, errors.New("cloud update preview requires deployment, target, candidate, manifest, bundle facts and data compatibility")
	}
	client, err := c.generatedDeploymentClient(ctx)
	if err != nil {
		return nil, err
	}
	response, err := client.PreviewDeploymentUpdate(ctx, connect.NewRequest(&s2cdeploymentsv1.PreviewDeploymentUpdateRequest{
		DeploymentId: request.DeploymentID, TargetId: request.TargetID, CandidateId: request.CandidateID,
		CandidateReleaseDigest:  request.CandidateReleaseDigest,
		CandidateSourceRevision: request.CandidateSourceRevision,
		ManifestJson:            request.ManifestJSON, CandidateBundleSha256: request.CandidateBundleSHA256,
		CandidateBundleSizeBytes: request.CandidateBundleSizeBytes, CandidateBundlePath: request.CandidateBundlePath,
		DataCompatibility: request.DataCompatibility,
	}))
	if err != nil {
		return nil, fmt.Errorf("preview S2C deployment update: %w", err)
	}
	value := response.Msg
	if value == nil || value.GetSchemaVersion() != "1" || value.GetDeploymentId() != request.DeploymentID || value.GetTargetId() != request.TargetID || value.GetCandidateId() != request.CandidateID || value.GetCandidateReleaseDigest() != request.CandidateReleaseDigest || value.GetCandidateSourceRevision() != request.CandidateSourceRevision || (request.CandidateBundleSHA256 != "" && value.GetCandidateBundleSha256() != request.CandidateBundleSHA256) || (request.CandidateBundleSizeBytes > 0 && value.GetCandidateBundleSizeBytes() != request.CandidateBundleSizeBytes) || strings.TrimSpace(value.GetCandidateBundleSha256()) == "" || value.GetCandidateBundleSizeBytes() <= 0 || value.GetDataCompatibility() != request.DataCompatibility || strings.TrimSpace(value.GetTargetFingerprint()) == "" || strings.TrimSpace(value.GetCandidateManifestDigest()) == "" || strings.TrimSpace(value.GetPlanDigest()) == "" || strings.TrimSpace(value.GetPreviewJson()) == "" {
		return nil, errors.New("S2C deployment update preview is incomplete or does not match the requested identity")
	}
	observedAt, err := time.Parse(time.RFC3339Nano, strings.TrimSpace(value.GetCurrentDeploymentObservedAt()))
	if err != nil {
		return nil, errors.New("S2C deployment update preview has no valid current deployment observation timestamp")
	}
	return &CloudDeploymentUpdatePreview{
		SchemaVersion: value.GetSchemaVersion(), DeploymentID: value.GetDeploymentId(), TargetID: value.GetTargetId(),
		TargetFingerprint: value.GetTargetFingerprint(), DeploymentFence: value.GetDeploymentFence(),
		CurrentBundleSHA256: value.GetCurrentBundleSha256(), CurrentReleaseDigest: value.GetCurrentReleaseDigest(),
		CandidateID: value.GetCandidateId(), CandidateManifestDigest: value.GetCandidateManifestDigest(),
		CandidateReleaseDigest:  value.GetCandidateReleaseDigest(),
		CandidateSourceRevision: value.GetCandidateSourceRevision(),
		CandidateSourceDirty:    value.GetCandidateSourceDirty(), CandidateReleaseTrustMode: value.GetCandidateReleaseTrustMode(),
		CandidateReleaseSignerKeyID: value.GetCandidateReleaseSignerKeyId(),
		CandidateBundleSHA256:       value.GetCandidateBundleSha256(), CandidateBundleSizeBytes: value.GetCandidateBundleSizeBytes(),
		PlanDigest: value.GetPlanDigest(), PreviewJSON: value.GetPreviewJson(), ChangeSummary: value.GetChangeSummary(),
		DataEffects: append([]string(nil), value.GetDataEffects()...), DowntimeSummary: value.GetDowntimeSummary(),
		RecoverySummary: value.GetRecoverySummary(), DataCompatibility: value.GetDataCompatibility(),
		DataCompatibilityEvidence:   value.GetDataCompatibilityEvidence(),
		CurrentDeploymentObservedAt: observedAt.UTC(),
	}, nil
}

// ApplyCloudDeploymentUpdate asks S2C to atomically stage the exact reviewed
// candidate and admit its durable operation. S2C recomputes the plan and checks
// the complete current baseline before persisting either the candidate or an
// operation row.
func (c *HTTPCloudHealthClient) ApplyCloudDeploymentUpdate(ctx context.Context, request *CloudDeploymentRequest) (*CloudDeploymentUpdateAdmission, error) {
	if request == nil || strings.TrimSpace(request.ExistingDeploymentID) == "" || strings.TrimSpace(request.TargetID) == "" || strings.TrimSpace(request.ReviewedPlanDigest) == "" || strings.TrimSpace(request.CandidateReleaseDigest) == "" || strings.TrimSpace(request.CandidateSourceRevision) == "" || strings.TrimSpace(request.RequestKey) == "" || strings.TrimSpace(request.DataCompatibility) == "" || strings.TrimSpace(request.ExpectedTargetFingerprint) == "" || request.ExpectedDeploymentFence == 0 || strings.TrimSpace(request.ExpectedCurrentBundleSHA256) == "" || strings.TrimSpace(request.ExpectedCurrentReleaseDigest) == "" || request.Review == nil || strings.TrimSpace(request.Review.CandidateID) == "" {
		return nil, errors.New("reviewed cloud update apply requires exact candidate, target, baseline, bundle, and request identities")
	}
	client, err := c.generatedDeploymentClient(ctx)
	if err != nil {
		return nil, err
	}
	response, err := client.ApplyDeploymentUpdate(ctx, connect.NewRequest(&s2cdeploymentsv1.ApplyDeploymentUpdateRequest{
		Candidate: &s2cdeploymentsv1.PreviewDeploymentUpdateRequest{
			DeploymentId: request.ExistingDeploymentID, TargetId: request.TargetID, CandidateId: request.Review.CandidateID,
			CandidateReleaseDigest:  request.CandidateReleaseDigest,
			CandidateSourceRevision: request.CandidateSourceRevision,
			ManifestJson:            string(request.Manifest), CandidateBundleSha256: request.BundleSHA256,
			CandidateBundleSizeBytes: request.BundleSizeBytes, CandidateBundlePath: request.BundlePath,
			DataCompatibility: request.DataCompatibility,
		},
		ReviewedPlanDigest: request.ReviewedPlanDigest, RequestKey: request.RequestKey, RunPreflight: request.RunPreflight,
		ExpectedTargetFingerprint: request.ExpectedTargetFingerprint, ExpectedDeploymentFence: request.ExpectedDeploymentFence,
		ExpectedCurrentBundleSha256: request.ExpectedCurrentBundleSHA256, ExpectedCurrentReleaseDigest: request.ExpectedCurrentReleaseDigest,
	}))
	if err != nil {
		return nil, fmt.Errorf("apply reviewed S2C deployment update: %w", err)
	}
	value := response.Msg
	if value == nil || value.GetSchemaVersion() != "1" || value.GetDeploymentId() != request.ExistingDeploymentID || value.GetCandidateId() != request.Review.CandidateID || value.GetCandidateReleaseDigest() != request.CandidateReleaseDigest || value.GetTargetId() != request.TargetID || value.GetTargetFingerprint() != request.ExpectedTargetFingerprint || value.GetDeploymentFence() != request.ExpectedDeploymentFence || value.GetPlanDigest() != request.ReviewedPlanDigest || value.GetRequestKey() != request.RequestKey || strings.TrimSpace(value.GetOperationId()) == "" || strings.TrimSpace(value.GetState()) == "" {
		return nil, errors.New("S2C update admission is incomplete or does not match the reviewed candidate and baseline")
	}
	return &CloudDeploymentUpdateAdmission{
		DeploymentID: value.GetDeploymentId(), OperationID: value.GetOperationId(), CandidateID: value.GetCandidateId(), CandidateReleaseDigest: value.GetCandidateReleaseDigest(),
		TargetID: value.GetTargetId(), TargetFingerprint: value.GetTargetFingerprint(), DeploymentFence: value.GetDeploymentFence(),
		PlanDigest: value.GetPlanDigest(), RequestKey: value.GetRequestKey(), State: value.GetState(), Replayed: value.GetReplayed(),
	}, nil
}
