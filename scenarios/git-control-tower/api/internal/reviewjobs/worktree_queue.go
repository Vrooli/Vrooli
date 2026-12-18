package reviewjobs

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	commitflow "git-control-tower/internal/reviewjobs/commitflow/flow/generated"
	stagedispatchflow "git-control-tower/internal/reviewjobs/lifecycleflow/stagedispatch/flow/generated"
	startclaimflow "git-control-tower/internal/reviewjobs/lifecycleflow/startclaim/flow/generated"
	unstageflow "git-control-tower/internal/reviewjobs/unstageflow/flow/generated"
	stageflow "git-control-tower/internal/reviewjobs/worktreeflow/flow/generated"
	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/git-control-tower/v1/advisory"
)

var (
	ErrQueueConflict             = errors.New("worktree suggestion queue conflict")
	ErrQueueSnapshotChanged      = errors.New("queue snapshot changed")
	ErrSuggestionStartInProgress = errors.New("queued selection suggestion start is in progress")
	ErrStageDispatchInProgress   = errors.New("queued selection stage dispatch is in progress")
	ErrQueuePathConflict         = errors.New("a path already belongs to another active queue entry")
)

const worktreeQueueStartClaimLease = 30 * time.Second

type WorktreeQueueEntry struct {
	ID, RepositoryID, JobID, SnapshotDigest string
	SuggestionAuthorizedBy                  string
	SuggestionAuthorizedAt                  string
	StageAuthorizedBy                       string
	SuggestionStatus, SuggestionObservedAt  string
	SelectionID                             string
	SelectionSource                         int32
	SelectionPayload                        string
	Paths                                   []string
	Mode                                    int32
	RequestKey                              string
	Sequence                                uint64
	State                                   WorktreeQueueState
	FailureReason                           string
	CreatedAt, UpdatedAt                    time.Time
}

// WorktreeQueueState owns the entry lifecycle. Values through commit-pending
// are the protobuf contract; committed and removed are internal persisted
// terminal values that replace the legacy membership flags.
type WorktreeQueueState int32

const (
	WorktreeQueueQueued WorktreeQueueState = iota + 1
	WorktreeQueueStaged
	WorktreeQueueFailed
	WorktreeQueueStale
	WorktreeQueueCommitPending
	WorktreeQueueCommitted
	WorktreeQueueRemoved
	WorktreeQueueAwaitingUnstage
)

func (state WorktreeQueueState) Valid() bool {
	return state >= WorktreeQueueQueued && state <= WorktreeQueueAwaitingUnstage
}

func (state WorktreeQueueState) Active() bool {
	return state.Valid() && state != WorktreeQueueCommitted && state != WorktreeQueueRemoved
}

type WorktreeQueueDisposition int32

const (
	WorktreeQueueDispositionCommitted WorktreeQueueDisposition = iota + 1
	WorktreeQueueDispositionRemoved
)

func (state WorktreeQueueState) CanTransitionTo(next WorktreeQueueState) bool {
	if state < WorktreeQueueQueued || state > WorktreeQueueAwaitingUnstage || next < WorktreeQueueQueued || next > WorktreeQueueAwaitingUnstage {
		return false
	}
	if state == WorktreeQueueAwaitingUnstage {
		from, fromOK := unstageQueueState(state)
		to, toOK := unstageQueueState(next)
		return fromOK && toOK && formalTransitionExists(from, to, unstageflow.AllUnstageHandoffEvents(), unstageflow.TransitionUnstageHandoffStatus)
	}
	if state == WorktreeQueueCommitPending || state == WorktreeQueueCommitted || next == WorktreeQueueCommitPending || next == WorktreeQueueCommitted {
		from, fromOK := commitQueueState(state)
		to, toOK := commitQueueState(next)
		return fromOK && toOK && formalTransitionExists(from, to, commitflow.AllCommitReservationEvents(), commitflow.TransitionCommitReservationStatus)
	}
	from, fromOK := stageQueueState(state)
	to, toOK := stageQueueState(next)
	return fromOK && toOK && formalTransitionExists(from, to, stageflow.AllWorktreeStageEvents(), stageflow.TransitionWorktreeStageStatus)
}

func formalTransitionExists[S comparable, E comparable](from, to S, events []E, transition func(S, E) (S, error)) bool {
	for _, event := range events {
		next, err := transition(from, event)
		if err == nil && next == to {
			return true
		}
	}
	return false
}

func stageQueueState(state WorktreeQueueState) (stageflow.WorktreeStageStatus, bool) {
	switch state {
	case WorktreeQueueQueued:
		return stageflow.WorktreeStageQueued, true
	case WorktreeQueueStaged:
		return stageflow.WorktreeStageStaged, true
	case WorktreeQueueFailed:
		return stageflow.WorktreeStageFailed, true
	case WorktreeQueueStale:
		return stageflow.WorktreeStageStale, true
	case WorktreeQueueRemoved:
		return stageflow.WorktreeStageRemoved, true
	default:
		return "", false
	}
}

func commitQueueState(state WorktreeQueueState) (commitflow.Status, bool) {
	switch state {
	case WorktreeQueueQueued:
		return commitflow.CommitReservationQueued, true
	case WorktreeQueueStaged:
		return commitflow.CommitReservationStaged, true
	case WorktreeQueueCommitPending:
		return commitflow.CommitReservationCommitPending, true
	case WorktreeQueueCommitted:
		return commitflow.CommitReservationCommitted, true
	case WorktreeQueueStale:
		return commitflow.CommitReservationStale, true
	case WorktreeQueueRemoved:
		return commitflow.CommitReservationRemoved, true
	default:
		return "", false
	}
}

func unstageQueueState(state WorktreeQueueState) (unstageflow.Status, bool) {
	switch state {
	case WorktreeQueueAwaitingUnstage:
		return unstageflow.UnstageHandoffAwaitingUnstage, true
	case WorktreeQueueQueued:
		return unstageflow.UnstageHandoffQueued, true
	case WorktreeQueueFailed:
		return unstageflow.UnstageHandoffFailed, true
	case WorktreeQueueStale:
		return unstageflow.UnstageHandoffStale, true
	case WorktreeQueueRemoved:
		return unstageflow.UnstageHandoffRemoved, true
	default:
		return "", false
	}
}

type WorktreeQueue struct {
	RepositoryID         string
	Revision             uint64
	StageDispatchEntryID string
	Entries              []WorktreeQueueEntry
}

