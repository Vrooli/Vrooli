package server

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"deployment-manager/deployments"
	"deployment-manager/readiness"
	"deployment-manager/releases"
)

const existingCloudUpdatePreviewCriterion = "existing-cloud-update-preview"
const existingCloudUpdatePreviewBinding = "deployment-manager.cloud.update-preview"

type cloudUpdatePreviewClient interface {
	PreviewCloudDeploymentUpdate(context.Context, deployments.CloudDeploymentUpdatePreviewRequest) (*deployments.CloudDeploymentUpdatePreview, error)
}

type existingCloudUpdatePreviewProducer struct {
	identities releases.IdentityRepository
	intents    releases.CandidateIntentRepository
	client     cloudUpdatePreviewClient
	now        func() time.Time
}

// Collect is intentionally unavailable: this evidence requires an explicit
// typed input in PrepareReview and must not be reconstructed from stale rows.
func (p existingCloudUpdatePreviewProducer) Collect(context.Context, readiness.ReviewIdentity, readiness.Item) (readiness.EvidenceItem, error) {
	return readiness.EvidenceItem{}, fmt.Errorf("existing cloud update preview requires typed PrepareReview inputs")
}

func (p existingCloudUpdatePreviewProducer) CollectForPrepare(ctx context.Context, identity readiness.ReviewIdentity, criterion readiness.Item, request *readiness.PrepareRequest) (readiness.EvidenceItem, error) {
	if criterion.ID != existingCloudUpdatePreviewCriterion || criterion.ProducerBinding() != existingCloudUpdatePreviewBinding {
		return readiness.EvidenceItem{}, fmt.Errorf("cloud update preview producer cannot collect criterion %q", criterion.ID)
	}
	if request == nil {
		return readiness.EvidenceItem{}, fmt.Errorf("readiness preparation context is unavailable")
	}
	input := request.ExistingCloudUpdatePreview
	if strings.TrimSpace(identity.DestinationRevisionID) == "" || strings.TrimSpace(identity.CandidateID) == "" {
		if input != nil {
			return readiness.EvidenceItem{}, fmt.Errorf("cloud update preview inputs require a release-bound candidate and destination")
		}
		return p.notApplicable(identity, criterion, "review is not bound to a durable destination revision"), nil
	}

	return p.collectDestination(ctx, identity, criterion, input)
}

func (p existingCloudUpdatePreviewProducer) collectDestination(ctx context.Context, identity readiness.ReviewIdentity, criterion readiness.Item, input *readiness.ExistingCloudUpdatePreviewInput) (readiness.EvidenceItem, error) {
	if p.identities == nil {
		return readiness.EvidenceItem{}, fmt.Errorf("release identity repository is not configured")
	}
	destination, err := p.identities.GetDestinationRevision(ctx, identity.DestinationRevisionID)
	if err != nil {
		return readiness.EvidenceItem{}, fmt.Errorf("read destination revision: %w", err)
	}
	if destination == nil || destination.ID != identity.DestinationRevisionID {
		return readiness.EvidenceItem{}, fmt.Errorf("destination revision %q is unavailable", identity.DestinationRevisionID)
	}
	if !strings.EqualFold(strings.TrimSpace(destination.Revision.Kind), "cloud") {
		if input != nil {
			return readiness.EvidenceItem{}, fmt.Errorf("existing cloud update preview input is invalid for destination kind %q", destination.Revision.Kind)
		}
		return p.notApplicable(identity, criterion, "destination is not an existing scenario-to-cloud deployment"), nil
	}
	if input == nil {
		return readiness.EvidenceItem{}, fmt.Errorf("existing cloud destination requires an owner-backed update preview input")
	}
	if strings.TrimSpace(input.DeploymentID) == "" || input.DeploymentID != destination.Revision.DestinationID {
		return readiness.EvidenceItem{}, fmt.Errorf("preview deployment id does not match the durable destination revision")
	}

	return p.collectCandidate(ctx, identity, criterion, input)
}

