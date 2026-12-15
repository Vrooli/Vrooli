package library

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"golang.org/x/text/unicode/norm"

	"image-tools/internal/photocategories"
)

const maxPhotoDataImportRecordsPerBatch = 200
const maxPhotoDataImportRecordBytes = 1 << 20
const maxPhotoDataImportRecordCount = 5_000_000
const maxPhotoDataImportFolderMappings = 500

type photoDataImportRunCursor struct {
	Version   int    `json:"version"`
	LibraryID string `json:"library_id"`
	CreatedAt string `json:"created_at"`
	RunID     string `json:"run_id"`
}

type photoDataImportQueryer interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

func listPhotoDataImportFolderMappings(ctx context.Context, queryer photoDataImportQueryer, runID, libraryID string) ([]PhotoDataImportFolderMapping, error) {
	rows, err := queryer.QueryContext(ctx, `SELECT source_folder_label,destination_folder_id FROM photo_data_import_folder_map WHERE run_id=? AND library_id=? ORDER BY source_folder_label`, runID, libraryID)
	if err != nil {
		return nil, fmt.Errorf("photo library: list package folder mappings: %w", err)
	}
	defer rows.Close()
	mappings := make([]PhotoDataImportFolderMapping, 0)
	for rows.Next() {
		var mapping PhotoDataImportFolderMapping
		if err := rows.Scan(&mapping.SourceFolderLabel, &mapping.DestinationFolderID); err != nil {
			return nil, fmt.Errorf("photo library: scan package folder mapping: %w", err)
		}
		mappings = append(mappings, mapping)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("photo library: read package folder mappings: %w", err)
	}
	return mappings, nil
}

func (r *SQLRepository) CreatePhotoDataImportRun(ctx context.Context, owner, libraryID string, input PhotoDataImportRunCreateRequest) (PhotoDataImportRunLease, error) {
	if strings.TrimSpace(owner) == "" || strings.TrimSpace(libraryID) == "" || input.FormatVersion != 2 || input.ExpectedAssetCount < 0 || input.ExpectedAssetCount > maxPhotoDataImportRecordCount || input.ExpectedRecordCount < 0 || input.ExpectedRecordCount > maxPhotoDataImportRecordCount || strings.TrimSpace(input.DestinationFolderID) == "" || (input.ReviewConflictPolicy != "preserve" && input.ReviewConflictPolicy != "replace") || (input.OverrideConflictPolicy != "preserve" && input.OverrideConflictPolicy != "replace") || !validPhotoDataImportFolderMappings(input.FolderMappings) {
		return PhotoDataImportRunLease{}, ErrInvalid
	}
	digest, err := hex.DecodeString(input.PackageFingerprint)
	if err != nil || len(digest) != sha256.Size || input.PackageFingerprint != strings.ToLower(input.PackageFingerprint) {
		return PhotoDataImportRunLease{}, ErrInvalid
	}
	if err := r.requireOwnedLibrary(ctx, owner, libraryID); err != nil {
		return PhotoDataImportRunLease{}, err
	}
	transactor, ok := r.db.(sqlTransactor)
	if !ok {
		return PhotoDataImportRunLease{}, errors.New("photo library: package import requires transactional database")
	}
	tx, err := transactor.BeginTx(ctx, nil)
	if err != nil {
		return PhotoDataImportRunLease{}, fmt.Errorf("photo library: begin package import run: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	var activeFolder int
	if err := tx.QueryRowContext(ctx, `SELECT 1 FROM photo_source_folder f JOIN photo_library l ON l.id=f.library_id WHERE f.id=? AND f.library_id=? AND f.removed_at IS NULL AND l.owner_key=?`, input.DestinationFolderID, libraryID, owner).Scan(&activeFolder); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return PhotoDataImportRunLease{}, ErrNotFound
		}
		return PhotoDataImportRunLease{}, fmt.Errorf("photo library: verify package import destination folder: %w", err)
	}
	for _, mapping := range input.FolderMappings {
		if err := tx.QueryRowContext(ctx, `SELECT 1 FROM photo_source_folder f JOIN photo_library l ON l.id=f.library_id WHERE f.id=? AND f.library_id=? AND f.removed_at IS NULL AND l.owner_key=?`, mapping.DestinationFolderID, libraryID, owner).Scan(&activeFolder); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return PhotoDataImportRunLease{}, ErrNotFound
			}
			return PhotoDataImportRunLease{}, fmt.Errorf("photo library: verify mapped package destination folder: %w", err)
		}
	}
	now := time.Now().UTC()
	runID := uuid.NewString()
	if input.RunID != "" {
		parsedID, parseErr := uuid.Parse(input.RunID)
		if parseErr != nil {
			return PhotoDataImportRunLease{}, ErrInvalid
		}
		runID = parsedID.String()
	}
	lease := newImportRunLease(runID, now)
	run := PhotoDataImportRun{ID: lease.RunID, LibraryID: libraryID, FormatVersion: input.FormatVersion, PackageFingerprint: input.PackageFingerprint, DestinationFolderID: input.DestinationFolderID, ExpectedAssetCount: input.ExpectedAssetCount, ExpectedRecordCount: input.ExpectedRecordCount, ReviewConflictPolicy: input.ReviewConflictPolicy, OverrideConflictPolicy: input.OverrideConflictPolicy, Status: "running", CreatedAt: now, UpdatedAt: now}
	inserted, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO photo_data_import_run(id,library_id,format_version,package_fingerprint,destination_folder_id,expected_asset_count,expected_record_count,review_conflict_policy,override_conflict_policy,status,lease_token,lease_expires_at,created_at,updated_at)
SELECT ?,id,?,?,?,?,?,?,?,'running',?,?,?,? FROM photo_library WHERE id=? AND owner_key=?`, run.ID, run.FormatVersion, run.PackageFingerprint, run.DestinationFolderID, run.ExpectedAssetCount, run.ExpectedRecordCount, run.ReviewConflictPolicy, run.OverrideConflictPolicy, lease.LeaseToken, lease.LeaseExpiresAt.Format(timestampFormat), now.Format(timestampFormat), now.Format(timestampFormat), libraryID, owner)
	if err != nil {
		return PhotoDataImportRunLease{}, fmt.Errorf("photo library: create package import run: %w", err)
	}
	count, err := inserted.RowsAffected()
	if err != nil {
		return PhotoDataImportRunLease{}, err
	}
	if count != 1 {
		var storedFingerprint, storedFolderID, storedReviewPolicy, storedOverridePolicy, status, storedToken, storedExpiry, created, updated string
		var formatVersion, assetCount, recordCount, processed, processedAssets int
		err := tx.QueryRowContext(ctx, `SELECT r.package_fingerprint,r.destination_folder_id,r.review_conflict_policy,r.override_conflict_policy,r.status,r.lease_token,r.lease_expires_at,r.format_version,r.expected_asset_count,r.expected_record_count,
(SELECT COUNT(*) FROM photo_data_import_record d WHERE d.run_id=r.id AND d.library_id=r.library_id),
(SELECT COUNT(*) FROM photo_data_import_asset a WHERE a.run_id=r.id AND a.library_id=r.library_id AND a.state<>'pending'),r.created_at,r.updated_at
FROM photo_data_import_run r JOIN photo_library l ON l.id=r.library_id WHERE r.id=? AND r.library_id=? AND l.owner_key=?`, run.ID, libraryID, owner).Scan(&storedFingerprint, &storedFolderID, &storedReviewPolicy, &storedOverridePolicy, &status, &storedToken, &storedExpiry, &formatVersion, &assetCount, &recordCount, &processed, &processedAssets, &created, &updated)
		if errors.Is(err, sql.ErrNoRows) {
			return PhotoDataImportRunLease{}, ErrNotFound
		}
		if err != nil {
			return PhotoDataImportRunLease{}, fmt.Errorf("photo library: inspect idempotent package import run: %w", err)
		}
		if storedFingerprint != input.PackageFingerprint || storedFolderID != input.DestinationFolderID || storedReviewPolicy != input.ReviewConflictPolicy || storedOverridePolicy != input.OverrideConflictPolicy || formatVersion != input.FormatVersion || assetCount != input.ExpectedAssetCount || recordCount != input.ExpectedRecordCount {
			return PhotoDataImportRunLease{}, ErrInvalid
		}
		if err := comparePhotoDataImportFolderMappings(ctx, tx, run.ID, libraryID, input.FolderMappings); err != nil {
			return PhotoDataImportRunLease{}, err
		}
		parsedExpiry, parseErr := time.Parse(timestampFormat, storedExpiry)
		if status != "running" || parseErr != nil || !parsedExpiry.After(now) {
			return PhotoDataImportRunLease{}, ErrLeaseConflict
		}
		run.Status, run.ProcessedRecordCount = status, processed
		run.ProcessedAssetCount = processedAssets
		run.DestinationFolderID = storedFolderID
		run.CreatedAt, parseErr = time.Parse(timestampFormat, created)
		if parseErr != nil {
			return PhotoDataImportRunLease{}, parseErr
		}
		run.UpdatedAt, parseErr = time.Parse(timestampFormat, updated)
		if parseErr != nil {
			return PhotoDataImportRunLease{}, parseErr
		}
		run.FolderMappings, err = listPhotoDataImportFolderMappings(ctx, tx, run.ID, libraryID)
		if err != nil {
			return PhotoDataImportRunLease{}, err
		}
		if err := tx.Commit(); err != nil {
			return PhotoDataImportRunLease{}, fmt.Errorf("photo library: commit idempotent package import lookup: %w", err)
		}
		return PhotoDataImportRunLease{Run: run, LeaseToken: storedToken, LeaseExpiresAt: parsedExpiry}, nil
	}
	for _, mapping := range input.FolderMappings {
		if _, err := tx.ExecContext(ctx, `INSERT INTO photo_data_import_folder_map(run_id,library_id,source_folder_label,destination_folder_id) VALUES(?,?,?,?)`, run.ID, libraryID, mapping.SourceFolderLabel, mapping.DestinationFolderID); err != nil {
			return PhotoDataImportRunLease{}, fmt.Errorf("photo library: save package folder mapping: %w", err)
		}
	}
	run.FolderMappings = append([]PhotoDataImportFolderMapping(nil), input.FolderMappings...)
	if err := recordLibraryAudit(ctx, tx, libraryID, "photo_data_import_run_created", run.ID, "", input.ExpectedRecordCount, "package_v2"); err != nil {
		return PhotoDataImportRunLease{}, err
	}
	if err := tx.Commit(); err != nil {
		return PhotoDataImportRunLease{}, fmt.Errorf("photo library: commit package import run: %w", err)
	}
	return PhotoDataImportRunLease{Run: run, LeaseToken: lease.LeaseToken, LeaseExpiresAt: lease.LeaseExpiresAt}, nil
}

func (r *SQLRepository) GetPhotoDataImportRun(ctx context.Context, owner, libraryID, runID string) (PhotoDataImportRun, error) {
	if strings.TrimSpace(owner) == "" || strings.TrimSpace(libraryID) == "" || strings.TrimSpace(runID) == "" {
		return PhotoDataImportRun{}, ErrInvalid
	}
	var run PhotoDataImportRun
	var created, updated string
	err := r.db.QueryRowContext(ctx, `SELECT r.id,r.library_id,r.format_version,r.package_fingerprint,r.destination_folder_id,r.expected_asset_count,r.expected_record_count,r.review_conflict_policy,r.override_conflict_policy,r.status,
(SELECT COUNT(*) FROM photo_data_import_record d WHERE d.run_id=r.id AND d.library_id=r.library_id),
(SELECT COUNT(*) FROM photo_data_import_asset a WHERE a.run_id=r.id AND a.library_id=r.library_id AND a.state<>'pending'),r.created_at,r.updated_at
FROM photo_data_import_run r JOIN photo_library l ON l.id=r.library_id WHERE r.id=? AND r.library_id=? AND l.owner_key=?`, runID, libraryID, owner).Scan(&run.ID, &run.LibraryID, &run.FormatVersion, &run.PackageFingerprint, &run.DestinationFolderID, &run.ExpectedAssetCount, &run.ExpectedRecordCount, &run.ReviewConflictPolicy, &run.OverrideConflictPolicy, &run.Status, &run.ProcessedRecordCount, &run.ProcessedAssetCount, &created, &updated)
	if errors.Is(err, sql.ErrNoRows) {
		return PhotoDataImportRun{}, ErrNotFound
	}
	if err != nil {
		return PhotoDataImportRun{}, fmt.Errorf("photo library: get package import run: %w", err)
	}
	run.CreatedAt, err = time.Parse(timestampFormat, created)
	if err != nil {
		return PhotoDataImportRun{}, fmt.Errorf("photo library: parse package import run creation time: %w", err)
	}
	run.UpdatedAt, err = time.Parse(timestampFormat, updated)
	if err != nil {
		return PhotoDataImportRun{}, fmt.Errorf("photo library: parse package import run update time: %w", err)
	}
	run.FolderMappings, err = listPhotoDataImportFolderMappings(ctx, r.db, run.ID, libraryID)
	if err != nil {
		return PhotoDataImportRun{}, err
	}
	return run, nil
}

func (r *SQLRepository) ListPhotoDataImportRuns(ctx context.Context, owner, libraryID string, limit int, rawCursor string) ([]PhotoDataImportRun, string, error) {
	if strings.TrimSpace(owner) == "" || strings.TrimSpace(libraryID) == "" || limit < 1 || limit > maxPageSize {
		return nil, "", ErrInvalid
	}
	cursor := photoDataImportRunCursor{}
	if rawCursor != "" {
		encoded, err := base64.RawURLEncoding.DecodeString(rawCursor)
		if err != nil || len(encoded) > 2048 || json.Unmarshal(encoded, &cursor) != nil || cursor.Version != 1 || cursor.LibraryID != libraryID || cursor.RunID == "" {
			return nil, "", ErrInvalidCursor
		}
		if _, err := time.Parse(timestampFormat, cursor.CreatedAt); err != nil {
			return nil, "", ErrInvalidCursor
		}
	}
	query := `SELECT r.id,r.library_id,r.format_version,r.package_fingerprint,r.destination_folder_id,r.expected_asset_count,r.expected_record_count,r.review_conflict_policy,r.override_conflict_policy,r.status,
