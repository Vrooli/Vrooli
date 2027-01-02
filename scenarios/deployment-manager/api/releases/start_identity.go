package releases

import (
	"context"
	"fmt"
)

func (h *Handler) validateDurableIdentity(ctx context.Context, body StartRequest, channel string, platforms []string) error {
	candidate, err := h.releaseCandidate(ctx, body)
	if err != nil {
		return err
	}
	destination, err := h.identity.GetDestinationRevision(ctx, body.DestinationRevisionID)
	if err != nil || destination == nil {
		return fmt.Errorf("destination revision %q is not registered", body.DestinationRevisionID)
	}
	if destination.ID != body.DestinationRevisionID || destination.Revision.Channel != channel {
		return fmt.Errorf("destination revision %q is not bound to channel %q", body.DestinationRevisionID, channel)
	}

	return h.checkReleaseReview(ctx, body, channel, platforms, candidate.ID, destination.ID)
}

func (h *Handler) releaseCandidate(ctx context.Context, body StartRequest) (*CandidateRecord, error) {
	candidate, err := h.identity.GetCandidate(ctx, body.CandidateID)
	if err != nil || candidate == nil {
		return nil, fmt.Errorf("candidate %q is not registered", body.CandidateID)
	}
	if candidate.Candidate.SourceRevision != body.GitCommitHash {
		return nil, fmt.Errorf("candidate %q is bound to a different source revision", body.CandidateID)
	}
	manifestDigest, err := candidate.Candidate.ArtifactManifestDigest()
	if err != nil || manifestDigest != body.ArtifactDigest || manifestDigest != candidate.ArtifactManifestDigest {
		return nil, fmt.Errorf("candidate %q is not bound to the requested artifact manifest", body.CandidateID)
	}

	return candidate, nil
}

func (h *Handler) checkReleaseReview(ctx context.Context, body StartRequest, channel string, platforms []string, candidateID, destinationID string) error {
	review, err := h.identity.GetReview(ctx, body.ReadinessReviewKey)
	if err != nil || review == nil {
		return fmt.Errorf("review binding %q is not registered", body.ReadinessReviewKey)
	}
	if err := review.checkStart(body, channel, platforms, candidateID, destinationID); err != nil {
		return err
	}
	return h.checkReviewDigests(ctx, body, review.Binding)
}

func (review *ReviewRecord) checkStart(body StartRequest, channel string, platforms []string, candidateID, destinationID string) error {
	if review == nil || review.Status != "approved" || review.ApprovedAt == nil || review.RevokedAt != nil {
		return fmt.Errorf("review binding %q is not currently approved", body.ReadinessReviewKey)
	}
	return review.Binding.coversStart(body, channel, platforms, candidateID, destinationID)
}

func (binding ReviewBinding) coversStart(body StartRequest, channel string, platforms []string, candidateID, destinationID string) error {
	if binding.CandidateID != body.CandidateID || binding.DestinationRevisionID != body.DestinationRevisionID || binding.Channel != channel || binding.AuthorizationEpoch != body.AuthorizationEpoch || !sameStringSet(binding.Targets, platforms) {
		return fmt.Errorf("review binding %q does not cover the requested release identity", body.ReadinessReviewKey)
	}
	if binding.CandidateID != candidateID || binding.DestinationRevisionID != destinationID {
		return fmt.Errorf("review binding %q references a different durable identity", body.ReadinessReviewKey)
	}
	return nil
}

func (h *Handler) checkReviewDigests(ctx context.Context, body StartRequest, binding ReviewBinding) error {
	if h.readiness != nil {
		approval, err := h.readiness(ctx, body.ReadinessReviewKey)
		if err != nil || approval == nil {
			return fmt.Errorf("current readiness standing for %q is unavailable", body.ReadinessReviewKey)
		}
		if binding.EvidenceSetDigest == "" || binding.EvidenceSetDigest != approval.EvidenceSetDigest {
			return fmt.Errorf("review binding %q evidence digest is no longer current", body.ReadinessReviewKey)
		}
		if binding.PolicyDigest == "" || binding.PolicyDigest != approval.PolicyDigest {
			return fmt.Errorf("review binding %q policy digest is no longer current", body.ReadinessReviewKey)
		}
	}
	return nil
}

func operationIDForRelease(releaseID string) string {
	return "release-op-" + releaseID
}

func (op *Operation) belongsTo(release *Release) bool {
	return op.ID == operationIDForRelease(release.ID) && op.ReleaseID == release.ID &&
		op.ProfileID == release.ProfileID && op.IdempotencyKey == release.IdempotencyKey
}

func releasePlatforms(release *Release) []string {
	platforms := make([]string, 0, len(release.Platforms))
	for _, platform := range release.Platforms {
		platforms = append(platforms, platform.Platform)
	}
	return platforms
}

func sameStringSet(left, right []string) bool {
	if len(left) != len(right) {
		return false
	}
	counts := make(map[string]int, len(left))
	for _, value := range left {
		counts[value]++
	}
	for _, value := range right {
		if counts[value] == 0 {
			return false
		}
		counts[value]--
	}
	return true
}

func sameReleaseRequest(existing *Release, body StartRequest, channel string, platforms []string) bool {
	if existing == nil {
		return false
	}
	if !existing.matchesCandidate(body) || existing.ReleaseVersion != body.ReleaseVersion || existing.Channel != channel || existing.ReleaseNotes != body.ReleaseNotes {
		return false
	}
	if existing.ReadinessReviewKey != body.ReadinessReviewKey {
		return false
	}
	if (body.AuthorizationEpoch != 0 || existing.CandidateID != "") && existing.AuthorizationEpoch != body.AuthorizationEpoch {
		return false
	}
	return sameReleasePlatforms(existing.Platforms, platforms)
}

func sameReleasePlatforms(existing []ReleasePlatform, requested []string) bool {
	actual := make([]string, 0, len(existing))
	for _, platform := range existing {
		actual = append(actual, platform.Platform)
	}
	return sameStringSet(actual, requested)
}

func (existing *Release) matchesCandidate(body StartRequest) bool {
	return existing.ProfileID != "" && existing.GitCommitHash == body.GitCommitHash && existing.ArtifactDigest == body.ArtifactDigest && existing.CandidateID == body.CandidateID && existing.DestinationRevisionID == body.DestinationRevisionID
}
