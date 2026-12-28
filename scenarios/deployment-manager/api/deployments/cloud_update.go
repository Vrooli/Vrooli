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

// Both the read-only preview and the reviewed apply identify the candidate
// with the same owner request. The latter also binds the serving baseline.
func (r CloudDeploymentUpdatePreviewRequest) ownerRequest() *s2cdeploymentsv1.PreviewDeploymentUpdateRequest {
	if !cloudFieldsPresent(r.DeploymentID, r.TargetID, r.CandidateID, r.CandidateReleaseDigest, r.CandidateSourceRevision, r.DataCompatibility) {
		return nil
	}
	return &s2cdeploymentsv1.PreviewDeploymentUpdateRequest{
		DeploymentId: r.DeploymentID, TargetId: r.TargetID, CandidateId: r.CandidateID,
		CandidateReleaseDigest: r.CandidateReleaseDigest, CandidateSourceRevision: r.CandidateSourceRevision,
		ManifestJson: r.ManifestJSON, CandidateBundleSha256: r.CandidateBundleSHA256,
		CandidateBundleSizeBytes: r.CandidateBundleSizeBytes, CandidateBundlePath: r.CandidateBundlePath,
		DataCompatibility: r.DataCompatibility,
	}
}

func (r CloudDeploymentUpdatePreviewRequest) matchesPreview(value *s2cdeploymentsv1.DeploymentUpdatePreview) bool {
	return value.GetSchemaVersion() == "1" && value.GetDeploymentId() == r.DeploymentID && value.GetTargetId() == r.TargetID &&
		value.GetCandidateId() == r.CandidateID && value.GetCandidateReleaseDigest() == r.CandidateReleaseDigest &&
		value.GetCandidateSourceRevision() == r.CandidateSourceRevision && value.GetDataCompatibility() == r.DataCompatibility
}

func (r CloudDeploymentUpdatePreviewRequest) hasReviewedBundle(value *s2cdeploymentsv1.DeploymentUpdatePreview) bool {
	// S2C can supply missing bundle facts but must echo any that DM already knows.
	return cloudFieldsPresent(value.GetCandidateBundleSha256(), value.GetTargetFingerprint(),
		value.GetCandidateManifestDigest(), value.GetPlanDigest(), value.GetPreviewJson()) &&
		value.GetCandidateBundleSizeBytes() > 0 &&
		(r.CandidateBundleSHA256 == "" || value.GetCandidateBundleSha256() == r.CandidateBundleSHA256) &&
		(r.CandidateBundleSizeBytes <= 0 || value.GetCandidateBundleSizeBytes() == r.CandidateBundleSizeBytes)
}

