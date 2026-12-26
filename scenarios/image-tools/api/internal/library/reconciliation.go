package library

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"
)

const (
	maxFolderReconciliationItems         = 250000
	folderReconciliationPermissionDenied = "permission_denied"
	folderReconciliationUnavailable      = "unavailable"
)

type reconciliationCursor struct {
	CreatedAt string `json:"created_at"`
	ID        string `json:"id"`
}

func (r *SQLRepository) StartFolderReconciliation(ctx context.Context, ownerKey, libraryID, folderID string, expectedCount int) (FolderReconciliationRun, error) {
	if strings.TrimSpace(ownerKey) == "" || libraryID == "" || folderID == "" || expectedCount < 0 || expectedCount > maxFolderReconciliationItems {
		return FolderReconciliationRun{}, ErrInvalid
	}
	folder, err := r.GetSourceFolder(ctx, ownerKey, libraryID, folderID)
	if err != nil {
		return FolderReconciliationRun{}, err
	}
	return r.openManifest(ctx, ownerKey, folder, "compare", "", false, expectedCount, "")
}

// RecordFolderReconciliationUnavailable persists an access failure before a
// scan can enumerate paths. It intentionally creates no items, so this record
// can never synthesize missing paths.
func (r *SQLRepository) RecordFolderReconciliationUnavailable(ctx context.Context, ownerKey, libraryID, folderID, failureCode string) (FolderReconciliationRun, error) {
	if strings.TrimSpace(ownerKey) == "" || libraryID == "" || folderID == "" || (failureCode != folderReconciliationPermissionDenied && failureCode != folderReconciliationUnavailable) {
		return FolderReconciliationRun{}, ErrInvalid
	}
	folder, err := r.GetSourceFolder(ctx, ownerKey, libraryID, folderID)
	if err != nil {
		return FolderReconciliationRun{}, err
	}
	return r.openManifest(ctx, ownerKey, folder, "compare", "", false, 0, failureCode)
}

func comparisonBatch(items []FolderReconciliationScanItem) (string, error) {
	batch := make(manifestBatch, len(items))
	for n, item := range items {
		if item.SizeBytes < 0 || (item.Disposition != "importable" && item.Disposition != "excluded" && item.Disposition != "unsupported") {
			return "", ErrInvalid
		}
		if len(item.OutcomeCode) > 64 || strings.ContainsAny(item.OutcomeCode, " \t\r\n") {
			return "", ErrInvalid
		}
		batch[n] = manifestEntry{SourceFolderLocation: SourceFolderLocation{
			RelativePath: item.RelativePath, SizeBytes: item.SizeBytes, SourceModifiedAt: folderTimestamp(item.SourceModifiedAt), SHA256: strings.ToLower(item.SHA256),
		}, Disposition: item.Disposition, OutcomeCode: item.OutcomeCode}
	}
	return batch.encode()
}

func (r *SQLRepository) AppendFolderReconciliationItems(ctx context.Context, owner, lib, folder, run, token string, items []FolderReconciliationScanItem) error {
	if folder == "" || run == "" || !validImportRunLease(token) {
		return ErrInvalid
	}
	batch, err := comparisonBatch(items)
	if err != nil {
		return err
	}
	return r.writeLibrary(ctx, owner, lib, func(tx *sql.Tx) error {
		now := time.Now()
		n, err := changedRows(tx.ExecContext(ctx, `UPDATE photo_ingest SET lease_expires_at=?,updated_at=?
WHERE kind='compare' AND id=? AND library_id=? AND source_folder_id=? AND status='scanning' AND lease_token=? AND lease_expires_at>?`,
			folderTimestamp(now.Add(importRunLeaseDuration)), folderTimestamp(now), run, lib, folder, token, folderTimestamp(now)))
		if err != nil {
			return err
		}
		if n == 0 {
			return ErrLeaseConflict
		}
		return appendManifest(ctx, tx, lib, run, batch, folderTimestamp(now), len(items))
	})
}

const comparisonQuery = `SELECT r.id,r.library_id,r.source_folder_id,r.source_folder_label,r.status,r.failure_code,r.expected_item_count,
 r.added_count,r.changed_count,r.unchanged_count,r.excluded_count,r.unsupported_count,r.missing_count,r.move_candidate_count,
 r.created_at,r.updated_at,r.completed_at,r.lease_expires_at
FROM photo_ingest r JOIN photo_library l ON l.id=r.library_id
WHERE r.kind='compare' AND l.owner_key=? AND r.library_id=? AND r.source_folder_id=?`

