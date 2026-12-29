package transport

import (
	"context"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"deployment-manager/releases"
	releasesv1 "github.com/vrooli/vrooli/packages/proto/gen/go/deployment-manager/v1/releases"
	validationv1 "github.com/vrooli/vrooli/packages/proto/gen/go/test-genie/v1/validation"
)

type qualificationClientFake struct {
	create  []*validationv1.CreateEvidenceProductionRequest
	receipt *validationv1.ValidationReceipt
}

func (f *qualificationClientFake) CreateEvidenceProduction(_ context.Context, req *connect.Request[validationv1.CreateEvidenceProductionRequest]) (*connect.Response[validationv1.CreateEvidenceProductionResponse], error) {
	f.create = append(f.create, req.Msg)
	return connect.NewResponse(&validationv1.CreateEvidenceProductionResponse{Receipt: f.receipt}), nil
}
func (f *qualificationClientFake) GetValidation(context.Context, *connect.Request[validationv1.GetValidationRequest]) (*connect.Response[validationv1.GetValidationResponse], error) {
	return connect.NewResponse(&validationv1.GetValidationResponse{Receipt: f.receipt}), nil
}
func (f *qualificationClientFake) WaitValidation(context.Context, *connect.Request[validationv1.WaitValidationRequest]) (*connect.Response[validationv1.WaitValidationResponse], error) {
	return connect.NewResponse(&validationv1.WaitValidationResponse{Receipt: f.receipt}), nil
}

func TestStartCandidateQualificationBindsExactIntentCustodyAndStableReplayKey(t *testing.T) {
	intent := releases.CandidateIntent{Scenario: "landing-page-business-suite", ProfileID: "desktop", CandidateCommit: "commit-1", ProfileRevision: "profile-1", ExpectedLinuxSignerRef: "gpg:" + strings.Repeat("1", 40), PolicyDigest: "policy", Targets: []releases.TargetIdentity{{ID: "linux-x64", Platform: "linux", OS: "linux", Architecture: "x64", Format: "appimage"}}, Channel: "stable", PolicyVersion: 2, DestinationRevisionID: "destination-1", AuthorizationEpoch: 7, SourceReleaseDigest: strings.Repeat("a", 64)}
	intentID, err := intent.ID()
	if err != nil {
		t.Fatal(err)
	}
	candidate := releases.Candidate{SourceRevision: intent.CandidateCommit, ProfileRevision: intent.ProfileRevision, BuildInputs: map[string]string{"builder": "source-verified", "desktop.license": "TEST", "desktop.notice_sha256": "sha256:" + strings.Repeat("c", 64), "linux_signer_ref": intent.ExpectedLinuxSignerRef}, DependencyLockDigest: "sha256:source-lock", PolicyDigest: intent.PolicyDigest, Artifacts: []releases.CandidateArtifact{{Target: intent.Targets[0], ImmutableRef: "s2d-custody:object-1", Digest: "sha256:" + strings.Repeat("5", 64), SizeBytes: 1, SignatureDigest: "sha512:" + strings.Repeat("4", 128), SignerRef: intent.ExpectedLinuxSignerRef}}}
	candidateID, err := candidate.Identity()
	if err != nil {
		t.Fatal(err)
	}
	manifest, err := candidate.ArtifactManifestDigest()
	if err != nil {
		t.Fatal(err)
	}
	store := &releaseIdentityFake{candidate: &releases.CandidateRecord{ID: candidateID, Candidate: candidate, ArtifactManifestDigest: manifest, CreatedAt: time.Now()}, intent: &releases.CandidateIntentRecord{ID: intentID, CandidateIntent: intent, CreatedAt: time.Now()}, boundCandidate: candidateID}
	expected := releases.CandidateQualificationRequest(store.candidate, store.intent)
	receipt := &validationv1.ValidationReceipt{ReceiptId: "receipt-1", ReleaseQualification: expected.ReleaseQualification, S2DCandidateArtifact: expected.S2DCandidateArtifact, State: validationv1.ReceiptState_RECEIPT_STATE_RUNNING}
	tg := &qualificationClientFake{receipt: receipt}
	h := (&Handler{}).WithReleaseIdentityRepository(store).WithCandidateQualificationClient(tg)
	h.candidateIntentAuthorize = func(context.Context) error { return nil }
	h.candidateIntentValidator = func(context.Context, releases.CandidateIntent) error { return nil }
	for i := 0; i < 2; i++ {
		got, callErr := (releasesService{h}).StartCandidateQualification(context.Background(), connect.NewRequest(&releasesv1.StartCandidateQualificationRequest{CandidateId: candidateID, CandidateIntentId: intentID}))
		if callErr != nil || got.Msg.GetReceipt().GetReceiptId() != "receipt-1" {
			t.Fatalf("dispatch %d: response=%v err=%v", i, got, callErr)
		}
	}
	if len(tg.create) != 2 || tg.create[0].GetIdempotencyKey() != tg.create[1].GetIdempotencyKey() {
		t.Fatalf("replay keys differ: %#v", tg.create)
	}
	request := tg.create[0]
	if request.GetReleaseQualification().GetCandidateId() != candidateID || request.GetReleaseQualification().GetArtifactDigest() != manifest || request.GetS2DCandidateArtifact().GetObjectId() != "object-1" || request.GetS2DCandidateArtifact().GetSourceReleaseDigest() != intent.SourceReleaseDigest || request.GetS2DCandidateArtifact().GetQualification().GetArtifactManifestDigest() != manifest {
		t.Fatalf("qualification binding lost exact identity: %+v", request)
	}
	if request.GetCallerScenario() != "deployment-manager" || request.GetExpectedCandidateIdentity().GetCommit() != intent.CandidateCommit {
		t.Fatalf("caller/source binding: %+v", request)
	}
}

