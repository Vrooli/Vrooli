package deployments

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"time"

	"connectrpc.com/connect"
	"deployment-manager/releases"
	validationv1 "github.com/vrooli/vrooli/packages/proto/gen/go/test-genie/v1/validation"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/types/known/durationpb"
)

const (
	cloudTargetVerificationProducer = "target-journey-verification"
	cloudTargetReceiptMismatch      = "Test Genie returned a different receipt ID than the persisted exact ID"
)

// CloudTargetVerificationClient is the authenticated Test Genie owner API.
// The orchestrator only starts or reads durable producer operations; it never
// calls a deployment target directly.
type CloudTargetVerificationClient interface {
	CreateEvidenceProduction(context.Context, *connect.Request[validationv1.CreateEvidenceProductionRequest]) (*connect.Response[validationv1.CreateEvidenceProductionResponse], error)
	GetValidation(context.Context, *connect.Request[validationv1.GetValidationRequest]) (*connect.Response[validationv1.GetValidationResponse], error)
	WaitValidation(context.Context, *connect.Request[validationv1.WaitValidationRequest]) (*connect.Response[validationv1.WaitValidationResponse], error)
}

func (o *Orchestrator) verifyCloudTarget(ctx context.Context, req releases.DeployRequest, cloudReceipt CloudDeploymentReceipt) (*releases.CloudStep, error) {
	return o.verifyCloudTargetWithScope(ctx, req, cloudReceipt, false, "")
}

func recoveredCandidateMatches(input releases.CloudRecoveryTargetVerificationRequest) bool {
	intent := input.CandidateIntent.CandidateIntent
	candidate := input.Candidate.Candidate
	return input.Candidate.ID != "" && input.CandidateIntent.ID != "" && candidate.SourceRevision == intent.CandidateCommit &&
		intent.ProfileID == input.ProfileID && intent.SourceReleaseDigest == normalizedSHA256(input.ReleaseDigest) &&
		len(candidate.Artifacts) == 1 && intent.MatchesCloudDestination(input.DeploymentID, input.TargetKey, input.DestinationDomain)
}

