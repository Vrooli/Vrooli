package library

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"strings"
	"time"
)

func (r *SQLRepository) CreateImportRun(ctx context.Context, ownerKey, libraryID, folderID string) (ImportRun, error) {
	folder, err := r.GetSourceFolder(ctx, ownerKey, libraryID, folderID)
	if err != nil {
		return ImportRun{}, err
	}
	run, err := r.openManifest(ctx, ownerKey, folder, "upload", "", true, 0, "")
	if err != nil {
		return ImportRun{}, err
	}
	return ImportRun{ID: run.ID, LibraryID: libraryID, FolderID: folderID, FolderLabel: folder.Label, Settings: folder.Settings, Status: run.Status, CreatedAt: run.CreatedAt, UpdatedAt: run.UpdatedAt, LeaseToken: run.LeaseToken, LeaseExpiresAt: run.LeaseExpiresAt}, nil
}

func requireUpload(ctx context.Context, db SQLReader, owner, lib, run string) error {
	var exists int
	err := db.QueryRowContext(ctx, `SELECT 1 FROM photo_ingest r JOIN photo_library l ON l.id=r.library_id
WHERE r.kind='upload' AND r.id=? AND r.library_id=? AND l.owner_key=?`, run, lib, owner).Scan(&exists)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	return err
}

func importRunClaimErrorOn(ctx context.Context, db SQLExecutor, owner, lib, run string) error {
	if err := requireUpload(ctx, db, owner, lib, run); err != nil {
		return err
	}
	return ErrLeaseConflict
}

// Call only after checking library ownership. Don't reveal lease status for
// runs in other libraries or other kinds of work.
func checkClaim(ctx context.Context, tx *sql.Tx, owner, lib, run string, n int, err error) error {
	if err == nil && n == 0 {
		return importRunClaimErrorOn(ctx, tx, owner, lib, run)
	}
	return err
}

func (r *SQLRepository) StartImportRun(ctx context.Context, owner, lib, run, token string) (ImportRunLease, error) {
	return r.renewUpload(ctx, owner, lib, run, token, true)
}
func (r *SQLRepository) HeartbeatImportRun(ctx context.Context, owner, lib, run, token string) (time.Time, error) {
	lease, err := r.renewUpload(ctx, owner, lib, run, token, false)
	return lease.LeaseExpiresAt, err
}
func (r *SQLRepository) renewUpload(ctx context.Context, owner, lib, run, token string, start bool) (ImportRunLease, error) {
	if run == "" || !validImportRunLease(token) {
		return ImportRunLease{}, ErrInvalid
	}
	return withLibraryTx(ctx, r, owner, lib, func(tx *sql.Tx) (ImportRunLease, error) {
		now := time.Now()
		lease := ImportRunLease{RunID: run, LeaseToken: token, LeaseExpiresAt: now.UTC().Add(importRunLeaseDuration)}
		n, err := changedRows(tx.ExecContext(ctx, `UPDATE photo_ingest SET status=CASE WHEN ? THEN 'running' ELSE status END,
 lease_expires_at=?,updated_at=? WHERE kind='upload' AND id=? AND library_id=? AND lease_token=? AND lease_expires_at>?
 AND (status='preparing' OR (NOT ? AND status IN ('running','completed')))`,
			start, folderTimestamp(lease.LeaseExpiresAt), folderTimestamp(now), run, lib, token, folderTimestamp(now), start))
		return lease, checkClaim(ctx, tx, owner, lib, run, n, err)
	})
}

func (r *SQLRepository) ResumeImportRun(ctx context.Context, owner, lib, run string) (ImportRunLease, error) {
	return r.claimUpload(ctx, owner, lib, run, "", false)
}
func (r *SQLRepository) ResumeImportRunItem(ctx context.Context, owner, lib, run, path string) (ImportRunLease, error) {
	if !canonicalFolderPath(path) {
		return ImportRunLease{}, ErrInvalid
	}
	return r.claimUpload(ctx, owner, lib, run, path, false)
}
func (r *SQLRepository) ClaimImportCategoryRun(ctx context.Context, owner, lib, run string) (ImportRunLease, error) {
	return r.claimUpload(ctx, owner, lib, run, "", true)
}