func TestStartCandidateQualificationRejectsCandidateFromDifferentIntent(t *testing.T) {
	intent := releases.CandidateIntent{Scenario: "landing-page-business-suite", ProfileID: "desktop", CandidateCommit: "commit-1", ProfileRevision: "profile-1", ExpectedLinuxSignerRef: "gpg:" + strings.Repeat("1", 40), PolicyDigest: "policy", Targets: []releases.TargetIdentity{{ID: "linux-x64", Platform: "linux", OS: "linux", Architecture: "x64", Format: "appimage"}}, Channel: "stable", PolicyVersion: 2, DestinationRevisionID: "destination-1", AuthorizationEpoch: 7, SourceReleaseDigest: strings.Repeat("a", 64)}
	intentID, _ := intent.ID()
	candidate := releases.Candidate{SourceRevision: "different-commit", ProfileRevision: intent.ProfileRevision, BuildInputs: map[string]string{"builder": "source-verified", "desktop.license": "TEST", "desktop.notice_sha256": "sha256:" + strings.Repeat("c", 64), "linux_signer_ref": intent.ExpectedLinuxSignerRef}, DependencyLockDigest: "sha256:source-lock", PolicyDigest: intent.PolicyDigest, Artifacts: []releases.CandidateArtifact{{Target: intent.Targets[0], ImmutableRef: "s2d-custody:object", Digest: "sha256:" + strings.Repeat("5", 64), SignatureDigest: "sha512:" + strings.Repeat("4", 128), SignerRef: intent.ExpectedLinuxSignerRef}}}
	candidateID, _ := candidate.Identity()
	tg := &qualificationClientFake{receipt: &validationv1.ValidationReceipt{ReceiptId: "unused"}}
	store := &releaseIdentityFake{candidate: &releases.CandidateRecord{ID: candidateID, Candidate: candidate}, intent: &releases.CandidateIntentRecord{ID: intentID, CandidateIntent: intent}, boundCandidate: candidateID}
	h := (&Handler{}).WithReleaseIdentityRepository(store).WithCandidateQualificationClient(tg)
	h.candidateIntentAuthorize = func(context.Context) error { return nil }
	h.candidateIntentValidator = func(context.Context, releases.CandidateIntent) error { return nil }
	if _, err := (releasesService{h}).StartCandidateQualification(context.Background(), connect.NewRequest(&releasesv1.StartCandidateQualificationRequest{CandidateId: candidateID, CandidateIntentId: intentID})); err == nil {
		t.Fatal("mismatched finalized candidate was accepted")
	}
	if len(tg.create) != 0 {
		t.Fatal("Test Genie was called for a mismatched candidate")
	}
}

func TestQualificationReadAndWaitKeepRequestedReceipt(t *testing.T) {
	tg := &qualificationClientFake{}
	svc := releasesService{(&Handler{}).WithCandidateQualificationClient(tg).WithReadAuthorization(func(context.Context) error { return nil })}
	ctx := context.Background()
	const id = "receipt-current"
	for _, tc := range []struct {
		receipt string
		want    connect.Code
	}{
		{"another-receipt", connect.CodeDataLoss}, {"", connect.CodeUnavailable}, {id, 0},
	} {
		t.Run("returned-"+tc.receipt, func(t *testing.T) {
			tg.receipt = &validationv1.ValidationReceipt{ReceiptId: tc.receipt, State: validationv1.ReceiptState_RECEIPT_STATE_RUNNING}
			read, readErr := svc.GetCandidateQualification(ctx, connect.NewRequest(&releasesv1.GetCandidateQualificationRequest{ReceiptId: id}))
			waited, waitErr := svc.WaitCandidateQualification(ctx, connect.NewRequest(&releasesv1.WaitCandidateQualificationRequest{ReceiptId: id, WaitId: "wait-1"}))
			if tc.want != 0 {
				if read != nil || waited != nil || connect.CodeOf(readErr) != tc.want || connect.CodeOf(waitErr) != tc.want {
					t.Errorf("expected %v with no receipt, got read=%v err=%v wait=%v err=%v", tc.want, read, readErr, waited, waitErr)
				}
				return
			}
			if readErr != nil || waitErr != nil || read.Msg.GetReceipt().GetReceiptId() != id || waited.Msg.GetReceipt().GetReceiptId() != id {
				t.Fatalf("correct receipt was lost: read err=%v, wait err=%v", readErr, waitErr)
			}
		})
	}
}

func TestWebConsoleQualificationUsesDesktopProducerOnlyForAppImages(t *testing.T) {
	for _, tc := range []struct{ format, channel, profile, producer string }{{"appimage", "stable", "profile-web-console-desktop", "journey-qualification"}, {"tar.gz", "staging", releases.CloudA2ProfileID, "cloud-journey-qualification"}} {
		target := releases.TargetIdentity{ID: "linux-x64", OS: "linux", Architecture: "x64", Platform: "linux", Format: tc.format}
		intent := &releases.CandidateIntentRecord{ID: "intent", CandidateIntent: releases.CandidateIntent{Scenario: "web-console", ProfileID: tc.profile, Channel: tc.channel, Targets: []releases.TargetIdentity{target}}}
		record := &releases.CandidateRecord{ID: "candidate", Candidate: releases.Candidate{Artifacts: []releases.CandidateArtifact{{Target: target, ImmutableRef: "s2d-custody:retained"}}}}
		req := releases.CandidateQualificationRequest(record, intent)
		if req.GetProvider() != "web-console" || req.GetProducer() != tc.producer || req.GetS2DCandidateArtifact().GetObjectId() != "retained" {
			t.Fatal(req)
		}
	}
}