func (r *SQLRepository) CompleteFolderReconciliation(ctx context.Context, owner, lib, folder, run, token string) (FolderReconciliationRun, error) {
	if folder == "" || run == "" || !validImportRunLease(token) {
		return FolderReconciliationRun{}, ErrInvalid
	}
	return withLibraryTx(ctx, r, owner, lib, func(tx *sql.Tx) (FolderReconciliationRun, error) {
		stamp := folderTimestamp(time.Now())
		var status string
		var expected, observed int
		err := tx.QueryRowContext(ctx, `SELECT status,expected_item_count,
 (SELECT COUNT(*) FROM photo_ingest_item WHERE run_id=photo_ingest.id AND observed=1)
FROM photo_ingest WHERE kind='compare' AND id=? AND library_id=? AND source_folder_id=? AND lease_token=?
 AND (status='completed' OR (status='scanning' AND lease_expires_at>?))`, run, lib, folder, token, stamp).Scan(&status, &expected, &observed)
		if errors.Is(err, sql.ErrNoRows) {
			return FolderReconciliationRun{}, ErrLeaseConflict
		}
		if err != nil {
			return FolderReconciliationRun{}, err
		}
		if observed != expected {
			return FolderReconciliationRun{}, ErrInvalid
		}
		if status != "completed" {
			if err = compareFolder(ctx, tx, lib, folder, run, stamp, observed); err != nil {
				return FolderReconciliationRun{}, err
			}
		}
		return scanComparison(tx.QueryRowContext(ctx, comparisonQuery+` AND r.id=?`, owner, lib, folder, run))
	})
}

