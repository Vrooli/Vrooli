package deployments

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
	"time"

	"connectrpc.com/connect"
	"deployment-manager/releases"
	validationv1 "github.com/vrooli/vrooli/packages/proto/gen/go/test-genie/v1/validation"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/durationpb"
)

const (
	cloudTargetVerificationProducer = "target-journey-verification"
)

// CloudTargetVerificationClient is the authenticated Test Genie owner API.
// The orchestrator only starts or reads durable producer operations; it never
// calls a deployment target directly.
type CloudTargetVerificationClient interface {
	CreateEvidenceProduction(context.Context, *connect.Request[validationv1.CreateEvidenceProductionRequest]) (*connect.Response[validationv1.CreateEvidenceProductionResponse], error)
	GetValidation(context.Context, *connect.Request[validationv1.GetValidationRequest]) (*connect.Response[validationv1.GetValidationResponse], error)
	WaitValidation(context.Context, *connect.Request[validationv1.WaitValidationRequest]) (*connect.Response[validationv1.WaitValidationResponse], error)
}

type cloudTargetVerificationRecord struct {
	Binding              *validationv1.CloudTargetVerification      `json:"binding"`
	ReleaseQualification *validationv1.ReleaseQualificationIdentity `json:"release_qualification"`
	S2DCandidateArtifact *validationv1.S2DCandidateArtifactBinding  `json:"s2d_candidate_artifact"`
	Receipt              json.RawMessage                            `json:"receipt,omitempty"`
}

type cloudTargetVerificationAdmission struct {
	request       *validationv1.CreateEvidenceProductionRequest
	record        cloudTargetVerificationRecord
	requestDigest string
}