func (p existingCloudUpdatePreviewProducer) collectCandidate(ctx context.Context, identity readiness.ReviewIdentity, criterion readiness.Item, input *readiness.ExistingCloudUpdatePreviewInput) (readiness.EvidenceItem, error) {
	candidate, err := p.identities.GetCandidate(ctx, identity.CandidateID)
	if err != nil || candidate == nil || candidate.ID != identity.CandidateID || strings.TrimSpace(candidate.Candidate.SourceRevision) == "" {
		return readiness.EvidenceItem{}, fmt.Errorf("exact S2C release source revision is unavailable from candidate %q", identity.CandidateID)
	}

	intent, err := p.sourceIntent(ctx, identity)
	if err != nil {
		return readiness.EvidenceItem{}, err
	}
	if strings.TrimSpace(input.CandidateReleaseDigest) == "" {
		return readiness.EvidenceItem{}, fmt.Errorf("exact cloud update preview requires candidate_release_digest from the S2C release owner")
	}

	if !previewIntentMatches(intent, identity, candidate, input) {
		return readiness.EvidenceItem{}, fmt.Errorf("selected S2C release and readiness identity do not match candidate %q immutable source intent", identity.CandidateID)
	}

	return p.requestPreview(ctx, identity, criterion, input)
}

func (p existingCloudUpdatePreviewProducer) sourceIntent(ctx context.Context, identity readiness.ReviewIdentity) (*releases.CandidateIntentRecord, error) {
	if p.intents == nil {
		return nil, fmt.Errorf("candidate intent repository is unavailable for exact cloud source binding")
	}
	intentID, err := p.intents.CandidateIntentForCandidate(ctx, identity.CandidateID)
	if err != nil || strings.TrimSpace(intentID) == "" {
		return nil, fmt.Errorf("immutable source intent is unavailable for candidate %q", identity.CandidateID)
	}
	intent, err := p.intents.GetCandidateIntent(ctx, intentID)
	if err != nil || intent == nil || intent.ID != intentID || intent.SourceReleaseDigest == "" {
		return nil, fmt.Errorf("immutable source intent %q is unavailable for candidate %q", intentID, identity.CandidateID)
	}

	return intent, nil
}

func previewIntentMatches(intent *releases.CandidateIntentRecord, identity readiness.ReviewIdentity, candidate *releases.CandidateRecord, input *readiness.ExistingCloudUpdatePreviewInput) bool {
	if intent.SourceReleaseDigest != input.CandidateReleaseDigest || intent.CandidateCommit != candidate.Candidate.SourceRevision || candidate.ArtifactManifestDigest != identity.ArtifactDigest {
		return false
	}
	return intentReviewMatches(intent, identity)
}

func intentReviewMatches(intent *releases.CandidateIntentRecord, identity readiness.ReviewIdentity) bool {
	return intent.CandidateCommit == identity.CandidateCommit && intent.Scenario == identity.Scenario && intent.ProfileID == identity.ProfileID && intent.DestinationRevisionID == identity.DestinationRevisionID && intent.Channel == identity.Channel && int(intent.PolicyVersion) == identity.PolicyVersion && intent.AuthorizationEpoch == identity.AuthorizationEpoch && previewTargetsMatch(intent, identity)
}

func previewTargetsMatch(intent *releases.CandidateIntentRecord, identity readiness.ReviewIdentity) bool {
	intentTargets := make(map[string]struct{}, len(intent.Targets))
	for _, target := range intent.Targets {
		intentTargets[target.ID] = struct{}{}
	}

	if len(intentTargets) != len(identity.Targets) {
		return false
	}
	for _, target := range identity.Targets {
		if _, ok := intentTargets[target]; !ok {
			return false
		}
	}
	return true
}