func (s *Store) ListWorktreeQueue(ctx context.Context, repo string) (WorktreeQueue, error) {
	if strings.TrimSpace(repo) == "" {
		return WorktreeQueue{}, fmt.Errorf("repository id is required")
	}
	if err := s.ensureWorktreeQueue(ctx); err != nil {
		return WorktreeQueue{}, err
	}
	if _, err := s.db.ExecContext(ctx, `INSERT INTO gct_worktree_suggestion_queues(repository_id) VALUES(?) ON CONFLICT(repository_id) DO NOTHING`, repo); err != nil {
		return WorktreeQueue{}, err
	}
	var out WorktreeQueue
	out.RepositoryID = repo
	if err := s.db.QueryRowContext(ctx, `SELECT revision,stage_dispatch_entry_id FROM gct_worktree_suggestion_queues WHERE repository_id=?`, repo).Scan(&out.Revision, &out.StageDispatchEntryID); err != nil {
		return WorktreeQueue{}, err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT q.id,q.job_id,q.snapshot_digest,q.paths_json,q.mode,q.request_key,q.sequence,q.state,q.failure_reason,q.created_at,q.updated_at,COALESCE(p.selection_id,''),COALESCE(p.source,0),COALESCE(p.payload_json,''),q.suggestion_authorized_by,q.suggestion_authorized_at,COALESCE(g.authorized_by,''),COALESCE(j.state,''),COALESCE(j.updated_at,'') FROM gct_worktree_suggestion_queue_entries q LEFT JOIN gct_worktree_selection_payloads p ON p.entry_id=q.id LEFT JOIN gct_worktree_stage_grants g ON g.entry_id=q.id AND g.snapshot_digest=q.snapshot_digest LEFT JOIN gct_review_jobs j ON j.id=q.job_id AND j.repository_id=q.repository_id WHERE q.repository_id=? AND q.state NOT IN (?,?) ORDER BY q.sequence ASC`, repo, WorktreeQueueCommitted, WorktreeQueueRemoved)
	if err != nil {
		return WorktreeQueue{}, err
	}
	defer rows.Close()
	for rows.Next() {
		e, err := scanActiveQueueEntry(rows, repo)
		if err != nil {
			return WorktreeQueue{}, err
		}
		out.Entries = append(out.Entries, e)
	}
	return out, rows.Err()
}

type AuthorizedSuggestionStart struct {
	EntryID, CreatedAt                        string
	RepositoryID, SelectionID, SnapshotDigest string
}

// ListAuthorizedSuggestionStarts returns persisted Queue + Quick requests
// without a job. A cursor lets a later pass move beyond rows that keep failing.
func (s *Store) ListAuthorizedSuggestionStarts(ctx context.Context, limit int, after AuthorizedSuggestionStart) ([]AuthorizedSuggestionStart, error) {
	if limit <= 0 {
		return nil, fmt.Errorf("positive authorized-start limit is required")
	}
	if err := s.ensureWorktreeQueue(ctx); err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT q.id,q.created_at,q.repository_id,p.selection_id,q.snapshot_digest
		FROM gct_worktree_suggestion_queue_entries q
		JOIN gct_worktree_selection_payloads p ON p.entry_id=q.id
		WHERE q.mode=? AND q.suggestion_authorized_by<>'' AND q.suggestion_authorized_at<>''
		  AND COALESCE(q.job_id,'')='' AND q.state IN (?,?)
		  AND (q.created_at>? OR (q.created_at=? AND q.id>?))
		ORDER BY q.created_at,q.id LIMIT ?`,
		1, WorktreeQueueQueued, WorktreeQueueStaged, after.CreatedAt, after.CreatedAt, after.EntryID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []AuthorizedSuggestionStart
	for rows.Next() {
		var entry AuthorizedSuggestionStart
		if err := rows.Scan(&entry.EntryID, &entry.CreatedAt, &entry.RepositoryID, &entry.SelectionID, &entry.SnapshotDigest); err != nil {
			return nil, err
		}
		out = append(out, entry)
	}
	return out, rows.Err()
}

func (s *Store) EnqueueWorktreeQueue(ctx context.Context, entry WorktreeQueueEntry) (WorktreeQueueEntry, uint64, error) {
	if entry.RepositoryID == "" || entry.JobID == "" || entry.SnapshotDigest == "" || entry.RequestKey == "" || entry.ID == "" || len(entry.Paths) == 0 {
		return WorktreeQueueEntry{}, 0, fmt.Errorf("complete worktree queue entry is required")
	}
	if err := validateWorktreeQueuePaths(entry.Paths); err != nil {
		return WorktreeQueueEntry{}, 0, err
	}
	return s.enqueueQueueEntry(ctx, entry)
}

// EnqueueCapturedSelection records immutable capture bytes in the authoritative
// ordered queue without creating or dispatching a review job.
func (s *Store) EnqueueCapturedSelection(ctx context.Context, entry WorktreeQueueEntry) (WorktreeQueueEntry, uint64, error) {
	if entry.JobID != "" || entry.SelectionID == "" || entry.SelectionPayload == "" || (entry.State != WorktreeQueueQueued && entry.State != WorktreeQueueAwaitingUnstage) {
		return WorktreeQueueEntry{}, 0, fmt.Errorf("captured queue selection identity and payload are required")
	}
	return s.enqueueQueueEntry(ctx, entry)
}

// PrependCapturedCommitHead promotes the already-staged active commit into the
// durable queue before any work-ahead selections. Reordering and insertion are
// one transaction, so concurrent queue admissions cannot observe a tail as the
// commit head. Replays use the stable request key and do not shift the queue
// again.
func (s *Store) PrependCapturedCommitHead(ctx context.Context, entry WorktreeQueueEntry) (WorktreeQueueEntry, uint64, error) {
	if entry.JobID != "" || entry.SelectionID == "" || entry.SelectionPayload == "" || entry.State != WorktreeQueueStaged {
		return WorktreeQueueEntry{}, 0, fmt.Errorf("captured staged commit head identity and payload are required")
	}
	if err := validateQueueAdmission(entry); err != nil {
		return WorktreeQueueEntry{}, 0, err
	}
	tx, err := s.beginQueueTx(ctx)
	if err != nil {
		return WorktreeQueueEntry{}, 0, err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, `INSERT INTO gct_worktree_suggestion_queues(repository_id) VALUES(?) ON CONFLICT(repository_id) DO NOTHING`, entry.RepositoryID); err != nil {
		return WorktreeQueueEntry{}, 0, err
	}
	if replayed, found, replayErr := replayWorktreeQueueRequestTx(ctx, tx, entry); replayErr != nil {
		return WorktreeQueueEntry{}, replayed.revision, replayErr
	} else if found {
		if err = tx.Commit(); err != nil {
			return WorktreeQueueEntry{}, 0, err
		}
		return replayed.entry, replayed.revision, nil
	}
	var pendingCommits int
	if err = tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM gct_worktree_suggestion_queue_entries WHERE repository_id=? AND state=?`, entry.RepositoryID, WorktreeQueueCommitPending).Scan(&pendingCommits); err != nil {
		return WorktreeQueueEntry{}, 0, err
	}
	if pendingCommits > 0 {
		return WorktreeQueueEntry{}, 0, ErrQueueConflict
	}
	if err = ensureWorktreePathsAvailable(ctx, tx, entry.RepositoryID, "", entry.Paths); err != nil {
		return WorktreeQueueEntry{}, 0, err
	}
	var nextSequence uint64
	if err = tx.QueryRowContext(ctx, `SELECT next_sequence FROM gct_worktree_suggestion_queues WHERE repository_id=?`, entry.RepositoryID).Scan(&nextSequence); err != nil {
		return WorktreeQueueEntry{}, 0, err
	}
	// Move all existing rows out of the positive sequence range before shifting
	// them by one. This avoids transient UNIQUE(repository_id, sequence)
	// collisions while preserving their relative order.
	if _, err = tx.ExecContext(ctx, `UPDATE gct_worktree_suggestion_queue_entries SET sequence=-sequence WHERE repository_id=?`, entry.RepositoryID); err != nil {
		return WorktreeQueueEntry{}, 0, err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE gct_worktree_suggestion_queue_entries SET sequence=-sequence+1 WHERE repository_id=?`, entry.RepositoryID); err != nil {
		return WorktreeQueueEntry{}, 0, err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE gct_worktree_suggestion_queues SET next_sequence=1 WHERE repository_id=?`, entry.RepositoryID); err != nil {
		return WorktreeQueueEntry{}, 0, err
	}
	entry.State = WorktreeQueueStaged
	queued, revision, err := insertWorktreeQueueEntryTx(ctx, tx, entry)
	if err != nil {
		return WorktreeQueueEntry{}, revision, err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE gct_worktree_suggestion_queues SET next_sequence=? WHERE repository_id=?`, nextSequence+1, entry.RepositoryID); err != nil {
		return WorktreeQueueEntry{}, 0, err
	}
	if err = tx.Commit(); err != nil {
		return WorktreeQueueEntry{}, 0, err
	}
	return queued, revision, nil
}

// FinalizeCapturedSelection is idempotent after unstage succeeds. It changes
// only the lifecycle state and payload, preserving the entry's queue position.
func (s *Store) FinalizeCapturedSelection(ctx context.Context, repo, id, digest, payload string) (WorktreeQueue, error) {
	tx, err := s.beginQueueTx(ctx)
	if err != nil {
		return WorktreeQueue{}, err
	}
	defer tx.Rollback()
	var got string
	var state WorktreeQueueState
	if err = tx.QueryRowContext(ctx, `SELECT snapshot_digest,state FROM gct_worktree_suggestion_queue_entries WHERE repository_id=? AND id=?`, repo, id).Scan(&got, &state); err != nil {
		return WorktreeQueue{}, err
	}
	if got != digest {
		return WorktreeQueue{}, ErrQueueConflict
	}
	if state != WorktreeQueueAwaitingUnstage && state != WorktreeQueueQueued {
		return WorktreeQueue{}, ErrQueueConflict
	}
	if state == WorktreeQueueAwaitingUnstage {
		if err := finalizeSelection(ctx, tx, repo, id, payload); err != nil {
			return WorktreeQueue{}, err
		}
	}
	return commitQueue(ctx, tx, repo)
}

// ExtendCapturedSelection replaces a captured queue entry with a wider capture.
// It is only valid before an agent starts (state queued, no job), and it
// re-checks path ownership in the same transaction so two queued groups can
// never own the same file.
func (s *Store) ExtendCapturedSelection(ctx context.Context, repo, id, expectedDigest string, paths []string, digest, payload string) (WorktreeQueue, error) {
	return s.ExtendCapturedSelectionWithAuthorization(ctx, repo, id, expectedDigest, paths, digest, payload, 0, "")
}

