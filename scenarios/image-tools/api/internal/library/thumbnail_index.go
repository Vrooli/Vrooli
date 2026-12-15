package library

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
)

const (
	PhotoThumbnailOperation = "photo_thumbnail_index"
	photoThumbnailSpec      = "v1"
	photoThumbnailLease     = 5 * time.Minute
)

var ErrStaleThumbnailIndexLease = errors.New("thumbnail index lease is stale")

type ThumbnailIndexRun struct {
	ID                string     `json:"id"`
	LibraryID         string     `json:"library_id"`
	SpecVersion       string     `json:"spec_version"`
	Status            string     `json:"status"`
	Total             int        `json:"total_count"`
	Pending           int        `json:"pending_count"`
	Processing        int        `json:"processing_count"`
	Ready             int        `json:"ready_count"`
	Failed            int        `json:"failed_count"`
	Cancelled         int        `json:"cancelled_count"`
	SubmissionAttempt int        `json:"submission_attempt"`
	JobID             string     `json:"job_id,omitempty"`
	CreatedAt         time.Time  `json:"created_at"`
	UpdatedAt         time.Time  `json:"updated_at"`
	CompletedAt       *time.Time `json:"completed_at,omitempty"`
}

type ThumbnailIndexItem struct {
	AssetID       string    `json:"asset_id"`
	State         string    `json:"state"`
	FailureCode   string    `json:"failure_code,omitempty"`
	Attempts      int       `json:"attempts"`
	ArtifactBytes int64     `json:"artifact_bytes,omitempty"`
	UpdatedAt     time.Time `json:"updated_at"`
}

// ThumbnailIndexClaim is private to the worker. Original blob references and
// digest expectations never leave the library package's execution boundary.
type ThumbnailIndexClaim struct {
	RunID          string
	LibraryID      string
	AssetID        string
	ExpectedSHA256 string
	BlobRef        string
	SpecVersion    string
	LeaseToken     string
}

type ThumbnailIndexRepository interface {
	CreateThumbnailIndexRun(context.Context, string, string, string) (ThumbnailIndexRun, error)
	GetThumbnailIndexRun(context.Context, string, string, string) (ThumbnailIndexRun, error)
	ListThumbnailIndexRuns(context.Context, string, string, int, string) ([]ThumbnailIndexRun, string, error)
	ListThumbnailIndexItems(context.Context, string, string, string, int, string, string) ([]ThumbnailIndexItem, string, error)
	GetThumbnailIndexRunInternal(context.Context, string) (ThumbnailIndexRun, error)
	SetThumbnailIndexJob(context.Context, string, int, string) error
	RetryThumbnailIndexFailures(context.Context, string, string, string) (ThumbnailIndexRun, error)
	PauseThumbnailIndexRun(context.Context, string, string, string) (ThumbnailIndexRun, error)
	ResumeThumbnailIndexRun(context.Context, string, string, string) (ThumbnailIndexRun, error)
	CancelThumbnailIndexRun(context.Context, string, string, string) (ThumbnailIndexRun, error)
	ThumbnailIndexJobID(context.Context, string) (string, int, error)
	ClaimThumbnailIndexItem(context.Context, string) (*ThumbnailIndexClaim, bool, error)
	FinishThumbnailIndexItem(context.Context, ThumbnailIndexClaim, bool, int64, string) error
	ReleaseThumbnailIndexClaim(context.Context, ThumbnailIndexClaim) error
	FailThumbnailIndexRun(context.Context, string, string) error
}

type ThumbnailIndexJobSubmitter interface {
	SubmitThumbnailIndexJob(context.Context, string, int) (string, error)
}

type thumbnailRunCursor struct {
	Version   int    `json:"version"`
	LibraryID string `json:"library_id"`
	CreatedAt string `json:"created_at"`
	ID        string `json:"id"`
}

func encodeThumbnailRunCursor(run ThumbnailIndexRun) string {
	b, _ := json.Marshal(thumbnailRunCursor{Version: 1, LibraryID: run.LibraryID, CreatedAt: run.CreatedAt.Format(timestampFormat), ID: run.ID})
	return base64.RawURLEncoding.EncodeToString(b)
}

func decodeThumbnailRunCursor(raw, libraryID string) (thumbnailRunCursor, error) {
	if raw == "" {
		return thumbnailRunCursor{}, nil
	}
	b, err := base64.RawURLEncoding.DecodeString(raw)
	var cursor thumbnailRunCursor
	if err != nil || len(b) > 2048 || json.Unmarshal(b, &cursor) != nil || cursor.Version != 1 || cursor.LibraryID != libraryID || cursor.ID == "" {
		return thumbnailRunCursor{}, ErrInvalidCursor
	}
	if _, err := time.Parse(timestampFormat, cursor.CreatedAt); err != nil {
		return thumbnailRunCursor{}, ErrInvalidCursor
	}
	return cursor, nil
}

type thumbnailItemCursor struct {
	Version   int    `json:"version"`
	LibraryID string `json:"library_id"`
	RunID     string `json:"run_id"`
	State     string `json:"state,omitempty"`
	AssetID   string `json:"asset_id"`
}

