package releases

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/mux"
	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
	scenariovalidationv1 "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-validation/v1"
	validationv1 "github.com/vrooli/vrooli/packages/proto/gen/go/test-genie/v1/validation"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/types/known/timestamppb"
)

type cloudRecoveryReconcileRepo struct {
	*mockRepo
	operation *Operation
	step      *CloudStep
	fence     uint64
}

func (r *cloudRecoveryReconcileRepo) GetOperation(_ context.Context, id string) (*Operation, error) {
	if r.operation == nil || r.operation.ID != id {
		return nil, context.Canceled
	}
	return r.operation, nil
}
func (r *cloudRecoveryReconcileRepo) GetCloudStep(_ context.Context, id string) (*CloudStep, error) {
	if r.step == nil || r.step.OperationID != id {
		return nil, context.Canceled
	}
	copy := *r.step
	return &copy, nil
}
func (r *cloudRecoveryReconcileRepo) RecordCloudStep(_ context.Context, step CloudStep) error {
	copy := step
	r.step = &copy
	return nil
}
func (r *cloudRecoveryReconcileRepo) AcquireOperationLease(_ context.Context, id, owner string, _ time.Duration) (*OperationLease, bool, error) {
	r.fence++
	return &OperationLease{OperationID: id, Owner: owner, Fence: r.fence, ExpiresAt: time.Now().Add(time.Minute)}, true, nil
}
func (r *cloudRecoveryReconcileRepo) ReleaseOperationLease(context.Context, *OperationLease) error {
	return nil
}
func (r *cloudRecoveryReconcileRepo) UpdateOperationFenced(_ context.Context, _ *OperationLease, status, stage, reason string) error {
	r.operation.Status, r.operation.ActiveStage, r.operation.Error = status, stage, reason
	return nil
}
func (r *cloudRecoveryReconcileRepo) AppendOperationEvent(context.Context, *OperationLease, string, string, string) error {
	return nil
}
func (r *cloudRecoveryReconcileRepo) RecordRecoveryReceipt(_ context.Context, receipt RecoveryReceipt) error {
	for _, prior := range r.recovery {
		if prior.ReleaseID == receipt.ReleaseID && prior.ExternalReceipt == receipt.ExternalReceipt {
			return nil
		}
	}
	r.recovery = append(r.recovery, receipt)
	return nil
}

type cloudRecoveryReadbackFake struct {
	findResult *CloudRecoveryOperation
	getResult  *CloudRecoveryOperation
	findCalls  int
	getCalls   int
	getID      string
	key        string
}

func (f *cloudRecoveryReadbackFake) FindCloudRecoveryOperation(_ context.Context, deploymentID, key string) (*CloudRecoveryOperation, error) {
	f.findCalls++
	f.key = key
	if f.findResult == nil {
		return nil, nil
	}
	copy := *f.findResult
	return &copy, nil
}
func (f *cloudRecoveryReadbackFake) GetCloudRecoveryOperation(_ context.Context, deploymentID, id string) (*CloudRecoveryOperation, error) {
	f.getCalls++
	f.getID = id
	if f.getResult == nil {
		return nil, nil
	}
	copy := *f.getResult
	return &copy, nil
}

type cloudRecoveryReconcileOrchestrator struct {
	*mockOrch
	*cloudRecoveryReadbackFake
}

type recoveredCandidateIdentityRepo struct {
	*targetRecoveryIdentityStub
	match FinalizedCandidateIntent
}

type targetRecoveryIdentityStub struct{}

func (*targetRecoveryIdentityStub) RegisterCandidate(context.Context, Candidate) (*CandidateRecord, error) {
	return nil, errors.New("not used")
}
func (*targetRecoveryIdentityStub) GetCandidate(context.Context, string) (*CandidateRecord, error) {
	return nil, errors.New("not used")
}
func (*targetRecoveryIdentityStub) RegisterDestinationRevision(context.Context, DestinationRevision) (*DestinationRevisionRecord, error) {
	return nil, errors.New("not used")
}
func (*targetRecoveryIdentityStub) GetDestinationRevision(context.Context, string) (*DestinationRevisionRecord, error) {
	return nil, errors.New("not used")
}
func (*targetRecoveryIdentityStub) RegisterReview(context.Context, string, ReviewBinding, string, *time.Time) (*ReviewRecord, error) {
	return nil, errors.New("not used")
}
func (*targetRecoveryIdentityStub) GetReview(context.Context, string) (*ReviewRecord, error) {
	return nil, errors.New("not used")
}
func (r *recoveredCandidateIdentityRepo) CandidateIntentsBySourceReleaseDigest(_ context.Context, digest string) ([]FinalizedCandidateIntent, error) {
	if r.match.Intent == nil || r.match.Intent.CandidateIntent.SourceReleaseDigest != digest {
		return nil, nil
	}
	return []FinalizedCandidateIntent{r.match}, nil
}