func (s *Store) ExtendCapturedSelectionWithAuthorization(ctx context.Context, repo, id, expectedDigest string, paths []string, digest, payload string, mode int32, authorizedBy string) (WorktreeQueue, error) {
	if expectedDigest == "" || digest == "" || payload == "" {
		return WorktreeQueue{}, fmt.Errorf("captured selection digest and payload are required")
	}
	if mode != 0 && (mode != 1 || strings.TrimSpace(authorizedBy) == "") {
		return WorktreeQueue{}, fmt.Errorf("Quick start authorization requires a verified operator identity")
	}
	if err := validateWorktreeQueuePaths(paths); err != nil {
		return WorktreeQueue{}, err
	}
	tx, err := s.beginQueueTx(ctx)
	if err != nil {
		return WorktreeQueue{}, err
	}
	defer tx.Rollback()
	claimActive, err := worktreeSelectionStartClaimActiveTx(ctx, tx, id, time.Now().UTC())
	if err != nil {
		return WorktreeQueue{}, err
	}
	if claimActive {
		return WorktreeQueue{}, fmt.Errorf("%w: %w", ErrSuggestionStartInProgress, ErrQueueConflict)
	}
	if err := checkExtendableSelection(ctx, tx, repo, id, expectedDigest); err != nil {
		return WorktreeQueue{}, err
	}
	var stageGranted bool
	if err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM gct_worktree_stage_grants WHERE entry_id=?)`, id).Scan(&stageGranted); err != nil {
		return WorktreeQueue{}, err
	}
	if stageGranted {
		return WorktreeQueue{}, fmt.Errorf("a stage-authorized capture cannot be extended: %w", ErrQueueConflict)
	}
	var currentMode int32
	var currentAuthorization string
	if err = tx.QueryRowContext(ctx, `SELECT mode,suggestion_authorized_by FROM gct_worktree_suggestion_queue_entries WHERE repository_id=? AND id=?`, repo, id).Scan(&currentMode, &currentAuthorization); err != nil {
		return WorktreeQueue{}, err
	}
	if currentMode == 1 && currentAuthorization != "" && mode == 0 {
		return WorktreeQueue{}, fmt.Errorf("an authorized Quick selection requires fresh explicit authorization when its subject changes: %w", ErrQueueConflict)
	}
	if err = ensureWorktreePathsAvailable(ctx, tx, repo, id, paths); err != nil {
		return WorktreeQueue{}, err
	}
	if err := writeExtendedSelection(ctx, tx, repo, id, paths, digest, payload); err != nil {
		return WorktreeQueue{}, err
	}
	if mode != 0 {
		if _, err = tx.ExecContext(ctx, `UPDATE gct_worktree_suggestion_queue_entries SET mode=?,suggestion_authorized_by=?,suggestion_authorized_at=? WHERE repository_id=? AND id=?`, mode, authorizedBy, time.Now().UTC().Format(time.RFC3339Nano), repo, id); err != nil {
			return WorktreeQueue{}, err
		}
	}
	if err = incrementQueueRevision(ctx, tx, repo); err != nil {
		return WorktreeQueue{}, err
	}
	return commitQueue(ctx, tx, repo)
}

// worktreeSelectionStartClaimActiveTx lazily clears abandoned claims at the
// point where they would block a queue mutation. Start retry already reclaims
// expired claims; extension must use the same lease rule or a crashed start
// would leave an otherwise editable selection frozen forever.
func worktreeSelectionStartClaimActiveTx(ctx context.Context, tx *sql.Tx, entryID string, now time.Time) (bool, error) {
	var requestKey, claimedAtText string
	err := tx.QueryRowContext(ctx, `SELECT request_key,claimed_at FROM gct_worktree_suggestion_start_claims WHERE entry_id=?`, entryID).Scan(&requestKey, &claimedAtText)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	claimedAt, err := time.Parse(time.RFC3339Nano, claimedAtText)
	if err != nil {
		return false, fmt.Errorf("parse queued selection start claim time: %w", err)
	}
	if now.Sub(claimedAt) < worktreeQueueStartClaimLease {
		if _, transitionErr := startclaimflow.TransitionStartClaimStatus(startclaimflow.StartClaimClaimed, startclaimflow.StartClaimResumeSameKey); transitionErr != nil {
			return false, transitionErr
		}
		return true, nil
	}
	if _, err := startclaimflow.TransitionStartClaimStatus(startclaimflow.StartClaimClaimed, startclaimflow.StartClaimExpireLease); err != nil {
		return false, err
	}
	if _, err := startclaimflow.TransitionStartClaimStatus(startclaimflow.StartClaimExpired, startclaimflow.StartClaimCleanupExpired); err != nil {
		return false, err
	}
	result, err := tx.ExecContext(ctx, `DELETE FROM gct_worktree_suggestion_start_claims WHERE entry_id=? AND request_key=? AND claimed_at=?`, entryID, requestKey, claimedAtText)
	if err != nil {
		return false, err
	}
	if deleted, err := result.RowsAffected(); err != nil {
		return false, err
	} else if deleted != 1 {
		return false, ErrQueueConflict
	}
	return false, nil
}

// ClaimWorktreeSelectionStart freezes a captured selection before potentially
// slow context retrieval. Replays with the same request key resume the claim;
// another request cannot extend or replace the in-flight selection.
func (s *Store) ClaimWorktreeSelectionStart(ctx context.Context, repo, entryID, selectionID, snapshotDigest, requestKey string) error {
	if strings.TrimSpace(repo) == "" || strings.TrimSpace(entryID) == "" || strings.TrimSpace(selectionID) == "" || strings.TrimSpace(snapshotDigest) == "" || strings.TrimSpace(requestKey) == "" {
		return fmt.Errorf("repository, selection, snapshot, and request identities are required")
	}
	tx, err := s.beginQueueTx(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var storedSelectionID, storedDigest string
	var state WorktreeQueueState
	err = tx.QueryRowContext(ctx, `SELECT p.selection_id,q.snapshot_digest,q.state FROM gct_worktree_suggestion_queue_entries q JOIN gct_worktree_selection_payloads p ON p.entry_id=q.id WHERE q.repository_id=? AND q.id=?`, repo, entryID).Scan(&storedSelectionID, &storedDigest, &state)
	if err != nil {
		return err
	}
	eligibleState := state == WorktreeQueueQueued || state == WorktreeQueueStaged || state == WorktreeQueueFailed
	if storedSelectionID != selectionID || storedDigest != snapshotDigest || !eligibleState {
		return ErrQueueConflict
	}
	now := time.Now().UTC()
	if _, err = startclaimflow.TransitionStartClaimStatus(startclaimflow.StartClaimUnclaimed, startclaimflow.StartClaimClaim); err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO gct_worktree_suggestion_start_claims(entry_id,request_key,claimed_at) VALUES(?,?,?) ON CONFLICT(entry_id) DO NOTHING`, entryID, requestKey, now.Format(time.RFC3339Nano))
	if err != nil {
		return err
	}
	var currentRequestKey, claimedAtText string
	if err = tx.QueryRowContext(ctx, `SELECT request_key,claimed_at FROM gct_worktree_suggestion_start_claims WHERE entry_id=?`, entryID).Scan(&currentRequestKey, &claimedAtText); err != nil {
		return err
	}
	if currentRequestKey != requestKey {
		claimedAt, parseErr := time.Parse(time.RFC3339Nano, claimedAtText)
		if parseErr != nil {
			return fmt.Errorf("parse queued selection start claim time: %w", parseErr)
		}
		if now.Sub(claimedAt) < worktreeQueueStartClaimLease {
			_, transitionErr := startclaimflow.TransitionStartClaimStatus(startclaimflow.StartClaimClaimed, startclaimflow.StartClaimDifferentKeyConflict)
			if transitionErr == nil {
				return fmt.Errorf("formal start-claim contract accepted a conflicting request key: %w", ErrQueueConflict)
			}
			return ErrQueueConflict
		}
		if _, transitionErr := startclaimflow.TransitionStartClaimStatus(startclaimflow.StartClaimClaimed, startclaimflow.StartClaimExpireLease); transitionErr != nil {
			return transitionErr
		}
		if _, transitionErr := startclaimflow.TransitionStartClaimStatus(startclaimflow.StartClaimExpired, startclaimflow.StartClaimTakeover); transitionErr != nil {
			return transitionErr
		}
		result, updateErr := tx.ExecContext(ctx, `UPDATE gct_worktree_suggestion_start_claims SET request_key=?,claimed_at=? WHERE entry_id=? AND request_key=? AND claimed_at=?`, requestKey, now.Format(time.RFC3339Nano), entryID, currentRequestKey, claimedAtText)
		if updateErr != nil {
			return updateErr
		}
		if changed, rowsErr := result.RowsAffected(); rowsErr != nil || changed != 1 {
			if rowsErr != nil {
				return rowsErr
			}
			return ErrQueueConflict
		}
	} else {
		if _, transitionErr := startclaimflow.TransitionStartClaimStatus(startclaimflow.StartClaimClaimed, startclaimflow.StartClaimResumeSameKey); transitionErr != nil {
			return transitionErr
		}
		result, updateErr := tx.ExecContext(ctx, `UPDATE gct_worktree_suggestion_start_claims SET claimed_at=? WHERE entry_id=? AND request_key=? AND claimed_at=?`, now.Format(time.RFC3339Nano), entryID, requestKey, claimedAtText)
		if updateErr != nil {
			return updateErr
		}
		if changed, rowsErr := result.RowsAffected(); rowsErr != nil || changed != 1 {
			if rowsErr != nil {
				return rowsErr
			}
			return ErrQueueConflict
		}
	}
	return tx.Commit()
}

