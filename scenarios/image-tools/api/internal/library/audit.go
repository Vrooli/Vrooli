package library

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
)

type auditEventCursor struct {
	OccurredAt string `json:"occurred_at"`
	ID         string `json:"id"`
}

func recordLibraryAudit(ctx context.Context, tx SQLExecutor, libraryID, eventType, targetID, relatedID string, quantity int, outcome string) error {
	if libraryID == "" || eventType == "" || quantity < 0 {
		return ErrInvalid
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO photo_library_audit_event(id,library_id,event_type,target_id,related_id,quantity,outcome,occurred_at)
VALUES(?,?,?,?,?,?,?,?)`, uuid.NewString(), libraryID, eventType, targetID, relatedID, quantity, outcome, time.Now().UTC().Format(timestampFormat))
	if err != nil {
		return fmt.Errorf("photo library: record photo library audit event: %w", err)
	}
	return nil
}

func (r *SQLRepository) ListAuditEvents(ctx context.Context, ownerKey, libraryID string, limit int, cursor string) ([]AuditEvent, string, error) {
	if strings.TrimSpace(ownerKey) == "" || strings.TrimSpace(libraryID) == "" {
		return nil, "", ErrInvalid
	}
	var pos auditEventCursor
	if cursor != "" && (!readCatalogCursor(cursor, 2048, &pos) || pos.ID == "" || !validFolderTimestamp(pos.OccurredAt)) {
		return nil, "", ErrInvalidCursor
	}
	after := func(last AuditEvent) string {
		return encodeCatalogCursor(auditEventCursor{folderTimestamp(last.OccurredAt), last.ID})
	}
	query := `SELECT e.id,e.library_id,e.event_type,e.target_id,e.related_id,e.quantity,e.outcome,e.occurred_at
FROM photo_library_audit_event e JOIN photo_library l ON l.id=e.library_id
WHERE l.id=? AND l.owner_key=?`
	args := []any{libraryID, ownerKey}
	if cursor != "" {
		query += " AND (e.occurred_at,e.id)<(?,?)"
		args = append(args, pos.OccurredAt, pos.ID)
	}
	return libraryPage(ctx, r.db, limit, 100, scanAuditEvent, after, query+" ORDER BY e.occurred_at DESC,e.id DESC", args...)
}

func scanAuditEvent(row rowScanner) (item AuditEvent, err error) {
	var occurredAt string
	err = row.Scan(&item.ID, &item.LibraryID, &item.EventType, &item.TargetID, &item.RelatedID, &item.Quantity, &item.Outcome, &occurredAt)
	if err == nil {
		item.OccurredAt, err = time.Parse(timestampFormat, occurredAt)
	}
	return
}

func (r *SQLRepository) RecordExportRequest(ctx context.Context, owner, lib string, count int) error {
	if count < 1 || count > maxBatchAssetCount {
		return ErrInvalid
	}
	return r.writeLibrary(ctx, owner, lib, func(tx *sql.Tx) error {
		return recordLibraryAudit(ctx, tx, lib, "photo_export_requested", "", "", count, "zip")
	})
}