type recoveredTargetVerifierFake struct {
	*cloudRecoveryReconcileOrchestrator
	request CloudRecoveryTargetVerificationRequest
	result  *CloudStep
	err     error
}

func (f *recoveredTargetVerifierFake) VerifyRecoveredCloudTarget(_ context.Context, request CloudRecoveryTargetVerificationRequest) (*CloudStep, error) {
	f.request = request
	return f.result, f.err
}

func bindRecoveryPublication(t *testing.T, repo *cloudRecoveryReconcileRepo, scenario, domain, bundle string) {
	t.Helper()
	op := repo.operation
	release := repo.store[op.ReleaseID]
	release.OperationID, release.ReadinessReviewKey = op.ID, "review-current"
	release.Channel, release.GitCommitHash, release.ArtifactDigest, release.AuthorizationEpoch = "staging", "commit-current", "manifest-current", 7
	release.Platforms = []ReleasePlatform{{Platform: "linux-x64", Status: PlatformStatusPending}}
	req := DeployRequest{
		ReleaseID: release.ID, ProfileID: release.ProfileID, CandidateID: release.CandidateID, DestinationRevisionID: release.DestinationRevisionID,
		ReadinessReviewKey: release.ReadinessReviewKey, GitCommitHash: release.GitCommitHash, ArtifactDigest: release.ArtifactDigest,
		AuthorizationEpoch: release.AuthorizationEpoch, Channel: release.Channel, Platforms: releasePlatforms(release),
		CloudExistingDeploymentID: release.DeploymentID, CloudTargetID: "linux-x64", CloudCandidateReleaseDigest: "sha256:current-release", CloudBundleSHA256: bundle,
	}
	var err error
	op.RequestSnapshot, err = snapshotForDeployRequest(req)
	if err != nil {
		t.Fatal(err)
	}
	repo.step.OwnerOperationID = "s2c-deploy"
	pub := &repo.publications[0]
	pub.TargetID = "cloud:" + scenario
	pub.DestinationObject = fmt.Sprintf("sha256:%x", sha256.Sum256([]byte(strings.Join([]string{scenario, "host.example", "/srv/app", domain}, "\x00"))))
	repo.step.Receipt, err = json.Marshal(map[string]any{
		"receipt": map[string]any{
			"deployment_id": release.DeploymentID, "destination_id": pub.DestinationObject, "destination_host": "host.example", "destination_workdir": "/srv/app",
			"destination_domain": domain, "scenario_id": scenario, "operation_id": repo.step.OwnerOperationID, "bundle_sha256": bundle, "release_digest": pub.ArtifactDigest,
			"target_key": req.CloudTargetID, "outcome": "deployed", "health": "healthy", "producer_ref": pub.Producer, "external_receipt": pub.ExternalReceipt, "observed_at": pub.ObservedAt,
		},
		"publication": map[string]any{
			"review_ref": pub.ReviewKey, "release_digest": pub.ArtifactDigest, "activated_release_digest": pub.ArtifactDigest,
			"predecessor_release_digest": pub.PredecessorArtifactDigest, "state": "published", "target_key": req.CloudTargetID,
		},
		"evidence": map[string]any{"producer_ref": pub.Producer, "passed": true, "release_digest": pub.ArtifactDigest, "target_key": req.CloudTargetID, "required_cells": 1},
	})
	if err != nil {
		t.Fatal(err)
	}
}

