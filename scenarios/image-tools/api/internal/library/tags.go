package library

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"golang.org/x/text/unicode/norm"
)

type userTagCatalogCursor struct {
	AfterLabel string `json:"after_label"`
	AfterID    string `json:"after_id"`
	LibraryID  string `json:"library_id"`
	Query      string `json:"query"`
}

func (r *SQLRepository) ListAssetTags(ctx context.Context, ownerKey, libraryID, assetID string) ([]Tag, error) {
	if err := r.requireOwnedAsset(ctx, ownerKey, libraryID, assetID); err != nil {
		return nil, err
	}
	return libraryRows(ctx, r.read, scanAssetTag, `SELECT t.id,t.library_id,t.label,at.assignment_source,at.review_state,at.confidence,at.created_at,at.removed_at
FROM photo_asset_tag at
JOIN photo_tag t ON t.id=at.tag_id AND t.library_id=at.library_id
WHERE at.library_id=? AND at.asset_id=?
ORDER BY at.assignment_source,t.normalized_label`, libraryID, assetID)
}

func scanAssetTag(row rowScanner) (Tag, error) {
	var tag Tag
	var created string
	var removed sql.NullString
	err := row.Scan(&tag.ID, &tag.LibraryID, &tag.Label, &tag.AssignmentSource, &tag.ReviewState, &tag.Confidence, &created, &removed)
	if err != nil {
		return tag, err
	}
	if tag.CreatedAt, err = time.Parse(timestampFormat, created); err != nil {
		return tag, err
	}
	if removed.Valid {
		t, err := time.Parse(timestampFormat, removed.String)
		if err != nil {
			return tag, err
		}
		tag.RemovedAt = &t
	}
	return tag, nil
}

func tagCursor(raw, library, query string) (userTagCatalogCursor, error) {
	var cursor userTagCatalogCursor
	if raw == "" {
		return cursor, nil
	}
	if !readCatalogCursor(raw, 2048, &cursor) || cursor.AfterLabel == "" || cursor.AfterID == "" || cursor.LibraryID != library || cursor.Query != query {
		return cursor, ErrInvalidCursor
	}
	return cursor, nil
}

func scanTagSummary(row rowScanner) (UserTagSummary, error) {
	var item UserTagSummary
	var created string
	err := row.Scan(&item.ID, &item.LibraryID, &item.Label, &created, &item.ActiveUserAssignments, &item.RemovedUserAssignments,
		&item.SuggestedModelAssignments, &item.AcceptedModelAssignments, &item.RejectedModelAssignments)
	if err != nil {
		return item, err
	}
	item.CreatedAt, err = time.Parse(timestampFormat, created)
	return item, err
}

func (r *SQLRepository) ListUserTagCatalog(ctx context.Context, owner, library, query string, limit int, cursor string) ([]UserTagSummary, string, error) {
	owner = strings.TrimSpace(owner)
	query = norm.NFC.String(strings.TrimSpace(query))
	if owner == "" || library == "" || strings.IndexByte(query, 0) >= 0 || !utf8.ValidString(query) || utf8.RuneCountInString(query) > maxSearchQueryRunes {
		return nil, "", ErrInvalid
	}
	search := transferLabelKey(query)
	anchor, err := tagCursor(cursor, library, search)
	if err != nil {
		return nil, "", err
	}
	next := func(last UserTagSummary) string {
		return encodeCatalogCursor(userTagCatalogCursor{AfterLabel: transferLabelKey(last.Label), AfterID: last.ID, LibraryID: library, Query: search})
	}
	return libraryPage(ctx, r.read, limit, 50, scanTagSummary, next, `SELECT t.id,t.library_id,t.label,t.created_at,
 COUNT(*) FILTER (WHERE at.assignment_source='user' AND at.removed_at IS NULL),
 COUNT(*) FILTER (WHERE at.assignment_source='user' AND at.removed_at IS NOT NULL),
 COUNT(*) FILTER (WHERE at.assignment_source='model' AND at.review_state='suggested'),
 COUNT(*) FILTER (WHERE at.assignment_source='model' AND at.review_state='accepted'),
 COUNT(*) FILTER (WHERE at.assignment_source='model' AND at.review_state='rejected')
 FROM photo_tag t JOIN photo_library l ON l.id=t.library_id
 LEFT JOIN photo_asset_tag at ON at.library_id=t.library_id AND at.tag_id=t.id
 WHERE l.id=? AND l.owner_key=? AND (?='' OR INSTR(t.normalized_label,?)>0)
 AND (t.normalized_label,t.id)>(?,?) GROUP BY t.id,t.library_id,t.label,t.created_at,t.normalized_label
 ORDER BY t.normalized_label,t.id`, library, owner, search, search, anchor.AfterLabel, anchor.AfterID)
}

