package reviewjobs

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	stageflow "git-control-tower/internal/reviewjobs/concurrencyflow/stagedispatch/flow/generated"
	claimflow "git-control-tower/internal/reviewjobs/concurrencyflow/startclaim/flow/generated"
)

// These owner traces use SQLite and fake durable job rows only. They never call
// Git, provider, or index mutation adapters.
func TestStartClaimTakeoverProductObservationReplay(t *testing.T) {
	ctx := context.Background()
	store, db := queueStore(t)
	const repo, tailID, selectionID, digest = "repo", "tail", "selection", "snapshot"
	_, revision, err := store.PrependCapturedCommitHead(ctx, WorktreeQueueEntry{
		ID: "head", RepositoryID: repo, SnapshotDigest: "head-digest", Paths: []string{"head.go"},
		RequestKey: "head-capture", State: WorktreeQueueStaged, SelectionID: "head-selection", SelectionSource: 1,
		SelectionPayload: `{"snapshot":{"captured_at":"now","digest":"head-digest"},"captured_worktree":{"head.go":{"After":"YQ=="}}}`,
	})
	if err != nil {
		t.Fatal(err)
	}
	tail, revision, err := store.EnqueueCapturedSelection(ctx, WorktreeQueueEntry{
		ID: tailID, RepositoryID: repo, SnapshotDigest: digest, Paths: []string{"tail.go"},
		RequestKey: "capture", State: WorktreeQueueQueued, SelectionID: selectionID,
		SelectionSource: 1, SelectionPayload: `{"snapshot":{"captured_at":"now","digest":"snapshot"},"captured_worktree":{"tail.go":{"After":"YQ=="}}}`,
	})
	if err != nil {
		t.Fatal(err)
	}
	observations := make([]claimflow.ProductObservation, 0, 9)
	observe := func() {
		t.Helper()
		queue, err := store.ListWorktreeQueue(ctx, repo)
		if err != nil {
			t.Fatal(err)
		}
		var headState WorktreeQueueState
		var tailState WorktreeQueueState
		var tailJobID string
		for _, item := range queue.Entries {
			switch item.ID {
			case "head":
				headState = item.State
			case tailID:
				tailState, tailJobID = item.State, item.JobID
			}
		}
		if headState == 0 {
			if err := db.QueryRowContext(ctx, `SELECT state FROM gct_worktree_suggestion_queue_entries WHERE repository_id=? AND id=?`, repo, "head").Scan(&headState); err != nil {
				t.Fatal(err)
			}
		}
		if tailState == 0 {
			if err := db.QueryRowContext(ctx, `SELECT state,job_id FROM gct_worktree_suggestion_queue_entries WHERE repository_id=? AND id=?`, repo, tailID).Scan(&tailState, &tailJobID); err != nil {
				t.Fatal(err)
			}
		}
		var claims int64
		var requestKey, claimedAt string
		err = db.QueryRowContext(ctx, `SELECT request_key,claimed_at FROM gct_worktree_suggestion_start_claims WHERE entry_id=?`, tailID).Scan(&requestKey, &claimedAt)
		if errors.Is(err, sql.ErrNoRows) {
			requestKey = ""
		} else if err != nil {
			t.Fatal(err)
		} else {
			claims = 1
		}
		var pending, queuedJobs int64
		if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM gct_worktree_suggestion_queue_entries WHERE repository_id=? AND state=?`, repo, WorktreeQueueCommitPending).Scan(&pending); err != nil {
			t.Fatal(err)
		}
		if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM gct_review_jobs WHERE repository_id=? AND state=?`, repo, Queued).Scan(&queuedJobs); err != nil {
			t.Fatal(err)
		}
		head := claimflow.ProductCommitHeadStaged
		if headState == WorktreeQueueCommitPending {
			head = claimflow.ProductCommitHeadCommitPending
		} else if headState == WorktreeQueueCommitted {
			head = claimflow.ProductCommitHeadCommitted
		}
		claim := claimflow.ProductStartClaimUnclaimed
		switch requestKey {
		case "start-one":
			parsed, e := time.Parse(time.RFC3339Nano, claimedAt)
			if e != nil {
				t.Fatal(e)
			}
			if time.Since(parsed) >= worktreeQueueStartClaimLease {
				claim = claimflow.ProductStartClaimExpiredOne
			} else {
				claim = claimflow.ProductStartClaimRequestOne
			}
		case "start-two":
			claim = claimflow.ProductStartClaimRequestTwo
		}
		queueJob := claimflow.ProductQueueJobNoJob
		if tailJobID != "" {
			queueJob = claimflow.ProductQueueJobJobAttached
			claim = claimflow.ProductStartClaimConsumed
		}
		observations = append(observations, claimflow.ProductObservation{State: claimflow.ProductState{CommitHead: head, QueueJob: queueJob, StartClaim: claim}, Effects: map[string]int64{"active_entries": int64(len(queue.Entries)), "commit_pending_entries": pending, "queued_jobs": queuedJobs, "start_claims": claims}})
	}
	if err = store.ClaimWorktreeSelectionStart(ctx, repo, tailID, selectionID, digest, "start-one"); err != nil {
		t.Fatal(err)
	}
	observe()
	if err = store.ClaimWorktreeSelectionStart(ctx, repo, tailID, selectionID, digest, "start-one"); err != nil {
		t.Fatalf("same-key resume: %v", err)
	}
	observe()
	if err = store.ClaimWorktreeSelectionStart(ctx, repo, tailID, selectionID, digest, "different-key"); !errors.Is(err, ErrQueueConflict) {
		t.Fatalf("different-key conflict = %v", err)
	}
	observe()
	if _, err = db.ExecContext(ctx, `UPDATE gct_worktree_suggestion_start_claims SET claimed_at=? WHERE entry_id=?`, time.Now().UTC().Add(-2*worktreeQueueStartClaimLease).Format(time.RFC3339Nano), tailID); err != nil {
		t.Fatal(err)
	}
	observe()
	if err = store.ClaimWorktreeSelectionStart(ctx, repo, tailID, selectionID, digest, "start-two"); err != nil {
		t.Fatalf("takeover after expiry: %v", err)
	}
	observe()
	stale := Job{ID: "stale-job", IdempotencyKey: "stale-job-key", InputDigest: "stale-digest", Operation: "staged-message", RepositoryID: repo, State: Queued}
	staleReplacement := tail
	staleReplacement.JobID, staleReplacement.RequestKey = stale.ID, "start-one"
	if _, _, _, err = store.CreateWorktreeJobAndReplaceQueueEntry(ctx, stale, tailID, revision, staleReplacement); !errors.Is(err, ErrQueueConflict) {
		t.Fatalf("stale generation job consume = %v", err)
	}
	observe()
	job := Job{ID: "current-job", IdempotencyKey: "current-job-key", InputDigest: "current-digest", Operation: "staged-message", RepositoryID: repo, State: Queued}
	replacement := tail
	replacement.JobID, replacement.RequestKey = job.ID, "start-two"
	if _, _, revision, err = store.CreateWorktreeJobAndReplaceQueueEntry(ctx, job, tailID, revision, replacement); err != nil {
		t.Fatalf("consume current claim and attach job: %v", err)
	}
	observe()
	queue, _, err := store.UpdateWorktreeQueueEntry(ctx, repo, "head", "head", revision, WorktreeQueueCommitPending, "")
	if err != nil {
		t.Fatal(err)
	}
	revision = queue.Revision
	observe()
	if _, _, err = store.RetireWorktreeQueueHead(ctx, repo, "head", revision, WorktreeQueueDispositionCommitted); err != nil {
		t.Fatal(err)
	}
	observe()
	claimflow.AssertProductTraceObservations(t, "sqlite_queue_claim_takeover_then_commit", observations)
}

