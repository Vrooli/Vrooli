package library

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"
)

type assetLocationCursor struct {
	AssetID  string `json:"asset_id"`
	FolderID string `json:"folder_id"`
	Path     string `json:"path"`
}

func (r *SQLRepository) ListAssetLocations(ctx context.Context, owner, lib, asset string, limit int, cursor string) ([]AssetLocation, string, error) {
	if strings.TrimSpace(owner) == "" || strings.TrimSpace(lib) == "" || strings.TrimSpace(asset) == "" {
		return nil, "", ErrInvalid
	}
	if err := r.requireOwnedAsset(ctx, owner, lib, asset); err != nil {
		return nil, "", err
	}
	var c assetLocationCursor
	if cursor != "" && (!readCatalogCursor(cursor, 2048, &c) || c.AssetID != asset || c.FolderID == "" || !canonicalFolderPath(c.Path)) {
		return nil, "", ErrInvalidCursor
	}
	after := func(i AssetLocation) string {
		return encodeCatalogCursor(assetLocationCursor{asset, i.SourceFolderID, i.RelativePath})
	}
	return libraryPage(ctx, r.db, limit, 100, scanLocation, after, `
SELECT f.id,f.label,f.removed_at IS NOT NULL,loc.relative_path,loc.source_modified_at,loc.imported_at
FROM photo_asset_location loc
JOIN photo_source_folder f ON f.id=loc.source_folder_id AND f.library_id=loc.library_id
JOIN photo_library l ON l.id=loc.library_id
WHERE l.owner_key=? AND l.id=? AND loc.asset_id=? AND (f.id,loc.relative_path)>(?,?)
ORDER BY f.id,loc.relative_path`, owner, lib, asset, c.FolderID, c.Path)
}

func scanLocation(row rowScanner) (item AssetLocation, err error) {
	var stamp string
	err = row.Scan(&item.SourceFolderID, &item.SourceFolderLabel, &item.SourceFolderRemoved, &item.RelativePath, &item.SourceModifiedAt, &stamp)
	if err == nil {
		item.ImportedAt, err = time.Parse(timestampFormat, stamp)
	}
	return
}

func (r *SQLRepository) requireSourceFolder(ctx context.Context, owner, lib, folder string, includeRemoved bool) error {
	if strings.TrimSpace(owner) == "" || strings.TrimSpace(lib) == "" || strings.TrimSpace(folder) == "" {
		return ErrInvalid
	}
	var exists int
	err := r.db.QueryRowContext(ctx, `SELECT 1 FROM photo_source_folder f JOIN photo_library l ON l.id=f.library_id
WHERE f.id=? AND l.id=? AND l.owner_key=? AND (? OR f.removed_at IS NULL)`, folder, lib, owner, includeRemoved).Scan(&exists)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	return err
}

// A path is safe to skip only if its digest matches the retained bytes.
// Clients without a digest must re-send even when size and time match.
func (r *SQLRepository) FindUnimportedPaths(ctx context.Context, owner, lib, folder string, candidates []ImportCandidate) ([]string, error) {
	batch, err := uploadBatch(candidates, maxPhotoAssetBytes, true)
	if err != nil {
		return nil, err
	}
	if err = r.requireSourceFolder(ctx, owner, lib, folder, false); err != nil {
		return nil, err
	}
	scan := func(row rowScanner) (path string, err error) { err = row.Scan(&path); return }
	return libraryRows(ctx, r.db, scan, incomingFiles+`
SELECT path FROM incoming i WHERE digest='' OR NOT EXISTS (
 SELECT 1 FROM photo_asset_location loc JOIN photo_asset a ON a.id=loc.asset_id AND a.library_id=loc.library_id
 WHERE loc.library_id=? AND loc.source_folder_id=? AND loc.relative_path=i.path
 AND loc.source_modified_at=i.modified AND a.size_bytes=i.size AND a.sha256=i.digest)
ORDER BY ordinal`, batch, lib, folder)
}