func (p existingCloudUpdatePreviewProducer) requestPreview(ctx context.Context, identity readiness.ReviewIdentity, criterion readiness.Item, input *readiness.ExistingCloudUpdatePreviewInput) (readiness.EvidenceItem, error) {
	if p.client == nil {
		return readiness.EvidenceItem{}, fmt.Errorf("scenario-to-cloud preview owner is unavailable")
	}
	preview, err := p.client.PreviewCloudDeploymentUpdate(ctx, deployments.CloudDeploymentUpdatePreviewRequest{
		DeploymentID: input.DeploymentID, TargetID: input.TargetID, CandidateID: identity.CandidateID,
		CandidateReleaseDigest:  input.CandidateReleaseDigest,
		CandidateSourceRevision: identity.CandidateCommit,
		ManifestJSON:            input.ManifestJSON, CandidateBundleSHA256: input.CandidateBundleSHA256,
		CandidateBundleSizeBytes: input.CandidateBundleSizeBytes, CandidateBundlePath: input.CandidateBundlePath,
		DataCompatibility: input.DataCompatibility,
	})
	if err != nil {
		return readiness.EvidenceItem{}, fmt.Errorf("compile existing cloud update preview: %w", err)
	}

	if !completeOwnerPreview(preview) || preview.DeploymentID != input.DeploymentID || preview.TargetID != input.TargetID || preview.CandidateID != identity.CandidateID || preview.CandidateReleaseDigest != input.CandidateReleaseDigest || preview.CandidateSourceRevision != identity.CandidateCommit {
		return readiness.EvidenceItem{}, fmt.Errorf("scenario-to-cloud preview owner returned incomplete review identity")
	}

	return p.previewEvidence(identity, criterion, preview)
}

func completeOwnerPreview(preview *deployments.CloudDeploymentUpdatePreview) bool {
	return preview != nil && !preview.CurrentDeploymentObservedAt.IsZero() && preview.DeploymentFence != 0 && preview.CandidateBundleSizeBytes > 0 && !slices.Contains([]string{
		preview.PlanDigest, preview.TargetFingerprint, preview.CurrentBundleSHA256, preview.CurrentReleaseDigest, preview.CandidateManifestDigest, preview.CandidateBundleSHA256, preview.ChangeSummary, preview.DowntimeSummary, preview.RecoverySummary, preview.DataCompatibility, preview.DataCompatibilityEvidence,
	}, "")
}

func (p existingCloudUpdatePreviewProducer) previewEvidence(identity readiness.ReviewIdentity, criterion readiness.Item, preview *deployments.CloudDeploymentUpdatePreview) (readiness.EvidenceItem, error) {
	var previewFields map[string]any
	encodedPreview, err := json.Marshal(preview)
	if err != nil {
		return readiness.EvidenceItem{}, fmt.Errorf("encode scenario-to-cloud preview evidence: %w", err)
	}
	if err := json.Unmarshal(encodedPreview, &previewFields); err != nil {
		return readiness.EvidenceItem{}, fmt.Errorf("decode scenario-to-cloud preview evidence: %w", err)
	}
	previewFields["current_deployment_observed_at_scope"] = "deployment record last_deployed_at; not a live target observation"
	detail, err := json.Marshal(previewFields)
	if err != nil {
		return readiness.EvidenceItem{}, fmt.Errorf("encode scenario-to-cloud preview evidence: %w", err)
	}
	now := time.Now().UTC()
	if p.now != nil {
		now = p.now().UTC()
	}
	return readiness.EvidenceItem{
		CriterionID: criterion.ID, Status: readiness.SignalPassed, Applicability: "applicable",
		Producer: "deployment-manager", ProducerVersion: "s2c-update-preview-v1",
		CandidateCommit: identity.CandidateCommit, ArtifactDigest: identity.ArtifactDigest,
		Target: "cloud:" + preview.DeploymentID, Environment: identity.Channel, PolicyVersion: identity.PolicyVersion,
		ObservedAt: now, Reference: "scenario-to-cloud:update-preview:" + preview.PlanDigest,
		Detail: string(detail),
	}, nil
}

func (p existingCloudUpdatePreviewProducer) notApplicable(identity readiness.ReviewIdentity, criterion readiness.Item, reason string) readiness.EvidenceItem {
	now := time.Now().UTC()
	if p.now != nil {
		now = p.now().UTC()
	}
	return readiness.EvidenceItem{
		CriterionID: criterion.ID, Status: readiness.SignalNotApplicable, Applicability: "not_applicable",
		ApplicabilityReason: reason, Producer: "deployment-manager", ProducerVersion: "s2c-update-preview-v1",
		CandidateCommit: identity.CandidateCommit, ArtifactDigest: identity.ArtifactDigest,
		Target: strings.Join(identity.Targets, ","), Environment: identity.Channel, PolicyVersion: identity.PolicyVersion,
		ObservedAt: now, Reference: "applicability:" + criterion.Applicability, Detail: reason,
	}
}

