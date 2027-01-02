package library

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"golang.org/x/text/unicode/norm"
)

// Every batch runs inside an owner-checked transaction. The lease selects
// both the expected package and the conflict choices saved at creation.
type transferBatch struct {
	tx                                       *sql.Tx
	library, run, token, fingerprint, folder string
	reviewPolicy, overridePolicy, stamp      string
	assets, records                          int
}

func leasedTransfer(ctx context.Context, tx *sql.Tx, library, run, token, fingerprint string) (transferBatch, error) {
	now := time.Now().UTC()
	b := transferBatch{tx: tx, library: library, run: run, token: token, stamp: now.Format(timestampFormat)}
	var expires string
	err := tx.QueryRowContext(ctx, `SELECT expected_asset_count,expected_record_count,package_fingerprint,destination_folder_id,review_conflict_policy,override_conflict_policy,lease_expires_at
    FROM photo_data_import_run WHERE id=? AND library_id=? AND status='running' AND lease_token=?`, run, library, token).
		Scan(&b.assets, &b.records, &b.fingerprint, &b.folder, &b.reviewPolicy, &b.overridePolicy, &expires)
	if errors.Is(err, sql.ErrNoRows) {
		return b, ErrLeaseConflict
	}
	if err != nil {
		return b, err
	}
	expiry, err := time.Parse(timestampFormat, expires)
	if err != nil || !expiry.After(now) {
		return b, ErrLeaseConflict
	}
	if fingerprint != "" && b.fingerprint != fingerprint {
		return b, ErrInvalid
	}
	return b, nil
}

func (b transferBatch) checkOriginals(ctx context.Context) error {
	var count, pending int
	err := b.tx.QueryRowContext(ctx, `SELECT count(*),count(*) FILTER (WHERE state='pending') FROM photo_data_import_asset WHERE run_id=? AND library_id=?`, b.run, b.library).Scan(&count, &pending)
	if err != nil {
		return err
	}
	if count != b.assets || pending != 0 {
		return ErrInvalid
	}
	return nil
}

func (b transferBatch) renew(ctx context.Context) error {
	now := time.Now().UTC()
	stamp := now.Format(timestampFormat)
	result, err := b.tx.ExecContext(ctx, `UPDATE photo_data_import_run SET lease_expires_at=?,updated_at=? WHERE id=? AND library_id=? AND status='running' AND lease_token=? AND lease_expires_at>?`, now.Add(importRunLeaseDuration).Format(timestampFormat), stamp, b.run, b.library, b.token, stamp)
	return transferUpdated(result, err)
}

func transferUpdated(result sql.Result, err error) error {
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return ErrLeaseConflict
	}
	return nil
}

func (r *SQLRepository) ApplyPhotoDataImportRecords(ctx context.Context, owner, libraryID, runID string, batch PhotoDataImportRecordBatch) ([]PhotoDataImportRecordResult, error) {
	if strings.TrimSpace(runID) == "" || !validImportRunLease(batch.LeaseToken) || !validDataImportFingerprint(batch.PackageFingerprint) || len(batch.Records) == 0 {
		return nil, ErrInvalid
	}
	return withLibraryTx(ctx, r, owner, libraryID, func(tx *sql.Tx) ([]PhotoDataImportRecordResult, error) {
		b, err := leasedTransfer(ctx, tx, libraryID, runID, batch.LeaseToken, batch.PackageFingerprint)
		if err != nil {
			return nil, err
		}
		if err = b.checkOriginals(ctx); err != nil {
			return nil, err
		}
		if !validRecordBatch(batch.Records, b.records) {
			return nil, ErrInvalid
		}
		results := make([]PhotoDataImportRecordResult, len(batch.Records))
		for i, row := range batch.Records {
			results[i], err = b.checkpoint(ctx, parseRecord(row))
			if err != nil {
				return nil, err
			}
		}
		return results, b.renew(ctx)
	})
}

func validRecordBatch(rows []PhotoDataImportRecordInput, expected int) bool {
	if len(rows) > maxPhotoDataImportRecordsPerBatch {
		return false
	}
	seen := make(map[int]bool, len(rows))
	for _, r := range rows {
		if r.RecordSequence < 1 || r.RecordSequence > expected || seen[r.RecordSequence] || !validDataImportAssetKey(r.AssetKey) {
			return false
		}
		if r.Kind == "" || len(r.Kind) > 64 || len(r.Payload) > maxPhotoDataImportRecordBytes || !json.Valid(r.Payload) {
			return false
		}
		seen[r.RecordSequence] = true
	}
	return true
}