func decodeThumbnailItemCursor(raw, libraryID, runID, state string) (string, error) {
	if raw == "" {
		return "", nil
	}
	b, err := base64.RawURLEncoding.DecodeString(raw)
	var cursor thumbnailItemCursor
	if err != nil || len(b) > 2048 || json.Unmarshal(b, &cursor) != nil || cursor.Version != 1 || cursor.LibraryID != libraryID || cursor.RunID != runID || cursor.State != state || cursor.AssetID == "" {
		return "", ErrInvalidCursor
	}
	return cursor.AssetID, nil
}

func encodeThumbnailItemCursor(libraryID, runID, state, assetID string) string {
	b, _ := json.Marshal(thumbnailItemCursor{Version: 1, LibraryID: libraryID, RunID: runID, State: state, AssetID: assetID})
	return base64.RawURLEncoding.EncodeToString(b)
}

const thumbnailRunSelect = `SELECT r.id,r.library_id,r.spec_version,r.status,r.total_count,r.submission_attempt,r.job_id,r.created_at,r.updated_at,r.completed_at,
(SELECT count(*) FROM photo_thumbnail_index_item i WHERE i.run_id=r.id AND i.state='pending'),
(SELECT count(*) FROM photo_thumbnail_index_item i WHERE i.run_id=r.id AND i.state='processing'),
(SELECT count(*) FROM photo_thumbnail_index_item i WHERE i.run_id=r.id AND i.state='ready'),
(SELECT count(*) FROM photo_thumbnail_index_item i WHERE i.run_id=r.id AND i.state='failed'),
(SELECT count(*) FROM photo_thumbnail_index_item i WHERE i.run_id=r.id AND i.state='cancelled')
FROM photo_thumbnail_index_run r JOIN photo_library l ON l.id=r.library_id WHERE l.owner_key=? AND r.library_id=?`

const thumbnailRunSelectInternal = `SELECT r.id,r.library_id,r.spec_version,r.status,r.total_count,r.submission_attempt,r.job_id,r.created_at,r.updated_at,r.completed_at,
(SELECT count(*) FROM photo_thumbnail_index_item i WHERE i.run_id=r.id AND i.state='pending'),
(SELECT count(*) FROM photo_thumbnail_index_item i WHERE i.run_id=r.id AND i.state='processing'),
(SELECT count(*) FROM photo_thumbnail_index_item i WHERE i.run_id=r.id AND i.state='ready'),
(SELECT count(*) FROM photo_thumbnail_index_item i WHERE i.run_id=r.id AND i.state='failed'),
(SELECT count(*) FROM photo_thumbnail_index_item i WHERE i.run_id=r.id AND i.state='cancelled')
FROM photo_thumbnail_index_run r WHERE r.id=?`

func scanThumbnailRun(row interface{ Scan(...any) error }) (ThumbnailIndexRun, error) {
	var run ThumbnailIndexRun
	var created, updated string
	var completed sql.NullString
	if err := row.Scan(&run.ID, &run.LibraryID, &run.SpecVersion, &run.Status, &run.Total, &run.SubmissionAttempt, &run.JobID, &created, &updated, &completed,
		&run.Pending, &run.Processing, &run.Ready, &run.Failed, &run.Cancelled); err != nil {
		return run, err
	}
	run.CreatedAt, _ = time.Parse(timestampFormat, created)
	run.UpdatedAt, _ = time.Parse(timestampFormat, updated)
	if completed.Valid {
		at, err := time.Parse(timestampFormat, completed.String)
		if err == nil {
			run.CompletedAt = &at
		}
	}
	return run, nil
}