func TestStageDispatchRecoveryFenceProductObservationReplay(t *testing.T) {
	ctx := context.Background()
	store, db := queueStore(t)
	entry, revision, err := store.EnqueueCapturedSelection(ctx, WorktreeQueueEntry{
		ID: "stage", RepositoryID: "repo", SnapshotDigest: "snapshot", Paths: []string{"file.go"},
		RequestKey: "capture", SelectionID: "selection", SelectionSource: 1,
		SelectionPayload:  `{"snapshot":{"captured_at":"now","digest":"snapshot"},"captured_worktree":{"file.go":{"After":"YQ=="}}}`,
		StageAuthorizedBy: "operator", State: WorktreeQueueQueued,
	})
	if err != nil {
		t.Fatal(err)
	}
	observations := make([]stageflow.ProductObservation, 0, 7)
	observe := func() {
		t.Helper()
		var state string
		var fence int64
		if err := db.QueryRowContext(ctx, `SELECT state,fence FROM gct_worktree_stage_dispatch_intents WHERE entry_id=?`, entry.ID).Scan(&state, &fence); err != nil {
			t.Fatal(err)
		}
		var jobID string
		if err := db.QueryRowContext(ctx, `SELECT job_id FROM gct_worktree_suggestion_queue_entries WHERE id=?`, entry.ID).Scan(&jobID); err != nil {
			t.Fatal(err)
		}
		stage := stageflow.ProductStageIntentAuthorized
		switch state {
		case "dispatching":
			if fence > 1 {
				stage = stageflow.ProductStageIntentDispatchTwo
			} else {
				stage = stageflow.ProductStageIntentDispatchOne
			}
		case "recovering":
			stage = stageflow.ProductStageIntentRecoveringOne
		case "retryable":
			stage = stageflow.ProductStageIntentRetryableOne
		case "settled":
			stage = stageflow.ProductStageIntentSettled
		default:
			if state != "authorized" {
				t.Fatalf("unexpected stage intent state %q", state)
			}
		}
		generation := stageflow.ProductStageGenerationNone
		if fence == 1 {
			generation = stageflow.ProductStageGenerationOne
		} else if fence >= 2 {
			generation = stageflow.ProductStageGenerationTwo
		}
		suggestion := stageflow.ProductSuggestionNotAttached
		attached := int64(0)
		if jobID != "" {
			suggestion, attached = stageflow.ProductSuggestionAttached, 1
		}
		stageValue := string(stage)
		authorized := int64(1)
		if stage == stageflow.ProductStageIntentSettled {
			authorized = 0
		}
		observations = append(observations, stageflow.ProductObservation{
			State: stageflow.ProductState{StageIntent: stage, Suggestion: suggestion, StageGeneration: generation},
			Effects: map[string]int64{
				"stage_authorized": authorized, "stage_dispatching": boolInt(stageValue == "dispatch_one" || stageValue == "dispatch_two"),
				"stage_fence": fence, "stage_generation": int64(generationIndex(generation)),
				"stage_intents":    boolInt(stage != stageflow.ProductStageIntentSettled),
				"stage_recovering": boolInt(stage == stageflow.ProductStageIntentRecoveringOne),
				"stage_retryable":  boolInt(stage == stageflow.ProductStageIntentRetryableOne),
				"stage_settled":    boolInt(stage == stageflow.ProductStageIntentSettled), "suggestion_attached": attached,
			},
		})
	}
	observe() // Queue insertion persists authorization before any suggestion job is attached.
	if err = store.ClaimWorktreeSelectionStart(ctx, entry.RepositoryID, entry.ID, entry.SelectionID, entry.SnapshotDigest, "suggestion-start"); err != nil {
		t.Fatal(err)
	}
	job := Job{ID: "suggestion-job", IdempotencyKey: "suggestion-job-key", InputDigest: "suggestion-digest", Operation: "staged-message", RepositoryID: entry.RepositoryID, State: Queued}
	replacement := entry
	replacement.JobID, replacement.RequestKey = job.ID, "suggestion-start"
	if _, _, _, err = store.CreateWorktreeJobAndReplaceQueueEntry(ctx, job, entry.ID, revision, replacement); err != nil {
		t.Fatalf("attach fake suggestion job: %v", err)
	}
	observe()
	pending, err := store.ListPendingWorktreeStageGrants(ctx, "", 20)
	if err != nil || len(pending) != 1 {
		t.Fatalf("authorized stage grant = %+v, %v", pending, err)
	}
	first, err := store.ClaimWorktreeStageDispatch(ctx, pending[0])
	if err != nil {
		t.Fatal(err)
	}
	observe()
	if _, err = db.ExecContext(ctx, `UPDATE gct_worktree_stage_dispatch_intents SET lease_until=? WHERE entry_id=?`, time.Now().UTC().Add(-time.Second).Format(time.RFC3339Nano), entry.ID); err != nil {
		t.Fatal(err)
	}
	if err = store.RecoverExpiredWorktreeStageDispatch(ctx, first); err != nil {
		t.Fatal(err)
	}
	observe()
	recovered, err := store.ListPendingWorktreeStageGrants(ctx, "", 20)
	if err != nil || len(recovered) != 1 {
		t.Fatalf("recovering stage grant = %+v, %v", recovered, err)
	}
	second, err := store.ClaimWorktreeStageDispatch(ctx, recovered[0])
	if err != nil {
		t.Fatal(err)
	}
	observe()
	if err = store.SettleWorktreeStageGrant(ctx, first, "", nil); !errors.Is(err, ErrQueueConflict) {
		t.Fatalf("stale generation settlement = %v", err)
	}
	observe()
	if err = store.SettleWorktreeStageGrant(ctx, second, "", nil); err != nil {
		t.Fatal(err)
	}
	observe()
	stageflow.AssertProductTraceObservations(t, "sqlite_stage_authorization_recovery_takeover", observations)
}

