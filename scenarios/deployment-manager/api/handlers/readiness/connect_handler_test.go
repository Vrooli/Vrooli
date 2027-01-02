package readinesshandler

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"deployment-manager/internal/authz"
	internalreadiness "deployment-manager/internal/readiness"
	"deployment-manager/internal/testutil"
	domain "deployment-manager/readiness"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/identity"
	readinessv1 "github.com/vrooli/vrooli/packages/proto/gen/go/deployment-manager/v1/readiness"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func TestReportEvidenceEnforcesPolicyBindingAndExactIdentity(t *testing.T) {
	db := testutil.OpenSQLite(t)
	if _, err := db.Exec(internalreadiness.Schema()); err != nil {
		t.Fatal(err)
	}
	repo := internalreadiness.NewSQLRepository(db, "sqlite")
	handler := NewConnectHandler(nil, repo, nil).WithEvidenceAuthorization(func(context.Context) error { return nil })
	request := &readinessv1.ReportEvidenceRequest{Scenario: "demo", ProfileId: "p1", CandidateCommit: "abc", ArtifactDigest: "sha256:candidate", Targets: []string{"linux"}, Channel: "stable", PolicyVersion: 2, CriterionId: "suite-state-known", ProducerBinding: "wrong.binding", Status: "passed", ObservedAt: timestamppb.New(time.Now().UTC()), EvidenceReference: "run:123"}
	if _, err := handler.ReportEvidence(context.Background(), connect.NewRequest(request)); connect.CodeOf(err) != connect.CodeFailedPrecondition {
		t.Fatalf("wrong binding code=%v err=%v", connect.CodeOf(err), err)
	}
	request.ProducerBinding = "test-genie.runs.report"
	response, err := handler.ReportEvidence(context.Background(), connect.NewRequest(request))
	if err != nil || !response.Msg.Accepted {
		t.Fatalf("response=%+v err=%v", response, err)
	}
	item, err := repo.FindObservation(context.Background(), domain.ReviewIdentity{Scenario: "demo", ProfileID: "p1", CandidateCommit: "abc", ArtifactDigest: "sha256:candidate", Targets: []string{"linux"}, Channel: "stable", PolicyVersion: 2}, "suite-state-known", "test-genie.runs.report")
	if err != nil || item.Producer != "test-genie" || item.Reference != "run:123" {
		t.Fatalf("stored item=%+v err=%v", item, err)
	}
}

func TestExistingCloudUpdatePreviewInputIsMappedWithoutPreviewEvidence(t *testing.T) {
	wire := &readinessv1.ExistingCloudUpdatePreviewInput{
		DeploymentId: "dep-1", TargetId: "compute-manager:instance-7", ManifestJson: `{"scenario":{"id":"lpbs"}}`,
		CandidateReleaseDigest: "sha256:s2c-release",
		CandidateBundleSha256:  "sha256:candidate", CandidateBundleSizeBytes: 42,
		CandidateBundlePath: "/immutable/candidate.tar.gz", DataCompatibility: "compatible",
	}
	got := existingCloudUpdatePreviewFromProto(wire)
	if got == nil || got.DeploymentID != wire.GetDeploymentId() || got.TargetID != wire.GetTargetId() || got.CandidateReleaseDigest != wire.GetCandidateReleaseDigest() || got.ManifestJSON != wire.GetManifestJson() || got.CandidateBundleSHA256 != wire.GetCandidateBundleSha256() || got.CandidateBundleSizeBytes != wire.GetCandidateBundleSizeBytes() || got.CandidateBundlePath != wire.GetCandidateBundlePath() || got.DataCompatibility != wire.GetDataCompatibility() {
		t.Fatalf("mapped typed preview input = %+v", got)
	}
	if existingCloudUpdatePreviewFromProto(nil) != nil {
		t.Fatal("absent optional cloud preview input should remain absent")
	}
}