// Only a complete scan can declare a location missing. Use the pre-update
// groups for both halves of a move so ambiguous matches remain separate.
func compareFolder(ctx context.Context, tx *sql.Tx, lib, folder, run, stamp string, observed int) error {
	_, err := tx.ExecContext(ctx, `UPDATE photo_ingest_item AS i SET outcome_state=CASE
 WHEN i.disposition<>'importable' THEN i.disposition
 WHEN loc.asset_id IS NULL THEN 'added'
 WHEN a.size_bytes=i.size_bytes AND loc.source_modified_at=i.source_modified_at AND (i.sha256='' OR a.sha256=i.sha256) THEN 'unchanged'
 ELSE 'changed' END,asset_id=coalesce(loc.asset_id,'')
FROM photo_ingest_item s
LEFT JOIN photo_asset_location loc ON loc.library_id=s.library_id AND loc.source_folder_id=? AND loc.relative_path=s.relative_path
LEFT JOIN photo_asset a ON a.id=loc.asset_id AND a.library_id=loc.library_id
WHERE s.run_id=? AND i.run_id=s.run_id AND i.relative_path=s.relative_path`, folder, run)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO photo_ingest_item(run_id,library_id,relative_path,observed,disposition,outcome_state,size_bytes,source_modified_at,sha256,asset_id)
SELECT ?,loc.library_id,loc.relative_path,0,'missing','missing',a.size_bytes,loc.source_modified_at,a.sha256,loc.asset_id
FROM photo_asset_location loc JOIN photo_asset a ON a.id=loc.asset_id AND a.library_id=loc.library_id
WHERE loc.library_id=? AND loc.source_folder_id=? AND NOT EXISTS(SELECT 1 FROM photo_ingest_item i WHERE i.run_id=? AND i.relative_path=loc.relative_path)`, run, lib, folder, run)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `WITH pairs AS MATERIALIZED (
 SELECT sha256,size_bytes,MAX(asset_id) asset,
   MAX(relative_path) FILTER(WHERE outcome_state='added') dest,
   MAX(relative_path) FILTER(WHERE outcome_state='missing') src
 FROM photo_ingest_item WHERE run_id=? AND sha256<>'' AND outcome_state IN ('missing','added')
 GROUP BY sha256,size_bytes HAVING COUNT(*)=2 AND src IS NOT NULL AND dest IS NOT NULL
)
UPDATE photo_ingest_item AS i SET outcome_state='move_candidate',asset_id=p.asset,
 related_path=CASE i.observed WHEN 1 THEN p.src ELSE p.dest END
FROM pairs p WHERE i.run_id=? AND i.sha256=p.sha256 AND i.size_bytes=p.size_bytes AND i.outcome_state IN ('missing','added')`, run, run)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `UPDATE photo_ingest SET status='completed',lease_expires_at='',updated_at=?,completed_at=?,
 (added_count,changed_count,unchanged_count,excluded_count,unsupported_count,missing_count,move_candidate_count)=(
 SELECT COUNT(*) FILTER(WHERE outcome_state='added'),COUNT(*) FILTER(WHERE outcome_state='changed'),
 COUNT(*) FILTER(WHERE outcome_state='unchanged'),COUNT(*) FILTER(WHERE outcome_state='excluded'),
 COUNT(*) FILTER(WHERE outcome_state='unsupported'),COUNT(*) FILTER(WHERE outcome_state='missing'),
 COUNT(*) FILTER(WHERE outcome_state='move_candidate')/2 FROM photo_ingest_item WHERE run_id=?)
WHERE id=? AND library_id=?`, stamp, stamp, run, run, lib)
	if err != nil {
		return err
	}
	return recordLibraryAudit(ctx, tx, lib, "folder_reconciliation_completed", folder, run, observed, "completed")
}

func (r *SQLRepository) ListFolderReconciliations(ctx context.Context, owner, lib, folder string, limit int, cursor string) ([]FolderReconciliationRun, string, error) {
	if strings.TrimSpace(owner) == "" || lib == "" || folder == "" {
		return nil, "", ErrInvalid
	}
	var c reconciliationCursor
	if cursor != "" && (!readCatalogCursor(cursor, 2048, &c) || !validFolderTimestamp(c.CreatedAt) || c.ID == "") {
		return nil, "", ErrInvalidCursor
	}
	after := func(i FolderReconciliationRun) string {
		return encodeCatalogCursor(reconciliationCursor{folderTimestamp(i.CreatedAt), i.ID})
	}
	return libraryPage(ctx, r.db, limit, 50, scanComparison, after, comparisonQuery+` AND (?='' OR (r.created_at,r.id)<(?,?))
ORDER BY r.created_at DESC,r.id DESC`, owner, lib, folder, c.CreatedAt, c.CreatedAt, c.ID)
}

func (r *SQLRepository) ListFolderReconciliationItems(ctx context.Context, owner, lib, folder, run string, limit int, cursor string) ([]FolderReconciliationItem, string, error) {
	if strings.TrimSpace(owner) == "" || lib == "" || folder == "" || run == "" {
		return nil, "", ErrInvalid
	}
	anchor, err := readPathCursor(cursor)
	if err != nil {
		return nil, "", err
	}
	after := func(i FolderReconciliationItem) string { return pathCursor(i.RelativePath) }
	return libraryPage(ctx, r.db, limit, 100, scanComparisonItem, after, `SELECT i.run_id,i.relative_path,i.observed,i.disposition,i.outcome_state,
CASE WHEN i.observed=1 AND i.outcome_state='move_candidate' AND i.asset_id<>''
  AND EXISTS(SELECT 1 FROM photo_asset_location dest WHERE dest.library_id=i.library_id AND dest.source_folder_id=r.source_folder_id AND dest.relative_path=i.relative_path AND dest.asset_id=i.asset_id)
  AND NOT EXISTS(SELECT 1 FROM photo_asset_location src WHERE src.library_id=i.library_id AND src.source_folder_id=r.source_folder_id AND src.relative_path=i.related_path AND src.asset_id=i.asset_id)
 THEN 1 ELSE 0 END,
i.related_path,i.size_bytes,i.source_modified_at,i.sha256,i.outcome_code,i.asset_id
FROM photo_ingest_item i JOIN photo_ingest r ON r.kind='compare' AND r.id=i.run_id AND r.library_id=i.library_id JOIN photo_library l ON l.id=r.library_id WHERE l.owner_key=? AND r.library_id=? AND r.source_folder_id=? AND r.id=? AND i.relative_path>? ORDER BY i.relative_path`, owner, lib, folder, run, anchor)
}

func scanComparisonItem(row rowScanner) (i FolderReconciliationItem, err error) {
	var modified string
	err = row.Scan(&i.RunID, &i.RelativePath, &i.Observed, &i.Disposition, &i.OutcomeState, &i.Relinked, &i.RelatedPath, &i.SizeBytes, &modified, &i.SHA256, &i.OutcomeCode, &i.AssetID)
	if err == nil && modified != "" {
		i.SourceModifiedAt, err = time.Parse(timestampFormat, modified)
	}
	return
}

func scanComparison(row rowScanner) (FolderReconciliationRun, error) {
	var run FolderReconciliationRun
	var created, updated, completed, expiry string
	err := row.Scan(&run.ID, &run.LibraryID, &run.SourceFolderID, &run.SourceFolderLabel, &run.Status, &run.FailureCode, &run.ExpectedItemCount, &run.AddedCount, &run.ChangedCount, &run.UnchangedCount, &run.ExcludedCount, &run.UnsupportedCount, &run.MissingCount, &run.MoveCandidateCount, &created, &updated, &completed, &expiry)
	if errors.Is(err, sql.ErrNoRows) {
		return run, ErrNotFound
	}
	if err != nil {
		return run, err
	}
	if run.FailureCode != "" {
		run.Status = "unavailable"
	}
	run.CreatedAt = parseTime(created)
	run.UpdatedAt = parseTime(updated)
	if completed != "" {
		t := parseTime(completed)
		run.CompletedAt = &t
	}
	if expiry != "" {
		t := parseTime(expiry)
		run.LeaseExpiresAt = &t
	}
	return run, nil
}

func parseTime(value string) time.Time { t, _ := time.Parse(timestampFormat, value); return t }
