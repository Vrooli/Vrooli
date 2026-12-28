package releases

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
)

// Bind the first deployment to the exact profile, region, acquisition policy,
// and clean source the operator reviewed before any provider work can begin.
func (h *Handler) bindCloudStaging(ctx context.Context, body *StartRequest) error {
	if err := body.validateStagingInput(); err != nil {
		return err
	}
	record, err := h.stagingIntent(ctx, body.CandidateID)
	if err != nil {
		return err
	}
	intent := record.CandidateIntent
	if !record.coversStaging(body) {
		return errors.New("the staging candidate intent does not match the approved profile and source")
	}
	if err := intent.validateStagingManifest(body); err != nil {
		return err
	}
	candidate, err := h.identity.GetCandidate(ctx, body.CandidateID)
	if err != nil || candidate == nil || candidate.ID != body.CandidateID {
		return errors.New("staging candidate is unavailable")
	}
	if err := intent.validateStagingBundle(candidate, body.CloudBundleSHA256); err != nil {
		return err
	}
	body.CloudCandidateReleaseDigest = intent.SourceReleaseDigest
	body.CloudCandidateSourceRevision = intent.CandidateCommit
	return nil
}

func (body *StartRequest) validateStagingInput() error {
	if !body.stagingOrderKey() || !body.CloudRunPreflight || body.CloudBundlePath != "" || body.CloudBundleSizeBytes != 0 || body.CloudReviewedPlanDigest != "" || body.CloudCandidateReleaseDigest != "" || body.CloudCandidateSourceRevision != "" || body.CloudAcquireIdempotencyKey != "" {
		return errors.New("staging requires one profile-scoped order key, preflight and no source or machine override")
	}
	return nil
}

func (h *Handler) stagingIntent(ctx context.Context, candidateID string) (*CandidateIntentRecord, error) {
	intents, ok := h.identity.(CandidateIntentRepository)
	if !ok {
		return nil, errors.New("staging candidate verification unavailable")
	}
	intentID, err := intents.CandidateIntentForCandidate(ctx, candidateID)
	if err != nil || intentID == "" {
		return nil, errors.New("staging candidate has no immutable intent")
	}
	record, err := intents.GetCandidateIntent(ctx, intentID)
	if err != nil || record == nil || record.ID != intentID {
		return nil, errors.New("staging candidate intent is unavailable")
	}
	bound, err := intents.CandidateIntentCandidate(ctx, intentID)
	if err != nil || bound != candidateID {
		return nil, errors.New("the staging intent is not bound to this candidate")
	}
	return record, nil
}

func (record *CandidateIntentRecord) coversStaging(body *StartRequest) bool {
	id, err := record.CandidateIntent.ID()
	return err == nil && id == record.ID && record.ProfileID == CloudA2ProfileID && record.Scenario == "web-console" &&
		record.Channel == "staging" && body.Channel == record.Channel && record.CandidateCommit == body.GitCommitHash &&
		record.DestinationRevisionID == body.DestinationRevisionID && record.AuthorizationEpoch == body.AuthorizationEpoch
}

func (intent CandidateIntent) validateStagingManifest(body *StartRequest) error {
	revision, manifest, err := CloudStagingDestination(intent.ProfileRevision, body.CloudAcquireRegion)
	if err != nil {
		return err
	}
	expected, err := revision.Identity()
	if err != nil || expected != intent.DestinationRevisionID {
		return errors.New("the staging region, policy or template changed since review")
	}
	var supplied, want map[string]any
	if json.Unmarshal(body.CloudManifest, &supplied) != nil || json.Unmarshal([]byte(manifest), &want) != nil || !reflect.DeepEqual(supplied, want) {
		return errors.New("staging manifest differs from the reviewed template")
	}
	return nil
}

func (intent CandidateIntent) validateStagingBundle(candidate *CandidateRecord, digest string) error {
	sha := strings.TrimPrefix(digest, "sha256:")
	if len(sha) != 64 || strings.Trim(sha, "0123456789abcdef") != "" {
		return errors.New("staging needs an exact cloud bundle checksum")
	}
	if candidate.Candidate.ProfileRevision != intent.ProfileRevision || strings.TrimPrefix(candidate.Candidate.BuildInputs["cloud_bundle_sha256"], "sha256:") != sha {
		return errors.New("staging checksum differs from the qualified source bundle")
	}
	if len(intent.Targets) != 1 || intent.Targets[0].Format != "tar.gz" || !matchesFinalizedArtifact(intent, candidate) || !sameCloudDigest(candidate.Candidate.Artifacts[0].Digest, sha) {
		return errors.New("Web Console staging requires the signed Linux cloud bundle")
	}
	return nil
}
