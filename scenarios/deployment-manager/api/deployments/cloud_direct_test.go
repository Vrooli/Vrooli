package deployments

import (
	"context"
	"reflect"
	"strings"
	"testing"
	"time"

	"deployment-manager/releases"
	validationv1 "github.com/vrooli/vrooli/packages/proto/gen/go/test-genie/v1/validation"
)

// Mirror execute/update: a signed activation and passing owner evidence,
// with no publication for this exact operation. A prior release must never
// supply the missing rollback authorization.
func failedDirect(t *testing.T, provision, health bool) *interruptedJourney {
	t.Helper()
	j := &interruptedJourney{T: t, original: "evidence"}
	j.db, j.repo = publicationLedger(t)
	if !provision {
		publishCloudRelease(t, j.repo, "prior", "east", true, releases.StatusPublished)
	}
	orch, journey, req := cloudPublicationFixture(t, j.repo, "second", "east", provision)
	j.owner = orch.cloudClient.(*publicationOwner)
	j.owner.receipt.Publication = nil
	j.journey, j.req = journey, req
	j.reader = &publicationRecoveryReader{Orchestrator: orch}
	journey.waitState = validationv1.ReceiptState_RECEIPT_STATE_FAILED
	if health {
		orch.cloudClient = closureService{j.owner, false}
	}
	got, err := orch.RunDeploy(t.Context(), req)
	if err != nil || got == nil || got.Status != releases.StatusFailed {
		t.Fatalf("failed activation %+v, %v", got, err)
	}
	if err := j.repo.UpdateOperation(t.Context(), req.OperationID, releases.OperationFailed, "orchestrate", "verification failed"); err != nil {
		t.Fatal(err)
	}
	allow := func(context.Context) error { return nil }
	j.Handler = releases.NewHandler(j.repo, nil, nil, j.reader, nil).WithIdentityRepository(j.repo).WithReadAuthorization(allow).WithExecutionAuthorization(allow)
	j.WithActorResolver(func(context.Context) (string, error) { return "operator", nil })
	j.WithReadinessPromoter(func(context.Context, string, time.Time) error { t.Fatal("failure promoted"); return nil })
	j.current = &releases.ReadinessApproval{Key: req.ReadinessReviewKey, ProfileID: req.ProfileID, CandidateCommit: req.GitCommitHash, ArtifactDigest: req.ArtifactDigest, CandidateID: req.CandidateID, DestinationRevisionID: req.DestinationRevisionID, AuthorizationEpoch: req.AuthorizationEpoch, Targets: req.Platforms, Channel: req.Channel, Status: "blocked", EvidenceSetDigest: j.original, PolicyDigest: "sha256:policy"}
	j.WithClosureEvidenceLookup(func(context.Context, string) (*releases.ReadinessApproval, error) { return j.current, nil })
	return j
}

func TestDirectActivationFailurePreservesServingEvidence(t *testing.T) {
	for _, tc := range []struct {
		name              string
		provision, health bool
	}{
		{"first order", true, false}, {"update", false, false}, {"service check", false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			j := failedDirect(t, tc.provision, tc.health)
			before := j.directStanding("failed", 0)
			want := "target_journey"
			if tc.health {
				want = "cloud_health"
			}
			if before.CloudRecoveryHandoff.FailureKind != want || before.CloudRecoveryHandoff.EvidenceSHA256 == "" {
				t.Fatal("lost failure evidence")
			}
			j.closeDirect(before)
			if !tc.provision {
				prev, err := j.repo.Get(j.Context(), "prior")
				if err != nil || prev.Status != releases.StatusPublished {
					t.Fatal("superseded an earlier publication")
				}
			}
			if j.owner.deploys != 1 || j.owner.checks != 2 {
				t.Fatal("duplicated an effect")
			}
		})
	}
}

