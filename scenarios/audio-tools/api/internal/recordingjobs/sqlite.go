package recordingjobs

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"time"

	"audio-tools/internal/byokstore"
	"audio-tools/internal/recordinguploads"
	"github.com/vrooli/api-core/database"
)

const jobColumns = `id, model_id, result, status, failure_code, attempt, created_at_ms, updated_at_ms`
const submissionLookup = `SELECT id, request_digest FROM stt_recording_jobs WHERE owner = ? AND request_key = ?`

type SQLite struct {
	db             *database.RoutedDB
	codec          *byokstore.Encryptor
	fingerprintKey []byte
	scope          recordinguploads.OwnerScopeKey
}

func NewSQLite(db *database.RoutedDB, localRootKey []byte) (*SQLite, error) {
	if len(localRootKey) != 32 {
		return nil, errors.New("recording jobs need a 32-byte local root key")
	}
	derive := func(purpose string) []byte {
		mac := hmac.New(sha256.New, localRootKey)
		_, _ = mac.Write([]byte("audio-tools/recording-jobs/v1/" + purpose))
		return mac.Sum(nil)
	}
	codec, err := byokstore.NewEncryptor(derive("payload"))
	if err != nil {
		return nil, err
	}
	return &SQLite{db: db, codec: codec, fingerprintKey: derive("request-fingerprint"), scope: recordinguploads.NewOwnerScopeKey(localRootKey)}, nil
}

func (r *SQLite) OwnerScope(owner string) string { return r.scope.For(owner) }

func payloadBinding(id, kind string) []byte { return []byte(id + ":" + kind) }

func (r *SQLite) Submit(ctx context.Context, input Submission, now time.Time) (Job, error) {
	fingerprint := hmac.New(sha256.New, r.fingerprintKey)
	_, _ = fingerprint.Write([]byte(input.Owner + "\x00"))
	_, _ = fingerprint.Write([]byte(input.RequestedModelID + "\x00"))
	_, _ = fingerprint.Write(input.Request)
	if input.Checkpointed {
		_, _ = fingerprint.Write([]byte("\x00checkpointed-v1"))
	}
	if input.UploadID != "" {
		_, _ = fingerprint.Write([]byte("\x00staged-upload-v1:" + input.UploadID))
	}
	digest := hex.EncodeToString(fingerprint.Sum(nil))

	// An existing request key already has durable input and any upload hold.
	// A miss still needs the insert transaction's uniqueness and capacity checks.
	existingID, err := matchSubmission(r.db.QueryRowContext(ctx, submissionLookup, input.Owner, input.RequestKey), digest)
	if err == nil {
		return r.Get(ctx, input.Owner, existingID)
	}
	if !errors.Is(err, ErrNotFound) {
		return Job{}, err
	}

	sealed, err := r.codec.SealWithAAD(input.Request, payloadBinding(input.ID, "input"))
	if err != nil {
		return Job{}, err
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return Job{}, err
	}
	defer tx.Rollback()
	row := tx.QueryRowContext(ctx, `INSERT INTO stt_recording_jobs
		(id, owner, request_key, request_digest, model_id, request, status, created_at_ms, updated_at_ms)
		SELECT ?, ?, ?, ?, ?, ?, 'queued', ?, ?
		WHERE ? <> '' AND (SELECT count(*) FROM stt_recording_jobs WHERE request IS NOT NULL) < 8
		  AND (SELECT count(*) FROM stt_recording_jobs WHERE owner = ? AND request IS NOT NULL) < 2
		ON CONFLICT (owner, request_key) DO NOTHING RETURNING `+jobColumns,
		input.ID, input.Owner, input.RequestKey, digest, input.ModelID, sealed, now.UnixMilli(), now.UnixMilli(), input.ModelID, input.Owner)
	job, err := readJob(row)
	if err == nil {
		if input.UploadID != "" {
			if err := recordinguploads.HoldForJob(ctx, tx, input.Owner, input.UploadID, job.ID, now); err != nil {
				return Job{}, err
			}
		}
		if input.Checkpointed || input.UploadID != "" {
			if _, err := tx.ExecContext(ctx, `INSERT INTO stt_recording_checkpoints (job_id) VALUES (?)`, job.ID); err != nil {
				return Job{}, err
			}
		}
	}
	if errors.Is(err, ErrNotFound) {
		job.ID, err = matchSubmission(tx.QueryRowContext(ctx, submissionLookup, input.Owner, input.RequestKey), digest)
		if errors.Is(err, ErrNotFound) {
			if input.ModelID == "" {
				return Job{}, ErrModel
			}
			return Job{}, ErrCapacity
		}
	}
	if err != nil {
		return Job{}, err
	}
	if err := tx.Commit(); err != nil {
		return Job{}, err
	}
	return r.Get(ctx, input.Owner, job.ID)
}

