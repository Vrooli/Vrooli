package deployments

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"deployment-manager/releases"
	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
	scenariovalidationv1 "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-validation/v1"
	validationv1 "github.com/vrooli/vrooli/packages/proto/gen/go/test-genie/v1/validation"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
)

type targetVerificationReleaseRepo struct {
	*fakeReleasesRepo
	intent         *releases.CandidateIntentRecord
	boundCandidate string
}

func (r *targetVerificationReleaseRepo) GetCandidateIntent(_ context.Context, id string) (*releases.CandidateIntentRecord, error) {
	if r.intent == nil || r.intent.ID != id {
		return nil, context.Canceled
	}
	return r.intent, nil
}
func (r *targetVerificationReleaseRepo) RegisterCandidateIntent(context.Context, releases.CandidateIntent) (*releases.CandidateIntentRecord, error) {
	return nil, nil
}
func (r *targetVerificationReleaseRepo) BindCandidateIntent(context.Context, string, string) error {
	return nil
}
func (r *targetVerificationReleaseRepo) CandidateIntentCandidate(context.Context, string) (string, error) {
	return r.boundCandidate, nil
}
func (r *targetVerificationReleaseRepo) CandidateIntentForCandidate(context.Context, string) (string, error) {
	return r.intent.ID, nil
}
func (r *targetVerificationReleaseRepo) CandidateIntentsBySourceReleaseDigest(_ context.Context, digest string) ([]releases.FinalizedCandidateIntent, error) {
	if r.intent == nil || r.intent.CandidateIntent.SourceReleaseDigest != digest {
		return nil, nil
	}
	return []releases.FinalizedCandidateIntent{{Intent: r.intent, Candidate: &releases.CandidateRecord{ID: r.boundCandidate}}}, nil
}

type targetVerificationIdentityRepo struct {
	candidate *releases.CandidateRecord
}

func (r *targetVerificationIdentityRepo) RegisterCandidate(context.Context, releases.Candidate) (*releases.CandidateRecord, error) {
	return nil, nil
}
func (r *targetVerificationIdentityRepo) GetCandidate(context.Context, string) (*releases.CandidateRecord, error) {
	return r.candidate, nil
}
func (r *targetVerificationIdentityRepo) RegisterDestinationRevision(context.Context, releases.DestinationRevision) (*releases.DestinationRevisionRecord, error) {
	return nil, nil
}
func (r *targetVerificationIdentityRepo) GetDestinationRevision(context.Context, string) (*releases.DestinationRevisionRecord, error) {
	return nil, nil
}
func (r *targetVerificationIdentityRepo) RegisterReview(context.Context, string, releases.ReviewBinding, string, *time.Time) (*releases.ReviewRecord, error) {
	return nil, nil
}
func (r *targetVerificationIdentityRepo) GetReview(context.Context, string) (*releases.ReviewRecord, error) {
	return nil, nil
}

type targetVerificationClientFake struct {
	created       []*validationv1.CreateEvidenceProductionRequest
	createReceipt *validationv1.ValidationReceipt
	getReceipt    *validationv1.ValidationReceipt
	waitReceipt   *validationv1.ValidationReceipt
	waitState     validationv1.ReceiptState
	timedOut      bool
	createErr     error
	getCalls      int
	getReceiptID  string
	waitCalls     int
}

func (f *targetVerificationClientFake) CreateEvidenceProduction(_ context.Context, req *connect.Request[validationv1.CreateEvidenceProductionRequest]) (*connect.Response[validationv1.CreateEvidenceProductionResponse], error) {
	f.created = append(f.created, proto.Clone(req.Msg).(*validationv1.CreateEvidenceProductionRequest))
	if f.createErr != nil {
		return nil, f.createErr
	}
	return connect.NewResponse(&validationv1.CreateEvidenceProductionResponse{Receipt: f.createReceipt}), nil
}
func (f *targetVerificationClientFake) GetValidation(_ context.Context, req *connect.Request[validationv1.GetValidationRequest]) (*connect.Response[validationv1.GetValidationResponse], error) {
	f.getCalls++
	f.getReceiptID = req.Msg.GetReceiptId()
	return connect.NewResponse(&validationv1.GetValidationResponse{Receipt: f.getReceipt}), nil
}
func (f *targetVerificationClientFake) WaitValidation(_ context.Context, req *connect.Request[validationv1.WaitValidationRequest]) (*connect.Response[validationv1.WaitValidationResponse], error) {
	f.waitCalls++
	receipt := f.waitReceipt
	if receipt == nil && len(f.created) > 0 {
		receipt = terminalTargetReceipt(f.created[len(f.created)-1], req.Msg.GetReceiptId(), f.waitState)
	}
	return connect.NewResponse(&validationv1.WaitValidationResponse{Receipt: receipt, TimedOut: f.timedOut}), nil
}