func validCloudRecoveryReconcileFixture(t *testing.T) (*cloudRecoveryReconcileRepo, string, *CloudRecoveryOperation) {
	t.Helper()
	releaseID := "release-human-cloud-rollback"
	operationID := operationIDForRelease(releaseID)
	repo := &cloudRecoveryReconcileRepo{
		mockRepo:  newMockRepo(),
		operation: &Operation{ID: operationID, ReleaseID: releaseID, ProfileID: "web-console/staging", Status: OperationFailed, ActiveStage: "cloud_health"},
		step: &CloudStep{
			OperationID: operationID, RequestKey: "dm-cloud:" + operationID, RequestDigest: "sha256:request", State: "recovery_decision_required",
			DeploymentID: "dep-human", VerificationReceipt: json.RawMessage(`{"healthy":false,"deployment_id":"dep-human","reason_code":"release_mismatch"}`),
			RecoveryIdempotencyKey: CloudRecoveryIdempotencyKey(operationID), RecoveryState: "awaiting_human_recovery", RecoveryReason: "health verification failed",
		},
	}
	repo.store[releaseID] = &Release{ID: releaseID, ProfileID: "web-console/staging", CandidateID: "candidate-current", DestinationRevisionID: "destination-current", DeploymentID: "dep-human", Status: StatusFailed}
	repo.publications = []PublicationReceipt{{
		CandidateID: "candidate-current", DestinationRevisionID: "destination-current",
		ArtifactDigest: "sha256:current-release", Producer: "scenario-to-cloud",
		ExternalReceipt: "deploy-receipt", Outcome: ReceiptVerified, ObservedAt: time.Now().Add(-time.Minute), ReviewKey: "review-current",
		PredecessorArtifactDigest: "sha256:last-good",
	}}
	bindRecoveryPublication(t, repo, "landing-page-business-suite", "lpbs.example", "sha256:current-bundle")
	owner := &CloudRecoveryOperation{
		DeploymentID: "dep-human", OperationID: "s2c-recovery-human", IdempotencyKey: CloudRecoveryIdempotencyKey(operationID),
		Action: "rollback", Status: "pending", ExpectedCurrentBundleSHA256: "current-bundle",
		LastGoodReleaseDigest: "sha256:last-good", ReleaseDigest: "sha256:last-good", ReviewRef: "review-current", PreviewRef: "preview-human",
		DataCompatibility: "compatible",
	}
	return repo, operationID, owner
}

func TestCloudRecoveryHandoffIsExactAndHumanAuthorized(t *testing.T) {
	repo, operationID, _ := validCloudRecoveryReconcileFixture(t)
	repo.step.VerificationReceipt = json.RawMessage(`{"healthy":false,"deployment_id":"dep-human","reason_code":"release_mismatch","details":"wrong release","observed_at":"` + time.Now().UTC().Format(time.RFC3339Nano) + `"}`)
	handoff := buildCloudRecoveryHandoff(repo.operation, repo.step)
	if handoff == nil || handoff.OperationID != operationID || handoff.ReleaseID != repo.operation.ReleaseID || handoff.DeploymentID != "dep-human" || handoff.RecoveryKey != CloudRecoveryIdempotencyKey(operationID) {
		t.Fatalf("handoff identity = %+v", handoff)
	}
	if handoff.CurrentReleaseDigest != "sha256:current-release" || handoff.LastGoodReleaseDigest != "sha256:last-good" || handoff.VerificationReason != "release_mismatch: wrong release" || handoff.EvidenceSHA256 == "" || handoff.EvidenceFreshness != "fresh" {
		t.Fatalf("handoff evidence = %+v", handoff)
	}
	if handoff.Available || handoff.State != "awaiting_human_decision" || handoff.BlockedReason == "" || handoff.NextAction == "" {
		t.Fatalf("handoff crossed human authorization boundary: %+v", handoff)
	}
	if handoff.CurrentBundleSHA256 != "sha256:current-bundle" || handoff.ReviewRef != "review-current" {
		t.Fatalf("missing published rollback identity: %+v", handoff)
	}
}

func TestCloudRecoveryHandoffRejectsForeignKeyOrMissingReview(t *testing.T) {
	repo, _, _ := validCloudRecoveryReconcileFixture(t)
	repo.step.Receipt = json.RawMessage(strings.ReplaceAll(string(repo.step.Receipt), "review-current", ""))
	handoff := buildCloudRecoveryHandoff(repo.operation, repo.step)
	if handoff == nil || handoff.State != "handoff_incomplete" || handoff.RecoveryKey == "" || handoff.ReviewRef != "" {
		t.Fatalf("unbound publication: %+v", handoff)
	}
	repo.step.RecoveryIdempotencyKey = "dm-recovery:other-operation"
	handoff = buildCloudRecoveryHandoff(repo.operation, repo.step)
	if handoff == nil || handoff.State != "handoff_incomplete" || handoff.RecoveryKey != "" {
		t.Fatalf("foreign key projected: %+v", handoff)
	}
}

func TestCloudRecoveryRefusesConflictingPublicationHistory(t *testing.T) {
	repo, id, _ := validCloudRecoveryReconcileFixture(t)
	other := repo.publications[0]
	other.DestinationObject = "dep-human"
	repo.publications = append(repo.publications, other)
	reader := &cloudRecoveryReadbackFake{}
	orch := &cloudRecoveryReconcileOrchestrator{mockOrch: &mockOrch{}, cloudRecoveryReadbackFake: reader}
	handler := NewHandler(repo, nil, nil, orch, nil).WithReadAuthorization(func(context.Context) error { return nil })
	response := reconcileCloudRecoveryRequest(handler, id)
	if response.Code != http.StatusConflict || reader.findCalls != 0 || reader.getCalls != 0 {
		t.Fatalf("conflicting cloud history reached owner: status=%d reads=%d", response.Code, reader.findCalls+reader.getCalls)
	}
}

