package deployments

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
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

type interruptedJourney struct {
	*testing.T
	db   *sql.DB
	repo *releases.SQLRepository
	*releases.Handler
	req                 releases.DeployRequest
	owner               *publicationOwner
	reader              *publicationRecoveryReader
	journey             *targetVerificationClientFake
	current             *releases.ReadinessApproval
	original, refreshed string
}

func TestExpiredCloudJourneyBeforeAdmission(t *testing.T) {
	j := interruptJourney(t, false, func(j *interruptedJourney) {
		j.req.AuthorizationCheck = func(context.Context) error {
			if j.owner.checks > 0 {
				return errors.New("approval expired during service check")
			}
			return nil
		}
	})
	j.call(j.ResumeCloudVerification, 412)
	op := j.call(j.GetOperation, 200)
	if op.CloudStep.TargetVerificationState != releases.JourneyNotStarted || op.CloudStep.TargetVerificationAttemptedAt != nil {
		t.Fatal("missing positive pre-dispatch stop")
	}
	j.closeUnverified(op)
	if j.owner.deploys != 1 || j.owner.checks != 2 || len(j.journey.created)+j.journey.getCalls+j.journey.waitCalls != 0 {
		t.Fatal("an unissued journey must never be started by a receipt lookup or closure")
	}
}

func TestReadIssuedCloudJourneyAfterReviewChanged(t *testing.T) {
	for _, tc := range []struct {
		name            string
		failed, renewed bool
	}{
		{"refreshed before first lookup", false, true},
		{"expired without new approval", false, false},
		{"failed after refreshed approval", true, true},
		{"failed with a blocked review", true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			j := interruptedBeforeRead(t, tc.renewed)
			reads := 1
			if !tc.renewed {
				j.checkPending()
				j.checkRefusals()
				reads = 8
			}
			j.checkTerminal(tc.failed)
			j.checkEffects()
			j.checkCalls(tc.failed, reads)
		})
	}
}

func TestReadIssuedCloudJourneySavedFailureBeforeHandoff(t *testing.T) {
	j := interruptedBeforeRead(t, false)
	j.journey.getReceipt = j.receipt(validationv1.ReceiptState_RECEIPT_STATE_FAILED)
	if step, err := j.reader.ResumeCloudVerification(t.Context(), j.req); err == nil || step == nil || step.TargetVerificationState != "failed" {
		t.Fatal("expected the initial failed journey to be retained")
	}
	// Prior releases could stop after saving the receipt but before recording
	// the recovery decision. A changed approval cannot erase this failure.
	if _, err := j.db.Exec(`UPDATE release_operation_cloud_steps SET state='verification_passed',
		recovery_idempotency_key=NULL, recovery_state=NULL, recovery_reason=NULL WHERE operation_id=?`, j.req.OperationID); err != nil {
		t.Fatal(err)
	}
	j.checkTerminal(true)
	j.checkEffects()
	j.checkCalls(true, 1)
}

func interruptedBeforeRead(t *testing.T, renewed bool) *interruptedJourney {
	return interruptJourney(t, renewed, nil)
}

func interruptJourney(t *testing.T, renewed bool, before func(*interruptedJourney)) *interruptedJourney {
	return interruptCloudRelease(t, renewed, false, before)
}

