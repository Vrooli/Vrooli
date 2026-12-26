package reviewjobs

import (
	"database/sql"
	"errors"
	"testing"
	"time"
)

func TestWorktreeSelectionTimelineSeparatesMissingAndConfirmedReceipts(t *testing.T) {
	store, db := queueStore(t)
	ctx := t.Context()
	entry, _, err := store.EnqueueCapturedSelection(ctx, WorktreeQueueEntry{
		ID: "entry", RepositoryID: "repo", SelectionID: "selection", SelectionSource: 1, SelectionPayload: "{}",
		Paths: []string{"private-path"}, SnapshotDigest: "digest", RequestKey: "request", State: WorktreeQueueQueued,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.ReadWorktreeSelectionTimeline(ctx, "other-repo", "selection"); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("selection escaped its repository: %v", err)
	}
	initial, err := store.ReadWorktreeSelectionTimeline(ctx, "repo", "selection")
	if err != nil {
		t.Fatal(err)
	}
	if initial.EntryID != entry.ID || initial.QueueAcceptedAt == "" || initial.FirstStagedAt != nil || initial.JobID != nil || initial.ExecutionStarted != nil {
		t.Fatalf("queue-only receipt invented work: %+v", initial)
	}

	start := entry.CreatedAt.Add(time.Second)
	finish := start.Add(300 * time.Millisecond)
	job, _, err := store.Create(ctx, Job{
		ID: "job", IdempotencyKey: "job-request", InputDigest: "job-digest", State: Queued,
		RepositoryID: "repo", Operation: "staged-message", CreatedAt: start,
	})
	if err != nil {
		t.Fatal(err)
	}
	failed := job
	failed.State = Failed
	failed.ProviderStartCallStartedAt = &start
	failed.ProviderStartCallReturnedAt = &finish
	failed.ExecutionStartedKnown = true
	failed.Error = "private-error"
	if updated, err := store.updateAdvisory(ctx, job, failed, finish); err != nil || !updated {
		t.Fatalf("persist terminal receipt: updated=%t err=%v", updated, err)
	}
	// This is the retained row shape after an entry leaves the active queue.
	_, err = db.ExecContext(ctx, `UPDATE gct_worktree_suggestion_queue_entries
		SET job_id=?, state=?, first_staged_at=? WHERE id=?`,
		job.ID, WorktreeQueueRemoved, start.Format(time.RFC3339Nano), entry.ID)
	if err != nil {
		t.Fatal(err)
	}
	retained, err := store.ReadWorktreeSelectionTimeline(ctx, "repo", "selection")
	if err != nil {
		t.Fatal(err)
	}
	for label, stamp := range map[string]struct {
		got  *string
		want time.Time
	}{
		"stage":    {retained.FirstStagedAt, start},
		"job":      {retained.JobCreatedAt, start},
		"start":    {retained.ProviderStartCallStartedAt, start},
		"return":   {retained.ProviderStartCallReturnedAt, finish},
		"terminal": {retained.TerminalJobUpdatedAt, finish},
	} {
		if stamp.got == nil || *stamp.got != stamp.want.Format(time.RFC3339Nano) {
			t.Errorf("%s: got %v, want %s", label, stamp.got, stamp.want)
		}
	}
	if retained.JobID == nil || *retained.JobID != job.ID || retained.ExecutionStarted == nil || *retained.ExecutionStarted {
		t.Fatalf("retained timeline lost confirmed no-start evidence: %+v", retained)
	}
}