func TestCloudRecoveryRefusesMissingHealthVerdict(t *testing.T) {
	repo, _, _ := validCloudRecoveryReconcileFixture(t)
	repo.step.VerificationReceipt = json.RawMessage(`{"deployment_id":"dep-human"}`)
	handoff := buildCloudRecoveryHandoff(repo.operation, repo.step)
	if handoff == nil || handoff.State != "handoff_incomplete" || handoff.FailureKind != "" {
		t.Fatalf("missing health result projected as failure: %+v", handoff)
	}
	if _, err := NewHandler(repo, nil, nil, nil, nil).cloudRecoveryIdentity(context.Background(), repo.operation, repo.step, repo.store[repo.operation.ReleaseID]); err == nil {
		t.Fatal("reconciliation accepted an unknown health verdict")
	}
}

func TestGreenHealthWithFailedTargetJourneyCreatesExactRecoveryHandoff(t *testing.T) {
	repo, operationID, _ := validCloudRecoveryReconcileFixture(t)
	repo.step.VerificationState = "passed"
	repo.step.VerificationKey = CloudVerificationIdempotencyKey(operationID)
	repo.step.VerificationRequestDigest = "sha256:health-request"
	repo.step.VerificationReceipt = json.RawMessage(`{"healthy":true,"deployment_id":"dep-human","observed_release_digest":"sha256:current-bundle","observed_at":"2026-11-24T12:00:00Z"}`)
	binding := &validationv1.CloudTargetVerification{DeploymentId: "dep-human", TargetKey: "linux-x64", HttpsOrigin: "https://lpbs.example", ExpectedS2CReleaseDigest: "sha256:current-release", ExpectedDeployedBundleSha256: "current-bundle"}
	qualification := &validationv1.ReleaseQualificationIdentity{Scenario: "landing-page-business-suite", ProfileId: "web-console/staging", DestinationRevisionId: "destination-current", Channel: "staging", AuthorizationEpoch: 7, CandidateCommit: "commit-current", ArtifactDigest: "manifest-current", CandidateId: "candidate-current"}
	s2d := &validationv1.S2DCandidateArtifactBinding{ObjectId: "custody-recovered", TargetArtifactDigest: "sha256:artifact", Target: "linux-x64", Qualification: &validationv1.S2DQualificationIdentity{CandidateId: "candidate-current"}}
	receipt := &validationv1.ValidationReceipt{
		ReceiptId: "tg-receipt-failed", State: validationv1.ReceiptState_RECEIPT_STATE_FAILED,
		ReasonCode: validationv1.ValidationReasonCode_VALIDATION_REASON_CODE_REQUIRED_EVIDENCE_FAILED,
		Detail:     "public pricing journey returned 503", TerminalAt: timestamppb.Now(),
		AdmittedIdentity:     &validationv1.SourceIdentity{Commit: "commit-current"},
		ObservedIdentity:     &validationv1.SourceIdentity{Commit: "commit-current"},
		ProducedEvidenceSet:  &scenariovalidationv1.RetainedEvidenceSet{ProducerReceiptId: "tg-receipt-failed", Producer: "target-journey-verification", Target: "landing-page-business-suite", RunId: "run-failed-1", CandidateIdentity: "candidate-current", CatalogDigest: "sha256:catalog", Artifacts: []*commonv1.EvidenceRef{{Producer: "target-journey-verification", ArtifactId: "journey-log", Kind: "journey-observation", Checksum: strings.Repeat("a", 64), SizeBytes: 20}}},
		ReleaseQualification: qualification, S2DCandidateArtifact: s2d, CloudTargetVerification: binding,
	}
	receiptJSON, err := (protojson.MarshalOptions{UseProtoNames: true}).Marshal(receipt)
	if err != nil {
		t.Fatal(err)
	}
	recordJSON, err := json.Marshal(struct {
		Binding              *validationv1.CloudTargetVerification      `json:"binding"`
		ReleaseQualification *validationv1.ReleaseQualificationIdentity `json:"release_qualification"`
		S2DCandidateArtifact *validationv1.S2DCandidateArtifactBinding  `json:"s2d_candidate_artifact"`
		Receipt              json.RawMessage                            `json:"receipt"`
	}{binding, qualification, s2d, receiptJSON})
	if err != nil {
		t.Fatal(err)
	}
	repo.step.TargetVerificationKey = CloudTargetVerificationIdempotencyKey(operationID)
	repo.step.TargetVerificationRequestDigest = "sha256:request"
	repo.step.TargetVerificationState = "failed"
	repo.step.TargetVerificationReceipt = recordJSON

	handoff := buildCloudRecoveryHandoff(repo.operation, repo.step)
	if handoff == nil || handoff.State != "awaiting_human_decision" || handoff.FailureKind != "target_journey" || handoff.CandidateID != "candidate-current" || handoff.EvidenceRunID != "run-failed-1" || handoff.EvidenceSHA256 == "" || !strings.Contains(handoff.VerificationReason, "503") {
		t.Fatalf("green health did not produce a precise human recovery handoff: %+v", handoff)
	}
	if handoff.Available || !strings.Contains(handoff.BlockedReason, "human start") {
		t.Fatalf("journey failure crossed the human-only recovery boundary: %+v", handoff)
	}
	if _, err := NewHandler(repo, nil, nil, nil, nil).cloudRecoveryIdentity(context.Background(), repo.operation, repo.step, repo.store[repo.operation.ReleaseID]); err != nil {
		t.Fatalf("exact failed journey did not satisfy recovery identity gate: %v", err)
	}

	bad := *repo.step
	bad.TargetVerificationReceipt = append(json.RawMessage(nil), recordJSON...)
	var altered struct {
		Binding map[string]any `json:"binding"`
	}
	if err := json.Unmarshal(bad.TargetVerificationReceipt, &altered); err != nil {
		t.Fatal(err)
	}
	altered.Binding["expected_s2c_release_digest"] = "sha256:other-release"
	bad.TargetVerificationReceipt, err = json.Marshal(altered)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := targetJourneyFailure(&bad, "dep-human", "sha256:current-release", "current-bundle", "linux-x64"); err == nil {
		t.Fatal("recovery accepted target journey evidence from a different release")
	}
}