func targetVerificationFixture(t *testing.T) (*Orchestrator, *targetVerificationReleaseRepo, *targetVerificationClientFake, releases.DeployRequest, CloudDeploymentReceipt) {
	t.Helper()
	const source = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	target := releases.TargetIdentity{ID: "linux-x64", Platform: "desktop", OS: "linux", Architecture: "amd64", Format: "AppImage"}
	intent := releases.CandidateIntent{Scenario: "landing-page-business-suite", ProfileID: "lpbs-prod", CandidateCommit: "commit-1", ProfileRevision: "profile-1", ExpectedLinuxSignerRef: "gpg:lpbs", PolicyDigest: "sha256:policy", Targets: []releases.TargetIdentity{target}, Channel: "stable", PolicyVersion: 4, DestinationRevisionID: "destination-1", AuthorizationEpoch: 7, SourceReleaseDigest: source}
	intentID, err := intent.ID()
	if err != nil {
		t.Fatal(err)
	}
	candidate := releases.Candidate{SourceRevision: intent.CandidateCommit, ProfileRevision: intent.ProfileRevision, BuildInputs: map[string]string{"builder": "source"}, DependencyLockDigest: "sha256:lock", PolicyDigest: intent.PolicyDigest, Artifacts: []releases.CandidateArtifact{{Target: target, ImmutableRef: "s2d-custody:object-1", Digest: "sha256:cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc", SizeBytes: 123, SignatureDigest: "sha512:" + strings.Repeat("d", 128), SignerRef: intent.ExpectedLinuxSignerRef}}}
	candidateRecord := &releases.CandidateRecord{ID: "candidate-1", Candidate: candidate, ArtifactManifestDigest: "artifact-manifest-1"}
	operationID := "release-op-cloud-target"
	cloudReceipt := CloudDeploymentReceipt{DeploymentID: "deployment-1", ScenarioID: intent.Scenario, DestinationDomain: "shop.example", TargetKey: target.ID, ReleaseDigest: source, BundleSHA256: "sha256:" + strings.Repeat("b", 64), OperationID: operationID}
	repo := &targetVerificationReleaseRepo{fakeReleasesRepo: newFakeReleasesRepo(), intent: &releases.CandidateIntentRecord{ID: intentID, CandidateIntent: intent}, boundCandidate: candidateRecord.ID}
	receiptJSON, err := json.Marshal(cloudReceipt)
	if err != nil {
		t.Fatal(err)
	}
	repo.cloudSteps[operationID] = releases.CloudStep{OperationID: operationID, RequestKey: "dm-cloud:" + operationID, RequestDigest: "sha256:cloud-request", State: "verification_passed", DeploymentID: cloudReceipt.DeploymentID, Receipt: receiptJSON, VerificationState: "passed"}
	client := &targetVerificationClientFake{}
	o := &Orchestrator{releasesRepo: repo, releaseIdentity: &targetVerificationIdentityRepo{candidate: candidateRecord}, targetVerificationClient: client}
	req := releases.DeployRequest{OperationID: operationID, ReleaseID: "release-1", ProfileID: intent.ProfileID, CandidateID: candidateRecord.ID, GitCommitHash: intent.CandidateCommit, ArtifactDigest: candidateRecord.ArtifactManifestDigest, DestinationRevisionID: intent.DestinationRevisionID, AuthorizationEpoch: intent.AuthorizationEpoch, Channel: intent.Channel, CloudManifest: json.RawMessage(`{"scenario":{"id":"landing-page-business-suite"}}`), CloudBundleSHA256: cloudReceipt.BundleSHA256, CloudCandidateReleaseDigest: source}
	req.AuthorizationCheck = func(context.Context) error { return nil }
	return o, repo, client, req, cloudReceipt
}