func (o *Orchestrator) VerifyRecoveredCloudTarget(ctx context.Context, input releases.CloudRecoveryTargetVerificationRequest) (*releases.CloudStep, error) {
	identity := []string{input.OperationID, input.RecoveryOwnerOperationID, input.ReleaseID, input.ProfileID,
		input.DeploymentID, input.TargetKey, input.DestinationDomain, input.BundleSHA256}
	if input.Candidate == nil || input.CandidateIntent == nil || slices.Contains(identity, "") {
		return nil, fmt.Errorf("recovered target verification identity is incomplete")
	}
	intent := input.CandidateIntent.CandidateIntent
	if !recoveredCandidateMatches(input) {
		return nil, fmt.Errorf("recovered candidate does not bind the exact recovered release, profile, and target")
	}
	req := releases.DeployRequest{
		OperationID: input.OperationID, ReleaseID: input.ReleaseID, ProfileID: intent.ProfileID,
		Channel: intent.Channel, GitCommitHash: intent.CandidateCommit, ArtifactDigest: input.Candidate.ArtifactManifestDigest,
		CandidateID: input.Candidate.ID, DestinationRevisionID: intent.DestinationRevisionID, AuthorizationEpoch: intent.AuthorizationEpoch,
		CloudExistingDeploymentID: input.DeploymentID, CloudTargetID: input.TargetKey, CloudBundleSHA256: normalizedSHA256(input.BundleSHA256),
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

func receiptMatchesOperation(operationID string, step *releases.CloudStep, receipt CloudDeploymentReceipt) bool {
	return receipt.OperationID != "" && (receipt.OperationID == operationID || receipt.OperationID == step.OwnerOperationID)
}

type targetJourney struct {
	repository releases.CloudStepRepository
	client     CloudTargetVerificationClient
	admission  *cloudTargetVerificationAdmission
	step       *releases.CloudStep
	standing   cloudTargetVerificationStanding
	recovery   bool
}

func (o *Orchestrator) verifyCloudTargetWithScope(ctx context.Context, req releases.DeployRequest, cloudReceipt CloudDeploymentReceipt, recovery bool, key string) (*releases.CloudStep, error) {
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
	if !matchesJourneyDeployment(req.OperationID, step, cloudReceipt) {
		return nil, fmt.Errorf("durable cloud step does not bind the exact target-verification operation")
	}
	admission, err := o.cloudTargetVerificationAdmission(ctx, req, cloudReceipt, key)
	if err != nil {
		return step, err
	}
	run := targetJourney{repository: repository, client: o.targetVerificationClient, admission: admission, step: step, standing: targetVerificationStanding(step, recovery), recovery: recovery}
	return run.verify(ctx, req)
}

func matchesJourneyDeployment(operationID string, step *releases.CloudStep, receipt CloudDeploymentReceipt) bool {
	return step.OperationID == operationID && step.RequestKey == "dm-cloud:"+operationID && step.RequestDigest != "" &&
		step.DeploymentID == receipt.DeploymentID && receiptMatchesOperation(operationID, step, receipt)
}

func (j *targetJourney) verify(ctx context.Context, req releases.DeployRequest) (*releases.CloudStep, error) {
	if err := j.restore(); err != nil {
		return j.step, err
	}
	switch j.standing.State {
	case "passed":
		var receipt validationv1.ValidationReceipt
		if protojson.Unmarshal(j.admission.record.Receipt, &receipt) != nil || validateCloudTargetVerificationReceipt(&receipt, j.admission) != nil {
			return j.step, fmt.Errorf("persisted target-verification receipt is incomplete or mismatched")
		}
		return j.step, nil
	case "failed":
		return j.step, fmt.Errorf("Test Genie target verification previously failed")
	case releases.JourneyInconclusive:
		return j.step, fmt.Errorf("the customer journey ended without a usable observation")
	}
	return j.obtain(ctx, req)
}

func (j *targetJourney) restore() error {
	if j.standing.Key != "" && j.standing.Key != j.admission.request.GetIdempotencyKey() {
		return fmt.Errorf("stored target-verification idempotency key conflicts with canonical operation")
	}
	if j.standing.RequestDigest != "" && j.standing.RequestDigest != j.admission.requestDigest {
		return fmt.Errorf("stored target-verification request differs from immutable candidate and cloud target")
	}
	if len(j.standing.Receipt) > 0 {
		return j.admission.restoreBinding(j.standing.Receipt)
	}
	return nil
}

func (j *targetJourney) admit(ctx context.Context, state string) error {
	encoded, err := json.Marshal(j.admission.record)
	if err != nil {
		return err
	}
	now := time.Now().UTC()
	j.standing = cloudTargetVerificationStanding{Key: j.admission.request.GetIdempotencyKey(), RequestDigest: j.admission.requestDigest, State: state, Receipt: encoded}
	j.step.Reason = "Approval lapsed before the customer journey could start."
	if state == "pending" {
		j.standing.AttemptedAt = &now
		j.step.Reason = "Waiting for Test Genie to confirm the customer journey."
	}
	setTargetVerificationStanding(j.step, j.standing, j.recovery)
	return j.repository.RecordCloudStep(ctx, *j.step)
}

func (j *targetJourney) authorizeStart(ctx context.Context, req releases.DeployRequest) error {
	if j.recovery {
		return nil
	}
	if req.AuthorizationCheck == nil {
		return fmt.Errorf("release authorization is unavailable")
	}
	return req.AuthorizationCheck(ctx)
}

// Only the first admission can positively establish that nothing was
// dispatched. A missing reply from an earlier attempt remains uncertain.
func (j *targetJourney) prepareDispatch(ctx context.Context, req releases.DeployRequest) error {
	if err := j.authorizeStart(ctx, req); err != nil {
		if j.standing.State == "" {
			if saveErr := j.admit(ctx, releases.JourneyNotStarted); saveErr != nil {
				return saveErr
			}
		}
		return fmt.Errorf("approval lapsed before starting the customer journey: %w", err)
	}
	if j.standing.State == "" || j.standing.State == releases.JourneyNotStarted {
		return j.admit(ctx, "pending")
	}
	return nil
}

func (j *targetJourney) obtain(ctx context.Context, req releases.DeployRequest) (*releases.CloudStep, error) {
	var receipt *validationv1.ValidationReceipt
	if j.admission.record.Receipt != nil {
		var err error
		receipt, err = j.admission.readJourneyReceipt(ctx, j.client)
		if err != nil {
			return j.uncertain(ctx, err.Error())
		}
	} else {
		if err := j.prepareDispatch(ctx, req); err != nil {
			return j.step, err
		}
		created, err := j.client.CreateEvidenceProduction(ctx, connect.NewRequest(j.admission.request))
		if err != nil || created == nil || created.Msg.GetReceipt().GetReceiptId() == "" {
			return j.uncertain(ctx, "Test Genie admission response was lost or incomplete")
		}
		receipt = created.Msg.GetReceipt()
	}
	if isTerminalTargetVerificationReceipt(receipt) {
		return j.finish(ctx, receipt)
	}
	if err := j.persist(ctx, receipt, "pending"); err != nil {
		return nil, err
	}
	return j.wait(ctx, receipt)
}

func (j *targetJourney) wait(ctx context.Context, receipt *validationv1.ValidationReceipt) (*releases.CloudStep, error) {
	waitID := j.standing.Key + ":revision:" + fmt.Sprint(receipt.GetRevision())
	waited, err := j.client.WaitValidation(ctx, connect.NewRequest(&validationv1.WaitValidationRequest{
		ReceiptId: receipt.GetReceiptId(), WaitId: waitID, Timeout: durationpb.New(2 * time.Minute), AfterRevision: receipt.GetRevision(),
	}))
	if err != nil || waited == nil || waited.Msg.GetReceipt() == nil {
		return j.uncertain(ctx, "Test Genie terminal receipt is still pending or unavailable")
	}
	// Keep the original receipt for reconciliation on any identity conflict.
	if err := j.admission.checkReadback(receipt, waited.Msg.GetReceipt()); err != nil {
		return j.uncertain(ctx, err.Error())
	}
	receipt = waited.Msg.GetReceipt()
	if isTerminalTargetVerificationReceipt(receipt) {
		return j.finish(ctx, receipt)
	}
	if err := j.persist(ctx, receipt, "pending"); err != nil {
		return nil, err
	}
	return j.uncertain(ctx, "Test Genie target verification remains pending after the bounded wait")
}

func (j *targetJourney) finish(ctx context.Context, receipt *validationv1.ValidationReceipt) (*releases.CloudStep, error) {
	state, err := j.admission.record.Outcome(receipt)
	if err != nil {
		return j.uncertain(ctx, err.Error())
	}
	if err := j.persist(ctx, receipt, state); err != nil {
		return nil, err
	}
	if state != "passed" {
		return j.step, fmt.Errorf("%s", j.step.Reason)
	}
	return j.step, nil
}

func (j *targetJourney) persist(ctx context.Context, receipt *validationv1.ValidationReceipt, state string) error {
	if err := bindTargetVerificationReceipt(j.step, &j.standing, j.recovery, j.admission, receipt, state); err != nil {
		return err
	}
	return j.repository.RecordCloudStep(ctx, *j.step)
}

func (j *targetJourney) uncertain(ctx context.Context, reason string) (*releases.CloudStep, error) {
	j.standing.State = "ambiguous"
	setTargetVerificationStanding(j.step, j.standing, j.recovery)
	j.step.Reason = reason
	if err := j.repository.RecordCloudStep(ctx, *j.step); err != nil {
		return nil, fmt.Errorf("persist ambiguous target verification: %w", err)
	}
	return j.step, fmt.Errorf("%s", reason)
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

func bindTargetVerificationReceipt(step *releases.CloudStep, standing *cloudTargetVerificationStanding, recovery bool, admission *cloudTargetVerificationAdmission, receipt *validationv1.ValidationReceipt, state string) error {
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
	switch {
	case state == releases.JourneyInconclusive:
		step.Reason = "Test Genie ended the check without a usable observation. The customer journey remains unverified."
	case state == "failed" && !recovery:
		step.RequireJourneyRecovery("Test Genie reported a failed customer journey")
	default:
		step.Reason = "Test Genie target verification is " + state
	}
	return nil
}

func validateCloudTargetVerificationReceipt(receipt *validationv1.ValidationReceipt, admission *cloudTargetVerificationAdmission) error {
	if admission == nil {
		return fmt.Errorf("Test Genie admission is missing")
	}
	state, err := admission.record.Outcome(receipt)
	if err != nil {
		return err
	}
	if state != "passed" {
		return fmt.Errorf("Test Genie did not verify the exact customer journey")
	}
	return nil
}
