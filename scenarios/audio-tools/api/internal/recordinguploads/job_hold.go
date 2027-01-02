package recordinguploads

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

var ErrHeldByJob = errors.New("recording upload is already attached to a transcription job")

// HoldForJob reserves a sealed upload in the same transaction as job admission.
func HoldForJob(ctx context.Context, tx *sql.Tx, owner, id, jobID string, now time.Time) error {
	var sealed bool
	err := tx.QueryRowContext(ctx, `SELECT sealed FROM stt_recording_uploads
		WHERE owner = ? AND id = ? AND expires_at_ms > ?`, owner, id, now.UnixMilli()).Scan(&sealed)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if !sealed {
		return ErrUnsealed
	}
	result, err := tx.ExecContext(ctx, `INSERT INTO stt_recording_upload_job_holds (job_id, upload_id, active)
		VALUES (?, ?, 1) ON CONFLICT (upload_id) DO NOTHING`, jobID, id)
	return requireHoldChange(result, err, ErrHeldByJob)
}

// JobUploadID resolves the source reference retained for an admitted job.
func JobUploadID(ctx context.Context, q queryRower, jobID string) (string, error) {
	var id string
	err := q.QueryRowContext(ctx, `SELECT upload_id FROM stt_recording_upload_job_holds WHERE job_id = ?`, jobID).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		err = nil
	}
	return id, err
}

// RearmJobHold protects a retry only while the owner still has a live upload.
func RearmJobHold(ctx context.Context, tx *sql.Tx, owner, id, jobID string, now time.Time) error {
	result, err := tx.ExecContext(ctx, `UPDATE stt_recording_upload_job_holds SET active = 1
		WHERE job_id = ? AND upload_id = ? AND EXISTS (SELECT 1 FROM stt_recording_uploads
			WHERE id = ? AND owner = ? AND sealed = 1 AND expires_at_ms > ?)`, jobID, id, id, owner, now.UnixMilli())
	return requireHoldChange(result, err, ErrNotFound)
}

// FinishJobHold releases active protection on retryable failure. Completion
// and cancellation consume the original staged bytes alongside the job update.
func FinishJobHold(ctx context.Context, tx *sql.Tx, owner, id, jobID string, consume bool, now time.Time) error {
	if !consume {
		result, err := tx.ExecContext(ctx, `UPDATE stt_recording_upload_job_holds SET active = 0 WHERE job_id = ? AND upload_id = ?`, jobID, id)
		return requireHoldChange(result, err, ErrNotFound)
	}
	result, err := tx.ExecContext(ctx, `DELETE FROM stt_recording_upload_job_holds WHERE job_id = ? AND upload_id = ?`, jobID, id)
	if err := requireHoldChange(result, err, ErrNotFound); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO stt_recording_upload_receipts
		(id, owner, request_key, total_bytes, sha256, next_sequence, expires_at_ms)
		SELECT id, owner, request_key, total_bytes, sha256, next_sequence, ?
		FROM stt_recording_uploads WHERE owner = ? AND id = ?`, now.Add(receiptTTL).UnixMilli(), owner, id); err != nil {
		return err
	}
	return removeUpload(ctx, tx, owner, id)
}

func requireHoldChange(result sql.Result, err error, unchanged error) error {
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err == nil && n != 1 {
		return unchanged
	}
	return err
}

// WithJobSource provides sequential and bounded random access to authenticated
// chunks for an active job hold. The source is valid during consume. Active
// holds outlive upload expiry and remain attached across process restarts.
func (s *Service) WithJobSource(ctx context.Context, owner, id, jobID string, consume func(Metadata, Source) error) error {
	if owner == "" || !validID(id) || !validID(jobID) || consume == nil {
		return ErrInvalid
	}
	sourceCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	return s.repo.withJobSource(sourceCtx, owner, id, jobID, consume)
}

func (r *SQLite) withJobSource(ctx context.Context, owner, id, jobID string, consume func(Metadata, Source) error) error {
	meta, err := readUpload(r.db.QueryRowContext(ctx, `SELECT `+uploadColumns+`
		FROM stt_recording_uploads WHERE owner = ? AND id = ? AND sealed = 1
		AND EXISTS (SELECT 1 FROM stt_recording_upload_job_holds WHERE upload_id = ? AND job_id = ? AND active = 1)`,
		owner, id, id, jobID))
	if err != nil {
		return err
	}
	return consume(meta, r.reader(ctx, owner, meta))
}