// ReleaseWorktreeSelectionStart releases only the caller's unfinished claim.
// A successful job replacement removes the same row in its commit transaction.
func (s *Store) ReleaseWorktreeSelectionStart(ctx context.Context, entryID, requestKey string) error {
	if strings.TrimSpace(entryID) == "" || strings.TrimSpace(requestKey) == "" {
		return fmt.Errorf("entry and request identities are required")
	}
	if err := s.ensureWorktreeQueue(ctx); err != nil {
		return err
	}
	var storedKey string
	err := s.db.QueryRowContext(ctx, `SELECT request_key FROM gct_worktree_suggestion_start_claims WHERE entry_id=?`, entryID).Scan(&storedKey)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if storedKey != requestKey {
		return nil
	}
	if _, err := startclaimflow.TransitionStartClaimStatus(startclaimflow.StartClaimClaimed, startclaimflow.StartClaimRelease); err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `DELETE FROM gct_worktree_suggestion_start_claims WHERE entry_id=? AND request_key=?`, entryID, requestKey)
	return err
}

func incrementQueueRevision(ctx context.Context, tx *sql.Tx, repo string) error {
	_, err := tx.ExecContext(ctx, `UPDATE gct_worktree_suggestion_queues SET revision=revision+1 WHERE repository_id=?`, repo)
	return err
}

func (s *Store) UpdateWorktreeQueueEntry(ctx context.Context, repo, id, head string, expected uint64, state WorktreeQueueState, reason string) (WorktreeQueue, *WorktreeQueueEntry, error) {
	if !state.Valid() {
		return WorktreeQueue{}, nil, fmt.Errorf("queue entry state must be queued, staged, failed, stale, or commit-pending")
	}
	if state != WorktreeQueueFailed && state != WorktreeQueueStale && reason != "" {
		return WorktreeQueue{}, nil, fmt.Errorf("only failed or stale entries can carry a failure reason")
	}
	if (state == WorktreeQueueFailed || state == WorktreeQueueStale) && strings.TrimSpace(reason) == "" {
		return WorktreeQueue{}, nil, fmt.Errorf("failed and stale entries require a reason")
	}
	tx, err := s.beginQueueMutation(ctx, repo, expected, head)
	if err != nil {
		return WorktreeQueue{}, nil, err
	}
	defer tx.Rollback()
	var old WorktreeQueueState
	var oldReason string
	var entry WorktreeQueueEntry
	err = tx.QueryRowContext(ctx, `SELECT id,job_id,snapshot_digest,mode,request_key,state,failure_reason FROM gct_worktree_suggestion_queue_entries WHERE repository_id=? AND id=?`, repo, id).Scan(&entry.ID, &entry.JobID, &entry.SnapshotDigest, &entry.Mode, &entry.RequestKey, &old, &oldReason)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return WorktreeQueue{}, nil, ErrQueueConflict
		}
		return WorktreeQueue{}, nil, err
	}
	// Queue mutations are serialized against the current head and revision, but
	// staging is tracked per selection: independent tail entries must be able
	// to record STAGED while the head's suggestion is still running. A tail can
	// never reserve the commit slot; only the current head may enter
	// COMMIT_PENDING.
	if id != head && state == WorktreeQueueCommitPending {
		return WorktreeQueue{}, nil, ErrQueueConflict
	}
	if old == state && oldReason == reason {
		q, e := queueFromTx(ctx, tx, repo)
		if e != nil {
			return WorktreeQueue{}, nil, e
		}
		entry.RepositoryID = repo
		entry.State = old
		entry.FailureReason = oldReason
		return q, &entry, nil
	}
	if old != state && !old.CanTransitionTo(state) {
		return WorktreeQueue{}, nil, ErrQueueConflict
	}
	now := time.Now().UTC()
	result, err := tx.ExecContext(ctx, `UPDATE gct_worktree_suggestion_queue_entries SET state=?,failure_reason=?,updated_at=?,first_staged_at=CASE WHEN ?=? THEN COALESCE(first_staged_at,?) ELSE first_staged_at END WHERE repository_id=? AND id=? AND state=?`, state, reason, now.Format(time.RFC3339Nano), state, WorktreeQueueStaged, now.Format(time.RFC3339Nano), repo, id, old)
	if err != nil {
		return WorktreeQueue{}, nil, err
	}
	if n, _ := result.RowsAffected(); n != 1 {
		return WorktreeQueue{}, nil, ErrQueueConflict
	}
	if state == WorktreeQueueStaged || state == WorktreeQueueFailed || state == WorktreeQueueStale {
		if _, err = tx.ExecContext(ctx, `UPDATE gct_worktree_suggestion_queues SET stage_dispatch_entry_id=CASE WHEN stage_dispatch_entry_id=? THEN '' ELSE stage_dispatch_entry_id END WHERE repository_id=?`, id, repo); err != nil {
			return WorktreeQueue{}, nil, err
		}
	}
	if err = incQueueRevision(ctx, tx, repo, expected); err != nil {
		return WorktreeQueue{}, nil, err
	}
	q, err := commitQueue(ctx, tx, repo)
	if err != nil {
		return WorktreeQueue{}, nil, err
	}
	entry.RepositoryID = repo
	entry.State = state
	entry.FailureReason = reason
	entry.UpdatedAt = now
	q.Revision = expected + 1
	return q, &entry, nil
}

func (s *Store) ReplaceWorktreeQueueEntry(ctx context.Context, repo, id string, expected uint64, replacement WorktreeQueueEntry) (WorktreeQueue, *WorktreeQueueEntry, error) {
	if err := validateQueueReplacement(repo, id, replacement); err != nil {
		return WorktreeQueue{}, nil, err
	}
	tx, err := s.beginQueueTx(ctx)
	if err != nil {
		return WorktreeQueue{}, nil, err
	}
	defer tx.Rollback()
	entry, revision, err := replaceWorktreeQueueEntryTx(ctx, tx, repo, id, expected, replacement)
	if err != nil {
		return WorktreeQueue{}, nil, err
	}
	q, err := commitQueue(ctx, tx, repo)
	if err != nil {
		return WorktreeQueue{}, nil, err
	}
	q.Revision = revision
	return q, &entry, nil
}

func (s *Store) RetireWorktreeQueueHead(ctx context.Context, repo, head string, expected uint64, disposition WorktreeQueueDisposition) (WorktreeQueue, *WorktreeQueueEntry, error) {
	if disposition != WorktreeQueueDispositionCommitted && disposition != WorktreeQueueDispositionRemoved {
		return WorktreeQueue{}, nil, fmt.Errorf("queue disposition must be committed or removed")
	}
	tx, err := s.beginQueueMutation(ctx, repo, expected, head)
	if err != nil {
		return WorktreeQueue{}, nil, err
	}
	defer tx.Rollback()
	claimActive, err := worktreeSelectionStartClaimActiveTx(ctx, tx, head, time.Now().UTC())
	if err != nil {
		return WorktreeQueue{}, nil, err
	}
	if claimActive {
		return WorktreeQueue{}, nil, fmt.Errorf("%w: %w", ErrSuggestionStartInProgress, ErrQueueConflict)
	}
	var entry WorktreeQueueEntry
	err = tx.QueryRowContext(ctx, `SELECT id,job_id,snapshot_digest,mode,request_key,state,failure_reason FROM gct_worktree_suggestion_queue_entries WHERE repository_id=? AND id=? AND state NOT IN (?,?)`, repo, head, WorktreeQueueCommitted, WorktreeQueueRemoved).Scan(&entry.ID, &entry.JobID, &entry.SnapshotDigest, &entry.Mode, &entry.RequestKey, &entry.State, &entry.FailureReason)
	if err != nil {
		return WorktreeQueue{}, nil, err
	}
	next := WorktreeQueueRemoved
	if disposition == WorktreeQueueDispositionCommitted {
		next = WorktreeQueueCommitted
	}
	if next == WorktreeQueueCommitted && entry.State != WorktreeQueueCommitPending {
		return WorktreeQueue{}, nil, fmt.Errorf("committed queue head must be commit-pending: %w", ErrQueueConflict)
	}
	if !entry.State.CanTransitionTo(next) {
		return WorktreeQueue{}, nil, ErrQueueConflict
	}
	if err := retireQueueEntry(ctx, tx, repo, head, expected, entry.State, next); err != nil {
		return WorktreeQueue{}, nil, err
	}
	dispatchEntryID := ""
	if err = tx.QueryRowContext(ctx, `SELECT stage_dispatch_entry_id FROM gct_worktree_suggestion_queues WHERE repository_id=?`, repo).Scan(&dispatchEntryID); err != nil {
		return WorktreeQueue{}, nil, err
	}
	if disposition == WorktreeQueueDispositionCommitted {
		var nextState WorktreeQueueState
		lookupErr := tx.QueryRowContext(ctx, `SELECT id,state FROM gct_worktree_suggestion_queue_entries WHERE repository_id=? AND state NOT IN (?,?) ORDER BY sequence LIMIT 1`, repo, WorktreeQueueCommitted, WorktreeQueueRemoved).Scan(&dispatchEntryID, &nextState)
		if lookupErr != nil && !errors.Is(lookupErr, sql.ErrNoRows) {
			return WorktreeQueue{}, nil, lookupErr
		}
		if errors.Is(lookupErr, sql.ErrNoRows) || nextState != WorktreeQueueQueued {
			dispatchEntryID = ""
		}
	} else if dispatchEntryID == head {
		dispatchEntryID = ""
	}
	if _, err = tx.ExecContext(ctx, `UPDATE gct_worktree_suggestion_queues SET stage_dispatch_entry_id=? WHERE repository_id=?`, dispatchEntryID, repo); err != nil {
		return WorktreeQueue{}, nil, err
	}
	q, err := commitQueue(ctx, tx, repo)
	if err != nil {
		return WorktreeQueue{}, nil, err
	}
	entry.RepositoryID = repo
	entry.State = next
	q.Revision = expected + 1
	return q, &entry, nil
}