func terminalTargetReceipt(request *validationv1.CreateEvidenceProductionRequest, receiptID string, state validationv1.ReceiptState) *validationv1.ValidationReceipt {
	return &validationv1.ValidationReceipt{
		ReceiptId: receiptID, State: state, Revision: 2,
		AdmittedIdentity:        &validationv1.SourceIdentity{Commit: request.GetExpectedCandidateIdentity().GetCommit()},
		ObservedIdentity:        &validationv1.SourceIdentity{Commit: request.GetExpectedCandidateIdentity().GetCommit()},
		ReleaseQualification:    proto.Clone(request.GetReleaseQualification()).(*validationv1.ReleaseQualificationIdentity),
		S2DCandidateArtifact:    proto.Clone(request.GetS2DCandidateArtifact()).(*validationv1.S2DCandidateArtifactBinding),
		CloudTargetVerification: proto.Clone(request.GetCloudTargetVerification()).(*validationv1.CloudTargetVerification),
		ProducedEvidenceSet:     &scenariovalidationv1.RetainedEvidenceSet{ProducerReceiptId: receiptID, Producer: cloudTargetVerificationProducer, Target: request.GetCandidateScenario(), RunId: "run-1", CandidateIdentity: "candidate-identity-1", CatalogDigest: "sha256:catalog", Artifacts: []*commonv1.EvidenceRef{{Producer: cloudTargetVerificationProducer, ArtifactId: "artifact-1", Kind: "journey-observation", Checksum: strings.Repeat("e", 64), SizeBytes: 1}}},
	}
}

func TestVerifyCloudTargetPersistsExactBindingAndRetainedReceipt(t *testing.T) {
	o, repo, client, req, cloudReceipt := targetVerificationFixture(t)
	client.createReceipt = &validationv1.ValidationReceipt{ReceiptId: "tg-receipt-1", State: validationv1.ReceiptState_RECEIPT_STATE_RUNNING, Revision: 1}
	client.waitState = validationv1.ReceiptState_RECEIPT_STATE_SUCCEEDED
	step, err := o.verifyCloudTarget(context.Background(), req, cloudReceipt)
	if err != nil {
		t.Fatal(err)
	}
	if len(client.created) != 1 || client.waitCalls != 1 || step.TargetVerificationState != "passed" || step.TargetVerificationKey != releases.CloudTargetVerificationIdempotencyKey(req.OperationID) || step.TargetVerificationRequestDigest == "" || step.TargetVerificationAttemptedAt == nil {
		t.Fatalf("target verification did not complete durably: step=%+v create=%d wait=%d", step, len(client.created), client.waitCalls)
	}
	request := client.created[0]
	if request.GetCloudTargetVerification().GetExpectedS2CReleaseDigest() != strings.Repeat("a", 64) || request.GetCloudTargetVerification().GetExpectedDeployedBundleSha256() != strings.Repeat("b", 64) || request.GetS2DCandidateArtifact().GetTargetArtifactDigest() == request.GetCloudTargetVerification().GetExpectedDeployedBundleSha256() {
		t.Fatalf("S2C source, S2D artifact, and deployed bundle digests were conflated: %+v", request)
	}
	if request.GetCloudTargetVerification().GetDeploymentId() != cloudReceipt.DeploymentID || request.GetCloudTargetVerification().GetTargetKey() != cloudReceipt.TargetKey || request.GetCloudTargetVerification().GetHttpsOrigin() != "https://shop.example" {
		t.Fatalf("cloud binding differs from the owner receipt: %+v", request.GetCloudTargetVerification())
	}
	var stored cloudTargetVerificationRecord
	if err := json.Unmarshal(repo.cloudSteps[req.OperationID].TargetVerificationReceipt, &stored); err != nil || stored.Receipt == nil {
		t.Fatalf("full target receipt was not persisted: %+v err=%v", stored, err)
	}
	var persisted validationv1.ValidationReceipt
	if err := protojson.Unmarshal(stored.Receipt, &persisted); err != nil || validateCloudTargetVerificationReceipt(&persisted, &cloudTargetVerificationAdmission{request: request, record: stored}) != nil {
		t.Fatalf("persisted receipt did not retain terminal binding and evidence: %+v err=%v", &persisted, err)
	}
}

