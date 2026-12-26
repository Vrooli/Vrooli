package library

import (
	"context"
	"database/sql"
	"strings"
	"time"
	"unicode/utf8"
)

type importRepairCursor struct {
	UpdatedAt    string `json:"updated_at"`
	RunID        string `json:"run_id"`
	RelativePath string `json:"relative_path"`
	Kind         string `json:"kind"`
}

func (c importRepairCursor) valid() bool {
	return c.RunID != "" && canonicalFolderPath(c.RelativePath) && (c.Kind == "import" || c.Kind == "category") && validFolderTimestamp(c.UpdatedAt)
}

func (r *SQLRepository) ListImportRepairQueue(ctx context.Context, owner, lib string, limit int, cursor string) ([]ImportRepairItem, string, error) {
	if strings.TrimSpace(owner) == "" || lib == "" {
		return nil, "", ErrInvalid
	}
	var c importRepairCursor
	if cursor != "" && (!readCatalogCursor(cursor, 2048, &c) || !c.valid()) {
		return nil, "", ErrInvalidCursor
	}
	after := func(i ImportRepairItem) string {
		return encodeCatalogCursor(importRepairCursor{folderTimestamp(i.UpdatedAt), i.RunID, i.RelativePath, i.Kind})
	}
	stamp := folderTimestamp(time.Now())
	return libraryPage(ctx, r.db, limit, 50, scanRepair, after, `
WITH repair AS (
 SELECT CASE i.state WHEN 'failed' THEN 'import' ELSE 'category' END kind,r.id run_id,`+uploadStatus+` run_status,
 r.source_folder_id,r.source_folder_label,f.removed_at IS NOT NULL removed,i.relative_path,i.size_bytes,
 CASE i.state WHEN 'failed' THEN i.outcome_code ELSE '' END code,coalesce(t.error_text,i.error_text),
 r.lease_expires_at<=? expired,coalesce(t.asset_id,''),coalesce(a.blob_ref,''),coalesce(t.state,''),coalesce(t.updated_at,i.updated_at) updated
 FROM photo_ingest_item i JOIN photo_ingest r ON r.id=i.run_id AND r.library_id=i.library_id
 JOIN photo_library l ON l.id=r.library_id
 JOIN photo_source_folder f ON f.id=r.source_folder_id AND f.library_id=r.library_id
 LEFT JOIN photo_import_category_task t ON i.state='imported' AND t.run_id=i.run_id AND t.library_id=i.library_id AND t.relative_path=i.relative_path
 LEFT JOIN photo_asset a ON a.id=t.asset_id AND a.library_id=t.library_id
 WHERE r.kind='upload' AND l.owner_key=? AND l.id=? AND
   (i.state='failed' OR (r.status='completed' AND t.state IN ('pending','running','failed')))
)
SELECT * FROM repair WHERE ?='' OR (updated,run_id)<(?,?) OR ((updated,run_id)=(?,?) AND (relative_path,kind)>(?,?))
ORDER BY updated DESC,run_id DESC,relative_path,kind`, stamp, stamp, owner, lib, c.UpdatedAt, c.UpdatedAt, c.RunID, c.UpdatedAt, c.RunID, c.RelativePath, c.Kind)
}

func scanRepair(row rowScanner) (i ImportRepairItem, err error) {
	var stamp string
	var expired bool
	err = row.Scan(&i.Kind, &i.RunID, &i.RunStatus, &i.SourceFolderID, &i.SourceFolderLabel, &i.SourceFolderRemoved, &i.RelativePath, &i.SizeBytes,
		&i.OutcomeCode, &i.Error, &expired, &i.AssetID, &i.BlobRef, &i.CategoryState, &stamp)
	if err != nil {
		return i, err
	}
	i.UpdatedAt, err = time.Parse(timestampFormat, stamp)
	if i.Kind == "category" {
		i.CanRetry = expired && i.AssetID != "" && i.BlobRef != ""
	} else {
		i.CanRetry = !i.SourceFolderRemoved && (i.OutcomeCode == "" || i.OutcomeCode == "upload_failed") &&
			(i.RunStatus == "failed" || i.RunStatus == "cancelled" || i.RunStatus == "interrupted")
	}
	return
}

