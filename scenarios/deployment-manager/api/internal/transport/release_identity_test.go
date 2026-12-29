package transport

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"deployment-manager/internal/authz"
	"deployment-manager/releases"

	"connectrpc.com/connect"
	apiidentity "github.com/vrooli/api-core/identity"
	releasesv1 "github.com/vrooli/vrooli/packages/proto/gen/go/deployment-manager/v1/releases"
	pipelinev1 "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-to-desktop/v1/pipeline"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
)

type releaseIdentityFake struct {
	candidate      *releases.CandidateRecord
	destination    *releases.DestinationRevisionRecord
	review         *releases.ReviewRecord
	intent         *releases.CandidateIntentRecord
	boundCandidate string
	updates        []releases.ClientUpdateReceipt
}

func (f *releaseIdentityFake) RecordClientUpdateReceipt(_ context.Context, _ string, receipt releases.ClientUpdateReceipt) error {
	f.updates = append(f.updates, receipt)
	return nil
}

func (f *releaseIdentityFake) ListClientUpdateReceipts(context.Context, string) ([]releases.ClientUpdateReceipt, error) {
	return f.updates, nil
}

func (f *releaseIdentityFake) RegisterCandidate(_ context.Context, candidate releases.Candidate) (*releases.CandidateRecord, error) {
	if f.candidate != nil {
		return f.candidate, nil
	}
	id, err := candidate.Identity()
	if err != nil {
		return nil, err
	}
	manifest, err := candidate.ArtifactManifestDigest()
	if err != nil {
		return nil, err
	}
	f.candidate = &releases.CandidateRecord{ID: id, Candidate: candidate, ArtifactManifestDigest: manifest, CreatedAt: time.Now().UTC()}
	return f.candidate, nil
}

type candidateMaterializerFake struct {
	response      *pipelinev1.MaterializeCandidateArtifactResponse
	intentID      string
	intent        *pipelinev1.CandidateIntent
	bound         *pipelinev1.MaterializeCandidateArtifactRequest
	ignoreBinding bool
}

func (f *candidateMaterializerFake) MaterializeCandidateArtifact(_ context.Context, req *pipelinev1.MaterializeCandidateArtifactRequest) (*pipelinev1.MaterializeCandidateArtifactResponse, error) {
	if req.Qualification != nil && !f.ignoreBinding {
		f.bound = req
		result := proto.Clone(f.response).(*pipelinev1.MaterializeCandidateArtifactResponse)
		result.Qualification = req.Qualification
		return result, nil
	}
	f.intentID, f.intent = req.CandidateIntentId, req.Intent
	f.response.CandidateIntentId = req.CandidateIntentId
	return f.response, nil
}
func (f *releaseIdentityFake) GetCandidate(context.Context, string) (*releases.CandidateRecord, error) {
	if f.candidate == nil {
		return nil, errors.New("candidate not found")
	}
	return f.candidate, nil
}
func (f *releaseIdentityFake) RegisterCandidateIntent(_ context.Context, intent releases.CandidateIntent) (*releases.CandidateIntentRecord, error) {
	id, err := intent.ID()
	if err != nil {
		return nil, err
	}
	f.intent = &releases.CandidateIntentRecord{ID: id, CandidateIntent: intent, CreatedAt: time.Now().UTC()}
	return f.intent, nil
}
func (f *releaseIdentityFake) GetCandidateIntent(_ context.Context, id string) (*releases.CandidateIntentRecord, error) {
	if f.intent == nil || f.intent.ID != id {
		return nil, errors.New("candidate intent not found")
	}
	return f.intent, nil
}
func (f *releaseIdentityFake) BindCandidateIntent(_ context.Context, intentID, candidateID string) error {
	if f.intent == nil || f.intent.ID != intentID {
		return errors.New("candidate intent not found")
	}
	if f.boundCandidate != "" && f.boundCandidate != candidateID {
		return errors.New("candidate intent already finalized")
	}
	f.boundCandidate = candidateID
	return nil
}
func (f *releaseIdentityFake) CandidateIntentCandidate(_ context.Context, intentID string) (string, error) {
	if f.intent == nil || f.intent.ID != intentID || f.boundCandidate == "" {
		return "", sql.ErrNoRows
	}
	return f.boundCandidate, nil
}