func reconcileCloudRecoveryRequest(handler *Handler, operationID string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "/api/v1/release-operations/"+operationID+"/reconcile-cloud-recovery", nil)
	req = mux.SetURLVars(req, map[string]string{"operation_id": operationID})
	response := httptest.NewRecorder()
	handler.ReconcileCloudRecoveryOperation(response, req)
	return response
}

func TestHumanCloudRecoveryReadbackAttachesByKeyThenExactIDAcrossHandlerRestart(t *testing.T) {
	repo, operationID, owner := validCloudRecoveryReconcileFixture(t)
	reader := &cloudRecoveryReadbackFake{findResult: owner}
	orch := &cloudRecoveryReconcileOrchestrator{mockOrch: &mockOrch{}, cloudRecoveryReadbackFake: reader}
	auth := func(context.Context) error { return nil }
	handler := NewHandler(repo, nil, nil, orch, nil).WithDurableOperations(true).WithReadAuthorization(auth)

	response := reconcileCloudRecoveryRequest(handler, operationID)
	if response.Code != http.StatusOK {
		t.Fatalf("first reconciliation status=%d body=%s", response.Code, response.Body.String())
	}
	if reader.findCalls != 1 || reader.key != CloudRecoveryIdempotencyKey(operationID) || reader.getCalls != 0 {
		t.Fatalf("first lookup did not use the stable DM key: %+v", reader)
	}
	if repo.step.RecoveryState != "owner_pending" || repo.step.RecoveryOwnerOperationID != owner.OperationID || repo.step.RecoveryPreviewRef != owner.PreviewRef || repo.operation.Status != OperationAmbiguous {
		t.Fatalf("pending operation was not durably attached: step=%+v operation=%+v", repo.step, repo.operation)
	}

	owner.Status = "succeeded"
	owner.ReceiptJSON = json.RawMessage(`{"schema_version":1,"deployment_id":"dep-human","operation_id":"s2c-recovery-human","action":"rollback","outcome":"rolled_back","health":"healthy","bundle_sha256":"repair-bundle","external_receipt":"s2c-recovery-receipt","observed_at":"2026-11-24T12:00:00Z","dry_run":false,"preview_ref":"preview-human","review_key":"review-current","release_digest":"sha256:last-good"}`)
	reader.getResult = owner
	// A new handler models a DM process restart; SQL-backed CloudStep is the
	// same durable repository and already contains the exact owner operation ID.
	handler = NewHandler(repo, nil, nil, orch, nil).WithDurableOperations(true).WithReadAuthorization(auth)
	response = reconcileCloudRecoveryRequest(handler, operationID)
	if response.Code != http.StatusOK {
		t.Fatalf("terminal reconciliation status=%d body=%s", response.Code, response.Body.String())
	}
	if reader.findCalls != 1 || reader.getCalls != 1 || reader.getID != owner.OperationID {
		t.Fatalf("restart did not reattach to the exact owner operation: %+v", reader)
	}
	if repo.step.RecoveryState != "rolled_back_unverified" || repo.step.RecoveryReleaseDigest != "sha256:last-good" || string(repo.step.RecoveryReceipt) != string(owner.ReceiptJSON) || repo.operation.Status != OperationAmbiguous || repo.operation.ActiveStage != "recovery_candidate_unresolved" {
		t.Fatalf("terminal recovery was claimed complete without fresh Test Genie evidence: step=%+v operation=%+v", repo.step, repo.operation)
	}
	if !strings.Contains(repo.step.RecoveryReason, "candidate intent repository") || reader.findCalls != 1 || reader.getCalls != 1 {
		t.Fatalf("missing recovery candidate/artifact binding was not explicit or reconciliation was not read-only: reason=%q reader=%+v", repo.step.RecoveryReason, reader)
	}
	if len(repo.recovery) != 1 || !repo.recovery[0].Valid() || repo.recovery[0].ExternalReceipt != "s2c-recovery-receipt" {
		t.Fatalf("DM recovery receipt settlement = %+v", repo.recovery)
	}
}

