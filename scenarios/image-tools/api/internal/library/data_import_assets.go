package library

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
)

func validOriginalIdentity(key, digest string, size int64) bool {
	return validDataImportFingerprint(digest) && key == "sha256:"+digest && size > 0 && size <= maxPhotoAssetBytes
}

// Preview and registration agree about inactive copies and mismatched sizes.
// Registration calls this in the same transaction as the checkpoint write.
type originalMatch struct{ id, state, code string }

func matchOriginal(ctx context.Context, db SQLReader, owner, library, digest string, size int64) (originalMatch, error) {
	var id, lifecycle string
	var actual int64
	err := db.QueryRowContext(ctx, `SELECT a.id,a.size_bytes,a.lifecycle_state FROM photo_asset a
 JOIN photo_library l ON l.id=a.library_id WHERE l.owner_key=? AND a.library_id=? AND a.sha256=?`, owner, library, digest).Scan(&id, &actual, &lifecycle)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return originalMatch{"", "pending", ""}, nil
	case err != nil:
		return originalMatch{}, err
	case actual != size:
		return originalMatch{id, "destination_conflict", "size_mismatch"}, nil
	case lifecycle != "active":
		return originalMatch{id, "destination_conflict", "destination_trashed"}, nil
	default:
		return originalMatch{id, "already_present", ""}, nil
	}
}

func (match originalMatch) preview() string {
	switch {
	case match.state == "pending":
		return "ready_to_import"
	case match.code == "size_mismatch":
		return "size_conflict"
	default:
		return match.state
	}
}

func (batch PhotoDataImportAssetManifestBatch) valid() bool {
	if !validImportRunLease(batch.LeaseToken) || !validDataImportFingerprint(batch.PackageFingerprint) || len(batch.Items) == 0 || len(batch.Items) > maxPhotoDataImportRecordsPerBatch {
		return false
	}
	seen := map[int]bool{}
	keys := map[string]bool{}
	for _, item := range batch.Items {
		if item.AssetSequence < 1 || seen[item.AssetSequence] || keys[item.AssetKey] || !validOriginalIdentity(item.AssetKey, item.SHA256, item.SizeBytes) || !validPhotoDataImportFormat(item.Format) {
			return false
		}
		seen[item.AssetSequence] = true
		keys[item.AssetKey] = true
	}
	return true
}

func (r *SQLRepository) RegisterPhotoDataImportAssets(ctx context.Context, owner, library, id string, batch PhotoDataImportAssetManifestBatch) ([]PhotoDataImportAsset, error) {
	if strings.TrimSpace(id) == "" || !batch.valid() {
		return nil, ErrInvalid
	}
	return withLibraryTx(ctx, r, owner, library, func(tx *sql.Tx) ([]PhotoDataImportAsset, error) {
		b, err := leasedTransfer(ctx, tx, library, id, batch.LeaseToken, batch.PackageFingerprint)
		if err != nil {
			return nil, err
		}
		out := make([]PhotoDataImportAsset, len(batch.Items))
		for i, item := range batch.Items {
			out[i], err = b.register(ctx, owner, item)
			if err != nil {
				return nil, err
			}
		}
		return out, b.renew(ctx)
	})
}

const transferAssetColumns = `a.asset_sequence,a.asset_key,a.sha256,a.size_bytes,a.format,a.state,a.outcome_code,a.destination_asset_id,a.updated_at,a.private`

func readTransferAsset(row rowScanner) (PhotoDataImportAsset, error) {
	var item PhotoDataImportAsset
	var stamp string
	fields := []any{&item.AssetSequence, &item.AssetKey, &item.SHA256, &item.SizeBytes, &item.Format, &item.State, &item.OutcomeCode, &item.DestinationAssetID, &stamp, &item.Private}
	err := row.Scan(fields...)
	if errors.Is(err, sql.ErrNoRows) {
		return item, ErrNotFound
	}
	if err != nil {
		return item, err
	}
	item.UpdatedAt, err = time.Parse(timestampFormat, stamp)
	return item, err
}

func (saved PhotoDataImportAsset) matchesManifest(in PhotoDataImportAssetManifestInput) bool {
	return saved.AssetKey == in.AssetKey && saved.SHA256 == in.SHA256 &&
		saved.SizeBytes == in.SizeBytes && saved.Format == in.Format && saved.Private == in.Private
}

