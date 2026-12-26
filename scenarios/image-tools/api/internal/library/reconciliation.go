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
	maxFolderReconciliationItems         = 250000
	maxFolderReconciliationBatch         = 500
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
	settings, err := json.Marshal(folder.Settings)
	if err != nil {
		return FolderReconciliationRun{}, fmt.Errorf("photo library: encode reconciliation settings: %w", err)
	}
	now := time.Now().UTC()
	run := FolderReconciliationRun{ID: uuid.NewString(), LibraryID: libraryID, SourceFolderID: folderID, SourceFolderLabel: folder.Label, Status: "scanning", ExpectedItemCount: expectedCount, CreatedAt: now, UpdatedAt: now}
	run.LeaseToken = uuid.NewString()
	expires := now.Add(importRunLeaseDuration)
	run.LeaseExpiresAt = &expires
	transactor, ok := r.db.(sqlTransactor)
	if !ok {
		return FolderReconciliationRun{}, errors.New("photo library: database does not support transactions")
	}
	tx, err := transactor.BeginTx(ctx, nil)
	if err != nil {
		return FolderReconciliationRun{}, fmt.Errorf("photo library: begin reconciliation: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	// Starting a newer explicit scan fences any older browser session for this
	// folder, including one that still holds an unexpired lease.
	_, err = tx.ExecContext(ctx, `UPDATE photo_folder_reconciliation SET status='interrupted',lease_token='',lease_expires_at='',updated_at=? WHERE library_id=? AND source_folder_id=? AND status='scanning'`, now.Format(timestampFormat), libraryID, folderID)
	if err != nil {
		return FolderReconciliationRun{}, fmt.Errorf("photo library: expire reconciliation leases: %w", err)
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO photo_folder_reconciliation(id,library_id,source_folder_id,source_folder_label,settings_snapshot_json,status,expected_item_count,lease_token,lease_expires_at,created_at,updated_at)
SELECT ?,f.library_id,f.id,?,?, 'scanning', ?,?,?,?,? FROM photo_source_folder f JOIN photo_library l ON l.id=f.library_id WHERE f.id=? AND f.library_id=? AND f.removed_at IS NULL AND l.owner_key=?`, run.ID, folder.Label, string(settings), expectedCount, run.LeaseToken, expires.Format(timestampFormat), now.Format(timestampFormat), now.Format(timestampFormat), folderID, libraryID, ownerKey)
	if err != nil {
		return FolderReconciliationRun{}, fmt.Errorf("photo library: create reconciliation: %w", err)
	}
	var exists int
	if err = tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM photo_folder_reconciliation WHERE id=? AND library_id=?`, run.ID, libraryID).Scan(&exists); err != nil {
		return FolderReconciliationRun{}, err
	}
	if exists == 0 {
		return FolderReconciliationRun{}, ErrNotFound
	}
	if err = tx.Commit(); err != nil {
		return FolderReconciliationRun{}, fmt.Errorf("photo library: commit reconciliation start: %w", err)
	}
	return run, nil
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
	settings, err := json.Marshal(folder.Settings)
	if err != nil {
		return FolderReconciliationRun{}, fmt.Errorf("photo library: encode unavailable reconciliation settings: %w", err)
	}
	now := time.Now().UTC()
	run := FolderReconciliationRun{ID: uuid.NewString(), LibraryID: libraryID, SourceFolderID: folderID, SourceFolderLabel: folder.Label, Status: "unavailable", FailureCode: failureCode, CreatedAt: now, UpdatedAt: now}
	transactor, ok := r.db.(sqlTransactor)
	if !ok {
		return FolderReconciliationRun{}, errors.New("photo library: database does not support transactions")
	}
	tx, err := transactor.BeginTx(ctx, nil)
	if err != nil {
		return FolderReconciliationRun{}, fmt.Errorf("photo library: begin unavailable reconciliation: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	_, err = tx.ExecContext(ctx, `INSERT INTO photo_folder_reconciliation(id,library_id,source_folder_id,source_folder_label,settings_snapshot_json,status,failure_code,expected_item_count,created_at,updated_at)
SELECT ?,f.library_id,f.id,?,?, 'interrupted',?,0,?,? FROM photo_source_folder f JOIN photo_library l ON l.id=f.library_id WHERE f.id=? AND f.library_id=? AND f.removed_at IS NULL AND l.owner_key=?`, run.ID, folder.Label, string(settings), failureCode, now.Format(timestampFormat), now.Format(timestampFormat), folderID, libraryID, ownerKey)
	if err != nil {
		return FolderReconciliationRun{}, fmt.Errorf("photo library: record unavailable reconciliation: %w", err)
	}
	var exists int
	if err = tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM photo_folder_reconciliation WHERE id=? AND library_id=? AND failure_code=?`, run.ID, libraryID, failureCode).Scan(&exists); err != nil {
		return FolderReconciliationRun{}, err
	}
	if exists == 0 {
		return FolderReconciliationRun{}, ErrNotFound
	}
	if err = recordLibraryAudit(ctx, tx, libraryID, "folder_reconciliation_unavailable", folderID, run.ID, 0, failureCode); err != nil {
		return FolderReconciliationRun{}, err
	}
	if err = tx.Commit(); err != nil {
		return FolderReconciliationRun{}, fmt.Errorf("photo library: commit unavailable reconciliation: %w", err)
	}
	return run, nil
}

func (r *SQLRepository) AppendFolderReconciliationItems(ctx context.Context, ownerKey, libraryID, folderID, runID, leaseToken string, items []FolderReconciliationScanItem) error {
	if strings.TrimSpace(ownerKey) == "" || libraryID == "" || folderID == "" || runID == "" || !validImportRunLease(leaseToken) || len(items) == 0 || len(items) > maxFolderReconciliationBatch {
		return ErrInvalid
	}
	transactor, ok := r.db.(sqlTransactor)
	if !ok {
		return errors.New("photo library: database does not support transactions")
	}
	tx, err := transactor.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("photo library: begin reconciliation batch: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	now := time.Now().UTC()
	expires := now.Add(importRunLeaseDuration)
	res, err := tx.ExecContext(ctx, `UPDATE photo_folder_reconciliation SET lease_expires_at=?,updated_at=? WHERE id=? AND library_id=? AND source_folder_id=? AND status='scanning' AND lease_token=? AND lease_expires_at>? AND EXISTS(SELECT 1 FROM photo_library WHERE id=? AND owner_key=?)`, expires.Format(timestampFormat), now.Format(timestampFormat), runID, libraryID, folderID, leaseToken, now.Format(timestampFormat), libraryID, ownerKey)
	if err != nil {
		return fmt.Errorf("photo library: renew reconciliation lease: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrLeaseConflict
	}
	seen := make(map[string]bool, len(items))
	for _, item := range items {
		path, pathErr := NormalizeRelativePath(item.RelativePath)
		if pathErr != nil || path != item.RelativePath || seen[path] || item.SizeBytes < 0 || (item.Disposition != "importable" && item.Disposition != "excluded" && item.Disposition != "unsupported") {
			return ErrInvalid
		}
		seen[path] = true
		sha := strings.ToLower(item.SHA256)
		if sha != "" && (len(sha) != 64 || !isLowerHex(sha)) {
			return ErrInvalid
		}
		modified := ""
		if !item.SourceModifiedAt.IsZero() {
			modified = item.SourceModifiedAt.UTC().Format(timestampFormat)
		}
		if len(item.OutcomeCode) > 64 || strings.ContainsAny(item.OutcomeCode, " \t\r\n") {
			return ErrInvalid
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO photo_folder_reconciliation_item(run_id,library_id,relative_path,observed,disposition,size_bytes,source_modified_at,sha256,outcome_code)
VALUES(?,?,?,1,?,?,?,?,?) ON CONFLICT(run_id,relative_path) DO NOTHING`, runID, libraryID, path, item.Disposition, item.SizeBytes, modified, sha, item.OutcomeCode)
		if err != nil {
			return fmt.Errorf("photo library: append reconciliation item: %w", err)
		}
		var storedDisposition, storedSHA, storedModified, storedOutcomeCode string
		var storedSize int64
		if err = tx.QueryRowContext(ctx, `SELECT disposition,sha256,size_bytes,source_modified_at,outcome_code FROM photo_folder_reconciliation_item WHERE run_id=? AND relative_path=?`, runID, path).Scan(&storedDisposition, &storedSHA, &storedSize, &storedModified, &storedOutcomeCode); err != nil {
			return err
		}
		if storedDisposition != item.Disposition || storedSHA != sha || storedSize != item.SizeBytes || storedModified != modified || storedOutcomeCode != item.OutcomeCode {
			return ErrInvalid
		}
	}
	if err = tx.Commit(); err != nil {
		return fmt.Errorf("photo library: commit reconciliation batch: %w", err)
	}
	return nil
}

func (r *SQLRepository) CompleteFolderReconciliation(ctx context.Context, ownerKey, libraryID, folderID, runID, leaseToken string) (FolderReconciliationRun, error) {
	if strings.TrimSpace(ownerKey) == "" || libraryID == "" || folderID == "" || runID == "" || !validImportRunLease(leaseToken) {
		return FolderReconciliationRun{}, ErrInvalid
	}
	transactor, ok := r.db.(sqlTransactor)
	if !ok {
		return FolderReconciliationRun{}, errors.New("photo library: database does not support transactions")
	}
	tx, err := transactor.BeginTx(ctx, nil)
	if err != nil {
		return FolderReconciliationRun{}, err
	}
	defer func() { _ = tx.Rollback() }()
	now := time.Now().UTC()
	var expected int
	if err = tx.QueryRowContext(ctx, `SELECT expected_item_count FROM photo_folder_reconciliation r JOIN photo_library l ON l.id=r.library_id WHERE r.id=? AND r.library_id=? AND r.source_folder_id=? AND r.status='scanning' AND r.lease_token=? AND r.lease_expires_at>? AND l.owner_key=?`, runID, libraryID, folderID, leaseToken, now.Format(timestampFormat), ownerKey).Scan(&expected); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			var alreadyCompleted int
			completedErr := tx.QueryRowContext(ctx, `SELECT 1 FROM photo_folder_reconciliation r JOIN photo_library l ON l.id=r.library_id WHERE r.id=? AND r.library_id=? AND r.source_folder_id=? AND r.status='completed' AND r.lease_token=? AND l.owner_key=?`, runID, libraryID, folderID, leaseToken, ownerKey).Scan(&alreadyCompleted)
			if completedErr == nil {
				_ = tx.Rollback()
				return r.getFolderReconciliation(ctx, ownerKey, libraryID, folderID, runID)
			}
			if !errors.Is(completedErr, sql.ErrNoRows) {
				return FolderReconciliationRun{}, completedErr
			}
			return FolderReconciliationRun{}, ErrLeaseConflict
		}
		return FolderReconciliationRun{}, err
	}
	var observed int
	if err = tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM photo_folder_reconciliation_item WHERE run_id=? AND observed=1`, runID).Scan(&observed); err != nil {
		return FolderReconciliationRun{}, err
	}
	if observed != expected {
		return FolderReconciliationRun{}, ErrInvalid
	}
	// Classify each selected path against the retained catalog fingerprint.
	_, err = tx.ExecContext(ctx, `UPDATE photo_folder_reconciliation_item SET outcome_state=CASE
 WHEN disposition='excluded' THEN 'excluded' WHEN disposition='unsupported' THEN 'unsupported'
 WHEN NOT EXISTS(SELECT 1 FROM photo_asset_location loc WHERE loc.library_id=? AND loc.source_folder_id=? AND loc.relative_path=photo_folder_reconciliation_item.relative_path) THEN 'added'
 WHEN EXISTS(SELECT 1 FROM photo_asset_location loc JOIN photo_asset a ON a.id=loc.asset_id AND a.library_id=loc.library_id WHERE loc.library_id=? AND loc.source_folder_id=? AND loc.relative_path=photo_folder_reconciliation_item.relative_path AND a.size_bytes=photo_folder_reconciliation_item.size_bytes AND loc.source_modified_at=photo_folder_reconciliation_item.source_modified_at AND (photo_folder_reconciliation_item.sha256='' OR a.sha256=photo_folder_reconciliation_item.sha256)) THEN 'unchanged'
 ELSE 'changed' END,
 asset_id=COALESCE((SELECT loc.asset_id FROM photo_asset_location loc WHERE loc.library_id=? AND loc.source_folder_id=? AND loc.relative_path=photo_folder_reconciliation_item.relative_path),'')
WHERE run_id=? AND observed=1`, libraryID, folderID, libraryID, folderID, libraryID, folderID, runID)
	if err != nil {
		return FolderReconciliationRun{}, err
	}
	// Missing paths are synthesized only inside this successfully completed scan.
	_, err = tx.ExecContext(ctx, `INSERT INTO photo_folder_reconciliation_item(run_id,library_id,relative_path,observed,disposition,outcome_state,size_bytes,source_modified_at,sha256,asset_id)
SELECT ?,loc.library_id,loc.relative_path,0,'missing','missing',a.size_bytes,loc.source_modified_at,a.sha256,loc.asset_id FROM photo_asset_location loc JOIN photo_asset a ON a.id=loc.asset_id AND a.library_id=loc.library_id
WHERE loc.library_id=? AND loc.source_folder_id=? AND NOT EXISTS(SELECT 1 FROM photo_folder_reconciliation_item i WHERE i.run_id=? AND i.relative_path=loc.relative_path)`, runID, libraryID, folderID, runID)
	if err != nil {
		return FolderReconciliationRun{}, err
	}
	// A move candidate is recorded only for a one-to-one digest match.
	_, err = tx.ExecContext(ctx, `UPDATE photo_folder_reconciliation_item SET outcome_state='move_candidate',related_path=(SELECT dest.relative_path FROM photo_folder_reconciliation_item dest WHERE dest.run_id=photo_folder_reconciliation_item.run_id AND dest.observed=1 AND dest.disposition='importable' AND dest.sha256=photo_folder_reconciliation_item.sha256 AND dest.outcome_state='added' LIMIT 1)
WHERE run_id=? AND outcome_state='missing' AND sha256<>'' AND (SELECT COUNT(*) FROM photo_folder_reconciliation_item d WHERE d.run_id=photo_folder_reconciliation_item.run_id AND d.observed=1 AND d.disposition='importable' AND d.sha256=photo_folder_reconciliation_item.sha256 AND d.outcome_state='added')=1
AND (SELECT COUNT(*) FROM photo_folder_reconciliation_item s WHERE s.run_id=photo_folder_reconciliation_item.run_id AND s.observed=0 AND s.outcome_state='missing' AND s.sha256=photo_folder_reconciliation_item.sha256)=1`, runID)
	if err != nil {
		return FolderReconciliationRun{}, err
	}
	_, err = tx.ExecContext(ctx, `UPDATE photo_folder_reconciliation_item SET outcome_state='move_candidate',related_path=(SELECT src.relative_path FROM photo_folder_reconciliation_item src WHERE src.run_id=photo_folder_reconciliation_item.run_id AND src.outcome_state='move_candidate' AND src.related_path=photo_folder_reconciliation_item.relative_path LIMIT 1),asset_id=(SELECT src.asset_id FROM photo_folder_reconciliation_item src WHERE src.run_id=photo_folder_reconciliation_item.run_id AND src.outcome_state='move_candidate' AND src.related_path=photo_folder_reconciliation_item.relative_path LIMIT 1)
WHERE run_id=? AND observed=1 AND disposition='importable' AND outcome_state='added' AND sha256<>'' AND (SELECT COUNT(*) FROM photo_folder_reconciliation_item s WHERE s.run_id=photo_folder_reconciliation_item.run_id AND s.observed=0 AND s.outcome_state='move_candidate' AND s.related_path=photo_folder_reconciliation_item.relative_path)=1`, runID)
	if err != nil {
		return FolderReconciliationRun{}, err
	}
	_, err = tx.ExecContext(ctx, `UPDATE photo_folder_reconciliation SET status='completed',lease_expires_at='',updated_at=?,completed_at=?,
added_count=(SELECT COUNT(*) FROM photo_folder_reconciliation_item WHERE run_id=? AND outcome_state='added'),
changed_count=(SELECT COUNT(*) FROM photo_folder_reconciliation_item WHERE run_id=? AND outcome_state='changed'),
unchanged_count=(SELECT COUNT(*) FROM photo_folder_reconciliation_item WHERE run_id=? AND outcome_state='unchanged'),
excluded_count=(SELECT COUNT(*) FROM photo_folder_reconciliation_item WHERE run_id=? AND outcome_state='excluded'),
unsupported_count=(SELECT COUNT(*) FROM photo_folder_reconciliation_item WHERE run_id=? AND outcome_state='unsupported'),
missing_count=(SELECT COUNT(*) FROM photo_folder_reconciliation_item WHERE run_id=? AND outcome_state='missing'),
move_candidate_count=(SELECT COUNT(*)/2 FROM photo_folder_reconciliation_item WHERE run_id=? AND outcome_state='move_candidate')
WHERE id=? AND library_id=?`, now.Format(timestampFormat), now.Format(timestampFormat), runID, runID, runID, runID, runID, runID, runID, runID, libraryID)
	if err != nil {
		return FolderReconciliationRun{}, err
	}
	if err = recordLibraryAudit(ctx, tx, libraryID, "folder_reconciliation_completed", folderID, runID, observed, "completed"); err != nil {
		return FolderReconciliationRun{}, err
	}
	if err = tx.Commit(); err != nil {
		return FolderReconciliationRun{}, err
	}
	return r.getFolderReconciliation(ctx, ownerKey, libraryID, folderID, runID)
}

func (r *SQLRepository) ListFolderReconciliations(ctx context.Context, ownerKey, libraryID, folderID string, limit int, cursor string) ([]FolderReconciliationRun, string, error) {
	if strings.TrimSpace(ownerKey) == "" || libraryID == "" || folderID == "" {
		return nil, "", ErrInvalid
	}
	if limit <= 0 {
		limit = 50
	}
	if limit > maxPageSize {
		limit = maxPageSize
	}
	anchor := reconciliationCursor{}
	if cursor != "" {
		raw, e := base64.RawURLEncoding.DecodeString(cursor)
		if e != nil || len(raw) > 2048 || json.Unmarshal(raw, &anchor) != nil || anchor.CreatedAt == "" || anchor.ID == "" {
			return nil, "", ErrInvalidCursor
		}
	}
	rows, err := r.db.QueryContext(ctx, `SELECT r.id,r.library_id,r.source_folder_id,r.source_folder_label,r.status,r.failure_code,r.expected_item_count,r.added_count,r.changed_count,r.unchanged_count,r.excluded_count,r.unsupported_count,r.missing_count,r.move_candidate_count,r.created_at,r.updated_at,r.completed_at,r.lease_expires_at
FROM photo_folder_reconciliation r JOIN photo_library l ON l.id=r.library_id WHERE l.owner_key=? AND r.library_id=? AND r.source_folder_id=? AND (?='' OR r.created_at<? OR (r.created_at=? AND r.id<?)) ORDER BY r.created_at DESC,r.id DESC LIMIT ?`, ownerKey, libraryID, folderID, anchor.CreatedAt, anchor.CreatedAt, anchor.CreatedAt, anchor.ID, limit+1)
	if err != nil {
		return nil, "", err
	}
	defer rows.Close()
	runs := make([]FolderReconciliationRun, 0, limit+1)
	for rows.Next() {
		var run FolderReconciliationRun
		var created, updated, completed, expiry string
		if err = rows.Scan(&run.ID, &run.LibraryID, &run.SourceFolderID, &run.SourceFolderLabel, &run.Status, &run.FailureCode, &run.ExpectedItemCount, &run.AddedCount, &run.ChangedCount, &run.UnchangedCount, &run.ExcludedCount, &run.UnsupportedCount, &run.MissingCount, &run.MoveCandidateCount, &created, &updated, &completed, &expiry); err != nil {
			return nil, "", err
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
		runs = append(runs, run)
	}
	if err = rows.Err(); err != nil {
		return nil, "", err
	}
	next := ""
	if len(runs) > limit {
		runs = runs[:limit]
		b, _ := json.Marshal(reconciliationCursor{CreatedAt: runs[len(runs)-1].CreatedAt.UTC().Format(timestampFormat), ID: runs[len(runs)-1].ID})
		next = base64.RawURLEncoding.EncodeToString(b)
	}
	return runs, next, nil
}

func (r *SQLRepository) ListFolderReconciliationItems(ctx context.Context, ownerKey, libraryID, folderID, runID string, limit int, cursor string) ([]FolderReconciliationItem, string, error) {
	if strings.TrimSpace(ownerKey) == "" || libraryID == "" || folderID == "" || runID == "" {
		return nil, "", ErrInvalid
	}
	if limit <= 0 {
		limit = 100
	}
	if limit > maxPageSize {
		limit = maxPageSize
	}
	anchor := ""
	if cursor != "" {
		raw, e := base64.RawURLEncoding.DecodeString(cursor)
		if e != nil || len(raw) > 2048 {
			return nil, "", ErrInvalidCursor
		}
		anchor = string(raw)
		p, e := NormalizeRelativePath(anchor)
		if e != nil || p != anchor {
			return nil, "", ErrInvalidCursor
		}
	}
	rows, err := r.db.QueryContext(ctx, `SELECT i.run_id,i.relative_path,i.observed,i.disposition,i.outcome_state,
CASE WHEN i.observed=1 AND i.outcome_state='move_candidate' AND i.asset_id<>''
  AND EXISTS(SELECT 1 FROM photo_asset_location dest WHERE dest.library_id=i.library_id AND dest.source_folder_id=r.source_folder_id AND dest.relative_path=i.relative_path AND dest.asset_id=i.asset_id)
  AND NOT EXISTS(SELECT 1 FROM photo_asset_location src WHERE src.library_id=i.library_id AND src.source_folder_id=r.source_folder_id AND src.relative_path=i.related_path AND src.asset_id=i.asset_id)
 THEN 1 ELSE 0 END,
i.related_path,i.size_bytes,i.source_modified_at,i.sha256,i.outcome_code,i.asset_id
FROM photo_folder_reconciliation_item i JOIN photo_folder_reconciliation r ON r.id=i.run_id AND r.library_id=i.library_id JOIN photo_library l ON l.id=r.library_id WHERE l.owner_key=? AND r.library_id=? AND r.source_folder_id=? AND r.id=? AND i.relative_path>? ORDER BY i.relative_path LIMIT ?`, ownerKey, libraryID, folderID, runID, anchor, limit+1)
	if err != nil {
		return nil, "", err
	}
	defer rows.Close()
	items := make([]FolderReconciliationItem, 0, limit+1)
	for rows.Next() {
		var item FolderReconciliationItem
		var modified string
		if err = rows.Scan(&item.RunID, &item.RelativePath, &item.Observed, &item.Disposition, &item.OutcomeState, &item.Relinked, &item.RelatedPath, &item.SizeBytes, &modified, &item.SHA256, &item.OutcomeCode, &item.AssetID); err != nil {
			return nil, "", err
		}
		if modified != "" {
			item.SourceModifiedAt = parseTime(modified)
		}
		items = append(items, item)
	}
	if err = rows.Err(); err != nil {
		return nil, "", err
	}
	next := ""
	if len(items) > limit {
		items = items[:limit]
		next = base64.RawURLEncoding.EncodeToString([]byte(items[len(items)-1].RelativePath))
	}
	return items, next, nil
}

func (r *SQLRepository) getFolderReconciliation(ctx context.Context, ownerKey, libraryID, folderID, runID string) (FolderReconciliationRun, error) {
	var run FolderReconciliationRun
	var created, updated, completed, expiry string
	err := r.db.QueryRowContext(ctx, `SELECT r.id,r.library_id,r.source_folder_id,r.source_folder_label,r.status,r.failure_code,r.expected_item_count,r.added_count,r.changed_count,r.unchanged_count,r.excluded_count,r.unsupported_count,r.missing_count,r.move_candidate_count,r.created_at,r.updated_at,r.completed_at,r.lease_expires_at FROM photo_folder_reconciliation r JOIN photo_library l ON l.id=r.library_id WHERE l.owner_key=? AND r.library_id=? AND r.source_folder_id=? AND r.id=?`, ownerKey, libraryID, folderID, runID).Scan(&run.ID, &run.LibraryID, &run.SourceFolderID, &run.SourceFolderLabel, &run.Status, &run.FailureCode, &run.ExpectedItemCount, &run.AddedCount, &run.ChangedCount, &run.UnchangedCount, &run.ExcludedCount, &run.MissingCount, &run.MoveCandidateCount, &created, &updated, &completed, &expiry)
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