func (s *Store) RemoveWorktreeQueueEntry(ctx context.Context, repo, id string, expected uint64) (WorktreeQueue, *WorktreeQueueEntry, error) {
	tx, err := s.beginQueueRevision(ctx, repo, expected)
	if err != nil {
		return WorktreeQueue{}, nil, err
	}
	defer tx.Rollback()
	claimActive, err := worktreeSelectionStartClaimActiveTx(ctx, tx, id, time.Now().UTC())
	if err != nil {
		return WorktreeQueue{}, nil, err
	}
	if claimActive {
		return WorktreeQueue{}, nil, fmt.Errorf("%w: %w", ErrSuggestionStartInProgress, ErrQueueConflict)
	}
	var entry WorktreeQueueEntry
	err = tx.QueryRowContext(ctx, `SELECT id,job_id,snapshot_digest,mode,request_key,state,failure_reason FROM gct_worktree_suggestion_queue_entries WHERE repository_id=? AND id=? AND state NOT IN (?,?)`, repo, id, WorktreeQueueCommitted, WorktreeQueueRemoved).Scan(&entry.ID, &entry.JobID, &entry.SnapshotDigest, &entry.Mode, &entry.RequestKey, &entry.State, &entry.FailureReason)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return WorktreeQueue{}, nil, ErrQueueConflict
		}
		return WorktreeQueue{}, nil, err
	}
	if entry.State == WorktreeQueueCommitPending {
		return WorktreeQueue{}, nil, fmt.Errorf("commit-pending queue head cannot be removed: %w", ErrQueueConflict)
	}
	if !entry.State.CanTransitionTo(WorktreeQueueRemoved) {
		return WorktreeQueue{}, nil, ErrQueueConflict
	}
	if err := retireQueueEntry(ctx, tx, repo, id, expected, entry.State, WorktreeQueueRemoved); err != nil {
		return WorktreeQueue{}, nil, err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE gct_worktree_suggestion_queues SET stage_dispatch_entry_id=CASE WHEN stage_dispatch_entry_id=? THEN '' ELSE stage_dispatch_entry_id END WHERE repository_id=?`, id, repo); err != nil {
		return WorktreeQueue{}, nil, err
	}
	q, err := commitQueue(ctx, tx, repo)
	if err != nil {
		return WorktreeQueue{}, nil, err
	}
	entry.RepositoryID = repo
	entry.State = WorktreeQueueRemoved
	q.Revision = expected + 1
	return q, &entry, nil
}

func (s *Store) beginQueueRevision(ctx context.Context, repo string, expected uint64) (*sql.Tx, error) {
	if repo == "" {
		return nil, fmt.Errorf("repository is required")
	}
	tx, err := s.beginQueueTx(ctx)
	if err != nil {
		return nil, err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO gct_worktree_suggestion_queues(repository_id) VALUES(?) ON CONFLICT(repository_id) DO NOTHING`, repo); err != nil {
		tx.Rollback()
		return nil, err
	}
	var revision uint64
	if err = tx.QueryRowContext(ctx, `SELECT revision FROM gct_worktree_suggestion_queues WHERE repository_id=?`, repo).Scan(&revision); err != nil {
		tx.Rollback()
		return nil, err
	}
	if revision != expected {
		tx.Rollback()
		return nil, fmt.Errorf("%w: %w", ErrQueueSnapshotChanged, ErrQueueConflict)
	}
	return tx, nil
}

func (s *Store) beginQueueMutation(ctx context.Context, repo string, expected uint64, expectedHead string) (*sql.Tx, error) {
	if repo == "" || expectedHead == "" {
		return nil, fmt.Errorf("repository and expected queue head are required")
	}
	tx, err := s.beginQueueTx(ctx)
	if err != nil {
		return nil, err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO gct_worktree_suggestion_queues(repository_id) VALUES(?) ON CONFLICT(repository_id) DO NOTHING`, repo); err != nil {
		tx.Rollback()
		return nil, err
	}
	var revision uint64
	if err = tx.QueryRowContext(ctx, `SELECT revision FROM gct_worktree_suggestion_queues WHERE repository_id=?`, repo).Scan(&revision); err != nil {
		tx.Rollback()
		return nil, err
	}
	if revision != expected {
		tx.Rollback()
		return nil, fmt.Errorf("%w: %w", ErrQueueSnapshotChanged, ErrQueueConflict)
	}
	var head string
	err = tx.QueryRowContext(ctx, `SELECT id FROM gct_worktree_suggestion_queue_entries WHERE repository_id=? AND state NOT IN (?,?) ORDER BY sequence LIMIT 1`, repo, WorktreeQueueCommitted, WorktreeQueueRemoved).Scan(&head)
	if err != nil || head != expectedHead {
		tx.Rollback()
		return nil, fmt.Errorf("%w: %w", ErrQueueSnapshotChanged, ErrQueueConflict)
	}
	return tx, nil
}

func incQueueRevision(ctx context.Context, tx *sql.Tx, repo string, expected uint64) error {
	result, err := tx.ExecContext(ctx, `UPDATE gct_worktree_suggestion_queues SET revision=revision+1 WHERE repository_id=? AND revision=?`, repo, expected)
	if err != nil {
		return err
	}
	n, _ := result.RowsAffected()
	if n != 1 {
		return fmt.Errorf("%w: %w", ErrQueueSnapshotChanged, ErrQueueConflict)
	}
	return nil
}

func queueFromTx(ctx context.Context, tx *sql.Tx, repo string) (WorktreeQueue, error) {
	var q WorktreeQueue
	q.RepositoryID = repo
	err := tx.QueryRowContext(ctx, `SELECT revision,stage_dispatch_entry_id FROM gct_worktree_suggestion_queues WHERE repository_id=?`, repo).Scan(&q.Revision, &q.StageDispatchEntryID)
	if err != nil {
		return q, err
	}
	rows, err := tx.QueryContext(ctx, `SELECT q.id,q.job_id,q.snapshot_digest,q.paths_json,q.mode,q.request_key,q.sequence,q.state,q.failure_reason,q.created_at,q.updated_at,COALESCE(p.selection_id,''),COALESCE(p.source,0),COALESCE(p.payload_json,''),q.suggestion_authorized_by,q.suggestion_authorized_at,COALESCE(g.authorized_by,''),COALESCE(j.state,''),COALESCE(j.updated_at,'') FROM gct_worktree_suggestion_queue_entries q LEFT JOIN gct_worktree_selection_payloads p ON p.entry_id=q.id LEFT JOIN gct_worktree_stage_grants g ON g.entry_id=q.id AND g.snapshot_digest=q.snapshot_digest LEFT JOIN gct_review_jobs j ON j.id=q.job_id AND j.repository_id=q.repository_id WHERE q.repository_id=? AND q.state NOT IN (?,?) ORDER BY q.sequence`, repo, WorktreeQueueCommitted, WorktreeQueueRemoved)
	if err != nil {
		return q, err
	}
	defer rows.Close()
	for rows.Next() {
		var e WorktreeQueueEntry
		var paths, created, updated string
		e.RepositoryID = repo
		if err = rows.Scan(&e.ID, &e.JobID, &e.SnapshotDigest, &paths, &e.Mode, &e.RequestKey, &e.Sequence, &e.State, &e.FailureReason, &created, &updated, &e.SelectionID, &e.SelectionSource, &e.SelectionPayload, &e.SuggestionAuthorizedBy, &e.SuggestionAuthorizedAt, &e.StageAuthorizedBy, &e.SuggestionStatus, &e.SuggestionObservedAt); err != nil {
			return q, err
		}
		if !e.State.Active() {
			return q, fmt.Errorf("queue entry %q has invalid active state %d", e.ID, e.State)
		}
		if err = json.Unmarshal([]byte(paths), &e.Paths); err != nil {
			return q, err
		}
		if err = validateWorktreeQueuePaths(e.Paths); err != nil {
			return q, fmt.Errorf("validate queue entry %q paths: %w", e.ID, err)
		}
		e.CreatedAt, err = time.Parse(time.RFC3339Nano, created)
		if err != nil {
			return q, err
		}
		e.UpdatedAt, err = time.Parse(time.RFC3339Nano, updated)
		if err != nil {
			return q, err
		}
		q.Entries = append(q.Entries, e)
	}
	return q, rows.Err()
}

// insertWorktreeJobTx admits an idempotent job inside the caller's queue
// transaction and returns the persisted identity. Both queue admission flows
// use this so job replay and digest-conflict behavior cannot drift.
func insertWorktreeJobTx(ctx context.Context, tx *sql.Tx, job Job) (Job, error) {
	if job.CreatedAt.IsZero() {
		job.CreatedAt = time.Now().UTC()
	}
	job.UpdatedAt = job.CreatedAt
	if job.State == "" {
		job.State = Queued
	}
	if AdvisoryOperation(job.Operation) {
		job.RetryLineageKnown = true
	}
	checks, err := json.Marshal(job.Checks)
	if err != nil {
		return Job{}, err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO gct_review_jobs (id,idempotency_key,input_digest,policy_version,state,checks_json,result_ref,result_json,error,created_at,updated_at,scenario_name,detail_count,thresholds_json,operation,repository_id,input_json,execution_id,cancel_requested,retry_of_job_id,retry_lineage_known) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?) ON CONFLICT(idempotency_key) DO NOTHING`, job.ID, job.IdempotencyKey, job.InputDigest, job.PolicyVersion, job.State, string(checks), job.ResultRef, job.ResultJSON, job.Error, job.CreatedAt.Format(time.RFC3339Nano), job.UpdatedAt.Format(time.RFC3339Nano), job.ScenarioName, job.DetailCount, job.ThresholdsJSON, job.Operation, job.RepositoryID, job.InputJSON, job.ExecutionID, job.CancelRequested, job.RetryOfJobID, job.RetryLineageKnown)
	if err != nil {
		return Job{}, err
	}
	var effectiveID, effectiveDigest string
	if err = tx.QueryRowContext(ctx, `SELECT id,input_digest FROM gct_review_jobs WHERE idempotency_key=?`, job.IdempotencyKey).Scan(&effectiveID, &effectiveDigest); err != nil {
		return Job{}, err
	}
	if effectiveID != job.ID || effectiveDigest != job.InputDigest {
		return Job{}, ErrQueueConflict
	}
	job.ID = effectiveID
	return job, nil
}