// cloudUpdatePreviewFromEvidence projects a cloud update preview only from the
// exact persisted readiness evidence row. Approval consumers use this typed
// projection instead of trusting a request-provided plan digest.
func cloudUpdatePreviewFromEvidence(ctx context.Context, repository releases.IdentityRepository, identity readiness.ReviewIdentity, evidence []readiness.EvidenceItem) (*releases.CloudUpdatePreview, error) {
	if strings.TrimSpace(identity.DestinationRevisionID) == "" {
		return nil, nil
	}
	if repository == nil {
		return nil, fmt.Errorf("release identity repository is not configured")
	}
	destination, err := repository.GetDestinationRevision(ctx, identity.DestinationRevisionID)
	if err != nil {
		return nil, fmt.Errorf("read approved destination revision: %w", err)
	}
	if destination == nil || destination.ID != identity.DestinationRevisionID {
		return nil, fmt.Errorf("approved destination revision %q is unavailable", identity.DestinationRevisionID)
	}
	if !strings.EqualFold(strings.TrimSpace(destination.Revision.Kind), "cloud") {
		return nil, nil
	}

	return approvedCloudPreview(evidence, identity, destination.Revision.DestinationID)
}

func uniquePreviewEvidence(evidence []readiness.EvidenceItem) (*readiness.EvidenceItem, error) {
	var matched *readiness.EvidenceItem
	for index := range evidence {
		item := &evidence[index]
		if item.CriterionID != existingCloudUpdatePreviewCriterion {
			continue
		}
		if matched != nil {
			return nil, fmt.Errorf("readiness review has duplicate existing cloud update preview evidence")
		}
		matched = item
	}
	if matched == nil || matched.Status != readiness.SignalPassed || matched.Applicability != "applicable" || matched.Producer != "deployment-manager" || matched.ProducerVersion != "s2c-update-preview-v1" || matched.ObservedAt.IsZero() {
		return nil, fmt.Errorf("approved cloud readiness is missing current owner-produced update preview evidence")
	}

	return matched, nil
}

func approvedCloudPreview(evidence []readiness.EvidenceItem, identity readiness.ReviewIdentity, destinationID string) (*releases.CloudUpdatePreview, error) {
	matched, err := uniquePreviewEvidence(evidence)
	if err != nil {
		return nil, err
	}
	var preview releases.CloudUpdatePreview
	if err := json.Unmarshal([]byte(matched.Detail), &preview); err != nil {
		return nil, fmt.Errorf("decode persisted S2C update preview evidence: %w", err)
	}

	if preview.SchemaVersion != "1" || preview.DeploymentID != destinationID || preview.CandidateID != identity.CandidateID || matched.Reference != "scenario-to-cloud:update-preview:"+preview.PlanDigest || !previewFieldsPresent(preview) {
		return nil, fmt.Errorf("persisted S2C update preview does not match the approved candidate and destination")
	}
	return &preview, nil
}

func previewFieldsPresent(preview releases.CloudUpdatePreview) bool {
	return preview.DeploymentFence != 0 && preview.CandidateBundleSizeBytes > 0 && !preview.CurrentDeploymentObservedAt.IsZero() && allPresent(
		preview.TargetID, preview.TargetFingerprint, preview.CurrentBundleSHA256, preview.CurrentReleaseDigest, preview.CandidateManifestDigest, preview.CandidateBundleSHA256, preview.PlanDigest, preview.ChangeSummary, preview.DowntimeSummary, preview.RecoverySummary, preview.DataCompatibility, preview.DataCompatibilityEvidence,
	)
}

func allPresent(values ...string) bool {
	for _, value := range values {
		if strings.TrimSpace(value) == "" {
			return false
		}
	}
	return true
}