func matchSubmission(row *sql.Row, digest string) (string, error) {
	var id, storedDigest string
	if err := row.Scan(&id, &storedDigest); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return "", ErrNotFound
		}
		return "", err
	}
	if storedDigest != digest {
		return "", ErrConflict
	}
	return id, nil
}

func (r *SQLite) Get(ctx context.Context, owner, id string) (Job, error) {
	var samples sql.NullInt64
	var partial []byte
	job, err := readJob(r.db.QueryRowContext(ctx, `SELECT `+jobColumns+`, committed_samples, partial_result
		FROM stt_recording_jobs LEFT JOIN stt_recording_checkpoints ON id = job_id WHERE owner = ? AND id = ?`, owner, id), &samples, &partial)
	if err == nil && samples.Valid {
		job, err = r.openCheckpoint(job, Checkpoint{Samples: samples.Int64, Result: partial})
	}
	return r.openResult(job, err)
}

func (r *SQLite) withCheckpoint(ctx context.Context, job Job, err error) (Job, error) {
	if err != nil {
		return job, err
	}
	var checkpoint Checkpoint
	err = r.db.QueryRowContext(ctx, `SELECT committed_samples, partial_result FROM stt_recording_checkpoints WHERE job_id = ?`, job.ID).
		Scan(&checkpoint.Samples, &checkpoint.Result)
	if errors.Is(err, sql.ErrNoRows) {
		return job, nil
	}
	if err != nil {
		return job, err
	}
	return r.openCheckpoint(job, checkpoint)
}

func (r *SQLite) openCheckpoint(job Job, checkpoint Checkpoint) (Job, error) {
	if checkpoint.Result != nil {
		result, err := r.codec.OpenWithAAD(checkpoint.Result, payloadBinding(job.ID, "checkpoint"))
		if err != nil {
			return job, err
		}
		checkpoint.Result = result
	}
	job.Checkpoint = &checkpoint
	return job, nil
}