func TestHumanCloudRecoveryCompletesOnlyAfterRecoveredCandidateJourneyPasses(t *testing.T) {
	repo, operationID, owner := validCloudRecoveryReconcileFixture(t)
	owner.Status = "succeeded"
	owner.ExpectedCurrentBundleSHA256 = strings.Repeat("b", 64)
	owner.ReceiptJSON = json.RawMessage(`{"schema_version":1,"deployment_id":"dep-human","operation_id":"s2c-recovery-human","action":"rollback","outcome":"rolled_back","health":"healthy","bundle_sha256":"` + strings.Repeat("f", 64) + `","external_receipt":"s2c-recovery-receipt","observed_at":"2026-11-24T12:00:00Z","dry_run":false,"preview_ref":"preview-human","review_key":"review-current","release_digest":"sha256:last-good"}`)
	owner.ReleaseDigest = "sha256:last-good"
	bindRecoveryPublication(t, repo, "unrelated-cloud-tool", "tool.example", strings.Repeat("b", 64))
	reader := &cloudRecoveryReadbackFake{findResult: owner}
	orch := &cloudRecoveryReconcileOrchestrator{mockOrch: &mockOrch{}, cloudRecoveryReadbackFake: reader}
	digest := "last-good"
	target := TargetIdentity{ID: "linux-x64", Platform: "desktop", OS: "linux", Architecture: "amd64", Format: "AppImage"}
	intent := &CandidateIntentRecord{ID: "recovered-intent", CandidateIntent: CandidateIntent{Scenario: "unrelated-cloud-tool", ProfileID: "web-console/staging", CandidateCommit: "recovered-commit", ProfileRevision: "profile-v1", PolicyDigest: "policy-v1", Targets: []TargetIdentity{target}, SourceReleaseDigest: digest}}
	candidate := &CandidateRecord{ID: "recovered-candidate", ArtifactManifestDigest: "artifact-manifest", Candidate: Candidate{SourceRevision: "recovered-commit", ProfileRevision: "profile-v1", PolicyDigest: "policy-v1", Artifacts: []CandidateArtifact{{Target: target, ImmutableRef: "s2d-custody:recovered-object", Digest: "sha256:" + strings.Repeat("c", 64)}}}}
	identity := &recoveredCandidateIdentityRepo{targetRecoveryIdentityStub: &targetRecoveryIdentityStub{}, match: FinalizedCandidateIntent{Intent: intent, Candidate: candidate}}
	verifier := &recoveredTargetVerifierFake{cloudRecoveryReconcileOrchestrator: orch, result: &CloudStep{
		RecoveryTargetVerificationReceipt:       json.RawMessage(`{"receipt_id":"tg-recovered"}`),
		RecoveryTargetVerificationKey:           CloudRecoveryTargetVerificationIdempotencyKey(operationID, owner.OperationID),
		RecoveryTargetVerificationRequestDigest: "sha256:recovery-request", RecoveryTargetVerificationState: "passed",
	}}
	handler := NewHandler(repo, nil, nil, verifier, nil).WithIdentityRepository(identity).WithDurableOperations(true).WithReadAuthorization(func(context.Context) error { return nil })
	response := reconcileCloudRecoveryRequest(handler, operationID)
	if response.Code != http.StatusOK || repo.operation.Status != OperationComplete || repo.operation.ActiveStage != "recovery_verified" || repo.step.RecoveryState != "rolled_back_verified" || repo.step.RecoveryTargetVerificationState != "passed" {
		t.Fatalf("exact recovered candidate journey did not settle recovery: status=%d op=%+v step=%+v body=%s", response.Code, repo.operation, repo.step, response.Body.String())
	}
	if verifier.request.CandidateIntent != intent || verifier.request.Candidate != candidate || verifier.request.ReleaseDigest != "sha256:"+digest || verifier.request.BundleSHA256 != strings.Repeat("f", 64) || verifier.request.TargetKey != "linux-x64" || verifier.request.DestinationDomain != "tool.example" {
		t.Fatalf("recovery verifier did not receive the exact recovered identities: %+v", verifier.request)
	}
}

