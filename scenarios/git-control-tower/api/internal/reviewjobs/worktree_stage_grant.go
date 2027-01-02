package reviewjobs

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	stagedispatchflow "git-control-tower/internal/reviewjobs/lifecycleflow/stagedispatch/flow/generated"
)

// WorktreeStageGrant returns the subject only for the current queued capture.
// Workers must hold the repository mutation lock from this read through apply.
func (s *Store) WorktreeStageGrant(ctx context.Context, repo, id, digest string) (string, error) {
	if err := s.ensureWorktreeQueue(ctx); err != nil {
		return "", err
	}
	var subject string
	err := s.db.QueryRowContext(ctx, `SELECT g.authorized_by FROM gct_worktree_stage_grants g
		JOIN gct_worktree_suggestion_queue_entries q ON q.id=g.entry_id
		WHERE q.repository_id=? AND q.id=? AND q.state=? AND q.snapshot_digest=?
			AND g.snapshot_digest=q.snapshot_digest`, repo, id, WorktreeQueueQueued, digest).Scan(&subject)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return subject, err
}

// PendingWorktreeStageGrant identifies a candidate to re-read under the
// repository lock. The discovery row alone does not authorize a write.
type PendingWorktreeStageGrant struct {
	RepositoryID, EntryID, SnapshotDigest string
	Fence                                 uint64
}

const worktreeStageDispatchLease = 30 * time.Second