func (r *SQLite) List(ctx context.Context, owner string) ([]Job, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT id, model_id, NULL, status, failure_code, attempt, created_at_ms, updated_at_ms, committed_samples
		FROM stt_recording_jobs LEFT JOIN stt_recording_checkpoints ON id = job_id
		WHERE owner = ? ORDER BY created_at_ms DESC, id DESC LIMIT 50`, owner)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var jobs []Job
	for rows.Next() {
		var samples sql.NullInt64
		job, err := readJob(rows, &samples)
		if err != nil {
			return nil, err
		}
		if samples.Valid {
			job.Checkpoint = &Checkpoint{Samples: samples.Int64}
		}
		jobs = append(jobs, job)
	}
	return jobs, rows.Err()
}

func (r *SQLite) Claim(ctx context.Context, now time.Time, lease time.Duration) (Work, error) {
	var work Work
	row := r.db.QueryRowContext(ctx, `UPDATE stt_recording_jobs SET status = 'running', attempt = attempt + 1,
		lease_until_ms = ?, updated_at_ms = ? WHERE id = (
		SELECT id FROM stt_recording_jobs WHERE status = 'queued' OR (status = 'running' AND lease_until_ms <= ?)
		ORDER BY created_at_ms, id LIMIT 1
	) RETURNING `+jobColumns+`, request, owner`, now.Add(lease).UnixMilli(), now.UnixMilli(), now.UnixMilli())
	job, err := readJob(row, &work.Request, &work.Owner)
	work.Job, err = r.withCheckpoint(ctx, job, err)
	if err == nil && work.Checkpoint != nil {
		work.UploadID, err = recordinguploads.JobUploadID(ctx, r.db, work.ID)
	}
	if err == nil {
		// An unreadable input is terminal for this attempt. The worker records
		// invalid_recording without contacting a provider.
		work.Request, _ = r.codec.OpenWithAAD(work.Request, payloadBinding(work.ID, "input"))
	}
	return work, err
}

func (r *SQLite) SaveCheckpoint(ctx context.Context, work Work, next Checkpoint, now time.Time) error {
	sealed, err := r.codec.SealWithAAD(next.Result, payloadBinding(work.ID, "checkpoint"))
	if err != nil {
		return err
	}
	return checkAttempt(r.db.ExecContext(ctx, `UPDATE stt_recording_checkpoints SET committed_samples = ?, partial_result = ?
		WHERE job_id = ? AND committed_samples < ? AND EXISTS (
			SELECT 1 FROM stt_recording_jobs WHERE id = ? AND attempt = ? AND status = 'running' AND lease_until_ms > ?
		)`, next.Samples, sealed, work.ID, next.Samples, work.ID, work.Attempt, now.UnixMilli()))
}

func (r *SQLite) Renew(ctx context.Context, work Work, now time.Time, lease time.Duration) error {
	return checkAttempt(r.db.ExecContext(ctx, `UPDATE stt_recording_jobs SET lease_until_ms = ?
		WHERE id = ? AND attempt = ? AND status = 'running' AND lease_until_ms > ?`,
		now.Add(lease).UnixMilli(), work.ID, work.Attempt, now.UnixMilli()))
}

func (r *SQLite) Finish(ctx context.Context, work Work, result []byte, failure string, now time.Time) error {
	if failure == "" {
		sealed, err := r.codec.SealWithAAD(result, payloadBinding(work.ID, "result"))
		if err != nil {
			return err
		}
		result = sealed
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	err = checkAttempt(tx.ExecContext(ctx, `UPDATE stt_recording_jobs
		SET status = CASE WHEN ? = '' THEN 'completed' ELSE 'failed' END,
		request = CASE WHEN ? = '' THEN NULL ELSE request END,
		result = ?, failure_code = ?, lease_until_ms = 0, updated_at_ms = ?
		WHERE id = ? AND attempt = ? AND status = 'running' AND lease_until_ms > ?`,
		failure, failure, result, failure, now.UnixMilli(), work.ID, work.Attempt, now.UnixMilli()))
	if err != nil {
		return err
	}
	if work.UploadID != "" {
		if err := recordinguploads.FinishJobHold(ctx, tx, work.Owner, work.UploadID, work.ID, failure == "", now); err != nil {
			return err
		}
	}
	if failure == "" && work.Checkpoint != nil {
		if _, err := tx.ExecContext(ctx, `UPDATE stt_recording_checkpoints SET partial_result = NULL WHERE job_id = ?`, work.ID); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (r *SQLite) openResult(job Job, err error) (Job, error) {
	if err == nil && job.Status == Completed && job.Result != nil {
		job.Result, err = r.codec.OpenWithAAD(job.Result, payloadBinding(job.ID, "result"))
		if err == nil && job.Result == nil {
			job.Result = []byte{}
		}
	}
	return job, err
}

func (r *SQLite) Release(ctx context.Context, work Work, now time.Time) error {
	return checkAttempt(r.db.ExecContext(ctx, `UPDATE stt_recording_jobs SET status = 'queued',
		lease_until_ms = 0, updated_at_ms = ? WHERE id = ? AND attempt = ? AND status = 'running'`,
		now.UnixMilli(), work.ID, work.Attempt))
}

func (r *SQLite) Cancel(ctx context.Context, owner, id string, now time.Time) (Job, error) {
	return r.changeSourceStatus(ctx, owner, id, now, true)
}

func (r *SQLite) Retry(ctx context.Context, owner, id string, now time.Time) (Job, error) {
	return r.changeSourceStatus(ctx, owner, id, now, false)
}

func (r *SQLite) changeSourceStatus(ctx context.Context, owner, id string, now time.Time, cancel bool) (Job, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return Job{}, err
	}
	defer tx.Rollback()
	statement := `UPDATE stt_recording_jobs
		SET status = 'queued', failure_code = '', updated_at_ms = ?
		WHERE owner = ? AND id = ? AND status = 'failed' RETURNING ` + jobColumns
	if cancel {
		statement = `UPDATE stt_recording_jobs
			SET status = 'canceled', request = NULL, failure_code = '', lease_until_ms = 0, updated_at_ms = ?
			WHERE owner = ? AND id = ? AND status IN ('queued', 'running', 'failed') RETURNING ` + jobColumns
	}
	job, err := readJob(tx.QueryRowContext(ctx, statement, now.UnixMilli(), owner, id))
	if errors.Is(err, ErrNotFound) {
		_ = tx.Rollback()
		return r.Get(ctx, owner, id)
	}
	if err != nil {
		return Job{}, err
	}
	uploadID, err := recordinguploads.JobUploadID(ctx, tx, id)
	if err != nil {
		return Job{}, err
	}
	if uploadID != "" {
		if cancel {
			err = recordinguploads.FinishJobHold(ctx, tx, owner, uploadID, id, true, now)
		} else {
			err = recordinguploads.RearmJobHold(ctx, tx, owner, uploadID, id, now)
			if errors.Is(err, recordinguploads.ErrNotFound) {
				return Job{}, ErrUploadUnavailable
			}
		}
		if err != nil {
			return Job{}, err
		}
	}
	if err := tx.Commit(); err != nil {
		return Job{}, err
	}
	return r.withCheckpoint(ctx, job, nil)
}

func readJob(row interface{ Scan(...any) error }, extra ...any) (Job, error) {
	var job Job
	var created, updated int64
	columns := []any{&job.ID, &job.ModelID, &job.Result, &job.Status, &job.FailureCode, &job.Attempt, &created, &updated}
	err := row.Scan(append(columns, extra...)...)
	if errors.Is(err, sql.ErrNoRows) {
		return Job{}, ErrNotFound
	}
	job.CreatedAt, job.UpdatedAt = time.UnixMilli(created).UTC(), time.UnixMilli(updated).UTC()
	return job, err
}

func checkAttempt(result sql.Result, err error) error {
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err == nil && n != 1 {
		return ErrLeaseLost
	}
	return err
}
