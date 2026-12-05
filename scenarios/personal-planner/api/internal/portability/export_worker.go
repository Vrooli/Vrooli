package portability

import (
	"bufio"
	"context"
	"database/sql"
	"errors"
	"os"
	"time"

	"github.com/vrooli/api-core/database"
)

func (s *TransferJobs) run(ctx context.Context) {
	defer close(s.done)
	tick := s.clock.NewTicker(time.Minute)
	defer tick.Stop()
	recovering := false
	for {
		if recovering && ctx.Err() == nil {
			recovering = s.requeueClaims(ctx) != nil
			if recovering {
				s.logger.Print("Planner transfer worker could not recover outstanding jobs")
			}
		}
		if !recovering {
			recovering = s.processQueuedTransfers(ctx) != nil
			if recovering && ctx.Err() == nil {
				s.logger.Print("Planner transfer worker could not process queued portability work")
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-s.wake:
		case <-tick.C():
			if err := s.prune(ctx); err != nil {
				s.logger.Print("Planner export worker could not expire old backups")
			}
			if err := s.pruneImports(ctx); err != nil {
				s.logger.Print("Planner restore worker could not expire old uploads")
			}
		}
	}
}

func (s *TransferJobs) processQueuedTransfers(ctx context.Context) error {
	for ctx.Err() == nil {
		imported, importErr := s.nextImport(ctx)
		exported, exportErr := s.nextExport(ctx)
		if err := errors.Join(importErr, exportErr); err != nil {
			return err
		}
		if !imported && !exported {
			return nil
		}
	}
	return ctx.Err()
}

func (s *TransferJobs) nextExport(ctx context.Context) (bool, error) {
	var id, ownerKey, ownerSubject string
	err := s.db.QueryRowContext(ctx, `UPDATE workspace_export_jobs SET state='running'
		WHERE id=(SELECT id FROM workspace_export_jobs WHERE state='queued' AND expires_at>? ORDER BY created_at,id LIMIT 1)
		RETURNING id,owner_key,owner_subject`, s.clock.Now().Unix()).Scan(&id, &ownerKey, &ownerSubject)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	jobCtx, done := s.activate(ctx, id)
	defer done()
	// Cancellation that raced between claim and active registration must
	// not run a snapshot. Later cancels interrupt the active context.
	var running bool
	if err := s.db.QueryRowContext(jobCtx, `SELECT EXISTS(SELECT 1 FROM workspace_export_jobs WHERE id=? AND state='running')`, id).Scan(&running); err != nil || !running {
		if errors.Is(err, context.Canceled) {
			return true, nil
		}
		return true, err
	}
	progress, err := s.writeFile(jobCtx, id, ownerKey, ownerSubject)
	if ctx.Err() != nil {
		return true, nil // A restarted lifecycle resumes the durable job.
	}
	if errors.Is(err, context.Canceled) {
		return true, nil // The owner already committed cancellation.
	}
	if err != nil {
		failure := "export_failed"
		if errors.Is(err, ErrTooLarge) {
			failure = "backup_too_large"
		}
		result, err := s.db.ExecContext(ctx, `UPDATE workspace_export_jobs SET state='failed',failure=?,owner_subject='' WHERE id=? AND state='running'`, failure, id)
		if err != nil {
			return true, err
		}
		changed, err := result.RowsAffected()
		if err == nil && changed == 1 {
			s.removeFile(jobFile(id))
		}
		return true, err
	}
	result, err := s.db.ExecContext(ctx, `UPDATE workspace_export_jobs SET state='ready',records=?,bytes=?,owner_subject='',expires_at=?
		WHERE id=? AND state='running'`, progress.Records, progress.Bytes, s.clock.Now().Add(jobLifetime).Unix(), id)
	if err != nil {
		// Publication may have committed despite the reported error. Preserve
		// the artifact until the durable job state determines how to recover.
		return true, err
	}
	changed, err := result.RowsAffected()
	if err == nil && changed == 0 {
		s.removeFile(jobFile(id))
	}
	return true, err
}

func (s *TransferJobs) writeFile(ctx context.Context, id, ownerKey, ownerSubject string) (exportProgress, error) {
	var progress exportProgress
	if !validUUID(id) {
		return progress, ErrExportMissing
	}
	partial := partialFile(id)
	defer s.removeFile(partial)
	f, err := s.files.OpenFile(partial, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return progress, err
	}
	defer f.Close()
	writer := bufio.NewWriterSize(f, 64<<10)
	err = s.workspaces.WithExistingWorkspace(ctx, ownerKey, func(db *database.RoutedDB) error {
		return NewStore(db, s.clock).writeNative(ctx, ownerSubject, writer, func(update exportProgress) error {
			progress = update
			_, err := s.db.ExecContext(ctx, `UPDATE workspace_export_jobs SET records=?,bytes=? WHERE id=? AND state='running'`, update.Records, update.Bytes, id)
			return err
		})
	})
	if err != nil {
		return progress, err
	}
	if err := ctx.Err(); err != nil {
		return progress, err
	}
	if err := writer.Flush(); err != nil {
		return progress, err
	}
	if err := f.Sync(); err != nil {
		return progress, err
	}
	if err := f.Close(); err != nil {
		return progress, err
	}
	return progress, s.files.Rename(partial, jobFile(id))
}

func (s *TransferJobs) activate(ctx context.Context, id string) (context.Context, func()) {
	jobCtx, cancel := context.WithCancel(ctx)
	s.activeMu.Lock()
	s.activeID, s.activeCancel = id, cancel
	s.activeMu.Unlock()
	return jobCtx, func() {
		cancel()
		s.activeMu.Lock()
		s.activeID, s.activeCancel = "", nil
		s.activeMu.Unlock()
	}
}
