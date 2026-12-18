package reviewjobs

import (
	"context"
	"fmt"
	"time"
)

// WorktreeQueueTimingSamples contains bounded, source-backed queue timings.
// Missing legacy timestamps stay unknown and are counted separately.
type WorktreeQueueTimingSamples struct {
	ActiveQueueAges                 []time.Duration
	QueueToStage                    []time.Duration
	QueueToAttachedJob              []time.Duration
	ActiveQueueAgeUnknownCount      int64
	QueueToStageUnknownCount        int64
	QueueToStageSamplesCapped       bool
	QueueToAttachedJobUnknownCount  int64
	QueueToAttachedJobSamplesCapped bool
}

// WorktreeQueueTimingSamples reads live queue age and recent first-stage
// receipts across repositories. Historical rows without first_staged_at are
// reported as unknown rather than estimated from updated_at.
func (s *Store) WorktreeQueueTimingSamples(ctx context.Context, now time.Time, maxStageSamples int) (WorktreeQueueTimingSamples, error) {
	if now.IsZero() {
		now = time.Now().UTC()
	}
	if maxStageSamples <= 0 {
		return WorktreeQueueTimingSamples{}, fmt.Errorf("positive queue timing sample limit is required")
	}
	if err := s.ensureWorktreeQueue(ctx); err != nil {
		return WorktreeQueueTimingSamples{}, err
	}
	now = now.UTC()
	var out WorktreeQueueTimingSamples
	rows, err := s.db.QueryContext(ctx, `SELECT created_at FROM gct_worktree_suggestion_queue_entries WHERE state NOT IN (?,?)`, WorktreeQueueCommitted, WorktreeQueueRemoved)
	if err != nil {
		return out, err
	}
	for rows.Next() {
		var created string
		if err = rows.Scan(&created); err != nil {
			rows.Close()
			return out, err
		}
		createdAt, parseErr := time.Parse(time.RFC3339Nano, created)
		if parseErr != nil {
			rows.Close()
			return out, fmt.Errorf("parse active worktree queue created_at: %w", parseErr)
		}
		if now.Before(createdAt) {
			out.ActiveQueueAgeUnknownCount++
			continue
		}
		out.ActiveQueueAges = append(out.ActiveQueueAges, now.Sub(createdAt))
	}
	if err = rows.Err(); err != nil {
		rows.Close()
		return out, err
	}
	if err = rows.Close(); err != nil {
		return out, err
	}
	var linkedJobs, resolvedJobs int64
	if err = s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM gct_worktree_suggestion_queue_entries WHERE COALESCE(job_id,'') <> ''`).Scan(&linkedJobs); err != nil {
		return out, err
	}
	if err = s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM gct_worktree_suggestion_queue_entries q JOIN gct_review_jobs j ON j.id=q.job_id WHERE COALESCE(q.job_id,'') <> ''`).Scan(&resolvedJobs); err != nil {
		return out, err
	}
	out.QueueToAttachedJobUnknownCount = linkedJobs - resolvedJobs
	out.QueueToAttachedJobSamplesCapped = resolvedJobs > int64(maxStageSamples)
	rows, err = s.db.QueryContext(ctx, `SELECT q.created_at,j.created_at FROM gct_worktree_suggestion_queue_entries q JOIN gct_review_jobs j ON j.id=q.job_id WHERE COALESCE(q.job_id,'') <> '' ORDER BY q.rowid DESC LIMIT ?`, maxStageSamples)
	if err != nil {
		return out, err
	}
	for rows.Next() {
		var queued, admitted string
		if err = rows.Scan(&queued, &admitted); err != nil {
			rows.Close()
			return out, err
		}
		queuedAt, parseErr := time.Parse(time.RFC3339Nano, queued)
		if parseErr != nil {
			rows.Close()
			return out, fmt.Errorf("parse queued worktree entry created_at: %w", parseErr)
		}
		admittedAt, parseErr := time.Parse(time.RFC3339Nano, admitted)
		if parseErr != nil {
			rows.Close()
			return out, fmt.Errorf("parse attached suggestion job created_at: %w", parseErr)
		}
		if admittedAt.Before(queuedAt) {
			out.QueueToAttachedJobUnknownCount++
			continue
		}
		out.QueueToAttachedJob = append(out.QueueToAttachedJob, admittedAt.Sub(queuedAt))
	}
	if err = rows.Err(); err != nil {
		rows.Close()
		return out, err
	}
	if err = rows.Close(); err != nil {
		return out, err
	}
	var knownStages int64
	if err = s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM gct_worktree_suggestion_queue_entries WHERE first_staged_at IS NOT NULL`).Scan(&knownStages); err != nil {
		return out, err
	}
	if err = s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM gct_worktree_suggestion_queue_entries WHERE state IN (?,?,?) AND first_staged_at IS NULL`, WorktreeQueueStaged, WorktreeQueueCommitPending, WorktreeQueueCommitted).Scan(&out.QueueToStageUnknownCount); err != nil {
		return out, err
	}
	out.QueueToStageSamplesCapped = knownStages > int64(maxStageSamples)
	rows, err = s.db.QueryContext(ctx, `SELECT created_at,first_staged_at FROM gct_worktree_suggestion_queue_entries WHERE first_staged_at IS NOT NULL ORDER BY rowid DESC LIMIT ?`, maxStageSamples)
	if err != nil {
		return out, err
	}
	for rows.Next() {
		var created, staged string
		if err = rows.Scan(&created, &staged); err != nil {
			rows.Close()
			return out, err
		}
		createdAt, parseErr := time.Parse(time.RFC3339Nano, created)
		if parseErr != nil {
			rows.Close()
			return out, fmt.Errorf("parse staged worktree queue created_at: %w", parseErr)
		}
		stagedAt, parseErr := time.Parse(time.RFC3339Nano, staged)
		if parseErr != nil {
			rows.Close()
			return out, fmt.Errorf("parse worktree queue first_staged_at: %w", parseErr)
		}
		if stagedAt.Before(createdAt) {
			out.QueueToStageUnknownCount++
			continue
		}
		out.QueueToStage = append(out.QueueToStage, stagedAt.Sub(createdAt))
	}
	if err = rows.Err(); err != nil {
		rows.Close()
		return out, err
	}
	if err = rows.Close(); err != nil {
		return out, err
	}
	return out, nil
}