func tagIDByLabel(ctx context.Context, tx SQLExecutor, library, key string) (string, error) {
	var id string
	err := tx.QueryRowContext(ctx, `SELECT id FROM photo_tag WHERE library_id=? AND normalized_label=?`, library, key).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	}
	return id, err
}

func ensureTag(ctx context.Context, tx SQLExecutor, library string, label catalogLabel, created string) (string, error) {
	_, err := tx.ExecContext(ctx, `INSERT INTO photo_tag(id,library_id,label,normalized_label,created_at)
  VALUES(?,?,?,?,?) ON CONFLICT(library_id,normalized_label) DO NOTHING`, uuid.NewString(), library, label.text, label.key, created)
	if err != nil {
		return "", fmt.Errorf("photo library: create tag: %w", err)
	}
	return tagIDByLabel(ctx, tx, library, label.key)
}

// Folder defaults and interactive edits use the same upsert after ownership
// has been established on the transaction that creates the assignments.
func assignPhotoTag(ctx context.Context, tx SQLExecutor, owner, library, asset, label, created string) (string, error) {
	name, err := parseCatalogLabel(label)
	if err != nil {
		return "", err
	}
	var ids string
	err = tx.QueryRowContext(ctx, `SELECT json_array(a.id) FROM photo_asset a JOIN photo_library l ON l.id=a.library_id
  WHERE a.id=? AND a.library_id=? AND l.owner_key=?`, asset, library, owner).Scan(&ids)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	}
	if err != nil {
		return "", err
	}
	return upsertUserTag(ctx, tx, library, ids, name, created)
}

func upsertUserTag(ctx context.Context, tx SQLExecutor, library, ids string, name catalogLabel, created string) (string, error) {
	id, err := ensureTag(ctx, tx, library, name, created)
	if err != nil {
		return "", err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO photo_asset_tag(library_id,asset_id,tag_id,assignment_source,confidence,model_id,review_state,created_at)
  SELECT ?,value,?,'user',1.0,'','accepted',? FROM json_each(?) WHERE true
  ON CONFLICT(asset_id,tag_id,assignment_source) DO UPDATE SET review_state='accepted',removed_at=NULL`, library, id, created, ids)
	return id, err
}

// Rename only user-authored assignments. When two tags are merged, the user
// still sees a tag if either assignment was active. Keep all model evidence
// on the original label, including rejected suggestions.
func (r *SQLRepository) RenameUserTag(ctx context.Context, owner, library, oldLabel, newLabel string) (int, error) {
	old, err := parseCatalogLabel(oldLabel)
	if err != nil {
		return 0, err
	}
	next, err := parseCatalogLabel(newLabel)
	if err != nil || old.key == next.key {
		return 0, ErrInvalid
	}
	return withLibraryTx(ctx, r, owner, library, func(tx *sql.Tx) (int, error) {
		from, err := tagIDByLabel(ctx, tx, library, old.key)
		if err != nil {
			return 0, err
		}
		now := time.Now().UTC().Format(timestampFormat)
		to, err := ensureTag(ctx, tx, library, next, now)
		if err != nil {
			return 0, err
		}
		count, err := moveUserTag(ctx, tx, library, from, to, now)
		if err != nil {
			return 0, err
		}
		return count, recordLibraryAudit(ctx, tx, library, "user_tag_renamed", from, to, count, "")
	})
}

func moveUserTag(ctx context.Context, tx *sql.Tx, library, from, to, created string) (int, error) {
	_, err := tx.ExecContext(ctx, `INSERT INTO photo_asset_tag(library_id,asset_id,tag_id,assignment_source,confidence,model_id,review_state,created_at,removed_at)
  SELECT library_id,asset_id,?,'user',1.0,'','accepted',?,removed_at
  FROM photo_asset_tag WHERE library_id=? AND tag_id=? AND assignment_source='user'
  ON CONFLICT(asset_id,tag_id,assignment_source) DO UPDATE SET review_state='accepted',
  removed_at=CASE WHEN excluded.removed_at IS NULL THEN NULL ELSE photo_asset_tag.removed_at END`, to, created, library, from)
	if err != nil {
		return 0, fmt.Errorf("photo library: move user tag: %w", err)
	}
	count, err := changedRows(tx.ExecContext(ctx, `DELETE FROM photo_asset_tag WHERE library_id=? AND tag_id=? AND assignment_source='user'`, library, from))
	if err != nil {
		return 0, err
	}
	if count == 0 {
		return 0, ErrNotFound
	}
	_, err = tx.ExecContext(ctx, `DELETE FROM photo_tag WHERE library_id=? AND id=?
  AND NOT EXISTS(SELECT 1 FROM photo_asset_tag WHERE library_id=? AND tag_id=?)`, library, from, library, from)
	return count, err
}
