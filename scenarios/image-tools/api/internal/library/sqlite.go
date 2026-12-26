package library

import (
	"context"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/vrooli/api-core/database"
)

var (
	ErrNotFound                        = errors.New("photo library item not found")
	ErrInvalid                         = errors.New("invalid photo library input")
	ErrAlreadyExists                   = errors.New("photo library item already exists")
	ErrSourcePathExists                = errors.New("photo source path already exists")
	ErrLeaseConflict                   = errors.New("photo library operation lease is no longer current or has expired")
	ErrInvalidCursor                   = errors.New("invalid photo library cursor")
	ErrPolicyDisabled                  = errors.New("photo library face detection is not enabled")
	ErrPetPolicyDisabled               = errors.New("photo library pet detection is not enabled")
	ErrConfigurationExportLimit        = errors.New("photo library configuration export exceeds limits")
	ErrConfigurationExportInconsistent = errors.New("photo library configuration is inconsistent")
	ErrDataExportSnapshotUnavailable   = errors.New("photo data export predates catalog snapshot support")
)

const maxPageSize = 200
const maxBatchAssetCount = 200
const maxImportCheckpointCandidates = 500
const maxPhotoAssetBytes = 64 << 20
const maxImportManifestFileBytes int64 = (1 << 53) - 1
const maxFolderDefaultTags = 20
const importRunLeaseDuration = 5 * time.Minute

func validPhotoMetadataPolicy(policy string) bool {
	switch policy {
	case "none", "basic", "descriptive":
		return true
	default:
		return false
	}
}

func newImportRunLease(runID string, now time.Time) ImportRunLease {
	return ImportRunLease{RunID: runID, LeaseToken: uuid.NewString(), LeaseExpiresAt: now.Add(importRunLeaseDuration)}
}

func validImportRunLease(token string) bool {
	return strings.TrimSpace(token) != "" && len(token) <= 128
}

type SQLExecutor = database.SQLExecutor

type sqlTransactor = database.SQLTxExecutor

type SQLReader interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
}
type SQLRepository struct {
	db   SQLExecutor
	read SQLReader
}

func NewSQLRepository(db SQLExecutor, readers ...SQLReader) *SQLRepository {
	r := &SQLRepository{db: db, read: db}
	if len(readers) > 0 {
		r.read = readers[0]
	}
	return r
}

type assetCursor struct {
	ImportedAt     string `json:"imported_at"`
	CaptureTimeUTC string `json:"capture_time_utc,omitempty"`
	Path           string `json:"path,omitempty"`
	SizeBytes      int64  `json:"size_bytes,omitempty"`
	Sort           string `json:"sort"`
	Filter         string `json:"filter,omitempty"`
	ID             string `json:"id"`
}

func (r *SQLRepository) CreateLibrary(ctx context.Context, ownerKey, name, timezone string) (Library, error) {
	ownerKey = strings.TrimSpace(ownerKey)
	name = strings.TrimSpace(name)
	timezone = strings.TrimSpace(timezone)
	if ownerKey == "" || !validTransferLabel(name, 120) {
		return Library{}, ErrInvalid
	}
	if timezone == "" {
		timezone = "UTC"
	}
	if _, err := time.LoadLocation(timezone); err != nil {
		return Library{}, ErrInvalid
	}
	now := time.Now().UTC()
	item := Library{ID: uuid.NewString(), Name: name, Timezone: timezone, DefaultMetadataPolicy: "basic", CreatedAt: now, UpdatedAt: now}
	count, err := changedRows(r.db.ExecContext(ctx, `INSERT INTO photo_library(id,owner_key,name,timezone,default_metadata_policy,created_at,updated_at) VALUES(?,?,?,?,'basic',?,?) ON CONFLICT(owner_key,name) DO NOTHING`,
		item.ID, ownerKey, item.Name, item.Timezone, now.Format(timestampFormat), now.Format(timestampFormat)))
	if err != nil {
		return Library{}, fmt.Errorf("photo library: create: %w", err)
	}
	if count == 0 {
		return Library{}, ErrAlreadyExists
	}
	return item, nil
}

func (r *SQLRepository) UpdateLibrary(ctx context.Context, ownerKey, libraryID, name, timezone, defaultMetadataPolicy string) (Library, error) {
	ownerKey = strings.TrimSpace(ownerKey)
	libraryID = strings.TrimSpace(libraryID)
	name = strings.TrimSpace(name)
	timezone = strings.TrimSpace(timezone)
	policy := strings.TrimSpace(defaultMetadataPolicy)
	if !validTransferLabel(name, 120) || timezone == "" || policy != "" && !validPhotoMetadataPolicy(policy) {
		return Library{}, ErrInvalid
	}
	if _, err := time.LoadLocation(timezone); err != nil {
		return Library{}, ErrInvalid
	}
	return withLibraryTx(ctx, r, ownerKey, libraryID, func(tx *sql.Tx) (Library, error) {
		item, err := updateSettings(ctx, tx, ownerKey, libraryID, name, timezone, policy, folderTimestamp(time.Now()))
		if err != nil {
			return Library{}, err
		}
		return item, recordLibraryAudit(ctx, tx, libraryID, "library_updated", "", "", 0, "collection_settings")
	})
}