// CreateWorktreeJobAndEnqueue makes initial job admission and queue membership one transaction.
func (s *Store) CreateWorktreeJobAndEnqueue(ctx context.Context, job Job, entry WorktreeQueueEntry) (Job, WorktreeQueueEntry, uint64, error) {
	tx, err := s.beginQueueTx(ctx)
	if err != nil {
		return Job{}, WorktreeQueueEntry{}, 0, err
	}
	defer tx.Rollback()
	if !queueJobMatches(job, entry) {
		return Job{}, WorktreeQueueEntry{}, 0, fmt.Errorf("job and queue entry identities must agree")
	}
	job, err = insertWorktreeJobTx(ctx, tx, job)
	if err != nil {
		return Job{}, WorktreeQueueEntry{}, 0, err
	}
	entry.JobID = job.ID
	queued, rev, err := enqueueWorktreeQueueTx(ctx, tx, entry)
	if err != nil {
		return Job{}, WorktreeQueueEntry{}, 0, err
	}
	if err = tx.Commit(); err != nil {
		return Job{}, WorktreeQueueEntry{}, 0, err
	}
	return job, queued, rev, nil
}

// CreateWorktreeJobAndReplaceQueueEntry atomically admits a refreshed job and
// swaps its queue row without changing that row's sequence.
func (s *Store) CreateWorktreeJobAndReplaceQueueEntry(ctx context.Context, job Job, entryID string, expected uint64, replacement WorktreeQueueEntry) (Job, WorktreeQueueEntry, uint64, error) {
	tx, err := s.beginQueueTx(ctx)
	if err != nil {
		return Job{}, WorktreeQueueEntry{}, 0, err
	}
	defer tx.Rollback()
	if entryID == "" || !queueJobMatches(job, replacement) {
		return Job{}, WorktreeQueueEntry{}, 0, fmt.Errorf("job and replacement identities must agree")
	}
	var claimedRequestKey string
	claimErr := tx.QueryRowContext(ctx, `SELECT request_key FROM gct_worktree_suggestion_start_claims WHERE entry_id=?`, entryID).Scan(&claimedRequestKey)
	if claimErr != nil && !errors.Is(claimErr, sql.ErrNoRows) {
		return Job{}, WorktreeQueueEntry{}, 0, claimErr
	}
	if errors.Is(claimErr, sql.ErrNoRows) {
		var captured bool
		if err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM gct_worktree_selection_payloads WHERE entry_id=?)`, entryID).Scan(&captured); err != nil {
			return Job{}, WorktreeQueueEntry{}, 0, err
		}
		if captured {
			return Job{}, WorktreeQueueEntry{}, 0, ErrQueueConflict
		}
	}
	if claimErr == nil && claimedRequestKey != replacement.RequestKey {
		return Job{}, WorktreeQueueEntry{}, 0, ErrQueueConflict
	}
	if claimErr == nil {
		if _, transitionErr := startclaimflow.TransitionStartClaimStatus(startclaimflow.StartClaimClaimed, startclaimflow.StartClaimConsume); transitionErr != nil {
			return Job{}, WorktreeQueueEntry{}, 0, transitionErr
		}
	}
	job, err = insertWorktreeJobTx(ctx, tx, job)
	if err != nil {
		return Job{}, WorktreeQueueEntry{}, 0, err
	}
	if _, err = tx.ExecContext(ctx, `DELETE FROM gct_worktree_suggestion_start_claims WHERE entry_id=?`, entryID); err != nil {
		return Job{}, WorktreeQueueEntry{}, 0, err
	}
	queued, revision, err := replaceWorktreeQueueEntryTx(ctx, tx, job.RepositoryID, entryID, expected, replacement)
	if err != nil {
		return Job{}, WorktreeQueueEntry{}, 0, err
	}
	if err = tx.Commit(); err != nil {
		return Job{}, WorktreeQueueEntry{}, 0, err
	}
	return job, queued, revision, nil
}

func replaceWorktreeQueueEntryTx(ctx context.Context, tx *sql.Tx, repo, entryID string, expected uint64, replacement WorktreeQueueEntry) (WorktreeQueueEntry, uint64, error) {
	claimActive, err := worktreeSelectionStartClaimActiveTx(ctx, tx, entryID, time.Now().UTC())
	if err != nil {
		return WorktreeQueueEntry{}, 0, err
	}
	if claimActive {
		return WorktreeQueueEntry{}, 0, fmt.Errorf("%w: %w", ErrSuggestionStartInProgress, ErrQueueConflict)
	}
	var revision uint64
	if err := tx.QueryRowContext(ctx, `SELECT revision FROM gct_worktree_suggestion_queues WHERE repository_id=?`, repo).Scan(&revision); err != nil {
		return WorktreeQueueEntry{}, 0, err
	}
	var current WorktreeQueueEntry
	var raw, created, updated string
	err = tx.QueryRowContext(ctx, `SELECT id,job_id,snapshot_digest,paths_json,mode,request_key,sequence,state,failure_reason,created_at,updated_at FROM gct_worktree_suggestion_queue_entries WHERE repository_id=? AND id=? AND state NOT IN (?,?)`, repo, entryID, WorktreeQueueCommitted, WorktreeQueueRemoved).Scan(&current.ID, &current.JobID, &current.SnapshotDigest, &raw, &current.Mode, &current.RequestKey, &current.Sequence, &current.State, &current.FailureReason, &created, &updated)
	if err != nil {
		return WorktreeQueueEntry{}, 0, err
	}
	if err = json.Unmarshal([]byte(raw), &current.Paths); err != nil {
		return WorktreeQueueEntry{}, 0, err
	}
	if err = validateWorktreeQueuePaths(current.Paths); err != nil {
		return WorktreeQueueEntry{}, 0, fmt.Errorf("validate queue entry %q paths: %w", entryID, err)
	}
	current.RepositoryID = repo
	current.CreatedAt, err = time.Parse(time.RFC3339Nano, created)
	if err != nil {
		return WorktreeQueueEntry{}, 0, fmt.Errorf("parse queue entry created_at: %w", err)
	}
	current.UpdatedAt, err = time.Parse(time.RFC3339Nano, updated)
	if err != nil {
		return WorktreeQueueEntry{}, 0, fmt.Errorf("parse queue entry updated_at: %w", err)
	}
	if current.JobID == replacement.JobID && current.SnapshotDigest == replacement.SnapshotDigest && current.Mode == replacement.Mode && current.RequestKey == replacement.RequestKey && sameWorktreeQueuePaths(current.Paths, replacement.Paths) {
		return current, revision, nil
	}
	if revision != expected {
		return WorktreeQueueEntry{}, 0, fmt.Errorf("%w: %w", ErrQueueSnapshotChanged, ErrQueueConflict)
	}
	if current.State == WorktreeQueueCommitPending {
		return WorktreeQueueEntry{}, 0, fmt.Errorf("commit-pending queue head cannot be replaced: %w", ErrQueueConflict)
	}
	if err = ensureWorktreePathsAvailable(ctx, tx, repo, entryID, replacement.Paths); err != nil {
		return WorktreeQueueEntry{}, 0, err
	}
	newPathsRaw, err := json.Marshal(replacement.Paths)
	if err != nil {
		return WorktreeQueueEntry{}, 0, err
	}
	// Queue state tracks the selection's staging/commit lifecycle. Attaching or
	// retrying its advisory job must not make already staged files look queued.
	replacementState := WorktreeQueueQueued
	if current.State == WorktreeQueueStaged {
		replacementState = WorktreeQueueStaged
	}
	now := time.Now().UTC()
	result, err := tx.ExecContext(ctx, `UPDATE gct_worktree_suggestion_queue_entries SET job_id=?,snapshot_digest=?,paths_json=?,mode=?,request_key=?,state=?,failure_reason='',updated_at=? WHERE repository_id=? AND id=? AND state NOT IN (?,?)`, replacement.JobID, replacement.SnapshotDigest, string(newPathsRaw), replacement.Mode, replacement.RequestKey, replacementState, now.Format(time.RFC3339Nano), repo, entryID, WorktreeQueueCommitted, WorktreeQueueRemoved)
	if err != nil {
		return WorktreeQueueEntry{}, 0, err
	}
	n, _ := result.RowsAffected()
	if n != 1 {
		return WorktreeQueueEntry{}, 0, ErrQueueConflict
	}
	if err = incQueueRevision(ctx, tx, repo, expected); err != nil {
		return WorktreeQueueEntry{}, 0, err
	}
	replacement.ID = entryID
	replacement.RepositoryID = repo
	replacement.Sequence = current.Sequence
	replacement.State = replacementState
	replacement.CreatedAt = current.CreatedAt
	replacement.UpdatedAt = now
	return replacement, expected + 1, nil
}

func enqueueWorktreeQueueTx(ctx context.Context, tx *sql.Tx, entry WorktreeQueueEntry) (WorktreeQueueEntry, uint64, error) {
	if err := validateQueueAdmission(entry); err != nil {
		return WorktreeQueueEntry{}, 0, err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO gct_worktree_suggestion_queues(repository_id) VALUES(?) ON CONFLICT(repository_id) DO NOTHING`, entry.RepositoryID); err != nil {
		return WorktreeQueueEntry{}, 0, err
	}
	replayed, found, err := replayWorktreeQueueRequestTx(ctx, tx, entry)
	if err != nil || found {
		return replayed.entry, replayed.revision, err
	}
	return insertWorktreeQueueEntryTx(ctx, tx, entry)
}

