package portability

import (
	"context"
	"database/sql"
	_ "embed"
	"encoding/json"
	"errors"
	"io"
	"os"
	"strings"
	"time"

	"github.com/google/uuid"
)

//go:embed import_jobs.sql
var importJobsSchema string

const (
	maxPendingImports = 8
	maxImportReceipts = 1024
)

var (
	ErrImportMissing = errors.New("this restore job is unavailable")
	ErrImportBusy    = errors.New("restore preparation capacity is full; try again later")
	ErrImportKey     = errors.New("provide a UUID restore request key")
	ErrImportState   = errors.New("this restore job cannot perform the requested action")
)

type RestoreJob struct {
	ID        string    `json:"id"`
	State     string    `json:"state"`
	Records   int       `json:"records"`
	Bytes     int64     `json:"bytes"`
	Failure   string    `json:"failure,omitempty"`
	Preview   *Preview  `json:"preview,omitempty"`
	ExpiresAt time.Time `json:"expires_at"`
}

const importSelection = "SELECT id,state,records,bytes,failure,preview,expires_at FROM workspace_import_jobs"

func (s *TransferJobs) StartImport(ctx context.Context, ownerKey, ownerSubject, key string, upload io.Reader) (RestoreJob, error) {
	if !validUUID(key) {
		return RestoreJob{}, ErrImportKey
	}
	if job, err := scanRestoreJob(s.db.QueryRowContext(ctx, importSelection+` WHERE owner_key=? AND command_key=? AND expires_at>?`, ownerKey, key, s.clock.Now().Unix())); !errors.Is(err, ErrImportMissing) {
		return job, err
	}
	select {
	case s.uploadSlots <- struct{}{}:
		defer func() { <-s.uploadSlots }()
	default:
		return RestoreJob{}, ErrImportBusy
	}
	var occupied bool
	if err := s.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM workspace_import_jobs
		WHERE owner_key=? AND state IN ('queued','validating','previewed','apply_queued','applying','committing'))`, ownerKey).Scan(&occupied); err != nil {
		return RestoreJob{}, err
	}
	if occupied {
		return RestoreJob{}, ErrImportState
	}

	id := uuid.NewString()
	staged := importFile(id)
	size, err := s.stageUpload(ctx, id, upload)
	if err != nil {
		return RestoreJob{}, err
	}
	keep := false
	defer func() {
		if !keep {
			s.removeFile(staged)
		}
	}()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return RestoreJob{}, err
	}
	defer tx.Rollback()
	if job, err := scanRestoreJob(tx.QueryRowContext(ctx, importSelection+` WHERE owner_key=? AND command_key=?`, ownerKey, key)); !errors.Is(err, ErrImportMissing) {
		if err == nil && !s.clock.Now().Before(job.ExpiresAt) {
			return RestoreJob{}, ErrImportMissing
		}
		return job, err
	}
	var pending, retained int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FILTER(WHERE state IN ('queued','validating','previewed','apply_queued','applying','committing')),
		COUNT(*) FROM workspace_import_jobs`).Scan(&pending, &retained); err != nil {
		return RestoreJob{}, err
	}
	if pending >= maxPendingImports || retained >= maxImportReceipts {
		return RestoreJob{}, ErrImportBusy
	}
	now := s.clock.Now()
	expiry := now.Add(jobLifetime).Truncate(time.Second)
	_, err = tx.ExecContext(ctx, `INSERT INTO workspace_import_jobs(id,owner_key,owner_subject,command_key,state,bytes,created_at,expires_at)
		VALUES(?,?,?,?, 'queued',?,?,?)`, id, ownerKey, ownerSubject, key, size, now.Unix(), expiry.Unix())
	if isConstraint(err) {
		return RestoreJob{}, ErrImportState
	}
	if err != nil {
		return RestoreJob{}, err
	}
	if err := tx.Commit(); err != nil {
		return RestoreJob{}, err
	}
	keep = true
	s.signal()
	return RestoreJob{ID: id, State: "queued", Bytes: size, ExpiresAt: expiry}, nil
}

func (s *TransferJobs) stageUpload(ctx context.Context, id string, upload io.Reader) (int64, error) {
	partial := importFile(id) + ".partial"
	defer s.removeFile(partial)
	f, err := s.files.OpenFile(partial, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return 0, err
	}
	defer f.Close()
	size, err := io.Copy(f, io.LimitReader(upload, MaxBytes+1))
	if canceled := ctx.Err(); canceled != nil {
		return 0, canceled
	}
	if errors.Is(err, ErrTooLarge) || size > MaxBytes {
		return 0, ErrTooLarge
	}
	if err != nil {
		return 0, InvalidSnapshot{"could not read this backup"}
	}
	if err := f.Sync(); err != nil {
		return 0, err
	}
	if err := f.Close(); err != nil {
		return 0, err
	}
	return size, s.files.Rename(partial, importFile(id))
}