func (r *SQLRepository) CreateThumbnailIndexRun(ctx context.Context, owner, libraryID, sourceAssetID string) (ThumbnailIndexRun, error) {
	if strings.TrimSpace(owner) == "" || strings.TrimSpace(libraryID) == "" {
		return ThumbnailIndexRun{}, ErrInvalid
	}
	txDriver, ok := r.db.(sqlTransactor)
	if !ok {
		return ThumbnailIndexRun{}, fmt.Errorf("thumbnail index requires transactional database")
	}
	tx, err := txDriver.BeginTx(ctx, nil)
	if err != nil {
		return ThumbnailIndexRun{}, err
	}
	defer tx.Rollback()
	var owned int
	if err = tx.QueryRowContext(ctx, `SELECT 1 FROM photo_library WHERE id=? AND owner_key=?`, libraryID, owner).Scan(&owned); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ThumbnailIndexRun{}, ErrNotFound
		}
		return ThumbnailIndexRun{}, err
	}
	if sourceAssetID != "" {
		if err = tx.QueryRowContext(ctx, `SELECT 1 FROM photo_asset WHERE library_id=? AND id=?`, libraryID, sourceAssetID).Scan(&owned); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return ThumbnailIndexRun{}, ErrNotFound
			}
			return ThumbnailIndexRun{}, err
		}
		// A cold-card request that repeatedly sees a failed item must surface
		// that durable failure instead of starting an automatic retry loop.
		latest, queryErr := scanThumbnailRun(tx.QueryRowContext(ctx, thumbnailRunSelect+` ORDER BY r.created_at DESC,r.id DESC LIMIT 1`, owner, libraryID))
		if queryErr == nil && (latest.Status == "completed_with_failures" || latest.Status == "failed") {
			var failed int
			if err = tx.QueryRowContext(ctx, `SELECT count(*) FROM photo_thumbnail_index_item WHERE run_id=? AND asset_id=? AND state='failed'`, latest.ID, sourceAssetID).Scan(&failed); err != nil {
				return ThumbnailIndexRun{}, err
			}
			if failed > 0 {
				if err = tx.Commit(); err != nil {
					return ThumbnailIndexRun{}, err
				}
				return latest, nil
			}
		} else if queryErr != nil && !errors.Is(queryErr, sql.ErrNoRows) {
			return ThumbnailIndexRun{}, queryErr
		}
	}
	var activeID string
	err = tx.QueryRowContext(ctx, `SELECT id FROM photo_thumbnail_index_run WHERE library_id=? AND spec_version=? AND status IN ('pending','running','paused','canceling')`, libraryID, photoThumbnailSpec).Scan(&activeID)
	if err == nil {
		if err = tx.Commit(); err != nil {
			return ThumbnailIndexRun{}, err
		}
		return r.GetThumbnailIndexRun(ctx, owner, libraryID, activeID)
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return ThumbnailIndexRun{}, err
	}
	now := time.Now().UTC()
	stamp := now.Format(timestampFormat)
	runID := uuid.NewString()
	_, err = tx.ExecContext(ctx, `INSERT INTO photo_thumbnail_index_run(id,library_id,spec_version,status,total_count,submission_attempt,created_at,updated_at)
VALUES(?,?,?,'pending',0,1,?,?)`, runID, libraryID, photoThumbnailSpec, stamp, stamp)
	if err != nil {
		_ = tx.Rollback()
		// Concurrent cold misses coalesce on the library's partial unique index.
		if strings.Contains(strings.ToLower(err.Error()), "unique") {
			return r.GetActiveThumbnailIndexRun(ctx, owner, libraryID)
		}
		return ThumbnailIndexRun{}, err
	}
	insert, err := tx.ExecContext(ctx, `INSERT INTO photo_thumbnail_index_item(run_id,library_id,asset_id,expected_sha256,spec_version,state,created_at,updated_at)
SELECT ?,a.library_id,a.id,a.sha256,?,'pending',?,? FROM photo_asset a JOIN photo_library l ON l.id=a.library_id
WHERE a.library_id=? AND a.lifecycle_state='active' AND l.owner_key=?`, runID, photoThumbnailSpec, stamp, stamp, libraryID, owner)
	if err != nil {
		return ThumbnailIndexRun{}, err
	}
	count, _ := insert.RowsAffected()
	status := "pending"
	var completed any
	if count == 0 {
		status, completed = "completed", stamp
	}
	if _, err = tx.ExecContext(ctx, `UPDATE photo_thumbnail_index_run SET total_count=?,status=?,updated_at=?,completed_at=? WHERE id=?`, count, status, stamp, completed, runID); err != nil {
		return ThumbnailIndexRun{}, err
	}
	if err = recordLibraryAudit(ctx, tx, libraryID, "thumbnail_index_started", runID, "", int(count), photoThumbnailSpec); err != nil {
		return ThumbnailIndexRun{}, err
	}
	if count == 0 {
		if err = recordLibraryAudit(ctx, tx, libraryID, "thumbnail_index_terminal", runID, "", 0, "completed"); err != nil {
			return ThumbnailIndexRun{}, err
		}
	}
	if err = tx.Commit(); err != nil {
		return ThumbnailIndexRun{}, err
	}
	return r.GetThumbnailIndexRun(ctx, owner, libraryID, runID)
}

func (r *SQLRepository) GetActiveThumbnailIndexRun(ctx context.Context, owner, libraryID string) (ThumbnailIndexRun, error) {
	return scanThumbnailRun(r.db.QueryRowContext(ctx, thumbnailRunSelect+` AND r.status IN ('pending','running','paused','canceling') ORDER BY r.created_at DESC,r.id DESC LIMIT 1`, owner, libraryID))
}

func (r *SQLRepository) GetThumbnailIndexRun(ctx context.Context, owner, libraryID, runID string) (ThumbnailIndexRun, error) {
	run, err := scanThumbnailRun(r.db.QueryRowContext(ctx, thumbnailRunSelect+` AND r.id=?`, owner, libraryID, runID))
	if errors.Is(err, sql.ErrNoRows) {
		return run, ErrNotFound
	}
	return run, err
}

func (r *SQLRepository) GetThumbnailIndexRunInternal(ctx context.Context, runID string) (ThumbnailIndexRun, error) {
	run, err := scanThumbnailRun(r.db.QueryRowContext(ctx, thumbnailRunSelectInternal, runID))
	if errors.Is(err, sql.ErrNoRows) {
		return run, ErrNotFound
	}
	return run, err
}