func TestStageDispatchFailureRetryProductObservationReplay(t *testing.T) {
	ctx := context.Background()
	store, db := queueStore(t)
	entry, _, err := store.EnqueueCapturedSelection(ctx, WorktreeQueueEntry{
		ID: "retry-stage", RepositoryID: "repo", SnapshotDigest: "snapshot", Paths: []string{"file.go"},
		RequestKey: "capture", SelectionID: "selection", SelectionSource: 1,
		SelectionPayload:  `{"snapshot":{"captured_at":"now","digest":"snapshot"},"captured_worktree":{"file.go":{"After":"YQ=="}}}`,
		StageAuthorizedBy: "operator", State: WorktreeQueueQueued,
	})
	if err != nil {
		t.Fatal(err)
	}
	observations := make([]stageflow.ProductObservation, 0, 5)
	observe := func() {
		t.Helper()
		var state string
		var fence int64
		if err := db.QueryRowContext(ctx, `SELECT state,fence FROM gct_worktree_stage_dispatch_intents WHERE entry_id=?`, entry.ID).Scan(&state, &fence); err != nil {
			t.Fatal(err)
		}
		stage := stageflow.ProductStageIntentAuthorized
		switch state {
		case "dispatching":
			if fence > 1 {
				stage = stageflow.ProductStageIntentDispatchTwo
			} else {
				stage = stageflow.ProductStageIntentDispatchOne
			}
		case "retryable":
			stage = stageflow.ProductStageIntentRetryableOne
		case "settled":
			stage = stageflow.ProductStageIntentSettled
		default:
			if state != "authorized" {
				t.Fatalf("unexpected stage intent state %q", state)
			}
		}
		generation := stageflow.ProductStageGenerationNone
		if fence == 1 {
			generation = stageflow.ProductStageGenerationOne
		} else if fence >= 2 {
			generation = stageflow.ProductStageGenerationTwo
		}
		authorized := int64(1)
		if stage == stageflow.ProductStageIntentSettled {
			authorized = 0
		}
		observations = append(observations, stageflow.ProductObservation{State: stageflow.ProductState{StageIntent: stage, Suggestion: stageflow.ProductSuggestionNotAttached, StageGeneration: generation}, Effects: map[string]int64{
			"stage_authorized": authorized, "stage_dispatching": boolInt(stage == stageflow.ProductStageIntentDispatchOne || stage == stageflow.ProductStageIntentDispatchTwo), "stage_fence": fence, "stage_generation": int64(generationIndex(generation)), "stage_intents": boolInt(stage != stageflow.ProductStageIntentSettled), "stage_recovering": 0, "stage_retryable": boolInt(stage == stageflow.ProductStageIntentRetryableOne), "stage_settled": boolInt(stage == stageflow.ProductStageIntentSettled), "suggestion_attached": 0,
		}})
	}
	observe()
	pending, err := store.ListPendingWorktreeStageGrants(ctx, "", 20)
	if err != nil || len(pending) != 1 {
		t.Fatalf("authorized stage grant = %+v, %v", pending, err)
	}
	first, err := store.ClaimWorktreeStageDispatch(ctx, pending[0])
	if err != nil {
		t.Fatal(err)
	}
	observe()
	if err = store.FailWorktreeStageDispatch(ctx, first, "fake adapter failure"); err != nil {
		t.Fatal(err)
	}
	observe()
	retry, err := store.ListPendingWorktreeStageGrants(ctx, "", 20)
	if err != nil || len(retry) != 1 {
		t.Fatalf("retryable stage grant = %+v, %v", retry, err)
	}
	second, err := store.ClaimWorktreeStageDispatch(ctx, retry[0])
	if err != nil {
		t.Fatal(err)
	}
	observe()
	if err = store.SettleWorktreeStageGrant(ctx, second, "", nil); err != nil {
		t.Fatal(err)
	}
	observe()
	stageflow.AssertProductTraceObservations(t, "sqlite_stage_failure_retry", observations)
}

func boolInt(value bool) int64 {
	if value {
		return 1
	}
	return 0
}

func generationIndex(value stageflow.StageGeneration) int {
	switch value {
	case stageflow.ProductStageGenerationOne:
		return 1
	case stageflow.ProductStageGenerationTwo:
		return 2
	default:
		return 0
	}
}
