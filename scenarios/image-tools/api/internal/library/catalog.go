package library

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strings"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

// All user names retain their display case but share a canonical lookup key.
type catalogLabel struct{ text, key string }

func parseCatalogLabel(raw string) (catalogLabel, error) {
	text := norm.NFC.String(strings.TrimSpace(raw))
	if !validTransferLabel(text, 64) {
		return catalogLabel{}, ErrInvalid
	}
	return catalogLabel{text, transferLabelKey(text)}, nil
}

// A single-photo request names its target in history. A batch records its
// count, even when the user selected only one photo.
type catalogPhotos struct {
	ids    []string
	target string
}

func onePhoto(id string) catalogPhotos { return catalogPhotos{ids: []string{id}, target: id} }

func photoBatch(ids []string) catalogPhotos { return catalogPhotos{ids: ids} }

func validateBatchAssetIDs(ownerKey, libraryID string, ids []string) error {
	if strings.TrimSpace(ownerKey) == "" || strings.TrimSpace(libraryID) == "" || len(ids) == 0 || len(ids) > maxBatchAssetCount {
		return ErrInvalid
	}
	seen := make(map[string]bool, len(ids))
	for _, id := range ids {
		if id == "" || strings.TrimSpace(id) != id || !utf8.ValidString(id) || seen[id] {
			return ErrInvalid
		}
		seen[id] = true
	}
	return nil
}

// Bind the same bounded selection to every statement. json_each preserves
// input order for inserts and avoids constructing a different SQL string for
// every selection size. Validate all members before the first mutation.
func withCatalogPhotos[T any](ctx context.Context, r *SQLRepository, owner, library string, photos catalogPhotos, apply func(*sql.Tx, string) (T, error)) (T, error) {
	var zero T
	if err := validateBatchAssetIDs(owner, library, photos.ids); err != nil {
		return zero, err
	}
	ids, err := json.Marshal(photos.ids)
	if err != nil {
		return zero, err
	}
	return withLibraryTx(ctx, r, owner, library, func(tx *sql.Tx) (T, error) {
		var owned int
		err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM photo_asset WHERE library_id=? AND id IN (SELECT value FROM json_each(?))`, library, string(ids)).Scan(&owned)
		if err != nil {
			return zero, fmt.Errorf("photo library: verify selected photos: %w", err)
		}
		if owned != len(photos.ids) {
			return zero, ErrNotFound
		}
		return apply(tx, string(ids))
	})
}

func changedRows(result sql.Result, err error) (int, error) {
	if err != nil {
		return 0, err
	}
	count, err := result.RowsAffected()
	return int(count), err
}

func requireChange(result sql.Result, err error) error {
	count, err := changedRows(result, err)
	if err != nil {
		return err
	}
	if count == 0 {
		return ErrNotFound
	}
	return nil
}

// Gallery positions may include a file path, tag positions only a label. Keep
// each endpoint's wire limit while checking length before allocating bytes.
type catalogCursor interface {
	assetCursor | tidyCursor | userTagCatalogCursor | auditEventCursor | assetLocationCursor | reconciliationCursor | importRepairCursor |
		dataExportRunCursor | dataExportItemCursor | dataExportRecordCursor | photoDataImportRunCursor
}

func readCatalogCursor[T catalogCursor](raw string, limit int, position *T) bool {
	if len(raw) > limit {
		return false
	}
	data, err := base64.RawURLEncoding.DecodeString(raw)
	return err == nil && json.Unmarshal(data, position) == nil
}

func encodeCatalogCursor[T catalogCursor](position T) string {
	data, _ := json.Marshal(position) // Cursor fields are strings and integers.
	return base64.RawURLEncoding.EncodeToString(data)
}
