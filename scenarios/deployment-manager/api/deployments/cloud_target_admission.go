package deployments

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"

	"deployment-manager/releases"
	validationv1 "github.com/vrooli/vrooli/packages/proto/gen/go/test-genie/v1/validation"
	"google.golang.org/protobuf/encoding/protojson"
)

type cloudTargetVerificationRecord = releases.CloudJourneyRecord

type cloudTargetVerificationAdmission struct {
	request       *validationv1.CreateEvidenceProductionRequest
	record        cloudTargetVerificationRecord
	requestDigest string
}

func (o *Orchestrator) cloudVerificationCandidate(ctx context.Context, candidateID string) (*releases.FinalizedCandidateIntent, error) {
	if o == nil || o.releaseIdentity == nil {
		return nil, fmt.Errorf("release identity repository is unavailable for target verification")
	}
	intents, ok := o.releasesRepo.(releases.CandidateIntentRepository)
	if !ok {
		return nil, fmt.Errorf("candidate intent repository is unavailable for target verification")
	}
	candidate, err := o.releaseIdentity.GetCandidate(ctx, candidateID)
	if err != nil || candidate == nil || candidate.ID != candidateID {
		return nil, fmt.Errorf("exact finalized release candidate %q is unavailable", candidateID)
	}
	intentID, err := intents.CandidateIntentForCandidate(ctx, candidate.ID)
	if err != nil || strings.TrimSpace(intentID) == "" {
		return nil, fmt.Errorf("candidate intent binding is unavailable for candidate %q", candidate.ID)
	}
	intent, err := boundCloudIntent(ctx, intents, candidate.ID, intentID)
	if err != nil {
		return nil, err
	}
	return &releases.FinalizedCandidateIntent{Candidate: candidate, Intent: intent}, nil
}

func boundCloudIntent(ctx context.Context, intents releases.CandidateIntentRepository, candidateID, intentID string) (*releases.CandidateIntentRecord, error) {
	intentRecord, err := intents.GetCandidateIntent(ctx, intentID)
	if err != nil || intentRecord == nil || intentRecord.ID != intentID {
		return nil, fmt.Errorf("candidate intent %q is unavailable", intentID)
	}
	boundCandidate, err := intents.CandidateIntentCandidate(ctx, intentID)
	if err != nil || boundCandidate != candidateID {
		return nil, fmt.Errorf("candidate intent %q does not bind the exact finalized candidate", intentID)
	}
	intent, err := intentRecord.CandidateIntent.Canonical()
	if err != nil {
		return nil, fmt.Errorf("canonicalize candidate intent: %w", err)
	}
	canonicalIntentID, err := intent.ID()
	if err != nil || canonicalIntentID != intentID {
		return nil, fmt.Errorf("candidate intent record ID does not match its canonical immutable identity")
	}
	return &releases.CandidateIntentRecord{ID: intentID, CandidateIntent: intent}, nil
}

func matchesCloudCandidate(req releases.DeployRequest, finalized *releases.FinalizedCandidateIntent) bool {
	candidate, intent := finalized.Candidate, finalized.Intent
	return candidate.Candidate.SourceRevision == intent.CandidateCommit && candidate.Candidate.ProfileRevision == intent.ProfileRevision &&
		candidate.Candidate.PolicyDigest == intent.PolicyDigest && candidate.ArtifactManifestDigest == req.ArtifactDigest &&
		req.GitCommitHash == intent.CandidateCommit && req.ProfileID == intent.ProfileID && req.DestinationRevisionID == intent.DestinationRevisionID &&
		effectiveChannel(req.Channel, "") == intent.Channel && req.AuthorizationEpoch == intent.AuthorizationEpoch
}

// Validate the single finalized artifact before using the shared release
// qualification builder. Canonicalize a copy so stored records stay immutable.
func verifiedCloudQualification(req releases.DeployRequest, finalized *releases.FinalizedCandidateIntent) (*validationv1.CreateEvidenceProductionRequest, error) {
	if !matchesCloudCandidate(req, finalized) {
		return nil, fmt.Errorf("release request, candidate, and immutable candidate intent do not match")
	}
	candidate, intent := *finalized.Candidate, finalized.Intent
	if len(candidate.Candidate.Artifacts) != 1 || len(intent.Targets) != 1 || candidate.Candidate.Artifacts[0].Target != intent.Targets[0] {
		return nil, fmt.Errorf("target verification requires the exact single finalized S2D candidate artifact")
	}
	artifact := candidate.Candidate.Artifacts[0]
	artifact.Digest = strings.TrimSpace(artifact.Digest)
	if !strings.HasPrefix(artifact.ImmutableRef, "s2d-custody:") || !isLowerHexSHA256(normalizedSHA256(artifact.Digest)) {
		return nil, fmt.Errorf("candidate artifact is not bound to an S2D custody object")
	}
	if scenario := cloudManifestScenario(req.CloudManifest); scenario != "" && scenario != intent.Scenario {
		return nil, fmt.Errorf("cloud manifest scenario %q does not match candidate scenario %q", scenario, intent.Scenario)
	}
	candidate.Candidate.Artifacts = []releases.CandidateArtifact{artifact}
	return releases.CandidateQualificationRequest(&candidate, intent), nil
}