func (r *SQLRepository) claimUpload(ctx context.Context, owner, lib, run, path string, categories bool) (ImportRunLease, error) {
	if run == "" {
		return ImportRunLease{}, ErrInvalid
	}
	return withLibraryTx(ctx, r, owner, lib, func(tx *sql.Tx) (ImportRunLease, error) {
		now := time.Now().UTC()
		lease := newImportRunLease(run, now)
		// Category work uses the retained image. It never reopens a finished upload.
		status, condition := "running", `(status IN ('failed','cancelled') OR (status IN ('preparing','running') AND lease_expires_at<=?))
AND EXISTS(SELECT 1 FROM photo_source_folder f WHERE f.library_id=photo_ingest.library_id AND f.id=photo_ingest.source_folder_id AND f.removed_at IS NULL)`
		if categories {
			status, condition = "completed", `status='completed' AND lease_expires_at<=?
AND EXISTS(SELECT 1 FROM photo_import_category_task t WHERE t.run_id=photo_ingest.id AND t.library_id=photo_ingest.library_id AND t.state IN ('pending','running','failed'))`
		}
		stamp := folderTimestamp(now)
		n, err := changedRows(tx.ExecContext(ctx, `UPDATE photo_ingest SET status=?,lease_token=?,lease_expires_at=?,updated_at=?
WHERE kind='upload' AND id=? AND library_id=? AND `+condition, status, lease.LeaseToken, folderTimestamp(lease.LeaseExpiresAt), stamp, run, lib, stamp))
		if err = checkClaim(ctx, tx, owner, lib, run, n, err); err != nil || categories {
			return lease, err
		}
		n, err = changedRows(tx.ExecContext(ctx, `UPDATE photo_ingest_item SET state='pending',outcome_code='',error_text='',updated_at=?
WHERE run_id=? AND library_id=? AND state='failed' AND (?='' OR (relative_path=? AND outcome_code IN ('','upload_failed')))`, stamp, run, lib, path, path))
		if err == nil && path != "" && n == 0 {
			return ImportRunLease{}, ErrNotFound
		}
		return lease, err
	})
}

// The same lease fences uploads, category work and their checkpoints.
// Ownership and current status are checked on the transaction doing the write.
func (r *SQLRepository) writeUpload(ctx context.Context, owner, lib, run, token, stage string, apply func(*sql.Tx, string) error) error {
	if run == "" || !validImportRunLease(token) {
		return ErrInvalid
	}
	return r.writeLibrary(ctx, owner, lib, func(tx *sql.Tx) error {
		var status string
		stamp := folderTimestamp(time.Now())
		err := tx.QueryRowContext(ctx, `SELECT status FROM photo_ingest WHERE kind='upload' AND id=? AND library_id=? AND lease_token=? AND lease_expires_at>?`, run, lib, token, stamp).Scan(&status)
		if errors.Is(err, sql.ErrNoRows) {
			return importRunClaimErrorOn(ctx, tx, owner, lib, run)
		}
		if err != nil {
			return err
		}
		if stage == "categories" {
			if status != "running" && status != "completed" {
				return ErrLeaseConflict
			}
		} else if status != stage {
			return ErrInvalid
		}
		return apply(tx, stamp)
	})
}