func interruptCloudRelease(t *testing.T, renewed, provision bool, before func(*interruptedJourney)) *interruptedJourney {
	t.Helper()
	j := &interruptedJourney{T: t}
	ctx := t.Context()
	j.db, j.repo = publicationLedger(t)
	now := time.Now().UTC()
	digest := func(at time.Time) string {
		value, err := readiness.EvidenceSetDigest([]readiness.EvidenceItem{{CriterionID: "observability", Status: readiness.SignalPassed, ObservedAt: at}}, nil)
		if err != nil {
			t.Fatal(err)
		}
		return value
	}
	j.original, j.refreshed = digest(now.Add(-time.Hour)), digest(now)
	orch, client, req := cloudPublicationWithEvidence(t, j.repo, "old-review", "east", provision, j.original)
	j.journey, j.req, j.owner = client, req, orch.cloudClient.(*publicationOwner)
	j.owner.receipt.Publication.PredecessorReleaseDigest = strings.Repeat("d", 64)
	client.timedOut = true
	client.waitState = validationv1.ReceiptState_RECEIPT_STATE_RUNNING
	j.reader = &publicationRecoveryReader{Orchestrator: orch}
	if before != nil {
		before(j)
	}
	result, err := orch.RunDeploy(ctx, j.req)
	if err != nil || result == nil || result.Status != releases.StatusAmbiguous {
		t.Fatalf("initial timeout %+v %v", result, err)
	}
	if err := j.repo.UpdateOperation(ctx, req.OperationID, releases.OperationAmbiguous, "reconcile", "Test Genie pending"); err != nil {
		t.Fatal(err)
	}
	j.repo = releases.NewSQLRepository(j.db)
	orch.releasesRepo, orch.releaseIdentity = j.repo, j.repo
	allow := func(context.Context) error { return nil }
	j.Handler = releases.NewHandler(j.repo, nil, nil, j.reader, nil).WithExecutionAuthorization(allow).WithReadAuthorization(allow).WithIdentityRepository(j.repo)
	j.WithActorResolver(func(context.Context) (string, error) { return "operator", nil })
	j.WithReadinessPromoter(func(context.Context, string, time.Time) error { t.Fatal("promoted under stale authority"); return nil })
	current := &releases.ReadinessApproval{Key: req.ReadinessReviewKey, ProfileID: req.ProfileID, CandidateCommit: req.GitCommitHash, ArtifactDigest: req.ArtifactDigest, CandidateID: req.CandidateID, DestinationRevisionID: req.DestinationRevisionID, AuthorizationEpoch: req.AuthorizationEpoch, Targets: req.Platforms, Channel: req.Channel, Status: "blocked", EvidenceSetDigest: j.refreshed, PolicyDigest: "sha256:policy"}
	j.current = current
	if renewed {
		current.Status, current.ApprovedAt = "approved", &now
	}
	j.WithReadinessLookup(func(context.Context, string) (*releases.ReadinessApproval, error) {
		if !renewed {
			return nil, nil
		}
		return current, nil
	})
	j.WithClosureEvidenceLookup(func(context.Context, string) (*releases.ReadinessApproval, error) { return current, nil })
	return j
}

func (j *interruptedJourney) call(fn http.HandlerFunc, want int) releases.Operation {
	j.Helper()
	r := mux.SetURLVars(httptest.NewRequest(http.MethodPost, "/", nil), map[string]string{"operation_id": j.req.OperationID})
	w := httptest.NewRecorder()
	fn(w, r)
	var op releases.Operation
	if w.Code != want || (want == 200 && json.Unmarshal(w.Body.Bytes(), &op) != nil) {
		j.Fatalf("expected %d, got %d %.300s", want, w.Code, w.Body.String())
	}
	return op
}

func (j *interruptedJourney) receipt(state validationv1.ReceiptState) *validationv1.ValidationReceipt {
	return terminalTargetReceipt(j.journey.created[0], j.journey.createReceipt.GetReceiptId(), state)
}

func (j *interruptedJourney) checkPending() {
	j.call(j.ResumeCloudOperation, 409)
	j.journey.getReceipt = j.receipt(validationv1.ReceiptState_RECEIPT_STATE_RUNNING)
	j.WithExecutionAuthorization(nil)
	j.call(j.ResumeCloudVerification, 401)
	j.WithExecutionAuthorization(func(context.Context) error { return nil })
	lease, ok, err := j.repo.AcquireOperationLease(j.Context(), j.req.OperationID, "competitor", time.Minute)
	if err != nil || !ok {
		j.Fatal("could not simulate another worker")
	}
	j.call(j.ResumeCloudVerification, 409)
	if err := j.repo.ReleaseOperationLease(j.Context(), lease); err != nil {
		j.Fatal(err)
	}
	op := j.call(j.ResumeCloudVerification, 200)
	if op.Status != releases.OperationAmbiguous || op.ActiveStage != "journey-pending" || !op.CloudStep.CanResumeVerification() {
		j.Fatal("pending receipt is no longer retryable")
	}
	if j.journey.getCalls != 1 || j.journey.waitCalls != 1 || j.journey.getReceiptID != j.journey.createReceipt.GetReceiptId() {
		j.Fatal("readback did not read just the saved ID")
	}
}