func TestReportEvidenceRequiresOwnerAuthorizationWhenConfigured(t *testing.T) {
	handler := NewConnectHandler(nil, nil, nil).WithEvidenceAuthorization(func(context.Context) error {
		return errors.New("missing owner service")
	})
	request := &readinessv1.ReportEvidenceRequest{
		Scenario: "demo", ProfileId: "p1", CandidateCommit: "abc", ArtifactDigest: "sha256:candidate",
		Targets: []string{"linux"}, Channel: "stable", PolicyVersion: 2,
		CriterionId: "suite-state-known", ProducerBinding: "test-genie.runs.report", Status: "passed",
		ObservedAt: timestamppb.New(time.Now().UTC()), EvidenceReference: "run:123",
	}
	if _, err := handler.ReportEvidence(context.Background(), connect.NewRequest(request)); connect.CodeOf(err) != connect.CodePermissionDenied {
		t.Fatalf("unauthorized report code=%v err=%v", connect.CodeOf(err), err)
	}
}

func TestReportEvidenceFailsClosedWithoutAuthorization(t *testing.T) {
	request := &readinessv1.ReportEvidenceRequest{
		Scenario: "demo", ProfileId: "p1", CandidateCommit: "abc", ArtifactDigest: "sha256:candidate",
		Targets: []string{"linux"}, Channel: "stable", PolicyVersion: 2,
		CriterionId: "suite-state-known", ProducerBinding: "test-genie.runs.report", Status: "passed",
		ObservedAt: timestamppb.New(time.Now().UTC()), EvidenceReference: "run:123",
	}
	if _, err := NewConnectHandler(nil, nil, nil).ReportEvidence(context.Background(), connect.NewRequest(request)); connect.CodeOf(err) != connect.CodeUnauthenticated {
		t.Fatalf("unconfigured readiness authorization code=%v err=%v", connect.CodeOf(err), err)
	}
}

func TestReportEvidencePassesPolicyBindingToOwnerAuthorization(t *testing.T) {
	var gotBinding string
	handler := NewConnectHandler(nil, nil, nil).WithEvidenceBindingAuthorization(func(_ context.Context, binding string) error {
		gotBinding = binding
		return errors.New("owner mismatch")
	})
	request := &readinessv1.ReportEvidenceRequest{
		Scenario: "demo", ProfileId: "p1", CandidateCommit: "abc", ArtifactDigest: "sha256:candidate",
		Targets: []string{"linux"}, Channel: "stable", PolicyVersion: 2,
		CriterionId: "suite-state-known", ProducerBinding: "test-genie.runs.report", Status: "passed",
		ObservedAt: timestamppb.New(time.Now().UTC()), EvidenceReference: "run:123",
	}
	if _, err := handler.ReportEvidence(context.Background(), connect.NewRequest(request)); connect.CodeOf(err) != connect.CodePermissionDenied {
		t.Fatalf("binding authorization code=%v err=%v", connect.CodeOf(err), err)
	}
	if gotBinding != "test-genie.runs.report" {
		t.Fatalf("binding=%q", gotBinding)
	}
}

func TestReportEvidenceRejectsFutureObservationBeyondClockSkew(t *testing.T) {
	handler := NewConnectHandler(nil, nil, nil).WithEvidenceAuthorization(func(context.Context) error { return nil })
	now := time.Date(2026, 9, 9, 12, 0, 0, 0, time.UTC)
	handler.now = func() time.Time { return now }
	request := &readinessv1.ReportEvidenceRequest{
		Scenario: "demo", ProfileId: "p1", CandidateCommit: "abc", ArtifactDigest: "sha256:candidate",
		Targets: []string{"linux"}, Channel: "stable", PolicyVersion: 2,
		CriterionId: "suite-state-known", ProducerBinding: "test-genie.runs.report", Status: "passed",
		ObservedAt: timestamppb.New(now.Add(maxOwnerObservationFutureSkew + time.Second)), EvidenceReference: "run:future",
	}
	if _, err := handler.ReportEvidence(context.Background(), connect.NewRequest(request)); connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Fatalf("future observation code=%v err=%v", connect.CodeOf(err), err)
	}
}