func (b transferBatch) register(ctx context.Context, owner string, in PhotoDataImportAssetManifestInput) (PhotoDataImportAsset, error) {
	if in.AssetSequence > b.assets {
		return PhotoDataImportAsset{}, ErrInvalid
	}
	match, err := matchOriginal(ctx, b.tx, owner, b.library, in.SHA256, in.SizeBytes)
	if err != nil {
		return PhotoDataImportAsset{}, err
	}
	// The two unique keys make a retry safe. A different identity under
	// the same sequence, or reuse of the key at a new sequence, fails closed.
	_, err = b.tx.ExecContext(ctx, `INSERT INTO photo_data_import_asset(run_id,library_id,asset_sequence,asset_key,sha256,size_bytes,format,state,outcome_code,destination_asset_id,updated_at,private)
 VALUES(?,?,?,?,?,?,?,?,?,?,?,?) ON CONFLICT DO NOTHING`, b.run, b.library, in.AssetSequence, in.AssetKey, in.SHA256, in.SizeBytes, in.Format, match.state, match.code, match.id, b.stamp, in.Private)
	if err != nil {
		return PhotoDataImportAsset{}, err
	}
	saved, err := b.original(ctx, in.AssetSequence)
	if errors.Is(err, ErrNotFound) {
		return PhotoDataImportAsset{}, ErrInvalid
	}
	if err != nil {
		return PhotoDataImportAsset{}, err
	}
	if !saved.matchesManifest(in) {
		return PhotoDataImportAsset{}, ErrInvalid
	}
	if saved.State == "already_present" && saved.Private {
		if err = b.protect(ctx, saved.DestinationAssetID); err != nil {
			return PhotoDataImportAsset{}, err
		}
	}
	return saved, nil
}

func (b transferBatch) original(ctx context.Context, sequence int) (PhotoDataImportAsset, error) {
	return readTransferAsset(b.tx.QueryRowContext(ctx, `SELECT `+transferAssetColumns+` FROM photo_data_import_asset a WHERE run_id=? AND library_id=? AND asset_sequence=?`, b.run, b.library, sequence))
}

func (r *SQLRepository) GetPhotoDataImportAsset(ctx context.Context, owner, library, id string, sequence int) (PhotoDataImportAsset, error) {
	if strings.TrimSpace(owner) == "" || strings.TrimSpace(library) == "" || strings.TrimSpace(id) == "" || sequence < 1 {
		return PhotoDataImportAsset{}, ErrInvalid
	}
	return readTransferAsset(r.db.QueryRowContext(ctx, `SELECT `+transferAssetColumns+` FROM photo_data_import_asset a JOIN photo_library l ON l.id=a.library_id
 WHERE a.run_id=? AND a.library_id=? AND a.asset_sequence=? AND l.owner_key=?`, id, library, sequence, owner))
}

func (r *SQLRepository) GetPhotoDataImportAssetForUpload(ctx context.Context, owner, library, id string, sequence int, token, fingerprint, key string) (PhotoDataImportAsset, error) {
	if strings.TrimSpace(id) == "" || sequence < 1 || !validImportRunLease(token) || !validDataImportFingerprint(fingerprint) || !validDataImportAssetKey(key) {
		return PhotoDataImportAsset{}, ErrInvalid
	}
	return withLibraryTx(ctx, r, owner, library, func(tx *sql.Tx) (PhotoDataImportAsset, error) {
		b, err := leasedTransfer(ctx, tx, library, id, token, fingerprint)
		if err != nil {
			return PhotoDataImportAsset{}, err
		}
		item, err := b.original(ctx, sequence)
		if err != nil {
			return PhotoDataImportAsset{}, err
		}
		if item.AssetKey != key || item.State != "pending" {
			return PhotoDataImportAsset{}, ErrInvalid
		}
		return item, nil
	})
}

func (r *SQLRepository) LinkExistingPhotoDataImportAsset(ctx context.Context, owner, library, id string, sequence int, in PhotoDataImportAssetLinkRequest) (PhotoDataImportAsset, error) {
	if strings.TrimSpace(id) == "" || sequence < 1 || !validImportRunLease(in.LeaseToken) || !validDataImportFingerprint(in.PackageFingerprint) {
		return PhotoDataImportAsset{}, ErrInvalid
	}
	return withLibraryTx(ctx, r, owner, library, func(tx *sql.Tx) (PhotoDataImportAsset, error) {
		b, err := leasedTransfer(ctx, tx, library, id, in.LeaseToken, in.PackageFingerprint)
		if err != nil {
			return PhotoDataImportAsset{}, err
		}
		item, err := b.original(ctx, sequence)
		if err != nil {
			return PhotoDataImportAsset{}, err
		}
		if item.State != "already_present" {
			return PhotoDataImportAsset{}, ErrInvalid
		}
		match, err := matchOriginal(ctx, tx, owner, library, item.SHA256, item.SizeBytes)
		if err != nil {
			return PhotoDataImportAsset{}, err
		}
		if match.id == "" {
			return PhotoDataImportAsset{}, ErrNotFound
		}
		if match.id != item.DestinationAssetID || match.state != item.State {
			return PhotoDataImportAsset{}, ErrInvalid
		}
		if err = b.linkOriginal(ctx, item); err != nil {
			return PhotoDataImportAsset{}, err
		}
		return item, b.renew(ctx)
	})
}

