package readinesshandler

import (
	"context"
	"testing"
	"time"

	internalreadiness "deployment-manager/internal/readiness"
	"deployment-manager/internal/testutil"
	domain "deployment-manager/readiness"

	"connectrpc.com/connect"
	readinessv1 "github.com/vrooli/vrooli/packages/proto/gen/go/deployment-manager/v1/readiness"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func TestLPBSQualificationBindingIsAcceptedAndStoredAgainstExactCandidate(t *testing.T) {
	db := testutil.OpenSQLite(t)
	if _, err := db.Exec(internalreadiness.Schema()); err != nil {
		t.Fatal(err)
	}
	repo := internalreadiness.NewSQLRepository(db, "sqlite")
	handler := NewConnectHandler(nil, repo, nil).WithEvidenceAuthorization(func(context.Context) error { return nil })
	request := &readinessv1.ReportEvidenceRequest{
		Scenario: "landing-page-business-suite", ProfileId: "profile-1", CandidateCommit: "commit-1",
		ArtifactDigest: "sha256:lpbs", Targets: []string{"linux-x64"}, Channel: "stable", PolicyVersion: int32(domain.ChecklistVersion),
		CriterionId: "lpbs-journey-qualification", ProducerBinding: "test-genie.lpbs.journey-qualification",
		ProducerVersion: "test-genie", Status: "passed", ObservedAt: timestamppb.New(time.Now().UTC()),
		EvidenceReference: "test-genie:validation-receipt:receipt-1:run:run-1", CandidateId: "candidate-1",
		DestinationRevisionId: "destination-1", AuthorizationEpoch: 8,
	}
	response, err := handler.ReportEvidence(context.Background(), connect.NewRequest(request))
	if err != nil || !response.Msg.GetAccepted() || response.Msg.GetProducerBinding() != request.GetProducerBinding() {
		t.Fatalf("LPBS readiness response=%+v err=%v", response, err)
	}
	identity := domain.ReviewIdentity{Scenario: request.GetScenario(), ProfileID: request.GetProfileId(), CandidateCommit: request.GetCandidateCommit(), ArtifactDigest: request.GetArtifactDigest(), Targets: request.GetTargets(), Channel: request.GetChannel(), PolicyVersion: int(request.GetPolicyVersion()), CandidateID: request.GetCandidateId(), DestinationRevisionID: request.GetDestinationRevisionId(), AuthorizationEpoch: request.GetAuthorizationEpoch()}
	item, err := repo.FindObservation(context.Background(), identity, "lpbs-journey-qualification", "test-genie.lpbs.journey-qualification")
	if err != nil || item.Status != domain.SignalPassed || item.Reference != request.GetEvidenceReference() {
		t.Fatalf("stored LPBS observation=%+v err=%v", item, err)
	}
}