func TestTargetVerificationUsesCandidateScenarioProducerContract(t *testing.T) {
	o, _, _, req, cloudReceipt := targetVerificationFixture(t)
	const scenario = "unrelated-cloud-tool"
	intentRepo := o.releasesRepo.(*targetVerificationReleaseRepo)
	intentRepo.intent.CandidateIntent.Scenario = scenario
	intentID, err := intentRepo.intent.CandidateIntent.ID()
	if err != nil {
		t.Fatal(err)
	}
	intentRepo.intent.ID = intentID
	req.CloudManifest = json.RawMessage(`{"scenario":{"id":"unrelated-cloud-tool"}}`)
	cloudReceipt.ScenarioID = scenario
	admission, err := o.cloudTargetVerificationAdmission(context.Background(), req, cloudReceipt, "")
	if err != nil {
		t.Fatal(err)
	}
	if admission.request.GetProvider() != scenario || admission.request.GetCandidateScenario() != scenario || admission.request.GetProducer() != cloudTargetVerificationProducer {
		t.Fatalf("target evidence was not routed through the exact candidate scenario's producer contract: %+v", admission.request)
	}
	cloudReceipt.ScenarioID = "different-scenario"
	if _, err := o.cloudTargetVerificationAdmission(context.Background(), req, cloudReceipt, ""); err == nil {
		t.Fatal("target evidence accepted a cloud receipt for a different scenario")
	}
}

func recoveryVerificationRequest(o *Orchestrator, req releases.DeployRequest, cloudReceipt CloudDeploymentReceipt) releases.CloudRecoveryTargetVerificationRequest {
	candidate := o.releaseIdentity.(*targetVerificationIdentityRepo).candidate
	intent := o.releasesRepo.(*targetVerificationReleaseRepo).intent
	return releases.CloudRecoveryTargetVerificationRequest{
		OperationID: req.OperationID, RecoveryOwnerOperationID: "s2c-recovery-op-1", ReleaseID: req.ReleaseID,
		ProfileID: req.ProfileID, DeploymentID: cloudReceipt.DeploymentID, TargetKey: cloudReceipt.TargetKey,
		DestinationDomain: cloudReceipt.DestinationDomain, ReleaseDigest: "sha256:" + intent.CandidateIntent.SourceReleaseDigest,
		BundleSHA256: cloudReceipt.BundleSHA256, CandidateIntent: intent, Candidate: candidate,
	}
}

func savedTargetReceipt(t *testing.T, raw json.RawMessage) *validationv1.ValidationReceipt {
	t.Helper()
	var record cloudTargetVerificationRecord
	if err := json.Unmarshal(raw, &record); err != nil {
		t.Fatal(err)
	}
	var receipt validationv1.ValidationReceipt
	if err := protojson.Unmarshal(record.Receipt, &receipt); err != nil {
		t.Fatal(err)
	}
	return &receipt
}

func TestVerifyRecoveredCloudTargetUsesSeparateDurableEvidenceIdentity(t *testing.T) {
	o, repo, client, req, cloudReceipt := targetVerificationFixture(t)
	client.createReceipt = &validationv1.ValidationReceipt{ReceiptId: "tg-recovery-1", State: validationv1.ReceiptState_RECEIPT_STATE_RUNNING, Revision: 1}
	client.waitState = validationv1.ReceiptState_RECEIPT_STATE_SUCCEEDED
	step, err := o.VerifyRecoveredCloudTarget(t.Context(), recoveryVerificationRequest(o, req, cloudReceipt))
	if err != nil || step == nil || step.RecoveryTargetVerificationState != "passed" {
		t.Fatalf("recovered cloud target journey did not pass: step=%+v err=%v", step, err)
	}
	expectedKey := releases.CloudRecoveryTargetVerificationIdempotencyKey(req.OperationID, "s2c-recovery-op-1")
	if len(client.created) != 1 || client.created[0].GetIdempotencyKey() != expectedKey || step.RecoveryTargetVerificationKey != expectedKey || step.RecoveryTargetVerificationKey == step.TargetVerificationKey || step.RecoveryTargetVerificationReceipt == nil || step.TargetVerificationState != "" {
		t.Fatalf("recovery receipt reused or overwrote original journey identity: step=%+v requests=%+v", step, client.created)
	}
	stored, err := repo.GetCloudStep(context.Background(), req.OperationID)
	if err != nil || stored.RecoveryTargetVerificationState != "passed" || string(stored.RecoveryTargetVerificationReceipt) != string(step.RecoveryTargetVerificationReceipt) {
		t.Fatalf("recovery journey receipt was not durable: step=%+v err=%v", stored, err)
	}
	saved := savedTargetReceipt(t, stored.RecoveryTargetVerificationReceipt)
	if saved.GetReceiptId() != "tg-recovery-1" || saved.GetProducedEvidenceSet().GetProducerReceiptId() != "tg-recovery-1" {
		t.Fatal("recovery lost its admitted Test Genie receipt identity")
	}
}

