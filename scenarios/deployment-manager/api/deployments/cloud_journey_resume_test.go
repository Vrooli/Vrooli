package deployments

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	reviewdb "deployment-manager/internal/readiness"
	"deployment-manager/releases"

	"github.com/gorilla/mux"
	validationv1 "github.com/vrooli/vrooli/packages/proto/gen/go/test-genie/v1/validation"
)

// Simulate losing the worker after a local deployment fixture times out in Test Genie.
// Resume through the HTTP surface with a new repository over the same ledger.
func TestResumeStandaloneCloudJourney(t *testing.T) {
	for _, tc := range []struct {
		name                                      string
		provision, failed, approvalLapses, legacy bool
	}{
		{name: "update"},
		{name: "new server", provision: true},
		{name: "customer journey failed", failed: true},
		{name: "failure saved before recovery handoff", failed: true, legacy: true},
		{name: "review lapses during journey", approvalLapses: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := t.Context()
			db, repo := publicationLedger(t)
			if !tc.provision {
				publishCloudRelease(t, repo, "previous", "east", false, releases.StatusPublished)
			}
			orch, journey, req := cloudPublicationFixture(t, repo, "timed-out", "east", tc.provision)
			owner := orch.cloudClient.(*publicationOwner)
			if tc.failed {
				owner.receipt.Publication.PredecessorReleaseDigest = strings.Repeat("d", 64)
			}
			journey.timedOut = true
			journey.waitState = validationv1.ReceiptState_RECEIPT_STATE_RUNNING
			result, err := orch.RunDeploy(ctx, req)
			if err != nil || result == nil || result.Status != releases.StatusAmbiguous || len(journey.created) != 1 || journey.waitCalls != 1 {
				t.Fatalf("first deployment result=%+v err=%v", result, err)
			}
			stage := "reconcile"
			if tc.provision {
				stage = "acquire-reconcile" // A restart can leave this label on a provisioned server.
			}
			if err := repo.UpdateOperation(ctx, req.OperationID, releases.OperationAmbiguous, stage, "waiting for Test Genie"); err != nil {
				t.Fatal(err)
			}
			repo = releases.NewSQLRepository(db)
			orch.releasesRepo, orch.releaseIdentity = repo, repo
			reader := &publicationRecoveryReader{Orchestrator: orch}
			terminal := validationv1.ReceiptState_RECEIPT_STATE_SUCCEEDED
			if tc.failed {
				terminal = validationv1.ReceiptState_RECEIPT_STATE_FAILED
			}
			journey.timedOut = false
			journey.getReceipt = terminalTargetReceipt(journey.created[0], journey.createReceipt.GetReceiptId(), terminal)
			allow := func(context.Context) error { return nil }
			handler := releases.NewHandler(repo, nil, nil, reader, nil).WithExecutionAuthorization(allow).WithReadAuthorization(allow).WithIdentityRepository(repo)
			if _, err := db.Exec(`INSERT INTO readiness_reviews(review_key,scenario,profile_id,candidate_commit,artifact_digest,targets_json,channel,policy_version,status,comparison_mode,created_at,updated_at,approved_at)
              SELECT readiness_review_key,'web-console',profile_id,git_commit_hash,artifact_digest,'["linux-x64"]',channel,4,'approved','first_release',CURRENT_TIMESTAMP,CURRENT_TIMESTAMP,CURRENT_TIMESTAMP FROM releases WHERE id='timed-out';
              INSERT INTO readiness_review_release_bindings(review_key,candidate_id,destination_revision_id,authorization_epoch,created_at)
              SELECT readiness_review_key,candidate_id,destination_revision_id,authorization_epoch,CURRENT_TIMESTAMP FROM releases WHERE id='timed-out'`); err != nil {
				t.Fatal(err)
			}
			reviewRepo := reviewdb.NewSQLRepository(db, "sqlite")
			approved, expire := false, tc.approvalLapses
			now := time.Now().UTC()
			handler.WithReadinessLookup(func(_ context.Context, key string) (*releases.ReadinessApproval, error) {
				if key != req.ReadinessReviewKey || !approved || (expire && journey.getCalls > 0) {
					return nil, nil
				}
				return &releases.ReadinessApproval{Key: key, Scenario: "web-console", ProfileID: req.ProfileID, CandidateCommit: req.GitCommitHash, ArtifactDigest: req.ArtifactDigest, CandidateID: req.CandidateID, DestinationRevisionID: req.DestinationRevisionID, AuthorizationEpoch: req.AuthorizationEpoch, Targets: req.Platforms, Channel: req.Channel, Status: "approved", ApprovedAt: &now, EvidenceSetDigest: "evidence", PolicyDigest: "sha256:policy"}, nil
			})
			promoted := 0
			handler.WithReadinessPromoter(func(ctx context.Context, key string, at time.Time) error {
				promoted++
				var held int
				err := db.QueryRow("SELECT COUNT(*) FROM release_operation_leases WHERE operation_id=? AND lease_until>CURRENT_TIMESTAMP", req.OperationID).Scan(&held)
				if err != nil || held != 1 || key != req.ReadinessReviewKey {
					t.Fatalf("promotion without lease or wrong review %d %s %v", held, key, err)
				}
				if err := releases.VerifyCloudPublication(ctx, repo, req.ReleaseID); err != nil {
					t.Fatal(err)
				}
				return reviewRepo.MarkPromoted(ctx, key, at)
			})
			call := func(fn http.HandlerFunc, want int) releases.Operation {
				t.Helper()
				r := mux.SetURLVars(httptest.NewRequest(http.MethodPost, "/", nil), map[string]string{"operation_id": req.OperationID})
				w := httptest.NewRecorder()
				fn(w, r)
				var op releases.Operation
				if w.Code != want || (want == 200 && json.Unmarshal(w.Body.Bytes(), &op) != nil) {
					t.Fatalf("want HTTP %d, got %d %s", want, w.Code, w.Body.String())
				}
				return op
			}
			initial := call(handler.GetOperation, 200)
			if initial.CloudStep == nil || !initial.CloudStep.CanResumeVerification() || initial.CloudStep.VerificationState != "passed" {
				t.Fatal("saved unfinished journey unavailable")
			}
			call(handler.ResumeCloudOperation, 409)
			handler.WithExecutionAuthorization(nil)
			call(handler.ResumeCloudVerification, 401)
			handler.WithExecutionAuthorization(allow)
			approved = true
			other, ok, err := repo.AcquireOperationLease(ctx, req.OperationID, "another", time.Minute)
			if err != nil || !ok {
				t.Fatal(err)
			}
			call(handler.ResumeCloudVerification, 409)
			if err := repo.ReleaseOperationLease(ctx, other); err != nil {
				t.Fatal(err)
			}
			if journey.getCalls != 0 {
				t.Fatal("checked Test Genie before obtaining caller authority and ownership")
			}
			if tc.legacy {
				// The old handler saved the failed receipt without attaching the
				// recovery handoff. Reproduce exactly that persisted interruption.
				if failed, err := orch.ResumeCloudVerification(ctx, req); err == nil || failed == nil || failed.TargetVerificationState != "failed" {
					t.Fatalf("missing terminal failure before interruption: %v", err)
				}
				if _, err := db.Exec(`UPDATE release_operation_cloud_steps SET state='verification_passed',
					recovery_idempotency_key=NULL, recovery_state=NULL, recovery_reason=NULL WHERE operation_id=?`, req.OperationID); err != nil {
					t.Fatal(err)
				}
			}
			if tc.approvalLapses {
				call(handler.ResumeCloudVerification, 409)
				saved := call(handler.GetOperation, 200)
				row, err := repo.Get(ctx, req.ReleaseID)
				if err != nil || saved.Status != releases.OperationAmbiguous || row.Status != releases.StatusAmbiguous || saved.CloudStep.TargetVerificationState != "passed" || promoted != 0 {
					t.Fatalf("unexpected publication without current approval op=%+v row=%+v err=%v", saved, row, err)
				}
				expire = false
			}
			resumed := call(handler.ResumeCloudVerification, 200)
			op := call(handler.GetOperation, 200)
			row, err := repo.Get(ctx, req.ReleaseID)
			if err != nil || row == nil || op.CloudStep == nil || resumed.Status != op.Status || op.CloudStep.CanResumeVerification() {
				t.Fatalf("resume did not persist a terminal journey %+v %v", op, err)
			}
			step := op.CloudStep
			var reviewStatus string
			if err := db.QueryRow("SELECT status FROM readiness_reviews WHERE review_key=?", req.ReadinessReviewKey).Scan(&reviewStatus); err != nil {
				t.Fatal(err)
			}
			wantPrevious := releases.StatusSuperseded
			if tc.failed {
				wantPrevious = releases.StatusPublished
				key := releases.CloudRecoveryIdempotencyKey(req.OperationID)
				if op.Status != releases.OperationFailed || row.Status != releases.StatusFailed || step.State != "recovery_decision_required" || step.TargetVerificationState != "failed" || step.RecoveryState != "awaiting_human_recovery" || promoted != 0 || reviewStatus != "approved" {
					t.Fatalf("failed journey did not close %+v release=%s step=%s journey=%s", op, row.Status, step.State, step.TargetVerificationState)
				}
				for _, h := range []*releases.CloudRecoveryHandoff{resumed.CloudRecoveryHandoff, op.CloudRecoveryHandoff} {
					if h == nil || h.FailureKind != "target_journey" || h.RecoveryKey != key || h.Available || h.State != "awaiting_human_decision" {
						t.Fatalf("wrong recovery handoff %+v", h)
					}
				}
				call(handler.ReconcileCloudRecoveryOperation, 200)
				if reader.calls != 1 || reader.deployment != "east" || reader.key != key {
					t.Fatal("readback did not use the saved recovery identity")
				}
			} else if op.Status != releases.OperationComplete || row.Status != releases.StatusPublished || step.State != "downstream_started" || step.TargetVerificationState != "passed" || op.CloudRecoveryHandoff != nil || promoted != 1 || reviewStatus != "promoted" {
				t.Fatalf("publication did not close %+v release=%s step=%s journey=%s promoted=%d", op, row.Status, step.State, step.TargetVerificationState, promoted)
			}
			if !tc.provision {
				previous, err := repo.Get(ctx, "previous")
				if err != nil || previous.Status != wantPrevious {
					t.Fatalf("unexpected retirement of predecessor %+v err=%v", previous, err)
				}
			}
			if active, err := repo.ListActiveOperations(ctx); err != nil || len(active) != 0 {
				t.Fatalf("blocked future launches %+v %v", active, err)
			}
			call(handler.ResumeCloudVerification, 409)
			call(handler.ResumeCloudOperation, 409)
			if owner.deploys != 1 || owner.checks != 1 || len(journey.created) != 1 || journey.getCalls != 1 || journey.getReceiptID != journey.createReceipt.GetReceiptId() || journey.waitCalls != 1 {
				t.Fatalf("duplicate effect deploy=%d health=%d create=%d wait=%d read=%d", owner.deploys, owner.checks, len(journey.created), journey.waitCalls, journey.getCalls)
			}
			t.Logf("operation=%s release=%s review=%s journey=%s recovery=%s", op.Status, row.Status, reviewStatus, step.TargetVerificationState, step.RecoveryState)
		})
	}
}
