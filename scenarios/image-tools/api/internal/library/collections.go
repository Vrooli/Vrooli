package library

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
)

func scanSavedSearch(row rowScanner) (SavedSearch, error) {
	var item SavedSearch
	var reviews, structure, created, updated string
	if err := row.Scan(&item.ID, &item.LibraryID, &item.Label, &item.Query, &item.Sort, &item.SubjectID, &reviews, &structure, &created, &updated); err != nil {
		return item, err
	}
	if err := json.Unmarshal([]byte(reviews), &item.ReviewFilters); err != nil {
		return item, err
	}
	if err := json.Unmarshal([]byte(structure), &item.StructuralFilters); err != nil {
		return item, err
	}
	var err error
	if item.StructuralFilters, err = normalizeStructuralAssetFilter(item.StructuralFilters); err != nil {
		return item, err
	}
	if item.CreatedAt, err = time.Parse(timestampFormat, created); err != nil {
		return item, err
	}
	item.UpdatedAt, err = time.Parse(timestampFormat, updated)
	return item, err
}

func (r *SQLRepository) ListSavedSearches(ctx context.Context, owner, library string) ([]SavedSearch, error) {
	if strings.TrimSpace(owner) == "" || strings.TrimSpace(library) == "" {
		return nil, ErrInvalid
	}
	return libraryRows(ctx, r.read, scanSavedSearch, `SELECT s.id,s.library_id,s.label,s.query_text,s.sort_order,COALESCE(s.subject_id,''),s.review_filters_json,s.structural_filters_json,s.created_at,s.updated_at
 FROM photo_saved_search s JOIN photo_library l ON l.id=s.library_id
 WHERE l.owner_key=? AND l.id=? ORDER BY s.label,s.id`, owner, library)
}

func insertedCollection(result sql.Result, err error) error {
	count, err := changedRows(result, err)
	if err != nil {
		return err
	}
	if count == 0 {
		return ErrAlreadyExists
	}
	return nil
}

func (r *SQLRepository) DeleteSavedSearch(ctx context.Context, owner, library, id string) error {
	if strings.TrimSpace(id) == "" {
		return ErrInvalid
	}
	return r.writeLibrary(ctx, owner, library, func(tx *sql.Tx) error {
		return requireChange(tx.ExecContext(ctx, `DELETE FROM photo_saved_search WHERE library_id=? AND id=?`, library, id))
	})
}

func (r *SQLRepository) ListAlbums(ctx context.Context, ownerKey, libraryID string) ([]Album, error) {
	if strings.TrimSpace(ownerKey) == "" || strings.TrimSpace(libraryID) == "" {
		return nil, ErrInvalid
	}
	// The owner sees the count of all non-private members. Neither owner nor
	// guest sees a covered image on the album tile. Guests also skip empty albums.
	const members = ` FROM photo_album_asset aa JOIN photo_asset p ON p.id=aa.asset_id
  WHERE aa.album_id=a.id AND aa.library_id=a.library_id AND p.lifecycle_state='active' AND p.private=0`
	const query = `SELECT a.id,a.library_id,a.label,
  (SELECT COUNT(*)` + members + ` AND (?=0 OR photo_cover(p.facts_json,p.private)=0)),a.created_at,a.updated_at,
  COALESCE((SELECT p.id` + members + ` AND photo_cover(p.facts_json,p.private)=0 ORDER BY aa.added_at DESC,aa.rowid DESC LIMIT 1),'')
  FROM photo_album a JOIN photo_library l ON l.id=a.library_id
  WHERE l.owner_key=? AND l.id=? ORDER BY a.label_key,a.id`
	albums, err := libraryRows(ctx, r.read, scanAlbum, query, guest(ctx), ownerKey, libraryID)
	if guest(ctx) {
		albums = slices.DeleteFunc(albums, func(a Album) bool { return a.AssetCount == 0 })
	}
	return albums, err
}