func (o *Orchestrator) cloudTargetVerificationAdmission(ctx context.Context, req releases.DeployRequest, cloudReceipt CloudDeploymentReceipt, idempotencyKey string) (*cloudTargetVerificationAdmission, error) {
	if o == nil || o.releaseIdentity == nil {
		return nil, fmt.Errorf("release identity repository is unavailable for target verification")
	}
	intents, ok := o.releasesRepo.(releases.CandidateIntentRepository)
	if !ok {
		return nil, fmt.Errorf("candidate intent repository is unavailable for target verification")
	}
	candidate, err := o.releaseIdentity.GetCandidate(ctx, req.CandidateID)
	if err != nil || candidate == nil || candidate.ID != req.CandidateID {
		return nil, fmt.Errorf("exact finalized release candidate %q is unavailable", req.CandidateID)
	}
	intentID, err := intents.CandidateIntentForCandidate(ctx, candidate.ID)
	if err != nil || strings.TrimSpace(intentID) == "" {
		return nil, fmt.Errorf("candidate intent binding is unavailable for candidate %q", candidate.ID)
	}
	intentRecord, err := intents.GetCandidateIntent(ctx, intentID)
	if err != nil || intentRecord == nil || intentRecord.ID != intentID {
		return nil, fmt.Errorf("candidate intent %q is unavailable", intentID)
	}
	boundCandidate, err := intents.CandidateIntentCandidate(ctx, intentID)
	if err != nil || boundCandidate != candidate.ID {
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
	if candidate.Candidate.SourceRevision != intent.CandidateCommit || candidate.Candidate.ProfileRevision != intent.ProfileRevision || candidate.Candidate.PolicyDigest != intent.PolicyDigest ||
		candidate.ArtifactManifestDigest != req.ArtifactDigest || req.GitCommitHash != intent.CandidateCommit || req.ProfileID != intent.ProfileID || req.DestinationRevisionID != intent.DestinationRevisionID ||
		effectiveChannel(req.Channel, "") != intent.Channel || req.AuthorizationEpoch != intent.AuthorizationEpoch {
		return nil, fmt.Errorf("release request, candidate, and immutable candidate intent do not match")
	}
	if len(candidate.Candidate.Artifacts) != 1 || len(intent.Targets) != 1 || candidate.Candidate.Artifacts[0].Target != intent.Targets[0] {
		return nil, fmt.Errorf("target verification requires the exact single finalized S2D candidate artifact")
	}
	artifact := candidate.Candidate.Artifacts[0]
	const custodyPrefix = "s2d-custody:"
	if !strings.HasPrefix(artifact.ImmutableRef, custodyPrefix) || !isLowerHexSHA256(normalizedSHA256(artifact.Digest)) {
		return nil, fmt.Errorf("candidate artifact is not bound to an S2D custody object")
	}
	if strings.TrimSpace(intent.Scenario) == "" {
		return nil, fmt.Errorf("target journey verification requires an exact candidate scenario")
	}
	if manifestScenario := cloudManifestScenario(req.CloudManifest); manifestScenario != "" && manifestScenario != intent.Scenario {
		return nil, fmt.Errorf("cloud manifest scenario %q does not match candidate scenario %q", manifestScenario, intent.Scenario)
	}
	if cloudReceipt.DeploymentID == "" || cloudReceipt.DeploymentID != req.CloudExistingDeploymentID && req.CloudExistingDeploymentID != "" || cloudReceipt.TargetKey == "" || cloudReceipt.DestinationDomain == "" || cloudReceipt.OperationID != req.OperationID || cloudReceipt.ScenarioID != intent.Scenario {
		return nil, fmt.Errorf("S2C deployment receipt does not bind the exact target-verification operation")
	}
	if cloudReceipt.ReleaseDigest == "" || cloudReceipt.ReleaseDigest != intent.SourceReleaseDigest || (req.CloudCandidateReleaseDigest != "" && req.CloudCandidateReleaseDigest != intent.SourceReleaseDigest) {
		return nil, fmt.Errorf("S2C release digest does not match the immutable S2C source digest in CandidateIntent")
	}
	if req.CloudBundleSHA256 == "" || normalizedSHA256(cloudReceipt.BundleSHA256) != normalizedSHA256(req.CloudBundleSHA256) {
		return nil, fmt.Errorf("S2C deployed bundle SHA256 does not match the release request")
	}
	bundleSHA := normalizedSHA256(cloudReceipt.BundleSHA256)
	if !isLowerHexSHA256(bundleSHA) {
		return nil, fmt.Errorf("S2C deployment receipt has no canonical deployed bundle SHA256")
	}
	origin, err := cloudReceiptHTTPSOrigin(cloudReceipt.DestinationDomain)
	if err != nil {
		return nil, err
	}
	targets := make([]string, 0, len(candidate.Candidate.Artifacts))
	targetKeyMatchesCandidate := false
	for _, candidateArtifact := range candidate.Candidate.Artifacts {
		targets = append(targets, candidateArtifact.Target.ID)
		if candidateArtifact.Target.ID == cloudReceipt.TargetKey {
			targetKeyMatchesCandidate = true
		}
	}
	if !targetKeyMatchesCandidate {
		return nil, fmt.Errorf("S2C deployment target key is not one of the finalized candidate targets")
	}
	releaseQualification := &validationv1.ReleaseQualificationIdentity{
		Scenario: intent.Scenario, ProfileId: intent.ProfileID, CandidateCommit: intent.CandidateCommit,
		ArtifactDigest: candidate.ArtifactManifestDigest, Targets: targets, Channel: intent.Channel, PolicyVersion: intent.PolicyVersion,
		CandidateId: candidate.ID, DestinationRevisionId: intent.DestinationRevisionID, AuthorizationEpoch: intent.AuthorizationEpoch,
	}
	s2d := &validationv1.S2DCandidateArtifactBinding{
		ObjectId: strings.TrimPrefix(artifact.ImmutableRef, custodyPrefix), TargetArtifactDigest: normalizeSHA256Prefix(artifact.Digest),
		Target: artifact.Target.ID, Platform: artifact.Target.Platform, SourceReleaseDigest: intent.SourceReleaseDigest,
		Qualification: &validationv1.S2DQualificationIdentity{Scenario: intent.Scenario, ProfileId: intent.ProfileID, CandidateCommit: intent.CandidateCommit,
			ArtifactManifestDigest: candidate.ArtifactManifestDigest, Target: artifact.Target.ID, Channel: intent.Channel, PolicyVersion: intent.PolicyVersion,
			CandidateId: candidate.ID, DestinationRevisionId: intent.DestinationRevisionID, AuthorizationEpoch: intent.AuthorizationEpoch},
	}
	binding := &validationv1.CloudTargetVerification{
		DeploymentId: cloudReceipt.DeploymentID, TargetKey: cloudReceipt.TargetKey, HttpsOrigin: origin,
		ExpectedS2CReleaseDigest: intent.SourceReleaseDigest, ExpectedDeployedBundleSha256: bundleSHA,
	}
	key := strings.TrimSpace(idempotencyKey)
	if key == "" {
		key = releases.CloudTargetVerificationIdempotencyKey(req.OperationID)
	}
	request := &validationv1.CreateEvidenceProductionRequest{
		IdempotencyKey: key, Provider: intent.Scenario, Producer: cloudTargetVerificationProducer,
		CandidateScenario: intent.Scenario, ExpectedCandidateIdentity: &validationv1.SourceIdentity{Commit: intent.CandidateCommit},
		CallerScenario: "deployment-manager", CallerExecutionId: req.OperationID, PlanId: intentID,
		ReleaseQualification: releaseQualification, S2DCandidateArtifact: s2d, CloudTargetVerification: binding,
	}
	identityDigest, err := (protojson.MarshalOptions{UseProtoNames: true}).Marshal(request)
	if err != nil {
		return nil, fmt.Errorf("encode target-verification identity: %w", err)
	}
	hash := sha256.Sum256(identityDigest)
	record := cloudTargetVerificationRecord{Binding: binding, ReleaseQualification: releaseQualification, S2DCandidateArtifact: s2d}
	return &cloudTargetVerificationAdmission{request: request, record: record, requestDigest: "sha256:" + hex.EncodeToString(hash[:])}, nil
}

func (o *Orchestrator) verifyCloudTarget(ctx context.Context, req releases.DeployRequest, cloudReceipt CloudDeploymentReceipt) (*releases.CloudStep, error) {
	return o.verifyCloudTargetWithScope(ctx, req, cloudReceipt, false, "")
}

func (o *Orchestrator) VerifyRecoveredCloudTarget(ctx context.Context, input releases.CloudRecoveryTargetVerificationRequest) (*releases.CloudStep, error) {
	if input.OperationID == "" || input.RecoveryOwnerOperationID == "" || input.ReleaseID == "" || input.ProfileID == "" || input.DeploymentID == "" || input.TargetKey == "" || input.DestinationDomain == "" || input.BundleSHA256 == "" || input.Candidate == nil || input.CandidateIntent == nil {
		return nil, fmt.Errorf("recovered target verification identity is incomplete")
	}
	intent := input.CandidateIntent.CandidateIntent
	if input.Candidate.ID == "" || input.CandidateIntent.ID == "" || input.Candidate.Candidate.SourceRevision != intent.CandidateCommit || intent.ProfileID != input.ProfileID || intent.SourceReleaseDigest != normalizedSHA256(input.ReleaseDigest) || len(input.Candidate.Candidate.Artifacts) != 1 || len(intent.Targets) != 1 || intent.Targets[0].ID != input.TargetKey {
		return nil, fmt.Errorf("recovered candidate does not bind the exact recovered release, profile, and target")
	}
	req := releases.DeployRequest{
		OperationID: input.OperationID, ReleaseID: input.ReleaseID, ProfileID: intent.ProfileID,
		Channel: intent.Channel, GitCommitHash: intent.CandidateCommit, ArtifactDigest: input.Candidate.ArtifactManifestDigest,
		CandidateID: input.Candidate.ID, DestinationRevisionID: intent.DestinationRevisionID, AuthorizationEpoch: intent.AuthorizationEpoch,
		CloudExistingDeploymentID: input.DeploymentID, CloudBundleSHA256: normalizedSHA256(input.BundleSHA256),
		CloudCandidateReleaseDigest: normalizedSHA256(input.ReleaseDigest),
	}
	receipt := CloudDeploymentReceipt{
		DeploymentID: input.DeploymentID, ScenarioID: intent.Scenario, DestinationDomain: input.DestinationDomain,
		TargetKey: input.TargetKey, ReleaseDigest: normalizedSHA256(input.ReleaseDigest),
		BundleSHA256: normalizedSHA256(input.BundleSHA256), OperationID: input.OperationID,
	}
	key := releases.CloudRecoveryTargetVerificationIdempotencyKey(input.OperationID, input.RecoveryOwnerOperationID)
	return o.verifyCloudTargetWithScope(ctx, req, receipt, true, key)
}

type cloudTargetVerificationStanding struct {
	Key           string
	RequestDigest string
	State         string
	AttemptedAt   *time.Time
	Receipt       json.RawMessage
}

func targetVerificationStanding(step *releases.CloudStep, recovery bool) cloudTargetVerificationStanding {
	if recovery {
		return cloudTargetVerificationStanding{Key: step.RecoveryTargetVerificationKey, RequestDigest: step.RecoveryTargetVerificationRequestDigest, State: step.RecoveryTargetVerificationState, AttemptedAt: step.RecoveryTargetVerificationAttemptedAt, Receipt: step.RecoveryTargetVerificationReceipt}
	}
	return cloudTargetVerificationStanding{Key: step.TargetVerificationKey, RequestDigest: step.TargetVerificationRequestDigest, State: step.TargetVerificationState, AttemptedAt: step.TargetVerificationAttemptedAt, Receipt: step.TargetVerificationReceipt}
}

func setTargetVerificationStanding(step *releases.CloudStep, standing cloudTargetVerificationStanding, recovery bool) {
	if recovery {
		step.RecoveryTargetVerificationKey = standing.Key
		step.RecoveryTargetVerificationRequestDigest = standing.RequestDigest
		step.RecoveryTargetVerificationState = standing.State
		step.RecoveryTargetVerificationAttemptedAt = standing.AttemptedAt
		step.RecoveryTargetVerificationReceipt = standing.Receipt
		return
	}
	step.TargetVerificationKey = standing.Key
	step.TargetVerificationRequestDigest = standing.RequestDigest
	step.TargetVerificationState = standing.State
	step.TargetVerificationAttemptedAt = standing.AttemptedAt
	step.TargetVerificationReceipt = standing.Receipt
}

func (o *Orchestrator) verifyCloudTargetWithScope(ctx context.Context, req releases.DeployRequest, cloudReceipt CloudDeploymentReceipt, recovery bool, idempotencyKey string) (*releases.CloudStep, error) {
	repository, ok := o.releasesRepo.(releases.CloudStepRepository)
	if !ok {
		return nil, fmt.Errorf("durable cloud-step storage is unavailable")
	}
	if o.targetVerificationClient == nil {
		return nil, fmt.Errorf("Test Genie target-verification client is unavailable")
	}
	step, err := repository.GetCloudStep(ctx, req.OperationID)
	if err != nil || step == nil {
		return nil, fmt.Errorf("durable cloud-step standing is unavailable")
	}
	if step.OperationID != req.OperationID || step.RequestKey != "dm-cloud:"+req.OperationID || step.RequestDigest == "" || step.DeploymentID != cloudReceipt.DeploymentID {
		return nil, fmt.Errorf("durable cloud step does not bind the exact target-verification operation")
	}
	admission, err := o.cloudTargetVerificationAdmission(ctx, req, cloudReceipt, idempotencyKey)
	if err != nil {
		return step, err
	}
	standing := targetVerificationStanding(step, recovery)
	wantKey := admission.request.GetIdempotencyKey()
	if standing.Key != "" && standing.Key != wantKey {
		return step, fmt.Errorf("stored target-verification idempotency key conflicts with canonical operation")
	}
	if standing.RequestDigest != "" && standing.RequestDigest != admission.requestDigest {
		return step, fmt.Errorf("stored target-verification request differs from immutable candidate and cloud target")
	}
	if len(standing.Receipt) > 0 {
		var stored cloudTargetVerificationRecord
		if json.Unmarshal(standing.Receipt, &stored) != nil || !proto.Equal(stored.Binding, admission.record.Binding) || !proto.Equal(stored.ReleaseQualification, admission.record.ReleaseQualification) || !proto.Equal(stored.S2DCandidateArtifact, admission.record.S2DCandidateArtifact) {
			return step, fmt.Errorf("persisted target-verification binding does not match the exact operation identity")
		}
		admission.record = stored
	}
	if standing.State == "passed" {
		if admission.record.Receipt == nil {
			return step, fmt.Errorf("target-verification state passed without its complete durable receipt")
		}
		var receipt validationv1.ValidationReceipt
		if protojson.Unmarshal(admission.record.Receipt, &receipt) != nil || validateCloudTargetVerificationReceipt(&receipt, admission) != nil {
			return step, fmt.Errorf("persisted target-verification receipt is incomplete or mismatched")
		}
		return step, nil
	}
	if standing.State == "failed" {
		return step, fmt.Errorf("Test Genie target verification previously failed")
	}
	if standing.State == "" {
		encoded, marshalErr := json.Marshal(admission.record)
		if marshalErr != nil {
			return step, marshalErr
		}
		now := time.Now().UTC()
		standing.Key, standing.RequestDigest = wantKey, admission.requestDigest
		standing.State, standing.AttemptedAt = "pending", &now
		standing.Receipt = encoded // persist the full immutable binding before owner dispatch
		setTargetVerificationStanding(step, standing, recovery)
		step.Reason = "Test Genie target-verification admission persisted; awaiting its durable receipt"
		if err := repository.RecordCloudStep(ctx, *step); err != nil {
			return nil, fmt.Errorf("persist target-verification admission: %w", err)
		}
	}

	var receipt *validationv1.ValidationReceipt
	if admission.record.Receipt != nil {
		var stored validationv1.ValidationReceipt
		if err := protojson.Unmarshal(admission.record.Receipt, &stored); err != nil || stored.GetReceiptId() == "" {
			return step, fmt.Errorf("stored Test Genie receipt cannot be read back")
		}
		got, getErr := o.targetVerificationClient.GetValidation(ctx, connect.NewRequest(&validationv1.GetValidationRequest{ReceiptId: stored.GetReceiptId()}))
		if getErr != nil || got == nil || got.Msg == nil || got.Msg.GetReceipt() == nil {
			return o.persistTargetVerificationAmbiguous(ctx, repository, step, standing, recovery, "Test Genie receipt readback was inconclusive", getErr)
		}
		receipt = got.Msg.GetReceipt()
		if receipt.GetReceiptId() != stored.GetReceiptId() {
			return o.persistTargetVerificationAmbiguous(ctx, repository, step, standing, recovery, "Test Genie returned a different receipt ID than the persisted exact ID", nil)
		}
	} else {
		created, createErr := o.targetVerificationClient.CreateEvidenceProduction(ctx, connect.NewRequest(admission.request))
		if createErr != nil || created == nil || created.Msg == nil || created.Msg.GetReceipt() == nil || created.Msg.GetReceipt().GetReceiptId() == "" {
			return o.persistTargetVerificationAmbiguous(ctx, repository, step, standing, recovery, "Test Genie admission response was lost or incomplete", createErr)
		}
		receipt = created.Msg.GetReceipt()
	}
	if err := o.persistTargetVerificationReceipt(ctx, repository, step, &standing, recovery, admission, receipt, "pending"); err != nil {
		return nil, err
	}
	if receipt.GetState() != validationv1.ReceiptState_RECEIPT_STATE_SUCCEEDED && receipt.GetState() != validationv1.ReceiptState_RECEIPT_STATE_FAILED && receipt.GetState() != validationv1.ReceiptState_RECEIPT_STATE_DEGRADED && receipt.GetState() != validationv1.ReceiptState_RECEIPT_STATE_CANCELLED && receipt.GetState() != validationv1.ReceiptState_RECEIPT_STATE_SUPERSEDED {
		waitID := wantKey + ":revision:" + fmt.Sprint(receipt.GetRevision())
		waited, waitErr := o.targetVerificationClient.WaitValidation(ctx, connect.NewRequest(&validationv1.WaitValidationRequest{ReceiptId: receipt.GetReceiptId(), WaitId: waitID, Timeout: durationpb.New(2 * time.Minute), AfterRevision: receipt.GetRevision()}))
		if waitErr != nil || waited == nil || waited.Msg == nil || waited.Msg.GetReceipt() == nil {
			return o.persistTargetVerificationAmbiguous(ctx, repository, step, standing, recovery, "Test Genie terminal receipt is still pending or unavailable", waitErr)
		}
		receipt = waited.Msg.GetReceipt()
		if err := o.persistTargetVerificationReceipt(ctx, repository, step, &standing, recovery, admission, receipt, "pending"); err != nil {
			return nil, err
		}
		if waited.Msg.GetTimedOut() || !isTerminalTargetVerificationReceipt(receipt) {
			standing.State = "ambiguous"
			setTargetVerificationStanding(step, standing, recovery)
			step.Reason = "Test Genie target verification remains pending after the bounded wait"
			if err := repository.RecordCloudStep(ctx, *step); err != nil {
				return nil, fmt.Errorf("persist pending target verification: %w", err)
			}
			return step, fmt.Errorf("Test Genie target verification is still pending")
		}
	}
	if err := validateCloudTargetVerificationReceipt(receipt, admission); err != nil {
		state := "failed"
		_ = o.persistTargetVerificationReceipt(ctx, repository, step, &standing, recovery, admission, receipt, state)
		return step, err
	}
	if err := o.persistTargetVerificationReceipt(ctx, repository, step, &standing, recovery, admission, receipt, "passed"); err != nil {
		return nil, err
	}
	return step, nil
}

func isTerminalTargetVerificationReceipt(receipt *validationv1.ValidationReceipt) bool {
	if receipt == nil {
		return false
	}
	switch receipt.GetState() {
	case validationv1.ReceiptState_RECEIPT_STATE_SUCCEEDED, validationv1.ReceiptState_RECEIPT_STATE_FAILED,
		validationv1.ReceiptState_RECEIPT_STATE_DEGRADED, validationv1.ReceiptState_RECEIPT_STATE_CANCELLED,
		validationv1.ReceiptState_RECEIPT_STATE_SUPERSEDED:
		return true
	default:
		return false
	}
}

func (o *Orchestrator) persistTargetVerificationReceipt(ctx context.Context, repository releases.CloudStepRepository, step *releases.CloudStep, standing *cloudTargetVerificationStanding, recovery bool, admission *cloudTargetVerificationAdmission, receipt *validationv1.ValidationReceipt, state string) error {
	if step == nil || standing == nil || admission == nil || receipt == nil {
		return fmt.Errorf("target-verification receipt persistence inputs are incomplete")
	}
	fullReceipt, err := (protojson.MarshalOptions{UseProtoNames: true}).Marshal(receipt)
	if err != nil {
		return fmt.Errorf("encode Test Genie receipt: %w", err)
	}
	record := admission.record
	record.Receipt = fullReceipt
	encoded, err := json.Marshal(record)
	if err != nil {
		return err
	}
	now := time.Now().UTC()
	standing.Key = admission.request.GetIdempotencyKey()
	standing.RequestDigest = admission.requestDigest
	standing.State = state
	standing.AttemptedAt = &now
	standing.Receipt = encoded
	setTargetVerificationStanding(step, *standing, recovery)
	step.Reason = "Test Genie target verification is " + state
	return repository.RecordCloudStep(ctx, *step)
}

func (o *Orchestrator) persistTargetVerificationAmbiguous(ctx context.Context, repository releases.CloudStepRepository, step *releases.CloudStep, standing cloudTargetVerificationStanding, recovery bool, reason string, cause error) (*releases.CloudStep, error) {
	if step != nil {
		standing.State = "ambiguous"
		setTargetVerificationStanding(step, standing, recovery)
		step.Reason = reason
		if cause != nil {
			step.Reason += ": " + cause.Error()
		}
		if err := repository.RecordCloudStep(ctx, *step); err != nil {
			return nil, fmt.Errorf("persist ambiguous target verification: %w", err)
		}
	}
	return step, fmt.Errorf("%s", reason)
}

func validateCloudTargetVerificationReceipt(receipt *validationv1.ValidationReceipt, admission *cloudTargetVerificationAdmission) error {
	if receipt == nil || admission == nil || receipt.GetReceiptId() == "" {
		return fmt.Errorf("Test Genie returned no durable target-verification receipt")
	}
	if receipt.GetState() != validationv1.ReceiptState_RECEIPT_STATE_SUCCEEDED {
		return fmt.Errorf("Test Genie target verification is not SUCCEEDED (state %s)", receipt.GetState())
	}
	if receipt.GetProducedEvidenceSet() == nil {
		return fmt.Errorf("Test Genie SUCCEEDED without a retained produced-evidence set")
	}
	set := receipt.GetProducedEvidenceSet()
	if set.GetProducerReceiptId() != receipt.GetReceiptId() || set.GetProducer() != cloudTargetVerificationProducer || set.GetTarget() != admission.record.Binding.GetTargetKey() || set.GetRunId() == "" || set.GetCandidateIdentity() == "" || set.GetCatalogDigest() == "" || len(set.GetArtifacts()) == 0 {
		return fmt.Errorf("Test Genie retained evidence reference is incomplete or mismatched")
	}
	if !proto.Equal(receipt.GetCloudTargetVerification(), admission.record.Binding) || !proto.Equal(receipt.GetReleaseQualification(), admission.record.ReleaseQualification) || !proto.Equal(receipt.GetS2DCandidateArtifact(), admission.record.S2DCandidateArtifact) {
		return fmt.Errorf("Test Genie terminal receipt does not echo the exact cloud, release, and S2D binding")
	}
	if receipt.GetAdmittedIdentity() == nil || receipt.GetAdmittedIdentity().GetCommit() != admission.request.GetExpectedCandidateIdentity().GetCommit() || receipt.GetObservedIdentity() == nil || receipt.GetObservedIdentity().GetCommit() != admission.request.GetExpectedCandidateIdentity().GetCommit() {
		return fmt.Errorf("Test Genie terminal receipt candidate identity does not match the admitted candidate")
	}
	return nil
}

func cloudReceiptHTTPSOrigin(domain string) (string, error) {
	domain = strings.TrimSpace(domain)
	if domain == "" {
		return "", fmt.Errorf("S2C receipt has no destination domain for HTTPS target verification")
	}
	value := domain
	if !strings.Contains(value, "://") {
		value = "https://" + value
	}
	u, err := url.Parse(value)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || (u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.Fragment != "" {
		return "", fmt.Errorf("S2C destination domain is not an exact HTTPS origin")
	}
	return "https://" + strings.ToLower(u.Host), nil
}

func normalizedSHA256(value string) string {
	return strings.TrimPrefix(strings.TrimSpace(value), "sha256:")
}

func normalizeSHA256Prefix(value string) string {
	return "sha256:" + normalizedSHA256(value)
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