// Both settings forms and portable configurations update the same row.
// Omission retains the current policy. A name conflict changes nothing.
func updateSettings(ctx context.Context, tx *sql.Tx, owner, lib, name, timezone, policy, stamp string) (Library, error) {
	item, err := scanLibrary(tx.QueryRowContext(ctx, `UPDATE photo_library SET name=?1,timezone=?2,
 default_metadata_policy=COALESCE(NULLIF(?3,''),default_metadata_policy),updated_at=?4
 WHERE id=?5 AND owner_key=?6 AND NOT EXISTS(SELECT 1 FROM photo_library WHERE owner_key=?6 AND name=?1 AND id<>?5)
 RETURNING id,name,timezone,default_metadata_policy,created_at,updated_at`, name, timezone, policy, stamp, lib, owner))
	// Ownership was checked in this transaction, leaving only a conflicting name.
	if errors.Is(err, ErrNotFound) {
		return Library{}, ErrAlreadyExists
	}
	return item, err
}

func (r *SQLRepository) ListLibraries(ctx context.Context, ownerKey string) ([]Library, error) {
	if strings.TrimSpace(ownerKey) == "" {
		return nil, ErrInvalid
	}
	return libraryRows(ctx, r.db, scanLibrary, `SELECT id,name,timezone,default_metadata_policy,created_at,updated_at FROM photo_library WHERE owner_key=? ORDER BY created_at DESC,id DESC`, ownerKey)
}

func (r *SQLRepository) GetLibrary(ctx context.Context, ownerKey, libraryID string) (Library, error) {
	if strings.TrimSpace(ownerKey) == "" || strings.TrimSpace(libraryID) == "" {
		return Library{}, ErrInvalid
	}
	return scanLibrary(r.db.QueryRowContext(ctx, `SELECT id,name,timezone,default_metadata_policy,created_at,updated_at FROM photo_library WHERE id=? AND owner_key=?`, libraryID, ownerKey))
}

func (r *SQLRepository) requireOwnedAsset(ctx context.Context, ownerKey, libraryID, assetID string) error {
	return requireAssetOwner(ctx, r.db, ownerKey, libraryID, assetID)
}

func requireAssetOwner(ctx context.Context, tx SQLReader, ownerKey, libraryID, assetID string) error {
	if strings.TrimSpace(ownerKey) == "" || libraryID == "" || assetID == "" {
		return ErrInvalid
	}
	var found int
	err := tx.QueryRowContext(ctx, `SELECT 1 FROM photo_asset a JOIN photo_library l ON l.id=a.library_id
WHERE a.library_id=? AND a.id=? AND l.owner_key=?`, libraryID, assetID, ownerKey).Scan(&found)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("photo library: verify asset owner: %w", err)
	}
	return nil
}

func (r *SQLRepository) requireOwnedLibrary(ctx context.Context, ownerKey, libraryID string) error {
	return requireLibraryOwner(ctx, r.db, ownerKey, libraryID)
}

func requireLibraryOwner(ctx context.Context, db SQLReader, ownerKey, libraryID string) error {
	if strings.TrimSpace(ownerKey) == "" || strings.TrimSpace(libraryID) == "" {
		return ErrInvalid
	}
	var found int
	if err := db.QueryRowContext(ctx, `SELECT 1 FROM photo_library WHERE id=? AND owner_key=?`, libraryID, ownerKey).Scan(&found); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		return fmt.Errorf("photo library: verify library owner: %w", err)
	}
	return nil
}

func (r *SQLRepository) requireOwnedSubject(ctx context.Context, ownerKey, libraryID, subjectID string) error {
	if strings.TrimSpace(ownerKey) == "" || strings.TrimSpace(libraryID) == "" || strings.TrimSpace(subjectID) == "" {
		return ErrInvalid
	}
	var found int
	if err := r.db.QueryRowContext(ctx, `SELECT 1 FROM photo_subject s JOIN photo_library l ON l.id=s.library_id
WHERE s.id=? AND s.library_id=? AND l.owner_key=?`, subjectID, libraryID, ownerKey).Scan(&found); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		return fmt.Errorf("photo library: verify subject owner: %w", err)
	}
	return nil
}

func scanLibrary(row rowScanner) (Library, error) {
	var item Library
	var createdAt, updatedAt string
	if err := row.Scan(&item.ID, &item.Name, &item.Timezone, &item.DefaultMetadataPolicy, &createdAt, &updatedAt); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return Library{}, ErrNotFound
		}
		return Library{}, fmt.Errorf("photo library: scan: %w", err)
	}
	var err error
	item.CreatedAt, err = time.Parse(timestampFormat, createdAt)
	if err != nil {
		return Library{}, fmt.Errorf("photo library: parse created time: %w", err)
	}
	item.UpdatedAt, err = time.Parse(timestampFormat, updatedAt)
	if err != nil {
		return Library{}, fmt.Errorf("photo library: parse updated time: %w", err)
	}
	return item, nil
}

func isLowerHex(value string) bool {
	decoded, err := hex.DecodeString(value)
	return err == nil && len(decoded) == 32 && strings.ToLower(value) == value
}