(SELECT COUNT(*) FROM photo_data_import_record d WHERE d.run_id=r.id AND d.library_id=r.library_id),
(SELECT COUNT(*) FROM photo_data_import_asset a WHERE a.run_id=r.id AND a.library_id=r.library_id AND a.state<>'pending'),r.created_at,r.updated_at
FROM photo_data_import_run r JOIN photo_library l ON l.id=r.library_id WHERE l.owner_key=? AND r.library_id=?`
	args := []any{owner, libraryID}
	if rawCursor != "" {
		query += ` AND (r.created_at<? OR (r.created_at=? AND r.id<?))`
		args = append(args, cursor.CreatedAt, cursor.CreatedAt, cursor.RunID)
	}
	query += ` ORDER BY r.created_at DESC,r.id DESC LIMIT ?`
	args = append(args, limit+1)
	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, "", fmt.Errorf("photo library: list package import runs: %w", err)
	}
	defer rows.Close()
	runs := make([]PhotoDataImportRun, 0, limit+1)
	for rows.Next() {
		var run PhotoDataImportRun
		var created, updated string
		if err := rows.Scan(&run.ID, &run.LibraryID, &run.FormatVersion, &run.PackageFingerprint, &run.DestinationFolderID, &run.ExpectedAssetCount, &run.ExpectedRecordCount, &run.ReviewConflictPolicy, &run.OverrideConflictPolicy, &run.Status, &run.ProcessedRecordCount, &run.ProcessedAssetCount, &created, &updated); err != nil {
			return nil, "", fmt.Errorf("photo library: scan package import run: %w", err)
		}
		run.CreatedAt, err = time.Parse(timestampFormat, created)
		if err != nil {
			return nil, "", fmt.Errorf("photo library: parse package import run creation time: %w", err)
		}
		run.UpdatedAt, err = time.Parse(timestampFormat, updated)
		if err != nil {
			return nil, "", fmt.Errorf("photo library: parse package import run update time: %w", err)
		}
		runs = append(runs, run)
	}
	if err := rows.Err(); err != nil {
		return nil, "", fmt.Errorf("photo library: read package import runs: %w", err)
	}
	next := ""
	if len(runs) > limit {
		last := runs[limit-1]
		encoded, _ := json.Marshal(photoDataImportRunCursor{Version: 1, LibraryID: libraryID, CreatedAt: last.CreatedAt.Format(timestampFormat), RunID: last.ID})
		next = base64.RawURLEncoding.EncodeToString(encoded)
		runs = runs[:limit]
	}
	return runs, next, nil
}

func (r *SQLRepository) ResumePhotoDataImportRun(ctx context.Context, owner, libraryID, runID string) (PhotoDataImportRunLease, error) {
	if strings.TrimSpace(owner) == "" || strings.TrimSpace(libraryID) == "" || strings.TrimSpace(runID) == "" {
		return PhotoDataImportRunLease{}, ErrInvalid
	}
	now := time.Now().UTC()
	lease := newImportRunLease(runID, now)
	result, err := r.db.ExecContext(ctx, `UPDATE photo_data_import_run SET lease_token=?,lease_expires_at=?,updated_at=? WHERE id=? AND library_id=? AND status='running' AND lease_expires_at<=? AND EXISTS(SELECT 1 FROM photo_library WHERE id=? AND owner_key=?)`, lease.LeaseToken, lease.LeaseExpiresAt.Format(timestampFormat), now.Format(timestampFormat), runID, libraryID, now.Format(timestampFormat), libraryID, owner)
	if err != nil {
		return PhotoDataImportRunLease{}, fmt.Errorf("photo library: resume package import run: %w", err)
	}
	changed, err := result.RowsAffected()
	if err != nil {
		return PhotoDataImportRunLease{}, err
	}
	if changed != 1 {
		if _, getErr := r.GetPhotoDataImportRun(ctx, owner, libraryID, runID); getErr != nil {
			return PhotoDataImportRunLease{}, getErr
		}
		return PhotoDataImportRunLease{}, ErrLeaseConflict
	}
	run, err := r.GetPhotoDataImportRun(ctx, owner, libraryID, runID)
	if err != nil {
		return PhotoDataImportRunLease{}, err
	}
	return PhotoDataImportRunLease{Run: run, LeaseToken: lease.LeaseToken, LeaseExpiresAt: lease.LeaseExpiresAt}, nil
}

func (r *SQLRepository) RegisterPhotoDataImportAssets(ctx context.Context, owner, libraryID, runID string, batch PhotoDataImportAssetManifestBatch) ([]PhotoDataImportAsset, error) {
	if strings.TrimSpace(owner) == "" || strings.TrimSpace(libraryID) == "" || strings.TrimSpace(runID) == "" || !validImportRunLease(batch.LeaseToken) || !validDataImportFingerprint(batch.PackageFingerprint) || len(batch.Items) == 0 || len(batch.Items) > maxPhotoDataImportRecordsPerBatch {
		return nil, ErrInvalid
	}
	seen := make(map[int]struct{}, len(batch.Items))
	seenKeys := make(map[string]struct{}, len(batch.Items))
	for _, item := range batch.Items {
		if item.AssetSequence < 1 || !validDataImportAssetKey(item.AssetKey) || item.AssetKey != "sha256:"+item.SHA256 || !validDataImportFingerprint(item.SHA256) || item.SizeBytes <= 0 || item.SizeBytes > 64<<20 || !validPhotoDataImportFormat(item.Format) {
			return nil, ErrInvalid
		}
		if _, ok := seen[item.AssetSequence]; ok {
			return nil, ErrInvalid
		}
		seen[item.AssetSequence] = struct{}{}
		if _, ok := seenKeys[item.AssetKey]; ok {
			return nil, ErrInvalid
		}
		seenKeys[item.AssetKey] = struct{}{}
	}
	transactor, ok := r.db.(sqlTransactor)
	if !ok {
		return nil, errors.New("photo library: package asset registration requires transactional database")
	}
	tx, err := transactor.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("photo library: begin package asset registration: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	var expected int
	var fingerprint, expiry string
	err = tx.QueryRowContext(ctx, `SELECT r.expected_asset_count,r.package_fingerprint,r.lease_expires_at FROM photo_data_import_run r JOIN photo_library l ON l.id=r.library_id WHERE r.id=? AND r.library_id=? AND r.status='running' AND r.lease_token=? AND l.owner_key=?`, runID, libraryID, batch.LeaseToken, owner).Scan(&expected, &fingerprint, &expiry)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrLeaseConflict
	}
	if err != nil {
		return nil, fmt.Errorf("photo library: verify package asset manifest lease: %w", err)
	}
	now := time.Now().UTC()
	parsedExpiry, err := time.Parse(timestampFormat, expiry)
	if err != nil || !parsedExpiry.After(now) {
		return nil, ErrLeaseConflict
	}
	if fingerprint != batch.PackageFingerprint {
		return nil, ErrInvalid
	}
	results := make([]PhotoDataImportAsset, 0, len(batch.Items))
	for _, item := range batch.Items {
		if item.AssetSequence > expected {
			return nil, ErrInvalid
		}
		var existing PhotoDataImportAsset
		var updated string
		err := tx.QueryRowContext(ctx, `SELECT asset_sequence,asset_key,sha256,size_bytes,format,state,outcome_code,destination_asset_id,updated_at FROM photo_data_import_asset WHERE run_id=? AND library_id=? AND asset_sequence=?`, runID, libraryID, item.AssetSequence).Scan(&existing.AssetSequence, &existing.AssetKey, &existing.SHA256, &existing.SizeBytes, &existing.Format, &existing.State, &existing.OutcomeCode, &existing.DestinationAssetID, &updated)
		if err == nil {
			if existing.AssetKey != item.AssetKey || existing.SHA256 != item.SHA256 || existing.SizeBytes != item.SizeBytes || existing.Format != item.Format {
				return nil, ErrInvalid
			}
			existing.UpdatedAt, err = time.Parse(timestampFormat, updated)
			if err != nil {
				return nil, err
			}
			results = append(results, existing)
			continue
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return nil, fmt.Errorf("photo library: read package asset checkpoint: %w", err)
		}
		var priorSequence int
		keyErr := tx.QueryRowContext(ctx, `SELECT asset_sequence FROM photo_data_import_asset WHERE run_id=? AND library_id=? AND asset_key=?`, runID, libraryID, item.AssetKey).Scan(&priorSequence)
		if keyErr == nil {
			return nil, ErrInvalid
		}
		if !errors.Is(keyErr, sql.ErrNoRows) {
			return nil, fmt.Errorf("photo library: check duplicate package asset key: %w", keyErr)
		}
		state, code, assetID := "pending", "", ""
		var destinationSize int64
		var lifecycleState string
		lookupErr := tx.QueryRowContext(ctx, `SELECT id,size_bytes,lifecycle_state FROM photo_asset WHERE library_id=? AND sha256=?`, libraryID, item.SHA256).Scan(&assetID, &destinationSize, &lifecycleState)
		if lookupErr == nil {
			if destinationSize == item.SizeBytes {
				if lifecycleState == "active" {
					state = "already_present"
				} else {
					state, code = "destination_conflict", "destination_trashed"
				}
			} else {
				state, code = "destination_conflict", "size_mismatch"
			}
		} else if !errors.Is(lookupErr, sql.ErrNoRows) {
			return nil, fmt.Errorf("photo library: match package asset in destination: %w", lookupErr)
		}
		stamp := now.Format(timestampFormat)
		if _, err := tx.ExecContext(ctx, `INSERT INTO photo_data_import_asset(run_id,library_id,asset_sequence,asset_key,sha256,size_bytes,format,state,outcome_code,destination_asset_id,updated_at) VALUES(?,?,?,?,?,?,?,?,?,?,?)`, runID, libraryID, item.AssetSequence, item.AssetKey, item.SHA256, item.SizeBytes, item.Format, state, code, assetID, stamp); err != nil {
			return nil, fmt.Errorf("photo library: register package asset checkpoint: %w", err)
		}
		results = append(results, PhotoDataImportAsset{AssetSequence: item.AssetSequence, AssetKey: item.AssetKey, SHA256: item.SHA256, SizeBytes: item.SizeBytes, Format: item.Format, State: state, OutcomeCode: code, DestinationAssetID: assetID, UpdatedAt: now})
	}
	leaseExpiry := newImportRunLease(runID, now).LeaseExpiresAt.Format(timestampFormat)
	renewed, err := tx.ExecContext(ctx, `UPDATE photo_data_import_run SET lease_expires_at=?,updated_at=? WHERE id=? AND library_id=? AND status='running' AND lease_token=? AND lease_expires_at>?`, leaseExpiry, now.Format(timestampFormat), runID, libraryID, batch.LeaseToken, now.Format(timestampFormat))
	if err != nil {
		return nil, fmt.Errorf("photo library: renew package asset registration lease: %w", err)
	}
	if count, err := renewed.RowsAffected(); err != nil || count != 1 {
		return nil, ErrLeaseConflict
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("photo library: commit package asset registration: %w", err)
	}
	return results, nil
}

func (r *SQLRepository) ListPhotoDataImportAssets(ctx context.Context, owner, libraryID, runID string, limit, afterSequence int) ([]PhotoDataImportAsset, error) {
	if strings.TrimSpace(owner) == "" || strings.TrimSpace(libraryID) == "" || strings.TrimSpace(runID) == "" || afterSequence < 0 {
		return nil, ErrInvalid
	}
	if limit <= 0 || limit > maxPageSize {
		limit = maxPageSize
	}
	rows, err := r.db.QueryContext(ctx, `SELECT a.asset_sequence,a.asset_key,a.sha256,a.size_bytes,a.format,a.state,a.outcome_code,a.destination_asset_id,a.updated_at FROM photo_data_import_asset a JOIN photo_library l ON l.id=a.library_id WHERE a.run_id=? AND a.library_id=? AND l.owner_key=? AND a.asset_sequence>? ORDER BY a.asset_sequence LIMIT ?`, runID, libraryID, owner, afterSequence, limit)
	if err != nil {
		return nil, fmt.Errorf("photo library: list package asset checkpoints: %w", err)
	}
	defer rows.Close()
	items := make([]PhotoDataImportAsset, 0, limit)
	for rows.Next() {
		var item PhotoDataImportAsset
		var updated string
		if err := rows.Scan(&item.AssetSequence, &item.AssetKey, &item.SHA256, &item.SizeBytes, &item.Format, &item.State, &item.OutcomeCode, &item.DestinationAssetID, &updated); err != nil {
			return nil, fmt.Errorf("photo library: scan package asset checkpoint: %w", err)
		}
		item.UpdatedAt, err = time.Parse(timestampFormat, updated)
		if err != nil {
			return nil, fmt.Errorf("photo library: parse package asset checkpoint time: %w", err)
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (r *SQLRepository) ListPhotoDataImportRecords(ctx context.Context, owner, libraryID, runID string, limit, afterSequence int) ([]PhotoDataImportRecordCheckpoint, error) {
	if strings.TrimSpace(owner) == "" || strings.TrimSpace(libraryID) == "" || strings.TrimSpace(runID) == "" || afterSequence < 0 || limit < 1 || limit > maxPageSize {
		return nil, ErrInvalid
	}
	if _, err := r.GetPhotoDataImportRun(ctx, owner, libraryID, runID); err != nil {
		return nil, err
	}
	rows, err := r.db.QueryContext(ctx, `SELECT record_sequence,asset_key,record_kind,destination_asset_id,outcome,failure_code,updated_at FROM photo_data_import_record WHERE run_id=? AND library_id=? AND record_sequence>? ORDER BY record_sequence LIMIT ?`, runID, libraryID, afterSequence, limit)
	if err != nil {
		return nil, fmt.Errorf("photo library: list package record outcomes: %w", err)
	}
	defer rows.Close()
	items := make([]PhotoDataImportRecordCheckpoint, 0, limit)
	for rows.Next() {
		var item PhotoDataImportRecordCheckpoint
		var updated string
		if err := rows.Scan(&item.RecordSequence, &item.AssetKey, &item.Kind, &item.DestinationAssetID, &item.Outcome, &item.FailureCode, &updated); err != nil {
			return nil, fmt.Errorf("photo library: scan package record outcome: %w", err)
		}
		item.UpdatedAt, err = time.Parse(timestampFormat, updated)
		if err != nil {
			return nil, fmt.Errorf("photo library: parse package record outcome time: %w", err)
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("photo library: read package record outcomes: %w", err)
	}
	return items, nil
}

func (r *SQLRepository) CancelPhotoDataImportRun(ctx context.Context, owner, libraryID, runID string) error {
	if strings.TrimSpace(owner) == "" || strings.TrimSpace(libraryID) == "" || strings.TrimSpace(runID) == "" {
		return ErrInvalid
	}
	transactor, ok := r.db.(sqlTransactor)
	if !ok {
		return errors.New("photo library: package import cancellation requires transactional database")
	}
	tx, err := transactor.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("photo library: begin package import cancellation: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	now := time.Now().UTC().Format(timestampFormat)
	result, err := tx.ExecContext(ctx, `UPDATE photo_data_import_run SET status='cancelled',lease_token='',lease_expires_at='',updated_at=? WHERE id=? AND library_id=? AND status='running' AND EXISTS(SELECT 1 FROM photo_library WHERE id=? AND owner_key=?)`, now, runID, libraryID, libraryID, owner)
	if err != nil {
		return fmt.Errorf("photo library: cancel package import run: %w", err)
	}
	changed, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("photo library: count package import cancellation: %w", err)
	}
	if changed == 0 {
		var exists int
		if err := tx.QueryRowContext(ctx, `SELECT 1 FROM photo_data_import_run r JOIN photo_library l ON l.id=r.library_id WHERE r.id=? AND r.library_id=? AND l.owner_key=?`, runID, libraryID, owner).Scan(&exists); errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		} else if err != nil {
			return fmt.Errorf("photo library: verify package import run cancellation: %w", err)
		}
		return tx.Commit()
	}
	if err := recordLibraryAudit(ctx, tx, libraryID, "photo_data_import_run_cancelled", runID, "", 0, "cancelled"); err != nil {
		return err
	}
	return tx.Commit()
}

func (r *SQLRepository) GetPhotoDataImportAsset(ctx context.Context, owner, libraryID, runID string, sequence int) (PhotoDataImportAsset, error) {
	if strings.TrimSpace(owner) == "" || strings.TrimSpace(libraryID) == "" || strings.TrimSpace(runID) == "" || sequence < 1 {
		return PhotoDataImportAsset{}, ErrInvalid
	}
	var item PhotoDataImportAsset
	var updated string
	err := r.db.QueryRowContext(ctx, `SELECT a.asset_sequence,a.asset_key,a.sha256,a.size_bytes,a.format,a.state,a.outcome_code,a.destination_asset_id,a.updated_at FROM photo_data_import_asset a JOIN photo_library l ON l.id=a.library_id WHERE a.run_id=? AND a.library_id=? AND a.asset_sequence=? AND l.owner_key=?`, runID, libraryID, sequence, owner).Scan(&item.AssetSequence, &item.AssetKey, &item.SHA256, &item.SizeBytes, &item.Format, &item.State, &item.OutcomeCode, &item.DestinationAssetID, &updated)
	if errors.Is(err, sql.ErrNoRows) {
		return PhotoDataImportAsset{}, ErrNotFound
	}
	if err != nil {
		return PhotoDataImportAsset{}, fmt.Errorf("photo library: get package asset checkpoint: %w", err)
	}
	item.UpdatedAt, err = time.Parse(timestampFormat, updated)
	if err != nil {
		return PhotoDataImportAsset{}, err
	}
	return item, nil
}

func (r *SQLRepository) GetPhotoDataImportAssetForUpload(ctx context.Context, owner, libraryID, runID string, sequence int, leaseToken, packageFingerprint, assetKey string) (PhotoDataImportAsset, error) {
	if strings.TrimSpace(owner) == "" || strings.TrimSpace(libraryID) == "" || strings.TrimSpace(runID) == "" || sequence < 1 || !validImportRunLease(leaseToken) || !validDataImportFingerprint(packageFingerprint) || !validDataImportAssetKey(assetKey) {
		return PhotoDataImportAsset{}, ErrInvalid
	}
	var item PhotoDataImportAsset
	var status, storedToken, storedExpiry, storedFingerprint, updated string
	err := r.db.QueryRowContext(ctx, "SELECT a.asset_sequence,a.asset_key,a.sha256,a.size_bytes,a.format,a.state,a.outcome_code,a.destination_asset_id,a.updated_at,\n"+
		"r.status,r.lease_token,r.lease_expires_at,r.package_fingerprint\n"+
		"FROM photo_data_import_asset a\n"+
		"JOIN photo_data_import_run r ON r.id=a.run_id AND r.library_id=a.library_id\n"+
		"JOIN photo_library l ON l.id=r.library_id\n"+
		"WHERE a.run_id=? AND a.library_id=? AND a.asset_sequence=? AND l.owner_key=?", runID, libraryID, sequence, owner).Scan(
		&item.AssetSequence, &item.AssetKey, &item.SHA256, &item.SizeBytes, &item.Format, &item.State, &item.OutcomeCode, &item.DestinationAssetID, &updated,
		&status, &storedToken, &storedExpiry, &storedFingerprint)
	if errors.Is(err, sql.ErrNoRows) {
		return PhotoDataImportAsset{}, ErrNotFound
	}
	if err != nil {
		return PhotoDataImportAsset{}, fmt.Errorf("photo library: verify package asset upload lease: %w", err)
	}
	expires, err := time.Parse(timestampFormat, storedExpiry)
	if err != nil || status != "running" || storedToken != leaseToken || !expires.After(time.Now().UTC()) {
		return PhotoDataImportAsset{}, ErrLeaseConflict
	}
	if storedFingerprint != packageFingerprint || item.AssetKey != assetKey || item.State != "pending" {
		return PhotoDataImportAsset{}, ErrInvalid
	}
	item.UpdatedAt, err = time.Parse(timestampFormat, updated)
	if err != nil {
		return PhotoDataImportAsset{}, fmt.Errorf("photo library: parse package upload checkpoint time: %w", err)
	}
	return item, nil
}

func (r *SQLRepository) LinkExistingPhotoDataImportAsset(ctx context.Context, owner, libraryID, runID string, sequence int, input PhotoDataImportAssetLinkRequest) (PhotoDataImportAsset, error) {
	if strings.TrimSpace(owner) == "" || strings.TrimSpace(libraryID) == "" || strings.TrimSpace(runID) == "" || sequence < 1 || !validImportRunLease(input.LeaseToken) || !validDataImportFingerprint(input.PackageFingerprint) {
		return PhotoDataImportAsset{}, ErrInvalid
	}
	transactor, ok := r.db.(sqlTransactor)
	if !ok {
		return PhotoDataImportAsset{}, errors.New("photo library: package asset linking requires transactional database")
	}
	tx, err := transactor.BeginTx(ctx, nil)
	if err != nil {
		return PhotoDataImportAsset{}, fmt.Errorf("photo library: begin existing package asset link: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	var destinationFolderID, fingerprint, token, expiry, ownerForLibrary string
	var status string
	err = tx.QueryRowContext(ctx, `SELECT r.destination_folder_id,r.package_fingerprint,r.lease_token,r.lease_expires_at,r.status,l.owner_key FROM photo_data_import_run r JOIN photo_library l ON l.id=r.library_id WHERE r.id=? AND r.library_id=?`, runID, libraryID).Scan(&destinationFolderID, &fingerprint, &token, &expiry, &status, &ownerForLibrary)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && ownerForLibrary != owner) {
		return PhotoDataImportAsset{}, ErrNotFound
	}
	if err != nil {
		return PhotoDataImportAsset{}, fmt.Errorf("photo library: verify package asset link run: %w", err)
	}
	now := time.Now().UTC()
	parsedExpiry, err := time.Parse(timestampFormat, expiry)
	if status != "running" || fingerprint != input.PackageFingerprint || token != input.LeaseToken || err != nil || !parsedExpiry.After(now) {
		return PhotoDataImportAsset{}, ErrLeaseConflict
	}
	var item PhotoDataImportAsset
	var updated string
	err = tx.QueryRowContext(ctx, `SELECT asset_sequence,asset_key,sha256,size_bytes,format,state,outcome_code,destination_asset_id,updated_at FROM photo_data_import_asset WHERE run_id=? AND library_id=? AND asset_sequence=?`, runID, libraryID, sequence).Scan(&item.AssetSequence, &item.AssetKey, &item.SHA256, &item.SizeBytes, &item.Format, &item.State, &item.OutcomeCode, &item.DestinationAssetID, &updated)
	if errors.Is(err, sql.ErrNoRows) {
		return PhotoDataImportAsset{}, ErrNotFound
	}
	if err != nil {
		return PhotoDataImportAsset{}, fmt.Errorf("photo library: read existing package asset checkpoint: %w", err)
	}
	item.UpdatedAt, err = time.Parse(timestampFormat, updated)
	if err != nil {
		return PhotoDataImportAsset{}, err
	}
	if item.State != "already_present" {
		return PhotoDataImportAsset{}, ErrInvalid
	}
	var size int64
	var lifecycle string
	err = tx.QueryRowContext(ctx, `SELECT size_bytes,lifecycle_state FROM photo_asset WHERE id=? AND library_id=? AND sha256=?`, item.DestinationAssetID, libraryID, item.SHA256).Scan(&size, &lifecycle)
	if errors.Is(err, sql.ErrNoRows) {
		return PhotoDataImportAsset{}, ErrNotFound
	}
	if err != nil {
		return PhotoDataImportAsset{}, fmt.Errorf("photo library: verify existing destination asset: %w", err)
	}
	if size != item.SizeBytes || lifecycle != "active" {
		return PhotoDataImportAsset{}, ErrInvalid
	}
	path := photoDataImportRelativePath(item.SHA256, item.Format)
	var mappedAssetID string
	err = tx.QueryRowContext(ctx, `SELECT asset_id FROM photo_asset_location WHERE library_id=? AND source_folder_id=? AND relative_path=?`, libraryID, destinationFolderID, path).Scan(&mappedAssetID)
	locationExists := err == nil
	if err == nil && mappedAssetID != item.DestinationAssetID {
		return PhotoDataImportAsset{}, ErrSourcePathExists
	}
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return PhotoDataImportAsset{}, fmt.Errorf("photo library: check package location path: %w", err)
	}
	stamp := now.Format(timestampFormat)
	inserted, err := tx.ExecContext(ctx, `INSERT INTO photo_asset_location(id,library_id,source_folder_id,asset_id,relative_path,source_modified_at,imported_at)
