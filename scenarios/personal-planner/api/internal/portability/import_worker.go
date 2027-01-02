package portability

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/vrooli/api-core/database"
)

func (s *TransferJobs) nextImport(ctx context.Context) (bool, error) {
	var id, ownerKey, owner, phase, stored string
	var size int64
	err := s.db.QueryRowContext(ctx, `UPDATE workspace_import_jobs
		SET state=CASE WHEN state='queued' THEN 'validating' ELSE 'applying' END, records=0
		WHERE id=(SELECT id FROM workspace_import_jobs WHERE state IN ('queued','apply_queued') AND expires_at>? ORDER BY created_at,id LIMIT 1)
		RETURNING id,owner_key,owner_subject,state,preview,bytes`, s.clock.Now().Unix()).Scan(&id, &ownerKey, &owner, &phase, &stored, &size)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	jobCtx, done := s.activate(ctx, id)
	defer done()
	var active bool
	if err := s.db.QueryRowContext(jobCtx, `SELECT EXISTS(SELECT 1 FROM workspace_import_jobs WHERE id=? AND state=?)`, id, phase).Scan(&active); err != nil || !active {
		if errors.Is(err, context.Canceled) {
			return true, nil
		}
		return true, err
	}

	var reviewed Preview
	var digest string
	if phase == "applying" {
		if err := json.Unmarshal([]byte(stored), &reviewed); err != nil || reviewed.Digest == "" {
			return true, s.finishImport(ctx, id, "failed", "", "Planner could not open the reviewed backup", nil)
		}
		digest = reviewed.Digest
	}
	preview, restoreErr := s.processImport(jobCtx, id, ownerKey, owner, phase, size, digest)
	if ctx.Err() != nil || errors.Is(restoreErr, context.Canceled) {
		return true, nil // A durable restart or the owner resolves cancellation.
	}
	if restoreErr != nil {
		return true, s.finishImport(ctx, id, "failed", "", restoreFailure(restoreErr), nil)
	}
	state := "previewed"
	if digest != "" || preview.AlreadyRestored {
		state = "restored"
	}
	data, err := json.Marshal(preview)
	if err != nil {
		return true, err
	}
	total := 0
	for _, count := range preview.Counts {
		total += count
	}
	return true, s.finishImport(ctx, id, state, string(data), "", &total)
}

func (s *TransferJobs) processImport(ctx context.Context, id, ownerKey, owner, phase string, size int64, digest string) (Preview, error) {
	if !validUUID(id) {
		return Preview{}, ErrImportMissing
	}
	f, err := s.files.Open(importFile(id))
	if err != nil {
		return Preview{}, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() != size {
		return Preview{}, ErrImportMissing
	}
	var result Preview
	err = s.workspaces.WithBackgroundWorkspace(ctx, ownerKey, func(db *database.RoutedDB) error {
		report := func(n int) error {
			_, err := s.db.ExecContext(ctx, `UPDATE workspace_import_jobs SET records=? WHERE id=? AND state=?`, n, id, phase)
			return err
		}
		var onScan, onInsert func(int) error
		if digest == "" {
			onScan = report
		} else {
			onInsert = report
		}
		var err error
		result, err = NewStore(db, s.clock).restoreReader(ctx, owner, f, digest, onScan, onInsert, func(tx *sql.Tx) error {
			// CAS against a concurrent cancel before committing the owner
			// transaction. Restart recovers a committed write via its receipt.
			status, err := s.db.ExecContext(ctx, `UPDATE workspace_import_jobs SET state='committing'
				WHERE id=? AND state='applying' AND expires_at>?`, id, s.clock.Now().Unix())
			if err != nil {
				return err
			}
			changed, err := status.RowsAffected()
			if err != nil {
				return err
			}
			if changed != 1 {
				return context.Canceled
			}
			return tx.Commit()
		})
		return err
	})
	return result, err
}

func (s *TransferJobs) finishImport(ctx context.Context, id, state, preview, failure string, total *int) error {
	result, err := s.db.ExecContext(ctx, `UPDATE workspace_import_jobs
		SET state=?,preview=?,failure=?,records=COALESCE(?,records),owner_subject=CASE WHEN ?='previewed' THEN owner_subject ELSE '' END
		WHERE id=? AND state IN ('validating','applying','committing')`, state, preview, failure, total, state, id)
	if err != nil {
		// The routing update may have succeeded. Keep an upload for an
		// outstanding claim and clean it up for a confirmed terminal receipt.
		return errors.Join(err, s.reconcileImportFile(ctx, importFile(id)))
	}
	changed, err := result.RowsAffected()
	if err == nil && changed == 1 && state != "previewed" {
		s.removeFile(importFile(id))
	}
	return err
}

func restoreFailure(err error) string {
	var invalid InvalidSnapshot
	switch {
	case errors.As(err, &invalid):
		return invalid.Error()
	case errors.Is(err, ErrDestination), errors.Is(err, ErrPreview), errors.Is(err, ErrTooLarge):
		return err.Error()
	default:
		return "Planner could not complete this restore"
	}
}
