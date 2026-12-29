package scenarioruntime

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/vrooli/vrooli/internal/sqliteutil"
)

// Outcomes of a shared clock run.
const (
	JobRunning = "running"
	JobDone    = "done"
	JobFailed  = "failed"
	// JobMissed was due while the computer was off or asleep, too long ago to
	// still be wanted.
	JobMissed = "missed"
)

// maxJobRunsKept bounds the history of each job.
const maxJobRunsKept = 100

// ErrJobRunExists means this due time was already handled.
var ErrJobRunExists = errors.New("this job was already run for that time")

// JobRun is one time a job of the shared clock ran, or should have.
type JobRun struct {
	RunID string
	JobID string
	App   string
	// Asked: a person ran it. Then DueAt is nil.
	Asked      bool
	DueAt      *time.Time
	StartedAt  time.Time
	FinishedAt *time.Time
	Outcome    string
	Message    string
}

// ClockCheckedUntil is the time up to which every due job has been handled.
// ErrNotFound before the clock ran for the first time.
func (s *SQLiteStore) ClockCheckedUntil(ctx context.Context) (time.Time, error) {
	var value string
	if err := s.db.QueryRowContext(ctx, `SELECT checked_until FROM runtime_clock WHERE clock_id = 1`).Scan(&value); err != nil {
		return time.Time{}, mapRowErr(err)
	}
	return sqliteutil.ParseRequiredTime(value)
}

// SetClockCheckedUntil moves the clock on. It never moves back.
func (s *SQLiteStore) SetClockCheckedUntil(ctx context.Context, at time.Time) error {
	return s.withRetryableTx(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO runtime_clock (clock_id, checked_until) VALUES (1, ?)
ON CONFLICT(clock_id) DO UPDATE SET checked_until = excluded.checked_until WHERE excluded.checked_until > checked_until`, formatTime(at))
		return err
	})
}

// StartJobRun records that a run began. For the clock's own runs one due time
// can be recorded once, so a supervisor that restarts cannot run a job twice.
func (s *SQLiteStore) StartJobRun(ctx context.Context, run JobRun) (JobRun, error) {
	if run.JobID == "" || run.App == "" {
		return JobRun{}, errors.New("start job run: job and app are required")
	}
	if run.RunID == "" {
		run.RunID = newID("job")
	}
	if run.StartedAt.IsZero() {
		run.StartedAt = s.now()
	}
	if run.Outcome == "" {
		run.Outcome = JobRunning
	}
	err := s.withRetryableTx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `INSERT INTO runtime_job_runs
(run_id, job_id, app, asked, due_at, started_at, finished_at, outcome, message) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			run.RunID, run.JobID, run.App, run.Asked, optionalTime(run.DueAt), formatTime(run.StartedAt),
			optionalTime(run.FinishedAt), run.Outcome, run.Message); err != nil {
			if isUniqueConstraint(err) {
				return ErrJobRunExists
			}
			return fmt.Errorf("record run of job %s: %w", run.JobID, err)
		}
		_, err := tx.ExecContext(ctx, `DELETE FROM runtime_job_runs WHERE job_id = ? AND run_id NOT IN (
SELECT run_id FROM runtime_job_runs WHERE job_id = ? ORDER BY started_at DESC, run_id DESC LIMIT ?)`, run.JobID, run.JobID, maxJobRunsKept)
		return err
	})
	return run, err
}

// FinishJobRun records how a run ended. A run that already ended is unchanged.
func (s *SQLiteStore) FinishJobRun(ctx context.Context, runID, outcome, message string) error {
	return s.withRetryableTx(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `UPDATE runtime_job_runs SET finished_at = ?, outcome = ?, message = ?
WHERE run_id = ? AND outcome = ?`, formatTime(s.now()), outcome, message, runID, JobRunning)
		return err
	})
}

// FailUnfinishedClockRuns closes runs whose supervisor died. Runs a person
// started belong to the command that is waiting for them and are left alone.
func (s *SQLiteStore) FailUnfinishedClockRuns(ctx context.Context, message string) error {
	return s.withRetryableTx(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `UPDATE runtime_job_runs SET finished_at = ?, outcome = ?, message = ?
WHERE outcome = ? AND asked = 0`, formatTime(s.now()), JobFailed, message, JobRunning)
		return err
	})
}

// ListJobRuns returns runs, newest first. An empty job id means every job.
func (s *SQLiteStore) ListJobRuns(ctx context.Context, jobID string, limit int) ([]JobRun, error) {
	if limit <= 0 {
		limit = maxJobRunsKept
	}
	rows, err := s.db.QueryContext(ctx, `SELECT run_id, job_id, app, asked, due_at, started_at, finished_at, outcome, message
FROM runtime_job_runs WHERE (? = '' OR job_id = ?) ORDER BY started_at DESC, run_id DESC LIMIT ?`, jobID, jobID, limit)
	if err != nil {
		return nil, fmt.Errorf("list job runs: %w", err)
	}
	defer rows.Close()
	var out []JobRun
	for rows.Next() {
		var run JobRun
		var started string
		var due, finished sql.NullString
		if err := rows.Scan(&run.RunID, &run.JobID, &run.App, &run.Asked, &due, &started, &finished, &run.Outcome, &run.Message); err != nil {
			return nil, fmt.Errorf("read job run: %w", err)
		}
		if run.StartedAt, err = sqliteutil.ParseRequiredTime(started); err != nil {
			return nil, err
		}
		if run.DueAt, err = sqliteutil.ParseOptionalTime(due); err != nil {
			return nil, err
		}
		if run.FinishedAt, err = sqliteutil.ParseOptionalTime(finished); err != nil {
			return nil, err
		}
		out = append(out, run)
	}
	return out, rows.Err()
}

func optionalTime(at *time.Time) any {
	if at == nil {
		return nil
	}
	return formatTime(*at)
}