func TestHumanCloudRecoveryKeepsOperationAmbiguousWhileRecoveredJourneyIsPending(t *testing.T) {
	repo, operationID, owner := validCloudRecoveryReconcileFixture(t)
	owner.Status = "succeeded"
	owner.ExpectedCurrentBundleSHA256 = "current-bundle"
	owner.ReceiptJSON = json.RawMessage(`{"schema_version":1,"deployment_id":"dep-human","operation_id":"s2c-recovery-human","action":"rollback","outcome":"rolled_back","health":"healthy","bundle_sha256":"repair-bundle","external_receipt":"s2c-recovery-receipt","observed_at":"2026-11-24T12:00:00Z","dry_run":false,"preview_ref":"preview-human","review_key":"review-current","release_digest":"sha256:last-good"}`)
	bindRecoveryPublication(t, repo, "landing-page-business-suite", "lpbs.example", "current-bundle")
	reader := &cloudRecoveryReadbackFake{findResult: owner}
	orch := &cloudRecoveryReconcileOrchestrator{mockOrch: &mockOrch{}, cloudRecoveryReadbackFake: reader}
	target := TargetIdentity{ID: "linux-x64", Platform: "desktop", OS: "linux", Architecture: "amd64", Format: "AppImage"}
	intent := &CandidateIntentRecord{ID: "recovered-intent", CandidateIntent: CandidateIntent{Scenario: "landing-page-business-suite", ProfileID: "web-console/staging", CandidateCommit: "recovered-commit", ProfileRevision: "profile-v1", PolicyDigest: "policy-v1", Targets: []TargetIdentity{target}, SourceReleaseDigest: "last-good"}}
	candidate := &CandidateRecord{ID: "recovered-candidate", ArtifactManifestDigest: "artifact-manifest", Candidate: Candidate{SourceRevision: "recovered-commit", ProfileRevision: "profile-v1", PolicyDigest: "policy-v1", Artifacts: []CandidateArtifact{{Target: target, ImmutableRef: "s2d-custody:recovered-object", Digest: "sha256:" + strings.Repeat("c", 64)}}}}
	identity := &recoveredCandidateIdentityRepo{targetRecoveryIdentityStub: &targetRecoveryIdentityStub{}, match: FinalizedCandidateIntent{Intent: intent, Candidate: candidate}}
	verifier := &recoveredTargetVerifierFake{cloudRecoveryReconcileOrchestrator: orch, result: &CloudStep{RecoveryTargetVerificationState: "ambiguous"}, err: errors.New("Test Genie is still running")}
	handler := NewHandler(repo, nil, nil, verifier, nil).WithIdentityRepository(identity).WithDurableOperations(true).WithReadAuthorization(func(context.Context) error { return nil })
	response := reconcileCloudRecoveryRequest(handler, operationID)
	if response.Code != http.StatusOK || repo.operation.Status != OperationAmbiguous || repo.operation.ActiveStage != "recovery_target_verification_incomplete" || repo.step.RecoveryState != "rolled_back_verification_pending" || repo.step.RecoveryTargetVerificationState != "ambiguous" {
		t.Fatalf("pending recovered journey was treated as terminal: status=%d op=%+v step=%+v body=%s", response.Code, repo.operation, repo.step, response.Body.String())
	}
}

func TestForwardRepairedReceiptIdentityRemainsDistinctAndIncomplete(t *testing.T) {
	repo, operationID, owner := validCloudRecoveryReconcileFixture(t)
	owner.Action = "forward_repair"
	owner.ReleaseDigest = "sha256:repair-release"
	owner.Status = "succeeded"
	owner.ReceiptJSON = json.RawMessage(`{"schema_version":1,"deployment_id":"dep-human","operation_id":"s2c-recovery-human","action":"forward_repair","outcome":"forward_repaired","health":"healthy","bundle_sha256":"repair-bundle","external_receipt":"s2c-forward-repair","observed_at":"2026-11-24T12:00:00Z","dry_run":false,"preview_ref":"preview-human","review_key":"review-current","release_digest":"sha256:repair-release"}`)
	reader := &cloudRecoveryReadbackFake{findResult: owner}
	orch := &cloudRecoveryReconcileOrchestrator{mockOrch: &mockOrch{}, cloudRecoveryReadbackFake: reader}
	handler := NewHandler(repo, nil, nil, orch, nil).WithReadAuthorization(func(context.Context) error { return nil })
	response := reconcileCloudRecoveryRequest(handler, operationID)
	if response.Code != http.StatusOK || repo.step.RecoveryState != "forward_repaired_unverified" || repo.step.RecoveryReleaseDigest != "sha256:repair-release" || repo.operation.Status != OperationAmbiguous || len(repo.recovery) != 1 || repo.recovery[0].Outcome != "forward_repaired" || repo.recovery[0].ReleaseDigest != "sha256:repair-release" {
		t.Fatalf("forward repair identity was collapsed or claimed complete: status=%d step=%+v operation=%+v receipts=%+v body=%s", response.Code, repo.step, repo.operation, repo.recovery, response.Body.String())
	}
}