func (j *interruptedJourney) checkRefusals() {
	prior := j.call(j.GetOperation, 200)
	j.journey.getReceipt = nil
	j.call(j.ResumeCloudVerification, 409)
	j.journey.getReceipt = j.receipt(validationv1.ReceiptState_RECEIPT_STATE_SUCCEEDED)
	j.journey.getReceipt.ReceiptId = "foreign"
	j.call(j.ResumeCloudVerification, 409)
	j.journey.getReceipt = j.receipt(validationv1.ReceiptState_RECEIPT_STATE_SUCCEEDED)
	j.journey.getReceipt.Revision = 1
	j.call(j.ResumeCloudVerification, 409)
	j.journey.getReceipt = j.receipt(validationv1.ReceiptState_RECEIPT_STATE_FAILED)
	j.journey.getReceipt.ReleaseQualification.CandidateId = "foreign"
	j.call(j.ResumeCloudVerification, 409)
	after := j.call(j.GetOperation, 200)
	if after.Status != releases.OperationAmbiguous || after.CloudRecoveryHandoff != nil || string(after.CloudStep.TargetVerificationReceipt) != string(prior.CloudStep.TargetVerificationReceipt) {
		j.Fatal("inconclusive lookup replaced the saved receipt")
	}
	j.checkInterruptedWrite(`CREATE TRIGGER fail_readback BEFORE INSERT ON release_operation_events BEGIN SELECT RAISE(ABORT,'stop'); END`)
	j.checkInterruptedWrite(`CREATE TRIGGER fail_readback AFTER UPDATE ON release_operation_cloud_steps BEGIN
		UPDATE release_operation_leases SET lease_until=datetime('now','-1 hour') WHERE operation_id=NEW.operation_id; END`)
}

func (j *interruptedJourney) checkInterruptedWrite(trigger string) {
	if _, err := j.db.Exec(trigger); err != nil {
		j.Fatal(err)
	}
	j.journey.getReceipt = j.receipt(validationv1.ReceiptState_RECEIPT_STATE_FAILED)
	j.call(j.ResumeCloudVerification, 409)
	if _, err := j.db.Exec("DROP TRIGGER fail_readback"); err != nil {
		j.Fatal(err)
	}
	if op := j.call(j.GetOperation, 200); op.Status != releases.OperationAmbiguous || !op.CloudStep.CanResumeVerification() {
		j.Fatal("partial settlement after persistence failure")
	}
}

func (j *interruptedJourney) checkTerminal(failed bool) {
	state := validationv1.ReceiptState_RECEIPT_STATE_SUCCEEDED
	if failed {
		state = validationv1.ReceiptState_RECEIPT_STATE_FAILED
	}
	j.journey.getReceipt = j.receipt(state)
	op := j.call(j.ResumeCloudVerification, 200)
	if failed {
		if op.Status != releases.OperationFailed || op.CloudRecoveryHandoff == nil || op.CloudRecoveryHandoff.FailureKind != "target_journey" {
			j.Fatal("missing journey failure handoff")
		}
	} else {
		j.checkClosure(op)
	}
	j.call(j.ResumeCloudVerification, 409)
	j.call(j.ResumeCloudOperation, 409)
	j.call(j.ReconcileCloudRecoveryOperation, 200)
	if j.reader.calls != 1 || j.reader.key != releases.CloudRecoveryIdempotencyKey(j.req.OperationID) {
		j.Fatal("missing stable human recovery key")
	}
}

func (j *interruptedJourney) checkClosure(op releases.Operation) {
	if op.Status != releases.OperationAmbiguous || op.ActiveStage != "publication-decision" || op.CloudStep.TargetVerificationState != "passed" {
		j.Fatal("missing separate publication decision")
	}
	j.call(j.ResumeCloudVerification, 412)
	j.call(j.CloseUnapprovedCloudRelease, 401)
	j.WithAuthorization(func(context.Context) error { return nil })
	closed := j.call(j.CloseUnapprovedCloudRelease, 200)
	if closed.CloudStep.PublicationClosure.CurrentEvidenceDigest != j.refreshed {
		j.Fatal("missing refreshed evidence after closure")
	}
}

func (j *interruptedJourney) checkEffects() {
	release, err := j.repo.Get(j.Context(), j.req.ReleaseID)
	if err != nil || release.Status != releases.StatusFailed || release.PublishedAt != nil {
		j.Fatal("unexpected publication")
	}
	original, err := j.repo.GetReview(j.Context(), j.req.ReadinessReviewKey)
	if err != nil || original.Binding.EvidenceSetDigest != j.original {
		j.Fatal("modified original approval")
	}
	if active, err := j.repo.ListActiveOperations(j.Context()); err != nil || len(active) != 0 {
		j.Fatal("operation still blocks profile")
	}
}

func (j *interruptedJourney) checkCalls(failed bool, reads int) {
	expected := 2
	if failed {
		expected = 1
	}
	if j.owner.deploys != 1 || j.owner.checks != expected || len(j.journey.created) != 1 || j.journey.waitCalls != 1 || j.journey.getCalls != reads {
		j.Fatal("duplicate deployment, journey or wait")
	}
}
