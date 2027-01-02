package calendar

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/vrooli/api-core/database"
)

const backgroundSchedulePreviewCommand = "background schedule preview"

var errSchedulePreviewDiscarded = errors.New("schedule preview was discarded")

type claimedSchedulePreview struct {
	id, owner, subject string
	payload            []byte
}

func (s *SchedulePreviewJobs) claim(ctx context.Context) (claimedSchedulePreview, error) {
	var job claimedSchedulePreview
	err := s.db.QueryRowContext(ctx, `UPDATE calendar_schedule_preview_jobs SET state='running'
		WHERE id=(SELECT id FROM calendar_schedule_preview_jobs WHERE state='queued' AND expires_at>?
		ORDER BY created_at,rowid LIMIT 1) RETURNING id,owner_key,owner_subject,input_json`, s.clock.Now().Unix()).
		Scan(&job.id, &job.owner, &job.subject, &job.payload)
	return job, err
}

func (s *SchedulePreviewJobs) run(ctx context.Context) {
	defer close(s.done)
	ticker := s.clock.NewTicker(2 * time.Second)
	defer ticker.Stop()
	for ctx.Err() == nil {
		job, err := s.claim(ctx)
		switch {
		case err == nil:
			s.runJob(ctx, job)
			continue
		case !errors.Is(err, sql.ErrNoRows) && ctx.Err() == nil:
			s.logger.Print("planner background proposal: queue will retry")
		}
		select {
		case <-ctx.Done():
		case <-s.wake:
		case <-ticker.C():
			if _, err := s.db.ExecContext(ctx, `DELETE FROM calendar_schedule_preview_jobs WHERE expires_at<=?`, s.clock.Now().Unix()); err != nil && ctx.Err() == nil {
				s.logger.Print("planner background proposal: expiry cleanup will retry")
			}
		}
	}
}

func (s *SchedulePreviewJobs) runJob(worker context.Context, job claimedSchedulePreview) {
	ctx, cancel := context.WithTimeout(worker, schedulePreviewJobTimeout)
	s.mu.Lock()
	s.activeID, s.cancel = job.id, cancel
	s.mu.Unlock()
	var input SchedulePreviewInput
	err := readSchedulePreviewJobInput(job.payload, &input)
	if err == nil {
		err = s.compute(ctx, job, input)
	}
	cancel()
	s.mu.Lock()
	s.activeID, s.cancel = "", nil
	s.mu.Unlock()
	if worker.Err() != nil {
		return
	}
	state, failure := schedulePreviewJobOutcome(err)
	// The workspace and its queue are separate databases. If publication
	// fails transiently, retry only this state write. Restart recovers the
	// private result through the command receipt if needed.
	ticker := s.clock.NewTicker(2 * time.Second)
	defer ticker.Stop()
	for worker.Err() == nil {
		_, err := s.db.ExecContext(worker, `UPDATE calendar_schedule_preview_jobs
			SET state=?,failure=?,owner_subject='',completed=CASE WHEN ?='ready' THEN ? ELSE completed END
			WHERE id=? AND state='running'`, state, failure, state, len(input.WorkItemIDs), job.id)
		if err == nil {
			return
		}
		if worker.Err() == nil {
			s.logger.Print("planner background proposal: result publication will retry")
		}
		select {
		case <-worker.Done():
		case <-ticker.C():
		}
	}
}

func schedulePreviewJobOutcome(err error) (state, failure string) {
	if err == nil {
		return "ready", ""
	}
	var changed ErrScheduleRevisionConflict
	var missing ErrWorkItemNotFound
	switch {
	case errors.As(err, &changed):
		return "failed", "The schedule changed while planning. Refresh the proposal."
	case errors.As(err, &missing):
		return "failed", "Some selected work is no longer available. Select from current work and try again."
	case errors.Is(err, context.DeadlineExceeded):
		return "failed", "The proposal took too long. Try a shorter date range or fewer items."
	default:
		return "failed", "Could not prepare this proposal. Try again."
	}
}