func TestReadinessWritesRejectUnsupportedStatusesAndHumanVerdicts(t *testing.T) {
	when := timestamppb.New(time.Now().UTC())
	observation := &readinessv1.ReportEvidenceRequest{
		Scenario: "demo", ProfileId: "p1", CandidateCommit: "abc", ArtifactDigest: "sha256:candidate",
		Targets: []string{"linux"}, Channel: "stable", PolicyVersion: 2,
		CriterionId: "suite-state-known", ProducerBinding: "test-genie.runs.report", Status: "waived",
		ObservedAt: when, EvidenceReference: "run:123",
	}
	if _, err := NewConnectHandler(nil, nil, nil).ReportEvidence(context.Background(), connect.NewRequest(observation)); connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Fatalf("unsupported producer status code=%v err=%v", connect.CodeOf(err), err)
	}

	ctx := identity.WithPrincipal(context.Background(), identity.Principal{Kind: identity.ActorHuman, Subject: "verified-reviewer", Verified: true, Scopes: []string{authz.WriteCapability}})
	human := &readinessv1.RecordHumanCheckRequest{ReviewKey: "review-1", CriterionId: "update-policy-set", Verdict: "approved", EvidenceReference: "review:123", ReviewedAt: when}
	if _, err := NewConnectHandler(nil, nil, nil).RecordHumanCheck(ctx, connect.NewRequest(human)); connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Fatalf("unsupported human verdict code=%v err=%v", connect.CodeOf(err), err)
	}
}

func TestNextActionsProjectPersistedFindings(t *testing.T) {
	policy := domain.DefaultChecklist()
	actions := nextActions(policy, []domain.ReviewFinding{{
		CriterionID: "requirements-cover-sale",
		Message:     "Requirements cover what is sold: owner observation is stale",
	}})
	if len(actions) != 1 || !strings.Contains(actions[0], "requirements-cover-sale:") || !strings.Contains(actions[0], "next action: run requirements-traceability-steer for commercial requirement coverage") {
		t.Fatalf("actions=%v", actions)
	}
}