func (j *interruptedJourney) directStanding(status string, active int) releases.Operation {
	j.Helper()
	before := j.call(j.GetOperation, 200)
	handoff := before.CloudRecoveryHandoff
	if before.Status != status || handoff == nil || handoff.State != "direct_activation" || handoff.RecoveryKey+handoff.LastGoodReleaseDigest+handoff.ReviewRef != "" {
		j.Fatalf("incorrect rollback offer %+v", handoff)
	}
	j.call(j.ReconcileCloudRecoveryOperation, 409)
	after := j.call(j.GetOperation, 200)
	if !reflect.DeepEqual(before, after) || j.reader.calls != 0 {
		j.Fatal("refused lookup contacted the owner or changed the operation")
	}
	if rows, err := j.repo.ListActiveOperations(j.Context()); err != nil || len(rows) != active {
		j.Fatal("changed profile availability")
	}
	return after
}

func (j *interruptedJourney) closeDirect(before releases.Operation) {
	j.Helper()
	j.call(j.CloseUnapprovedCloudRelease, 401)
	j.WithAuthorization(func(context.Context) error { return nil })
	closed := j.call(j.CloseUnapprovedCloudRelease, 200)
	if closed.Status != releases.OperationFailed || closed.CloudRecoveryHandoff != nil || closed.CloudStep.State != "closed_direct" || closed.CloudStep.RecoveryState != "" {
		j.Fatalf("incorrect closure %+v", closed)
	}
	j.assertClosureObservation(closed.CloudStep, before.CloudStep.TargetVerificationState)
	if string(closed.CloudStep.TargetVerificationReceipt) != string(before.CloudStep.TargetVerificationReceipt) || string(closed.CloudStep.VerificationReceipt) != string(before.CloudStep.VerificationReceipt) {
		j.Fatal("rewrote original evidence")
	}
	j.call(j.ReconcileCloudRecoveryOperation, 409)
	j.call(j.CloseUnapprovedCloudRelease, 409)
	j.call(j.ResumeCloudVerification, 409)
	j.checkEffects()
	request := j.req
	if request.CloudAcquireCompute {
		rev := releases.CloudDestinationRevision("profile-1", "web-console", "staging", "east", request.CloudTargetID, "staging.vrooli.com")
		record, err := j.repo.RegisterDestinationRevision(j.Context(), rev)
		if err != nil {
			j.Fatal(err)
		}
		request.DestinationRevisionID = record.ID
	}
	assertClosedCloudPredecessor(j.T, j.repo, request)
}

func TestDirectActivationInterruptedLookup(t *testing.T) {
	for _, tc := range []struct{ name, release, state string }{
		{"legacy lookup", "failed", "identity_unavailable"},
		{"interrupted failure", "ambiguous", "awaiting_human_recovery"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			j := failedDirect(t, false, false)
			if _, err := j.db.Exec("UPDATE releases SET status=? WHERE id=?", tc.release, j.req.ReleaseID); err != nil {
				t.Fatal(err)
			}
			j.markInterruptedLookup(tc.state)
			before := j.directStanding("ambiguous", 1)
			j.current.EvidenceSetDigest = "refreshed"
			j.closeDirect(before)
		})
	}
}

type missingHealthResponse struct{ *publicationOwner }

func (missingHealthResponse) CheckDeploymentHealth(context.Context, DeploymentHealthRequest) (*CloudHealthResult, error) {
	return nil, nil
}

func TestDirectActivationMissingHealthReplyCanResume(t *testing.T) {
	_, repo := publicationLedger(t)
	orch, journey, req := cloudPublicationFixture(t, repo, "service-no-reply", "east", false)
	owner := orch.cloudClient.(*publicationOwner)
	owner.receipt.Publication = nil
	orch.cloudClient = missingHealthResponse{owner}
	got, err := orch.RunDeploy(t.Context(), req)
	if err != nil || got == nil || got.Status != releases.StatusAmbiguous {
		t.Fatalf("missing health reply %+v %v", got, err)
	}
	step, err := repo.GetCloudStep(t.Context(), req.OperationID)
	if err != nil || step == nil || !step.CanResumeVerification() || step.RecoveryState != "" || len(journey.created) != 0 {
		t.Fatal("missing health reply was treated as a failed verification")
	}
}