SELECT ?,f.library_id,f.id,?,?, '',? FROM photo_source_folder f JOIN photo_library l ON l.id=f.library_id
WHERE f.id=? AND f.library_id=? AND f.removed_at IS NULL AND l.owner_key=?
ON CONFLICT(source_folder_id,relative_path) DO NOTHING`, uuid.NewString(), item.DestinationAssetID, path, stamp, destinationFolderID, libraryID, owner)
	if err != nil {
		return PhotoDataImportAsset{}, fmt.Errorf("photo library: link package asset to destination folder: %w", err)
	}
	if count, err := inserted.RowsAffected(); err != nil || (!locationExists && count != 1) {
		return PhotoDataImportAsset{}, ErrNotFound
	}
	if !locationExists {
		if err := recordLibraryAudit(ctx, tx, libraryID, "asset_imported", item.DestinationAssetID, destinationFolderID, 1, "package_duplicate_link"); err != nil {
			return PhotoDataImportAsset{}, err
		}
	}
	leaseExpiry := now.Add(importRunLeaseDuration).Format(timestampFormat)
	renewed, err := tx.ExecContext(ctx, `UPDATE photo_data_import_run SET lease_expires_at=?,updated_at=? WHERE id=? AND library_id=? AND status='running' AND lease_token=? AND lease_expires_at>?`, leaseExpiry, stamp, runID, libraryID, input.LeaseToken, stamp)
	if err != nil {
		return PhotoDataImportAsset{}, fmt.Errorf("photo library: renew package asset link lease: %w", err)
	}
	if count, err := renewed.RowsAffected(); err != nil || count != 1 {
		return PhotoDataImportAsset{}, ErrLeaseConflict
	}
	if err := tx.Commit(); err != nil {
		return PhotoDataImportAsset{}, fmt.Errorf("photo library: commit existing package asset link: %w", err)
	}
	item.UpdatedAt = now
	return item, nil
}

func validPhotoDataImportFormat(value string) bool {
	switch value {
	case "jpeg", "png", "gif", "webp", "avif", "heic", "tiff", "bmp":
		return true
	default:
		return false
	}
}

func photoDataImportRelativePath(digest, format string) string {
	return "photos/" + digest + "." + format
}

func (r *SQLRepository) ApplyPhotoDataImportRecords(ctx context.Context, owner, libraryID, runID string, batch PhotoDataImportRecordBatch) ([]PhotoDataImportRecordResult, error) {
	if strings.TrimSpace(owner) == "" || strings.TrimSpace(libraryID) == "" || strings.TrimSpace(runID) == "" || !validImportRunLease(batch.LeaseToken) || !validDataImportFingerprint(batch.PackageFingerprint) || len(batch.Records) == 0 || len(batch.Records) > maxPhotoDataImportRecordsPerBatch {
		return nil, ErrInvalid
	}
	records := batch.Records
	transactor, ok := r.db.(sqlTransactor)
	if !ok {
		return nil, errors.New("photo library: package import requires transactional database")
	}
	tx, err := transactor.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("photo library: begin package import batch: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	var expected, expectedAssets int
	var reviewPolicy, overridePolicy string
	var expiry, packageFingerprint string
	err = tx.QueryRowContext(ctx, `SELECT r.expected_record_count,r.expected_asset_count,r.review_conflict_policy,r.override_conflict_policy,r.lease_expires_at,r.package_fingerprint FROM photo_data_import_run r JOIN photo_library l ON l.id=r.library_id WHERE r.id=? AND r.library_id=? AND r.status='running' AND r.lease_token=? AND l.owner_key=?`, runID, libraryID, batch.LeaseToken, owner).Scan(&expected, &expectedAssets, &reviewPolicy, &overridePolicy, &expiry, &packageFingerprint)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrLeaseConflict
	}
	if err != nil {
		return nil, fmt.Errorf("photo library: verify package import lease: %w", err)
	}
	if packageFingerprint != batch.PackageFingerprint {
		return nil, ErrInvalid
	}
	now := time.Now().UTC()
	parsedExpiry, err := time.Parse(timestampFormat, expiry)
	if err != nil || !parsedExpiry.After(now) {
		return nil, ErrLeaseConflict
	}
	var registered, pending int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*),COALESCE(SUM(CASE WHEN state='pending' THEN 1 ELSE 0 END),0) FROM photo_data_import_asset WHERE run_id=? AND library_id=?`, runID, libraryID).Scan(&registered, &pending); err != nil {
		return nil, fmt.Errorf("photo library: inspect package asset checkpoints before records: %w", err)
	}
	if registered != 0 && registered != expectedAssets {
		return nil, ErrInvalid
	}
	if pending > 0 || (expectedAssets > 0 && registered == 0) {
		return nil, ErrInvalid
	}
	results := make([]PhotoDataImportRecordResult, 0, len(records))
	seen := make(map[int]struct{}, len(records))
	for _, record := range records {
		if record.RecordSequence < 1 || record.RecordSequence > expected || !validDataImportAssetKey(record.AssetKey) || len(record.Kind) == 0 || len(record.Kind) > 64 || len(record.Payload) == 0 || len(record.Payload) > maxPhotoDataImportRecordBytes || !json.Valid(record.Payload) {
			return nil, ErrInvalid
		}
		if _, exists := seen[record.RecordSequence]; exists {
			return nil, ErrInvalid
		}
		seen[record.RecordSequence] = struct{}{}
		canonicalPayload := record.Payload
		if record.Kind == "category_suggestion" {
			var source struct {
				Category               string   `json:"category"`
				EvidenceLabels         []string `json:"evidence_labels"`
				Confidence             float64  `json:"confidence"`
				ModelID                string   `json:"model_id"`
				ModelVersion           string   `json:"model_version"`
				ArtifactIdentityStatus string   `json:"artifact_identity_status"`
				ArtifactID             string   `json:"artifact_id"`
				ArtifactRevision       string   `json:"artifact_revision"`
				ArtifactDigestKind     string   `json:"artifact_digest_kind"`
				ArtifactDigest         string   `json:"artifact_digest"`
				ReviewState            string   `json:"review_state"`
				CreatedAt              string   `json:"created_at"`
			}
			if err := json.Unmarshal(record.Payload, &source); err != nil {
				return nil, ErrInvalid
			}
			var err error
			canonicalPayload, err = json.Marshal(source)
			if err != nil {
				return nil, fmt.Errorf("photo library: canonicalize imported category evidence: %w", err)
			}
		}
		if record.Kind == "tag" {
			var source struct {
				Label            string  `json:"label"`
				NormalizedLabel  string  `json:"normalized_label"`
				AssignmentSource string  `json:"assignment_source"`
				Confidence       float64 `json:"confidence"`
				ModelID          string  `json:"model_id"`
				ReviewState      string  `json:"review_state"`
				CreatedAt        string  `json:"created_at"`
				RemovedAt        *string `json:"removed_at"`
			}
			if err := json.Unmarshal(record.Payload, &source); err != nil {
				return nil, ErrInvalid
			}
			var err error
			canonicalPayload, err = json.Marshal(source)
			if err != nil {
				return nil, fmt.Errorf("photo library: canonicalize imported tag evidence: %w", err)
			}
		}
		if record.Kind == "face_region" || record.Kind == "pet_region" {
			var err error
			canonicalPayload, err = canonicalPhotoDataImportRegionPayload(record.Kind, record.Payload)
			if err != nil {
				return nil, fmt.Errorf("photo library: canonicalize imported region evidence: %w", err)
			}
		}
		if record.Kind == "asset_state_evidence" {
			var fields map[string]json.RawMessage
			if err := json.Unmarshal(record.Payload, &fields); err != nil {
				return nil, ErrInvalid
			}
			delete(fields, "source_evidence_package_fingerprint")
			delete(fields, "source_evidence_record_sequence")
			var err error
			canonicalPayload, err = json.Marshal(fields)
			if err != nil {
				return nil, fmt.Errorf("photo library: canonicalize imported asset-state evidence: %w", err)
			}
		}
		payloadHash := sha256.Sum256(canonicalPayload)
		payloadDigest := hex.EncodeToString(payloadHash[:])
		prior := PhotoDataImportRecordResult{RecordSequence: record.RecordSequence, AssetKey: record.AssetKey, Kind: record.Kind}
		var priorKey, priorKind, priorHash string
		lookupErr := tx.QueryRowContext(ctx, `SELECT asset_key,record_kind,payload_sha256,outcome,failure_code FROM photo_data_import_record WHERE run_id=? AND record_sequence=?`, runID, record.RecordSequence).Scan(&priorKey, &priorKind, &priorHash, &prior.Outcome, &prior.FailureCode)
		if lookupErr == nil {
			if priorKey != record.AssetKey || priorKind != record.Kind || priorHash != payloadDigest {
				return nil, ErrInvalid
			}
			results = append(results, prior)
			continue
		}
		if !errors.Is(lookupErr, sql.ErrNoRows) {
			return nil, fmt.Errorf("photo library: read package import checkpoint: %w", lookupErr)
		}
		applied, applyErr := applyOnePhotoDataImportRecord(ctx, tx, owner, libraryID, runID, packageFingerprint, record, reviewPolicy, overridePolicy, now)
		if applyErr != nil {
			return nil, applyErr
		}
		if applied.Outcome == "" {
			return nil, fmt.Errorf("photo library: apply package record returned no outcome")
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO photo_data_import_record(run_id,library_id,record_sequence,asset_key,record_kind,payload_sha256,destination_asset_id,outcome,failure_code,updated_at) VALUES(?,?,?,?,?,?,?,?,?,?)`, runID, libraryID, record.RecordSequence, record.AssetKey, record.Kind, payloadDigest, applied.DestinationAssetID, applied.Outcome, applied.FailureCode, now.Format(timestampFormat)); err != nil {
			return nil, fmt.Errorf("photo library: checkpoint package record: %w", err)
		}
		results = append(results, PhotoDataImportRecordResult{RecordSequence: record.RecordSequence, AssetKey: record.AssetKey, Kind: record.Kind, Outcome: applied.Outcome, FailureCode: applied.FailureCode})
	}
	completedAt := time.Now().UTC()
	renewedExpiry := completedAt.Add(importRunLeaseDuration).Format(timestampFormat)
	result, err := tx.ExecContext(ctx, `UPDATE photo_data_import_run SET lease_expires_at=?,updated_at=? WHERE id=? AND library_id=? AND status='running' AND lease_token=? AND lease_expires_at>?`, renewedExpiry, completedAt.Format(timestampFormat), runID, libraryID, batch.LeaseToken, completedAt.Format(timestampFormat))
	if err != nil {
		return nil, fmt.Errorf("photo library: touch package import run: %w", err)
	}
	changed, err := result.RowsAffected()
	if err != nil {
		return nil, err
	}
	if changed != 1 {
		return nil, ErrLeaseConflict
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("photo library: commit package import batch: %w", err)
	}
	return results, nil
}

type photoDataImportRecordApply struct {
	Outcome            string
	FailureCode        string
	DestinationAssetID string
}

func applyOnePhotoDataImportRecord(ctx context.Context, tx SQLExecutor, owner, libraryID, runID, packageFingerprint string, record PhotoDataImportRecordInput, reviewPolicy, overridePolicy string, now time.Time) (photoDataImportRecordApply, error) {
	if record.Kind != "review" && record.Kind != "category_suggestion" && record.Kind != "category_override" && record.Kind != "album" && record.Kind != "tag" && record.Kind != "subject" && record.Kind != "location" && record.Kind != "face_region" && record.Kind != "pet_region" && record.Kind != "asset_state_evidence" {
		return photoDataImportRecordApply{Outcome: "unsupported_kind"}, nil
	}
	digest := strings.TrimPrefix(record.AssetKey, "sha256:")
	var expectedSize, actualSize int64
	var assetState, destinationAssetID string
	err := tx.QueryRowContext(ctx, `SELECT size_bytes,state,destination_asset_id FROM photo_data_import_asset WHERE run_id=? AND library_id=? AND asset_key=?`, runID, libraryID, record.AssetKey).Scan(&expectedSize, &assetState, &destinationAssetID)
	if errors.Is(err, sql.ErrNoRows) {
		return photoDataImportRecordApply{Outcome: "invalid_record"}, nil
	}
	if err != nil {
		return photoDataImportRecordApply{}, fmt.Errorf("photo library: resolve package asset checkpoint: %w", err)
	}
	if assetState == "destination_conflict" {
		return photoDataImportRecordApply{Outcome: "destination_conflict", DestinationAssetID: destinationAssetID}, nil
	}
	var assetID string
	err = tx.QueryRowContext(ctx, `SELECT a.id,a.size_bytes FROM photo_asset a JOIN photo_library l ON l.id=a.library_id WHERE a.library_id=? AND l.owner_key=? AND a.sha256=?`, libraryID, owner, digest).Scan(&assetID, &actualSize)
	if errors.Is(err, sql.ErrNoRows) {
		return photoDataImportRecordApply{Outcome: "missing_asset"}, nil
	}
	if err != nil {
		return photoDataImportRecordApply{}, fmt.Errorf("photo library: find asset for package record: %w", err)
	}
	if actualSize != expectedSize {
		return photoDataImportRecordApply{Outcome: "destination_conflict", DestinationAssetID: assetID}, nil
	}
	stamp := now.Format(timestampFormat)
	switch record.Kind {
	case "category_suggestion":
		var source struct {
			Category                         string   `json:"category"`
			EvidenceLabels                   []string `json:"evidence_labels"`
			Confidence                       float64  `json:"confidence"`
			ModelID                          string   `json:"model_id"`
			ModelVersion                     string   `json:"model_version"`
			ArtifactIdentityStatus           string   `json:"artifact_identity_status"`
			ArtifactID                       string   `json:"artifact_id"`
			ArtifactRevision                 string   `json:"artifact_revision"`
			ArtifactDigestKind               string   `json:"artifact_digest_kind"`
			ArtifactDigest                   string   `json:"artifact_digest"`
			ReviewState                      string   `json:"review_state"`
			CreatedAt                        string   `json:"created_at"`
			SourceEvidencePackageFingerprint string   `json:"source_evidence_package_fingerprint"`
			SourceEvidenceRecordSequence     int      `json:"source_evidence_record_sequence"`
		}
		if decodeStrictDataImportPayload(record.Payload, &source) != nil || !photocategories.IsKnown(source.Category) || source.EvidenceLabels == nil || len(source.EvidenceLabels) > 32 || source.Confidence < 0 || source.Confidence > 1 || strings.TrimSpace(source.ModelID) == "" || len(source.ModelID) > 120 || len(source.ModelVersion) > 1024 || (source.ReviewState != "suggested" && source.ReviewState != "accepted" && source.ReviewState != "rejected") || !validPhotoDataImportTimestamp(source.CreatedAt) {
			failureCode := "payload_invalid"
			if source.Category != "" && !photocategories.IsKnown(source.Category) {
				failureCode = "unsupported_category"
			}
			return photoDataImportRecordApply{Outcome: "invalid_record", FailureCode: failureCode, DestinationAssetID: assetID}, nil
		}
		for _, label := range source.EvidenceLabels {
			if !utf8.ValidString(label) || strings.ContainsRune(label, 0) || utf8.RuneCountInString(label) == 0 || utf8.RuneCountInString(label) > 200 {
				return photoDataImportRecordApply{Outcome: "invalid_record", FailureCode: "payload_invalid", DestinationAssetID: assetID}, nil
			}
		}
		artifactFields := []string{source.ArtifactID, source.ArtifactRevision, source.ArtifactDigestKind, source.ArtifactDigest}
		for _, value := range artifactFields {
			if len(value) > 512 {
				return photoDataImportRecordApply{Outcome: "invalid_record", FailureCode: "payload_invalid", DestinationAssetID: assetID}, nil
			}
		}
		if source.ArtifactIdentityStatus != "" && source.ArtifactIdentityStatus != "verified" && source.ArtifactIdentityStatus != "unavailable" {
			return photoDataImportRecordApply{Outcome: "invalid_record", FailureCode: "payload_invalid", DestinationAssetID: assetID}, nil
		}
		if source.ArtifactIdentityStatus == "verified" {
			for _, value := range artifactFields {
				if strings.TrimSpace(value) == "" {
					return photoDataImportRecordApply{Outcome: "invalid_record", FailureCode: "payload_invalid", DestinationAssetID: assetID}, nil
				}
			}
		} else {
			for _, value := range artifactFields {
				if value != "" {
					return photoDataImportRecordApply{Outcome: "invalid_record", FailureCode: "payload_invalid", DestinationAssetID: assetID}, nil
				}
			}
		}
		sourceFingerprint := packageFingerprint
		sourceSequence := record.RecordSequence
		if source.SourceEvidencePackageFingerprint != "" || source.SourceEvidenceRecordSequence != 0 {
			if !validDataImportFingerprint(source.SourceEvidencePackageFingerprint) || source.SourceEvidenceRecordSequence < 1 || source.SourceEvidenceRecordSequence > maxPhotoDataImportRecordCount {
				return photoDataImportRecordApply{Outcome: "invalid_record", FailureCode: "payload_invalid", DestinationAssetID: assetID}, nil
			}
			sourceFingerprint = source.SourceEvidencePackageFingerprint
			sourceSequence = source.SourceEvidenceRecordSequence
		}
		evidenceJSON, err := json.Marshal(source.EvidenceLabels)
		if err != nil {
			return photoDataImportRecordApply{}, fmt.Errorf("photo library: encode imported category evidence: %w", err)
		}
		canonicalPayload, err := json.Marshal(struct {
			Category               string   `json:"category"`
			EvidenceLabels         []string `json:"evidence_labels"`
			Confidence             float64  `json:"confidence"`
			ModelID                string   `json:"model_id"`
			ModelVersion           string   `json:"model_version"`
			ArtifactIdentityStatus string   `json:"artifact_identity_status"`
			ArtifactID             string   `json:"artifact_id"`
			ArtifactRevision       string   `json:"artifact_revision"`
			ArtifactDigestKind     string   `json:"artifact_digest_kind"`
			ArtifactDigest         string   `json:"artifact_digest"`
			ReviewState            string   `json:"review_state"`
			CreatedAt              string   `json:"created_at"`
		}{source.Category, source.EvidenceLabels, source.Confidence, source.ModelID, source.ModelVersion, source.ArtifactIdentityStatus, source.ArtifactID, source.ArtifactRevision, source.ArtifactDigestKind, source.ArtifactDigest, source.ReviewState, source.CreatedAt})
		if err != nil {
			return photoDataImportRecordApply{}, fmt.Errorf("photo library: canonicalize stored category evidence: %w", err)
		}
		payloadHash := sha256.Sum256(canonicalPayload)
		payloadDigest := hex.EncodeToString(payloadHash[:])
		createdAt := now.Format(timestampFormat)
		inserted, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO photo_imported_category_evidence(
library_id,asset_id,source_package_fingerprint,source_record_sequence,source_asset_key,source_payload_sha256,evidence_status,category,evidence_labels_json,source_confidence,
source_model_id,source_model_version,source_artifact_identity_claim,source_artifact_id,source_artifact_revision,source_artifact_digest_kind,source_artifact_digest,source_review_state,source_created_at,imported_at)
SELECT ?,a.id,?,?,?,?, 'unverified_source',?,?,?,?,?,?,?,?,?,?,?,?,? FROM photo_asset a JOIN photo_library l ON l.id=a.library_id
WHERE a.id=? AND a.library_id=? AND l.owner_key=?`,
			libraryID, sourceFingerprint, sourceSequence, record.AssetKey, payloadDigest, source.Category, string(evidenceJSON), source.Confidence,
			source.ModelID, source.ModelVersion, source.ArtifactIdentityStatus, source.ArtifactID, source.ArtifactRevision, source.ArtifactDigestKind, source.ArtifactDigest, source.ReviewState, source.CreatedAt, createdAt,
			assetID, libraryID, owner)
		if err != nil {
			return photoDataImportRecordApply{}, fmt.Errorf("photo library: store imported category evidence: %w", err)
		}
		insertedCount, err := inserted.RowsAffected()
		if err != nil {
			return photoDataImportRecordApply{}, err
		}
		if insertedCount == 0 {
			var priorAssetID, priorPayloadDigest string
			if err := tx.QueryRowContext(ctx, `SELECT asset_id,source_payload_sha256 FROM photo_imported_category_evidence WHERE library_id=? AND source_package_fingerprint=? AND source_record_sequence=?`, libraryID, sourceFingerprint, sourceSequence).Scan(&priorAssetID, &priorPayloadDigest); err != nil {
				return photoDataImportRecordApply{}, fmt.Errorf("photo library: inspect prior imported category evidence: %w", err)
			}
			if priorAssetID == assetID && priorPayloadDigest == payloadDigest {
				return photoDataImportRecordApply{Outcome: "already_applied", DestinationAssetID: assetID}, nil
			}
			return photoDataImportRecordApply{Outcome: "destination_conflict", DestinationAssetID: assetID}, nil
		}
		if err := recordLibraryAudit(ctx, tx, libraryID, "category_evidence_imported", assetID, packageFingerprint, 1, "unverified_source"); err != nil {
			return photoDataImportRecordApply{}, err
		}
		return photoDataImportRecordApply{Outcome: "applied", DestinationAssetID: assetID}, nil
	case "location":
		var source struct {
			FolderLabel      string `json:"folder_label"`
			FolderArchived   bool   `json:"folder_archived"`
			RelativePath     string `json:"relative_path"`
			SourceModifiedAt string `json:"source_modified_at"`
			ImportedAt       string `json:"imported_at"`
		}
		if decodeStrictDataImportPayload(record.Payload, &source) != nil || source.FolderLabel == "" || source.FolderLabel != strings.TrimSpace(source.FolderLabel) || !utf8.ValidString(source.FolderLabel) || strings.ContainsRune(source.FolderLabel, 0) || utf8.RuneCountInString(source.FolderLabel) > 200 || !validPhotoDataImportTimestamp(source.SourceModifiedAt) || !validPhotoDataImportTimestamp(source.ImportedAt) {
			return photoDataImportRecordApply{Outcome: "invalid_record", FailureCode: "payload_invalid", DestinationAssetID: assetID}, nil
		}
		path, err := NormalizeRelativePath(source.RelativePath)
		if err != nil || path != source.RelativePath {
			return photoDataImportRecordApply{Outcome: "invalid_record", FailureCode: "payload_invalid", DestinationAssetID: assetID}, nil
		}
		var destinationFolderID string
		lookupErr := tx.QueryRowContext(ctx, `SELECT destination_folder_id FROM photo_data_import_folder_map WHERE run_id=? AND library_id=? AND source_folder_label=?`, runID, libraryID, source.FolderLabel).Scan(&destinationFolderID)
		if errors.Is(lookupErr, sql.ErrNoRows) {
			return photoDataImportRecordApply{Outcome: "unsupported_kind", DestinationAssetID: assetID}, nil
		}
		if lookupErr != nil {
			return photoDataImportRecordApply{}, fmt.Errorf("photo library: resolve mapped package source folder: %w", lookupErr)
		}
		var existingAssetID, existingModifiedAt, existingImportedAt string
		readErr := tx.QueryRowContext(ctx, `SELECT asset_id,source_modified_at,imported_at FROM photo_asset_location WHERE library_id=? AND source_folder_id=? AND relative_path=?`, libraryID, destinationFolderID, path).Scan(&existingAssetID, &existingModifiedAt, &existingImportedAt)
		if readErr == nil {
			if existingAssetID == assetID && existingModifiedAt == source.SourceModifiedAt && existingImportedAt == source.ImportedAt {
				return photoDataImportRecordApply{Outcome: "already_applied", DestinationAssetID: assetID}, nil
			}
			return photoDataImportRecordApply{Outcome: "destination_conflict", DestinationAssetID: assetID}, nil
		}
		if !errors.Is(readErr, sql.ErrNoRows) {
			return photoDataImportRecordApply{}, fmt.Errorf("photo library: inspect mapped package location: %w", readErr)
		}
		inserted, err := tx.ExecContext(ctx, `INSERT INTO photo_asset_location(id,library_id,source_folder_id,asset_id,relative_path,source_modified_at,imported_at)
SELECT ?,f.library_id,f.id,a.id,?,?,? FROM photo_source_folder f JOIN photo_library l ON l.id=f.library_id
JOIN photo_asset a ON a.id=? AND a.library_id=f.library_id
WHERE f.id=? AND f.library_id=? AND f.removed_at IS NULL AND l.owner_key=?`, uuid.NewString(), path, source.SourceModifiedAt, source.ImportedAt, assetID, destinationFolderID, libraryID, owner)
		if err != nil {
			return photoDataImportRecordApply{}, fmt.Errorf("photo library: apply mapped package location: %w", err)
		}
		changed, err := inserted.RowsAffected()
		if err != nil {
			return photoDataImportRecordApply{}, err
		}
		if changed != 1 {
			return photoDataImportRecordApply{Outcome: "destination_conflict", DestinationAssetID: assetID}, nil
		}
		if err := recordLibraryAudit(ctx, tx, libraryID, "package_import_location_added", assetID, destinationFolderID, 1, "package_import"); err != nil {
			return photoDataImportRecordApply{}, err
		}
		return photoDataImportRecordApply{Outcome: "applied", DestinationAssetID: assetID}, nil
	case "face_region", "pet_region":
		var source struct {
			Index                            int      `json:"index"`
			X                                float64  `json:"x"`
			Y                                float64  `json:"y"`
			Width                            float64  `json:"width"`
			Height                           float64  `json:"height"`
			Confidence                       *float64 `json:"confidence"`
			DetectorID                       string   `json:"detector_id"`
			DetectorRevision                 string   `json:"detector_revision"`
			Label                            string   `json:"label"`
			ModelID                          string   `json:"model_id"`
			ModelVersion                     string   `json:"model_version"`
			CreatedAt                        string   `json:"created_at"`
			SubjectKind                      string   `json:"subject_kind"`
			SubjectLabel                     string   `json:"subject_label"`
			SubjectNormalizedLabel           string   `json:"subject_normalized_label"`
			SourceEvidencePackageFingerprint string   `json:"source_evidence_package_fingerprint"`
			SourceEvidenceRecordSequence     int      `json:"source_evidence_record_sequence"`
		}
		if !validPhotoDataImportRegionShape(record.Kind, record.Payload) || decodeStrictDataImportPayload(record.Payload, &source) != nil || source.Index < 0 || source.X < 0 || source.Y < 0 || source.Width <= 0 || source.Height <= 0 || source.X+source.Width > 1.000001 || source.Y+source.Height > 1.000001 || !validPhotoDataImportTimestamp(source.CreatedAt) {
			return photoDataImportRecordApply{Outcome: "invalid_record", FailureCode: "payload_invalid", DestinationAssetID: assetID}, nil
		}
		regionKind := "face"
		if record.Kind == "face_region" {
			if source.Confidence == nil || *source.Confidence < 0 || *source.Confidence > 1 || len(source.DetectorID) > 256 || len(source.DetectorRevision) > 256 {
				return photoDataImportRecordApply{Outcome: "invalid_record", FailureCode: "payload_invalid", DestinationAssetID: assetID}, nil
			}
		} else {
			regionKind = "pet"
			if (source.Confidence != nil && (*source.Confidence < 0 || *source.Confidence > 1)) || len(source.Label) > 256 || len(source.ModelID) > 256 || len(source.ModelVersion) > 1024 {
				return photoDataImportRecordApply{Outcome: "invalid_record", FailureCode: "payload_invalid", DestinationAssetID: assetID}, nil
			}
		}
		if (source.SubjectKind == "") != (source.SubjectLabel == "") || (source.SubjectKind != "" && source.SubjectKind != "person" && source.SubjectKind != "pet") || (source.SubjectLabel == "") != (source.SubjectNormalizedLabel == "") {
			return photoDataImportRecordApply{Outcome: "invalid_record", FailureCode: "payload_invalid", DestinationAssetID: assetID}, nil
		}
		if source.SubjectLabel != "" {
			if !utf8.ValidString(source.SubjectLabel) || strings.TrimSpace(source.SubjectLabel) != source.SubjectLabel || strings.ContainsRune(source.SubjectLabel, 0) || utf8.RuneCountInString(source.SubjectLabel) > 64 || source.SubjectNormalizedLabel != norm.NFC.String(strings.ToLower(norm.NFC.String(source.SubjectLabel))) {
				return photoDataImportRecordApply{Outcome: "invalid_record", FailureCode: "payload_invalid", DestinationAssetID: assetID}, nil
			}
		}
		originFingerprint, originSequence := packageFingerprint, record.RecordSequence
		if source.SourceEvidencePackageFingerprint != "" || source.SourceEvidenceRecordSequence != 0 {
			if !validDataImportFingerprint(source.SourceEvidencePackageFingerprint) || source.SourceEvidenceRecordSequence < 1 || source.SourceEvidenceRecordSequence > maxPhotoDataImportRecordCount {
				return photoDataImportRecordApply{Outcome: "invalid_record", FailureCode: "payload_invalid", DestinationAssetID: assetID}, nil
			}
			originFingerprint, originSequence = source.SourceEvidencePackageFingerprint, source.SourceEvidenceRecordSequence
		}
		var confidence any
		if source.Confidence != nil {
			confidence = *source.Confidence
		}
		canonicalPayload, err := canonicalPhotoDataImportRegionPayload(record.Kind, record.Payload)
		if err != nil {
			return photoDataImportRecordApply{Outcome: "invalid_record", FailureCode: "payload_invalid", DestinationAssetID: assetID}, nil
		}
		payloadHash := sha256.Sum256(canonicalPayload)
		payloadDigest := hex.EncodeToString(payloadHash[:])
		inserted, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO photo_imported_region_evidence(
library_id,asset_id,source_package_fingerprint,source_record_sequence,source_asset_key,source_payload_sha256,evidence_status,region_kind,source_index,x,y,width,height,source_confidence,source_detector_id,source_detector_revision,source_label,source_model_id,source_model_version,source_subject_kind,source_subject_label,source_subject_normalized_label,source_created_at,imported_at)
SELECT ?,a.id,?,?,?,?, 'unverified_source',?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,? FROM photo_asset a JOIN photo_library l ON l.id=a.library_id
WHERE a.id=? AND a.library_id=? AND l.owner_key=?`, libraryID, originFingerprint, originSequence, record.AssetKey, payloadDigest, regionKind, source.Index, source.X, source.Y, source.Width, source.Height, confidence,
			source.DetectorID, source.DetectorRevision, source.Label, source.ModelID, source.ModelVersion, source.SubjectKind, source.SubjectLabel, source.SubjectNormalizedLabel, source.CreatedAt, stamp, assetID, libraryID, owner)
		if err != nil {
			return photoDataImportRecordApply{}, fmt.Errorf("photo library: store imported region evidence: %w", err)
		}
		changed, err := inserted.RowsAffected()
		if err != nil {
			return photoDataImportRecordApply{}, err
		}
		if changed == 0 {
			var priorAssetID, priorDigest string
			if err := tx.QueryRowContext(ctx, `SELECT asset_id,source_payload_sha256 FROM photo_imported_region_evidence WHERE library_id=? AND source_package_fingerprint=? AND source_record_sequence=?`, libraryID, originFingerprint, originSequence).Scan(&priorAssetID, &priorDigest); err != nil {
				return photoDataImportRecordApply{}, fmt.Errorf("photo library: inspect prior imported region evidence: %w", err)
			}
			if priorAssetID == assetID && priorDigest == payloadDigest {
				return photoDataImportRecordApply{Outcome: "already_applied", DestinationAssetID: assetID}, nil
			}
			return photoDataImportRecordApply{Outcome: "destination_conflict", DestinationAssetID: assetID}, nil
		}
		if err := recordLibraryAudit(ctx, tx, libraryID, "region_evidence_imported", assetID, packageFingerprint, 1, regionKind+"_unverified_source"); err != nil {
			return photoDataImportRecordApply{}, err
		}
		return photoDataImportRecordApply{Outcome: "applied", DestinationAssetID: assetID}, nil
	case "asset_state_evidence":
		var source struct {
			MediaKind                        string          `json:"media_kind"`
			MediaType                        string          `json:"media_type"`
			Format                           string          `json:"format"`
			Width                            int             `json:"width"`
			Height                           int             `json:"height"`
			Orientation                      int             `json:"orientation"`
			Metadata                         json.RawMessage `json:"metadata"`
			CaptureTimeUTC                   string          `json:"capture_time_utc"`
			ImportedAt                       string          `json:"imported_at"`
			LifecycleState                   string          `json:"lifecycle_state"`
			SourceEvidencePackageFingerprint string          `json:"source_evidence_package_fingerprint"`
			SourceEvidenceRecordSequence     int             `json:"source_evidence_record_sequence"`
		}
		if decodeStrictDataImportPayload(record.Payload, &source) != nil || strings.TrimSpace(source.MediaKind) == "" || len(source.MediaKind) > 64 || len(source.MediaType) > 128 || len(source.Format) == 0 || len(source.Format) > 16 || source.Width < 0 || source.Height < 0 || source.Width > 100000 || source.Height > 100000 || source.Orientation < 0 || source.Orientation > 8 || !validPhotoDataImportObject(source.Metadata) || len(source.Metadata) > maxPhotoDataImportRecordBytes || !validPhotoDataImportTimestamp(source.CaptureTimeUTC) || !validPhotoDataImportTimestamp(source.ImportedAt) || source.ImportedAt == "" || (source.LifecycleState != "active" && source.LifecycleState != "trash") {
			return photoDataImportRecordApply{Outcome: "invalid_record", FailureCode: "payload_invalid", DestinationAssetID: assetID}, nil
		}
		originFingerprint, originSequence := packageFingerprint, record.RecordSequence
		if source.SourceEvidencePackageFingerprint != "" || source.SourceEvidenceRecordSequence != 0 {
			if !validDataImportFingerprint(source.SourceEvidencePackageFingerprint) || source.SourceEvidenceRecordSequence < 1 || source.SourceEvidenceRecordSequence > maxPhotoDataImportRecordCount {
				return photoDataImportRecordApply{Outcome: "invalid_record", FailureCode: "payload_invalid", DestinationAssetID: assetID}, nil
			}
			originFingerprint, originSequence = source.SourceEvidencePackageFingerprint, source.SourceEvidenceRecordSequence
		}
		canonicalPayload, err := json.Marshal(struct {
			MediaKind      string          `json:"media_kind"`
			MediaType      string          `json:"media_type"`
			Format         string          `json:"format"`
			Width          int             `json:"width"`
			Height         int             `json:"height"`
			Orientation    int             `json:"orientation"`
			Metadata       json.RawMessage `json:"metadata"`
			CaptureTimeUTC string          `json:"capture_time_utc"`
			ImportedAt     string          `json:"imported_at"`
			LifecycleState string          `json:"lifecycle_state"`
		}{source.MediaKind, source.MediaType, source.Format, source.Width, source.Height, source.Orientation, source.Metadata, source.CaptureTimeUTC, source.ImportedAt, source.LifecycleState})
		if err != nil {
			return photoDataImportRecordApply{}, fmt.Errorf("photo library: canonicalize imported asset-state evidence: %w", err)
		}
		payloadHash := sha256.Sum256(canonicalPayload)
		payloadDigest := hex.EncodeToString(payloadHash[:])
		var metadataJSON bytes.Buffer
		if err := json.Compact(&metadataJSON, source.Metadata); err != nil {
			return photoDataImportRecordApply{Outcome: "invalid_record", FailureCode: "payload_invalid", DestinationAssetID: assetID}, nil
		}
		inserted, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO photo_imported_asset_state_evidence(
library_id,asset_id,source_package_fingerprint,source_record_sequence,source_asset_key,source_payload_sha256,evidence_status,source_media_kind,source_media_type,source_format,source_width,source_height,source_orientation,source_metadata_json,source_capture_time_utc,source_imported_at,source_lifecycle_state,imported_at)
SELECT ?,a.id,?,?,?,?, 'unverified_source',?,?,?,?,?,?,?,?,?,?,? FROM photo_asset a JOIN photo_library l ON l.id=a.library_id
WHERE a.id=? AND a.library_id=? AND l.owner_key=?`, libraryID, originFingerprint, originSequence, record.AssetKey, payloadDigest, source.MediaKind, source.MediaType, source.Format, source.Width, source.Height, source.Orientation, metadataJSON.String(), source.CaptureTimeUTC, source.ImportedAt, source.LifecycleState, stamp, assetID, libraryID, owner)
		if err != nil {
			return photoDataImportRecordApply{}, fmt.Errorf("photo library: store imported asset-state evidence: %w", err)
		}
		changed, err := inserted.RowsAffected()
		if err != nil {
			return photoDataImportRecordApply{}, err
		}
		if changed == 0 {
			var priorAssetID, priorDigest string
			if err := tx.QueryRowContext(ctx, `SELECT asset_id,source_payload_sha256 FROM photo_imported_asset_state_evidence WHERE library_id=? AND source_package_fingerprint=? AND source_record_sequence=?`, libraryID, originFingerprint, originSequence).Scan(&priorAssetID, &priorDigest); err != nil {
				return photoDataImportRecordApply{}, fmt.Errorf("photo library: inspect prior imported asset-state evidence: %w", err)
			}
			if priorAssetID == assetID && priorDigest == payloadDigest {
				return photoDataImportRecordApply{Outcome: "already_applied", DestinationAssetID: assetID}, nil
			}
			return photoDataImportRecordApply{Outcome: "destination_conflict", DestinationAssetID: assetID}, nil
		}
		if err := recordLibraryAudit(ctx, tx, libraryID, "asset_state_evidence_imported", assetID, packageFingerprint, 1, "unverified_source"); err != nil {
			return photoDataImportRecordApply{}, err
		}
		return photoDataImportRecordApply{Outcome: "applied", DestinationAssetID: assetID}, nil
	case "tag":
		var source struct {
			Label                            string  `json:"label"`
			NormalizedLabel                  string  `json:"normalized_label"`
			AssignmentSource                 string  `json:"assignment_source"`
			Confidence                       float64 `json:"confidence"`
			ModelID                          string  `json:"model_id"`
			ReviewState                      string  `json:"review_state"`
			CreatedAt                        string  `json:"created_at"`
			RemovedAt                        *string `json:"removed_at"`
			SourceEvidencePackageFingerprint string  `json:"source_evidence_package_fingerprint"`
			SourceEvidenceRecordSequence     int     `json:"source_evidence_record_sequence"`
		}
		if decodeStrictDataImportPayload(record.Payload, &source) != nil || strings.TrimSpace(source.Label) == "" || !utf8.ValidString(source.Label) || strings.ContainsRune(source.Label, 0) || utf8.RuneCountInString(source.Label) > 64 || !validPhotoDataImportTimestamp(source.CreatedAt) || source.CreatedAt == "" || (source.AssignmentSource != "user" && source.AssignmentSource != "model") || (source.ReviewState != "suggested" && source.ReviewState != "accepted" && source.ReviewState != "rejected") || source.Confidence < 0 || source.Confidence > 1 || len(source.ModelID) > 120 || (source.RemovedAt != nil && !validPhotoDataImportTimestamp(*source.RemovedAt)) {
			return photoDataImportRecordApply{Outcome: "invalid_record", FailureCode: "payload_invalid", DestinationAssetID: assetID}, nil
		}
		label := norm.NFC.String(strings.TrimSpace(source.Label))
		labelKey := norm.NFC.String(strings.ToLower(label))
		if source.NormalizedLabel != labelKey {
			return photoDataImportRecordApply{Outcome: "invalid_record", FailureCode: "payload_invalid", DestinationAssetID: assetID}, nil
		}
		hasSourceOrigin := source.SourceEvidencePackageFingerprint != "" || source.SourceEvidenceRecordSequence != 0
		applyAsUserTag := !hasSourceOrigin && source.AssignmentSource == "user" && source.Confidence == 1 && source.ModelID == "" && source.ReviewState == "accepted" && source.RemovedAt == nil
		if !applyAsUserTag {
			originFingerprint, originSequence := packageFingerprint, record.RecordSequence
			if source.SourceEvidencePackageFingerprint != "" || source.SourceEvidenceRecordSequence != 0 {
				if !validDataImportFingerprint(source.SourceEvidencePackageFingerprint) || source.SourceEvidenceRecordSequence < 1 || source.SourceEvidenceRecordSequence > maxPhotoDataImportRecordCount {
					return photoDataImportRecordApply{Outcome: "invalid_record", FailureCode: "payload_invalid", DestinationAssetID: assetID}, nil
				}
				originFingerprint, originSequence = source.SourceEvidencePackageFingerprint, source.SourceEvidenceRecordSequence
			}
			canonicalPayload, err := json.Marshal(struct {
				Label            string  `json:"label"`
				NormalizedLabel  string  `json:"normalized_label"`
				AssignmentSource string  `json:"assignment_source"`
				Confidence       float64 `json:"confidence"`
				ModelID          string  `json:"model_id"`
				ReviewState      string  `json:"review_state"`
				CreatedAt        string  `json:"created_at"`
				RemovedAt        *string `json:"removed_at"`
			}{source.Label, source.NormalizedLabel, source.AssignmentSource, source.Confidence, source.ModelID, source.ReviewState, source.CreatedAt, source.RemovedAt})
			if err != nil {
				return photoDataImportRecordApply{}, fmt.Errorf("photo library: canonicalize imported tag evidence: %w", err)
			}
			payloadHash := sha256.Sum256(canonicalPayload)
			payloadDigest := hex.EncodeToString(payloadHash[:])
			removedAt := ""
			if source.RemovedAt != nil {
				removedAt = *source.RemovedAt
			}
			inserted, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO photo_imported_tag_evidence(
library_id,asset_id,source_package_fingerprint,source_record_sequence,source_asset_key,source_payload_sha256,evidence_status,label,normalized_label,source_assignment_source,source_confidence,source_model_id,source_review_state,source_created_at,source_removed_at,imported_at)
SELECT ?,a.id,?,?,?,?, 'unverified_source',?,?,?,?,?,?,?,?,? FROM photo_asset a JOIN photo_library l ON l.id=a.library_id
WHERE a.id=? AND a.library_id=? AND l.owner_key=?`, libraryID, originFingerprint, originSequence, record.AssetKey, payloadDigest,
				source.Label, labelKey, source.AssignmentSource, source.Confidence, source.ModelID, source.ReviewState, source.CreatedAt, removedAt, stamp, assetID, libraryID, owner)
			if err != nil {
				return photoDataImportRecordApply{}, fmt.Errorf("photo library: store imported tag evidence: %w", err)
			}
			changed, err := inserted.RowsAffected()
			if err != nil {
				return photoDataImportRecordApply{}, err
			}
			if changed == 0 {
				var priorAssetID, priorDigest string
				if err := tx.QueryRowContext(ctx, `SELECT asset_id,source_payload_sha256 FROM photo_imported_tag_evidence WHERE library_id=? AND source_package_fingerprint=? AND source_record_sequence=?`, libraryID, originFingerprint, originSequence).Scan(&priorAssetID, &priorDigest); err != nil {
					return photoDataImportRecordApply{}, fmt.Errorf("photo library: inspect prior imported tag evidence: %w", err)
				}
				if priorAssetID == assetID && priorDigest == payloadDigest {
					return photoDataImportRecordApply{Outcome: "already_applied", DestinationAssetID: assetID}, nil
				}
				return photoDataImportRecordApply{Outcome: "destination_conflict", DestinationAssetID: assetID}, nil
			}
			if err := recordLibraryAudit(ctx, tx, libraryID, "tag_evidence_imported", assetID, packageFingerprint, 1, "unverified_source"); err != nil {
				return photoDataImportRecordApply{}, err
			}
			return photoDataImportRecordApply{Outcome: "applied", DestinationAssetID: assetID}, nil
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO photo_tag(id,library_id,label,normalized_label,created_at)
SELECT ?,l.id,?,?,? FROM photo_library l WHERE l.id=? AND l.owner_key=?
ON CONFLICT(library_id,normalized_label) DO NOTHING`, uuid.NewString(), label, labelKey, stamp, libraryID, owner)
		if err != nil {
			return photoDataImportRecordApply{}, fmt.Errorf("photo library: create imported tag label: %w", err)
		}
		var tagID string
		if err := tx.QueryRowContext(ctx, `SELECT id FROM photo_tag WHERE library_id=? AND normalized_label=?`, libraryID, labelKey).Scan(&tagID); err != nil {
			return photoDataImportRecordApply{}, fmt.Errorf("photo library: resolve imported tag label: %w", err)
		}
		var confidence float64
		var modelID, reviewState, createdAt string
		var removedAt sql.NullString
		readErr := tx.QueryRowContext(ctx, `SELECT confidence,model_id,review_state,created_at,removed_at FROM photo_asset_tag WHERE library_id=? AND asset_id=? AND tag_id=? AND assignment_source='user'`, libraryID, assetID, tagID).Scan(&confidence, &modelID, &reviewState, &createdAt, &removedAt)
		if readErr == nil {
			if confidence == source.Confidence && modelID == source.ModelID && reviewState == source.ReviewState && createdAt == source.CreatedAt && !removedAt.Valid {
				return photoDataImportRecordApply{Outcome: "already_applied", DestinationAssetID: assetID}, nil
			}
			return photoDataImportRecordApply{Outcome: "destination_conflict", DestinationAssetID: assetID}, nil
		}
		if !errors.Is(readErr, sql.ErrNoRows) {
			return photoDataImportRecordApply{}, fmt.Errorf("photo library: inspect destination tag assignment: %w", readErr)
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO photo_asset_tag(library_id,asset_id,tag_id,assignment_source,confidence,model_id,review_state,created_at)
SELECT a.library_id,a.id,t.id,'user',1.0,'','accepted',? FROM photo_asset a
JOIN photo_library l ON l.id=a.library_id JOIN photo_tag t ON t.library_id=a.library_id
WHERE a.id=? AND a.library_id=? AND t.id=? AND l.owner_key=?`, source.CreatedAt, assetID, libraryID, tagID, owner); err != nil {
			return photoDataImportRecordApply{}, fmt.Errorf("photo library: apply imported tag assignment: %w", err)
		}
		if err := recordLibraryAudit(ctx, tx, libraryID, "user_tag_assigned", assetID, tagID, 1, "package_import"); err != nil {
			return photoDataImportRecordApply{}, err
		}
		return photoDataImportRecordApply{Outcome: "applied", DestinationAssetID: assetID}, nil
	case "subject":
		var source struct {
			Kind            string `json:"kind"`
			Label           string `json:"label"`
			NormalizedLabel string `json:"normalized_label"`
			AssignedAt      string `json:"assigned_at"`
		}
		if decodeStrictDataImportPayload(record.Payload, &source) != nil || (source.Kind != "person" && source.Kind != "pet") || strings.TrimSpace(source.Label) == "" || !utf8.ValidString(source.Label) || strings.ContainsRune(source.Label, 0) || utf8.RuneCountInString(source.Label) > 64 || !validPhotoDataImportTimestamp(source.AssignedAt) || source.AssignedAt == "" {
			return photoDataImportRecordApply{Outcome: "invalid_record", FailureCode: "payload_invalid", DestinationAssetID: assetID}, nil
		}
		label := norm.NFC.String(strings.TrimSpace(source.Label))
		labelKey := norm.NFC.String(strings.ToLower(label))
		if source.NormalizedLabel != labelKey {
			return photoDataImportRecordApply{Outcome: "invalid_record", FailureCode: "payload_invalid", DestinationAssetID: assetID}, nil
		}
		created, err := tx.ExecContext(ctx, `INSERT INTO photo_subject(id,library_id,kind,label,normalized_label,created_at)
SELECT ?,l.id,?,?,?,? FROM photo_library l WHERE l.id=? AND l.owner_key=?
ON CONFLICT(library_id,kind,normalized_label) DO NOTHING`, uuid.NewString(), source.Kind, label, labelKey, stamp, libraryID, owner)
		if err != nil {
			return photoDataImportRecordApply{}, fmt.Errorf("photo library: create imported subject: %w", err)
		}
		var subjectID string
		if err := tx.QueryRowContext(ctx, `SELECT id FROM photo_subject WHERE library_id=? AND kind=? AND normalized_label=?`, libraryID, source.Kind, labelKey).Scan(&subjectID); err != nil {
			return photoDataImportRecordApply{}, fmt.Errorf("photo library: resolve imported subject: %w", err)
		}
		if changed, err := created.RowsAffected(); err != nil {
			return photoDataImportRecordApply{}, err
		} else if changed == 1 {
			if err := recordLibraryAudit(ctx, tx, libraryID, "subject_created", subjectID, "", 0, source.Kind); err != nil {
				return photoDataImportRecordApply{}, err
			}
		}
		var assignedAt string
		readErr := tx.QueryRowContext(ctx, `SELECT created_at FROM photo_asset_subject WHERE library_id=? AND asset_id=? AND subject_id=?`, libraryID, assetID, subjectID).Scan(&assignedAt)
		if readErr == nil {
			if assignedAt == source.AssignedAt {
				return photoDataImportRecordApply{Outcome: "already_applied", DestinationAssetID: assetID}, nil
			}
			return photoDataImportRecordApply{Outcome: "destination_conflict", DestinationAssetID: assetID}, nil
		}
		if !errors.Is(readErr, sql.ErrNoRows) {
			return photoDataImportRecordApply{}, fmt.Errorf("photo library: inspect destination subject assignment: %w", readErr)
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO photo_asset_subject(library_id,asset_id,subject_id,assignment_source,created_at)
SELECT a.library_id,a.id,s.id,'user',? FROM photo_asset a JOIN photo_library l ON l.id=a.library_id
JOIN photo_subject s ON s.library_id=a.library_id WHERE a.id=? AND a.library_id=? AND s.id=? AND l.owner_key=?`, source.AssignedAt, assetID, libraryID, subjectID, owner); err != nil {
			return photoDataImportRecordApply{}, fmt.Errorf("photo library: apply imported subject assignment: %w", err)
		}
		if err := recordLibraryAudit(ctx, tx, libraryID, "subject_asset_assigned", assetID, subjectID, 0, "package_import"); err != nil {
			return photoDataImportRecordApply{}, err
		}
		return photoDataImportRecordApply{Outcome: "applied", DestinationAssetID: assetID}, nil
	case "review":
		var source struct {
			Rating      int    `json:"rating"`
			Favorite    bool   `json:"favorite"`
			ReviewState string `json:"review_state"`
			Note        string `json:"note"`
			UpdatedAt   string `json:"updated_at"`
		}
		if decodeStrictDataImportPayload(record.Payload, &source) != nil || !validPhotoDataImportTimestamp(source.UpdatedAt) {
			return photoDataImportRecordApply{Outcome: "invalid_record", FailureCode: "payload_invalid", DestinationAssetID: assetID}, nil
		}
		review := AssetReview{Rating: source.Rating, Favorite: source.Favorite, ReviewState: source.ReviewState, Note: source.Note}
		if validateAssetReview(review) != nil {
			return photoDataImportRecordApply{Outcome: "invalid_record", FailureCode: "payload_invalid", DestinationAssetID: assetID}, nil
		}
		if photoImportReviewIsEmpty(PhotoDataImportReviewValue{Rating: review.Rating, Favorite: review.Favorite, ReviewState: review.ReviewState, Note: review.Note}) {
			return photoDataImportRecordApply{Outcome: "source_empty", DestinationAssetID: assetID}, nil
		}
		var rating, favorite int
		var state, note string
		readErr := tx.QueryRowContext(ctx, `SELECT rating,favorite,review_state,note FROM photo_asset_review WHERE library_id=? AND asset_id=?`, libraryID, assetID).Scan(&rating, &favorite, &state, &note)
		if errors.Is(readErr, sql.ErrNoRows) {
			readErr = nil
		} else if readErr == nil {
			destination := PhotoDataImportReviewValue{Rating: rating, Favorite: favorite != 0, ReviewState: state, Note: note}
			sourceValue := PhotoDataImportReviewValue{Rating: review.Rating, Favorite: review.Favorite, ReviewState: review.ReviewState, Note: review.Note}
			if sourceValue == destination {
				return photoDataImportRecordApply{Outcome: "already_applied", DestinationAssetID: assetID}, nil
			}
			if !photoImportReviewIsEmpty(destination) && reviewPolicy == "preserve" {
				return photoDataImportRecordApply{Outcome: "destination_conflict", DestinationAssetID: assetID}, nil
			}
		} else {
			return photoDataImportRecordApply{}, fmt.Errorf("photo library: read destination review for package apply: %w", readErr)
		}
		favoriteFlag := 0
		if review.Favorite {
			favoriteFlag = 1
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO photo_asset_review(library_id,asset_id,rating,favorite,review_state,note,updated_at) VALUES(?,?,?,?,?,?,?) ON CONFLICT(library_id,asset_id) DO UPDATE SET rating=excluded.rating,favorite=excluded.favorite,review_state=excluded.review_state,note=excluded.note,updated_at=excluded.updated_at`, libraryID, assetID, review.Rating, favoriteFlag, review.ReviewState, review.Note, stamp); err != nil {
			return photoDataImportRecordApply{}, fmt.Errorf("photo library: apply package review: %w", err)
		}
		if err := recordLibraryAudit(ctx, tx, libraryID, "asset_review_changed", assetID, "", 1, review.ReviewState); err != nil {
			return photoDataImportRecordApply{}, err
		}
		return photoDataImportRecordApply{Outcome: "applied", DestinationAssetID: assetID}, nil
	case "category_override":
		var source struct {
			OverrideSet bool     `json:"override_set"`
			Categories  []string `json:"categories"`
			UpdatedAt   string   `json:"updated_at"`
		}
		if decodeStrictDataImportPayload(record.Payload, &source) != nil || !source.OverrideSet || !validPhotoDataImportTimestamp(source.UpdatedAt) {
			return photoDataImportRecordApply{Outcome: "invalid_record", FailureCode: "payload_invalid", DestinationAssetID: assetID}, nil
		}
		categories, categoriesJSON, err := normalizeCategoryOverride(source.Categories)
		if err != nil {
			return photoDataImportRecordApply{Outcome: "invalid_record", FailureCode: "unsupported_category", DestinationAssetID: assetID}, nil
		}
		var currentJSON string
		readErr := tx.QueryRowContext(ctx, `SELECT categories_json FROM photo_asset_category_override WHERE library_id=? AND asset_id=?`, libraryID, assetID).Scan(&currentJSON)
		if errors.Is(readErr, sql.ErrNoRows) {
			readErr = nil
		} else if readErr == nil {
			var current []string
			if json.Unmarshal([]byte(currentJSON), &current) != nil {
				return photoDataImportRecordApply{}, fmt.Errorf("photo library: decode destination category override: invalid JSON")
			}
			_, canonicalCurrent, err := normalizeCategoryOverride(current)
			if err != nil {
				return photoDataImportRecordApply{}, fmt.Errorf("photo library: normalize destination category override: %w", err)
			}
			if bytes.Equal(canonicalCurrent, categoriesJSON) {
				return photoDataImportRecordApply{Outcome: "already_applied", DestinationAssetID: assetID}, nil
			}
			if overridePolicy == "preserve" {
				return photoDataImportRecordApply{Outcome: "destination_conflict", DestinationAssetID: assetID}, nil
			}
		} else {
			return photoDataImportRecordApply{}, fmt.Errorf("photo library: read destination category override for package apply: %w", readErr)
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO photo_asset_category_override(library_id,asset_id,categories_json,updated_at) VALUES(?,?,?,?) ON CONFLICT(library_id,asset_id) DO UPDATE SET categories_json=excluded.categories_json,updated_at=excluded.updated_at`, libraryID, assetID, string(categoriesJSON), stamp); err != nil {
			return photoDataImportRecordApply{}, fmt.Errorf("photo library: apply package category override: %w", err)
		}
		if err := recordLibraryAudit(ctx, tx, libraryID, "asset_category_override_set", assetID, "", len(categories), "user"); err != nil {
			return photoDataImportRecordApply{}, err
		}
		return photoDataImportRecordApply{Outcome: "applied", DestinationAssetID: assetID}, nil
	case "album":
		var source struct {
			Label           string `json:"label"`
			NormalizedLabel string `json:"normalized_label"`
			AddedAt         string `json:"added_at"`
		}
		if decodeStrictDataImportPayload(record.Payload, &source) != nil || strings.TrimSpace(source.Label) == "" || !utf8.ValidString(source.Label) || strings.ContainsRune(source.Label, 0) || utf8.RuneCountInString(source.Label) > 64 || !validPhotoDataImportTimestamp(source.AddedAt) {
			return photoDataImportRecordApply{Outcome: "invalid_record", FailureCode: "payload_invalid", DestinationAssetID: assetID}, nil
		}
		label := norm.NFC.String(strings.TrimSpace(source.Label))
		labelKey := norm.NFC.String(strings.ToLower(label))
		if source.NormalizedLabel != labelKey {
			return photoDataImportRecordApply{Outcome: "invalid_record", FailureCode: "payload_invalid", DestinationAssetID: assetID}, nil
		}
		var albumID string
		lookupErr := tx.QueryRowContext(ctx, `SELECT id FROM photo_album WHERE library_id=? AND label_key=?`, libraryID, labelKey).Scan(&albumID)
		if errors.Is(lookupErr, sql.ErrNoRows) {
			stamp := now.Format(timestampFormat)
			_, err := tx.ExecContext(ctx, `INSERT INTO photo_album(id,library_id,label,label_key,created_at,updated_at)
SELECT ?,l.id,?,?,?,? FROM photo_library l WHERE l.id=? AND l.owner_key=?
ON CONFLICT(library_id,label_key) DO NOTHING`, uuid.NewString(), label, labelKey, stamp, stamp, libraryID, owner)
			if err != nil {
				return photoDataImportRecordApply{}, fmt.Errorf("photo library: create imported album label: %w", err)
			}
			lookupErr = tx.QueryRowContext(ctx, `SELECT id FROM photo_album WHERE library_id=? AND label_key=?`, libraryID, labelKey).Scan(&albumID)
		}
		if lookupErr != nil {
			return photoDataImportRecordApply{}, fmt.Errorf("photo library: resolve imported album label: %w", lookupErr)
		}
		var membership int
		readErr := tx.QueryRowContext(ctx, `SELECT 1 FROM photo_album_asset WHERE album_id=? AND library_id=? AND asset_id=?`, albumID, libraryID, assetID).Scan(&membership)
		if readErr == nil {
			return photoDataImportRecordApply{Outcome: "already_applied", DestinationAssetID: assetID}, nil
		}
		if !errors.Is(readErr, sql.ErrNoRows) {
			return photoDataImportRecordApply{}, fmt.Errorf("photo library: inspect imported album membership: %w", readErr)
		}
		addedAt := source.AddedAt
		if addedAt == "" {
			addedAt = now.Format(timestampFormat)
		}
		inserted, err := tx.ExecContext(ctx, `INSERT INTO photo_album_asset(album_id,library_id,asset_id,added_at)
SELECT aa.id,aa.library_id,asset.id,? FROM photo_album aa JOIN photo_library l ON l.id=aa.library_id
JOIN photo_asset asset ON asset.library_id=l.id WHERE aa.id=? AND aa.library_id=? AND asset.id=? AND l.owner_key=?
ON CONFLICT(album_id,asset_id) DO NOTHING`, addedAt, albumID, libraryID, assetID, owner)
		if err != nil {
			return photoDataImportRecordApply{}, fmt.Errorf("photo library: apply imported album membership: %w", err)
		}
		changed, err := inserted.RowsAffected()
		if err != nil {
			return photoDataImportRecordApply{}, err
		}
		if changed != 1 {
			return photoDataImportRecordApply{Outcome: "already_applied", DestinationAssetID: assetID}, nil
		}
		if err := recordLibraryAudit(ctx, tx, libraryID, "album_membership_added", assetID, albumID, 1, "package_import"); err != nil {
			return photoDataImportRecordApply{}, err
		}
		return photoDataImportRecordApply{Outcome: "applied", DestinationAssetID: assetID}, nil
	}
	return photoDataImportRecordApply{Outcome: "unsupported_kind"}, nil
}

