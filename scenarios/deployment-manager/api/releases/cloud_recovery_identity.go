package releases

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

func (h *Handler) resolveRecoveredCandidate(ctx context.Context, release *Release, identity cloudRecoveryIdentity, releaseDigest string) (*CandidateIntentRecord, *CandidateRecord, error) {
	intents, ok := h.identity.(CandidateIntentSourceDigestRepository)
	if !ok {
		return nil, nil, errors.New("DM candidate intent repository is unavailable for recovered release verification")
	}
	if identity.ScenarioID == "" || identity.TargetKey == "" {
		return nil, nil, errors.New("recovered cloud scenario and target identity are incomplete")
	}
	digest := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(releaseDigest), "sha256:"))
	matches, err := intents.CandidateIntentsBySourceReleaseDigest(ctx, digest)
	if err != nil {
		return nil, nil, fmt.Errorf("resolve recovered release candidate: %w", err)
	}
	var eligible []FinalizedCandidateIntent
	for _, match := range matches {
		if !identity.matchesCandidate(match, release.ProfileID, digest) {
			continue
		}
		eligible = append(eligible, match)
	}
	if len(eligible) != 1 {
		if len(eligible) == 0 {
			return nil, nil, errors.New("no finalized CandidateIntent and S2D artifact exactly bind the recovered release digest to this profile, scenario, and target")
		}
		return nil, nil, fmt.Errorf("recovered release digest ambiguously binds %d finalized candidates for this profile, scenario, and target", len(eligible))
	}
	return eligible[0].Intent, eligible[0].Candidate, nil
}

type cloudRecoveryIdentity struct {
	DeploymentID        string
	CurrentBundleSHA256 string
	LastGoodRelease     string
	ReviewRef           string
	TargetKey           string
	ScenarioID          string
	DestinationDomain   string
}

func (identity cloudRecoveryIdentity) matchesCandidate(match FinalizedCandidateIntent, profileID, digest string) bool {
	intent := match.Intent.CandidateIntent
	candidate := match.Candidate
	if match.Intent.ID == "" ||
		candidate == nil ||
		intent.ProfileID != profileID ||
		intent.Scenario != identity.ScenarioID ||
		intent.SourceReleaseDigest != digest ||
		len(intent.Targets) != 1 ||
		intent.Targets[0].ID != identity.TargetKey {
		return false
	}
	return matchesRecoveredArtifact(intent, candidate)
}

func matchesRecoveredArtifact(intent CandidateIntent, candidate *CandidateRecord) bool {
	return len(candidate.Candidate.Artifacts) == 1 &&
		candidate.Candidate.Artifacts[0].Target == intent.Targets[0] &&
		strings.HasPrefix(candidate.Candidate.Artifacts[0].ImmutableRef, "s2d-custody:") &&
		candidate.Candidate.SourceRevision == intent.CandidateCommit &&
		candidate.Candidate.ProfileRevision == intent.ProfileRevision &&
		candidate.Candidate.PolicyDigest == intent.PolicyDigest
}

type recoveryDeployment struct {
	Receipt struct {
		DeploymentID      string `json:"deployment_id"`
		BundleSHA256      string `json:"bundle_sha256"`
		ReleaseDigest     string `json:"release_digest"`
		TargetKey         string `json:"target_key"`
		ScenarioID        string `json:"scenario_id"`
		DestinationDomain string `json:"destination_domain"`
	} `json:"receipt"`
	Publication struct {
		ReviewRef                string `json:"review_ref"`
		ReleaseDigest            string `json:"release_digest"`
		ActivatedReleaseDigest   string `json:"activated_release_digest"`
		PredecessorReleaseDigest string `json:"predecessor_release_digest"`
		State                    string `json:"state"`
	} `json:"publication"`
}

func (h *Handler) cloudRecoveryIdentity(ctx context.Context, operation *Operation, step *CloudStep, release *Release) (cloudRecoveryIdentity, error) {
	if operation == nil || step == nil || release == nil || step.DeploymentID == "" || release.DeploymentID != step.DeploymentID {
		return cloudRecoveryIdentity{}, errors.New("DM release and cloud-step deployment identities do not match")
	}
	var deploymentReceipt recoveryDeployment
	if err := json.Unmarshal(step.Receipt, &deploymentReceipt); err != nil {
		return cloudRecoveryIdentity{}, fmt.Errorf("decode persisted S2C deployment receipt: %w", err)
	}
	currentDigest := deploymentReceipt.digest()
	if !deploymentReceipt.failed(step, currentDigest) {
		return cloudRecoveryIdentity{}, errors.New("no durable failed health observation or exact failed target journey is available to bind recovery")
	}
	if err := h.checkRecoveryPublication(ctx, release, deploymentReceipt, currentDigest); err != nil {
		return cloudRecoveryIdentity{}, err
	}
	return deploymentReceipt.identity(step)
}