func (r CloudDeploymentReceipt) matchesVerificationTarget(req releases.DeployRequest, scenario string) bool {
	return r.DeploymentID != "" && (req.CloudExistingDeploymentID == "" || r.DeploymentID == req.CloudExistingDeploymentID) &&
		r.TargetKey != "" && r.DestinationDomain != "" && r.OperationID != "" && r.ScenarioID == scenario
}

func (r CloudDeploymentReceipt) verificationBinding(req releases.DeployRequest, intent *releases.CandidateIntentRecord) (*validationv1.CloudTargetVerification, error) {
	if !r.matchesVerificationTarget(req, intent.Scenario) {
		return nil, fmt.Errorf("S2C deployment receipt does not bind the exact target-verification operation")
	}
	// Canonical candidate intents require a nonempty source release digest.
	if r.ReleaseDigest != intent.SourceReleaseDigest || (req.CloudCandidateReleaseDigest != "" && req.CloudCandidateReleaseDigest != intent.SourceReleaseDigest) {
		return nil, fmt.Errorf("S2C release digest does not match the immutable S2C source digest in CandidateIntent")
	}
	bundleSHA := normalizedSHA256(r.BundleSHA256)
	if req.CloudBundleSHA256 == "" || bundleSHA != normalizedSHA256(req.CloudBundleSHA256) {
		return nil, fmt.Errorf("S2C deployed bundle SHA256 does not match the release request")
	}
	if !isLowerHexSHA256(bundleSHA) {
		return nil, fmt.Errorf("S2C deployment receipt has no canonical deployed bundle SHA256")
	}
	origin, err := releases.CloudReceiptHTTPSOrigin(r.DestinationDomain)
	if err != nil {
		return nil, err
	}
	return &validationv1.CloudTargetVerification{
		DeploymentId: r.DeploymentID, TargetKey: r.TargetKey, HttpsOrigin: origin,
		ExpectedS2CReleaseDigest: intent.SourceReleaseDigest, ExpectedDeployedBundleSha256: bundleSHA,
	}, nil
}

func (r CloudDeploymentReceipt) verificationTargets(req releases.DeployRequest, artifactTarget string) ([]string, error) {
	if req.CloudTargetID != "" && req.CloudTargetID != r.TargetKey {
		return nil, fmt.Errorf("S2C deployment target key differs from the reviewed cloud destination")
	}
	if r.TargetKey == artifactTarget {
		return []string{artifactTarget}, nil
	}
	// Test Genie requires both the platform and the reviewed server. A first
	// staging order has a bound Compute Manager machine but no prior deployment.
	staging := req.CloudComputeManagerInstanceID != "" && req.ProfileID == releases.CloudA2ProfileID &&
		strings.HasPrefix(req.CloudTargetID, "machine:") && r.DestinationDomain == "staging.vrooli.com"
	if req.CloudTargetID == "" || (req.CloudExistingDeploymentID == "" && !staging) {
		return nil, fmt.Errorf("S2C deployment target key is not one of the finalized candidate targets")
	}
	return []string{artifactTarget, r.TargetKey}, nil
}

func (o *Orchestrator) cloudTargetVerificationAdmission(ctx context.Context, req releases.DeployRequest, cloudReceipt CloudDeploymentReceipt, idempotencyKey string) (*cloudTargetVerificationAdmission, error) {
	finalized, err := o.cloudVerificationCandidate(ctx, req.CandidateID)
	if err != nil {
		return nil, err
	}
	request, err := verifiedCloudQualification(req, finalized)
	if err != nil {
		return nil, err
	}
	binding, err := cloudReceipt.verificationBinding(req, finalized.Intent)
	if err != nil {
		return nil, err
	}
	targets, err := cloudReceipt.verificationTargets(req, request.S2DCandidateArtifact.Target)
	if err != nil {
		return nil, err
	}
	request.ReleaseQualification.Targets = targets
	request.CloudTargetVerification = binding
	request.Producer = cloudTargetVerificationProducer
	request.CallerExecutionId = req.OperationID
	request.IdempotencyKey = strings.TrimSpace(idempotencyKey)
	if request.IdempotencyKey == "" {
		request.IdempotencyKey = releases.CloudTargetVerificationIdempotencyKey(req.OperationID)
	}
	identityDigest, err := (protojson.MarshalOptions{UseProtoNames: true}).Marshal(request)
	if err != nil {
		return nil, fmt.Errorf("encode target-verification identity: %w", err)
	}
	hash := sha256.Sum256(identityDigest)
	record := cloudTargetVerificationRecord{Binding: binding, ReleaseQualification: request.ReleaseQualification, S2DCandidateArtifact: request.S2DCandidateArtifact}
	return &cloudTargetVerificationAdmission{request: request, record: record, requestDigest: "sha256:" + hex.EncodeToString(hash[:])}, nil
}

func normalizedSHA256(value string) string {
	return strings.TrimPrefix(strings.TrimSpace(value), "sha256:")
}

func isLowerHexSHA256(value string) bool {
	if len(value) != 64 || value != strings.ToLower(value) {
		return false
	}
	for _, char := range value {
		if !((char >= '0' && char <= '9') || (char >= 'a' && char <= 'f')) {
			return false
		}
	}
	return true
}
