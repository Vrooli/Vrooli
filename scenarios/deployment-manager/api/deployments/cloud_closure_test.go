package deployments

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"deployment-manager/readiness"
	"deployment-manager/releases"

	"github.com/gorilla/mux"
	validationv1 "github.com/vrooli/vrooli/packages/proto/gen/go/test-genie/v1/validation"
)

type closureService struct {
	*publicationOwner
	healthy bool
}

func (s closureService) CheckDeploymentHealth(ctx context.Context, req DeploymentHealthRequest) (*CloudHealthResult, error) {
	sample, err := s.publicationOwner.CheckDeploymentHealth(ctx, req)
	sample.Healthy = s.healthy
	return sample, err
}

func TestCloseUnapprovedCloudRelease(t *testing.T) {
	t.Run("healthy", func(t *testing.T) { closeAfterRefresh(t, true) })
	t.Run("same bundle with a new health failure", func(t *testing.T) { closeAfterRefresh(t, false) })
}

func closeAfterRefresh(t *testing.T, healthy bool) {
	ctx := t.Context()
	db, repo := publicationLedger(t)
	publishCloudRelease(t, repo, "previous", "east", false, releases.StatusPublished)
	now := time.Now().UTC()
	digest := func(at time.Time) string {
		value, err := readiness.EvidenceSetDigest([]readiness.EvidenceItem{{CriterionID: "observability", Status: readiness.SignalPassed, ObservedAt: at}}, nil)
		if err != nil {
			t.Fatal(err)
		}
		return value
	}
	original, refreshed := digest(now.Add(-time.Hour)), digest(now)
	orch, journey, req := cloudPublicationWithEvidence(t, repo, "timed-out", "east", false, original)
	owner := orch.cloudClient.(*publicationOwner)
	owner.receipt.Publication.PredecessorReleaseDigest = strings.Repeat("d", 64)
	journey.timedOut = true
	journey.waitState = validationv1.ReceiptState_RECEIPT_STATE_RUNNING
	result, err := orch.RunDeploy(ctx, req)
	if err != nil || result == nil || result.Status != releases.StatusAmbiguous {
		t.Fatalf("deployment=%+v err=%v", result, err)
	}
	if err := repo.UpdateOperation(ctx, req.OperationID, releases.OperationAmbiguous, "reconcile", "waiting for Test Genie"); err != nil {
		t.Fatal(err)
	}
	repo = releases.NewSQLRepository(db)
	orch.releaseIdentity, orch.releasesRepo = repo, repo
	reader := &publicationRecoveryReader{Orchestrator: orch}
	allow := func(context.Context) error { return nil }
	h := releases.NewHandler(repo, nil, nil, reader, nil).WithExecutionAuthorization(allow).WithReadAuthorization(allow).WithIdentityRepository(repo)
	h.WithActorResolver(func(context.Context) (string, error) { return "human:operator", nil })
	h.WithReadinessPromoter(func(context.Context, string, time.Time) error { t.Fatal("closed release was promoted"); return nil })
	approved := now.Add(-time.Hour)
	current := original
	expired := true
	lookup := func(_ context.Context, key string) (*releases.ReadinessApproval, error) {
		if journey.getCalls > 0 && expired {
			return nil, nil
		}
		return &releases.ReadinessApproval{Key: key, Scenario: "web-console", ProfileID: req.ProfileID, CandidateCommit: req.GitCommitHash, ArtifactDigest: req.ArtifactDigest,
			CandidateID: req.CandidateID, DestinationRevisionID: req.DestinationRevisionID, AuthorizationEpoch: req.AuthorizationEpoch, Targets: req.Platforms,
			Channel: req.Channel, Status: "approved", ApprovedAt: &approved, EvidenceSetDigest: current, PolicyDigest: "sha256:policy"}, nil
	}
	h.WithReadinessLookup(lookup).WithClosureEvidenceLookup(lookup)
	call := func(fn http.HandlerFunc, want int) releases.Operation {
		t.Helper()
		r := mux.SetURLVars(httptest.NewRequest(http.MethodPost, "/", nil), map[string]string{"operation_id": req.OperationID})
		w := httptest.NewRecorder()
		fn(w, r)
		var op releases.Operation
		if w.Code != want || (want == 200 && json.Unmarshal(w.Body.Bytes(), &op) != nil) {
			t.Fatalf("expected %d, got %d %s", want, w.Code, w.Body.String())
		}
		return op
	}
	call(h.CloseUnapprovedCloudRelease, 401)
	h.WithAuthorization(allow)
	call(h.CloseUnapprovedCloudRelease, 409)
	journey.timedOut = false
	journey.getReceipt = terminalTargetReceipt(journey.created[0], journey.createReceipt.GetReceiptId(), validationv1.ReceiptState_RECEIPT_STATE_SUCCEEDED)
	call(h.ResumeCloudVerification, 409)
	saved := call(h.GetOperation, 200)
	if saved.CloudStep.TargetVerificationState != "passed" || saved.Status != releases.OperationAmbiguous {
		t.Fatal("timeout did not retain the passing journey")
	}
	expired = false
	call(h.CloseUnapprovedCloudRelease, 409)
	approved, current = now, refreshed
	call(h.ResumeCloudVerification, 412)
	call(h.ResumeCloudOperation, 409)
	other, ok, err := repo.AcquireOperationLease(ctx, req.OperationID, "another", time.Minute)
	if err != nil || !ok {
		t.Fatal(err)
	}
	call(h.CloseUnapprovedCloudRelease, 409)
	if err := repo.ReleaseOperationLease(ctx, other); err != nil {
		t.Fatal(err)
	}
	if owner.checks != 1 {
		t.Fatal("consulted owner without an eligible decision and lease")
	}
	orch.cloudClient = closureService{owner, healthy}
	owner.receipt.BundleSHA256 = strings.Repeat("f", 64)
	call(h.CloseUnapprovedCloudRelease, 409)
	owner.receipt.BundleSHA256 = req.CloudBundleSHA256
	// Another refresh during owner readback must require a new decision.
	h.WithClosureEvidenceLookup(func(ctx context.Context, key string) (*releases.ReadinessApproval, error) {
		if owner.checks == 3 {
			current = digest(now.Add(time.Minute))
		}
		return lookup(ctx, key)
	})
	call(h.CloseUnapprovedCloudRelease, 409)
	current = refreshed
	h.WithClosureEvidenceLookup(lookup)
	// Force the final ledger write to fail. No partial decision may survive.
	if _, err := db.Exec(`CREATE TRIGGER fail_closure BEFORE INSERT ON release_operation_events WHEN NEW.active_stage='closed-unapproved'
      BEGIN SELECT RAISE(ABORT, 'interrupted'); END`); err != nil {
		t.Fatal(err)
	}
	call(h.CloseUnapprovedCloudRelease, 409)
	if _, err := db.Exec("DROP TRIGGER fail_closure"); err != nil {
		t.Fatal(err)
	}
	if op := call(h.GetOperation, 200); op.Status != releases.OperationAmbiguous || op.CloudStep.PublicationClosure != nil {
		t.Fatal("partial closure committed")
	}
	done := call(h.CloseUnapprovedCloudRelease, 200)
	op := call(h.GetOperation, 200)
	step := op.CloudStep
	c := step.PublicationClosure
	if done.Status != releases.OperationFailed || op.Status != done.Status || op.ActiveStage != "closed-unapproved" || c == nil || c.ClosedBy != "human:operator" || c.OriginalEvidenceDigest != original || c.CurrentEvidenceDigest != refreshed || c.ObservedHealthy != healthy || c.ObservedBundleSHA256 != req.CloudBundleSHA256 {
		t.Fatalf("wrong persisted closure %+v", c)
	}
	if !c.ObservedAt.After(*saved.CloudStep.VerificationAttemptedAt) || string(step.TargetVerificationReceipt) != string(saved.CloudStep.TargetVerificationReceipt) || string(step.VerificationReceipt) != string(saved.CloudStep.VerificationReceipt) {
		t.Fatal("closure rewrote saved owner evidence")
	}
	review, err := repo.GetReview(ctx, req.ReadinessReviewKey)
	if err != nil || review.Binding.EvidenceSetDigest != original {
		t.Fatal("original review binding changed")
	}
	active, err := repo.ListActiveOperations(ctx)
	if err != nil || len(active) > 0 {
		t.Fatal("closed release still blocks the profile")
	}
	release, err := repo.Get(ctx, req.ReleaseID)
	if err != nil || release.Status != releases.StatusFailed || release.PublishedAt != nil {
		t.Fatal("closed release published")
	}
	previous, err := repo.Get(ctx, "previous")
	if err != nil || previous.Status != releases.StatusPublished {
		t.Fatal("closed release retired its predecessor")
	}
	if op.CloudRecoveryHandoff == nil || op.CloudRecoveryHandoff.FailureKind != "publication_approval" || op.CloudRecoveryHandoff.Available {
		t.Fatalf("wrong handoff %+v", op.CloudRecoveryHandoff)
	}
	call(h.ReconcileCloudRecoveryOperation, 200)
	if reader.calls != 1 || reader.key != releases.CloudRecoveryIdempotencyKey(op.ID) {
		t.Fatal("recovery did not use original key")
	}
	call(h.CloseUnapprovedCloudRelease, 409)
	call(h.ResumeCloudVerification, 409)
	if owner.deploys != 1 || owner.checks != 5 || journey.getCalls != 1 || len(journey.created) != 1 {
		t.Fatalf("duplicate owner effect %+v", owner)
	}
	assertClosedCloudPredecessor(t, repo, req)
}

func assertClosedCloudPredecessor(t *testing.T, repo *releases.SQLRepository, req releases.DeployRequest) {
	t.Helper()
	q := releases.PredecessorQuery{ProfileID: req.ProfileID, Channel: req.Channel, Targets: req.Platforms, Scenario: "web-console",
		DestinationRevisionID: req.DestinationRevisionID, Commit: "next", ArtifactDigest: "next", Preview: &releases.CloudUpdatePreview{
			DeploymentID: "east", TargetID: req.CloudTargetID, CurrentReleaseDigest: req.CloudCandidateReleaseDigest, CurrentBundleSHA256: req.CloudBundleSHA256,
		}}
	match, err := repo.PublishedPredecessor(t.Context(), q)
	if err != nil || match == nil || match.ID != req.ReleaseID || match.Status != releases.StatusFailed {
		t.Fatalf("exact owner comparison unavailable: %+v %v", match, err)
	}
	q.Preview.CurrentBundleSHA256 = strings.Repeat("f", 64)
	if _, err := repo.PublishedPredecessor(t.Context(), q); err == nil {
		t.Fatal("accepted mismatched current bundle")
	}
}