func (s *TransferJobs) LatestImport(ctx context.Context, ownerKey string) (RestoreJob, error) {
	return scanRestoreJob(s.db.QueryRowContext(ctx, importSelection+` WHERE owner_key=? AND expires_at>? ORDER BY created_at DESC,rowid DESC LIMIT 1`, ownerKey, s.clock.Now().Unix()))
}

func (s *TransferJobs) GetImport(ctx context.Context, ownerKey, id string) (RestoreJob, error) {
	if !validUUID(id) {
		return RestoreJob{}, ErrImportMissing
	}
	return scanRestoreJob(s.db.QueryRowContext(ctx, importSelection+` WHERE owner_key=? AND id=? AND expires_at>?`, ownerKey, id, s.clock.Now().Unix()))
}

func (s *TransferJobs) ApplyImport(ctx context.Context, ownerKey, id, digest string) (RestoreJob, error) {
	job, err := s.GetImport(ctx, ownerKey, id)
	if err != nil {
		return job, err
	}
	if job.Preview == nil || digest == "" || digest != job.Preview.Digest {
		return job, ErrPreview
	}
	switch job.State {
	case "apply_queued", "applying", "restored":
		return job, nil
	case "previewed":
		if !job.Preview.CanRestore {
			return job, ErrDestination
		}
	default:
		return job, ErrImportState
	}
	job, err = scanRestoreJob(s.db.QueryRowContext(ctx, `UPDATE workspace_import_jobs SET state='apply_queued'
		WHERE owner_key=? AND id=? AND state='previewed' AND expires_at>?
		RETURNING id,state,records,bytes,failure,preview,expires_at`, ownerKey, id, s.clock.Now().Unix()))
	if errors.Is(err, ErrImportMissing) {
		current, readErr := s.GetImport(ctx, ownerKey, id)
		if readErr != nil {
			return current, readErr
		}
		if current.State == "apply_queued" || current.State == "applying" || current.State == "restored" {
			return current, nil
		}
		return current, ErrImportState
	}
	if err == nil {
		s.signal()
	}
	return job, err
}

func (s *TransferJobs) CancelImport(ctx context.Context, ownerKey, id string) (RestoreJob, error) {
	if !validUUID(id) {
		return RestoreJob{}, ErrImportMissing
	}
	job, err := scanRestoreJob(s.db.QueryRowContext(ctx, `UPDATE workspace_import_jobs
		SET state='canceled',owner_subject='',preview='',failure=''
		WHERE owner_key=? AND id=? AND expires_at>? AND state IN ('queued','validating','previewed','apply_queued','applying')
		RETURNING id,state,records,bytes,failure,preview,expires_at`, ownerKey, id, s.clock.Now().Unix()))
	if errors.Is(err, ErrImportMissing) {
		job, err = s.GetImport(ctx, ownerKey, id)
		if err != nil || job.State == "canceled" {
			return job, err
		}
		return job, ErrImportState
	}
	if err != nil {
		return job, err
	}
	s.activeMu.Lock()
	if s.activeID == id {
		s.activeCancel()
	}
	s.activeMu.Unlock()
	s.removeFile(importFile(id))
	return job, nil
}

func scanRestoreJob(row interface{ Scan(...any) error }) (RestoreJob, error) {
	var job RestoreJob
	var stored string
	var expiry int64
	err := row.Scan(&job.ID, &job.State, &job.Records, &job.Bytes, &job.Failure, &stored, &expiry)
	if errors.Is(err, sql.ErrNoRows) {
		return job, ErrImportMissing
	}
	if err != nil {
		return job, err
	}
	if job.State == "committing" {
		job.State = "applying"
	}
	if stored != "" {
		job.Preview = new(Preview)
		if err := json.Unmarshal([]byte(stored), job.Preview); err != nil {
			return RestoreJob{}, err
		}
	}
	job.ExpiresAt = time.Unix(expiry, 0).UTC()
	return job, nil
}

func importFile(id string) string { return id + ".upload" }

func (s *TransferJobs) reconcileImportFile(ctx context.Context, name string) error {
	if id, partial := strings.CutSuffix(name, ".upload.partial"); partial && validUUID(id) {
		s.removeFile(name)
		return nil
	}
	id, upload := strings.CutSuffix(name, ".upload")
	if !upload || !validUUID(id) {
		return nil
	}
	var exists bool
	if err := s.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM workspace_import_jobs
		WHERE id=? AND state IN ('queued','validating','previewed','apply_queued','applying','committing'))`, id).Scan(&exists); err != nil {
		return err
	}
	if !exists {
		s.removeFile(name)
	}
	return nil
}

func (s *TransferJobs) pruneImports(ctx context.Context) error {
	rows, err := s.db.QueryContext(ctx, `DELETE FROM workspace_import_jobs WHERE expires_at<=? RETURNING id`, s.clock.Now().Unix())
	if err != nil {
		return err
	}
	defer rows.Close()
	var expired []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return err
		}
		if validUUID(id) {
			expired = append(expired, id)
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if err := rows.Close(); err != nil {
		return err
	}
	for _, id := range expired {
		s.removeFile(importFile(id))
	}
	return nil
}
