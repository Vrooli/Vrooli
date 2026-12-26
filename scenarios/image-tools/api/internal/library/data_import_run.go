package library

import (
	"context"
	"database/sql"
	"errors"
	"maps"
	"strings"
	"time"

	"github.com/google/uuid"
)

const (
	maxPhotoDataImportRecordsPerBatch = 200
	maxPhotoDataImportRecordBytes     = 1 << 20
	maxPhotoDataImportRecordCount     = 5_000_000
	maxPhotoDataImportFolderMappings  = 500
)

type photoDataImportRunCursor struct {
	Version   int    `json:"version"`
	LibraryID string `json:"library_id"`
	CreatedAt string `json:"created_at"`
	RunID     string `json:"run_id"`
}

func (in PhotoDataImportRunCreateRequest) valid() bool {
	validCount := func(n int) bool { return n >= 0 && n <= maxPhotoDataImportRecordCount }
	validPolicy := func(p string) bool { return p == "preserve" || p == "replace" }
	return in.FormatVersion == 2 && validDataImportFingerprint(in.PackageFingerprint) &&
		validCount(in.ExpectedAssetCount) && validCount(in.ExpectedRecordCount) &&
		validPolicy(in.ReviewConflictPolicy) && validPolicy(in.OverrideConflictPolicy) &&
		strings.TrimSpace(in.DestinationFolderID) != "" && validPhotoDataImportFolderMappings(in.FolderMappings)
}

func (r *SQLRepository) CreatePhotoDataImportRun(ctx context.Context, owner, library string, in PhotoDataImportRunCreateRequest) (PhotoDataImportRunLease, error) {
	if !in.valid() {
		return PhotoDataImportRunLease{}, ErrInvalid
	}
	id := uuid.NewString()
	if in.RunID != "" {
		key, err := uuid.Parse(in.RunID)
		if err != nil {
			return PhotoDataImportRunLease{}, ErrInvalid
		}
		id = key.String()
	}
	return withLibraryTx(ctx, r, owner, library, func(tx *sql.Tx) (PhotoDataImportRunLease, error) {
		if err := in.checkDestinations(ctx, tx, library); err != nil {
			return PhotoDataImportRunLease{}, err
		}
		now := time.Now().UTC()
		lease := newImportRunLease(id, now)
		stamp := now.Format(timestampFormat)
		result, err := tx.ExecContext(ctx, `INSERT INTO photo_data_import_run(
 id,library_id,format_version,package_fingerprint,destination_folder_id,expected_asset_count,expected_record_count,
 review_conflict_policy,override_conflict_policy,status,lease_token,lease_expires_at,created_at,updated_at)
 VALUES(?,?,?,?,?,?,?,?,?,'running',?,?,?,?) ON CONFLICT(id) DO NOTHING`, id, library, in.FormatVersion, in.PackageFingerprint, in.DestinationFolderID,
			in.ExpectedAssetCount, in.ExpectedRecordCount, in.ReviewConflictPolicy, in.OverrideConflictPolicy, lease.LeaseToken, lease.LeaseExpiresAt.Format(timestampFormat), stamp, stamp)
		if err != nil {
			return PhotoDataImportRunLease{}, err
		}
		inserted, err := result.RowsAffected()
		if err != nil {
			return PhotoDataImportRunLease{}, err
		}
		if inserted == 1 {
			if err := in.pinMappings(ctx, tx, library, id); err != nil {
				return PhotoDataImportRunLease{}, err
			}
		}
		// Repeating a caller-supplied ID can recover a lost receipt only when
		// every pinned choice and the package itself match the original request.
		return in.receipt(ctx, tx, owner, library, id)
	})
}

func (in PhotoDataImportRunCreateRequest) checkDestinations(ctx context.Context, tx *sql.Tx, library string) error {
	ids := map[string]bool{in.DestinationFolderID: true}
	for _, m := range in.FolderMappings {
		ids[m.DestinationFolderID] = true
	}
	for id := range ids {
		var active int
		err := tx.QueryRowContext(ctx, `SELECT 1 FROM photo_source_folder WHERE id=? AND library_id=? AND removed_at IS NULL`, id, library).Scan(&active)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
	}
	return nil
}

func (in PhotoDataImportRunCreateRequest) pinMappings(ctx context.Context, tx *sql.Tx, library, id string) error {
	for _, m := range in.FolderMappings {
		if _, err := tx.ExecContext(ctx, `INSERT INTO photo_data_import_folder_map(run_id,library_id,source_folder_label,destination_folder_id) VALUES(?,?,?,?)`, id, library, m.SourceFolderLabel, m.DestinationFolderID); err != nil {
			return err
		}
	}
	return recordLibraryAudit(ctx, tx, library, "photo_data_import_run_created", id, "", in.ExpectedRecordCount, "package_v2")
}