// PreviewCloudDeploymentUpdate asks S2C to compile a proposed update against
// an existing deployment. The call is read-only and returns owner-produced
// target, candidate and plan identity for a later review flow.
func (c *HTTPCloudHealthClient) PreviewCloudDeploymentUpdate(ctx context.Context, request CloudDeploymentUpdatePreviewRequest) (*CloudDeploymentUpdatePreview, error) {
	candidate := request.ownerRequest()
	if candidate == nil {
		return nil, errors.New("cloud update preview requires deployment, target, candidate, manifest, bundle facts and data compatibility")
	}
	client, err := c.generatedDeploymentClient(ctx)
	if err != nil {
		return nil, err
	}
	response, err := client.PreviewDeploymentUpdate(ctx, connect.NewRequest(candidate))
	if err != nil {
		return nil, fmt.Errorf("preview S2C deployment update: %w", err)
	}
	value := response.Msg
	if !request.matchesPreview(value) || !request.hasReviewedBundle(value) {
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

func (r *CloudDeploymentRequest) reviewedCandidate() *s2cdeploymentsv1.PreviewDeploymentUpdateRequest {
	if r == nil || r.Review == nil || r.ExpectedDeploymentFence == 0 ||
		!cloudFieldsPresent(r.ReviewedPlanDigest, r.RequestKey, r.ExpectedTargetFingerprint, r.ExpectedCurrentBundleSHA256, r.ExpectedCurrentReleaseDigest) {
		return nil
	}
	return CloudDeploymentUpdatePreviewRequest{
		DeploymentID: r.ExistingDeploymentID, TargetID: r.TargetID, CandidateID: r.Review.CandidateID,
		CandidateReleaseDigest: r.CandidateReleaseDigest, CandidateSourceRevision: r.CandidateSourceRevision,
		ManifestJSON: string(r.Manifest), CandidateBundleSHA256: r.BundleSHA256,
		CandidateBundleSizeBytes: r.BundleSizeBytes, CandidateBundlePath: r.BundlePath,
		DataCompatibility: r.DataCompatibility,
	}.ownerRequest()
}

func (r *CloudDeploymentRequest) matchesAdmission(value *s2cdeploymentsv1.DeploymentUpdateAdmission) bool {
	return value.GetSchemaVersion() == "1" && value.GetDeploymentId() == r.ExistingDeploymentID &&
		value.GetCandidateId() == r.Review.CandidateID && value.GetCandidateReleaseDigest() == r.CandidateReleaseDigest &&
		value.GetTargetId() == r.TargetID && value.GetTargetFingerprint() == r.ExpectedTargetFingerprint &&
		value.GetDeploymentFence() == r.ExpectedDeploymentFence && value.GetPlanDigest() == r.ReviewedPlanDigest &&
		value.GetRequestKey() == r.RequestKey
}

// ApplyCloudDeploymentUpdate asks S2C to atomically stage the exact reviewed
// candidate and admit its durable operation. S2C recomputes the plan and checks
// the complete current baseline before persisting either the candidate or an
// operation row.
func (c *HTTPCloudHealthClient) ApplyCloudDeploymentUpdate(ctx context.Context, request *CloudDeploymentRequest) (*CloudDeploymentUpdateAdmission, error) {
	candidate := request.reviewedCandidate()
	if candidate == nil {
		return nil, errors.New("reviewed cloud update apply requires exact candidate, target, baseline, bundle, and request identities")
	}
	client, err := c.generatedDeploymentClient(ctx)
	if err != nil {
		return nil, err
	}
	response, err := client.ApplyDeploymentUpdate(ctx, connect.NewRequest(&s2cdeploymentsv1.ApplyDeploymentUpdateRequest{
		Candidate:          candidate,
		ReviewedPlanDigest: request.ReviewedPlanDigest, RequestKey: request.RequestKey, RunPreflight: request.RunPreflight,
		ExpectedTargetFingerprint: request.ExpectedTargetFingerprint, ExpectedDeploymentFence: request.ExpectedDeploymentFence,
		ExpectedCurrentBundleSha256: request.ExpectedCurrentBundleSHA256, ExpectedCurrentReleaseDigest: request.ExpectedCurrentReleaseDigest,
	}))
	if err != nil {
		return nil, fmt.Errorf("apply reviewed S2C deployment update: %w", err)
	}
	value := response.Msg
	if !request.matchesAdmission(value) || !cloudFieldsPresent(value.GetOperationId(), value.GetState()) {
		return nil, errors.New("S2C update admission is incomplete or does not match the reviewed candidate and baseline")
	}
	return &CloudDeploymentUpdateAdmission{
		DeploymentID: value.GetDeploymentId(), OperationID: value.GetOperationId(), CandidateID: value.GetCandidateId(), CandidateReleaseDigest: value.GetCandidateReleaseDigest(),
		TargetID: value.GetTargetId(), TargetFingerprint: value.GetTargetFingerprint(), DeploymentFence: value.GetDeploymentFence(),
		PlanDigest: value.GetPlanDigest(), RequestKey: value.GetRequestKey(), State: value.GetState(), Replayed: value.GetReplayed(),
	}, nil
}