func TestApprovalRevalidationRequiresPassingMechanicalAndHumanEvidence(t *testing.T) {
	db := testutil.OpenSQLite(t)
	if _, err := db.Exec(internalreadiness.Schema()); err != nil {
		t.Fatal(err)
	}
	repo := internalreadiness.NewSQLRepository(db, "sqlite")
	policy := domain.DefaultChecklist()
	identity := domain.ReviewIdentity{Scenario: "demo", ProfileID: "p1", CandidateCommit: "abc", ArtifactDigest: "sha256:candidate", Targets: []string{"linux"}, Channel: "stable", PolicyVersion: policy.Version}
	review := domain.Review{Identity: identity, ComparisonMode: domain.ComparisonFirstRelease}
	if _, err := repo.CreateOrGet(context.Background(), &review); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	evidence := make([]domain.EvidenceItem, 0, len(policy.Items))
	for _, criterion := range policy.Items {
		status := domain.SignalPassed
		if criterion.HumanReview != nil {
			status = domain.SignalUnknown
		}
		evidence = append(evidence, domain.EvidenceItem{ReviewKey: review.Key, CriterionID: criterion.ID, Status: status, Applicability: "applicable", Producer: criterion.Owner, CandidateCommit: identity.CandidateCommit, ArtifactDigest: identity.ArtifactDigest, Target: "linux", Environment: identity.Channel, PolicyVersion: identity.PolicyVersion, ObservedAt: now, Reference: "evidence:" + criterion.ID})
	}
	if err := repo.ReplaceEvaluation(context.Background(), review, evidence, nil, domain.ReviewAgentReview); err != nil {
		t.Fatal(err)
	}
	if err := repo.SetGoal(context.Background(), review.Key, "goal-1"); err != nil {
		t.Fatal(err)
	}
	if err := repo.RecordGoalClosure(context.Background(), review.Key, now); err != nil {
		t.Fatal(err)
	}
	stored, _ := repo.Get(context.Background(), review.Key)
	handler := NewConnectHandler(nil, repo, nil)
	handler.now = func() time.Time { return now }
	if err := handler.revalidate(context.Background(), stored); err == nil {
		t.Fatal("unknown human evidence was accepted without independent checks")
	}
	for _, criterion := range policy.Items {
		if criterion.HumanReview != nil {
			if err := repo.SaveHumanCheck(context.Background(), domain.HumanCheck{ReviewKey: review.Key, CriterionID: criterion.ID, Verdict: "passed", Actor: "reviewer", EvidenceReference: "journey:" + criterion.ID, ReviewedAt: now}); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := handler.revalidate(context.Background(), stored); err != nil {
		t.Fatalf("complete independent checks were rejected: %v", err)
	}
	evidence[0].Status = domain.SignalFailed
	review.Status = domain.ReviewAgentReview
	if err := repo.ReplaceEvaluation(context.Background(), review, evidence, nil, domain.ReviewAgentReview); err != nil {
		t.Fatal(err)
	}
	stored, _ = repo.Get(context.Background(), review.Key)
	if err := handler.revalidate(context.Background(), stored); err == nil {
		t.Fatal("failed mechanical evidence was accepted")
	}
}

func TestSensitiveReadinessMutationsRequireVerifiedHuman(t *testing.T) {
	handler := NewConnectHandler(nil, nil, nil)
	request := connect.NewRequest(&readinessv1.SynchronizeGoalClosureRequest{ReviewKey: "review-1"})
	if _, err := handler.SynchronizeGoalClosure(context.Background(), request); connect.CodeOf(err) != connect.CodePermissionDenied {
		t.Fatalf("anonymous closure code=%v err=%v", connect.CodeOf(err), err)
	}

	ctx := identity.WithPrincipal(context.Background(), identity.Principal{Kind: identity.ActorHuman, Subject: "verified-reviewer", Verified: true, Scopes: []string{authz.WriteCapability}})
	for _, denied := range []context.Context{context.Background(), identity.WithPrincipal(context.Background(), identity.Principal{Kind: identity.ActorHuman, Subject: "reader", Verified: true, Scopes: []string{authz.ReadCapability}})} {
		if _, err := handler.PrepareReview(denied, connect.NewRequest(&readinessv1.PrepareReviewRequest{})); connect.CodeOf(err) != connect.CodePermissionDenied {
			t.Fatalf("reviewer authorization code=%v err=%v", connect.CodeOf(err), err)
		}
	}
	actor, err := requireVerifiedReviewer(ctx)
	if err != nil || actor != "verified-reviewer" {
		t.Fatalf("verified reviewer=%q err=%v", actor, err)
	}
	if actor == "caller-supplied-actor" {
		t.Fatal("authorization used a caller-supplied actor")
	}

	agent := identity.WithPrincipal(context.Background(), identity.Principal{Kind: identity.ActorAgent, Subject: "agent-run", Verified: true, Scopes: []string{authz.WriteCapability}})
	if _, err := requireVerifiedReviewer(agent); connect.CodeOf(err) != connect.CodePermissionDenied {
		t.Fatalf("verified agent reviewer code=%v err=%v", connect.CodeOf(err), err)
	}
}

func TestPolicyProjectionRequiresReadAuthorization(t *testing.T) {
	if _, err := NewConnectHandler(nil, nil, nil).CheckPolicyProjection(context.Background(), connect.NewRequest(&readinessv1.CheckPolicyProjectionRequest{})); connect.CodeOf(err) != connect.CodePermissionDenied {
		t.Fatalf("unconfigured policy projection read code=%v err=%v", connect.CodeOf(err), err)
	}
}

func TestCreateWaiverRequiresReasonAndFutureExpiry(t *testing.T) {
	handler := NewConnectHandler(nil, nil, nil)
	ctx := identity.WithPrincipal(context.Background(), identity.Principal{Kind: identity.ActorHuman, Subject: "verified-reviewer", Verified: true, Scopes: []string{authz.WriteCapability}})
	base := &readinessv1.CreateWaiverRequest{ReviewKey: "review-1", CriterionId: "update-policy-set", Reason: "temporary owner outage", ExpiresAt: timestamppb.New(time.Now().UTC().Add(time.Hour))}
	missingReason := connect.NewRequest(proto.Clone(base).(*readinessv1.CreateWaiverRequest))
	missingReason.Msg.Reason = ""
	if _, err := handler.CreateWaiver(ctx, missingReason); connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Fatalf("empty waiver reason code=%v err=%v", connect.CodeOf(err), err)
	}
	expired := connect.NewRequest(proto.Clone(base).(*readinessv1.CreateWaiverRequest))
	expired.Msg.ExpiresAt = timestamppb.New(time.Now().UTC().Add(-time.Minute))
	if _, err := handler.CreateWaiver(ctx, expired); connect.CodeOf(err) != connect.CodeFailedPrecondition {
		t.Fatalf("expired waiver code=%v err=%v", connect.CodeOf(err), err)
	}
}

func TestReadinessHistoryPaginatesOneProfileBeforeLoadingEvidence(t *testing.T) {
	db := testutil.OpenSQLite(t)
	if _, err := db.Exec(internalreadiness.Schema()); err != nil {
		t.Fatal(err)
	}
	repo := internalreadiness.NewSQLRepository(db, "sqlite")
	handler := NewConnectHandler(nil, repo, nil)
	ctx := identity.WithPrincipal(context.Background(), identity.Principal{Kind: identity.ActorHuman, Subject: "reader", Verified: true, Scopes: []string{authz.ReadCapability}})
	insert := func(commit, app, profile string) string {
		t.Helper()
		r := domain.Review{Identity: domain.ReviewIdentity{Scenario: app, ProfileID: profile, CandidateCommit: commit, ArtifactDigest: "sha256:artifact", Targets: []string{"linux"}, Channel: "stable", PolicyVersion: 2, CandidateID: "candidate-" + commit, DestinationRevisionID: "rev", AuthorizationEpoch: 7}}
		if _, err := repo.CreateOrGet(ctx, &r); err != nil {
			t.Fatal(err)
		}
		if err := repo.ReplaceEvaluation(ctx, r, nil, []domain.ReviewFinding{{ReviewKey: r.Key, CriterionID: "suite-state-known", Status: "missing", Severity: "blocker", Message: "Check suite"}}, domain.ReviewBlocked); err != nil {
			t.Fatal(err)
		}
		return r.Key
	}
	a := insert("a", "app", "p")
	b := insert("b", "app", "p")
	insert("c", "other", "p")
	insert("d", "app", "other")
	if _, err := db.Exec("UPDATE readiness_reviews SET created_at = ?", time.Now().UTC().Add(-time.Hour)); err != nil {
		t.Fatal(err)
	}
	if a > b {
		a, b = b, a
	}
	req := connect.NewRequest(&readinessv1.ListReviewsRequest{Scenario: "app", ProfileId: "p", SummaryOnly: true, PageSize: 1, Status: "blocked"})
	if _, err := handler.ListReviews(context.Background(), req); err == nil {
		t.Fatal("anonymous history access")
	}
	page, err := handler.ListReviews(ctx, req)
	if err != nil || page.Msg.Count != 1 || page.Msg.NextPageToken != b {
		t.Fatalf("page one: %v %v", page, err)
	}
	got := page.Msg.Reviews[0]
	if got.ReviewKey != b || got.Identity.AuthorizationEpoch != 7 || got.Identity.CandidateId == "" || got.CreatedAt == nil || got.UpdatedAt == nil || len(got.Findings) != 0 || len(got.NextActions) != 0 {
		t.Fatalf("summary: %v", got)
	}
	insert("e", "app", "p")
	req.Msg.PageToken = b
	req.Msg.SummaryOnly = false
	second, err := handler.ListReviews(ctx, req)
	if err != nil || second.Msg.Count != 1 || second.Msg.NextPageToken != "" || second.Msg.Reviews[0].ReviewKey != a || len(second.Msg.Reviews[0].Findings) != 1 {
		t.Fatalf("page two: %v %v", second, err)
	}
}

func TestApprovalOfCleanEvaluationNeedsNoFabricatedGoal(t *testing.T) {
	ctx := t.Context()
	db := testutil.OpenSQLite(t)
	if _, err := db.Exec(internalreadiness.Schema()); err != nil {
		t.Fatal(err)
	}
	repo := internalreadiness.NewSQLRepository(db, "sqlite")
	h := NewConnectHandler(nil, repo, nil)
	now := time.Now().UTC()
	for _, condition := range []string{"incomplete", "findings", "open task", "clean"} {
		t.Run(condition, func(t *testing.T) {
			review := domain.Review{Identity: domain.ReviewIdentity{Scenario: "demo", ProfileID: "release", CandidateCommit: strings.ReplaceAll(condition, " ", "-"), ArtifactDigest: "sha256:candidate", Targets: []string{"linux"}, Channel: "stable", PolicyVersion: h.policy.Version}, ComparisonMode: domain.ComparisonFirstRelease}
			if _, err := repo.CreateOrGet(ctx, &review); err != nil {
				t.Fatal(err)
			}
			var evidence []domain.EvidenceItem
			for _, criterion := range h.policy.Items {
				item := domain.EvidenceItem{ReviewKey: review.Key, CriterionID: criterion.ID, Status: domain.SignalPassed, Applicability: "applicable", Producer: criterion.Owner, CandidateCommit: review.Identity.CandidateCommit, ArtifactDigest: review.Identity.ArtifactDigest, Target: "linux", Environment: "stable", PolicyVersion: h.policy.Version, ObservedAt: now, Reference: "evidence:" + criterion.ID}
				if criterion.HumanReview != nil {
					item.Status = domain.SignalNotApplicable
					item.Applicability = "not_applicable"
					item.ApplicabilityReason = "no subscriptions"
				}
				evidence = append(evidence, item)
			}
			var findings []domain.ReviewFinding
			switch condition {
			case "incomplete":
				evidence = evidence[1:]
			case "findings":
				findings = append(findings, domain.ReviewFinding{ReviewKey: review.Key, CriterionID: evidence[0].CriterionID, Severity: "warning", Message: "investigate"})
			case "open task":
				if err := repo.SetGoal(ctx, review.Key, "pending"); err != nil {
					t.Fatal(err)
				}
			}
			if err := repo.ReplaceEvaluation(ctx, review, evidence, findings, domain.ReviewAgentReview); err != nil {
				t.Fatal(err)
			}
			err := h.approveReviewCore(ctx, review.Key, review.Identity, "reviewer")
			if (err == nil) != (condition == "clean") {
				t.Fatalf("decision error = %v", err)
			}
		})
	}
}

func TestHumanCheckUsesSignedInIdentityAndCannotChangeReleasedReview(t *testing.T) {
	db := testutil.OpenSQLite(t)
	if _, err := db.Exec(internalreadiness.Schema()); err != nil {
		t.Fatal(err)
	}
	repo := internalreadiness.NewSQLRepository(db, "sqlite")
	now := time.Now().UTC()
	review, _ := approvableReview(t, repo, now.Add(-time.Minute))
	ctx := identity.WithPrincipal(t.Context(), identity.Principal{Kind: identity.ActorHuman, Subject: "verified-reviewer", Verified: true, Scopes: []string{authz.WriteCapability}})
	h := NewConnectHandler(nil, repo, nil)
	req := connect.NewRequest(&readinessv1.RecordHumanCheckRequest{ReviewKey: review.Key, CriterionId: "subscription-sign-in", Verdict: "passed", EvidenceReference: "record:abc", ReviewedAt: timestamppb.New(now), Actor: "wrong-user"})
	response, err := h.RecordHumanCheck(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	var recorded bool
	for _, row := range response.Msg.Evidence {
		if row.Fields["criterion_id"].GetStringValue() == "subscription-sign-in" {
			recorded = row.Fields["reviewer"].GetStringValue() == "verified-reviewer" && row.Fields["human_reference"].GetStringValue() == "record:abc"
		}
	}
	if !recorded {
		t.Fatal("missing independent check")
	}
	if err := h.approveReviewCore(ctx, review.Key, review.Identity, "reviewer"); err != nil {
		t.Fatal(err)
	}
	req.Msg.ReviewedAt = timestamppb.New(now.Add(time.Second))
	req.Msg.Verdict = "failed"
	if _, err := h.RecordHumanCheck(ctx, req); connect.CodeOf(err) != connect.CodeFailedPrecondition {
		t.Fatalf("updated approved review: %v", err)
	}
}

type closedReviewGoal struct{}

func (closedReviewGoal) Open(_ context.Context, spec domain.GoalSpec) (string, bool, error) {
	return spec.Name, true, nil
}

func (closedReviewGoal) GoalClosed(context.Context, string) (bool, error) { return true, nil }

func TestHumanCheckFreshnessSurvivesRepreparationAndRenewal(t *testing.T) {
	db := testutil.OpenSQLite(t)
	if _, err := db.Exec(internalreadiness.Schema()); err != nil {
		t.Fatal(err)
	}
	ctx := identity.WithPrincipal(t.Context(), identity.Principal{Kind: identity.ActorHuman, Subject: "reviewer", Verified: true, Scopes: []string{authz.WriteCapability}})
	repo := internalreadiness.NewSQLRepository(db, "sqlite")
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	const contact = "paying-customer-contact"
	policy := domain.DefaultChecklist()
	policy.Items = []domain.Item{policy.ByID()[contact]}
	preparer := &domain.Preparer{Policy: policy, Repository: repo, Goals: closedReviewGoal{}, Now: clock}
	h := NewConnectHandler(preparer, repo, closedReviewGoal{})
	h.policy, h.now = policy, clock
	prepare := func() *readinessv1.ReviewResponse {
		t.Helper()
		result, err := h.PrepareReview(ctx, connect.NewRequest(&readinessv1.PrepareReviewRequest{
			Scenario: "demo", ProfileId: "p1", CandidateCommit: "abc", ArtifactDigest: "sha256:candidate",
			Targets: []string{"linux"}, Channel: "stable", PolicyVersion: domain.ChecklistVersion,
			Facts: map[string]string{"paid_release": "true"},
		}))
		if err != nil {
			t.Fatal(err)
		}
		closed, err := h.SynchronizeGoalClosure(ctx, connect.NewRequest(&readinessv1.SynchronizeGoalClosureRequest{ReviewKey: result.Msg.ReviewKey}))
		if err != nil {
			t.Fatal(err)
		}
		return closed.Msg
	}
	initial := prepare()
	if initial.ApprovalReady || initial.Evidence[0].Fields["expires_at"] != nil {
		t.Errorf("a pending check has no observation to expire: %v", initial)
	}
	record := func(ref string) *readinessv1.ReviewResponse {
		t.Helper()
		result, err := h.RecordHumanCheck(ctx, connect.NewRequest(&readinessv1.RecordHumanCheckRequest{
			ReviewKey: initial.ReviewKey, CriterionId: contact, Verdict: "passed", EvidenceReference: ref, ReviewedAt: timestamppb.New(now),
		}))
		if err != nil {
			t.Fatal(err)
		}
		return result.Msg
	}
	if !record("contact-1").ApprovalReady {
		t.Fatal("initial observation did not pass")
	}
	now = now.AddDate(0, 0, 15)
	refreshed := prepare()
	if refreshed.ReviewKey != initial.ReviewKey || refreshed.ApprovalReady {
		t.Errorf("expired check passed a repeated preparation: %v", refreshed)
	}
	fields := refreshed.Evidence[0].Fields
	if fields["observed_at"].GetStringValue() != "2026-12-25T12:00:00Z" || fields["reviewed_at"].GetStringValue() != "2026-12-10T12:00:00Z" || fields["expires_at"].GetStringValue() != "2026-12-17T12:00:00Z" {
		t.Errorf("repeated preparation changed the human expiry: %v", fields)
	}
	approval := connect.NewRequest(&readinessv1.ApproveReviewRequest{ReviewKey: initial.ReviewKey, Identity: initial.Identity})
	if _, err := h.ApproveReview(ctx, approval); connect.CodeOf(err) != connect.CodeFailedPrecondition || !strings.Contains(err.Error(), "stale") {
		t.Fatalf("approval ignored the expired observation: %v", err)
	}
	now = now.AddDate(0, 0, 10)
	renewed := record("contact-2")
	if !renewed.ApprovalReady || renewed.Evidence[0].Fields["expires_at"].GetStringValue() != "2027-01-11T12:00:00Z" {
		t.Fatalf("fresh check on an older pending item: %v", renewed)
	}
	if _, err := h.ApproveReview(ctx, approval); err != nil {
		t.Fatalf("renewed observation rejected: %v", err)
	}
}

func TestWindowsDeliveryCannotBeReportedByRelabellingLaunch(t *testing.T) {
	db := testutil.OpenSQLite(t)
	if _, err := db.Exec(internalreadiness.Schema()); err != nil {
		t.Fatal(err)
	}
	repo := internalreadiness.NewSQLRepository(db, "sqlite")
	handler := NewConnectHandler(nil, repo, nil).WithEvidenceAuthorization(func(context.Context) error { return nil })
	request := &readinessv1.ReportEvidenceRequest{
		Scenario: "example", ProfileId: "desktop", CandidateCommit: "source", ArtifactDigest: "manifest", Targets: []string{"win-x64"},
		Channel: "stable", PolicyVersion: domain.ChecklistVersion, CriterionId: domain.DesktopDeliveryCriterion,
		ProducerBinding: domain.DesktopDeliveryBinding, Status: "passed", ObservedAt: timestamppb.Now(),
		EvidenceReference: "launch:success", CandidateId: "signed", DestinationRevisionId: "website", AuthorizationEpoch: 1,
	}
	if _, err := handler.ReportEvidence(t.Context(), connect.NewRequest(request)); connect.CodeOf(err) != connect.CodeFailedPrecondition {
		t.Fatal("generic proof reached the Windows delivery ledger", err)
	}
}