func (s *SchedulePreviewJobs) compute(ctx context.Context, job claimedSchedulePreview, input SchedulePreviewInput) error {
	report := func(n int) error {
		result, err := s.db.ExecContext(ctx, `UPDATE calendar_schedule_preview_jobs SET completed=? WHERE id=? AND state='running'`, n, job.id)
		if err != nil {
			return err
		}
		updated, err := result.RowsAffected()
		if err == nil && updated == 0 {
			return context.Canceled
		}
		return err
	}
	// Cancel may race registration. Check persisted state before allocating
	// solver work even when Cancel could not find the in-memory callback.
	if err := report(0); err != nil {
		return err
	}
	var snapshot schedulePreviewSnapshot
	recovered := false
	err := s.workspaces.WithExistingWorkspace(ctx, job.owner, func(db *database.RoutedDB) error {
		tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
		if err != nil {
			return err
		}
		defer tx.Rollback()
		_, _, err = readSchedulePreviewReceipt(ctx, tx, job.id)
		if err == nil {
			recovered = true
			return nil
		}
		if !errors.Is(err, ErrSchedulePreviewJobMissing) {
			return err
		}
		repo := sqliteRepository{db: db, clock: s.clock, id: uuid.NewString}
		// Work off a consistent reader snapshot, leaving the workspace writer
		// available for native acknowledgments and accepted calendar actions.
		snapshot, err = repo.solveSchedulePreview(ctx, tx, job.subject, input, report)
		return err
	})
	if err != nil || recovered {
		return err
	}
	if err := report(len(input.WorkItemIDs)); err != nil {
		return err
	}
	return s.workspaces.WithBackgroundWorkspace(ctx, job.owner, func(db *database.RoutedDB) error {
		repo := sqliteRepository{db: db, clock: s.clock, id: uuid.NewString}
		_, err := runScheduleCommand(ctx, db, backgroundSchedulePreviewCommand, job.id, job.id, input, func(tx *sql.Tx) (ScheduleProposal, error) {
			p := snapshot.proposal
			if err := checkProposalRevision(ctx, tx, p.BaseRevision, p.BaseRevision); err != nil {
				return ScheduleProposal{}, err
			}
			return p, repo.storeSchedulePreview(ctx, tx, snapshot)
		})
		return err
	})
}

func readSchedulePreviewReceipt(ctx context.Context, db database.SQLExecutor, id string) (ScheduleProposal, bool, error) {
	var proposal ScheduleProposal
	var payload []byte
	err := db.QueryRowContext(ctx, `SELECT response_json FROM calendar_schedule_commands
		WHERE operation=? AND target_id=? AND idempotency_key=?`, backgroundSchedulePreviewCommand, id, id).Scan(&payload)
	if errors.Is(err, sql.ErrNoRows) {
		return proposal, false, ErrSchedulePreviewJobMissing
	}
	if err != nil {
		return proposal, false, err
	}
	if len(payload) == 0 {
		return proposal, false, errSchedulePreviewDiscarded
	}
	if err := json.Unmarshal(payload, &proposal); err != nil {
		return proposal, false, err
	}
	var applied bool
	err = db.QueryRowContext(ctx, `SELECT applied_idempotency_key <> '' FROM schedule_proposals WHERE id=?`, proposal.ID).Scan(&applied)
	if errors.Is(err, sql.ErrNoRows) {
		return ScheduleProposal{}, false, ErrSchedulePreviewJobMissing
	}
	return proposal, applied, err
}

func discardSchedulePreviewReceipt(ctx context.Context, db database.SQLExecutor, id string) error {
	tx, err := beginScheduleWrite(ctx, db)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	proposal, applied, err := readSchedulePreviewReceipt(ctx, tx, id)
	if errors.Is(err, errSchedulePreviewDiscarded) {
		return nil
	}
	if err != nil {
		return err
	}
	if applied {
		return ErrProposalAlreadyApplied{proposal.ID}
	}
	for _, query := range []string{
		`DELETE FROM schedule_proposal_setup WHERE placement_id IN (SELECT id FROM schedule_proposal_placements WHERE proposal_id=?)`,
		`DELETE FROM schedule_proposal_placements WHERE proposal_id=?`,
		`DELETE FROM calendar_schedule_proposal_days WHERE proposal_id=?`,
		`DELETE FROM calendar_proposal_days WHERE proposal_id=?`,
		`DELETE FROM calendar_proposal_inputs WHERE proposal_id=?`,
		`DELETE FROM calendar_proposal_policy_revisions WHERE proposal_id=?`,
		`DELETE FROM schedule_proposals WHERE id=?`,
	} {
		if _, err := tx.ExecContext(ctx, query, proposal.ID); err != nil {
			return err
		}
	}
	// Retain only a marker so a read or retry can recognize the committed
	// discard even if updating the queue is interrupted.
	if _, err := tx.ExecContext(ctx, `UPDATE calendar_schedule_commands SET request_json='',response_json=''
		WHERE operation=? AND target_id=? AND idempotency_key=?`, backgroundSchedulePreviewCommand, id, id); err != nil {
		return err
	}
	return tx.Commit()
}
