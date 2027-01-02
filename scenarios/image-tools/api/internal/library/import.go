package library

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
)

// ImportAsset commits the original, location, manifest checkpoint and audit
// together. The receipt comes from that same snapshot. A failing read replica
// must never turn a committed import into an apparent failure.
func (r *SQLRepository) ImportAsset(ctx context.Context, owner string, in AssetInput) (Asset, bool, error) {
	owner = strings.TrimSpace(owner)
	if !in.prepare() {
		return Asset{}, false, ErrInvalid
	}
	out, err := withLibraryTx(ctx, r, owner, in.LibraryID, func(tx *sql.Tx) (importReceipt, error) {
		stamp := folderTimestamp(time.Now())
		settings, replay, err := in.settings(ctx, tx, owner, stamp)
		if err != nil {
			return importReceipt{}, err
		}
		if err = releaseErasure(ctx, tx, owner, in.BlobRef); err != nil {
			return importReceipt{}, err
		}
		if replay != "" {
			return in.readReceipt(ctx, tx, owner, replay, true)
		}
		return in.commit(ctx, tx, owner, settings, stamp)
	})
	return out.asset, out.duplicate, err
}

func (in AssetInput) commit(ctx context.Context, tx *sql.Tx, owner string, settings FolderSettings, stamp string) (importReceipt, error) {
	if !settings.acceptsFormat(in.Format) {
		return importReceipt{}, ErrInvalid
	}
	out, err := in.store(ctx, tx, stamp)
	if err != nil {
		return importReceipt{}, err
	}
	if err = in.link(ctx, tx, owner, out, settings, stamp); err != nil {
		return importReceipt{}, err
	}
	if err = in.checkpoint(ctx, tx, out, settings, stamp); err != nil {
		return importReceipt{}, err
	}
	outcome := "new_asset"
	if out.duplicate {
		outcome = "duplicate_link"
	}
	if err = recordLibraryAudit(ctx, tx, in.LibraryID, "asset_imported", out.asset.ID, in.SourceFolderID, 1, outcome); err != nil {
		return importReceipt{}, err
	}
	// A background scan needs only the committed checkpoint.
	if in.source != nil {
		return out, nil
	}
	return in.readReceipt(ctx, tx, owner, out.asset.ID, out.duplicate)
}

type importReceipt struct {
	asset     Asset
	duplicate bool
}

func (in AssetInput) readReceipt(ctx context.Context, tx *sql.Tx, owner, id string, duplicate bool) (importReceipt, error) {
	a, err := NewSQLRepository(tx).GetAsset(ctx, owner, in.LibraryID, id)
	if err != nil {
		return importReceipt{}, err
	}
	if a.SHA256 != in.SHA256 {
		return importReceipt{}, ErrInvalid
	}
	a.RelativePath = in.RelativePath
	return importReceipt{a, duplicate}, nil
}

func (in *AssetInput) prepare() bool {
	in.RelativePath, _ = NormalizeRelativePath(in.RelativePath)
	if in.Orientation == 0 {
		in.Orientation = 1
	}
	if in.MetadataJSON == "" {
		in.MetadataJSON = "{}"
	}
	if in.LibraryID == "" || in.SourceFolderID == "" || in.RelativePath == "" || !in.validMedia() {
		return false
	}
	if in.ImportRunID != "" {
		return in.DataImportRunID == "" && validImportRunLease(in.ImportRunToken)
	}
	return in.DataImportRunID == "" || in.validTransfer()
}

func (in AssetInput) validMedia() bool {
	return validFileDigest(in.SHA256) && in.Format != "" && in.BlobRef != "" && in.SizeBytes > 0 &&
		in.Width > 0 && in.Height > 0 && in.Orientation >= 1 && in.Orientation <= 8 && in.validMetadata()
}

func (in AssetInput) validMetadata() bool {
	return (strings.HasPrefix(in.MediaType, "image/") || strings.HasPrefix(in.MediaType, "video/")) && json.Valid([]byte(in.MetadataJSON))
}

func (in AssetInput) validTransfer() bool {
	return validImportRunLease(in.DataImportRunToken) && validDataImportFingerprint(in.DataImportFingerprint) &&
		in.DataImportAssetSequence > 0 && in.DataImportAssetKey == "sha256:"+in.SHA256 && in.RelativePath == photoDataImportRelativePath(in.SHA256, in.Format)
}