func (deploymentReceipt recoveryDeployment) digest() string {
	currentDigest := deploymentReceipt.Publication.ActivatedReleaseDigest
	if currentDigest == "" {
		currentDigest = deploymentReceipt.Publication.ReleaseDigest
	}
	if currentDigest == "" {
		currentDigest = deploymentReceipt.Receipt.ReleaseDigest
	}
	return currentDigest
}

func (deploymentReceipt recoveryDeployment) failed(step *CloudStep, currentDigest string) bool {
	healthFailure := false
	var health struct {
		Healthy      bool   `json:"healthy"`
		DeploymentID string `json:"deployment_id"`
	}
	if len(step.VerificationReceipt) > 0 && json.Unmarshal(step.VerificationReceipt, &health) == nil {
		healthFailure = !health.Healthy && health.DeploymentID == step.DeploymentID
	}
	journeyFailure := false
	if !healthFailure && step.VerificationState == "passed" && step.TargetVerificationState == "failed" {
		_, verifyErr := targetJourneyFailure(step, step.DeploymentID, currentDigest, deploymentReceipt.Receipt.BundleSHA256, deploymentReceipt.Receipt.TargetKey)
		journeyFailure = verifyErr == nil
	}
	return healthFailure || journeyFailure
}

func (h *Handler) checkRecoveryPublication(ctx context.Context, release *Release, deploymentReceipt recoveryDeployment, currentDigest string) error {
	publications, ok := h.repo.(PublicationReceiptRepository)
	if !ok {
		return errors.New("DM publication receipt store is unavailable")
	}
	stored, err := publications.ListPublicationReceipts(ctx, release.ID)
	if err != nil {
		return fmt.Errorf("read DM publication receipt: %w", err)
	}
	matched := false
	for _, candidate := range stored {
		if !deploymentReceipt.matchesPublication(candidate, release, currentDigest) {
			continue
		}
		if candidate.PredecessorArtifactDigest != deploymentReceipt.Publication.PredecessorReleaseDigest || candidate.ReviewKey != deploymentReceipt.Publication.ReviewRef {
			return errors.New("stored DM publication receipt does not match the S2C predecessor or review binding")
		}
		matched = true
		break
	}
	if !matched {
		return errors.New("no exact trusted DM publication receipt binds the failed release to S2C publication history")
	}
	return nil
}

func (deploymentReceipt recoveryDeployment) matchesPublication(candidate PublicationReceipt, release *Release, currentDigest string) bool {
	return candidate.Producer == "scenario-to-cloud" &&
		candidate.DestinationObject != "" &&
		candidate.ExternalReceipt != "" &&
		candidate.Outcome == ReceiptVerified &&
		candidate.DestinationRevisionID == release.DestinationRevisionID &&
		candidate.CandidateID == release.CandidateID &&
		candidate.DestinationObject == deploymentReceipt.Receipt.DeploymentID &&
		candidate.ArtifactDigest == currentDigest
}

func (deploymentReceipt recoveryDeployment) identity(step *CloudStep) (cloudRecoveryIdentity, error) {
	if deploymentReceipt.Receipt.DeploymentID != step.DeploymentID || deploymentReceipt.Receipt.BundleSHA256 == "" || deploymentReceipt.Publication.State != "published" || deploymentReceipt.Publication.PredecessorReleaseDigest == "" || deploymentReceipt.Publication.ReviewRef == "" {
		return cloudRecoveryIdentity{}, errors.New("persisted S2C publication lacks the exact current, last-good, or review binding")
	}
	return cloudRecoveryIdentity{DeploymentID: step.DeploymentID, CurrentBundleSHA256: deploymentReceipt.Receipt.BundleSHA256, LastGoodRelease: deploymentReceipt.Publication.PredecessorReleaseDigest, ReviewRef: deploymentReceipt.Publication.ReviewRef, TargetKey: deploymentReceipt.Receipt.TargetKey, ScenarioID: deploymentReceipt.Receipt.ScenarioID, DestinationDomain: deploymentReceipt.Receipt.DestinationDomain}, nil
}

func validateCloudRecoveryOperation(owner CloudRecoveryOperation, expected cloudRecoveryIdentity, step *CloudStep) string {
	switch {
	case owner.OperationID == "":
		return "S2C returned no recovery operation ID"
	case owner.DeploymentID != expected.DeploymentID || owner.DeploymentID != step.DeploymentID:
		return "S2C recovery belongs to a different deployment"
	case owner.IdempotencyKey != step.RecoveryIdempotencyKey:
		return "S2C recovery idempotency key does not match the DM-owned key"
	case owner.Action != "rollback" && owner.Action != "forward_repair":
		return "S2C recovery action is not a supported rollback or forward repair"
	}
	return validateRecoveryBinding(owner, expected)
}

