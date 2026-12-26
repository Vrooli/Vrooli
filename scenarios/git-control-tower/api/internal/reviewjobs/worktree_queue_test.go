package reviewjobs

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"testing"
	"time"

	commitflow "git-control-tower/internal/reviewjobs/commitflow/flow/generated"
	unstageflow "git-control-tower/internal/reviewjobs/unstageflow/flow/generated"
	stageflow "git-control-tower/internal/reviewjobs/worktreeflow/flow/generated"
	_ "modernc.org/sqlite"
)

func queueStore(t *testing.T) (*Store, *sql.DB) {
	t.Helper()
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { db.Close() })
	store, err := New(db)
	if err != nil {
		t.Fatal(err)
	}
	return store, db
}

func TestQueueRevisionConflictHasRetryableSnapshotIdentity(t *testing.T) {
	ctx := context.Background()
	store, _ := queueStore(t)
	entry, revision, err := store.EnqueueWorktreeQueue(ctx, WorktreeQueueEntry{
		ID: "entry", RepositoryID: "repo", JobID: "job", SnapshotDigest: "digest",
		Paths: []string{"a.go"}, RequestKey: "request", State: WorktreeQueueQueued,
	})
	if err != nil {
		t.Fatal(err)
	}
	_, _, err = store.UpdateWorktreeQueueEntry(ctx, "repo", entry.ID, entry.ID, revision-1, WorktreeQueueStaged, "")
	if !errors.Is(err, ErrQueueConflict) || !errors.Is(err, ErrQueueSnapshotChanged) {
		t.Fatalf("revision conflict identity = %v, want queue conflict and snapshot-changed classifications", err)
	}
}

func TestWorktreeQueueStartClaimExcludesOtherStartsAndRecoversExpiredClaim(t *testing.T) {
	ctx := context.Background()
	store, db := queueStore(t)
	entry, _, err := store.EnqueueCapturedSelection(ctx, WorktreeQueueEntry{
		ID: "entry", RepositoryID: "repo", SnapshotDigest: "digest", Paths: []string{"file.go"},
		RequestKey: "capture", State: WorktreeQueueQueued, SelectionID: "selection",
		SelectionPayload: `{"snapshot":"immutable"}`,
	})
	if err != nil {
		t.Fatal(err)
	}
	job := Job{ID: "job-without-claim", IdempotencyKey: "job-without-claim-key", InputDigest: "job-digest", Operation: "staged-message", RepositoryID: "repo", State: Queued}
	replacement := entry
	replacement.JobID = job.ID
	replacement.RequestKey = "start-one"
	if _, _, _, err = store.CreateWorktreeJobAndReplaceQueueEntry(ctx, job, entry.ID, 1, replacement); !errors.Is(err, ErrQueueConflict) {
		t.Fatalf("captured job replacement bypassed its durable start claim: %v", err)
	}
	if err = store.ClaimWorktreeSelectionStart(ctx, "repo", entry.ID, entry.SelectionID, entry.SnapshotDigest, "start-one"); err != nil {
		t.Fatal(err)
	}
	if err = store.ClaimWorktreeSelectionStart(ctx, "repo", entry.ID, entry.SelectionID, entry.SnapshotDigest, "start-one"); err != nil {
		t.Fatalf("same-key replay did not resume its claim: %v", err)
	}
	if err = store.ClaimWorktreeSelectionStart(ctx, "repo", entry.ID, entry.SelectionID, entry.SnapshotDigest, "start-two"); !errors.Is(err, ErrQueueConflict) {
		t.Fatalf("second request replaced the active start claim: %v", err)
	}
	if _, err = db.ExecContext(ctx, `UPDATE gct_worktree_suggestion_start_claims SET claimed_at=? WHERE entry_id=?`, time.Now().UTC().Add(-2*worktreeQueueStartClaimLease).Format(time.RFC3339Nano), entry.ID); err != nil {
		t.Fatal(err)
	}
	if err = store.ClaimWorktreeSelectionStart(ctx, "repo", entry.ID, entry.SelectionID, entry.SnapshotDigest, "start-two"); err != nil {
		t.Fatalf("expired start claim was not recoverable: %v", err)
	}
	if err = store.ReleaseWorktreeSelectionStart(ctx, entry.ID, "start-one"); err != nil {
		t.Fatalf("stale owner cleanup failed: %v", err)
	}
	var requestKey string
	if err = db.QueryRowContext(ctx, `SELECT request_key FROM gct_worktree_suggestion_start_claims WHERE entry_id=?`, entry.ID).Scan(&requestKey); err != nil || requestKey != "start-two" {
		t.Fatalf("recovered claim key = %q, err=%v", requestKey, err)
	}
}