func (in PhotoDataImportRunCreateRequest) receipt(ctx context.Context, tx *sql.Tx, owner, library, id string) (PhotoDataImportRunLease, error) {
	run, err := NewSQLRepository(tx).GetPhotoDataImportRun(ctx, owner, library, id)
	if err != nil {
		return PhotoDataImportRunLease{}, err
	}
	if run.FormatVersion != in.FormatVersion || run.PackageFingerprint != in.PackageFingerprint || run.DestinationFolderID != in.DestinationFolderID ||
		run.ExpectedAssetCount != in.ExpectedAssetCount || run.ExpectedRecordCount != in.ExpectedRecordCount ||
		run.ReviewConflictPolicy != in.ReviewConflictPolicy || run.OverrideConflictPolicy != in.OverrideConflictPolicy ||
		!maps.Equal(transferMappings(run.FolderMappings), transferMappings(in.FolderMappings)) {
		return PhotoDataImportRunLease{}, ErrInvalid
	}
	lease := PhotoDataImportRunLease{Run: run}
	var expires string
	if err := tx.QueryRowContext(ctx, `SELECT lease_token,lease_expires_at FROM photo_data_import_run WHERE id=? AND library_id=?`, id, library).Scan(&lease.LeaseToken, &expires); err != nil {
		return PhotoDataImportRunLease{}, err
	}
	lease.LeaseExpiresAt, err = time.Parse(timestampFormat, expires)
	if err != nil || run.Status != "running" || !lease.LeaseExpiresAt.After(time.Now()) {
		return PhotoDataImportRunLease{}, ErrLeaseConflict
	}
	return lease, nil
}

const importRuns = `SELECT r.id,r.library_id,r.format_version,r.package_fingerprint,r.destination_folder_id,r.expected_asset_count,r.expected_record_count,r.review_conflict_policy,r.override_conflict_policy,r.status,
(SELECT COUNT(*) FROM photo_data_import_record d WHERE d.run_id=r.id AND d.library_id=r.library_id),
(SELECT COUNT(*) FROM photo_data_import_asset a WHERE a.run_id=r.id AND a.library_id=r.library_id AND a.state<>'pending'),r.created_at,r.updated_at
FROM photo_data_import_run r JOIN photo_library l ON l.id=r.library_id WHERE l.owner_key=? AND r.library_id=?`

func readImportRun(row rowScanner) (PhotoDataImportRun, error) {
	var run PhotoDataImportRun
	var created, updated string
	err := row.Scan(&run.ID, &run.LibraryID, &run.FormatVersion, &run.PackageFingerprint, &run.DestinationFolderID,
		&run.ExpectedAssetCount, &run.ExpectedRecordCount, &run.ReviewConflictPolicy, &run.OverrideConflictPolicy, &run.Status,
		&run.ProcessedRecordCount, &run.ProcessedAssetCount, &created, &updated)
	if errors.Is(err, sql.ErrNoRows) {
		return run, ErrNotFound
	}
	if err != nil {
		return run, err
	}
	run.CreatedAt, err = time.Parse(timestampFormat, created)
	if err != nil {
		return run, err
	}
	run.UpdatedAt, err = time.Parse(timestampFormat, updated)
	return run, err
}

func (r *SQLRepository) GetPhotoDataImportRun(ctx context.Context, owner, library, id string) (PhotoDataImportRun, error) {
	if strings.TrimSpace(owner) == "" || strings.TrimSpace(library) == "" || strings.TrimSpace(id) == "" {
		return PhotoDataImportRun{}, ErrInvalid
	}
	run, err := readImportRun(r.db.QueryRowContext(ctx, importRuns+" AND r.id=?", owner, library, id))
	if err != nil {
		return PhotoDataImportRun{}, err
	}

	run.FolderMappings, err = libraryRows(ctx, r.db, func(row rowScanner) (PhotoDataImportFolderMapping, error) {
		var m PhotoDataImportFolderMapping
		err := row.Scan(&m.SourceFolderLabel, &m.DestinationFolderID)
		return m, err
	}, `SELECT source_folder_label,destination_folder_id FROM photo_data_import_folder_map WHERE run_id=? AND library_id=? ORDER BY source_folder_label`, id, library)
	return run, err
}