func validateRecoveryBinding(owner CloudRecoveryOperation, expected cloudRecoveryIdentity) string {
	switch {
	case !sameSHA256(owner.ExpectedCurrentBundleSHA256, expected.CurrentBundleSHA256):
		return "S2C recovery current bundle does not match the failed DM release"
	case !sameSHA256(owner.LastGoodReleaseDigest, expected.LastGoodRelease):
		return "S2C recovery last-good release does not match the trusted DM publication predecessor"
	case owner.ReleaseDigest == "":
		return "S2C recovery binding has no resulting release digest"
	case owner.Action == "rollback" && !sameSHA256(owner.ReleaseDigest, expected.LastGoodRelease):
		return "S2C rollback binding release digest does not match the trusted DM publication predecessor"
	case owner.ReviewRef != expected.ReviewRef:
		return "S2C recovery review does not match the published DM release"
	case owner.DataCompatibility != "compatible":
		return "S2C recovery does not carry the required compatible data-state qualification"
	case strings.TrimSpace(owner.PreviewRef) == "":
		return "S2C recovery has no owner-issued preview identity"
	default:
		return ""
	}
}

func sameSHA256(left, right string) bool {
	left = strings.ToLower(strings.TrimPrefix(strings.TrimSpace(left), "sha256:"))
	right = strings.ToLower(strings.TrimPrefix(strings.TrimSpace(right), "sha256:"))
	return left != "" && left == right
}

type terminalRecoveryReceipt struct {
	SchemaVersion   int    `json:"schema_version"`
	DeploymentID    string `json:"deployment_id"`
	OperationID     string `json:"operation_id"`
	Action          string `json:"action"`
	Outcome         string `json:"outcome"`
	Health          string `json:"health"`
	BundleSHA256    string `json:"bundle_sha256"`
	ExternalReceipt string `json:"external_receipt"`
	ObservedAt      string `json:"observed_at"`
	DryRun          bool   `json:"dry_run"`
	PreviewRef      string `json:"preview_ref"`
	ReviewKey       string `json:"review_key"`
	ReleaseDigest   string `json:"release_digest"`
}

func validateCloudRecoveryReceipt(owner CloudRecoveryOperation, expected cloudRecoveryIdentity, step *CloudStep, release *Release) (json.RawMessage, RecoveryReceipt, error) {
	var receipt terminalRecoveryReceipt
	if len(owner.ReceiptJSON) == 0 || json.Unmarshal(owner.ReceiptJSON, &receipt) != nil {
		return nil, RecoveryReceipt{}, errors.New("S2C succeeded without a decodable terminal receipt")
	}
	observedAt, err := time.Parse(time.RFC3339Nano, receipt.ObservedAt)
	if err != nil || !receipt.matchesOperation(owner, expected) || !receipt.matchesRelease(owner, expected) {
		return nil, RecoveryReceipt{}, errors.New("S2C terminal recovery receipt is incomplete or mismatched")
	}
	if step.RecoveryPreviewRef != "" && step.RecoveryPreviewRef != owner.PreviewRef {
		return nil, RecoveryReceipt{}, errors.New("S2C terminal rollback preview differs from the DM attached preview")
	}
	return append(json.RawMessage(nil), owner.ReceiptJSON...), RecoveryReceipt{
		ReceiptID: fmt.Sprintf("%s:%s", release.ID, receipt.ExternalReceipt), ReleaseID: release.ID,
		CandidateID: release.CandidateID, DestinationRevisionID: release.DestinationRevisionID,
		DeploymentID: receipt.DeploymentID, Action: receipt.Action, Outcome: receipt.Outcome,
		Health: receipt.Health, BundleSHA256: receipt.BundleSHA256, ReleaseDigest: receipt.ReleaseDigest, ExternalReceipt: receipt.ExternalReceipt,
		ObservedAt: observedAt, DryRun: false, PreviewRef: receipt.PreviewRef,
	}, nil
}

func (receipt terminalRecoveryReceipt) matchesOperation(owner CloudRecoveryOperation, expected cloudRecoveryIdentity) bool {
	wantOutcome := map[string]string{"rollback": "rolled_back", "forward_repair": "forward_repaired"}[owner.Action]
	return receipt.SchemaVersion == 1 &&
		receipt.DeploymentID == expected.DeploymentID &&
		receipt.OperationID == owner.OperationID &&
		receipt.Action == owner.Action &&
		receipt.Outcome == wantOutcome &&
		receipt.Health == "healthy" &&
		receipt.ExternalReceipt != "" &&
		!receipt.DryRun &&
		receipt.BundleSHA256 != ""
}

func (receipt terminalRecoveryReceipt) matchesRelease(owner CloudRecoveryOperation, expected cloudRecoveryIdentity) bool {
	return receipt.PreviewRef == owner.PreviewRef &&
		receipt.ReviewKey == expected.ReviewRef &&
		sameSHA256(receipt.ReleaseDigest, owner.ReleaseDigest) &&
		(owner.Action != "rollback" || sameSHA256(receipt.ReleaseDigest, expected.LastGoodRelease))
}