func TestWorktreeQueueExtensionRecoversExpiredStartClaim(t *testing.T) {
	ctx := context.Background()
	store, db := queueStore(t)
	entry, _, err := store.EnqueueCapturedSelection(ctx, WorktreeQueueEntry{
		ID: "entry", RepositoryID: "repo", SnapshotDigest: "digest", Paths: []string{"file.go"},
		RequestKey: "capture", State: WorktreeQueueQueued, SelectionID: "selection",
		SelectionPayload: `{"snapshot":"immutable"}`,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err = store.ClaimWorktreeSelectionStart(ctx, "repo", entry.ID, entry.SelectionID, entry.SnapshotDigest, "start-one"); err != nil {
		t.Fatal(err)
	}
	if _, err = store.ExtendCapturedSelection(ctx, "repo", entry.ID, "digest", []string{"file.go", "next.go"}, "digest-next", `{"snapshot":"extended"}`); !errors.Is(err, ErrQueueConflict) {
		t.Fatalf("extension passed an active start claim: %v", err)
	}
	if _, err = db.ExecContext(ctx, `UPDATE gct_worktree_suggestion_start_claims SET claimed_at=? WHERE entry_id=?`, time.Now().UTC().Add(-2*worktreeQueueStartClaimLease).Format(time.RFC3339Nano), entry.ID); err != nil {
		t.Fatal(err)
	}
	queue, err := store.ExtendCapturedSelection(ctx, "repo", entry.ID, "digest", []string{"file.go", "next.go"}, "digest-next", `{"snapshot":"extended"}`)
	if err != nil {
		t.Fatalf("extension remained blocked by an expired start claim: %v", err)
	}
	if len(queue.Entries) != 1 || queue.Entries[0].SnapshotDigest != "digest-next" || !sameWorktreeQueuePaths(queue.Entries[0].Paths, []string{"file.go", "next.go"}) {
		t.Fatalf("extended queue entry = %+v", queue.Entries)
	}
	var claims int
	if err = db.QueryRowContext(ctx, `SELECT COUNT(*) FROM gct_worktree_suggestion_start_claims WHERE entry_id=?`, entry.ID).Scan(&claims); err != nil || claims != 0 {
		t.Fatalf("expired start claims = %d, err=%v", claims, err)
	}
}

func TestWorktreeQueueStartClaimFencesReplacementAndRemoval(t *testing.T) {
	ctx := context.Background()
	store, db := queueStore(t)
	entry, revision, err := store.EnqueueCapturedSelection(ctx, WorktreeQueueEntry{
		ID: "entry", RepositoryID: "repo", SnapshotDigest: "digest", Paths: []string{"file.go"},
		RequestKey: "capture", State: WorktreeQueueQueued, SelectionID: "selection",
		SelectionPayload: `{"snapshot":"immutable"}`,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err = store.ClaimWorktreeSelectionStart(ctx, "repo", entry.ID, entry.SelectionID, entry.SnapshotDigest, "start-one"); err != nil {
		t.Fatal(err)
	}
	if _, _, err = store.ReplaceWorktreeQueueEntry(ctx, "repo", entry.ID, revision, WorktreeQueueEntry{
		RepositoryID: "repo", JobID: "replacement-job", SnapshotDigest: "replacement-digest",
		Paths: []string{"replacement.go"}, Mode: 1, RequestKey: "replacement",
	}); !errors.Is(err, ErrQueueConflict) {
		t.Fatalf("queue replacement passed an active start claim: %v", err)
	}
	if _, _, err = store.RemoveWorktreeQueueEntry(ctx, "repo", entry.ID, revision); !errors.Is(err, ErrQueueConflict) {
		t.Fatalf("queue removal passed an active start claim: %v", err)
	}
	if _, err = db.ExecContext(ctx, `UPDATE gct_worktree_suggestion_start_claims SET claimed_at=? WHERE entry_id=?`, time.Now().UTC().Add(-2*worktreeQueueStartClaimLease).Format(time.RFC3339Nano), entry.ID); err != nil {
		t.Fatal(err)
	}
	if _, _, err = store.RemoveWorktreeQueueEntry(ctx, "repo", entry.ID, revision); err != nil {
		t.Fatalf("expired claim prevented queue removal: %v", err)
	}
	var claims int
	if err = db.QueryRowContext(ctx, `SELECT COUNT(*) FROM gct_worktree_suggestion_start_claims WHERE entry_id=?`, entry.ID).Scan(&claims); err != nil || claims != 0 {
		t.Fatalf("removed selection left %d start claims, err=%v", claims, err)
	}
}

func TestWorktreeQueueTimingMigrationLeavesLegacyStageTimeUnknown(t *testing.T) {
	ctx := context.Background()
	store, db := queueStore(t)
	created := time.Date(2026, 11, 1, 12, 0, 0, 0, time.UTC).Format(time.RFC3339Nano)
	if _, err := db.ExecContext(ctx, `CREATE TABLE gct_worktree_suggestion_queue_entries (
		id TEXT PRIMARY KEY, repository_id TEXT NOT NULL, job_id TEXT, snapshot_digest TEXT NOT NULL,
		paths_json TEXT NOT NULL, mode INTEGER NOT NULL, request_key TEXT NOT NULL, sequence INTEGER NOT NULL,
		state INTEGER NOT NULL, failure_reason TEXT NOT NULL DEFAULT '', created_at TEXT NOT NULL, updated_at TEXT NOT NULL,
		UNIQUE(repository_id, request_key), UNIQUE(repository_id, sequence))`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO gct_worktree_suggestion_queue_entries
		(id,repository_id,job_id,snapshot_digest,paths_json,mode,request_key,sequence,state,created_at,updated_at)
		VALUES('legacy','repo','job','digest','["legacy.go"]',1,'request',1,?,?,?)`, WorktreeQueueStaged, created, created); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 11, 1, 12, 5, 0, 0, time.UTC)
	samples, err := store.WorktreeQueueTimingSamples(ctx, now, 1000)
	if err != nil {
		t.Fatal(err)
	}
	if len(samples.ActiveQueueAges) != 1 || samples.ActiveQueueAges[0] != 5*time.Minute || len(samples.QueueToStage) != 0 || samples.QueueToStageUnknownCount != 1 {
		t.Fatalf("legacy timing receipt = %+v", samples)
	}
	var firstStagedAt sql.NullString
	if err := db.QueryRowContext(ctx, `SELECT first_staged_at FROM gct_worktree_suggestion_queue_entries WHERE id='legacy'`).Scan(&firstStagedAt); err != nil {
		t.Fatal(err)
	}
	if firstStagedAt.Valid {
		t.Fatalf("migration inferred legacy first_staged_at = %q", firstStagedAt.String)
	}
}

func TestWorktreeQueueTimingMeasuresQueueToAttachedJobAndPreservesUnknowns(t *testing.T) {
	ctx := context.Background()
	store, db := queueStore(t)
	entry := WorktreeQueueEntry{
		ID: "timed-entry", RepositoryID: "repo", SnapshotDigest: "digest",
		Paths: []string{"timed.go"}, RequestKey: "queue-timed", State: WorktreeQueueQueued,
		SelectionID: "selection", SelectionPayload: `{"snapshot":"immutable"}`,
	}
	queued, revision, err := store.EnqueueCapturedSelection(ctx, entry)
	if err != nil {
		t.Fatal(err)
	}
	admittedAt := queued.CreatedAt.Add(1250 * time.Millisecond)
	job := Job{
		ID: "attached-job", IdempotencyKey: "job-key", InputDigest: "job-digest",
		Operation: "staged-message", RepositoryID: "repo", State: Queued,
		CreatedAt: admittedAt,
	}
	replacement := WorktreeQueueEntry{
		ID: queued.ID, RepositoryID: queued.RepositoryID, JobID: job.ID,
		SnapshotDigest: queued.SnapshotDigest, Paths: queued.Paths,
		RequestKey: "start-timed", State: queued.State,
	}
	if err = store.ClaimWorktreeSelectionStart(ctx, "repo", queued.ID, queued.SelectionID, queued.SnapshotDigest, replacement.RequestKey); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err = store.CreateWorktreeJobAndReplaceQueueEntry(ctx, job, queued.ID, revision, replacement); err != nil {
		t.Fatalf("attach durable suggestion job: %v", err)
	}
	secondEntry := WorktreeQueueEntry{
		ID: "second-timed-entry", RepositoryID: "repo", SnapshotDigest: "second-digest",
		Paths: []string{"second-timed.go"}, RequestKey: "second-queue-timed", State: WorktreeQueueQueued,
		SelectionID: "second-selection", SelectionPayload: `{"snapshot":"immutable"}`,
	}
	secondQueued, secondRevision, err := store.EnqueueCapturedSelection(ctx, secondEntry)
	if err != nil {
		t.Fatal(err)
	}
	secondJob := Job{
		ID: "second-attached-job", IdempotencyKey: "second-job-key", InputDigest: "second-job-digest",
		Operation: "staged-message", RepositoryID: "repo", State: Queued,
		CreatedAt: secondQueued.CreatedAt.Add(2 * time.Second),
	}
	secondReplacement := WorktreeQueueEntry{
		ID: secondQueued.ID, RepositoryID: secondQueued.RepositoryID, JobID: secondJob.ID,
		SnapshotDigest: secondQueued.SnapshotDigest, Paths: secondQueued.Paths,
		RequestKey: "start-second-timed", State: secondQueued.State,
	}
	if err = store.ClaimWorktreeSelectionStart(ctx, "repo", secondQueued.ID, secondQueued.SelectionID, secondQueued.SnapshotDigest, secondReplacement.RequestKey); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err = store.CreateWorktreeJobAndReplaceQueueEntry(ctx, secondJob, secondQueued.ID, secondRevision, secondReplacement); err != nil {
		t.Fatalf("attach second durable suggestion job: %v", err)
	}
	unknown := WorktreeQueueEntry{
		ID: "missing-job-entry", RepositoryID: "repo", SnapshotDigest: "missing-digest",
		Paths: []string{"missing.go"}, RequestKey: "queue-missing", State: WorktreeQueueQueued,
		SelectionID: "selection-missing", SelectionPayload: `{"snapshot":"immutable"}`,
	}
	if _, _, err = store.EnqueueCapturedSelection(ctx, unknown); err != nil {
		t.Fatal(err)
	}
	if _, err = db.ExecContext(ctx, `UPDATE gct_worktree_suggestion_queue_entries SET job_id='expired-job' WHERE id='missing-job-entry'`); err != nil {
		t.Fatal(err)
	}

	samples, err := store.WorktreeQueueTimingSamples(ctx, secondJob.CreatedAt.Add(time.Second), 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(samples.QueueToAttachedJob) != 1 || samples.QueueToAttachedJob[0] != 2*time.Second {
		t.Fatalf("queue-to-attached-job samples = %v", samples.QueueToAttachedJob)
	}
	if samples.QueueToAttachedJobUnknownCount != 1 || !samples.QueueToAttachedJobSamplesCapped {
		t.Fatalf("unknown/capped attachment accounting = %+v", samples)
	}
}

func TestWorktreeQueueGeneratedFlowsMatchProductionTransitionGuard(t *testing.T) {
	states := []WorktreeQueueState{WorktreeQueueQueued, WorktreeQueueStaged, WorktreeQueueFailed, WorktreeQueueStale, WorktreeQueueCommitPending, WorktreeQueueCommitted, WorktreeQueueRemoved, WorktreeQueueAwaitingUnstage}
	expected := make(map[[2]WorktreeQueueState]bool)
	for _, from := range []WorktreeQueueState{WorktreeQueueQueued, WorktreeQueueStaged, WorktreeQueueFailed, WorktreeQueueStale, WorktreeQueueRemoved} {
		formalFrom, ok := stageQueueState(from)
		if !ok {
			t.Fatalf("stage flow cannot represent %d", from)
		}
		for _, event := range stageflow.AllWorktreeStageEvents() {
			next, err := stageflow.TransitionWorktreeStageStatus(formalFrom, event)
			if err != nil {
				continue
			}
			to, ok := queueStateForStage(next)
			if !ok {
				t.Fatalf("stage flow returned unknown status %q", next)
			}
			expected[[2]WorktreeQueueState{from, to}] = true
		}
	}
	for _, from := range []WorktreeQueueState{WorktreeQueueQueued, WorktreeQueueStaged, WorktreeQueueCommitPending, WorktreeQueueCommitted, WorktreeQueueStale, WorktreeQueueRemoved} {
		formalFrom, ok := commitQueueState(from)
		if !ok {
			t.Fatalf("commit flow cannot represent %d", from)
		}
		for _, event := range commitflow.AllCommitReservationEvents() {
			next, err := commitflow.TransitionCommitReservationStatus(formalFrom, event)
			if err != nil {
				continue
			}
			to, ok := queueStateForCommit(next)
			if !ok {
				t.Fatalf("commit flow returned unknown status %q", next)
			}
			expected[[2]WorktreeQueueState{from, to}] = true
		}
	}
	for _, from := range []WorktreeQueueState{WorktreeQueueAwaitingUnstage, WorktreeQueueQueued, WorktreeQueueFailed, WorktreeQueueStale, WorktreeQueueRemoved} {
		formalFrom, ok := unstageQueueState(from)
		if !ok {
			t.Fatalf("unstage flow cannot represent %d", from)
		}
		for _, event := range unstageflow.AllUnstageHandoffEvents() {
			next, err := unstageflow.TransitionUnstageHandoffStatus(formalFrom, event)
			if err != nil {
				continue
			}
			to, ok := queueStateForUnstage(next)
			if !ok {
				t.Fatalf("unstage flow returned unknown status %q", next)
			}
			expected[[2]WorktreeQueueState{from, to}] = true
		}
	}
	for _, from := range states {
		if !from.Valid() {
			t.Errorf("declared state %d is invalid", from)
		}
		for _, to := range states {
			if got, want := from.CanTransitionTo(to), expected[[2]WorktreeQueueState{from, to}]; got != want {
				t.Errorf("transition %d -> %d allowed=%v, want %v", from, to, got, want)
			}
		}
	}
	for _, invalid := range []WorktreeQueueState{0, 9, -1} {
		if invalid.Valid() || invalid.CanTransitionTo(WorktreeQueueQueued) {
			t.Errorf("invalid state %d was accepted", invalid)
		}
	}
}

func queueStateForStage(state stageflow.WorktreeStageStatus) (WorktreeQueueState, bool) {
	switch state {
	case stageflow.WorktreeStageQueued:
		return WorktreeQueueQueued, true
	case stageflow.WorktreeStageStaged:
		return WorktreeQueueStaged, true
	case stageflow.WorktreeStageFailed:
		return WorktreeQueueFailed, true
	case stageflow.WorktreeStageStale:
		return WorktreeQueueStale, true
	case stageflow.WorktreeStageRemoved:
		return WorktreeQueueRemoved, true
	default:
		return 0, false
	}
}

func queueStateForCommit(state commitflow.Status) (WorktreeQueueState, bool) {
	switch state {
	case commitflow.CommitReservationQueued:
		return WorktreeQueueQueued, true
	case commitflow.CommitReservationStaged:
		return WorktreeQueueStaged, true
	case commitflow.CommitReservationCommitPending:
		return WorktreeQueueCommitPending, true
	case commitflow.CommitReservationCommitted:
		return WorktreeQueueCommitted, true
	case commitflow.CommitReservationStale:
		return WorktreeQueueStale, true
	case commitflow.CommitReservationRemoved:
		return WorktreeQueueRemoved, true
	default:
		return 0, false
	}
}

func queueStateForUnstage(state unstageflow.Status) (WorktreeQueueState, bool) {
	switch state {
	case unstageflow.UnstageHandoffAwaitingUnstage:
		return WorktreeQueueAwaitingUnstage, true
	case unstageflow.UnstageHandoffQueued:
		return WorktreeQueueQueued, true
	case unstageflow.UnstageHandoffFailed:
		return WorktreeQueueFailed, true
	case unstageflow.UnstageHandoffStale:
		return WorktreeQueueStale, true
	case unstageflow.UnstageHandoffRemoved:
		return WorktreeQueueRemoved, true
	default:
		return 0, false
	}
}

func TestQueuedSelectionCannotEnterAwaitingUnstage(t *testing.T) {
	ctx := context.Background()
	store, _ := queueStore(t)
	entry, revision, err := store.EnqueueWorktreeQueue(ctx, WorktreeQueueEntry{
		ID: "queued-entry", RepositoryID: "repo", JobID: "job",
		SnapshotDigest: "digest", Paths: []string{"a.go"}, Mode: 1, RequestKey: "request",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err = store.UpdateWorktreeQueueEntry(ctx, "repo", entry.ID, entry.ID, revision, WorktreeQueueAwaitingUnstage, ""); !errors.Is(err, ErrQueueConflict) {
		t.Fatalf("queued selection entered awaiting-unstage without a capture handoff: %v", err)
	}
	queue, err := store.ListWorktreeQueue(ctx, "repo")
	if err != nil || queue.Revision != revision || len(queue.Entries) != 1 || queue.Entries[0].State != WorktreeQueueQueued {
		t.Fatalf("rejected transition changed the durable queue: %#v, %v", queue, err)
	}
}

func TestCapturedSelectionUsesOrderedQueueWithoutReviewJob(t *testing.T) {
	store, _ := queueStore(t)
	ctx := context.Background()
	entry := WorktreeQueueEntry{ID: "selection-a", RepositoryID: "repo", SnapshotDigest: "sha256:snapshot", Paths: []string{"a.go"}, RequestKey: "selection:selection-a", State: WorktreeQueueAwaitingUnstage, SelectionID: "selection-a", SelectionSource: 2, SelectionPayload: `{"immutable":"bytes"}`}
	queued, rev, err := store.EnqueueCapturedSelection(ctx, entry)
	if err != nil {
		t.Fatal(err)
	}
	if queued.JobID != "" || queued.State != WorktreeQueueAwaitingUnstage || rev != 1 {
		t.Fatalf("selection was not queue-only awaiting unstage: %#v rev=%d", queued, rev)
	}
	listed, err := store.ListWorktreeQueue(ctx, "repo")
	if err != nil || len(listed.Entries) != 1 {
		t.Fatalf("list captured selection: %#v %v", listed, err)
	}
	got := listed.Entries[0]
	if got.Sequence != queued.Sequence || got.SelectionID != entry.SelectionID || got.SelectionSource != entry.SelectionSource || got.SelectionPayload != entry.SelectionPayload || got.JobID != "" {
		t.Fatalf("queue list lost immutable selection: %#v", got)
	}
	finalized, err := store.FinalizeCapturedSelection(ctx, "repo", entry.ID, entry.SnapshotDigest, entry.SelectionPayload)
	if err != nil {
		t.Fatal(err)
	}
	if len(finalized.Entries) != 1 || finalized.Entries[0].State != WorktreeQueueQueued || finalized.Entries[0].Sequence != got.Sequence {
		t.Fatalf("finalize changed queue position or state: %#v", finalized)
	}
	if _, err = store.FinalizeCapturedSelection(ctx, "repo", entry.ID, "sha256:wrong", entry.SelectionPayload); !errors.Is(err, ErrQueueConflict) {
		t.Fatalf("digest mismatch should conflict, got %v", err)
	}
}

func TestCapturedCommitHeadPrependsAtomicallyAndReplaysWithoutReordering(t *testing.T) {
	store, db := queueStore(t)
	ctx := context.Background()
	tailA, _, err := store.EnqueueCapturedSelection(ctx, WorktreeQueueEntry{ID: "tail-a", RepositoryID: "repo", SnapshotDigest: "tail-a-digest", Paths: []string{"a.go"}, RequestKey: "selection:tail-a", State: WorktreeQueueQueued, SelectionID: "tail-a", SelectionSource: 1, SelectionPayload: `{"immutable":"tail-a"}`})
	if err != nil {
		t.Fatal(err)
	}
	tailB, _, err := store.EnqueueCapturedSelection(ctx, WorktreeQueueEntry{ID: "tail-b", RepositoryID: "repo", SnapshotDigest: "tail-b-digest", Paths: []string{"b.go"}, RequestKey: "selection:tail-b", State: WorktreeQueueQueued, SelectionID: "tail-b", SelectionSource: 1, SelectionPayload: `{"immutable":"tail-b"}`})
	if err != nil {
		t.Fatal(err)
	}

	headInput := WorktreeQueueEntry{ID: "active-head", RepositoryID: "repo", SnapshotDigest: "head-digest", Paths: []string{"current.go"}, RequestKey: "active-head:head-digest", State: WorktreeQueueStaged, SelectionID: "active-head", SelectionSource: 2, SelectionPayload: `{"immutable":"head"}`}
	head, revision, err := store.PrependCapturedCommitHead(ctx, headInput)
	if err != nil {
		t.Fatal(err)
	}
	if head.State != WorktreeQueueStaged || head.Sequence != 1 || revision != 3 {
		t.Fatalf("active commit head was not admitted at the front: head=%+v revision=%d", head, revision)
	}
	var firstStagedAt sql.NullString
	if err := db.QueryRowContext(ctx, `SELECT first_staged_at FROM gct_worktree_suggestion_queue_entries WHERE id='active-head'`).Scan(&firstStagedAt); err != nil || !firstStagedAt.Valid {
		t.Fatalf("already-staged queue head lacks its first-stage receipt: value=%+v err=%v", firstStagedAt, err)
	}
	queue, err := store.ListWorktreeQueue(ctx, "repo")
	if err != nil {
		t.Fatal(err)
	}
	if len(queue.Entries) != 3 || queue.Entries[0].ID != "active-head" || queue.Entries[1].ID != tailA.ID || queue.Entries[2].ID != tailB.ID || queue.Entries[1].Sequence != tailA.Sequence+1 || queue.Entries[2].Sequence != tailB.Sequence+1 {
		t.Fatalf("prepend changed tail order or lost entries: %+v", queue.Entries)
	}

	replayed, replayRevision, err := store.PrependCapturedCommitHead(ctx, headInput)
	if err != nil || replayed.ID != head.ID || replayRevision != revision {
		t.Fatalf("replayed head admission changed queue: entry=%+v revision=%d err=%v", replayed, replayRevision, err)
	}
	queue, err = store.ListWorktreeQueue(ctx, "repo")
	if err != nil || len(queue.Entries) != 3 || queue.Entries[0].ID != "active-head" || queue.Entries[1].ID != tailA.ID || queue.Entries[2].ID != tailB.ID {
		t.Fatalf("replaying prepend reordered the durable queue: %+v err=%v", queue.Entries, err)
	}
}

func TestCapturedCommitHeadCannotMoveAnUncertainCommitReservation(t *testing.T) {
	store, _ := queueStore(t)
	ctx := context.Background()
	head, revision, err := store.EnqueueCapturedSelection(ctx, WorktreeQueueEntry{ID: "reserved", RepositoryID: "repo", SnapshotDigest: "reserved-digest", Paths: []string{"reserved.go"}, RequestKey: "selection:reserved", State: WorktreeQueueQueued, SelectionID: "reserved", SelectionSource: 1, SelectionPayload: `{"immutable":"reserved"}`})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err = store.UpdateWorktreeQueueEntry(ctx, "repo", head.ID, head.ID, revision, WorktreeQueueCommitPending, ""); err != nil {
		t.Fatal(err)
	}
	input := WorktreeQueueEntry{ID: "late-head", RepositoryID: "repo", SnapshotDigest: "late-digest", Paths: []string{"current.go"}, RequestKey: "active-head:late-digest", State: WorktreeQueueStaged, SelectionID: "late-head", SelectionSource: 2, SelectionPayload: `{"immutable":"late"}`}
	if _, _, err = store.PrependCapturedCommitHead(ctx, input); !errors.Is(err, ErrQueueConflict) {
		t.Fatalf("prepend moved a queue head with an unresolved commit: %v", err)
	}
	queue, err := store.ListWorktreeQueue(ctx, "repo")
	if err != nil || len(queue.Entries) != 1 || queue.Entries[0].ID != "reserved" || queue.Entries[0].State != WorktreeQueueCommitPending {
		t.Fatalf("refused prepend changed the reserved queue head: %+v err=%v", queue.Entries, err)
	}
}

func TestWorktreeQueueStoreRejectsUnknownAndInvalidTransitions(t *testing.T) {
	ctx := context.Background()
	store, _ := queueStore(t)
	entry, revision, err := store.EnqueueWorktreeQueue(ctx, WorktreeQueueEntry{ID: "entry", RepositoryID: "repo", JobID: "job", SnapshotDigest: "digest", Paths: []string{"a.go"}, Mode: 1, RequestKey: "key"})
	if err != nil {
		t.Fatal(err)
	}
	for _, invalid := range []WorktreeQueueState{0, 9, -1, WorktreeQueueFailed, WorktreeQueueCommitted} {
		if _, _, err := store.UpdateWorktreeQueueEntry(ctx, "repo", entry.ID, entry.ID, revision, invalid, ""); err == nil {
			t.Errorf("invalid transition to state %d was accepted", invalid)
		}
	}
	queue, err := store.ListWorktreeQueue(ctx, "repo")
	if err != nil || queue.Revision != revision || queue.Entries[0].State != WorktreeQueueQueued {
		t.Fatalf("invalid updates mutated durable queue: %#v, %v", queue, err)
	}
}

func TestWorktreeQueueRejectsAmbiguousPathsAndCorruptRequestReplay(t *testing.T) {
	ctx := context.Background()
	store, db := queueStore(t)
	base := WorktreeQueueEntry{ID: "entry", RepositoryID: "repo", JobID: "job", SnapshotDigest: "digest", Mode: 1, RequestKey: "key"}
	for _, paths := range [][]string{{}, {"a.go", "a.go"}, {"a.go", ""}, {"bad\x00path"}, {"../outside"}, {"/tmp/outside"}, {"a/../outside"}, {string([]byte{0xff})}} {
		candidate := base
		candidate.Paths = paths
		if _, _, err := store.EnqueueWorktreeQueue(ctx, candidate); err == nil {
			t.Errorf("accepted invalid path list %#v", paths)
		}
	}

	base.Paths = []string{"a.go"}
	created, revision, err := store.EnqueueWorktreeQueue(ctx, base)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err = store.ReplaceWorktreeQueueEntry(ctx, base.RepositoryID, created.ID, revision, WorktreeQueueEntry{RepositoryID: base.RepositoryID, JobID: "replacement", SnapshotDigest: "replacement", Paths: []string{"../outside"}, Mode: 1, RequestKey: "replacement-key"}); err == nil {
		t.Fatal("queue replacement accepted a traversal path")
	}
	invalidJob := Job{ID: "invalid-job", RepositoryID: "other-repo", IdempotencyKey: "invalid-job-key", InputDigest: "digest"}
	invalidEntry := WorktreeQueueEntry{ID: "invalid-entry", RepositoryID: "other-repo", JobID: invalidJob.ID, SnapshotDigest: "digest", Paths: []string{"../outside"}, Mode: 1, RequestKey: "invalid-entry-key"}
	if _, _, _, err = store.CreateWorktreeJobAndEnqueue(ctx, invalidJob, invalidEntry); err == nil {
		t.Fatal("transactional queue admission accepted a traversal path")
	}
	var orphanJobs int
	if err = db.QueryRowContext(ctx, `SELECT COUNT(*) FROM gct_review_jobs WHERE idempotency_key=?`, invalidJob.IdempotencyKey).Scan(&orphanJobs); err != nil || orphanJobs != 0 {
		t.Fatalf("invalid queue admission left an orphan suggestion job: count=%d err=%v", orphanJobs, err)
	}
	if _, err := db.ExecContext(ctx, `UPDATE gct_worktree_suggestion_queue_entries SET paths_json=? WHERE id=?`, `["a\u0000b"]`, base.ID); err != nil {
		t.Fatal(err)
	}
	if _, _, err := store.EnqueueWorktreeQueue(ctx, base); err == nil {
		t.Fatal("request replay silently accepted a corrupt NUL-containing path")
	}
	if _, err := store.ListWorktreeQueue(ctx, base.RepositoryID); err == nil {
		t.Fatal("queue list silently returned a corrupt NUL-containing path")
	}
	if _, _, err := store.UpdateWorktreeQueueEntry(ctx, base.RepositoryID, base.ID, base.ID, 1, WorktreeQueueStaged, ""); err == nil {
		t.Fatal("queue mutation silently returned a corrupt NUL-containing path")
	}
	if _, err := db.ExecContext(ctx, `UPDATE gct_worktree_suggestion_queue_entries SET paths_json='not-json' WHERE id=?`, base.ID); err != nil {
		t.Fatal(err)
	}
	if _, _, err := store.EnqueueWorktreeQueue(ctx, base); err == nil {
		t.Fatal("request replay silently accepted malformed persisted paths")
	}
}

func TestWorktreeQueueMigrationFoldsMembershipFlagsWithoutLosingRows(t *testing.T) {
	ctx := context.Background()
	store, db := queueStore(t)
	_, err := db.Exec(`CREATE TABLE gct_worktree_suggestion_queue_entries (
		id TEXT PRIMARY KEY, repository_id TEXT NOT NULL, job_id TEXT NOT NULL, snapshot_digest TEXT NOT NULL,
		paths_json TEXT NOT NULL, mode INTEGER NOT NULL, request_key TEXT NOT NULL, sequence INTEGER NOT NULL,
		state INTEGER NOT NULL, failure_reason TEXT NOT NULL DEFAULT '', created_at TEXT NOT NULL, updated_at TEXT NOT NULL,
		active INTEGER NOT NULL DEFAULT 1, disposition INTEGER NOT NULL DEFAULT 0)`)
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range []struct {
		id          string
		state       WorktreeQueueState
		sequence    int
		active      int
		disposition int
	}{
		{id: "live", state: WorktreeQueueStaged, sequence: 1, active: 1},
		{id: "committed", state: WorktreeQueueCommitPending, sequence: 2, active: 0, disposition: int(WorktreeQueueDispositionCommitted)},
		{id: "removed", state: WorktreeQueueFailed, sequence: 3, active: 0, disposition: int(WorktreeQueueDispositionRemoved)},
	} {
		_, err = db.Exec(`INSERT INTO gct_worktree_suggestion_queue_entries(id,repository_id,job_id,snapshot_digest,paths_json,mode,request_key,sequence,state,created_at,updated_at,active,disposition) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?)`, row.id, "repo", "job-"+row.id, "digest", `["file.go"]`, 1, "key-"+row.id, row.sequence, row.state, "2026-11-12T00:00:00Z", "2026-11-12T00:00:00Z", row.active, row.disposition)
		if err != nil {
			t.Fatal(err)
		}
	}
	queue, err := store.ListWorktreeQueue(ctx, "repo")
	if err != nil {
		t.Fatal(err)
	}
	if len(queue.Entries) != 1 || queue.Entries[0].ID != "live" || queue.Entries[0].State != WorktreeQueueStaged {
		t.Fatalf("migration changed active membership: %#v", queue.Entries)
	}
	var count int
	if err = db.QueryRow(`SELECT COUNT(*) FROM gct_worktree_suggestion_queue_entries`).Scan(&count); err != nil || count != 3 {
		t.Fatalf("migration lost retained queue history: count=%d err=%v", count, err)
	}
	for id, want := range map[string]WorktreeQueueState{"live": WorktreeQueueStaged, "committed": WorktreeQueueCommitted, "removed": WorktreeQueueRemoved} {
		var got WorktreeQueueState
		if err = db.QueryRow(`SELECT state FROM gct_worktree_suggestion_queue_entries WHERE id=?`, id).Scan(&got); err != nil || got != want {
			t.Errorf("migrated row %q state=%d, want %d (err=%v)", id, got, want, err)
		}
	}
	columns, err := db.Query(`PRAGMA table_info(gct_worktree_suggestion_queue_entries)`)
	if err != nil {
		t.Fatal(err)
	}
	defer columns.Close()
	for columns.Next() {
		var cid, notNull, primaryKey int
		var name, columnType string
		var defaultValue any
		if err = columns.Scan(&cid, &name, &columnType, &notNull, &defaultValue, &primaryKey); err != nil {
			t.Fatal(err)
		}
		if name == "active" || name == "disposition" {
			t.Errorf("legacy membership column %q remains after migration", name)
		}
	}
	if err = columns.Err(); err != nil {
		t.Fatal(err)
	}
	if err = store.ensureWorktreeQueue(ctx); err != nil {
		t.Fatalf("second migration pass is not idempotent: %v", err)
	}
}

func TestWorktreeQueueMigrationFailsClosedOnAmbiguousMembership(t *testing.T) {
	ctx := context.Background()
	store, db := queueStore(t)
	_, err := db.Exec(`CREATE TABLE gct_worktree_suggestion_queue_entries (
		id TEXT PRIMARY KEY, repository_id TEXT NOT NULL, job_id TEXT NOT NULL, snapshot_digest TEXT NOT NULL,
		paths_json TEXT NOT NULL, mode INTEGER NOT NULL, request_key TEXT NOT NULL, sequence INTEGER NOT NULL,
		state INTEGER NOT NULL, failure_reason TEXT NOT NULL DEFAULT '', created_at TEXT NOT NULL, updated_at TEXT NOT NULL,
		active INTEGER NOT NULL DEFAULT 1, disposition INTEGER NOT NULL DEFAULT 0)`)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(`INSERT INTO gct_worktree_suggestion_queue_entries(id,repository_id,job_id,snapshot_digest,paths_json,mode,request_key,sequence,state,created_at,updated_at,active,disposition) VALUES('ambiguous','repo','job','digest','[]',1,'key',1,1,'now','now',0,0)`)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = store.ListWorktreeQueue(ctx, "repo"); err == nil {
		t.Fatal("migration accepted ambiguous inactive membership")
	}
	var active, disposition int
	if err = db.QueryRow(`SELECT active,disposition FROM gct_worktree_suggestion_queue_entries WHERE id='ambiguous'`).Scan(&active, &disposition); err != nil || active != 0 || disposition != 0 {
		t.Fatalf("failed migration modified ambiguous retained data: active=%d disposition=%d err=%v", active, disposition, err)
	}
}

func TestWorktreeQueuePersistenceOrderingReplayAndHeadConflicts(t *testing.T) {
	ctx := context.Background()
	store, db := queueStore(t)
	first := WorktreeQueueEntry{ID: "entry-1", RepositoryID: "repo", JobID: "job-1", SnapshotDigest: "sha256:one", Paths: []string{"a.go"}, Mode: 1, RequestKey: "request-1"}
	created, rev, err := store.EnqueueWorktreeQueue(ctx, first)
	if err != nil || rev != 1 || created.Sequence != 1 {
		t.Fatalf("enqueue first: %#v rev=%d err=%v", created, rev, err)
	}
	replay, rev, err := store.EnqueueWorktreeQueue(ctx, WorktreeQueueEntry{ID: "different-id", RepositoryID: "repo", JobID: "job-1", SnapshotDigest: "sha256:one", Paths: []string{"a.go"}, Mode: 1, RequestKey: "request-1"})
	if err != nil || rev != 1 || replay.ID != first.ID {
		t.Fatalf("enqueue replay changed identity: %#v rev=%d err=%v", replay, rev, err)
	}
	second, rev, err := store.EnqueueWorktreeQueue(ctx, WorktreeQueueEntry{ID: "entry-2", RepositoryID: "repo", JobID: "job-2", SnapshotDigest: "sha256:two", Paths: []string{"b.go"}, Mode: 2, RequestKey: "request-2"})
	if err != nil || rev != 2 || second.Sequence != 2 {
		t.Fatalf("enqueue second: %#v rev=%d err=%v", second, rev, err)
	}
	if _, _, err = store.UpdateWorktreeQueueEntry(ctx, "repo", second.ID, second.ID, 2, 2, ""); !errors.Is(err, ErrQueueConflict) {
		t.Fatalf("later entry advanced ahead of head: %v", err)
	}
	q, _, err := store.UpdateWorktreeQueueEntry(ctx, "repo", first.ID, first.ID, 2, 2, "")
	if err != nil || q.Revision != 3 || len(q.Entries) != 2 || q.Entries[0].State != 2 {
		t.Fatalf("head stage update failed: %#v err=%v", q, err)
	}
	q, _, err = store.UpdateWorktreeQueueEntry(ctx, "repo", first.ID, first.ID, 3, 1, "")
	if err != nil || q.Revision != 4 || q.Entries[0].State != 1 {
		t.Fatalf("staged head did not return to queued after unstaging: %#v err=%v", q, err)
	}
	if _, _, err = store.RetireWorktreeQueueHead(ctx, "repo", first.ID, 4, 1); !errors.Is(err, ErrQueueConflict) {
		t.Fatalf("unstaged head was allowed to retire as committed: %v", err)
	}
	q, _, err = store.UpdateWorktreeQueueEntry(ctx, "repo", first.ID, first.ID, 4, 2, "")
	if err != nil || q.Revision != 5 {
		t.Fatalf("restaged head update failed: %#v err=%v", q, err)
	}
	q, _, err = store.UpdateWorktreeQueueEntry(ctx, "repo", first.ID, first.ID, 5, 5, "")
	if err != nil || q.Revision != 6 {
		t.Fatalf("head did not enter explicit commit-pending state: %#v err=%v", q, err)
	}
	q, _, err = store.RetireWorktreeQueueHead(ctx, "repo", first.ID, 6, 1)
	if err != nil || q.Revision != 7 || len(q.Entries) != 1 || q.Entries[0].ID != second.ID {
		t.Fatalf("head retirement failed: %#v err=%v", q, err)
	}
	if _, _, err = store.RetireWorktreeQueueHead(ctx, "repo", first.ID, 7, 2); !errors.Is(err, ErrQueueConflict) {
		t.Fatalf("stale head advanced queue: %v", err)
	}
	reopened, err := New(db)
	if err != nil {
		t.Fatal(err)
	}
	q, err = reopened.ListWorktreeQueue(ctx, "repo")
	if err != nil || q.Revision != 7 || len(q.Entries) != 1 || q.Entries[0].ID != second.ID {
		t.Fatalf("queue did not persist: %#v err=%v", q, err)
	}
	if _, _, err = reopened.EnqueueWorktreeQueue(ctx, first); err != nil {
		t.Fatal(err)
	}
	q, err = reopened.ListWorktreeQueue(ctx, "repo")
	if err != nil || len(q.Entries) != 1 || q.Entries[0].ID != second.ID || q.Revision != 7 {
		t.Fatalf("retired request replay re-entered queue: %#v err=%v", q, err)
	}
}

func TestWorktreeQueueReplacementPreservesOrderAndRetriesByPayload(t *testing.T) {
	ctx := context.Background()
	store, _ := queueStore(t)
	_, _, err := store.EnqueueWorktreeQueue(ctx, WorktreeQueueEntry{ID: "head", RepositoryID: "repo", JobID: "old-head", SnapshotDigest: "sha256:old", Paths: []string{"a"}, Mode: 1, RequestKey: "old-key"})
	if err != nil {
		t.Fatal(err)
	}
	later, rev, err := store.EnqueueWorktreeQueue(ctx, WorktreeQueueEntry{ID: "later", RepositoryID: "repo", JobID: "later-job", SnapshotDigest: "sha256:later", Paths: []string{"b"}, Mode: 1, RequestKey: "later-key"})
	if err != nil {
		t.Fatal(err)
	}
	staged, _, err := store.UpdateWorktreeQueueEntry(ctx, "repo", later.ID, "head", rev, WorktreeQueueStaged, "")
	if err != nil {
		t.Fatal(err)
	}
	if staged.Revision != rev+1 || len(staged.Entries) != 2 || staged.Entries[0].ID != "head" || staged.Entries[1].State != WorktreeQueueStaged {
		t.Fatalf("tail staging did not persist behind the same head: %#v", staged)
	}
	rev = staged.Revision
	if _, _, err = store.UpdateWorktreeQueueEntry(ctx, "repo", later.ID, "head", rev, WorktreeQueueCommitPending, ""); !errors.Is(err, ErrQueueConflict) {
		t.Fatalf("tail entry reserved the commit slot: %v", err)
	}
	if _, _, err = store.ReplaceWorktreeQueueEntry(ctx, "repo", later.ID, rev, WorktreeQueueEntry{RepositoryID: "repo", JobID: "duplicate-job", SnapshotDigest: "sha256:duplicate", Paths: []string{"a"}, Mode: 1, RequestKey: "duplicate-key"}); !errors.Is(err, ErrQueuePathConflict) {
		t.Fatalf("replacement overlapped another active selection: %v", err)
	}
	replacement := WorktreeQueueEntry{RepositoryID: "repo", JobID: "fresh-job", SnapshotDigest: "sha256:fresh", Paths: []string{"b", "c"}, Mode: 2, RequestKey: "fresh-key"}
	q, entry, err := store.ReplaceWorktreeQueueEntry(ctx, "repo", later.ID, rev, replacement)
	if err != nil || q.Revision != 4 || entry.Sequence != 2 || entry.ID != later.ID || entry.State != WorktreeQueueStaged {
		t.Fatalf("replace changed ordering: %#v %#v err=%v", q, entry, err)
	}
	q, entry, err = store.ReplaceWorktreeQueueEntry(ctx, "repo", later.ID, rev, replacement)
	if err != nil || q.Revision != 4 || entry.JobID != "fresh-job" || entry.State != WorktreeQueueStaged {
		t.Fatalf("replacement retry failed: %#v %#v err=%v", q, entry, err)
	}
	if _, _, err = store.ReplaceWorktreeQueueEntry(ctx, "repo", later.ID, rev-1, WorktreeQueueEntry{RepositoryID: "repo", JobID: "other", SnapshotDigest: "sha256:x", Paths: []string{"x"}, Mode: 1, RequestKey: "other-key"}); !errors.Is(err, ErrQueueConflict) {
		t.Fatalf("stale replacement revision accepted: %v", err)
	}
}

func TestWorktreeQueueRejectsPathOwnershipConflictsTransactionally(t *testing.T) {
	ctx := context.Background()
	store, _ := queueStore(t)
	makeAdmission := func(id, digest, key string, paths []string) (Job, WorktreeQueueEntry) {
		job := Job{ID: id, RepositoryID: "repo", IdempotencyKey: key, InputDigest: digest}
		entry := WorktreeQueueEntry{ID: "entry-" + id, RepositoryID: "repo", JobID: id, SnapshotDigest: digest, Paths: paths, Mode: 1, RequestKey: key}
		return job, entry
	}
	firstJob, firstEntry := makeAdmission("job-1", "digest-1", "key-1", []string{"shared.go"})
	if _, _, _, err := store.CreateWorktreeJobAndEnqueue(ctx, firstJob, firstEntry); err != nil {
		t.Fatal(err)
	}
	secondJob, secondEntry := makeAdmission("job-2", "digest-2", "key-2", []string{"other.go", "shared.go"})
	if _, _, _, err := store.CreateWorktreeJobAndEnqueue(ctx, secondJob, secondEntry); !errors.Is(err, ErrQueuePathConflict) {
		t.Fatalf("concurrent path ownership conflict was accepted: %v", err)
	}
	if _, err := store.GetByIdempotency(ctx, secondJob.IdempotencyKey); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("rejected queue admission left a durable job behind: %v", err)
	}
	queue, err := store.ListWorktreeQueue(ctx, "repo")
	if err != nil || queue.Revision != 1 || len(queue.Entries) != 1 || queue.Entries[0].JobID != firstJob.ID {
		t.Fatalf("rejected admission changed the queue: %#v, %v", queue, err)
	}
}

func TestWorktreeQueueCommitPendingProtectsHeadUntilSettlement(t *testing.T) {
	ctx := context.Background()
	store, _ := queueStore(t)
	head, rev, err := store.EnqueueWorktreeQueue(ctx, WorktreeQueueEntry{ID: "head", RepositoryID: "repo", JobID: "job", SnapshotDigest: "digest", Paths: []string{"a.go"}, Mode: 1, RequestKey: "key"})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err = store.UpdateWorktreeQueueEntry(ctx, "repo", head.ID, head.ID, rev, 5, ""); err != nil {
		t.Fatalf("staged head could not be reserved for commit: %v", err)
	}
	if _, _, err = store.ReplaceWorktreeQueueEntry(ctx, "repo", head.ID, rev+1, WorktreeQueueEntry{RepositoryID: "repo", JobID: "replacement", SnapshotDigest: "replacement-digest", Paths: []string{"a.go"}, Mode: 1, RequestKey: "replacement-key"}); !errors.Is(err, ErrQueueConflict) {
		t.Fatalf("commit-pending head was replaced: %v", err)
	}
	if _, _, err = store.RemoveWorktreeQueueEntry(ctx, "repo", head.ID, rev+1); !errors.Is(err, ErrQueueConflict) {
		t.Fatalf("commit-pending head was removed: %v", err)
	}
	if _, _, err = store.UpdateWorktreeQueueEntry(ctx, "repo", head.ID, head.ID, rev+1, 1, ""); err != nil {
		t.Fatalf("failed commit could not return head to queued state: %v", err)
	}
	queue, err := store.ListWorktreeQueue(ctx, "repo")
	if err != nil || queue.Revision != rev+2 || queue.Entries[0].State != 1 {
		t.Fatalf("failed commit settlement was not durable: %#v, %v", queue, err)
	}
	if _, _, err = store.UpdateWorktreeQueueEntry(ctx, "repo", head.ID, head.ID, queue.Revision, 2, ""); err != nil {
		t.Fatal(err)
	}
	if _, _, err = store.UpdateWorktreeQueueEntry(ctx, "repo", head.ID, head.ID, queue.Revision+1, 5, ""); err != nil {
		t.Fatal(err)
	}
	settled, retired, err := store.RetireWorktreeQueueHead(ctx, "repo", head.ID, queue.Revision+2, WorktreeQueueDispositionCommitted)
	if err != nil || len(settled.Entries) != 0 || retired.State != WorktreeQueueCommitted {
		t.Fatalf("successful commit did not settle queue head: %#v retired=%#v err=%v", settled, retired, err)
	}
}

func TestCommittedHeadLeavesDurableStageDispatchIntentForNextQueuedEntry(t *testing.T) {
	ctx := context.Background()
	store, db := queueStore(t)
	head, revision, err := store.EnqueueWorktreeQueue(ctx, WorktreeQueueEntry{
		ID: "head", RepositoryID: "repo", JobID: "head-job", SnapshotDigest: "head-digest",
		Paths: []string{"head.go"}, RequestKey: "head-request",
	})
	if err != nil {
		t.Fatal(err)
	}
	tail, revision, err := store.EnqueueWorktreeQueue(ctx, WorktreeQueueEntry{
		ID: "tail", RepositoryID: "repo", JobID: "tail-job", SnapshotDigest: "tail-digest",
		Paths: []string{"tail.go"}, RequestKey: "tail-request",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err = store.UpdateWorktreeQueueEntry(ctx, "repo", head.ID, head.ID, revision, WorktreeQueueStaged, ""); err != nil {
		t.Fatal(err)
	}
	revision++
	if _, _, err = store.UpdateWorktreeQueueEntry(ctx, "repo", head.ID, head.ID, revision, WorktreeQueueCommitPending, ""); err != nil {
		t.Fatal(err)
	}
	revision++
	retired, _, err := store.RetireWorktreeQueueHead(ctx, "repo", head.ID, revision, WorktreeQueueDispositionCommitted)
	if err != nil {
		t.Fatal(err)
	}
	if retired.StageDispatchEntryID != tail.ID || len(retired.Entries) != 1 || retired.Entries[0].ID != tail.ID {
		t.Fatalf("committed head did not persist the next stage intent: %+v", retired)
	}

	restarted, err := New(db)
	if err != nil {
		t.Fatal(err)
	}
	reloaded, err := restarted.ListWorktreeQueue(ctx, "repo")
	if err != nil || reloaded.StageDispatchEntryID != tail.ID {
		t.Fatalf("stage intent did not survive store restart: queue=%+v err=%v", reloaded, err)
	}
	staged, _, err := restarted.UpdateWorktreeQueueEntry(ctx, "repo", tail.ID, tail.ID, reloaded.Revision, WorktreeQueueStaged, "")
	if err != nil || staged.StageDispatchEntryID != "" {
		t.Fatalf("confirmed staging did not clear dispatch intent: queue=%+v err=%v", staged, err)
	}
}

func TestFailedDispatchTargetClearsDurableStageIntent(t *testing.T) {
	ctx := context.Background()
	store, _ := queueStore(t)
	head, revision, err := store.EnqueueWorktreeQueue(ctx, WorktreeQueueEntry{
		ID: "head", RepositoryID: "repo", JobID: "head-job", SnapshotDigest: "head-digest",
		Paths: []string{"head.go"}, RequestKey: "head-request",
	})
	if err != nil {
		t.Fatal(err)
	}
	tail, revision, err := store.EnqueueWorktreeQueue(ctx, WorktreeQueueEntry{
		ID: "tail", RepositoryID: "repo", JobID: "tail-job", SnapshotDigest: "tail-digest",
		Paths: []string{"tail.go"}, RequestKey: "tail-request",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err = store.UpdateWorktreeQueueEntry(ctx, "repo", head.ID, head.ID, revision, WorktreeQueueStaged, ""); err != nil {
		t.Fatal(err)
	}
	revision++
	if _, _, err = store.UpdateWorktreeQueueEntry(ctx, "repo", head.ID, head.ID, revision, WorktreeQueueCommitPending, ""); err != nil {
		t.Fatal(err)
	}
	revision++
	retired, _, err := store.RetireWorktreeQueueHead(ctx, "repo", head.ID, revision, WorktreeQueueDispositionCommitted)
	if err != nil || retired.StageDispatchEntryID != tail.ID {
		t.Fatalf("commit did not record dispatch intent: queue=%+v err=%v", retired, err)
	}
	failed, _, err := store.UpdateWorktreeQueueEntry(ctx, "repo", tail.ID, tail.ID, retired.Revision, WorktreeQueueFailed, "stage command failed")
	if err != nil || failed.StageDispatchEntryID != "" {
		t.Fatalf("failed stage retained dispatch intent: queue=%+v err=%v", failed, err)
	}
}

func TestWorktreeQueueStageDispatchColumnMigratesExistingQueueTable(t *testing.T) {
	ctx := context.Background()
	store, db := queueStore(t)
	if _, err := db.ExecContext(ctx, `CREATE TABLE gct_worktree_suggestion_queues (repository_id TEXT PRIMARY KEY, revision INTEGER NOT NULL DEFAULT 0, next_sequence INTEGER NOT NULL DEFAULT 1)`); err != nil {
		t.Fatal(err)
	}
	if _, err := store.ListWorktreeQueue(ctx, "repo"); err != nil {
		t.Fatal(err)
	}
	var dispatchEntryID string
	if err := db.QueryRowContext(ctx, `SELECT stage_dispatch_entry_id FROM gct_worktree_suggestion_queues WHERE repository_id='repo'`).Scan(&dispatchEntryID); err != nil || dispatchEntryID != "" {
		t.Fatalf("additive queue migration did not default intent to empty: value=%q err=%v", dispatchEntryID, err)
	}
}

func TestWorktreeQueueRemovalRetainsHistoryAndReleasesPaths(t *testing.T) {
	ctx := context.Background()
	store, db := queueStore(t)
	entry := WorktreeQueueEntry{ID: "removed-entry", RepositoryID: "repo", JobID: "removed-job", SnapshotDigest: "digest", Paths: []string{"reusable.go"}, Mode: 1, RequestKey: "removed-key"}
	if _, _, err := store.EnqueueWorktreeQueue(ctx, entry); err != nil {
		t.Fatal(err)
	}
	queue, removed, err := store.RemoveWorktreeQueueEntry(ctx, "repo", entry.ID, 1)
	if err != nil || len(queue.Entries) != 0 || removed.State != WorktreeQueueRemoved {
		t.Fatalf("remove did not transition to terminal state: queue=%#v removed=%#v err=%v", queue, removed, err)
	}
	var state WorktreeQueueState
	if err = db.QueryRow(`SELECT state FROM gct_worktree_suggestion_queue_entries WHERE id=?`, entry.ID).Scan(&state); err != nil || state != WorktreeQueueRemoved {
		t.Fatalf("removed history was not retained with its terminal state: state=%d err=%v", state, err)
	}
	entry.ID = "replacement-entry"
	entry.JobID = "replacement-job"
	entry.RequestKey = "replacement-key"
	if _, _, err = store.EnqueueWorktreeQueue(ctx, entry); err != nil {
		t.Fatalf("removal did not release path ownership: %v", err)
	}
	queue, err = store.ListWorktreeQueue(ctx, "repo")
	if err != nil || len(queue.Entries) != 1 || queue.Entries[0].ID != entry.ID {
		t.Fatalf("replacement path was not admitted: queue=%#v err=%v", queue, err)
	}
}

func TestWorktreeQueueMutationsReportMissingEntryAsConflict(t *testing.T) {
	ctx := context.Background()
	store, _ := queueStore(t)
	entry := WorktreeQueueEntry{ID: "present-entry", RepositoryID: "repo", JobID: "job", SnapshotDigest: "digest", Paths: []string{"file.go"}, Mode: 1, RequestKey: "key"}
	if _, _, err := store.EnqueueWorktreeQueue(ctx, entry); err != nil {
		t.Fatal(err)
	}
	if _, _, err := store.RemoveWorktreeQueueEntry(ctx, "repo", "missing-entry", 1); !errors.Is(err, ErrQueueConflict) {
		t.Fatalf("missing queue entry escaped as a storage error: %v", err)
	}
	if _, _, err := store.UpdateWorktreeQueueEntry(ctx, "repo", "missing-entry", "missing-entry", 1, WorktreeQueueStaged, ""); !errors.Is(err, ErrQueueConflict) {
		t.Fatalf("missing queue entry update escaped as a storage error: %v", err)
	}
}

func TestWorktreeQueuePersistsFailureReasonChangesWithRevision(t *testing.T) {
	ctx := context.Background()
	store, _ := queueStore(t)
	entry, rev, err := store.EnqueueWorktreeQueue(ctx, WorktreeQueueEntry{ID: "head", RepositoryID: "repo", JobID: "job", SnapshotDigest: "digest", Paths: []string{"a.go"}, Mode: 1, RequestKey: "key"})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err = store.UpdateWorktreeQueueEntry(ctx, "repo", entry.ID, entry.ID, rev, 4, "first stale reason"); err != nil {
		t.Fatal(err)
	}
	queue, _, err := store.UpdateWorktreeQueueEntry(ctx, "repo", entry.ID, entry.ID, rev+1, 4, "refreshed stale reason")
	if err != nil || queue.Revision != rev+2 || queue.Entries[0].FailureReason != "refreshed stale reason" {
		t.Fatalf("stale reason change was not durably versioned: %#v, %v", queue, err)
	}
}

func TestStageGrantIsBoundToAdmissionAndExactCapture(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "queue.sqlite")
	open := func() (*Store, *sql.DB) {
		t.Helper()
		db, err := sql.Open("sqlite", path)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { db.Close() })
		store, err := New(db)
		if err != nil {
			t.Fatal(err)
		}
		return store, db
	}
	store, db := open()
	entry := WorktreeQueueEntry{
		ID: "stage", RepositoryID: "repo", SelectionID: "stage", SelectionSource: 1,
		SnapshotDigest: "digest", RequestKey: "request", State: WorktreeQueueQueued,
		Paths: []string{"file"}, StageAuthorizedBy: "operator",
		SelectionPayload: `{"snapshot":{"captured_at":"first","digest":"digest"},"captured_worktree":{"file":{"After":"YQ=="}}}`,
	}
	recorded, revision, err := store.EnqueueCapturedSelection(ctx, entry)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, _ := open()
	subject, err := reopened.WorktreeStageGrant(ctx, entry.RepositoryID, entry.ID, entry.SnapshotDigest)
	if err != nil || subject != entry.StageAuthorizedBy {
		t.Fatalf("stored grant = %q, %v", subject, err)
	}
	for _, scope := range [][2]string{{"other", "digest"}, {"repo", "changed"}} {
		subject, err = reopened.WorktreeStageGrant(ctx, scope[0], entry.ID, scope[1])
		if err != nil || subject != "" {
			t.Fatalf("grant crossed its scope: %q, %v", subject, err)
		}
	}
	retry := entry
	retry.SelectionPayload = `{"snapshot":{"captured_at":"later","digest":"digest"},"captured_worktree":{"file":{"After":"YQ=="}}}`
	replayed, replayRevision, err := reopened.EnqueueCapturedSelection(ctx, retry)
	if err != nil || revision != replayRevision || recorded.SelectionPayload != replayed.SelectionPayload {
		t.Fatalf("retry replaced the durable capture: %+v, %d, %v", replayed, replayRevision, err)
	}
	retry.StageAuthorizedBy = ""
	if _, _, err := reopened.EnqueueCapturedSelection(ctx, retry); !errors.Is(err, ErrQueueConflict) {
		t.Fatalf("replay changed stage authority: %v", err)
	}
	if _, err = reopened.ExtendCapturedSelection(ctx, "repo", "stage", "digest", []string{"file", "other"}, "new", entry.SelectionPayload); !errors.Is(err, ErrQueueConflict) {
		t.Fatalf("extension changed a granted capture: %v", err)
	}
}

func TestQueueProjectionObservesDraftProgressAtUnchangedRevision(t *testing.T) {
	store, _ := queueStore(t)
	ctx := t.Context()
	job, _, err := store.Create(ctx, Job{
		ID: "draft", RepositoryID: "repo", IdempotencyKey: "draft", InputDigest: "draft-subject",
		State: Running, UpdatedAt: time.Now().Add(-time.Minute),
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := store.EnqueueWorktreeQueue(ctx, WorktreeQueueEntry{
		ID: "row", RepositoryID: "repo", JobID: job.ID, Paths: []string{"file.go"},
		SnapshotDigest: "capture", RequestKey: "queue", State: WorktreeQueueQueued,
	}); err != nil {
		t.Fatal(err)
	}
	before, err := store.ListWorktreeQueue(ctx, "repo")
	if err != nil || len(before.Entries) != 1 || before.Entries[0].SuggestionStatus != string(Running) {
		t.Fatalf("missing running draft projection: %+v, %v", before, err)
	}
	saved := job
	saved.State = Succeeded
	if changed, err := store.UpdateAdvisory(ctx, job, saved); err != nil || !changed {
		t.Fatalf("persist draft completion: %v, %v", changed, err)
	}
	after, err := store.ListWorktreeQueue(ctx, "repo")
	if err != nil || len(after.Entries) != 1 || after.Revision != before.Revision ||
		after.Entries[0].SuggestionStatus != string(Succeeded) ||
		after.Entries[0].SuggestionObservedAt == before.Entries[0].SuggestionObservedAt {
		t.Fatalf("draft completion altered queue state or was lost: %+v, %v", after, err)
	}
}