func (r *SQLRepository) ListPhotoDataImportRuns(ctx context.Context, owner, library string, limit int, raw string) ([]PhotoDataImportRun, string, error) {
	if strings.TrimSpace(owner) == "" || strings.TrimSpace(library) == "" || limit < 1 || limit > maxPageSize {
		return nil, "", ErrInvalid
	}
	var pos photoDataImportRunCursor
	query, args := importRuns, []any{owner, library}
	if raw != "" {
		if !readCatalogCursor(raw, maxTransferCursor, &pos) || pos.Version != 1 || pos.LibraryID != library || pos.RunID == "" || !validFolderTimestamp(pos.CreatedAt) {
			return nil, "", ErrInvalidCursor
		}
		query += " AND (r.created_at,r.id)<(?,?)"
		args = append(args, pos.CreatedAt, pos.RunID)
	}
	cursor := func(last PhotoDataImportRun) string {
		return encodeCatalogCursor(photoDataImportRunCursor{Version: 1, LibraryID: library, CreatedAt: last.CreatedAt.Format(timestampFormat), RunID: last.ID})
	}
	return libraryPage(ctx, r.db, limit, maxPageSize, readImportRun, cursor, query+" ORDER BY r.created_at DESC,r.id DESC", args...)
}

func (r *SQLRepository) ResumePhotoDataImportRun(ctx context.Context, owner, library, id string) (PhotoDataImportRunLease, error) {
	return withLibraryTx(ctx, r, owner, library, func(tx *sql.Tx) (PhotoDataImportRunLease, error) {
		repo := NewSQLRepository(tx)
		run, err := repo.GetPhotoDataImportRun(ctx, owner, library, id)
		if err != nil {
			return PhotoDataImportRunLease{}, err
		}
		now := time.Now().UTC()
		lease := newImportRunLease(id, now)
		stamp := now.Format(timestampFormat)
		err = transferUpdated(tx.ExecContext(ctx, `UPDATE photo_data_import_run SET lease_token=?, lease_expires_at=?, updated_at=?
 WHERE id=? AND library_id=? AND status='running' AND lease_expires_at<=?`, lease.LeaseToken, lease.LeaseExpiresAt.Format(timestampFormat), stamp, id, library, stamp))
		run.UpdatedAt = now
		return PhotoDataImportRunLease{Run: run, LeaseToken: lease.LeaseToken, LeaseExpiresAt: lease.LeaseExpiresAt}, err
	})
}

func (r *SQLRepository) CancelPhotoDataImportRun(ctx context.Context, owner, library, id string) error {
	if strings.TrimSpace(id) == "" {
		return ErrInvalid
	}
	return r.writeLibrary(ctx, owner, library, func(tx *sql.Tx) error {
		result, err := tx.ExecContext(ctx, `UPDATE photo_data_import_run SET status='cancelled',lease_token='',lease_expires_at='',updated_at=?
 WHERE id=? AND library_id=? AND status='running'`, time.Now().UTC().Format(timestampFormat), id, library)
		if err != nil {
			return err
		}
		n, err := result.RowsAffected()
		if err != nil {
			return err
		}
		if n == 0 {
			_, err = NewSQLRepository(tx).GetPhotoDataImportRun(ctx, owner, library, id)
			return err
		}
		return recordLibraryAudit(ctx, tx, library, "photo_data_import_run_cancelled", id, "", 0, "cancelled")
	})
}

func (r *SQLRepository) FinishPhotoDataImportRun(ctx context.Context, owner, library, id, token string) error {
	if strings.TrimSpace(id) == "" || !validImportRunLease(token) {
		return ErrInvalid
	}
	return r.writeLibrary(ctx, owner, library, func(tx *sql.Tx) error {
		b, err := leasedTransfer(ctx, tx, library, id, token, "")
		if err != nil {
			return err
		}
		if err = b.checkOriginals(ctx); err != nil {
			return err
		}
		var processed int
		if err = tx.QueryRowContext(ctx, `SELECT count(*) FROM photo_data_import_record WHERE run_id=? AND library_id=?`, id, library).Scan(&processed); err != nil {
			return err
		}
		if processed != b.records {
			return ErrInvalid
		}
		stamp := time.Now().UTC().Format(timestampFormat)
		if err = transferUpdated(tx.ExecContext(ctx, `UPDATE photo_data_import_run SET status='completed',lease_token='',lease_expires_at='',updated_at=?
 WHERE id=? AND library_id=? AND status='running' AND lease_token=? AND lease_expires_at>?`, stamp, id, library, token, stamp)); err != nil {
			return err
		}
		return recordLibraryAudit(ctx, tx, library, "photo_data_import_run_completed", id, "", processed, "package_v2")
	})
}