func TestCloudRecoveryWaitRejectsOriginalDeploymentReceipt(t *testing.T) {
	o, repo, client, req, receipt := targetVerificationFixture(t)
	client.createReceipt = &validationv1.ValidationReceipt{ReceiptId: "tg-deploy", State: validationv1.ReceiptState_RECEIPT_STATE_RUNNING, Revision: 1}
	client.waitState = validationv1.ReceiptState_RECEIPT_STATE_SUCCEEDED
	original, err := o.verifyCloudTarget(t.Context(), req, receipt)
	if err != nil {
		t.Fatal(err)
	}

	// All release, artifact and target bindings match, but deployment evidence
	// cannot substitute for the receipt issued to the recovery operation.
	input := recoveryVerificationRequest(o, req, receipt)
	client.createReceipt = &validationv1.ValidationReceipt{ReceiptId: "tg-recovery", State: validationv1.ReceiptState_RECEIPT_STATE_RUNNING, Revision: 1}
	client.waitReceipt = savedTargetReceipt(t, original.TargetVerificationReceipt)
	step, err := o.VerifyRecoveredCloudTarget(t.Context(), input)
	if err == nil || step == nil || step.RecoveryTargetVerificationState != "ambiguous" {
		t.Fatalf("unrelated wait receipt did not leave recovery resumable: err=%v", err)
	}
	stored := repo.cloudSteps[req.OperationID]
	if stored.RecoveryTargetVerificationState != "ambiguous" || !proto.Equal(savedTargetReceipt(t, stored.RecoveryTargetVerificationReceipt), client.createReceipt) {
		t.Fatal("the untrusted wait response replaced the admitted recovery receipt")
	}
	if stored.TargetVerificationState != "passed" || string(stored.TargetVerificationReceipt) != string(original.TargetVerificationReceipt) {
		t.Fatal("the recovery wait overwrote the original deployment evidence")
	}

	client.getReceipt = terminalTargetReceipt(client.created[1], "tg-recovery", validationv1.ReceiptState_RECEIPT_STATE_SUCCEEDED)
	step, err = o.VerifyRecoveredCloudTarget(t.Context(), input)
	if err != nil || step == nil || step.RecoveryTargetVerificationState != "passed" || client.getReceiptID != "tg-recovery" || len(client.created) != 2 {
		t.Fatalf("recovery failed to reattach to its own receipt: get=%q create=%d err=%v", client.getReceiptID, len(client.created), err)
	}
}

func TestVerifyCloudTargetRejectsMismatchedOrFailedTerminalReceipt(t *testing.T) {
	for _, tc := range []struct {
		name, want string
		mutate     func(*validationv1.ValidationReceipt)
	}{
		{name: "wrong scenario", want: "ambiguous", mutate: func(r *validationv1.ValidationReceipt) { r.ProducedEvidenceSet.Target = "other-scenario" }},
		{name: "binding mismatch", want: "ambiguous", mutate: func(r *validationv1.ValidationReceipt) { r.CloudTargetVerification.TargetKey = "other-target" }},
		{name: "failed producer", want: "failed", mutate: func(r *validationv1.ValidationReceipt) { r.State = validationv1.ReceiptState_RECEIPT_STATE_FAILED }},
		{name: "missing retained evidence", want: releases.JourneyInconclusive, mutate: func(r *validationv1.ValidationReceipt) { r.ProducedEvidenceSet = nil }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			o, repo, client, req, receipt := targetVerificationFixture(t)
			request, err := o.cloudTargetVerificationAdmission(context.Background(), req, receipt, "")
			if err != nil {
				t.Fatal(err)
			}
			terminal := terminalTargetReceipt(request.request, "tg-receipt-1", validationv1.ReceiptState_RECEIPT_STATE_SUCCEEDED)
			tc.mutate(terminal)
			client.createReceipt = terminal
			if step, verifyErr := o.verifyCloudTarget(context.Background(), req, receipt); verifyErr == nil || step == nil || step.TargetVerificationState != tc.want {
				t.Fatalf("invalid terminal evidence was accepted: step=%+v err=%v", step, verifyErr)
			}
			if (repo.cloudSteps[req.OperationID].RecoveryState != "") != (tc.want == "failed") {
				t.Fatal("only a confirmed journey failure should open recovery")
			}
			if repo.cloudSteps[req.OperationID].TargetVerificationState != tc.want {
				t.Fatalf("expected journey disposition was not persisted: %+v", repo.cloudSteps[req.OperationID])
			}
		})
	}
}