// Removed folders still carry provenance until the user reattaches them.
func (r *SQLRepository) ListSourceFolderLocations(ctx context.Context, owner, lib, folder string, limit int, cursor string) ([]SourceFolderLocation, string, error) {
	if err := r.requireSourceFolder(ctx, owner, lib, folder, true); err != nil {
		return nil, "", err
	}
	anchor, err := readPathCursor(cursor)
	if err != nil {
		return nil, "", err
	}
	scan := func(row rowScanner) (i SourceFolderLocation, err error) {
		err = row.Scan(&i.RelativePath, &i.SizeBytes, &i.SourceModifiedAt, &i.SHA256)
		return
	}
	after := func(i SourceFolderLocation) string { return pathCursor(i.RelativePath) }
	return libraryPage(ctx, r.db, limit, 100, scan, after, `
SELECT loc.relative_path,a.size_bytes,loc.source_modified_at,a.sha256 FROM photo_asset_location loc
JOIN photo_asset a ON a.id=loc.asset_id AND a.library_id=loc.library_id
WHERE loc.source_folder_id=? AND loc.library_id=? AND loc.relative_path>? ORDER BY loc.relative_path`, folder, lib, anchor)
}

func validRelink(input RelinkSourceFolderLocationRequest) bool {
	return validFileDigest(input.SHA256) && input.SizeBytes > 0 && !input.SourceModifiedAt.IsZero() &&
		canonicalFolderPath(input.FromRelativePath) && canonicalFolderPath(input.ToRelativePath) && input.FromRelativePath != input.ToRelativePath
}

func (r *SQLRepository) RelinkSourceFolderLocation(ctx context.Context, owner, lib, folder string, input RelinkSourceFolderLocationRequest) error {
	if folder == "" || !validRelink(input) {
		return ErrInvalid
	}
	from, to := input.FromRelativePath, input.ToRelativePath
	return r.writeLibrary(ctx, owner, lib, func(tx *sql.Tx) error {
		var asset, digest string
		var size int64
		err := tx.QueryRowContext(ctx, `SELECT a.id,a.sha256,a.size_bytes FROM photo_asset_location loc
JOIN photo_source_folder f ON loc.source_folder_id=f.id AND loc.library_id=f.library_id
JOIN photo_asset a ON a.id=loc.asset_id AND a.library_id=loc.library_id
WHERE loc.library_id=? AND f.id=? AND f.removed_at IS NULL AND loc.relative_path=?`, lib, folder, from).Scan(&asset, &digest, &size)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if digest != input.SHA256 || size != input.SizeBytes {
			return ErrInvalid
		}
		// The unique destination constraint rejects a collision without
		// displacing another photo.
		n, err := changedRows(tx.ExecContext(ctx, `UPDATE OR IGNORE photo_asset_location SET relative_path=?,source_modified_at=?
WHERE library_id=? AND source_folder_id=? AND relative_path=? AND asset_id=?`, to, folderTimestamp(input.SourceModifiedAt), lib, folder, from, asset))
		if err != nil {
			return err
		}
		if n != 1 {
			return ErrSourcePathExists
		}
		return commitRelink(ctx, tx, lib, folder, asset, from, to)
	})
}

// A linked original can follow a confirmed rename under its existing root
// when its catalog name is the real relative path. OpenLinked still validates
// every read against the stored digest. Copies and other roots do not move.
func commitRelink(ctx context.Context, tx *sql.Tx, lib, folder, asset, from, to string) error {
	_, err := tx.ExecContext(ctx, `UPDATE photo_asset AS a SET original_path=?
WHERE a.id=? AND a.library_id=? AND a.original_path=? AND a.blob_ref GLOB 'linked/*'
AND EXISTS(SELECT 1 FROM photo_ingest j WHERE j.library_id=a.library_id AND j.source_folder_id=?
 AND j.source<>'' AND a.blob_ref='linked/'||j.source||'/'||a.sha256)`, to, asset, lib, from, folder)
	if err != nil {
		return err
	}
	return recordLibraryAudit(ctx, tx, lib, "source_location_relinked", asset, folder, 1, "same_content")
}