func (r *SQLRepository) ListThumbnailIndexRuns(ctx context.Context, owner, libraryID string, limit int, cursor string) ([]ThumbnailIndexRun, string, error) {
	if limit < 1 || limit > 200 {
		return nil, "", ErrInvalid
	}
	after, err := decodeThumbnailRunCursor(cursor, libraryID)
	if err != nil {
		return nil, "", err
	}
	query := thumbnailRunSelect + ` ORDER BY r.created_at DESC,r.id DESC LIMIT ?`
	args := []any{owner, libraryID, limit + 1}
	if after.ID != "" {
		query = thumbnailRunSelect + ` AND (r.created_at<? OR (r.created_at=? AND r.id<?)) ORDER BY r.created_at DESC,r.id DESC LIMIT ?`
		args = []any{owner, libraryID, after.CreatedAt, after.CreatedAt, after.ID, limit + 1}
	}
	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, "", err
	}
	defer rows.Close()
	runs := make([]ThumbnailIndexRun, 0, limit+1)
	for rows.Next() {
		run, scanErr := scanThumbnailRun(rows)
		if scanErr != nil {
			return nil, "", scanErr
		}
		runs = append(runs, run)
	}
	if err = rows.Err(); err != nil {
		return nil, "", err
	}
	next := ""
	if len(runs) > limit {
		runs = runs[:limit]
		next = encodeThumbnailRunCursor(runs[len(runs)-1])
	}
	return runs, next, nil
}

func (r *SQLRepository) ListThumbnailIndexItems(ctx context.Context, owner, libraryID, runID string, limit int, cursor, state string) ([]ThumbnailIndexItem, string, error) {
	if limit < 1 || limit > 200 || (state != "" && state != "pending" && state != "processing" && state != "ready" && state != "failed" && state != "cancelled") {
		return nil, "", ErrInvalid
	}
	after, err := decodeThumbnailItemCursor(cursor, libraryID, runID, state)
	if err != nil {
		return nil, "", err
	}
	if _, err = r.GetThumbnailIndexRun(ctx, owner, libraryID, runID); err != nil {
		return nil, "", err
	}
	query := `SELECT i.asset_id,i.state,i.failure_code,i.attempts,i.artifact_bytes,i.updated_at FROM photo_thumbnail_index_item i WHERE i.library_id=? AND i.run_id=?`
	args := []any{libraryID, runID}
	if state != "" {
		query += ` AND i.state=?`
		args = append(args, state)
	}
	if after != "" {
		query += ` AND i.asset_id>?`
		args = append(args, after)
	}
	query += ` ORDER BY i.asset_id LIMIT ?`
	args = append(args, limit+1)
	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, "", err
	}
	defer rows.Close()
	items := make([]ThumbnailIndexItem, 0, limit+1)
	for rows.Next() {
		var item ThumbnailIndexItem
		var updated string
		if err = rows.Scan(&item.AssetID, &item.State, &item.FailureCode, &item.Attempts, &item.ArtifactBytes, &updated); err != nil {
			return nil, "", err
		}
		item.UpdatedAt, _ = time.Parse(timestampFormat, updated)
		items = append(items, item)
	}
	if err = rows.Err(); err != nil {
		return nil, "", err
	}
	next := ""
	if len(items) > limit {
		items = items[:limit]
		next = encodeThumbnailItemCursor(libraryID, runID, state, items[len(items)-1].AssetID)
	}
	return items, next, nil
}

func (r *SQLRepository) SetThumbnailIndexJob(ctx context.Context, runID string, attempt int, jobID string) error {
	res, err := r.db.ExecContext(ctx, `UPDATE photo_thumbnail_index_run SET job_id=?,updated_at=? WHERE id=? AND submission_attempt=? AND (job_id='' OR job_id=?)`, jobID, time.Now().UTC().Format(timestampFormat), runID, attempt, jobID)
	if err != nil {
		return err
	}
	changed, _ := res.RowsAffected()
	if changed == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *SQLRepository) ThumbnailIndexJobID(ctx context.Context, runID string) (string, int, error) {
	var jobID string
	var attempt int
	err := r.db.QueryRowContext(ctx, `SELECT job_id,submission_attempt FROM photo_thumbnail_index_run WHERE id=?`, runID).Scan(&jobID, &attempt)
	if errors.Is(err, sql.ErrNoRows) {
		return "", 0, ErrNotFound
	}
	return jobID, attempt, err
}