func TestHumanCloudRecoveryReadbackFailsClosedOnCrossDeployment(t *testing.T) {
	repo, operationID, owner := validCloudRecoveryReconcileFixture(t)
	owner.DeploymentID = "different-deployment"
	reader := &cloudRecoveryReadbackFake{findResult: owner}
	orch := &cloudRecoveryReconcileOrchestrator{mockOrch: &mockOrch{}, cloudRecoveryReadbackFake: reader}
	handler := NewHandler(repo, nil, nil, orch, nil).WithReadAuthorization(func(context.Context) error { return nil })
	response := reconcileCloudRecoveryRequest(handler, operationID)
	if response.Code != http.StatusOK || repo.step.RecoveryState != "identity_mismatch" || repo.operation.Status != OperationAmbiguous || len(repo.recovery) != 0 {
		t.Fatalf("cross-deployment owner operation was not refused: status=%d step=%+v operation=%+v receipts=%+v body=%s", response.Code, repo.step, repo.operation, repo.recovery, response.Body.String())
	}
}

func TestHumanCloudRecoveryMissingOperationRemainsAwaitingHuman(t *testing.T) {
	repo, operationID, _ := validCloudRecoveryReconcileFixture(t)
	reader := &cloudRecoveryReadbackFake{}
	orch := &cloudRecoveryReconcileOrchestrator{mockOrch: &mockOrch{}, cloudRecoveryReadbackFake: reader}
	handler := NewHandler(repo, nil, nil, orch, nil).WithReadAuthorization(func(context.Context) error { return nil })
	response := reconcileCloudRecoveryRequest(handler, operationID)
	if response.Code != http.StatusOK || repo.step.RecoveryState != "awaiting_human_recovery" || reader.findCalls != 1 || len(repo.recovery) != 0 {
		t.Fatalf("missing owner operation did not remain visible and safe: status=%d step=%+v calls=%d body=%s", response.Code, repo.step, reader.findCalls, response.Body.String())
	}
}

func TestHumanCloudRecoveryReadbackRequiresAuthorization(t *testing.T) {
	repo, operationID, _ := validCloudRecoveryReconcileFixture(t)
	reader := &cloudRecoveryReadbackFake{}
	orch := &cloudRecoveryReconcileOrchestrator{mockOrch: &mockOrch{}, cloudRecoveryReadbackFake: reader}
	handler := NewHandler(repo, nil, nil, orch, nil).WithReadAuthorization(func(context.Context) error {
		return errors.New("not authorized")
	})
	response := reconcileCloudRecoveryRequest(handler, operationID)
	if response.Code != http.StatusUnauthorized || reader.findCalls != 0 || reader.getCalls != 0 || repo.step.RecoveryState != "awaiting_human_recovery" {
		t.Fatalf("unauthorized recovery readback reached S2C or changed standing: status=%d finds=%d gets=%d state=%s", response.Code, reader.findCalls, reader.getCalls, repo.step.RecoveryState)
	}
}

func TestHumanCloudRecoveryReadbackBlocksOperationReleaseProfileMismatch(t *testing.T) {
	repo, operationID, owner := validCloudRecoveryReconcileFixture(t)
	repo.operation.ProfileID = "web-console/production"
	reader := &cloudRecoveryReadbackFake{findResult: owner}
	orch := &cloudRecoveryReconcileOrchestrator{mockOrch: &mockOrch{}, cloudRecoveryReadbackFake: reader}
	handler := NewHandler(repo, nil, nil, orch, nil).WithReadAuthorization(func(context.Context) error { return nil })
	response := reconcileCloudRecoveryRequest(handler, operationID)
	if response.Code != http.StatusConflict || reader.findCalls != 0 || repo.step.RecoveryState != "awaiting_human_recovery" || repo.operation.Status != OperationFailed {
		t.Fatalf("profile mismatch was not blocked before owner readback: status=%d finds=%d step=%+v operation=%+v body=%s", response.Code, reader.findCalls, repo.step, repo.operation, response.Body.String())
	}
}