func (b transferBatch) checkpoint(ctx context.Context, p portableRecord) (PhotoDataImportRecordResult, error) {
	result := PhotoDataImportRecordResult{RecordSequence: p.RecordSequence, AssetKey: p.AssetKey, Kind: p.Kind}
	var key, kind, hash string
	err := b.tx.QueryRowContext(ctx, `SELECT asset_key,record_kind,payload_sha256,outcome,failure_code FROM photo_data_import_record
    WHERE run_id=? AND library_id=? AND record_sequence=?`, b.run, b.library, p.RecordSequence).Scan(&key, &kind, &hash, &result.Outcome, &result.FailureCode)
	if err == nil {
		if key != p.AssetKey || kind != p.Kind || hash != p.checkpoint {
			return result, ErrInvalid
		}
		return result, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return result, err
	}
	asset, outcome, err := b.resolveAsset(ctx, p)
	if err != nil {
		return result, err
	}
	if outcome == "" {
		if p.failure != "" {
			result.FailureCode = p.failure
			outcome = "invalid_record"
		} else {
			outcome, err = b.apply(ctx, asset, p)
			if err != nil {
				return result, err
			}
		}
	}
	result.Outcome = outcome
	_, err = b.tx.ExecContext(ctx, `INSERT INTO photo_data_import_record(run_id,library_id,record_sequence,asset_key,record_kind,payload_sha256,destination_asset_id,outcome,failure_code,updated_at)
    VALUES(?,?,?,?,?,?,?,?,?,?)`, b.run, b.library, p.RecordSequence, p.AssetKey, p.Kind, p.checkpoint, asset, outcome, result.FailureCode, b.stamp)
	return result, err
}

// The asset checkpoint and the current library must still agree. An old digest
// must never attach a record to a replacement asset with a different ID.
func (b transferBatch) resolveAsset(ctx context.Context, p portableRecord) (string, string, error) {
	if p.value == nil {
		return "", "unsupported_kind", nil
	}
	var state, prior string
	var id sql.NullString
	var expected int64
	var current sql.NullInt64
	err := b.tx.QueryRowContext(ctx, `SELECT i.state,i.destination_asset_id,i.size_bytes,a.id,a.size_bytes
    FROM photo_data_import_asset i LEFT JOIN photo_asset a ON a.library_id=i.library_id AND a.sha256=i.sha256
    WHERE i.run_id=? AND i.library_id=? AND i.asset_key=?`, b.run, b.library, p.AssetKey).Scan(&state, &prior, &expected, &id, &current)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return "", "invalid_record", nil
	case err != nil:
		return "", "", err
	case state == "destination_conflict":
		return prior, "destination_conflict", nil
	case !id.Valid:
		return "", "missing_asset", nil
	case current.Int64 != expected || prior != id.String:
		return id.String, "destination_conflict", nil
	default:
		return id.String, "", nil
	}
}

func validPhotoDataImportFolderMappings(mappings []PhotoDataImportFolderMapping) bool {
	if len(mappings) > maxPhotoDataImportFolderMappings {
		return false
	}
	seen := map[string]bool{}
	for _, m := range mappings {
		label := m.SourceFolderLabel
		if !validTransferLabel(label, 200) || !norm.NFC.IsNormalString(label) || seen[label] {
			return false
		}
		if _, err := uuid.Parse(m.DestinationFolderID); err != nil {
			return false
		}
		seen[label] = true
	}
	return true
}

func transferMappings(rows []PhotoDataImportFolderMapping) map[string]string {
	ids := make(map[string]string, len(rows))
	for _, m := range rows {
		ids[m.SourceFolderLabel] = m.DestinationFolderID
	}
	return ids
}
func validDataImportAssetKey(value string) bool {
	digest, ok := strings.CutPrefix(value, "sha256:")
	return ok && validDataImportFingerprint(digest)
}
func validDataImportFingerprint(value string) bool { return len(value) == 64 && isLowerHex(value) }
func validPhotoDataImportObject(raw json.RawMessage) bool {
	var object map[string]json.RawMessage
	return json.Unmarshal(raw, &object) == nil && object != nil
}
func validPhotoDataImportTimestamp(value string) bool {
	if value == "" {
		return true
	}
	_, err := time.Parse(time.RFC3339Nano, value)
	return err == nil
}
