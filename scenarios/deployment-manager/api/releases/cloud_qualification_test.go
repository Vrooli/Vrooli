package releases

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"
	"testing"

	"connectrpc.com/connect"
	internalreleases "deployment-manager/internal/releases"
	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
	scenariovalidationv1 "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-validation/v1"
	validationv1 "github.com/vrooli/vrooli/packages/proto/gen/go/test-genie/v1/validation"
	"google.golang.org/protobuf/types/known/timestamppb"
	_ "modernc.org/sqlite"
)

type cloudQualificationStub struct {
	receipt *validationv1.ValidationReceipt
}

func (s cloudQualificationStub) GetValidation(context.Context, *connect.Request[validationv1.GetValidationRequest]) (*connect.Response[validationv1.GetValidationResponse], error) {
	return connect.NewResponse(&validationv1.GetValidationResponse{Receipt: s.receipt}), nil
}

func stagingQualification(t *testing.T) (*SQLRepository, StartRequest, *validationv1.ValidationReceipt, string, string) {
	t.Helper()
	ctx := context.Background()
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(internalreleases.Schema()); err != nil {
		t.Fatal(err)
	}
	repo := NewSQLRepository(db)
	revision, manifest, err := CloudStagingDestination("rev", "nbg1")
	if err != nil {
		t.Fatal(err)
	}
	destination, err := repo.RegisterDestinationRevision(ctx, revision)
	if err != nil {
		t.Fatal(err)
	}
	sha := strings.Repeat("b", 64)
	intent, err := repo.RegisterCandidateIntent(ctx, CandidateIntent{Scenario: "web-console", ProfileID: CloudA2ProfileID, CandidateCommit: strings.Repeat("e", 40), ProfileRevision: "rev", ExpectedLinuxSignerRef: "gpg:" + strings.Repeat("1", 40), PolicyDigest: "sha256:policy", PolicyVersion: 4, Targets: []TargetIdentity{{ID: "linux-x64", Platform: "linux", OS: "linux", Architecture: "x64", Format: "tar.gz"}}, Channel: "staging", DestinationRevisionID: destination.ID, AuthorizationEpoch: 1, SourceReleaseDigest: strings.Repeat("a", 64)})
	if err != nil {
		t.Fatal(err)
	}
	candidate, err := repo.RegisterCandidate(ctx, Candidate{SourceRevision: intent.CandidateCommit, ProfileRevision: intent.ProfileRevision, BuildInputs: map[string]string{"cloud_bundle_sha256": sha}, DependencyLockDigest: "sha256:lock", PolicyDigest: intent.PolicyDigest, Artifacts: []CandidateArtifact{{Target: intent.Targets[0], ImmutableRef: "s2d-custody:object", Digest: "sha256:" + sha, SizeBytes: 5, SignatureDigest: "sha512:" + strings.Repeat("1", 128), SignerRef: intent.ExpectedLinuxSignerRef}}})
	if err != nil {
		t.Fatal(err)
	}
	if err := repo.BindCandidateIntent(ctx, intent.ID, candidate.ID); err != nil {
		t.Fatal(err)
	}
	expected := CandidateQualificationRequest(candidate, intent)
	if expected.Provider != "web-console" || expected.Producer != "cloud-journey-qualification" {
		t.Fatal("incorrect owner")
	}
	now := timestamppb.Now()
	receipt := &validationv1.ValidationReceipt{ReceiptId: "id", TerminalAt: now, Children: []*validationv1.ChildOperation{{Owner: "test-genie", ChildId: "scenario:" + expected.Provider + ":evidence:" + expected.Producer, OperationId: "run", State: validationv1.ChildOperationState_CHILD_OPERATION_STATE_SUCCEEDED}}, State: validationv1.ReceiptState_RECEIPT_STATE_SUCCEEDED,
		AdmittedIdentity: &validationv1.SourceIdentity{Commit: intent.CandidateCommit, Identity: "admitted"}, ObservedIdentity: &validationv1.SourceIdentity{Commit: intent.CandidateCommit, Identity: "admitted"},
		ReleaseQualification: expected.ReleaseQualification, S2DCandidateArtifact: expected.S2DCandidateArtifact,
		ProducedEvidenceSet: &scenariovalidationv1.RetainedEvidenceSet{ProducerReceiptId: "id", Producer: expected.Producer, Target: expected.Provider, RunId: "run", CandidateIdentity: "admitted", CatalogDigest: "ac:sha256:" + strings.Repeat("2", 64), Artifacts: []*commonv1.EvidenceRef{{ArtifactId: "proof", Producer: expected.Provider, Kind: "json", SizeBytes: 12, Checksum: strings.Repeat("3", 64), CreatedAt: now}}}}

	start := StartRequest{CloudAcquireCompute: true, CloudAcquireRegion: "nbg1", CloudRunPreflight: true, CloudBundleSHA256: sha, CloudManifest: json.RawMessage(manifest), CloudQualificationReceiptID: "id", GitCommitHash: intent.CandidateCommit, IdempotencyKey: "cloud-provision:" + CloudA2ProfileID, CandidateID: candidate.ID, ArtifactDigest: candidate.ArtifactManifestDigest, Channel: "staging", DestinationRevisionID: destination.ID, AuthorizationEpoch: 1}
	return repo, start, receipt, intent.SourceReleaseDigest, intent.CandidateCommit
}

func TestStagingQualificationBeforeOrderingServer(t *testing.T) {
	ctx := context.Background()
	repo, start, receipt, digest, commit := stagingQualification(t)
	handler := (&Handler{identity: repo}).WithCloudQualification(cloudQualificationStub{receipt})
	for _, alter := range []func(*StartRequest){func(s *StartRequest) { s.CloudAcquireRegion = "fsn1" }, func(s *StartRequest) { s.CloudManifest = json.RawMessage(`{}`) }, func(s *StartRequest) { s.CloudBundleSHA256 = strings.Repeat("c", 64) }, func(s *StartRequest) { s.IdempotencyKey = "another-order" }} {
		tampered := start
		alter(&tampered)
		if handler.bindCloudStaging(ctx, &tampered) == nil {
			t.Fatal("accepted mismatched staging review")
		}
	}
	original := start
	if err := handler.bindCloudStaging(ctx, &start); err != nil || start.CloudCandidateReleaseDigest != digest || start.CloudCandidateSourceRevision != commit {
		t.Fatalf("staging binding %v", err)
	}
	_, deploy := handler.prepareRelease(CloudA2ProfileID, start, nil, "operator")
	stored, err := snapshotForDeployRequest(deploy)
	if err != nil || !sameCloudOperationRequest(stored, original) {
		t.Fatalf("the same staging order lost its server-bound intent: %v", err)
	}
	if sameCloudOperationRequest(stored, start) {
		t.Fatal("a caller supplied source override was accepted on retry")
	}
	if err := handler.verifyCloudQualification(ctx, CloudA2ProfileID, start); err != nil {
		t.Fatal(err)
	}
	for _, tamper := range []func(){func() { receipt.State = validationv1.ReceiptState_RECEIPT_STATE_RUNNING }, func() {
		receipt.State = validationv1.ReceiptState_RECEIPT_STATE_SUCCEEDED
		receipt.ProducedEvidenceSet.Target = "other"
	}, func() {
		receipt.ProducedEvidenceSet.Target = "web-console"
		receipt.S2DCandidateArtifact.SourceReleaseDigest = strings.Repeat("c", 64)
	}} {
		tamper()
		if handler.verifyCloudQualification(ctx, CloudA2ProfileID, start) == nil {
			t.Fatal("accepted changed qualification")
		}
	}
}
