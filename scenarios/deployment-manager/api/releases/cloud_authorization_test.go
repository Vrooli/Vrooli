package releases

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestQueuedComputeRequiresCurrentReleaseApproval(t *testing.T) {
	for _, tc := range []struct {
		name, stage string
		acquired    int
	}{
		{"stale at restart", "acquire-unsent", 0},
		{"revoked after acquisition", "cloud_admission", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			db, repo := newAcquireSQLRepo(t)
			defer db.Close()
			req := acquireDeployRequest()
			req.Channel, req.GitCommitHash, req.ArtifactDigest = "stable", "commit-1", "sha256:approved"
			req.AuthorizationEpoch, req.CandidateID, req.DestinationRevisionID, req.ReadinessReviewKey = 1, "candidate", "destination", "review"
			seedAcquireOperation(t, ctx, repo, req)
			if _, err := db.Exec("UPDATE releases SET artifact_digest=?,candidate_id=?,destination_revision_id=?,readiness_review_key=? WHERE id=?", req.ArtifactDigest, req.CandidateID, req.DestinationRevisionID, req.ReadinessReviewKey, req.ReleaseID); err != nil {
				t.Fatal(err)
			}
			acq := &acquireFixture{repo: repo, result: fixtureAcquireResult(req)}
			enroll := &enrollFixture{repo: repo, result: fixtureEnrollmentResult("ready")}
			orch := &acquireOrchestrator{repo: repo}
			now := time.Now().UTC()
			checks := 0
			lookup := func(_ context.Context, key string) (*ReadinessApproval, error) {
				checks++
				if key != req.ReadinessReviewKey {
					t.Fatalf("readiness key %q", key)
				}
				review := &ReadinessApproval{Key: key, ProfileID: req.ProfileID, Channel: req.Channel, CandidateCommit: req.GitCommitHash, ArtifactDigest: req.ArtifactDigest, CandidateID: req.CandidateID, DestinationRevisionID: req.DestinationRevisionID, AuthorizationEpoch: req.AuthorizationEpoch, Status: "approved", ApprovedAt: &now}
				if acq.calls >= tc.acquired {
					review.Status = "stale"
				}
				return review, nil
			}
			h := NewHandler(repo, nil, nil, orch, nil).WithDurableOperations(true).WithReadinessLookup(lookup).
				WithCloudComputeAcquirer(acq).WithCloudComputeEnroller(enroll).WithCloudComputeAdmissionVerifier(alwaysCloudAdmission{})
			op, err := repo.GetOperation(ctx, operationIDForRelease(req.ReleaseID))
			if err != nil || op.Status != OperationQueued {
				t.Fatalf("queue: %v %v", op, err)
			}
			queued, err := deployRequestFromSnapshot(op.RequestSnapshot, h.releaseAuthorizationCheck(op.ReleaseID))
			if err != nil {
				t.Fatal(err)
			}
			h.executeRelease(ctx, op.ID, queued.ReleaseID, queued.ReadinessReviewKey, queued)
			op, err = repo.GetOperation(ctx, op.ID)
			if err != nil {
				t.Fatal(err)
			}
			if checks == 0 || acq.calls != tc.acquired || enroll.calls != 0 || orch.calls != 0 || op.Status != OperationFailed || op.ActiveStage != tc.stage || !strings.Contains(op.Error, "readiness is no longer current") {
				t.Fatalf("checks=%d acquired=%d enroll=%d deploy=%d status=%s stage=%s err=%s", checks, acq.calls, enroll.calls, orch.calls, op.Status, op.ActiveStage, op.Error)
			}
			saved, err := deployRequestFromSnapshot(op.RequestSnapshot, nil)
			if err != nil {
				t.Fatal(err)
			}
			if tc.acquired == 1 && (saved.CloudAcquireReceipt == nil || saved.CloudComputeManagerInstanceID != "cm-fixture-1" || !op.resumesAcquisition(saved)) {
				t.Fatal("authorized acquisition is no longer recoverable")
			}
		})
	}
}
