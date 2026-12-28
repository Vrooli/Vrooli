package releases

import (
	"context"
	"errors"
	"strings"

	"connectrpc.com/connect"
	validationv1 "github.com/vrooli/vrooli/packages/proto/gen/go/test-genie/v1/validation"
	"google.golang.org/protobuf/proto"
)

type CloudQualificationReader interface {
	GetValidation(context.Context, *connect.Request[validationv1.GetValidationRequest]) (*connect.Response[validationv1.GetValidationResponse], error)
}

func (h *Handler) WithCloudQualification(client CloudQualificationReader) *Handler {
	h.cloudQualification = client
	return h
}

// CandidateQualificationRequest constructs the same immutable artifact and
// release bindings for dispatch and subsequent authorization.
func CandidateQualificationRequest(candidate *CandidateRecord, intent *CandidateIntentRecord) *validationv1.CreateEvidenceProductionRequest {
	a := candidate.Candidate.Artifacts[0]
	release := &validationv1.ReleaseQualificationIdentity{Scenario: intent.Scenario, ProfileId: intent.ProfileID, CandidateCommit: intent.CandidateCommit, ArtifactDigest: candidate.ArtifactManifestDigest, Targets: []string{a.Target.ID}, Channel: intent.Channel, PolicyVersion: intent.PolicyVersion, CandidateId: candidate.ID, DestinationRevisionId: intent.DestinationRevisionID, AuthorizationEpoch: intent.AuthorizationEpoch}
	s2d := &validationv1.S2DCandidateArtifactBinding{ObjectId: strings.TrimPrefix(a.ImmutableRef, "s2d-custody:"), TargetArtifactDigest: "sha256:" + strings.TrimPrefix(a.Digest, "sha256:"), Target: a.Target.ID, Platform: a.Target.Platform, SourceReleaseDigest: intent.SourceReleaseDigest,
		Qualification: &validationv1.S2DQualificationIdentity{Scenario: intent.Scenario, ProfileId: intent.ProfileID, CandidateCommit: intent.CandidateCommit, ArtifactManifestDigest: candidate.ArtifactManifestDigest, Target: a.Target.ID, Channel: intent.Channel, PolicyVersion: intent.PolicyVersion, CandidateId: candidate.ID, DestinationRevisionId: intent.DestinationRevisionID, AuthorizationEpoch: intent.AuthorizationEpoch}}
	key, producer := "dm-cloud-qualification:", "cloud-journey-qualification"
	if intent.Scenario == "landing-page-business-suite" {
		key, producer = "dm-lpbs-qualification:", "journey-qualification"
	}
	key += candidate.ID + ":" + intent.ID
	return &validationv1.CreateEvidenceProductionRequest{IdempotencyKey: key, Provider: intent.Scenario, Producer: producer, CandidateScenario: intent.Scenario, ExpectedCandidateIdentity: &validationv1.SourceIdentity{Commit: intent.CandidateCommit}, CallerScenario: "deployment-manager", CallerExecutionId: candidate.ID, PlanId: intent.ID, ReleaseQualification: release, S2DCandidateArtifact: s2d}

}

// Re-read the receipt before admission of a new cloud order or
// update. A replay or resume uses the durable operation instead.
func (h *Handler) verifyCloudQualification(ctx context.Context, profileID string, body StartRequest) error {
	id := body.CloudQualificationReceiptID
	repo, ok := h.identity.(CandidateIntentRepository)
	if id == "" || !ok || h.cloudQualification == nil {
		return errors.New("a Test Genie qualification receipt is required before deployment")
	}
	intentID, err := repo.CandidateIntentForCandidate(ctx, body.CandidateID)
	if err != nil || intentID == "" {
		return errors.New("the qualified build has no immutable intent")
	}
	intent, err := repo.GetCandidateIntent(ctx, intentID)
	if err != nil || intent == nil || intent.ID != intentID || intent.ProfileID != profileID || intent.DestinationRevisionID != body.DestinationRevisionID || intent.AuthorizationEpoch != body.AuthorizationEpoch || intent.CandidateCommit != body.GitCommitHash || intent.Channel != body.Channel {
		return errors.New("the cloud qualification intent does not match this release")
	}
	candidate, err := h.identity.GetCandidate(ctx, body.CandidateID)
	if err != nil || candidate == nil || candidate.ID != body.CandidateID || candidate.ArtifactManifestDigest != body.ArtifactDigest || len(intent.Targets) != 1 || !matchesFinalizedArtifact(intent.CandidateIntent, candidate) {
		return errors.New("the exact signed build is unavailable for cloud qualification")
	}
	expected := CandidateQualificationRequest(candidate, intent)
	result, err := h.cloudQualification.GetValidation(ctx, connect.NewRequest(&validationv1.GetValidationRequest{ReceiptId: id}))
	if err != nil || result == nil || result.Msg == nil {
		return errors.New("Test Genie could not confirm qualification, retry after service access is restored")
	}
	receipt := result.Msg.GetReceipt()
	if receipt.GetReceiptId() != id || receipt.GetState() != validationv1.ReceiptState_RECEIPT_STATE_SUCCEEDED || receipt.GetCloudTargetVerification() != nil || !proto.Equal(receipt.GetReleaseQualification(), expected.GetReleaseQualification()) || !proto.Equal(receipt.GetS2DCandidateArtifact(), expected.GetS2DCandidateArtifact()) {
		return errors.New("Test Genie has no successful journey receipt for this exact candidate and destination")
	}
	set := receipt.GetProducedEvidenceSet()
	if set.GetProducerReceiptId() != id || set.GetProducer() != expected.GetProducer() || set.GetTarget() != intent.Scenario || set.GetRunId() == "" || set.GetCatalogDigest() == "" || len(set.GetArtifacts()) == 0 || set.GetCandidateIdentity() == "" || set.GetCandidateIdentity() != receipt.GetAdmittedIdentity().GetIdentity() || receipt.GetAdmittedIdentity().GetCommit() != intent.CandidateCommit || receipt.GetObservedIdentity().GetCommit() != intent.CandidateCommit {
		return errors.New("Test Genie qualification is missing its retained evidence or exact source identity")
	}
	return nil
}