func (s *Store) ListPendingWorktreeStageGrants(ctx context.Context, after string, limit int) ([]PendingWorktreeStageGrant, error) {
	if limit <= 0 || limit > 100 {
		return nil, ErrQueueConflict
	}
	if err := s.ensureWorktreeQueue(ctx); err != nil {
		return nil, err
	}
	// Only page the oldest pending grant per repository. Older grants remain
	// visible to this filter even when they precede the current cursor.
	rows, err := s.db.QueryContext(ctx, `SELECT q.repository_id,q.id,q.snapshot_digest,i.fence
		FROM gct_worktree_stage_grants g JOIN gct_worktree_suggestion_queue_entries q ON q.id=g.entry_id
		JOIN gct_worktree_stage_dispatch_intents i ON i.entry_id=q.id AND i.snapshot_digest=q.snapshot_digest
		WHERE g.entry_id>? AND q.state=? AND q.snapshot_digest=g.snapshot_digest
		AND (i.state IN (?,?,?) OR (i.state=? AND i.lease_until<=?))
		AND NOT EXISTS (
			SELECT 1 FROM gct_worktree_suggestion_queue_entries older
			JOIN gct_worktree_stage_grants prior ON prior.entry_id=older.id AND prior.snapshot_digest=older.snapshot_digest
			WHERE older.repository_id=q.repository_id AND older.sequence<q.sequence AND older.state=?
		)
		ORDER BY g.entry_id LIMIT ?`, after, WorktreeQueueQueued, stagedispatchflow.StageDispatchAuthorized, stagedispatchflow.StageDispatchRetryable, stagedispatchflow.StageDispatchRecovering, stagedispatchflow.StageDispatchDispatching, time.Now().UTC().Format(time.RFC3339Nano), WorktreeQueueQueued, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []PendingWorktreeStageGrant
	for rows.Next() {
		var grant PendingWorktreeStageGrant
		if err := rows.Scan(&grant.RepositoryID, &grant.EntryID, &grant.SnapshotDigest, &grant.Fence); err != nil {
			return nil, err
		}
		out = append(out, grant)
	}
	return out, rows.Err()
}

type WorktreeStageApplyTiming struct {
	StartedAt, ReturnedAt time.Time
}

// RecoverExpiredWorktreeStageDispatch records lease expiry as a durable
// recovery phase. A later claim takes over that phase with a new fence.
func (s *Store) RecoverExpiredWorktreeStageDispatch(ctx context.Context, grant PendingWorktreeStageGrant) error {
	tx, err := s.beginQueueTx(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var state stagedispatchflow.StageDispatchStatus
	var fence int64
	var leaseUntil string
	if err = tx.QueryRowContext(ctx, `SELECT i.state,i.fence,i.lease_until FROM gct_worktree_stage_dispatch_intents i
		JOIN gct_worktree_stage_grants g ON g.entry_id=i.entry_id AND g.snapshot_digest=i.snapshot_digest
		JOIN gct_worktree_suggestion_queue_entries q ON q.id=i.entry_id AND q.repository_id=? AND q.snapshot_digest=i.snapshot_digest
		WHERE i.entry_id=? AND i.snapshot_digest=? AND q.state=?`, grant.RepositoryID, grant.EntryID, grant.SnapshotDigest, WorktreeQueueQueued).Scan(&state, &fence, &leaseUntil); err != nil {
		return err
	}
	if state != stagedispatchflow.StageDispatchDispatching || uint64(fence) != grant.Fence {
		return ErrQueueConflict
	}
	expires, err := time.Parse(time.RFC3339Nano, leaseUntil)
	if err != nil {
		return err
	}
	now := time.Now().UTC()
	if now.Before(expires) {
		return ErrStageDispatchInProgress
	}
	if _, err = stagedispatchflow.TransitionStageDispatchStatus(state, stagedispatchflow.StageDispatchLeaseExpired); err != nil {
		return err
	}
	result, err := tx.ExecContext(ctx, `UPDATE gct_worktree_stage_dispatch_intents SET state=?,lease_until='',updated_at=? WHERE entry_id=? AND snapshot_digest=? AND state=? AND fence=?`, stagedispatchflow.StageDispatchRecovering, now.Format(time.RFC3339Nano), grant.EntryID, grant.SnapshotDigest, state, fence)
	if err != nil {
		return err
	}
	if changed, rowsErr := result.RowsAffected(); rowsErr != nil || changed != 1 {
		if rowsErr != nil {
			return rowsErr
		}
		return ErrQueueConflict
	}
	return tx.Commit()
}

// ClaimWorktreeStageDispatch durably marks dispatch before invoking the index
// writer. The monotonically increasing fence prevents an expired worker from
// settling after a successor has taken over; apply itself is idempotent so an
// expired attempt can be safely replayed from its immutable snapshot.
func (s *Store) ClaimWorktreeStageDispatch(ctx context.Context, grant PendingWorktreeStageGrant) (PendingWorktreeStageGrant, error) {
	tx, err := s.beginQueueTx(ctx)
	if err != nil {
		return PendingWorktreeStageGrant{}, err
	}
	defer tx.Rollback()
	var state stagedispatchflow.StageDispatchStatus
	var fence int64
	var leaseUntil string
	err = tx.QueryRowContext(ctx, `SELECT i.state,i.fence,i.lease_until FROM gct_worktree_stage_dispatch_intents i
		JOIN gct_worktree_stage_grants g ON g.entry_id=i.entry_id AND g.snapshot_digest=i.snapshot_digest
		JOIN gct_worktree_suggestion_queue_entries q ON q.id=i.entry_id AND q.repository_id=? AND q.snapshot_digest=i.snapshot_digest
		WHERE i.entry_id=? AND i.snapshot_digest=? AND q.state=?`, grant.RepositoryID, grant.EntryID, grant.SnapshotDigest, WorktreeQueueQueued).Scan(&state, &fence, &leaseUntil)
	if err != nil {
		return PendingWorktreeStageGrant{}, err
	}
	now := time.Now().UTC()
	event := stagedispatchflow.StageDispatchDispatch
	storedState := state
	switch state {
	case stagedispatchflow.StageDispatchAuthorized, stagedispatchflow.StageDispatchRetryable:
	case stagedispatchflow.StageDispatchDispatching:
		expires, parseErr := time.Parse(time.RFC3339Nano, leaseUntil)
		if parseErr != nil {
			return PendingWorktreeStageGrant{}, parseErr
		}
		if now.Before(expires) {
			return PendingWorktreeStageGrant{}, ErrStageDispatchInProgress
		}
		_ = tx.Rollback()
		// A process exit after expiry leaves a durable recovery intent; a later
		// pass can take it over and advance the generation.
		if err = s.RecoverExpiredWorktreeStageDispatch(ctx, grant); err != nil {
			return PendingWorktreeStageGrant{}, err
		}
		return s.ClaimWorktreeStageDispatch(ctx, grant)
	case stagedispatchflow.StageDispatchRecovering:
		event = stagedispatchflow.StageDispatchTakeover
	default:
		return PendingWorktreeStageGrant{}, ErrQueueConflict
	}
	if _, err = stagedispatchflow.TransitionStageDispatchStatus(state, event); err != nil {
		return PendingWorktreeStageGrant{}, err
	}
	if fence < 0 || fence == 1<<63-1 {
		return PendingWorktreeStageGrant{}, ErrQueueConflict
	}
	nextFence := uint64(fence + 1)
	nextLease := now.Add(worktreeStageDispatchLease).Format(time.RFC3339Nano)
	result, err := tx.ExecContext(ctx, `UPDATE gct_worktree_stage_dispatch_intents SET state=?,fence=?,lease_until=?,failure_reason='',updated_at=? WHERE entry_id=? AND snapshot_digest=? AND state=? AND fence=?`, stagedispatchflow.StageDispatchDispatching, nextFence, nextLease, now.Format(time.RFC3339Nano), grant.EntryID, grant.SnapshotDigest, storedState, fence)
	if err != nil {
		return PendingWorktreeStageGrant{}, err
	}
	if changed, rowsErr := result.RowsAffected(); rowsErr != nil || changed != 1 {
		if rowsErr != nil {
			return PendingWorktreeStageGrant{}, rowsErr
		}
		return PendingWorktreeStageGrant{}, ErrQueueConflict
	}
	if err = tx.Commit(); err != nil {
		return PendingWorktreeStageGrant{}, err
	}
	grant.Fence = nextFence
	return grant, nil
}

// FailWorktreeStageDispatch keeps a failed or uncertain index apply retryable.
// The captured writer is idempotent, and the fence prevents late failure
// reports from an abandoned worker changing a newer dispatch.
func (s *Store) FailWorktreeStageDispatch(ctx context.Context, grant PendingWorktreeStageGrant, reason string) error {
	if reason == "" {
		reason = "Index apply did not return a confirmed result."
	}
	return s.settleWorktreeStageDispatchIntent(ctx, grant, stagedispatchflow.StageDispatchApplyFailed, stagedispatchflow.StageDispatchRetryable, reason)
}

func (s *Store) settleWorktreeStageDispatchIntent(ctx context.Context, grant PendingWorktreeStageGrant, event stagedispatchflow.StageDispatchEvent, target stagedispatchflow.StageDispatchStatus, reason string) error {
	tx, err := s.beginQueueTx(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var state stagedispatchflow.StageDispatchStatus
	var fence int64
	if err = tx.QueryRowContext(ctx, `SELECT state,fence FROM gct_worktree_stage_dispatch_intents WHERE entry_id=? AND snapshot_digest=?`, grant.EntryID, grant.SnapshotDigest).Scan(&state, &fence); err != nil {
		return err
	}
	if uint64(fence) != grant.Fence {
		_, transitionErr := stagedispatchflow.TransitionStageDispatchStatus(stagedispatchflow.StageDispatchDispatching, stagedispatchflow.StageDispatchSettleStaleGeneration)
		if transitionErr == nil {
			return fmt.Errorf("formal stage-dispatch contract accepted a stale generation: %w", ErrQueueConflict)
		}
		return ErrQueueConflict
	}
	if _, err = stagedispatchflow.TransitionStageDispatchStatus(state, event); err != nil {
		return err
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	result, err := tx.ExecContext(ctx, `UPDATE gct_worktree_stage_dispatch_intents SET state=?,lease_until='',failure_reason=?,updated_at=? WHERE entry_id=? AND snapshot_digest=? AND state=? AND fence=?`, target, reason, now, grant.EntryID, grant.SnapshotDigest, state, fence)
	if err != nil {
		return err
	}
	if changed, rowsErr := result.RowsAffected(); rowsErr != nil || changed != 1 {
		if rowsErr != nil {
			return rowsErr
		}
		return ErrQueueConflict
	}
	return tx.Commit()
}

// SettleWorktreeStageGrant changes only the granted row and its matching
// dispatch marker. Suggestion attachment and disjoint admissions may change
// queue revision while a stage is running.
func (s *Store) SettleWorktreeStageGrant(ctx context.Context, grant PendingWorktreeStageGrant, reason string, timing *WorktreeStageApplyTiming) error {
	state := WorktreeQueueStaged
	if reason != "" {
		state = WorktreeQueueStale
	}
	tx, err := s.beginQueueTx(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var intentState stagedispatchflow.StageDispatchStatus
	var intentFence int64
	if err = tx.QueryRowContext(ctx, `SELECT state,fence FROM gct_worktree_stage_dispatch_intents WHERE entry_id=? AND snapshot_digest=?`, grant.EntryID, grant.SnapshotDigest).Scan(&intentState, &intentFence); err != nil {
		return err
	}
	if uint64(intentFence) != grant.Fence {
		_, transitionErr := stagedispatchflow.TransitionStageDispatchStatus(stagedispatchflow.StageDispatchDispatching, stagedispatchflow.StageDispatchSettleStaleGeneration)
		if transitionErr == nil {
			return fmt.Errorf("formal stage-dispatch contract accepted a stale generation: %w", ErrQueueConflict)
		}
		return ErrQueueConflict
	}
	intentEvent, intentTarget := stagedispatchflow.StageDispatchSettleCurrentGeneration, stagedispatchflow.StageDispatchSettled
	if reason != "" {
		intentEvent, intentTarget = stagedispatchflow.StageDispatchSelectionMismatch, stagedispatchflow.StageDispatchStale
	}
	if _, err = stagedispatchflow.TransitionStageDispatchStatus(intentState, intentEvent); err != nil {
		return err
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	result, err := tx.ExecContext(ctx, `UPDATE gct_worktree_suggestion_queue_entries SET state=?,failure_reason=?,updated_at=?,
		first_staged_at=CASE WHEN ?=? THEN COALESCE(first_staged_at,?) ELSE first_staged_at END
		WHERE repository_id=? AND id=? AND snapshot_digest=? AND state=?
		AND EXISTS(SELECT 1 FROM gct_worktree_stage_grants WHERE entry_id=? AND snapshot_digest=?)`,
		state, reason, now, state, WorktreeQueueStaged, now,
		grant.RepositoryID, grant.EntryID, grant.SnapshotDigest, WorktreeQueueQueued, grant.EntryID, grant.SnapshotDigest)
	if err != nil {
		return err
	}
	count, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if count != 1 {
		return ErrQueueConflict
	}
	intentResult, err := tx.ExecContext(ctx, `UPDATE gct_worktree_stage_dispatch_intents SET state=?,lease_until='',failure_reason=?,updated_at=? WHERE entry_id=? AND snapshot_digest=? AND state=? AND fence=?`, intentTarget, reason, now, grant.EntryID, grant.SnapshotDigest, intentState, intentFence)
	if err != nil {
		return err
	}
	if changed, rowsErr := intentResult.RowsAffected(); rowsErr != nil || changed != 1 {
		if rowsErr != nil {
			return rowsErr
		}
		return ErrQueueConflict
	}
	if _, err := tx.ExecContext(ctx, `UPDATE gct_worktree_suggestion_queues
		SET revision=revision+1,stage_dispatch_entry_id=CASE WHEN stage_dispatch_entry_id=? THEN '' ELSE stage_dispatch_entry_id END
		WHERE repository_id=?`, grant.EntryID, grant.RepositoryID); err != nil {
		return err
	}
	if state == WorktreeQueueStaged && timing != nil {
		if _, err := tx.ExecContext(ctx, `INSERT INTO gct_worktree_stage_apply_receipts(entry_id,snapshot_digest,started_at,returned_at)
			VALUES(?,?,?,?) ON CONFLICT(entry_id) DO UPDATE SET snapshot_digest=excluded.snapshot_digest,
			started_at=excluded.started_at,returned_at=excluded.returned_at
			WHERE gct_worktree_stage_apply_receipts.snapshot_digest<>excluded.snapshot_digest`,
			grant.EntryID, grant.SnapshotDigest, timing.StartedAt.UTC().Format(time.RFC3339Nano),
			timing.ReturnedAt.UTC().Format(time.RFC3339Nano)); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// ReplayStageCapture returns the original admission when the same operator
// repeats the same stage action. Its immutable payload may already be in the
// index, so replay must happen before inspecting the current worktree.
func (s *Store) ReplayStageCapture(ctx context.Context, incoming WorktreeQueueEntry) (WorktreeQueueEntry, bool, error) {
	if err := s.ensureWorktreeQueue(ctx); err != nil {
		return WorktreeQueueEntry{}, false, err
	}
	var entry WorktreeQueueEntry
	var paths, grantDigest string
	entry.RepositoryID = incoming.RepositoryID
	err := s.db.QueryRowContext(ctx, `SELECT q.id,q.snapshot_digest,q.state,q.failure_reason,q.paths_json,
		q.suggestion_authorized_by,p.selection_id,p.source,COALESCE(g.authorized_by,''),COALESCE(g.snapshot_digest,'')
		FROM gct_worktree_selection_payloads p JOIN gct_worktree_suggestion_queue_entries q ON q.id=p.entry_id
		LEFT JOIN gct_worktree_stage_grants g ON g.entry_id=q.id
		WHERE q.repository_id=? AND p.selection_id=?`, incoming.RepositoryID, incoming.SelectionID).
		Scan(&entry.ID, &entry.SnapshotDigest, &entry.State, &entry.FailureReason, &paths, &entry.SuggestionAuthorizedBy,
			&entry.SelectionID, &entry.SelectionSource, &entry.StageAuthorizedBy, &grantDigest)
	if errors.Is(err, sql.ErrNoRows) {
		return WorktreeQueueEntry{}, false, nil
	}
	if err != nil {
		return WorktreeQueueEntry{}, false, err
	}
	if err := json.Unmarshal([]byte(paths), &entry.Paths); err != nil {
		return WorktreeQueueEntry{}, true, err
	}
	if err := validateWorktreeQueuePaths(entry.Paths); err != nil {
		return WorktreeQueueEntry{}, true, err
	}
	if !entry.State.Valid() || entry.StageAuthorizedBy == "" || entry.StageAuthorizedBy != incoming.StageAuthorizedBy ||
		entry.SuggestionAuthorizedBy != incoming.SuggestionAuthorizedBy || grantDigest != entry.SnapshotDigest ||
		entry.SelectionSource != incoming.SelectionSource || !sameWorktreeQueuePaths(entry.Paths, incoming.Paths) {
		return WorktreeQueueEntry{}, true, ErrQueueConflict
	}
	return entry, true, nil
}