func decodeStrictDataImportPayload(raw json.RawMessage, target any) error {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return err
	}
	var trailing any
	if err := decoder.Decode(&trailing); !errors.Is(err, io.EOF) {
		return ErrInvalid
	}
	return nil
}

func validPhotoDataImportFolderMappings(mappings []PhotoDataImportFolderMapping) bool {
	if len(mappings) > maxPhotoDataImportFolderMappings {
		return false
	}
	seen := make(map[string]struct{}, len(mappings))
	for _, mapping := range mappings {
		label := mapping.SourceFolderLabel
		if label == "" || label != strings.TrimSpace(label) || !utf8.ValidString(label) || strings.ContainsRune(label, 0) || utf8.RuneCountInString(label) > 200 || norm.NFC.String(label) != label || strings.TrimSpace(mapping.DestinationFolderID) == "" {
			return false
		}
		if _, err := uuid.Parse(mapping.DestinationFolderID); err != nil {
			return false
		}
		if _, duplicate := seen[label]; duplicate {
			return false
		}
		seen[label] = struct{}{}
	}
	return true
}

func comparePhotoDataImportFolderMappings(ctx context.Context, tx SQLExecutor, runID, libraryID string, requested []PhotoDataImportFolderMapping) error {
	rows, err := tx.QueryContext(ctx, `SELECT source_folder_label,destination_folder_id FROM photo_data_import_folder_map WHERE run_id=? AND library_id=? ORDER BY source_folder_label`, runID, libraryID)
	if err != nil {
		return fmt.Errorf("photo library: read saved package folder mappings: %w", err)
	}
	defer rows.Close()
	stored := make(map[string]string, len(requested))
	for rows.Next() {
		var label, folderID string
		if err := rows.Scan(&label, &folderID); err != nil {
			return fmt.Errorf("photo library: scan saved package folder mapping: %w", err)
		}
		stored[label] = folderID
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("photo library: read saved package folder mappings: %w", err)
	}
	if len(stored) != len(requested) {
		return ErrInvalid
	}
	for _, mapping := range requested {
		if stored[mapping.SourceFolderLabel] != mapping.DestinationFolderID {
			return ErrInvalid
		}
	}
	return nil
}