type worktreeQueueReplay struct {
	entry    WorktreeQueueEntry
	revision uint64
}

func replayWorktreeQueueRequestTx(ctx context.Context, tx *sql.Tx, entry WorktreeQueueEntry) (worktreeQueueReplay, bool, error) {
	var replay worktreeQueueReplay
	var id, jobID, digest, rawPaths, created, updated, failure, authorizedBy, authorizedAt string
	var mode int32
	var sequence, revision uint64
	var state WorktreeQueueState
	err := tx.QueryRowContext(ctx, `SELECT id,job_id,snapshot_digest,paths_json,mode,sequence,state,failure_reason,created_at,updated_at,suggestion_authorized_by,suggestion_authorized_at FROM gct_worktree_suggestion_queue_entries WHERE repository_id=? AND request_key=?`, entry.RepositoryID, entry.RequestKey).Scan(&id, &jobID, &digest, &rawPaths, &mode, &sequence, &state, &failure, &created, &updated, &authorizedBy, &authorizedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return replay, false, nil
	}
	if err != nil {
		return replay, false, err
	}
	if !state.Valid() {
		return replay, true, fmt.Errorf("queue entry %q has invalid stored state %d", id, state)
	}
	var paths []string
	if err = json.Unmarshal([]byte(rawPaths), &paths); err != nil {
		return replay, true, fmt.Errorf("decode replayed queue paths: %w", err)
	}
	if err = validateWorktreeQueuePaths(paths); err != nil {
		return replay, true, fmt.Errorf("validate replayed queue paths: %w", err)
	}
	if jobID != entry.JobID || digest != entry.SnapshotDigest || mode != entry.Mode || authorizedBy != entry.SuggestionAuthorizedBy || !sameWorktreeQueuePaths(paths, entry.Paths) {
		return replay, true, ErrQueueConflict
	}
	var stageSubject, stageDigest string
	err = tx.QueryRowContext(ctx, `SELECT authorized_by,snapshot_digest FROM gct_worktree_stage_grants WHERE entry_id=?`, id).Scan(&stageSubject, &stageDigest)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return replay, true, err
	}
	if stageSubject != entry.StageAuthorizedBy || (stageSubject != "" && stageDigest != entry.SnapshotDigest) {
		return replay, true, ErrQueueConflict
	}
	if entry.SelectionID != "" {
		var selectionID, payload string
		var source int32
		if err = tx.QueryRowContext(ctx, `SELECT selection_id,source,payload_json FROM gct_worktree_selection_payloads WHERE entry_id=?`, id).Scan(&selectionID, &source, &payload); err != nil {
			return replay, true, ErrQueueConflict
		}
		if selectionID != entry.SelectionID || source != entry.SelectionSource || !sameSelectionPayload(payload, entry.SelectionPayload) {
			return replay, true, ErrQueueConflict
		}
		entry.SelectionPayload = payload
	}
	if err = tx.QueryRowContext(ctx, `SELECT revision FROM gct_worktree_suggestion_queues WHERE repository_id=?`, entry.RepositoryID).Scan(&revision); err != nil {
		return replay, true, err
	}
	entry.ID = id
	entry.Sequence = sequence
	entry.State = state
	entry.FailureReason = failure
	entry.SuggestionAuthorizedAt = authorizedAt
	entry.CreatedAt, err = time.Parse(time.RFC3339Nano, created)
	if err != nil {
		return replay, true, fmt.Errorf("parse replayed queue created_at: %w", err)
	}
	entry.UpdatedAt, err = time.Parse(time.RFC3339Nano, updated)
	if err != nil {
		return replay, true, fmt.Errorf("parse replayed queue updated_at: %w", err)
	}
	return worktreeQueueReplay{entry: entry, revision: revision}, true, nil
}

// Capture time is observation metadata. Replays compare all other payload
// fields and return the original saved observation.
func sameSelectionPayload(stored, offered string) bool {
	if stored == offered {
		return true
	}
	canonical := func(payload string) string {
		var envelope map[string]json.RawMessage
		if json.Unmarshal([]byte(payload), &envelope) != nil {
			return ""
		}
		var snapshot map[string]json.RawMessage
		if json.Unmarshal(envelope["snapshot"], &snapshot) != nil || snapshot == nil {
			return ""
		}
		delete(snapshot, "captured_at")
		normalized, err := json.Marshal(snapshot)
		if err != nil {
			return ""
		}
		envelope["snapshot"] = normalized
		data, err := json.Marshal(envelope)
		if err != nil {
			return ""
		}
		return string(data)
	}
	previous := canonical(stored)
	return previous != "" && previous == canonical(offered)
}

