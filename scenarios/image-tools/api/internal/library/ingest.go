package library

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
)

func newManifest(folder SourceFolder, kind, failure string, count int) FolderReconciliationRun {
	now := time.Now().UTC()
	run := FolderReconciliationRun{
		ID: uuid.NewString(), LibraryID: folder.LibraryID, SourceFolderID: folder.ID, SourceFolderLabel: folder.Label,
		ExpectedItemCount: count, FailureCode: failure, CreatedAt: now, UpdatedAt: now,
	}
	switch {
	case failure != "":
		run.Status = "interrupted"
	case kind == "upload":
		run.Status = "preparing"
	case kind == "compare":
		run.Status = "scanning"
	default:
		run.Status = "queued"
	}
	if run.Status == "preparing" || run.Status == "scanning" {
		lease := newImportRunLease(run.ID, now)
		run.LeaseToken, run.LeaseExpiresAt = lease.LeaseToken, &lease.LeaseExpiresAt
	}
	return run
}

// Capture the folder settings and label together in the owned transaction.
// A new comparison, even an unavailable one, supersedes unfinished scans.
func (r *SQLRepository) openManifest(ctx context.Context, owner string, folder SourceFolder, kind, source string, keep bool, count int, failure string) (FolderReconciliationRun, error) {
	return withLibraryTx(ctx, r, owner, folder.LibraryID, func(tx *sql.Tx) (FolderReconciliationRun, error) {
		run := newManifest(folder, kind, failure, count)
		stamp, expires := folderTimestamp(run.CreatedAt), ""
		if run.LeaseExpiresAt != nil {
			expires = folderTimestamp(*run.LeaseExpiresAt)
		}
		if kind == "compare" {
			_, err := tx.ExecContext(ctx, `UPDATE photo_ingest SET status='interrupted',lease_token='',lease_expires_at='',updated_at=?
WHERE kind='compare' AND library_id=? AND source_folder_id=? AND status='scanning'`, stamp, folder.LibraryID, folder.ID)
			if err != nil {
				return run, err
			}
		}
		n, err := changedRows(tx.ExecContext(ctx, `INSERT INTO photo_ingest(
 id,library_id,source_folder_id,source_folder_label,settings_snapshot_json,kind,source,keep_copy,status,failure_code,
 expected_item_count,lease_token,lease_expires_at,created_at,updated_at)
SELECT ?,library_id,id,label,settings_json,?,?,?,?,?,?,?,?,?,?
FROM photo_source_folder WHERE library_id=? AND id=? AND removed_at IS NULL ON CONFLICT DO NOTHING`,
			run.ID, kind, source, keep, run.Status, failure, count, run.LeaseToken, expires, stamp, stamp, folder.LibraryID, folder.ID))
		if err != nil {
			return run, err
		}
		if n == 0 {
			err = existingManifest(ctx, tx, &run, source, kind, keep)
			return run, err
		}
		if failure != "" {
			run.Status = "unavailable"
			err = recordLibraryAudit(ctx, tx, folder.LibraryID, "folder_reconciliation_unavailable", folder.ID, run.ID, 0, failure)
		}
		return run, err
	})
}

// Idempotent submission requires the same operation and storage choice.
// Joining a copy job when a person asked for linked files violates that choice.
func existingManifest(ctx context.Context, tx *sql.Tx, run *FolderReconciliationRun, source, kind string, keep bool) error {
	if source == "" {
		return ErrNotFound
	}
	var matches bool
	err := tx.QueryRowContext(ctx, `SELECT id,status,kind=? AND keep_copy=? AND source_folder_id=?
FROM photo_ingest WHERE library_id=? AND source=? AND status IN ('queued','running')`, kind, keep, run.SourceFolderID, run.LibraryID, source).Scan(&run.ID, &run.Status, &matches)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err == nil && !matches {
		return ErrLeaseConflict
	}
	return err
}

// Move both legacy manifests and their leases together. A failed conversion
// rolls back all DDL and leaves the previous handles usable on the old build.
func upgradeIngest(ctx context.Context, db sqlTransactor) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var uploads, scans, categories bool
	err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM sqlite_master WHERE name='photo_import_run'),
EXISTS(SELECT 1 FROM sqlite_master WHERE name='photo_folder_reconciliation'),
EXISTS(SELECT 1 FROM sqlite_master WHERE name='photo_import_category_task')`).Scan(&uploads, &scans, &categories)
	if err != nil || !uploads && !scans {
		return err
	}
	var migration strings.Builder
	if categories {
		migration.WriteString("CREATE TEMP TABLE old_photo_categories AS SELECT * FROM photo_import_category_task; DROP TABLE photo_import_category_task;")
	}
	migration.WriteString(ingestDDL)
	for _, old := range []struct {
		present                   bool
		name, kind, fields, items string
	}{
		{uploads, "photo_import_run", "upload", "status,settings_snapshot_json,lease_token,lease_expires_at,created_at,updated_at", "size_bytes,source_modified_at,sha256,state,outcome_code,error_text,created_at,updated_at"},
		{scans, "photo_folder_reconciliation", "compare", "settings_snapshot_json,status,failure_code,expected_item_count,lease_token,lease_expires_at,added_count,changed_count,unchanged_count,excluded_count,unsupported_count,missing_count,move_candidate_count,created_at,updated_at,completed_at", "observed,disposition,outcome_state,related_path,size_bytes,source_modified_at,sha256,outcome_code,asset_id"},
	} {
		if !old.present {
			continue
		}
		fields := "id,library_id,source_folder_id,source_folder_label," + old.fields
		paths := "run_id,library_id,relative_path," + old.items
		migration.WriteString(fmt.Sprintf(`INSERT INTO photo_ingest(kind,%[1]s) SELECT '%[2]s',%[1]s FROM %[3]s;
INSERT INTO photo_ingest_item(%[4]s) SELECT %[4]s FROM %[3]s_item;
DROP TABLE %[3]s_item; DROP TABLE %[3]s;`, fields, old.kind, old.name, paths))
	}
	if categories {
		migration.WriteString("INSERT INTO photo_import_category_task SELECT * FROM old_photo_categories; DROP TABLE old_photo_categories;")
	}
	if _, err = tx.ExecContext(ctx, migration.String()); err != nil {
		return fmt.Errorf("migrate folder manifests: %w", err)
	}
	return tx.Commit()
}