func validDataImportAssetKey(value string) bool {
	if len(value) != 71 || !strings.HasPrefix(value, "sha256:") {
		return false
	}
	digest, err := hex.DecodeString(strings.TrimPrefix(value, "sha256:"))
	return err == nil && len(digest) == sha256.Size && value == "sha256:"+strings.ToLower(hex.EncodeToString(digest))
}

func validDataImportFingerprint(value string) bool {
	digest, err := hex.DecodeString(value)
	return err == nil && len(digest) == sha256.Size && value == strings.ToLower(value)
}

func validPhotoDataImportRegionShape(kind string, raw json.RawMessage) bool {
	var fields map[string]json.RawMessage
	if json.Unmarshal(raw, &fields) != nil || fields == nil {
		return false
	}
	required := []string{"index", "x", "y", "width", "height", "created_at", "subject_kind", "subject_label", "subject_normalized_label"}
	if kind == "face_region" {
		required = append(required, "confidence", "detector_id", "detector_revision")
	} else if kind == "pet_region" {
		required = append(required, "label", "confidence", "model_id", "model_version")
	} else {
		return false
	}
	allowed := make(map[string]struct{}, len(required)+2)
	for _, key := range required {
		allowed[key] = struct{}{}
		if _, exists := fields[key]; !exists {
			return false
		}
	}
	allowed["source_evidence_package_fingerprint"] = struct{}{}
	allowed["source_evidence_record_sequence"] = struct{}{}
	for key := range fields {
		if _, ok := allowed[key]; !ok {
			return false
		}
	}
	return true
}