// An upload uses its immutable folder snapshot. A resumed manifest without
// a client digest is still bound to the first asset committed for that path.
func (in AssetInput) settings(ctx context.Context, tx *sql.Tx, owner, stamp string) (FolderSettings, string, error) {
	var raw string
	err := tx.QueryRowContext(ctx, "SELECT settings_json FROM photo_source_folder WHERE id=? AND library_id=? AND removed_at IS NULL", in.SourceFolderID, in.LibraryID).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return FolderSettings{}, "", ErrNotFound
	}
	if err != nil {
		return FolderSettings{}, "", err
	}
	if in.source != nil {
		return in.source.settings, "", nil
	}
	if in.ImportRunID != "" {
		return in.uploadSettings(ctx, tx, owner, stamp)
	}
	settings, err := decodeFolderSettings(raw)
	return settings, "", err
}

func (in AssetInput) uploadSettings(ctx context.Context, tx *sql.Tx, owner, stamp string) (FolderSettings, string, error) {
	settings, err := in.leasedSettings(ctx, tx, owner, stamp)
	if err != nil {
		return FolderSettings{}, "", err
	}
	var replay string
	var match bool
	err = tx.QueryRowContext(ctx, `SELECT CASE WHEN state='imported' THEN asset_id ELSE '' END,
size_bytes=? AND source_modified_at=? AND (sha256='' OR sha256=?) FROM photo_ingest_item
WHERE run_id=? AND library_id=? AND relative_path=?`, in.SizeBytes, folderTimestamp(in.SourceModifiedAt), in.SHA256, in.ImportRunID, in.LibraryID, in.RelativePath).Scan(&replay, &match)
	if errors.Is(err, sql.ErrNoRows) {
		return FolderSettings{}, "", ErrNotFound
	}
	if err != nil {
		return FolderSettings{}, "", err
	}
	if !match {
		return FolderSettings{}, "", ErrInvalid
	}
	return settings, replay, nil
}

// The handler can reject a stale lease before any storage or decoding.
// Import rechecks it on the transaction that advances the manifest.
func (in AssetInput) leasedSettings(ctx context.Context, db SQLExecutor, owner, stamp string) (FolderSettings, error) {
	var raw, status, folder string
	err := db.QueryRowContext(ctx, `SELECT settings_snapshot_json,status,source_folder_id FROM photo_ingest
WHERE kind='upload' AND id=? AND library_id=? AND lease_token=? AND lease_expires_at>?
AND library_id IN (SELECT id FROM photo_library WHERE owner_key=?)`, in.ImportRunID, in.LibraryID, in.ImportRunToken, stamp, owner).Scan(&raw, &status, &folder)
	if errors.Is(err, sql.ErrNoRows) {
		return FolderSettings{}, importRunClaimErrorOn(ctx, db, owner, in.LibraryID, in.ImportRunID)
	}
	if err != nil {
		return FolderSettings{}, err
	}
	if status != "running" || folder != in.SourceFolderID {
		return FolderSettings{}, ErrInvalid
	}
	return decodeFolderSettings(raw)
}

// Keep the filesystem spelling of a linked path. Only linked originals may
// change location on a duplicate. A managed copy must never become a link.
func (in AssetInput) store(ctx context.Context, tx *sql.Tx, stamp string) (importReceipt, error) {
	path := in.RelativePath
	if in.source != nil {
		path = in.source.path
	}
	id := uuid.NewString()
	kind, _, _ := strings.Cut(in.MediaType, "/")
	a := Asset{LibraryID: in.LibraryID, SHA256: in.SHA256, SizeBytes: in.SizeBytes}
	err := tx.QueryRowContext(ctx, `INSERT INTO photo_asset(id,library_id,sha256,media_kind,media_type,format,width,height,exif_orientation,size_bytes,blob_ref,metadata_json,imported_at,original_path,replaces_asset_id)
VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,COALESCE((SELECT asset_id FROM photo_asset_location WHERE source_folder_id=? AND relative_path=?),''))
ON CONFLICT(library_id,sha256) DO UPDATE SET
 blob_ref=CASE WHEN substr(blob_ref,1,7)='linked/' THEN excluded.blob_ref ELSE blob_ref END,
 original_path=CASE WHEN substr(blob_ref,1,7)='linked/' THEN excluded.original_path ELSE original_path END
 WHERE size_bytes=excluded.size_bytes
RETURNING id,metadata_json,blob_ref`, id, in.LibraryID, in.SHA256, kind, in.MediaType, in.Format, in.Width, in.Height, in.Orientation, in.SizeBytes, in.BlobRef, in.MetadataJSON, stamp, path, in.SourceFolderID, in.RelativePath).Scan(&a.ID, &a.MetadataJSON, &a.BlobRef)
	if errors.Is(err, sql.ErrNoRows) {
		return importReceipt{}, ErrInvalid
	}
	if err != nil {
		return importReceipt{}, err
	}
	if a.ID == id {
		err = enqueueAnalysis(ctx, tx, in.LibraryID, id)
	}
	return importReceipt{a, a.ID != id}, err
}