func (r *SQLRepository) FinishImportRun(ctx context.Context, owner, lib, run, token, state string) error {
	if run == "" || !validImportRunLease(token) || !slices.Contains([]string{"completed", "failed", "cancelled"}, state) {
		return ErrInvalid
	}
	return r.writeLibrary(ctx, owner, lib, func(tx *sql.Tx) error {
		stamp := folderTimestamp(time.Now())
		allowed := `status IN ('preparing','running')`
		if state == "completed" {
			allowed = `status IN ('running','completed') AND NOT EXISTS (
 SELECT 1 FROM photo_ingest_item i WHERE i.run_id=photo_ingest.id AND i.state IN ('pending','failed'))`
		}
		n, err := changedRows(tx.ExecContext(ctx, `UPDATE photo_ingest SET status=?,lease_token='',lease_expires_at='',updated_at=?
WHERE kind='upload' AND id=? AND library_id=? AND lease_token=? AND lease_expires_at>? AND `+allowed, state, stamp, run, lib, token, stamp))
		if err = checkClaim(ctx, tx, owner, lib, run, n, err); err != nil {
			return err
		}
		return recordLibraryAudit(ctx, tx, lib, "import_run_finished", run, "", 1, state)
	})
}

const uploadStatus = `CASE WHEN r.status IN ('preparing','running') AND r.lease_expires_at<=? THEN 'interrupted' ELSE r.status END`

const uploadSummary = `SELECT r.id,r.library_id,r.source_folder_id,r.source_folder_label,` + uploadStatus + `,r.settings_snapshot_json,
 COUNT(i.relative_path),COUNT(*) FILTER(WHERE i.state='imported'),COUNT(*) FILTER(WHERE i.state='skipped'),
 COUNT(*) FILTER(WHERE i.outcome_code IN ('unsupported_media','unsupported_format')),COUNT(*) FILTER(WHERE i.outcome_code='duplicate_linked'),
 COUNT(*) FILTER(WHERE i.state='failed'),COUNT(*) FILTER(WHERE i.state='failed' AND i.outcome_code IN ('','upload_failed')),
 COUNT(*) FILTER(WHERE i.state='pending'),r.created_at,r.updated_at
FROM photo_ingest r JOIN photo_library l ON l.id=r.library_id
LEFT JOIN photo_ingest_item i ON i.run_id=r.id AND i.library_id=r.library_id
WHERE r.kind='upload' AND l.owner_key=? AND l.id=?`

func (r *SQLRepository) ListImportRuns(ctx context.Context, owner, lib string) ([]ImportRun, error) {
	if strings.TrimSpace(owner) == "" || strings.TrimSpace(lib) == "" {
		return nil, ErrInvalid
	}
	return libraryRows(ctx, r.db, scanUpload, uploadSummary+` GROUP BY r.id ORDER BY r.created_at DESC,r.id DESC LIMIT 50`, folderTimestamp(time.Now()), owner, lib)
}

func (r *SQLRepository) GetImportRun(ctx context.Context, owner, lib, run string) (ImportRun, error) {
	if strings.TrimSpace(owner) == "" || lib == "" || run == "" {
		return ImportRun{}, ErrInvalid
	}
	return scanUpload(r.db.QueryRowContext(ctx, uploadSummary+` AND r.id=? GROUP BY r.id`, folderTimestamp(time.Now()), owner, lib, run))
}

func scanUpload(row rowScanner) (run ImportRun, err error) {
	var created, updated, settings string
	err = row.Scan(&run.ID, &run.LibraryID, &run.FolderID, &run.FolderLabel, &run.Status, &settings, &run.Total,
		&run.Imported, &run.Skipped, &run.Unsupported, &run.Duplicates, &run.Failed, &run.Retryable, &run.Pending, &created, &updated)
	if errors.Is(err, sql.ErrNoRows) {
		return ImportRun{}, ErrNotFound
	}
	if err == nil {
		run.Settings, err = decodeFolderSettings(settings)
	}
	if err == nil {
		run.CreatedAt, err = time.Parse(timestampFormat, created)
	}
	if err == nil {
		run.UpdatedAt, err = time.Parse(timestampFormat, updated)
	}
	return
}