func validPhotoDataImportObject(raw json.RawMessage) bool {
	var object map[string]json.RawMessage
	return json.Unmarshal(raw, &object) == nil && object != nil
}

func canonicalPhotoDataImportRegionPayload(kind string, raw json.RawMessage) ([]byte, error) {
	if !validPhotoDataImportRegionShape(kind, raw) {
		return nil, ErrInvalid
	}
	if kind == "face_region" {
		var source struct {
			Index                  int     `json:"index"`
			X                      float64 `json:"x"`
			Y                      float64 `json:"y"`
			Width                  float64 `json:"width"`
			Height                 float64 `json:"height"`
			Confidence             float64 `json:"confidence"`
			DetectorID             string  `json:"detector_id"`
			DetectorRevision       string  `json:"detector_revision"`
			CreatedAt              string  `json:"created_at"`
			SubjectKind            string  `json:"subject_kind"`
			SubjectLabel           string  `json:"subject_label"`
			SubjectNormalizedLabel string  `json:"subject_normalized_label"`
		}
		if err := json.Unmarshal(raw, &source); err != nil {
			return nil, err
		}
		return json.Marshal(source)
	}
	var source struct {
		Index                  int      `json:"index"`
		X                      float64  `json:"x"`
		Y                      float64  `json:"y"`
		Width                  float64  `json:"width"`
		Height                 float64  `json:"height"`
		Label                  string   `json:"label"`
		Confidence             *float64 `json:"confidence"`
		ModelID                string   `json:"model_id"`
		ModelVersion           string   `json:"model_version"`
		CreatedAt              string   `json:"created_at"`
		SubjectKind            string   `json:"subject_kind"`
		SubjectLabel           string   `json:"subject_label"`
		SubjectNormalizedLabel string   `json:"subject_normalized_label"`
	}
	if err := json.Unmarshal(raw, &source); err != nil {
		return nil, err
	}
	return json.Marshal(source)
}