func TestVerifyCloudTargetReattachesPendingReceiptAfterRestart(t *testing.T) {
	o, repo, client, req, cloudReceipt := targetVerificationFixture(t)
	client.createReceipt = &validationv1.ValidationReceipt{ReceiptId: "tg-receipt-1", State: validationv1.ReceiptState_RECEIPT_STATE_RUNNING, Revision: 1}
	client.waitReceipt = &validationv1.ValidationReceipt{ReceiptId: "tg-receipt-1", State: validationv1.ReceiptState_RECEIPT_STATE_RUNNING, Revision: 1}
	client.timedOut = true
	step, err := o.verifyCloudTarget(context.Background(), req, cloudReceipt)
	if err == nil || step == nil || step.TargetVerificationState != "ambiguous" {
		t.Fatalf("pending TG operation was treated as terminal: step=%+v err=%v", step, err)
	}
	// Simulate a process restart by rebuilding the orchestrator over the same
	// durable repo and making TG's exact receipt terminal.
	client.getReceipt = terminalTargetReceipt(client.created[0], "tg-receipt-1", validationv1.ReceiptState_RECEIPT_STATE_SUCCEEDED)
	client.timedOut = false
	client.waitReceipt = nil
	o = &Orchestrator{releasesRepo: repo, releaseIdentity: o.releaseIdentity, targetVerificationClient: client}
	step, err = o.verifyCloudTarget(context.Background(), req, cloudReceipt)
	if err != nil || step == nil || step.TargetVerificationState != "passed" || client.getCalls != 1 || len(client.created) != 1 {
		t.Fatalf("resume did not reattach by receipt ID: step=%+v get=%d create=%d err=%v", step, client.getCalls, len(client.created), err)
	}
}

func TestVerifyCloudTargetPersistsAdmissionBeforeLostAckAndReusesStableKey(t *testing.T) {
	o, repo, client, req, cloudReceipt := targetVerificationFixture(t)
	client.createErr = errors.New("connection lost after request may have been accepted")
	step, err := o.verifyCloudTarget(context.Background(), req, cloudReceipt)
	if err == nil || step == nil || step.TargetVerificationState != "ambiguous" || len(step.TargetVerificationReceipt) == 0 {
		t.Fatalf("lost create acknowledgement was not durably attached: step=%+v err=%v", step, err)
	}
	client.createErr = nil
	client.createReceipt = terminalTargetReceipt(client.created[0], "tg-receipt-1", validationv1.ReceiptState_RECEIPT_STATE_SUCCEEDED)
	o = &Orchestrator{releasesRepo: repo, releaseIdentity: o.releaseIdentity, targetVerificationClient: client}
	step, err = o.verifyCloudTarget(context.Background(), req, cloudReceipt)
	if err != nil || step == nil || step.TargetVerificationState != "passed" || len(client.created) != 2 || client.created[0].GetIdempotencyKey() != client.created[1].GetIdempotencyKey() {
		t.Fatalf("lost-ack replay did not reuse stable admission identity: step=%+v requests=%d err=%v", step, len(client.created), err)
	}
}