func (f *releaseIdentityFake) CandidateIntentForCandidate(_ context.Context, candidateID string) (string, error) {
	if f.intent == nil || f.boundCandidate != candidateID {
		return "", fmt.Errorf("candidate intent binding not found")
	}
	return f.intent.ID, nil
}
func (f *releaseIdentityFake) RegisterDestinationRevision(context.Context, releases.DestinationRevision) (*releases.DestinationRevisionRecord, error) {
	return f.destination, nil
}
func (f *releaseIdentityFake) GetDestinationRevision(context.Context, string) (*releases.DestinationRevisionRecord, error) {
	if f.destination == nil {
		return nil, errors.New("destination not found")
	}
	return f.destination, nil
}
func (f *releaseIdentityFake) RegisterReview(context.Context, string, releases.ReviewBinding, string, *time.Time) (*releases.ReviewRecord, error) {
	return f.review, nil
}
func (f *releaseIdentityFake) GetReview(context.Context, string) (*releases.ReviewRecord, error) {
	if f.review == nil {
		return nil, errors.New("review not found")
	}
	return f.review, nil
}

func TestTypedReleaseViewIncludesDurableIdentityObjects(t *testing.T) {
	candidate := releases.Candidate{
		SourceRevision: "commit-1", ProfileRevision: "profile-1", BuildInputs: map[string]string{"builder": "v1"},
		DependencyLockDigest: "lock-1", PolicyDigest: "policy-1",
		Artifacts: []releases.CandidateArtifact{{
			Target:       releases.TargetIdentity{ID: "linux-x64", Platform: "linux", OS: "linux", Architecture: "amd64", Format: "AppImage"},
			ImmutableRef: "object://candidate/linux", Digest: "sha256:artifact", SizeBytes: 1,
			SignatureDigest: "sha256:signature", SignerRef: "authority://desktop",
		}},
	}
	candidateID, err := candidate.Identity()
	if err != nil {
		t.Fatal(err)
	}
	destination := releases.DestinationRevision{Kind: "object-store", DestinationID: "staging", ConfigurationDigest: "destination-1", Channel: "stable"}
	destinationID, err := destination.Identity()
	if err != nil {
		t.Fatal(err)
	}
	identity := &releaseIdentityFake{
		candidate:   &releases.CandidateRecord{ID: candidateID, Candidate: candidate},
		destination: &releases.DestinationRevisionRecord{ID: destinationID, Revision: destination},
		review:      &releases.ReviewRecord{ID: "review-1", Binding: releases.ReviewBinding{CandidateID: candidateID, DestinationRevisionID: destinationID, Targets: []string{"linux-x64"}, Channel: "stable", EvidenceSetDigest: "evidence", PolicyDigest: "policy", AuthorizationEpoch: 1}},
	}
	h := (&Handler{releaseList: func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"releases":[{"id":"r1","profile_id":"p1","git_commit_hash":"commit-1","candidate_id":"` + candidateID + `","destination_revision_id":"` + destinationID + `","readiness_review_key":"review-1","release_version":"1.0.0","channel":"stable","status":"pending"}]}`))
	}}).WithReleaseIdentityRepository(identity).WithReadAuthorization(func(context.Context) error { return nil })
	response, err := (releasesService{h}).List(context.Background(), connect.NewRequest(&releasesv1.ListReleasesRequest{ProfileId: "p1", Limit: 10}))
	if err != nil {
		t.Fatal(err)
	}
	view := response.Msg.Releases[0]
	if view.GetCandidate() == nil || view.GetDestinationRevision() == nil || view.GetReviewBinding() == nil {
		t.Fatalf("typed release omitted durable identity objects: %s", view)
	}
}

func TestTypedReleaseServiceRecordsOwnerClientUpdateReceipt(t *testing.T) {
	identity := &releaseIdentityFake{}
	h := (&Handler{}).WithReleaseIdentityRepository(identity).WithClientUpdateReceiptAuthorization(func(context.Context) error { return nil })
	observedAt := time.Now().UTC().Truncate(time.Second)
	response, err := (releasesService{h}).RecordClientUpdateReceipt(context.Background(), connect.NewRequest(&releasesv1.RecordClientUpdateReceiptRequest{
		ReleaseId: "release-1",
		Receipt: &releasesv1.ClientUpdateReceipt{
			CandidateId: "candidate-1", PredecessorRef: "desktop-1.0", SuccessorDigest: "sha256:successor",
			TargetId: "linux-x64", VerifiedVersion: "2.0.0", Outcome: releasesv1.ReceiptOutcome_RECEIPT_OUTCOME_VERIFIED,
			Producer: "scenario-to-desktop", ExternalReceipt: "update-1", ObservedAt: timestamppb.New(observedAt),
		},
	}))
	if err != nil {
		t.Fatal(err)
	}
	if !response.Msg.GetAccepted() || response.Msg.GetReleaseId() != "release-1" {
		t.Fatalf("unexpected response: %v", response.Msg)
	}
	if len(identity.updates) != 1 || !identity.updates[0].TrustedUpdate() {
		t.Fatalf("receipt was not routed to the repository: %#v", identity.updates)
	}
}

func TestTypedReleaseOwnerMutationsFailClosedWithoutAuthorizationBoundary(t *testing.T) {
	candidate := releases.Candidate{
		SourceRevision: "commit-1", ProfileRevision: "profile-1", DependencyLockDigest: "lock-1", PolicyDigest: "policy-1",
		Artifacts: []releases.CandidateArtifact{{
			Target:       releases.TargetIdentity{ID: "linux-x64", Platform: "linux", OS: "linux", Architecture: "amd64", Format: "AppImage"},
			ImmutableRef: "object://candidate/linux", Digest: "sha256:artifact", SizeBytes: 1,
			SignatureDigest: "sha256:signature", SignerRef: "authority://desktop",
		}},
	}
	candidateProto, err := candidate.Proto()
	if err != nil {
		t.Fatal(err)
	}
	identity := &releaseIdentityFake{candidate: &releases.CandidateRecord{ID: "candidate-1", Candidate: candidate}}
	h := (&Handler{}).WithReleaseIdentityRepository(identity)

	_, err = (releasesService{h}).RegisterCandidate(context.Background(), connect.NewRequest(&releasesv1.RegisterCandidateRequest{Candidate: candidateProto}))
	if connect.CodeOf(err) != connect.CodeUnauthenticated {
		t.Fatalf("candidate registration error code = %s, want unauthenticated: %v", connect.CodeOf(err), err)
	}

	_, err = (releasesService{h}).RecordClientUpdateReceipt(context.Background(), connect.NewRequest(&releasesv1.RecordClientUpdateReceiptRequest{
		ReleaseId: "release-1",
		Receipt: &releasesv1.ClientUpdateReceipt{
			CandidateId: "candidate-1", PredecessorRef: "desktop-1.0", SuccessorDigest: "sha256:successor",
			TargetId: "linux-x64", VerifiedVersion: "2.0.0", Outcome: releasesv1.ReceiptOutcome_RECEIPT_OUTCOME_VERIFIED,
			Producer: "scenario-to-desktop", ExternalReceipt: "update-1", ObservedAt: timestamppb.New(time.Now().UTC()),
		},
	}))
	if connect.CodeOf(err) != connect.CodeUnauthenticated {
		t.Fatalf("client receipt error code = %s, want unauthenticated: %v", connect.CodeOf(err), err)
	}
}

func TestTypedReleaseServiceRegistersCanonicalReleaseIdentities(t *testing.T) {
	candidate := releases.Candidate{
		SourceRevision: "commit-1", ProfileRevision: "profile-1", BuildInputs: map[string]string{"builder": "v1"},
		DependencyLockDigest: "lock-1", PolicyDigest: "policy-1",
		Artifacts: []releases.CandidateArtifact{{
			Target:       releases.TargetIdentity{ID: "linux-x64", Platform: "linux", OS: "linux", Architecture: "amd64", Format: "AppImage"},
			ImmutableRef: "object://candidate/linux", Digest: "sha256:artifact", SizeBytes: 1,
			SignatureDigest: "sha256:signature", SignerRef: "authority://desktop",
		}},
	}
	candidateID, err := candidate.Identity()
	if err != nil {
		t.Fatal(err)
	}
	destination := releases.DestinationRevision{Kind: "object-store", DestinationID: "staging", ConfigurationDigest: "destination-1", Channel: "stable"}
	destinationID, err := destination.Identity()
	if err != nil {
		t.Fatal(err)
	}
	identity := &releaseIdentityFake{
		candidate:   &releases.CandidateRecord{ID: candidateID, Candidate: candidate},
		destination: &releases.DestinationRevisionRecord{ID: destinationID, Revision: destination},
	}
	authorized := false
	h := (&Handler{}).WithReleaseIdentityRepository(identity).WithReleasePreparationAuthorization(func(context.Context) error {
		authorized = true
		return nil
	})
	candidateProto, err := candidate.Proto()
	if err != nil {
		t.Fatal(err)
	}
	candidateProto.CandidateId = ""
	candidateResponse, err := (releasesService{h}).RegisterCandidate(context.Background(), connect.NewRequest(&releasesv1.RegisterCandidateRequest{Candidate: candidateProto}))
	if err != nil {
		t.Fatal(err)
	}
	if !authorized || candidateResponse.Msg.GetCandidate().GetCandidateId() != candidateID {
		t.Fatalf("candidate registration did not canonicalize and return the server identity: %v", candidateResponse.Msg)
	}

	destinationProto, err := destination.Proto()
	if err != nil {
		t.Fatal(err)
	}
	destinationProto.DestinationRevisionId = ""
	destinationResponse, err := (releasesService{h}).RegisterDestinationRevision(context.Background(), connect.NewRequest(&releasesv1.RegisterDestinationRevisionRequest{Revision: destinationProto}))
	if err != nil {
		t.Fatal(err)
	}
	if destinationResponse.Msg.GetDestination().GetDestinationRevisionId() != destinationID {
		t.Fatalf("destination registration did not canonicalize and return the server identity: %v", destinationResponse.Msg)
	}
}

func TestTypedReleaseServiceCreatesAndGetsPreBuildCandidateIntent(t *testing.T) {
	intent := releases.CandidateIntent{Scenario: "landing-page-business-suite", ProfileID: "desktop-prod", CandidateCommit: "commit-1", ProfileRevision: "profile-rev-1", ExpectedLinuxSignerRef: "gpg:lpbs-key", PolicyDigest: "sha256:policy", Targets: []releases.TargetIdentity{{ID: "linux-x64", Platform: "linux", OS: "linux", Architecture: "x64", Format: "appimage"}}, Channel: "stable", PolicyVersion: 3, DestinationRevisionID: "destination-1", AuthorizationEpoch: 7, SourceReleaseDigest: strings.Repeat("a", 64)}
	identity := &releaseIdentityFake{}
	target := &pipelinev1.CandidateTargetIdentity{Id: "linux-x64", Platform: "linux", Os: "linux", Architecture: "x64", Format: "appimage"}
	materializer := &candidateMaterializerFake{response: &pipelinev1.MaterializeCandidateArtifactResponse{
		Intent:              &pipelinev1.CandidateIntent{Scenario: intent.Scenario, ProfileId: intent.ProfileID, CandidateCommit: intent.CandidateCommit, Targets: []*pipelinev1.CandidateTargetIdentity{target}, Channel: intent.Channel, PolicyVersion: intent.PolicyVersion, DestinationRevisionId: intent.DestinationRevisionID, AuthorizationEpoch: intent.AuthorizationEpoch, SourceReleaseDigest: intent.SourceReleaseDigest, ProfileRevision: intent.ProfileRevision, ExpectedLinuxSignerRef: intent.ExpectedLinuxSignerRef, PolicyDigest: intent.PolicyDigest},
		Source:              &pipelinev1.CandidateSourceProvenance{ReleaseDigest: intent.SourceReleaseDigest, SourceCommit: intent.CandidateCommit, SourceSnapshot: "pinned-git-commit", SourceContentManifestSha256: strings.Repeat("b", 64), BundleSha256: strings.Repeat("c", 64)},
		SourceBuildIdentity: &pipelinev1.CandidateBuildIdentity{DependencyLockDigest: "sha256:" + strings.Repeat("f", 64), BuildInputs: map[string]string{"builder": "source-verified", "desktop.license": "TEST", "desktop.notice_sha256": "sha256:" + strings.Repeat("c", 64), "source.scenario": intent.Scenario, "source.commit": intent.CandidateCommit, "source.release_digest": intent.SourceReleaseDigest, "source.bundle_sha256": strings.Repeat("c", 64), "linux_signer_ref": intent.ExpectedLinuxSignerRef}},
		Artifacts:           []*pipelinev1.CandidateArtifactRef{{TargetIdentity: target, ObjectId: "obj-1", Sha256: "sha256:" + strings.Repeat("d", 64), Size: 1234, SignatureDigest: "sha512:" + strings.Repeat("e", 128), SignerRef: "gpg:lpbs-key"}},
	}}
	service := apiidentity.Principal{Kind: apiidentity.ActorService, Subject: "service:deployment-manager:preparation", Verified: true, Audience: "scenario-authenticator:deployment-manager", Scopes: []string{authz.ReleasePreparationCapability}}
	ctx := apiidentity.WithPrincipal(context.Background(), service)
	h := (&Handler{}).WithReleaseIdentityRepository(identity).WithCandidateArtifactMaterializer(materializer).WithCandidateIntentAuthorization(authz.RequireProductionReleasePreparation).WithCandidateIntentValidator(func(context.Context, releases.CandidateIntent) error { return nil }).WithReleasePreparationAuthorization(authz.RequireProductionReleasePreparation)
	wire, err := intent.Proto()
	if err != nil {
		t.Fatal(err)
	}
	request := connect.NewRequest(&releasesv1.CreateCandidateIntentRequest{Intent: wire})
	if _, err := (releasesService{h}).ReserveCandidateIntent(context.Background(), request); err == nil || identity.intent != nil {
		t.Fatalf("anonymous reservation succeeded: %v", err)
	}
	saved, err := (releasesService{h}).ReserveCandidateIntent(ctx, request)
	if err != nil || saved.Msg.GetCandidateIntent().GetCandidateIntentId() == "" || saved.Msg.GetCandidate() != nil || materializer.intentID != "" {
		t.Fatalf("reservation must persist without signing: %v %v", saved, err)
	}
	created, err := (releasesService{h}).CreateCandidateIntent(ctx, connect.NewRequest(&releasesv1.CreateCandidateIntentRequest{Intent: wire}))
	if err != nil {
		t.Fatal(err)
	}
	record := created.Msg.GetCandidateIntent()
	if record.GetCandidateIntentId() == "" || record.GetIntent().GetSourceReleaseDigest() != strings.Repeat("a", 64) || record.GetIntent().GetCandidateCommit() != "commit-1" {
		t.Fatalf("candidate intent allocation = %v", record)
	}
	if created.Msg.GetCandidate().GetCandidate() == nil || created.Msg.GetCandidate().GetCandidate().GetArtifacts()[0].GetSignerRef() != "gpg:lpbs-key" || materializer.intentID != record.GetCandidateIntentId() {
		t.Fatalf("candidate was not finalized from exact S2D response: candidate=%v intent_id=%q", created.Msg.GetCandidate(), materializer.intentID)
	}
	if materializer.bound.GetRetainedObjectId() != "obj-1" || materializer.bound.GetQualification().GetCandidateId() != created.Msg.GetCandidate().GetCandidateId() || materializer.bound.GetQualification().GetArtifactManifestDigest() != created.Msg.GetCandidate().GetArtifactManifestDigest() {
		t.Fatalf("final qualification was not retained: %v", materializer.bound)
	}
	finalCandidate := created.Msg.GetCandidate().GetCandidate()
	if finalCandidate.GetDependencyLockDigest() != "sha256:"+strings.Repeat("f", 64) || finalCandidate.GetBuildInputs()["builder"] != "source-verified" {
		t.Fatalf("final candidate did not use source-derived S2D build identity: %v", finalCandidate)
	}
	if record.GetIntent().ProtoReflect().Descriptor().Fields().ByName("artifact_manifest_digest") != nil {
		t.Fatal("pre-build candidate intent contains finalized artifact manifest identity")
	}
	if identity.intent == nil {
		t.Fatal("candidate intent was not durably allocated before materialization")
	}
	badSource := proto.Clone(materializer.response).(*pipelinev1.MaterializeCandidateArtifactResponse)
	badSource.Source.ReleaseDigest = strings.Repeat("f", 64)
	if _, err := finalizeCandidateIntent(identity.intent, badSource); err == nil {
		t.Fatal("accepted source provenance for a different S2C release")
	}
	badSigner := proto.Clone(materializer.response).(*pipelinev1.MaterializeCandidateArtifactResponse)
	badSigner.Artifacts[0].SignerRef = "gpg:other-key"
	if _, err := finalizeCandidateIntent(identity.intent, badSigner); err == nil {
		t.Fatal("accepted signer identity that differs from the pre-build intent")
	}
	badBuildIdentity := proto.Clone(materializer.response).(*pipelinev1.MaterializeCandidateArtifactResponse)
	badBuildIdentity.SourceBuildIdentity.DependencyLockDigest = ""
	if _, err := finalizeCandidateIntent(identity.intent, badBuildIdentity); err == nil {
		t.Fatal("accepted S2D materialization without source-derived lock identity")
	}
	got, err := (releasesService{h}).GetCandidateIntent(ctx, connect.NewRequest(&releasesv1.GetCandidateIntentRequest{CandidateIntentId: record.GetCandidateIntentId()}))
	if err != nil || got.Msg.GetCandidateIntent().GetCandidateIntentId() != saved.Msg.GetCandidateIntent().GetCandidateIntentId() || !proto.Equal(got.Msg.GetCandidate(), created.Msg.GetCandidate()) {
		t.Fatalf("candidate intent read = %v, %v", got, err)
	}
	identity.candidate.ID = "different-candidate"
	if _, err := (releasesService{h}).GetCandidateIntent(ctx, connect.NewRequest(&releasesv1.GetCandidateIntentRequest{CandidateIntentId: record.GetCandidateIntentId()})); connect.CodeOf(err) != connect.CodeFailedPrecondition {
		t.Fatalf("resumed an unrelated candidate: %v", err)
	}
	unauthorized := (&Handler{}).WithReleaseIdentityRepository(identity)
	_, err = (releasesService{unauthorized}).CreateCandidateIntent(context.Background(), connect.NewRequest(&releasesv1.CreateCandidateIntentRequest{Intent: wire}))
	if connect.CodeOf(err) != connect.CodeUnauthenticated {
		t.Fatalf("unauthorized create code=%s err=%v", connect.CodeOf(err), err)
	}
}

// The handlers wired by server/composition.go return a release directly.
// Reading a saved result must not duplicate receipts the handler populated.
func TestTypedReleaseReadsDirectHandlerResultOnce(t *testing.T) {
	ctx := context.Background()
	authorize := func(context.Context) error { return nil }
	direct := func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"id":"r1","profile_id":"p1","operation_id":"o1","git_commit_hash":"abc","release_version":"1.2.3","channel":"stable","status":"verify_failed","client_update_receipts":[{"external_receipt":"receipt-1"}],"verification_evidence":[{"platform":"linux","expected_version":"1.2.3","observed_version":"1.2.2"}]}`))
	}
	h := (&Handler{releaseGet: direct, releaseVerify: direct}).WithReadAuthorization(authorize).WithAuthorization(authorize).WithReleaseIdentityRepository(&releaseIdentityFake{updates: []releases.ClientUpdateReceipt{{ExternalReceipt: "receipt-1"}}})
	service := releasesService{h}
	read, err := service.Get(ctx, connect.NewRequest(&releasesv1.GetReleaseRequest{ReleaseId: "r1"}))
	if err != nil {
		t.Fatal(err)
	}
	verify, err := service.Reverify(ctx, connect.NewRequest(&releasesv1.ReverifyReleaseRequest{ReleaseId: "r1", Deep: true}))
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range []*releasesv1.ReleaseView{read.Msg.Release, verify.Msg.Release} {
		if row.GetOperationId() != "o1" || len(row.ClientUpdateReceipts) != 1 || len(row.VerificationEvidence) != 1 || row.VerificationEvidence[0].ObservedVersion != "1.2.2" {
			t.Fatalf("unexpected release view: %+v", row)
		}
	}
}