func validPhotoDataImportTimestamp(value string) bool {
	if value == "" {
		return true
	}
	_, err := time.Parse(time.RFC3339Nano, value)
	return err == nil
}

func (r *SQLRepository) FinishPhotoDataImportRun(ctx context.Context, owner, libraryID, runID, leaseToken string) error {
	if strings.TrimSpace(owner) == "" || strings.TrimSpace(libraryID) == "" || strings.TrimSpace(runID) == "" || !validImportRunLease(leaseToken) {
		return ErrInvalid
	}
	transactor, ok := r.db.(sqlTransactor)
	if !ok {
		return errors.New("photo library: package import requires transactional database")
	}
	tx, err := transactor.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("photo library: begin package import finish: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	var expected, expectedAssets int
	var expiry string
	err = tx.QueryRowContext(ctx, `SELECT r.expected_record_count,r.expected_asset_count,r.lease_expires_at FROM photo_data_import_run r JOIN photo_library l ON l.id=r.library_id WHERE r.id=? AND r.library_id=? AND r.status='running' AND r.lease_token=? AND l.owner_key=?`, runID, libraryID, leaseToken, owner).Scan(&expected, &expectedAssets, &expiry)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrLeaseConflict
	}
	if err != nil {
		return fmt.Errorf("photo library: verify package import finish lease: %w", err)
	}
	parsedExpiry, err := time.Parse(timestampFormat, expiry)
	if err != nil || !parsedExpiry.After(time.Now().UTC()) {
		return ErrLeaseConflict
	}
	var processed int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM photo_data_import_record WHERE run_id=? AND library_id=?`, runID, libraryID).Scan(&processed); err != nil {
		return fmt.Errorf("photo library: count package import checkpoints: %w", err)
	}
	if processed != expected {
		return ErrInvalid
	}
	var registeredAssets, terminalAssets int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*),COALESCE(SUM(CASE WHEN state<>'pending' THEN 1 ELSE 0 END),0) FROM photo_data_import_asset WHERE run_id=? AND library_id=?`, runID, libraryID).Scan(&registeredAssets, &terminalAssets); err != nil {
		return fmt.Errorf("photo library: count package asset checkpoints: %w", err)
	}
	if registeredAssets != expectedAssets || terminalAssets != expectedAssets {
		return ErrInvalid
	}
	now := time.Now().UTC().Format(timestampFormat)
	updated, err := tx.ExecContext(ctx, `UPDATE photo_data_import_run SET status='completed',updated_at=? WHERE id=? AND library_id=? AND status='running' AND lease_token=? AND lease_expires_at>?`, now, runID, libraryID, leaseToken, now)
	if err != nil {
		return fmt.Errorf("photo library: complete package import run: %w", err)
	}
	changed, err := updated.RowsAffected()
	if err != nil {
		return err
	}
	if changed != 1 {
		return ErrLeaseConflict
	}
	if err := recordLibraryAudit(ctx, tx, libraryID, "photo_data_import_run_completed", runID, "", processed, "package_v2"); err != nil {
		return err
	}
	return tx.Commit()
}
