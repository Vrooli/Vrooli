package server

import (
	"context"
	"errors"

	"deployment-manager/readiness"
	"deployment-manager/releases"
)

type readinessReleaseReader interface {
	releases.IdentityRepository
	PublishedPredecessor(context.Context, releases.PredecessorQuery) (*releases.Release, error)
}

type readinessReviewReader interface {
	Get(context.Context, string) (*readiness.Review, error)
}

type readinessPredecessorResolver struct {
	releases readinessReleaseReader
	reviews  readinessReviewReader
}

func (r readinessPredecessorResolver) LatestDeployed(ctx context.Context, identity readiness.ReviewIdentity, evidence []readiness.EvidenceItem) (*readiness.Predecessor, error) {
	preview, err := cloudUpdatePreviewFromEvidence(ctx, r.releases, identity, evidence)
	if err != nil {
		return nil, errors.New("The cloud destination or its current release could not be verified. Refresh the owner preview and prepare again")
	}
	item, err := r.releases.PublishedPredecessor(ctx, releases.PredecessorQuery{
		ProfileID: identity.ProfileID, Channel: identity.Channel, DestinationRevisionID: identity.DestinationRevisionID,
		Commit: identity.CandidateCommit, ArtifactDigest: identity.ArtifactDigest, Targets: identity.Targets,
		Scenario: identity.Scenario, Preview: preview,
	})
	if err != nil {
		var conflict releases.PredecessorConflict
		if errors.As(err, &conflict) {
			return nil, conflict
		}
		return nil, errors.New("The release history could not be read. Restore access to the ledger and prepare again")
	}
	if item == nil {
		return nil, nil
	}
	predecessor := &readiness.Predecessor{ReleaseID: item.ID, Commit: item.GitCommitHash, ArtifactDigest: item.ArtifactDigest}
	if item.ReadinessReviewKey == "" || r.reviews == nil {
		return predecessor, nil
	}
	review, err := r.reviews.Get(ctx, item.ReadinessReviewKey)
	if err != nil || review == nil {
		return predecessor, nil
	}
	// The published row and its readiness history must describe the same
	// build. A dangling or unrelated key cannot supply a policy version.
	expected := readiness.ReviewIdentity{
		Scenario: identity.Scenario, ProfileID: item.ProfileID, Channel: item.Channel, Targets: identity.Targets,
		CandidateCommit: item.GitCommitHash, ArtifactDigest: item.ArtifactDigest, PolicyVersion: review.Identity.PolicyVersion,
		CandidateID: item.CandidateID, DestinationRevisionID: item.DestinationRevisionID,
	}
	if item.CandidateID != "" {
		expected.AuthorizationEpoch = item.AuthorizationEpoch
	}
	key, err := expected.Key()
	storedKey, storedErr := review.Identity.Key()
	if err == nil && storedErr == nil && key == item.ReadinessReviewKey && storedKey == key {
		predecessor.PolicyVersion = review.Identity.PolicyVersion
	}
	return predecessor, nil
}