func (r *SQLRepository) RetryThumbnailIndexFailures(ctx context.Context, owner, libraryID, runID string) (ThumbnailIndexRun, error) {
	txDriver, ok := r.db.(sqlTransactor)
	if !ok {
		return ThumbnailIndexRun{}, fmt.Errorf("thumbnail index requires transactional database")
	}
	tx, err := txDriver.BeginTx(ctx, nil)
	if err != nil {
		return ThumbnailIndexRun{}, err
	}
	defer tx.Rollback()
	var owned int
	if err = tx.QueryRowContext(ctx, `SELECT 1 FROM photo_thumbnail_index_run r JOIN photo_library l ON l.id=r.library_id WHERE r.id=? AND r.library_id=? AND l.owner_key=?`, runID, libraryID, owner).Scan(&owned); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ThumbnailIndexRun{}, ErrNotFound
		}
		return ThumbnailIndexRun{}, err
	}
	var failed int
	if err = tx.QueryRowContext(ctx, `SELECT count(*) FROM photo_thumbnail_index_item WHERE run_id=? AND state='failed'`, runID).Scan(&failed); err != nil {
		return ThumbnailIndexRun{}, err
	}
	if failed == 0 {
		return ThumbnailIndexRun{}, ErrInvalid
	}
	now := time.Now().UTC().Format(timestampFormat)
	if _, err = tx.ExecContext(ctx, `UPDATE photo_thumbnail_index_item SET state='pending',failure_code='',lease_token='',lease_expires_at='',updated_at=? WHERE run_id=? AND state='failed'`, now, runID); err != nil {
		return ThumbnailIndexRun{}, err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE photo_thumbnail_index_run SET status='pending',submission_attempt=submission_attempt+1,job_id='',completed_at=NULL,updated_at=? WHERE id=? AND status IN ('completed_with_failures','failed')`, now, runID); err != nil {
		return ThumbnailIndexRun{}, err
	}
	if err = recordLibraryAudit(ctx, tx, libraryID, "thumbnail_index_retry", runID, "", failed, photoThumbnailSpec); err != nil {
		return ThumbnailIndexRun{}, err
	}
	if err = tx.Commit(); err != nil {
		return ThumbnailIndexRun{}, err
	}
	return r.GetThumbnailIndexRun(ctx, owner, libraryID, runID)
}

func (r *SQLRepository) PauseThumbnailIndexRun(ctx context.Context, owner, libraryID, runID string) (ThumbnailIndexRun, error) {
	txDriver, ok := r.db.(sqlTransactor)
	if !ok {
		return ThumbnailIndexRun{}, fmt.Errorf("thumbnail index requires transactional database")
	}
	tx, err := txDriver.BeginTx(ctx, nil)
	if err != nil {
		return ThumbnailIndexRun{}, err
	}
	defer tx.Rollback()
	var status string
	if err = tx.QueryRowContext(ctx, `SELECT r.status FROM photo_thumbnail_index_run r JOIN photo_library l ON l.id=r.library_id WHERE r.id=? AND r.library_id=? AND l.owner_key=?`, runID, libraryID, owner).Scan(&status); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ThumbnailIndexRun{}, ErrNotFound
		}
		return ThumbnailIndexRun{}, err
	}
	if status == "paused" {
		if err = tx.Commit(); err != nil {
			return ThumbnailIndexRun{}, err
		}
		return r.GetThumbnailIndexRun(ctx, owner, libraryID, runID)
	}
	if status != "pending" && status != "running" {
		return ThumbnailIndexRun{}, ErrInvalid
	}
	now := time.Now().UTC().Format(timestampFormat)
	if _, err = tx.ExecContext(ctx, `UPDATE photo_thumbnail_index_run SET status='paused',updated_at=? WHERE id=? AND status IN ('pending','running')`, now, runID); err != nil {
		return ThumbnailIndexRun{}, err
	}
	if err = recordLibraryAudit(ctx, tx, libraryID, "thumbnail_index_pause", runID, "", 0, "requested"); err != nil {
		return ThumbnailIndexRun{}, err
	}
	if err = tx.Commit(); err != nil {
		return ThumbnailIndexRun{}, err
	}
	return r.GetThumbnailIndexRun(ctx, owner, libraryID, runID)
}

func (r *SQLRepository) ResumeThumbnailIndexRun(ctx context.Context, owner, libraryID, runID string) (ThumbnailIndexRun, error) {
	txDriver, ok := r.db.(sqlTransactor)
	if !ok {
		return ThumbnailIndexRun{}, fmt.Errorf("thumbnail index requires transactional database")
	}
	tx, err := txDriver.BeginTx(ctx, nil)
	if err != nil {
		return ThumbnailIndexRun{}, err
	}
	defer tx.Rollback()
	var status string
	if err = tx.QueryRowContext(ctx, `SELECT r.status FROM photo_thumbnail_index_run r JOIN photo_library l ON l.id=r.library_id WHERE r.id=? AND r.library_id=? AND l.owner_key=?`, runID, libraryID, owner).Scan(&status); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ThumbnailIndexRun{}, ErrNotFound
		}
		return ThumbnailIndexRun{}, err
	}
	if status != "paused" {
		return ThumbnailIndexRun{}, ErrInvalid
	}
	now := time.Now().UTC()
	stamp := now.Format(timestampFormat)
	// A force-stopped process may have left an expired checkpoint. Requeue only
	// those items; live leases remain fenced until their worker releases them.
	if _, err = tx.ExecContext(ctx, `UPDATE photo_thumbnail_index_item SET state='pending',lease_token='',lease_expires_at='',updated_at=? WHERE run_id=? AND state='processing' AND lease_expires_at<=?`, stamp, runID, stamp); err != nil {
		return ThumbnailIndexRun{}, err
	}
	var pending, processing, failed int
	if err = tx.QueryRowContext(ctx, `SELECT COALESCE(sum(state='pending'),0),COALESCE(sum(state='processing'),0),COALESCE(sum(state='failed'),0) FROM photo_thumbnail_index_item WHERE run_id=?`, runID).Scan(&pending, &processing, &failed); err != nil {
		return ThumbnailIndexRun{}, err
	}
	if pending+processing == 0 {
		terminal := "completed"
		if failed > 0 {
			terminal = "completed_with_failures"
		}
		if _, err = tx.ExecContext(ctx, `UPDATE photo_thumbnail_index_run SET status=?,completed_at=?,updated_at=? WHERE id=? AND status='paused'`, terminal, stamp, stamp, runID); err != nil {
			return ThumbnailIndexRun{}, err
		}
	} else if _, err = tx.ExecContext(ctx, `UPDATE photo_thumbnail_index_run SET status='pending',submission_attempt=submission_attempt+1,job_id='',completed_at=NULL,updated_at=? WHERE id=? AND status='paused'`, stamp, runID); err != nil {
		return ThumbnailIndexRun{}, err
	}
	if err = recordLibraryAudit(ctx, tx, libraryID, "thumbnail_index_resume", runID, "", pending+processing, "requested"); err != nil {
		return ThumbnailIndexRun{}, err
	}
	if err = tx.Commit(); err != nil {
		return ThumbnailIndexRun{}, err
	}
	run, err := r.GetThumbnailIndexRun(ctx, owner, libraryID, runID)
	if err != nil || run.Status != "pending" {
		return run, err
	}
	return run, nil
}

func (r *SQLRepository) CancelThumbnailIndexRun(ctx context.Context, owner, libraryID, runID string) (ThumbnailIndexRun, error) {
	txDriver, ok := r.db.(sqlTransactor)
	if !ok {
		return ThumbnailIndexRun{}, fmt.Errorf("thumbnail index requires transactional database")
	}
	tx, err := txDriver.BeginTx(ctx, nil)
	if err != nil {
		return ThumbnailIndexRun{}, err
	}
	defer tx.Rollback()
	var owned int
	if err = tx.QueryRowContext(ctx, `SELECT 1 FROM photo_thumbnail_index_run r JOIN photo_library l ON l.id=r.library_id WHERE r.id=? AND r.library_id=? AND l.owner_key=?`, runID, libraryID, owner).Scan(&owned); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ThumbnailIndexRun{}, ErrNotFound
		}
		return ThumbnailIndexRun{}, err
	}
	now := time.Now().UTC().Format(timestampFormat)
	if _, err = tx.ExecContext(ctx, `UPDATE photo_thumbnail_index_run SET status='canceling',updated_at=? WHERE id=? AND status IN ('pending','running','paused')`, now, runID); err != nil {
		return ThumbnailIndexRun{}, err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE photo_thumbnail_index_item SET state='cancelled',lease_token='',lease_expires_at='',updated_at=? WHERE run_id=? AND state='pending'`, now, runID); err != nil {
		return ThumbnailIndexRun{}, err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE photo_thumbnail_index_item SET state='cancelled',lease_token='',lease_expires_at='',updated_at=? WHERE run_id=? AND state='processing' AND lease_expires_at<=?`, now, runID, now); err != nil {
		return ThumbnailIndexRun{}, err
	}
	var active int
	if err = tx.QueryRowContext(ctx, `SELECT count(*) FROM photo_thumbnail_index_item WHERE run_id=? AND state='processing'`, runID).Scan(&active); err != nil {
		return ThumbnailIndexRun{}, err
	}
	if active == 0 {
		if _, err = tx.ExecContext(ctx, `UPDATE photo_thumbnail_index_run SET status='cancelled',completed_at=?,updated_at=? WHERE id=? AND status='canceling'`, now, now, runID); err != nil {
			return ThumbnailIndexRun{}, err
		}
	}
	if err = recordLibraryAudit(ctx, tx, libraryID, "thumbnail_index_cancel", runID, "", 0, "requested"); err != nil {
		return ThumbnailIndexRun{}, err
	}
	if err = tx.Commit(); err != nil {
		return ThumbnailIndexRun{}, err
	}
	return r.GetThumbnailIndexRun(ctx, owner, libraryID, runID)
}

// ClaimThumbnailIndexItem returns one stable-ID work item. Expired leases are
// reclaimed after process failure; the opaque token fences late completions.
func (r *SQLRepository) ClaimThumbnailIndexItem(ctx context.Context, runID string) (*ThumbnailIndexClaim, bool, error) {
	txDriver, ok := r.db.(sqlTransactor)
	if !ok {
		return nil, false, fmt.Errorf("thumbnail index requires transactional database")
	}
	tx, err := txDriver.BeginTx(ctx, nil)
	if err != nil {
		return nil, false, err
	}
	defer tx.Rollback()
	var libraryID, status string
	if err = tx.QueryRowContext(ctx, `SELECT library_id,status FROM photo_thumbnail_index_run WHERE id=?`, runID).Scan(&libraryID, &status); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, false, ErrNotFound
		}
		return nil, false, err
	}
	if status == "canceling" {
		now := time.Now().UTC().Format(timestampFormat)
		if _, err = tx.ExecContext(ctx, `UPDATE photo_thumbnail_index_item SET state='cancelled',lease_token='',lease_expires_at='',updated_at=? WHERE run_id=? AND state='processing' AND lease_expires_at<=?`, now, runID, now); err != nil {
			return nil, false, err
		}
		var active int
		if err = tx.QueryRowContext(ctx, `SELECT count(*) FROM photo_thumbnail_index_item WHERE run_id=? AND state='processing'`, runID).Scan(&active); err != nil {
			return nil, false, err
		}
		if active == 0 {
			now := time.Now().UTC().Format(timestampFormat)
			_, err = tx.ExecContext(ctx, `UPDATE photo_thumbnail_index_run SET status='cancelled',completed_at=?,updated_at=? WHERE id=? AND status='canceling'`, now, now, runID)
		}
		if err != nil {
			return nil, false, err
		}
		if err = tx.Commit(); err != nil {
			return nil, false, err
		}
		return nil, true, nil
	}
	if status == "paused" {
		var pending, processing, failed int
		if err = tx.QueryRowContext(ctx, `SELECT COALESCE(sum(state='pending'),0),COALESCE(sum(state='processing'),0),COALESCE(sum(state='failed'),0) FROM photo_thumbnail_index_item WHERE run_id=?`, runID).Scan(&pending, &processing, &failed); err != nil {
			return nil, false, err
		}
		if pending == 0 && processing == 0 {
			terminal := "completed"
			if failed > 0 {
				terminal = "completed_with_failures"
			}
			now := time.Now().UTC().Format(timestampFormat)
			if _, err = tx.ExecContext(ctx, `UPDATE photo_thumbnail_index_run SET status=?,completed_at=?,updated_at=? WHERE id=? AND status='paused'`, terminal, now, now, runID); err != nil {
				return nil, false, err
			}
		}
		if err = tx.Commit(); err != nil {
			return nil, false, err
		}
		return nil, true, nil
	}
	if status != "pending" && status != "running" {
		return nil, true, nil
	}
	now := time.Now().UTC()
	stamp := now.Format(timestampFormat)
	if status == "pending" {
		if _, err = tx.ExecContext(ctx, `UPDATE photo_thumbnail_index_run SET status='running',updated_at=? WHERE id=? AND status='pending'`, stamp, runID); err != nil {
			return nil, false, err
		}
	}
	var assetID, expected, spec string
	err = tx.QueryRowContext(ctx, `SELECT asset_id,expected_sha256,spec_version FROM photo_thumbnail_index_item
WHERE run_id=? AND (state='pending' OR (state='processing' AND lease_expires_at<=?)) ORDER BY asset_id LIMIT 1`, runID, stamp).Scan(&assetID, &expected, &spec)
	if errors.Is(err, sql.ErrNoRows) {
		var pending, processing, failed int
		if err = tx.QueryRowContext(ctx, `SELECT COALESCE(sum(state='pending'),0),COALESCE(sum(state='processing'),0),COALESCE(sum(state='failed'),0) FROM photo_thumbnail_index_item WHERE run_id=?`, runID).Scan(&pending, &processing, &failed); err != nil {
			return nil, false, err
		}
		if pending == 0 && processing == 0 {
			terminal := "completed"
			if failed > 0 {
				terminal = "completed_with_failures"
			}
			if _, err = tx.ExecContext(ctx, `UPDATE photo_thumbnail_index_run SET status=?,completed_at=?,updated_at=? WHERE id=? AND status IN ('pending','running')`, terminal, stamp, stamp, runID); err != nil {
				return nil, false, err
			}
			if err = recordLibraryAudit(ctx, tx, libraryID, "thumbnail_index_terminal", runID, "", failed, terminal); err != nil {
				return nil, false, err
			}
		}
		if err = tx.Commit(); err != nil {
			return nil, false, err
		}
		return nil, pending == 0 && processing == 0, nil
	}
	if err != nil {
		return nil, false, err
	}
	var blobRef, currentSHA string
	if err = tx.QueryRowContext(ctx, `SELECT blob_ref,sha256 FROM photo_asset WHERE library_id=? AND id=?`, libraryID, assetID).Scan(&blobRef, &currentSHA); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			blobRef, currentSHA = "", ""
		} else {
			return nil, false, err
		}
	}
	token := uuid.NewString()
	expires := now.Add(photoThumbnailLease).Format(timestampFormat)
	if _, err = tx.ExecContext(ctx, `UPDATE photo_thumbnail_index_item SET state='processing',attempts=attempts+1,lease_token=?,lease_expires_at=?,updated_at=? WHERE run_id=? AND asset_id=?`, token, expires, stamp, runID, assetID); err != nil {
		return nil, false, err
	}
	if err = tx.Commit(); err != nil {
		return nil, false, err
	}
	if currentSHA != expected || blobRef == "" {
		claim := &ThumbnailIndexClaim{RunID: runID, LibraryID: libraryID, AssetID: assetID, ExpectedSHA256: expected, SpecVersion: spec, BlobRef: blobRef, LeaseToken: token}
		return claim, false, nil
	}
	return &ThumbnailIndexClaim{RunID: runID, LibraryID: libraryID, AssetID: assetID, ExpectedSHA256: expected, SpecVersion: spec, BlobRef: blobRef, LeaseToken: token}, false, nil
}

func (r *SQLRepository) FinishThumbnailIndexItem(ctx context.Context, claim ThumbnailIndexClaim, ready bool, artifactBytes int64, failureCode string) error {
	state := "failed"
	if ready {
		state, failureCode = "ready", ""
	} else if failureCode == "" {
		failureCode = "thumbnail_failed"
	}
	if len(failureCode) > 64 {
		failureCode = failureCode[:64]
	}
	txDriver, ok := r.db.(sqlTransactor)
	if !ok {
		return fmt.Errorf("thumbnail index requires transactional database")
	}
	tx, err := txDriver.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	now := time.Now().UTC().Format(timestampFormat)
	var runStatus string
	if err = tx.QueryRowContext(ctx, `SELECT status FROM photo_thumbnail_index_run WHERE id=?`, claim.RunID).Scan(&runStatus); err != nil {
		return err
	}
	if runStatus == "canceling" {
		state, failureCode, artifactBytes = "cancelled", "", 0
	} else if runStatus != "running" && runStatus != "paused" {
		return ErrStaleThumbnailIndexLease
	}
	res, err := tx.ExecContext(ctx, `UPDATE photo_thumbnail_index_item SET state=?,failure_code=?,artifact_bytes=?,lease_token='',lease_expires_at='',updated_at=?
WHERE run_id=? AND asset_id=? AND state='processing' AND lease_token=?`, state, failureCode, artifactBytes, now, claim.RunID, claim.AssetID, claim.LeaseToken)
	if err != nil {
		return err
	}
	changed, _ := res.RowsAffected()
	if changed == 0 {
		return ErrStaleThumbnailIndexLease
	}
	var active int
	if err = tx.QueryRowContext(ctx, `SELECT count(*) FROM photo_thumbnail_index_item WHERE run_id=? AND state='processing'`, claim.RunID).Scan(&active); err != nil {
		return err
	}
	if runStatus == "canceling" && active == 0 {
		if _, err = tx.ExecContext(ctx, `UPDATE photo_thumbnail_index_run SET status='cancelled',completed_at=?,updated_at=? WHERE id=? AND status='canceling'`, now, now, claim.RunID); err != nil {
			return err
		}
	} else if runStatus == "paused" && active == 0 {
		var pending, failed int
		if err = tx.QueryRowContext(ctx, `SELECT COALESCE(sum(state='pending'),0),COALESCE(sum(state='failed'),0) FROM photo_thumbnail_index_item WHERE run_id=?`, claim.RunID).Scan(&pending, &failed); err != nil {
			return err
		}
		if pending == 0 {
			terminal := "completed"
			if failed > 0 {
				terminal = "completed_with_failures"
			}
			if _, err = tx.ExecContext(ctx, `UPDATE photo_thumbnail_index_run SET status=?,completed_at=?,updated_at=? WHERE id=? AND status='paused'`, terminal, now, now, claim.RunID); err != nil {
				return err
			}
		}
	}
	return tx.Commit()
}

func (r *SQLRepository) ReleaseThumbnailIndexClaim(ctx context.Context, claim ThumbnailIndexClaim) error {
	now := time.Now().UTC().Format(timestampFormat)
	_, err := r.db.ExecContext(ctx, `UPDATE photo_thumbnail_index_item SET state='pending',lease_token='',lease_expires_at='',updated_at=? WHERE run_id=? AND asset_id=? AND state='processing' AND lease_token=?`, now, claim.RunID, claim.AssetID, claim.LeaseToken)
	return err
}

func (r *SQLRepository) FailThumbnailIndexRun(ctx context.Context, runID, failureCode string) error {
	if len(failureCode) > 64 {
		failureCode = failureCode[:64]
	}
	now := time.Now().UTC().Format(timestampFormat)
	_, err := r.db.ExecContext(ctx, `UPDATE photo_thumbnail_index_item SET state='failed',failure_code=?,lease_token='',lease_expires_at='',updated_at=? WHERE run_id=? AND state IN ('pending','processing')`, failureCode, now, runID)
	if err != nil {
		return err
	}
	_, err = r.db.ExecContext(ctx, `UPDATE photo_thumbnail_index_run SET status='failed',completed_at=?,updated_at=? WHERE id=? AND status IN ('pending','running')`, now, now, runID)
	return err
}

func (r *SQLRepository) thumbnailAssetFailure(ctx context.Context, claim ThumbnailIndexClaim) (string, error) {
	var sha, blob string
	err := r.db.QueryRowContext(ctx, `SELECT sha256,blob_ref FROM photo_asset WHERE library_id=? AND id=?`, claim.LibraryID, claim.AssetID).Scan(&sha, &blob)
	if errors.Is(err, sql.ErrNoRows) || blob == "" || sha != claim.ExpectedSHA256 {
		return "asset_changed", nil
	}
	return "", err
}
