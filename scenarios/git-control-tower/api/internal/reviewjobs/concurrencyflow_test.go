package reviewjobs

import (
	"context"
	"testing"

	concurrencyflow "git-control-tower/internal/reviewjobs/concurrencyflow/flow/generated"
)

// This owner observation deliberately uses only the SQLite queue store. The
// formal trace checks that a tail suggestion claim remains independent from
// reservation and retirement of the current commit head.
func TestQueueConcurrencyProductObservationReplay(t *testing.T) {
	ctx := context.Background()
	store, db := queueStore(t)
	const repo = "repo"
	_, revision, err := store.PrependCapturedCommitHead(ctx, WorktreeQueueEntry{
		ID: "commit-head", RepositoryID: repo, SnapshotDigest: "head-digest",
		Paths: []string{"head.go"}, RequestKey: "capture-head", State: WorktreeQueueStaged,
		SelectionID: "head-selection", SelectionPayload: `{"snapshot":"head"}`,
	})
	if err != nil {
		t.Fatal(err)
	}

	observations := make([]concurrencyflow.ProductObservation, 0, 5)
	observe := func() {
		t.Helper()
		queue, err := store.ListWorktreeQueue(ctx, repo)
		if err != nil {
			t.Fatal(err)
		}
		var headState, tailState WorktreeQueueState
		var tailJobID string
		for _, entry := range queue.Entries {
			switch entry.ID {
			case "commit-head":
				headState = entry.State
			case "suggestion-tail":
				tailState = entry.State
				tailJobID = entry.JobID
			}
		}
		// Retired entries leave the active projection, so read the persisted
		// terminal state directly to preserve the complete product tuple.
		if headState == 0 {
			if err := db.QueryRowContext(ctx, `SELECT state FROM gct_worktree_suggestion_queue_entries WHERE repository_id=? AND id=?`, repo, "commit-head").Scan(&headState); err != nil {
				t.Fatal(err)
			}
		}
		var claims int64
		if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM gct_worktree_suggestion_start_claims WHERE entry_id=?`, "suggestion-tail").Scan(&claims); err != nil {
			t.Fatal(err)
		}
		var pending int64
		if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM gct_worktree_suggestion_queue_entries WHERE repository_id=? AND state=?`, repo, WorktreeQueueCommitPending).Scan(&pending); err != nil {
			t.Fatal(err)
		}
		var queuedJobs int64
		if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM gct_review_jobs WHERE repository_id=? AND state=?`, repo, Queued).Scan(&queuedJobs); err != nil {
			t.Fatal(err)
		}
		head := concurrencyflow.ProductCommitHeadStaged
		if headState == WorktreeQueueCommitPending {
			head = concurrencyflow.ProductCommitHeadCommitPending
		} else if headState == WorktreeQueueCommitted {
			head = concurrencyflow.ProductCommitHeadCommitted
		}
		tail := concurrencyflow.ProductQueuedTailAbsent
		if tailState == WorktreeQueueQueued {
			tail = concurrencyflow.ProductQueuedTailQueued
		} else if tailState == WorktreeQueueCommitPending {
			tail = concurrencyflow.ProductQueuedTailCommitPending
		}
		suggestion := concurrencyflow.ProductSuggestionIdle
		if claims > 0 {
			suggestion = concurrencyflow.ProductSuggestionAdmitting
		} else if tailJobID != "" {
			suggestion = concurrencyflow.ProductSuggestionJobQueued
		}
		observations = append(observations, concurrencyflow.ProductObservation{
			State: concurrencyflow.ProductState{CommitHead: head, QueuedTail: tail, Suggestion: suggestion},
			Effects: map[string]int64{
				"active_entries":          int64(len(queue.Entries)),
				"commit_pending_entries": pending,
				"start_claims":            claims,
				"queued_jobs": queuedJobs,
			},
		})
	}

	_, revision, err = store.EnqueueCapturedSelection(ctx, WorktreeQueueEntry{
		ID: "suggestion-tail", RepositoryID: repo, SnapshotDigest: "tail-digest",
		Paths: []string{"tail.go"}, RequestKey: "capture-tail", State: WorktreeQueueQueued,
		SelectionID: "tail-selection", SelectionPayload: `{"snapshot":"tail"}`,
	})
	if err != nil {
		t.Fatal(err)
	}
	observe()
	if err = store.ClaimWorktreeSelectionStart(ctx, repo, "suggestion-tail", "tail-selection", "tail-digest", "start-tail"); err != nil {
		t.Fatal(err)
	}
	observe()
	job := Job{
		ID: "tail-job", IdempotencyKey: "tail-job-key", InputDigest: "tail-job-digest",
		Operation: "staged-message", RepositoryID: repo, State: Queued,
	}
	replacement := WorktreeQueueEntry{
		ID: "suggestion-tail", RepositoryID: repo, JobID: job.ID, SnapshotDigest: "tail-digest",
		Paths: []string{"tail.go"}, RequestKey: "start-tail", State: WorktreeQueueQueued,
	}
	if _, _, revision, err = store.CreateWorktreeJobAndReplaceQueueEntry(ctx, job, "suggestion-tail", revision, replacement); err != nil {
		t.Fatalf("atomically attach durable suggestion job: %v", err)
	}
	observe()
	queue, _, err := store.UpdateWorktreeQueueEntry(ctx, repo, "commit-head", "commit-head", revision, WorktreeQueueCommitPending, "")
	if err != nil {
		t.Fatal(err)
	}
	revision = queue.Revision
	observe()
	if _, _, err = store.RetireWorktreeQueueHead(ctx, repo, "commit-head", revision, WorktreeQueueDispositionCommitted); err != nil {
		t.Fatal(err)
	}
	observe()

	concurrencyflow.AssertProductTraceObservations(t, "production_later_suggestion_does_not_block_current_commit", observations)
}