func (b transferBatch) linkOriginal(ctx context.Context, item PhotoDataImportAsset) error {
	path := photoDataImportRelativePath(item.SHA256, item.Format)
	result, err := b.tx.ExecContext(ctx, `INSERT INTO photo_asset_location(id,library_id,source_folder_id,asset_id,relative_path,source_modified_at,imported_at)
 SELECT ?,library_id,id,?,?,'',? FROM photo_source_folder WHERE id=? AND library_id=? AND removed_at IS NULL
 ON CONFLICT(source_folder_id,relative_path) DO NOTHING`, uuid.NewString(), item.DestinationAssetID, path, b.stamp, b.folder, b.library)
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n == 1 {
		return recordLibraryAudit(ctx, b.tx, b.library, "asset_imported", item.DestinationAssetID, b.folder, 1, "package_duplicate_link")
	}
	var prior string
	err = b.tx.QueryRowContext(ctx, `SELECT loc.asset_id FROM photo_asset_location loc JOIN photo_source_folder f ON f.id=loc.source_folder_id AND f.library_id=loc.library_id
 WHERE loc.library_id=? AND loc.source_folder_id=? AND loc.relative_path=? AND f.removed_at IS NULL`, b.library, b.folder, path).Scan(&prior)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if prior != item.DestinationAssetID {
		return ErrSourcePathExists
	}
	return nil
}

func (r *SQLRepository) ListPhotoDataImportAssets(ctx context.Context, owner, libraryID, runID string, limit, afterSequence int) ([]PhotoDataImportAsset, error) {
	if strings.TrimSpace(owner) == "" || strings.TrimSpace(libraryID) == "" || strings.TrimSpace(runID) == "" || afterSequence < 0 {
		return nil, ErrInvalid
	}
	if limit <= 0 || limit > maxPageSize {
		limit = maxPageSize
	}
	return libraryRows(ctx, r.db, readTransferAsset, `SELECT `+transferAssetColumns+`
 FROM photo_data_import_asset a JOIN photo_library l ON l.id=a.library_id
 WHERE a.run_id=? AND a.library_id=? AND l.owner_key=? AND a.asset_sequence>? ORDER BY a.asset_sequence LIMIT ?`, runID, libraryID, owner, afterSequence, limit)
}

func (r *SQLRepository) ListPhotoDataImportRecords(ctx context.Context, owner, library, id string, limit, after int) ([]PhotoDataImportRecordCheckpoint, error) {
	if limit < 1 || limit > maxPageSize || after < 0 {
		return nil, ErrInvalid
	}
	if _, err := r.GetPhotoDataImportRun(ctx, owner, library, id); err != nil {
		return nil, err
	}
	return libraryRows(ctx, r.db, readTransferCheckpoint, `SELECT c.record_sequence,c.asset_key,c.record_kind,c.destination_asset_id,c.outcome,c.failure_code,c.updated_at
 FROM photo_data_import_record c JOIN photo_library l ON l.id=c.library_id
 WHERE c.run_id=? AND c.library_id=? AND l.owner_key=? AND c.record_sequence>? ORDER BY c.record_sequence LIMIT ?`, id, library, owner, after, limit)
}

func readTransferCheckpoint(row rowScanner) (PhotoDataImportRecordCheckpoint, error) {
	var item PhotoDataImportRecordCheckpoint
	var updated string
	if err := row.Scan(&item.RecordSequence, &item.AssetKey, &item.Kind, &item.DestinationAssetID, &item.Outcome, &item.FailureCode, &updated); err != nil {
		return item, err
	}
	var err error
	item.UpdatedAt, err = time.Parse(timestampFormat, updated)
	return item, err
}

func validPhotoDataImportFormat(value string) bool { return photoMediaType(value) != "" }

func photoDataImportRelativePath(digest, format string) string {
	return "photos/" + digest + "." + format
}

// A package may restrict the visibility of an original, never clear a local
// restriction. This runs before any new or matched original is committed.
func (b transferBatch) protect(ctx context.Context, asset string) error {
	n, err := changedRows(b.tx.ExecContext(ctx, "UPDATE photo_asset SET private=1 WHERE library_id=? AND id=? AND private=0", b.library, asset))
	if err != nil || n == 0 {
		return err
	}
	return recordLibraryAudit(ctx, b.tx, b.library, "privacy_changed", asset, "", 1, "true")
}