func scanAlbum(row rowScanner) (Album, error) {
	var item Album
	var created, updated string
	err := row.Scan(&item.ID, &item.LibraryID, &item.Label, &item.AssetCount, &created, &updated, &item.CoverAssetID)
	if err != nil {
		return item, err
	}
	if item.CreatedAt, err = time.Parse(timestampFormat, created); err != nil {
		return item, err
	}
	item.UpdatedAt, err = time.Parse(timestampFormat, updated)
	return item, err
}

func (r *SQLRepository) CreateAlbum(ctx context.Context, owner, library, label string) (Album, error) {
	name, err := parseCatalogLabel(label)
	if err != nil {
		return Album{}, err
	}
	return withLibraryTx(ctx, r, strings.TrimSpace(owner), library, func(tx *sql.Tx) (Album, error) {
		now := time.Now().UTC()
		item := Album{ID: uuid.NewString(), LibraryID: library, Label: name.text, CreatedAt: now, UpdatedAt: now}
		return item, insertedCollection(tx.ExecContext(ctx, `INSERT INTO photo_album(id,library_id,label,label_key,created_at,updated_at)
   VALUES(?,?,?,?,?,?) ON CONFLICT(library_id,label_key) DO NOTHING`,
			item.ID, library, name.text, name.key, now.Format(timestampFormat), now.Format(timestampFormat)))
	})
}

func (r *SQLRepository) DeleteAlbum(ctx context.Context, owner, library, id string) error {
	if id == "" {
		return ErrInvalid
	}
	return r.writeLibrary(ctx, owner, library, func(tx *sql.Tx) error {
		return requireChange(tx.ExecContext(ctx, `DELETE FROM photo_album WHERE library_id=? AND id=?`, library, id))
	})
}

func (r *SQLRepository) requireOwnedAlbum(ctx context.Context, ownerKey, libraryID, albumID string) error {
	var exists int
	err := r.db.QueryRowContext(ctx, `SELECT 1 FROM photo_album a JOIN photo_library l ON l.id=a.library_id
WHERE a.id=? AND a.library_id=? AND l.owner_key=?`, albumID, libraryID, ownerKey).Scan(&exists)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("photo library: verify album owner: %w", err)
	}
	return nil
}

func (r *SQLRepository) updateAlbumAssets(ctx context.Context, owner, library, album string, assets []string, remove bool) (int, error) {
	if album == "" {
		return 0, ErrInvalid
	}
	return withCatalogPhotos(ctx, r, owner, library, photoBatch(assets), func(tx *sql.Tx, ids string) (int, error) {
		var found bool
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM photo_album WHERE library_id=? AND id=?)`, library, album).Scan(&found); err != nil {
			return 0, err
		}
		if !found {
			return 0, ErrNotFound
		}
		if remove {
			return changedRows(tx.ExecContext(ctx, `DELETE FROM photo_album_asset
    WHERE library_id=? AND album_id=? AND asset_id IN (SELECT value FROM json_each(?))`, library, album, ids))
		}
		return changedRows(tx.ExecContext(ctx, `INSERT INTO photo_album_asset(album_id,library_id,asset_id,added_at)
    SELECT ?,?,value,? FROM json_each(?) WHERE true ON CONFLICT(album_id,asset_id) DO NOTHING`,
			album, library, time.Now().UTC().Format(timestampFormat), ids))
	})
}

func (r *SQLRepository) AddAlbumAssets(ctx context.Context, ownerKey, libraryID, albumID string, assetIDs []string) (int, error) {
	return r.updateAlbumAssets(ctx, ownerKey, libraryID, albumID, assetIDs, false)
}

func (r *SQLRepository) RemoveAlbumAssets(ctx context.Context, ownerKey, libraryID, albumID string, assetIDs []string) (int, error) {
	return r.updateAlbumAssets(ctx, ownerKey, libraryID, albumID, assetIDs, true)
}