func TestDirectActivationChangedReviewAndInterruptedClosure(t *testing.T) {
	j := interruptJourney(t, true, func(j *interruptedJourney) { j.owner.receipt.Publication = nil })
	j.journey.getReceipt = j.receipt(validationv1.ReceiptState_RECEIPT_STATE_SUCCEEDED)
	j.checkClosure(j.call(j.ResumeCloudVerification, 200))
	closed := j.call(j.GetOperation, 200)
	if closed.CloudStep.State != "closed_direct" || closed.CloudRecoveryHandoff != nil {
		t.Fatal("offered governed recovery without a publication")
	}
	// Restore an older decision followed by a local recovery lookup refusal.
	if _, err := j.db.Exec(`UPDATE release_operation_cloud_steps SET state='recovery_decision_required',
		recovery_idempotency_key=? WHERE operation_id=?`, releases.CloudRecoveryIdempotencyKey(j.req.OperationID), j.req.OperationID); err != nil {
		t.Fatal(err)
	}
	j.markInterruptedLookup("identity_unavailable")
	j.directStanding("ambiguous", 1)
	restored := j.call(j.CloseUnapprovedCloudRelease, 200)
	if !reflect.DeepEqual(restored.CloudStep.PublicationClosure, closed.CloudStep.PublicationClosure) || restored.CloudStep.State != "closed_direct" {
		t.Fatal("repair lost the original decision")
	}
	j.checkEffects()
}

func (j *interruptedJourney) markInterruptedLookup(state string) {
	j.Helper()
	if _, err := j.db.Exec("UPDATE release_operation_cloud_steps SET recovery_state=? WHERE operation_id=?", state, j.req.OperationID); err != nil {
		j.Fatal(err)
	}
	if err := j.repo.UpdateOperation(j.Context(), j.req.OperationID, releases.OperationAmbiguous, "recovery_"+state, "old lookup"); err != nil {
		j.Fatal(err)
	}
}

func TestDirectActivationClosureRejectsUncertainRecovery(t *testing.T) {
	for name, change := range map[string]string{
		"attached":          "recovery_owner_operation_id='owner'",
		"preview":           "recovery_preview_ref='owner-preview'",
		"uncertain":         "recovery_state='readback_unavailable'",
		"foreign key":       "recovery_idempotency_key='elsewhere'",
		"unbound journey":   "target_verification_request_digest=''",
		"changed operation": "owner_operation_id='other'",
		"pending recovery":  "recovery_target_verification_key='from-owner'",
	} {
		t.Run(name, func(t *testing.T) {
			j := failedDirect(t, false, false)
			if _, err := j.db.Exec("UPDATE release_operation_cloud_steps SET "+change+" WHERE operation_id=?", j.req.OperationID); err != nil {
				t.Fatal(err)
			}
			j.WithAuthorization(func(context.Context) error { return nil })
			op := j.call(j.GetOperation, 200)
			if op.CloudRecoveryHandoff.State != "handoff_incomplete" {
				t.Fatal("offered unsupported action")
			}
			j.call(j.CloseUnapprovedCloudRelease, 409)
			j.call(j.ReconcileCloudRecoveryOperation, 409)
			if j.reader.calls != 0 || j.owner.checks != 1 {
				t.Fatal("contacted owner on mismatched evidence")
			}
		})
	}
}

func TestDirectActivationClosureRequiresCurrentBundleAndFence(t *testing.T) {
	j := failedDirect(t, false, false)
	j.WithAuthorization(func(context.Context) error { return nil })
	j.owner.receipt.BundleSHA256 = strings.Repeat("f", 64)
	j.call(j.CloseUnapprovedCloudRelease, 409)
	j.owner.receipt.BundleSHA256 = j.req.CloudBundleSHA256
	if _, err := j.db.Exec(`CREATE TRIGGER expire_closure AFTER UPDATE ON release_operation_cloud_steps BEGIN
	UPDATE release_operation_leases SET lease_until=datetime('now','-1 hour') WHERE operation_id=NEW.operation_id; END`); err != nil {
		t.Fatal(err)
	}
	j.call(j.CloseUnapprovedCloudRelease, 409)
	if op := j.directStanding("failed", 0); op.CloudStep.PublicationClosure != nil {
		t.Fatal("partial write survived fence loss")
	}
}