func (in AssetInput) link(ctx context.Context, tx *sql.Tx, owner string, out importReceipt, settings FolderSettings, stamp string) error {
	a := out.asset
	if err := recordImportDetails(ctx, tx, in, a, stamp); err != nil {
		return err
	}
	if !out.duplicate || settings.DuplicateHandling != "link_only" {
		if merged, changed := mergeBasicPhotoMetadata(a.MetadataJSON, in.MetadataJSON); changed {
			if _, err := tx.ExecContext(ctx, "UPDATE photo_asset SET metadata_json=? WHERE id=? AND library_id=?", merged, a.ID, a.LibraryID); err != nil {
				return err
			}
		}
		for _, label := range settings.DefaultTags {
			if _, err := assignPhotoTag(ctx, tx, owner, a.LibraryID, a.ID, label, stamp); err != nil {
				return err
			}
		}
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO photo_asset_location(id,library_id,source_folder_id,asset_id,relative_path,source_modified_at,imported_at)
VALUES(?,?,?,?,?,?,?) ON CONFLICT(source_folder_id,relative_path) DO UPDATE SET
asset_id=excluded.asset_id,source_modified_at=excluded.source_modified_at,imported_at=excluded.imported_at`,
		uuid.NewString(), in.LibraryID, in.SourceFolderID, a.ID, in.RelativePath, folderTimestamp(in.SourceModifiedAt), stamp)
	return err
}

func (in AssetInput) checkpoint(ctx context.Context, tx *sql.Tx, out importReceipt, settings FolderSettings, stamp string) error {
	switch {
	case in.source != nil:
		return in.source.save(ctx, tx, out.asset, out.duplicate, stamp)
	case in.ImportRunID != "":
		return in.finishUpload(ctx, tx, out, settings, stamp)
	case in.DataImportRunID != "":
		return in.finishTransfer(ctx, tx, out.asset.ID)
	}
	return nil
}

func (in AssetInput) finishUpload(ctx context.Context, tx *sql.Tx, out importReceipt, settings FolderSettings, stamp string) error {
	code := ""
	if out.duplicate {
		code = "duplicate_linked"
	}
	err := requireChange(tx.ExecContext(ctx, `UPDATE photo_ingest_item SET asset_id=?,state='imported',outcome_code=?,error_text='',updated_at=?
WHERE run_id=? AND library_id=? AND relative_path=?`, out.asset.ID, code, stamp, in.ImportRunID, in.LibraryID, in.RelativePath))
	if err != nil || out.duplicate || !settings.SuggestCategoriesOnImport {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO photo_import_category_task(run_id,library_id,relative_path,asset_id,state,error_text,created_at,updated_at)
VALUES(?,?,?,?,'pending','',?,?) ON CONFLICT(run_id,relative_path) DO NOTHING`, in.ImportRunID, in.LibraryID, in.RelativePath, out.asset.ID, stamp, stamp)
	return err
}

func (in AssetInput) finishTransfer(ctx context.Context, tx *sql.Tx, id string) error {
	batch, err := leasedTransfer(ctx, tx, in.LibraryID, in.DataImportRunID, in.DataImportRunToken, in.DataImportFingerprint)
	if err != nil {
		return err
	}
	var private bool
	err = tx.QueryRowContext(ctx, `UPDATE photo_data_import_asset SET state='imported',destination_asset_id=?,outcome_code='',updated_at=?
WHERE run_id=? AND library_id=? AND asset_sequence=? AND asset_key=? AND sha256=? AND size_bytes=? AND format=? AND state='pending'
AND EXISTS (SELECT 1 FROM photo_data_import_run r WHERE r.id=photo_data_import_asset.run_id AND r.destination_folder_id=?) RETURNING private`,
		id, batch.stamp, batch.run, batch.library, in.DataImportAssetSequence, in.DataImportAssetKey, in.SHA256, in.SizeBytes, in.Format, in.SourceFolderID).Scan(&private)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrInvalid
	}
	if err != nil {
		return err
	}
	if private {
		if err = batch.protect(ctx, id); err != nil {
			return err
		}
	}
	return batch.renew(ctx)
}
