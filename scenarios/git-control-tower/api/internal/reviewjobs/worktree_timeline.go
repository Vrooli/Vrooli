package reviewjobs

import (
	"context"
	"database/sql"
	"errors"
)

// WorktreeSelectionTimeline projects persisted stamps without loading captured
// files or advancing the job. A nil stamp means its owner has no receipt.
type WorktreeSelectionTimeline struct {
	EntryID, QueueAcceptedAt                                string
	FirstStagedAt, AuthorizedAt, JobID, JobCreatedAt        *string
	ProviderStartCallStartedAt, ProviderStartCallReturnedAt *string
	ExecutionStarted                                        *bool
	JobState, TerminalJobUpdatedAt                          *string
	StageApplyStartedAt, StageApplyReturnedAt               *string
}

func (s *Store) ReadWorktreeSelectionTimeline(ctx context.Context, repo, selectionID string) (WorktreeSelectionTimeline, error) {
	var receipt WorktreeSelectionTimeline
	var jobUpdatedAt *string
	err := s.db.QueryRowContext(ctx, `
		SELECT q.id, q.created_at, q.first_staged_at, NULLIF(q.suggestion_authorized_at, ''),
		       NULLIF(q.job_id, ''), j.created_at, j.provider_start_call_started_at,
		       j.provider_start_call_returned_at,
		       CASE WHEN j.execution_started_known THEN j.execution_started END,
		       j.state, j.updated_at, a.started_at, a.returned_at
		  FROM gct_worktree_selection_payloads p
		  JOIN gct_worktree_suggestion_queue_entries q ON q.id = p.entry_id
		  LEFT JOIN gct_review_jobs j ON j.id = q.job_id AND j.repository_id = q.repository_id
		  LEFT JOIN gct_worktree_stage_apply_receipts a ON a.entry_id = q.id AND a.snapshot_digest = q.snapshot_digest
		 WHERE q.repository_id = ? AND p.selection_id = ?`, repo, selectionID).Scan(
		&receipt.EntryID, &receipt.QueueAcceptedAt, &receipt.FirstStagedAt, &receipt.AuthorizedAt,
		&receipt.JobID, &receipt.JobCreatedAt, &receipt.ProviderStartCallStartedAt,
		&receipt.ProviderStartCallReturnedAt, &receipt.ExecutionStarted, &receipt.JobState,
		&jobUpdatedAt, &receipt.StageApplyStartedAt, &receipt.StageApplyReturnedAt,
	)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) || ctx.Err() != nil {
			return WorktreeSelectionTimeline{}, err
		}
		return WorktreeSelectionTimeline{}, storageFailure("read worktree selection timeline", err)
	}
	if receipt.JobState != nil && State(*receipt.JobState).Terminal() {
		receipt.TerminalJobUpdatedAt = jobUpdatedAt
	}
	return receipt, nil
}