func insertWorktreeQueueEntryTx(ctx context.Context, tx *sql.Tx, entry WorktreeQueueEntry) (WorktreeQueueEntry, uint64, error) {
	var revision, sequence uint64
	err := tx.QueryRowContext(ctx, `SELECT revision,next_sequence FROM gct_worktree_suggestion_queues WHERE repository_id=?`, entry.RepositoryID).Scan(&revision, &sequence)
	if err != nil {
		return WorktreeQueueEntry{}, 0, err
	}
	if err = ensureWorktreePathsAvailable(ctx, tx, entry.RepositoryID, "", entry.Paths); err != nil {
		return WorktreeQueueEntry{}, revision, err
	}
	raw, err := json.Marshal(entry.Paths)
	if err != nil {
		return WorktreeQueueEntry{}, 0, err
	}
	now := time.Now().UTC()
	entry.Sequence = sequence
	if entry.State == 0 {
		entry.State = WorktreeQueueQueued
	}
	entry.CreatedAt = now
	entry.UpdatedAt = now
	var firstStagedAt any
	if entry.State == WorktreeQueueStaged {
		firstStagedAt = now.Format(time.RFC3339Nano)
	}
	if entry.SuggestionAuthorizedAt == "" && entry.SuggestionAuthorizedBy != "" {
		entry.SuggestionAuthorizedAt = now.Format(time.RFC3339Nano)
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO gct_worktree_suggestion_queue_entries(id,repository_id,job_id,snapshot_digest,paths_json,mode,request_key,sequence,state,created_at,updated_at,first_staged_at,suggestion_authorized_by,suggestion_authorized_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?)`, entry.ID, entry.RepositoryID, entry.JobID, entry.SnapshotDigest, string(raw), entry.Mode, entry.RequestKey, sequence, entry.State, now.Format(time.RFC3339Nano), now.Format(time.RFC3339Nano), firstStagedAt, entry.SuggestionAuthorizedBy, entry.SuggestionAuthorizedAt); err != nil {
		return WorktreeQueueEntry{}, 0, err
	}
	if entry.SelectionID != "" {
		if _, err = tx.ExecContext(ctx, `INSERT INTO gct_worktree_selection_payloads(entry_id,selection_id,source,payload_json) VALUES(?,?,?,?)`, entry.ID, entry.SelectionID, entry.SelectionSource, entry.SelectionPayload); err != nil {
			return WorktreeQueueEntry{}, 0, err
		}
	}
	if entry.StageAuthorizedBy != "" {
		if _, err = tx.ExecContext(ctx, `INSERT INTO gct_worktree_stage_grants(entry_id,snapshot_digest,authorized_by,authorized_at) VALUES(?,?,?,?)`, entry.ID, entry.SnapshotDigest, entry.StageAuthorizedBy, now.Format(time.RFC3339Nano)); err != nil {
			return WorktreeQueueEntry{}, 0, err
		}
		if _, err = stagedispatchflow.TransitionStageDispatchStatus(stagedispatchflow.StageDispatchAbsent, stagedispatchflow.StageDispatchCreateIntent); err != nil {
			return WorktreeQueueEntry{}, 0, err
		}
		if _, err = tx.ExecContext(ctx, `INSERT INTO gct_worktree_stage_dispatch_intents(entry_id,snapshot_digest,state,created_at,updated_at) VALUES(?,?,?,?,?)`, entry.ID, entry.SnapshotDigest, stagedispatchflow.StageDispatchAuthorized, now.Format(time.RFC3339Nano), now.Format(time.RFC3339Nano)); err != nil {
			return WorktreeQueueEntry{}, 0, err
		}
	}
	if _, err = tx.ExecContext(ctx, `UPDATE gct_worktree_suggestion_queues SET revision=revision+1,next_sequence=next_sequence+1 WHERE repository_id=?`, entry.RepositoryID); err != nil {
		return WorktreeQueueEntry{}, 0, err
	}
	return entry, revision + 1, nil
}

func (s *Store) beginQueueTx(ctx context.Context) (*sql.Tx, error) {
	if err := s.ensureWorktreeQueue(ctx); err != nil {
		return nil, err
	}
	return s.db.BeginTx(ctx, nil)
}
func commitQueue(ctx context.Context, tx *sql.Tx, repo string) (WorktreeQueue, error) {
	q, err := queueFromTx(ctx, tx, repo)
	if err != nil {
		return WorktreeQueue{}, err
	}
	if err = tx.Commit(); err != nil {
		return WorktreeQueue{}, err
	}
	return q, nil
}

func (s *Store) enqueueQueueEntry(ctx context.Context, entry WorktreeQueueEntry) (WorktreeQueueEntry, uint64, error) {
	tx, err := s.beginQueueTx(ctx)
	if err != nil {
		return WorktreeQueueEntry{}, 0, err
	}
	defer tx.Rollback()
	queued, revision, err := enqueueWorktreeQueueTx(ctx, tx, entry)
	if err != nil {
		return WorktreeQueueEntry{}, revision, err
	}
	if err = tx.Commit(); err != nil {
		return WorktreeQueueEntry{}, 0, err
	}
	return queued, revision, nil
}

func queueJobMatches(job Job, entry WorktreeQueueEntry) bool {
	return job.ID != "" && job.IdempotencyKey != "" && job.InputDigest != "" && entry.RepositoryID == job.RepositoryID && entry.JobID == job.ID
}

func validateQueueAdmission(entry WorktreeQueueEntry) error {
	if entry.StageAuthorizedBy != "" &&
		(strings.TrimSpace(entry.StageAuthorizedBy) != entry.StageAuthorizedBy || entry.SelectionID == "" ||
			entry.SelectionPayload == "" || entry.State != WorktreeQueueQueued || entry.SelectionSource != int32(v1.WorktreeSelectionSource_WORKTREE_SELECTION_SOURCE_INDEX_TO_WORKTREE) || entry.JobID != "") {
		return fmt.Errorf("stage authority requires an immutable queued worktree capture and a verified subject")
	}

	if entry.ID == "" || entry.RepositoryID == "" || (entry.JobID == "" && (entry.SelectionID == "" || entry.SelectionPayload == "")) || entry.SnapshotDigest == "" || entry.RequestKey == "" || len(entry.Paths) == 0 {
		return fmt.Errorf("complete worktree queue entry is required")
	}

	return validateWorktreeQueuePaths(entry.Paths)
}

func scanActiveQueueEntry(rows *sql.Rows, repo string) (WorktreeQueueEntry, error) {
	var err error
	var e WorktreeQueueEntry
	var paths, created, updated string
	e.RepositoryID = repo
	if err = rows.Scan(&e.ID, &e.JobID, &e.SnapshotDigest, &paths, &e.Mode, &e.RequestKey, &e.Sequence, &e.State, &e.FailureReason, &created, &updated, &e.SelectionID, &e.SelectionSource, &e.SelectionPayload, &e.SuggestionAuthorizedBy, &e.SuggestionAuthorizedAt, &e.StageAuthorizedBy, &e.SuggestionStatus, &e.SuggestionObservedAt); err != nil {
		return WorktreeQueueEntry{}, err
	}
	if !e.State.Active() {
		return WorktreeQueueEntry{}, fmt.Errorf("queue entry %q has invalid active state %d", e.ID, e.State)
	}
	if err = json.Unmarshal([]byte(paths), &e.Paths); err != nil {
		return WorktreeQueueEntry{}, err
	}
	if err = validateWorktreeQueuePaths(e.Paths); err != nil {
		return WorktreeQueueEntry{}, fmt.Errorf("validate queue entry %q paths: %w", e.ID, err)
	}
	e.CreatedAt, err = time.Parse(time.RFC3339Nano, created)
	if err != nil {
		return WorktreeQueueEntry{}, err
	}
	e.UpdatedAt, err = time.Parse(time.RFC3339Nano, updated)
	if err != nil {
		return WorktreeQueueEntry{}, err
	}
	return e, nil
}

func validateQueueReplacement(repo, id string, replacement WorktreeQueueEntry) error {
	if repo == "" || id == "" || replacement.JobID == "" || replacement.SnapshotDigest == "" || replacement.RequestKey == "" || len(replacement.Paths) == 0 {
		return fmt.Errorf("complete worktree replacement is required")
	}

	return validateWorktreeQueuePaths(replacement.Paths)
}

func checkExtendableSelection(ctx context.Context, tx *sql.Tx, repo, id, expectedDigest string) error {
	var gotDigest, jobID string
	var state WorktreeQueueState
	if err := tx.QueryRowContext(ctx, `SELECT snapshot_digest,state,COALESCE(job_id,'') FROM gct_worktree_suggestion_queue_entries WHERE repository_id=? AND id=?`, repo, id).Scan(&gotDigest, &state, &jobID); err != nil {
		return err
	}
	if gotDigest != expectedDigest || state != WorktreeQueueQueued || jobID != "" {
		return ErrQueueConflict
	}
	return nil
}

func writeExtendedSelection(ctx context.Context, tx *sql.Tx, repo, id string, paths []string, digest, payload string) error {
	rawPaths, err := json.Marshal(paths)
	if err != nil {
		return err
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	if _, err = tx.ExecContext(ctx, `UPDATE gct_worktree_suggestion_queue_entries SET paths_json=?,snapshot_digest=?,failure_reason='',updated_at=?,first_staged_at=NULL WHERE repository_id=? AND id=?`, string(rawPaths), digest, now, repo, id); err != nil {
		return err
	}
	result, err := tx.ExecContext(ctx, `UPDATE gct_worktree_selection_payloads SET payload_json=? WHERE entry_id=?`, payload, id)
	if err != nil {
		return err
	}
	if changed, rowsErr := result.RowsAffected(); rowsErr == nil && changed != 1 {
		return ErrQueueConflict
	}
	return nil
}

func finalizeSelection(ctx context.Context, tx *sql.Tx, repo, id, payload string) error {
	if _, err := tx.ExecContext(ctx, `UPDATE gct_worktree_suggestion_queue_entries SET state=?,updated_at=? WHERE repository_id=? AND id=?`, WorktreeQueueQueued, time.Now().UTC().Format(time.RFC3339Nano), repo, id); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE gct_worktree_selection_payloads SET payload_json=? WHERE entry_id=?`, payload, id); err != nil {
		return err
	}

	return incrementQueueRevision(ctx, tx, repo)
}

func retireQueueEntry(ctx context.Context, tx *sql.Tx, repo, id string, expected uint64, old, next WorktreeQueueState) error {
	result, err := tx.ExecContext(ctx, `UPDATE gct_worktree_suggestion_queue_entries SET state=?,updated_at=? WHERE repository_id=? AND id=? AND state=?`, next, time.Now().UTC().Format(time.RFC3339Nano), repo, id, old)
	if err != nil {
		return err
	}
	if changed, _ := result.RowsAffected(); changed != 1 {
		return ErrQueueConflict
	}
	return incQueueRevision(ctx, tx, repo, expected)
}