func (r *SQLRepository) UpdateImportRunItem(ctx context.Context, ownerKey, libraryID, runID, leaseToken, relativePath, state, errorText string) error {
	return r.UpdateImportRunItems(ctx, ownerKey, libraryID, runID, leaseToken, []ImportRunItemUpdate{{RelativePath: relativePath, State: state, Error: errorText}})
}

func validImportRunOutcome(state, code string) bool {
	if code == "" {
		return true
	}
	switch state {
	case "skipped":
		return code == "unsupported_media" || code == "unsupported_format" || code == "excluded_by_settings"
	case "failed":
		return code == "too_large" || code == "image_dimensions_limit" || code == "invalid_image" || code == "upload_failed"
	case "imported":
		return code == "duplicate_linked"
	default:
		return false
	}
}

func (r *SQLRepository) UpdateImportRunItems(ctx context.Context, owner, lib, run, token string, updates []ImportRunItemUpdate) error {
	return r.checkpoint(ctx, owner, lib, run, token, "running", updates)
}

func (r *SQLRepository) UpdateImportCategoryTasks(ctx context.Context, owner, lib, run, token string, tasks []ImportCategoryTaskUpdate) error {
	updates := make([]ImportRunItemUpdate, len(tasks))
	for n, t := range tasks {
		updates[n] = ImportRunItemUpdate{RelativePath: t.RelativePath, State: t.State, Error: t.Error}
	}
	return r.checkpoint(ctx, owner, lib, run, token, "categories", updates)
}

func validCheckpoint(stage string, u ImportRunItemUpdate) bool {
	if !canonicalFolderPath(u.RelativePath) {
		return false
	}
	if stage == "categories" {
		return u.State == "pending" || u.State == "running" || u.State == "completed" || u.State == "failed"
	}
	return (u.State == "pending" || u.State == "imported" || u.State == "skipped" || u.State == "failed") && validImportRunOutcome(u.State, u.OutcomeCode)
}

func (r *SQLRepository) checkpoint(ctx context.Context, owner, lib, run, token, stage string, updates []ImportRunItemUpdate) error {
	if len(updates) == 0 || len(updates) > maxImportCheckpointCandidates {
		return ErrInvalid
	}
	seen := make(map[string]bool, len(updates))
	outcome := updates[0].State
	for _, u := range updates {
		if seen[u.RelativePath] || !validCheckpoint(stage, u) {
			return ErrInvalid
		}
		seen[u.RelativePath] = true
		if u.State != outcome {
			outcome = "mixed"
		}
	}
	return r.writeUpload(ctx, owner, lib, run, token, stage, func(tx *sql.Tx, stamp string) error {
		for _, u := range updates {
			if err := storeCheckpoint(ctx, tx, lib, run, stage, stamp, u); err != nil {
				return err
			}
		}
		if stage == "categories" {
			return recordLibraryAudit(ctx, tx, lib, "category_tasks_updated", run, "", len(updates), outcome)
		}
		return nil
	})
}

func storeCheckpoint(ctx context.Context, tx *sql.Tx, lib, run, stage, stamp string, u ImportRunItemUpdate) error {
	if utf8.RuneCountInString(u.Error) > 1000 {
		u.Error = string([]rune(u.Error)[:1000])
	}
	if stage == "categories" {
		return requireChange(tx.ExecContext(ctx, `UPDATE photo_import_category_task SET state=?,error_text=?,updated_at=?
WHERE run_id=? AND library_id=? AND relative_path=?`, u.State, u.Error, stamp, run, lib, u.RelativePath))
	}
	// A lost response can report failure after ImportAsset already committed.
	// That transaction owns the imported state, including duplicate links.
	return requireChange(tx.ExecContext(ctx, `UPDATE photo_ingest_item SET
 state=CASE WHEN state='imported' THEN state ELSE ? END,
 outcome_code=CASE WHEN state='imported' THEN outcome_code ELSE ? END,
 error_text=CASE WHEN state='imported' THEN error_text ELSE ? END,
 updated_at=CASE WHEN state='imported' THEN updated_at ELSE ? END
WHERE run_id=? AND library_id=? AND relative_path=?`, u.State, u.OutcomeCode, u.Error, stamp, run, lib, u.RelativePath))
}