func TestCloudOwnerEnvelopeResumesExactServerAndSignedArtifact(t *testing.T) {
	o, repo, client, req, receipt := targetVerificationFixture(t)
	req.CloudManifest = nil
	req.CloudExistingDeploymentID = receipt.DeploymentID
	req.CloudTargetID = "machine:production"
	req.CloudReviewedPlanDigest = "reviewed"
	req.CloudExpectedDeploymentFence = 4
	receipt.TargetKey = req.CloudTargetID
	receipt.OperationID = "s2c-operation"
	step := repo.cloudSteps[req.OperationID]
	step.OwnerOperationID = receipt.OperationID
	step.Receipt, _ = json.Marshal(map[string]any{"receipt": receipt})
	repo.cloudSteps[req.OperationID] = step
	o.cloudClient = &verificationResumeCloud{}
	client.createReceipt = &validationv1.ValidationReceipt{ReceiptId: "tg-receipt-1", State: validationv1.ReceiptState_RECEIPT_STATE_RUNNING, Revision: 1}
	client.waitState = validationv1.ReceiptState_RECEIPT_STATE_SUCCEEDED
	verified, err := o.ResumeCloudVerification(context.Background(), req)
	if err != nil || verified.TargetVerificationState != "passed" || len(client.created) != 1 {
		t.Fatalf("owner receipt resume: %v, step %+v", err, verified)
	}
	qualification := client.created[0].GetReleaseQualification()
	if len(qualification.Targets) != 2 || qualification.Targets[0] != "linux-x64" || qualification.Targets[1] != receipt.TargetKey {
		t.Fatalf("server and artifact binding missing %+v", qualification)
	}
	step.OwnerOperationID = "other"
	repo.cloudSteps[req.OperationID] = step
	if _, err := o.ResumeCloudVerification(context.Background(), req); err == nil {
		t.Fatal("accepted unrelated owner operation")
	}
	step.OwnerOperationID = receipt.OperationID
	repo.cloudSteps[req.OperationID] = step
	req.CloudTargetID = "machine:other"
	if _, err := o.ResumeCloudVerification(context.Background(), req); err == nil || len(client.created) != 1 {
		t.Fatal("accepted another reviewed machine")
	}
}

func TestCloudTargetVerificationUsesQualifiedReleaseAndArtifact(t *testing.T) {
	o, repo, _, req, receipt := targetVerificationFixture(t)
	candidate := o.releaseIdentity.(*targetVerificationIdentityRepo).candidate
	expected := releases.CandidateQualificationRequest(candidate, repo.intent)
	admission, err := o.cloudTargetVerificationAdmission(t.Context(), req, receipt, "")
	if err != nil {
		t.Fatal(err)
	}
	actual := admission.request
	if !proto.Equal(actual.GetReleaseQualification(), expected.GetReleaseQualification()) ||
		!proto.Equal(actual.GetS2DCandidateArtifact(), expected.GetS2DCandidateArtifact()) ||
		!proto.Equal(actual.GetExpectedCandidateIdentity(), expected.GetExpectedCandidateIdentity()) || actual.GetPlanId() != expected.GetPlanId() {
		t.Fatal("target verification changed the qualified release or artifact")
	}
	if actual.GetCallerExecutionId() != req.OperationID || actual.GetProducer() != "target-journey-verification" ||
		actual.GetIdempotencyKey() == expected.GetIdempotencyKey() || actual.GetCloudTargetVerification().GetDeploymentId() != receipt.DeploymentID {
		t.Fatal("target verification lost its independent operation or target")
	}
}

func TestCloudTargetVerificationRejectsDriftBeforeEvidenceProduction(t *testing.T) {
	for _, change := range []string{"intent binding", "policy", "destination", "bundle", "unreviewed machine", "multiple artifacts"} {
		t.Run(change, func(t *testing.T) {
			o, repo, client, req, receipt := targetVerificationFixture(t)
			candidate := &o.releaseIdentity.(*targetVerificationIdentityRepo).candidate.Candidate
			switch change {
			case "intent binding":
				repo.boundCandidate = "other"
			case "policy":
				candidate.PolicyDigest = "other"
			case "destination":
				req.DestinationRevisionID = "other"
			case "bundle":
				receipt.BundleSHA256 = strings.Repeat("d", 64)
			case "unreviewed machine":
				receipt.TargetKey = "machine:other"
			case "multiple artifacts":
				candidate.Artifacts = append(candidate.Artifacts, candidate.Artifacts[0])
			}
			if _, err := o.verifyCloudTarget(t.Context(), req, receipt); err == nil || len(client.created) != 0 {
				t.Fatalf("verification accepted %s, created %d requests", change, len(client.created))
			}
		})
	}
}
