package library

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"golang.org/x/text/unicode/norm"

	"image-tools/internal/photocategories"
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

type SQLExecutor interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

type sqlTransaction interface {
	SQLExecutor
	Commit() error
	Rollback() error
}

type sqlTransactor interface {
	SQLExecutor
	BeginTx(context.Context, *sql.TxOptions) (*sql.Tx, error)
}

type SQLRepository struct{ db SQLExecutor }

func NewSQLRepository(db SQLExecutor) *SQLRepository { return &SQLRepository{db: db} }

type assetCursor struct {
	ImportedAt     string `json:"imported_at"`
	CaptureTimeUTC string `json:"capture_time_utc,omitempty"`
	Path           string `json:"path,omitempty"`
	SizeBytes      int64  `json:"size_bytes,omitempty"`
	Sort           string `json:"sort"`
	Filter         string `json:"filter,omitempty"`
	ID             string `json:"id"`
}

type unknownOrientationCursor struct {
	LibraryID string `json:"library_id"`
	ID        string `json:"id"`
}

func (r *SQLRepository) CreateLibrary(ctx context.Context, ownerKey, name, timezone string) (Library, error) {
	ownerKey = strings.TrimSpace(ownerKey)
	name = strings.TrimSpace(name)
	timezone = strings.TrimSpace(timezone)
	if ownerKey == "" || name == "" || len(name) > 120 {
		return Library{}, ErrInvalid
	}
	if timezone == "" {
		timezone = "UTC"
	}
	if _, err := time.LoadLocation(timezone); err != nil {
		return Library{}, ErrInvalid
	}
	now := time.Now().UTC()
	item := Library{ID: uuid.NewString(), Name: name, Timezone: timezone, DefaultMetadataPolicy: "none", CreatedAt: now, UpdatedAt: now}
	_, err := r.db.ExecContext(ctx, `INSERT INTO photo_library(id,owner_key,name,timezone,created_at,updated_at) VALUES(?,?,?,?,?,?)`,
		item.ID, ownerKey, item.Name, item.Timezone, now.Format(timestampFormat), now.Format(timestampFormat))
	if err != nil {
		return Library{}, fmt.Errorf("photo library: create: %w", err)
	}
	return item, nil
}

func (r *SQLRepository) UpdateLibrary(ctx context.Context, ownerKey, libraryID, name, timezone, defaultMetadataPolicy string) (Library, error) {
	ownerKey = strings.TrimSpace(ownerKey)
	libraryID = strings.TrimSpace(libraryID)
	name = strings.TrimSpace(name)
	timezone = strings.TrimSpace(timezone)
	if ownerKey == "" || libraryID == "" || name == "" || len(name) > 120 || timezone == "" {
		return Library{}, ErrInvalid
	}
	if _, err := time.LoadLocation(timezone); err != nil {
		return Library{}, ErrInvalid
	}
	defaultMetadataPolicy = strings.TrimSpace(defaultMetadataPolicy)
	if defaultMetadataPolicy != "" && !validPhotoMetadataPolicy(defaultMetadataPolicy) {
		return Library{}, ErrInvalid
	}
	transactor, ok := r.db.(sqlTransactor)
	if !ok {
		return Library{}, errors.New("photo library: database does not support transactions")
	}
	tx, err := transactor.BeginTx(ctx, nil)
	if err != nil {
		return Library{}, err
	}
	defer tx.Rollback()
	var owned int
	if err = tx.QueryRowContext(ctx, `SELECT 1 FROM photo_library WHERE id=? AND owner_key=?`, libraryID, ownerKey).Scan(&owned); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return Library{}, ErrNotFound
		}
		return Library{}, err
	}
	if defaultMetadataPolicy == "" {
		if err = tx.QueryRowContext(ctx, `SELECT default_metadata_policy FROM photo_library WHERE id=? AND owner_key=?`, libraryID, ownerKey).Scan(&defaultMetadataPolicy); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return Library{}, ErrNotFound
			}
			return Library{}, err
		}
	}
	var conflict int
	err = tx.QueryRowContext(ctx, `SELECT 1 FROM photo_library WHERE owner_key=? AND name=? AND id<>?`, ownerKey, name, libraryID).Scan(&conflict)
	if err == nil {
		return Library{}, ErrAlreadyExists
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return Library{}, err
	}
	now := time.Now().UTC()
	stamp := now.Format(timestampFormat)
	if _, err = tx.ExecContext(ctx, `UPDATE photo_library SET name=?,timezone=?,default_metadata_policy=?,updated_at=? WHERE id=? AND owner_key=?`, name, timezone, defaultMetadataPolicy, stamp, libraryID, ownerKey); err != nil {
		return Library{}, fmt.Errorf("photo library: update: %w", err)
	}
	if err = recordLibraryAudit(ctx, tx, libraryID, "library_updated", "", "", 0, "collection_settings"); err != nil {
		return Library{}, err
	}
	if err = tx.Commit(); err != nil {
		return Library{}, err
	}
	return scanLibrary(r.db.QueryRowContext(ctx, `SELECT id,name,timezone,default_metadata_policy,created_at,updated_at FROM photo_library WHERE id=? AND owner_key=?`, libraryID, ownerKey))
}

// ImportConfiguration merges one validated portable configuration into an
// owned collection. Omitted entries are retained; photo and membership rows
// are never changed. Detection policy changes share this transaction so the
// configuration cannot be only partially applied.
func (r *SQLRepository) ImportConfiguration(ctx context.Context, ownerKey, libraryID string, config PortableConfiguration, applyDetectionPolicies bool) ([]string, error) {
	if strings.TrimSpace(ownerKey) == "" || strings.TrimSpace(libraryID) == "" {
		return nil, ErrInvalid
	}
	config, err := normalizePortableConfiguration(config)
	if err != nil {
		return nil, err
	}
	transactor, ok := r.db.(sqlTransactor)
	if !ok {
		return nil, errors.New("photo library: database does not support transactions")
	}
	tx, err := transactor.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("photo library: begin configuration import: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	var owned int
	if err := tx.QueryRowContext(ctx, `SELECT 1 FROM photo_library WHERE id=? AND owner_key=?`, libraryID, ownerKey).Scan(&owned); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("photo library: verify configuration import owner: %w", err)
	}
	var conflictingName int
	err = tx.QueryRowContext(ctx, `SELECT 1 FROM photo_library WHERE owner_key=? AND name=? AND id<>?`, ownerKey, config.Collection.Name, libraryID).Scan(&conflictingName)
	if err == nil {
		return nil, ErrAlreadyExists
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("photo library: check imported collection name: %w", err)
	}
	now := time.Now().UTC()
	stamp := now.Format(timestampFormat)
	if _, err := tx.ExecContext(ctx, `UPDATE photo_library SET name=?,timezone=?,default_metadata_policy=?,updated_at=? WHERE id=? AND owner_key=?`,
		config.Collection.Name, config.Collection.Timezone, config.Collection.DefaultMetadataPolicy, stamp, libraryID, ownerKey); err != nil {
		return nil, fmt.Errorf("photo library: update collection from configuration: %w", err)
	}
	for _, folder := range config.Folders {
		settingsJSON, err := json.Marshal(folder.Settings)
		if err != nil {
			return nil, fmt.Errorf("photo library: encode imported folder settings: %w", err)
		}
		removedAt := any(nil)
		if folder.Archived {
			removedAt = stamp
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO photo_source_folder(id,library_id,label,settings_json,created_at,updated_at,removed_at)
VALUES(?,?,?,?,?,?,?) ON CONFLICT(library_id,label) DO UPDATE SET settings_json=excluded.settings_json,updated_at=excluded.updated_at,removed_at=excluded.removed_at`,
			uuid.NewString(), libraryID, folder.Label, string(settingsJSON), stamp, stamp, removedAt)
		if err != nil {
			return nil, fmt.Errorf("photo library: merge imported source folder: %w", err)
		}
	}
	for _, label := range config.Tags {
		normalized := norm.NFC.String(strings.ToLower(label))
		_, err := tx.ExecContext(ctx, `INSERT INTO photo_tag(id,library_id,label,normalized_label,created_at) VALUES(?,?,?,?,?) ON CONFLICT(library_id,normalized_label) DO NOTHING`, uuid.NewString(), libraryID, label, normalized, stamp)
		if err != nil {
			return nil, fmt.Errorf("photo library: merge imported tag label: %w", err)
		}
	}
	for _, label := range config.Albums {
		labelKey := norm.NFC.String(strings.ToLower(label))
		_, err := tx.ExecContext(ctx, `INSERT INTO photo_album(id,library_id,label,label_key,created_at,updated_at) VALUES(?,?,?,?,?,?) ON CONFLICT(library_id,label_key) DO NOTHING`, uuid.NewString(), libraryID, label, labelKey, stamp, stamp)
		if err != nil {
			return nil, fmt.Errorf("photo library: merge imported album: %w", err)
		}
	}
	for _, subject := range config.Subjects {
		normalized := norm.NFC.String(strings.ToLower(subject.Label))
		id := uuid.NewString()
		result, err := tx.ExecContext(ctx, `INSERT INTO photo_subject(id,library_id,kind,label,normalized_label,created_at)
VALUES(?,?,?,?,?,?) ON CONFLICT(library_id,kind,normalized_label) DO NOTHING`, id, libraryID, subject.Kind, subject.Label, normalized, stamp)
		if err != nil {
			return nil, fmt.Errorf("photo library: merge imported subject: %w", err)
		}
		inserted, err := result.RowsAffected()
		if err != nil {
			return nil, fmt.Errorf("photo library: inspect imported subject: %w", err)
		}
		if inserted > 0 {
			if err := recordLibraryAudit(ctx, tx, libraryID, "subject_created", id, "", 0, subject.Kind); err != nil {
				return nil, err
			}
		}
	}
	for _, view := range config.SavedViews {
		subjectID := ""
		if view.Subject != nil {
			normalized := norm.NFC.String(strings.ToLower(view.Subject.Label))
			if err := tx.QueryRowContext(ctx, `SELECT id FROM photo_subject WHERE library_id=? AND kind=? AND normalized_label=?`, libraryID, view.Subject.Kind, normalized).Scan(&subjectID); errors.Is(err, sql.ErrNoRows) {
				return nil, fmt.Errorf("photo library: saved view subject is not present in destination: %w", ErrNotFound)
			} else if err != nil {
				return nil, fmt.Errorf("photo library: resolve saved view subject: %w", err)
			}
		}
		reviewJSON, err := json.Marshal(view.ReviewFilters)
		if err != nil {
			return nil, fmt.Errorf("photo library: encode imported review filters: %w", err)
		}
		structuralJSON, err := json.Marshal(view.StructuralFilters)
		if err != nil {
			return nil, fmt.Errorf("photo library: encode imported structural filters: %w", err)
		}
		labelKey := norm.NFC.String(strings.ToLower(view.Label))
		_, err = tx.ExecContext(ctx, `INSERT INTO photo_saved_search(id,library_id,label,label_key,query_text,sort_order,subject_id,review_filters_json,structural_filters_json,created_at,updated_at)
VALUES(?,?,?,?,?,?,?,?,?,?,?) ON CONFLICT(library_id,label_key) DO UPDATE SET label=excluded.label,query_text=excluded.query_text,sort_order=excluded.sort_order,subject_id=excluded.subject_id,review_filters_json=excluded.review_filters_json,structural_filters_json=excluded.structural_filters_json,updated_at=excluded.updated_at`,
			uuid.NewString(), libraryID, view.Label, labelKey, view.Query, view.Sort, subjectID, string(reviewJSON), string(structuralJSON), stamp, stamp)
		if err != nil {
			return nil, fmt.Errorf("photo library: merge imported saved view: %w", err)
		}
	}

	jobIDs := make([]string, 0)
	if applyDetectionPolicies {
		var faceEnabled, petEnabled int
		faceErr := tx.QueryRowContext(ctx, `SELECT enabled FROM photo_library_face_policy WHERE library_id=?`, libraryID).Scan(&faceEnabled)
		if faceErr != nil && !errors.Is(faceErr, sql.ErrNoRows) {
			return nil, fmt.Errorf("photo library: inspect face policy for import: %w", faceErr)
		}
		petErr := tx.QueryRowContext(ctx, `SELECT enabled FROM photo_library_pet_policy WHERE library_id=?`, libraryID).Scan(&petEnabled)
		if petErr != nil && !errors.Is(petErr, sql.ErrNoRows) {
			return nil, fmt.Errorf("photo library: inspect pet policy for import: %w", petErr)
		}
		if (faceEnabled == 1) != config.Collection.FaceDetectionEnabled {
			value := 0
			outcome := "disabled"
			if config.Collection.FaceDetectionEnabled {
				value, outcome = 1, "enabled"
			}
			_, err := tx.ExecContext(ctx, `INSERT INTO photo_library_face_policy(library_id,enabled,revision,updated_at) VALUES(?,?,1,?) ON CONFLICT(library_id) DO UPDATE SET enabled=excluded.enabled,revision=photo_library_face_policy.revision+1,updated_at=excluded.updated_at`, libraryID, value, stamp)
			if err != nil {
				return nil, fmt.Errorf("photo library: apply imported face policy: %w", err)
			}
			var revision int
			if err := tx.QueryRowContext(ctx, `SELECT revision FROM photo_library_face_policy WHERE library_id=?`, libraryID).Scan(&revision); err != nil {
				return nil, fmt.Errorf("photo library: read imported face revision: %w", err)
			}
			if err := recordLibraryAudit(ctx, tx, libraryID, "face_policy_changed", "", "", revision, outcome); err != nil {
				return nil, err
			}
			if value == 0 {
				if _, err := tx.ExecContext(ctx, `DELETE FROM photo_face_subject WHERE library_id=?`, libraryID); err != nil {
					return nil, fmt.Errorf("photo library: clear face assignments for imported policy: %w", err)
				}
				if _, err := tx.ExecContext(ctx, `DELETE FROM photo_face_detection WHERE library_id=?`, libraryID); err != nil {
					return nil, fmt.Errorf("photo library: clear face detections for imported policy: %w", err)
				}
			}
		}
		if (petEnabled == 1) != config.Collection.PetDetectionEnabled {
			value := 0
			outcome := "disabled"
			if config.Collection.PetDetectionEnabled {
				value, outcome = 1, "enabled"
			} else {
				if _, err := tx.ExecContext(ctx, `UPDATE photo_pet_detection_reservation SET state='revoked' WHERE library_id=?`, libraryID); err != nil {
					return nil, fmt.Errorf("photo library: revoke pet jobs for imported policy: %w", err)
				}
				rows, err := tx.QueryContext(ctx, `SELECT job_id FROM photo_pet_detection_job WHERE library_id=? ORDER BY created_at,job_id`, libraryID)
				if err != nil {
					return nil, fmt.Errorf("photo library: list pet jobs for imported policy: %w", err)
				}
				for rows.Next() {
					var jobID string
					if err := rows.Scan(&jobID); err != nil {
						_ = rows.Close()
						return nil, err
					}
					jobIDs = append(jobIDs, jobID)
				}
				if err := rows.Err(); err != nil {
					_ = rows.Close()
					return nil, err
				}
				if err := rows.Close(); err != nil {
					return nil, err
				}
			}
			_, err := tx.ExecContext(ctx, `INSERT INTO photo_library_pet_policy(library_id,enabled,revision,updated_at) VALUES(?,?,1,?) ON CONFLICT(library_id) DO UPDATE SET enabled=excluded.enabled,revision=photo_library_pet_policy.revision+1,updated_at=excluded.updated_at`, libraryID, value, stamp)
			if err != nil {
				return nil, fmt.Errorf("photo library: apply imported pet policy: %w", err)
			}
			var revision int
			if err := tx.QueryRowContext(ctx, `SELECT revision FROM photo_library_pet_policy WHERE library_id=?`, libraryID).Scan(&revision); err != nil {
				return nil, fmt.Errorf("photo library: read imported pet revision: %w", err)
			}
			if err := recordLibraryAudit(ctx, tx, libraryID, "pet_policy_changed", "", "", revision, outcome); err != nil {
				return nil, err
			}
			if value == 0 {
				if _, err := tx.ExecContext(ctx, `DELETE FROM photo_pet_detection_subject WHERE library_id=?`, libraryID); err != nil {
					return nil, fmt.Errorf("photo library: clear pet assignments for imported policy: %w", err)
				}
				if _, err := tx.ExecContext(ctx, `DELETE FROM photo_pet_detection WHERE library_id=?`, libraryID); err != nil {
					return nil, fmt.Errorf("photo library: clear pet detections for imported policy: %w", err)
				}
			}
		}
	}
	quantity := len(config.Folders) + len(config.Tags) + len(config.Albums) + len(config.Subjects) + len(config.SavedViews)
	if err := recordLibraryAudit(ctx, tx, libraryID, "configuration_imported", "", "", quantity, "merged"); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("photo library: commit configuration import: %w", err)
	}
	return jobIDs, nil
}

func (r *SQLRepository) ListLibraries(ctx context.Context, ownerKey string) ([]Library, error) {
	if strings.TrimSpace(ownerKey) == "" {
		return nil, ErrInvalid
	}
	rows, err := r.db.QueryContext(ctx, `SELECT id,name,timezone,default_metadata_policy,created_at,updated_at FROM photo_library WHERE owner_key=? ORDER BY created_at DESC,id DESC`, ownerKey)
	if err != nil {
		return nil, fmt.Errorf("photo library: list: %w", err)
	}
	defer rows.Close()
	result := make([]Library, 0)
	for rows.Next() {
		item, err := scanLibrary(rows)
		if err != nil {
			return nil, err
		}
		result = append(result, item)
	}
	return result, rows.Err()
}

func (r *SQLRepository) GetLibrary(ctx context.Context, ownerKey, libraryID string) (Library, error) {
	if strings.TrimSpace(ownerKey) == "" || strings.TrimSpace(libraryID) == "" {
		return Library{}, ErrInvalid
	}
	return scanLibrary(r.db.QueryRowContext(ctx, `SELECT id,name,timezone,default_metadata_policy,created_at,updated_at FROM photo_library WHERE id=? AND owner_key=?`, libraryID, ownerKey))
}

type auditEventCursor struct {
	OccurredAt string `json:"occurred_at"`
	ID         string `json:"id"`
}

type userTagCatalogCursor struct {
	AfterLabel string `json:"after_label"`
	AfterID    string `json:"after_id"`
	LibraryID  string `json:"library_id"`
	Query      string `json:"query"`
}

func recordLibraryAudit(ctx context.Context, tx SQLExecutor, libraryID, eventType, targetID, relatedID string, quantity int, outcome string) error {
	if libraryID == "" || eventType == "" || quantity < 0 {
		return ErrInvalid
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO photo_library_audit_event(id,library_id,event_type,target_id,related_id,quantity,outcome,occurred_at)
VALUES(?,?,?,?,?,?,?,?)`, uuid.NewString(), libraryID, eventType, targetID, relatedID, quantity, outcome, time.Now().UTC().Format(timestampFormat))
	if err != nil {
		return fmt.Errorf("photo library: record photo library audit event: %w", err)
	}
	return nil
}

func (r *SQLRepository) ListAuditEvents(ctx context.Context, ownerKey, libraryID string, limit int, cursor string) ([]AuditEvent, string, error) {
	if strings.TrimSpace(ownerKey) == "" || strings.TrimSpace(libraryID) == "" {
		return nil, "", ErrInvalid
	}
	if limit <= 0 {
		limit = 100
	}
	if limit > maxPageSize {
		limit = maxPageSize
	}
	anchor := auditEventCursor{}
	if cursor != "" {
		if len(cursor) > 2048 {
			return nil, "", ErrInvalidCursor
		}
		decoded, err := base64.RawURLEncoding.DecodeString(cursor)
		if err != nil || json.Unmarshal(decoded, &anchor) != nil || anchor.ID == "" {
			return nil, "", ErrInvalidCursor
		}
		if _, err := time.Parse(timestampFormat, anchor.OccurredAt); err != nil {
			return nil, "", ErrInvalidCursor
		}
	}
	var rows *sql.Rows
	var err error
	if cursor == "" {
		rows, err = r.db.QueryContext(ctx, `SELECT e.id,e.library_id,e.event_type,e.target_id,e.related_id,e.quantity,e.outcome,e.occurred_at
FROM photo_library_audit_event e JOIN photo_library l ON l.id=e.library_id
WHERE l.id=? AND l.owner_key=? ORDER BY e.occurred_at DESC,e.id DESC LIMIT ?`, libraryID, ownerKey, limit+1)
	} else {
		rows, err = r.db.QueryContext(ctx, `SELECT e.id,e.library_id,e.event_type,e.target_id,e.related_id,e.quantity,e.outcome,e.occurred_at
FROM photo_library_audit_event e JOIN photo_library l ON l.id=e.library_id
WHERE l.id=? AND l.owner_key=? AND (e.occurred_at<? OR (e.occurred_at=? AND e.id<?))
ORDER BY e.occurred_at DESC,e.id DESC LIMIT ?`, libraryID, ownerKey, anchor.OccurredAt, anchor.OccurredAt, anchor.ID, limit+1)
	}
	if err != nil {
		return nil, "", fmt.Errorf("photo library: list photo library audit events: %w", err)
	}
	defer rows.Close()
	items := make([]AuditEvent, 0, limit+1)
	for rows.Next() {
		var item AuditEvent
		var occurredAt string
		if err := rows.Scan(&item.ID, &item.LibraryID, &item.EventType, &item.TargetID, &item.RelatedID, &item.Quantity, &item.Outcome, &occurredAt); err != nil {
			return nil, "", fmt.Errorf("photo library: scan photo library audit event: %w", err)
		}
		item.OccurredAt, err = time.Parse(timestampFormat, occurredAt)
		if err != nil {
			return nil, "", fmt.Errorf("photo library: parse photo library audit event time: %w", err)
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, "", err
	}
	next := ""
	if len(items) > limit {
		items = items[:limit]
		last := items[len(items)-1]
		encoded, err := json.Marshal(auditEventCursor{OccurredAt: last.OccurredAt.UTC().Format(timestampFormat), ID: last.ID})
		if err != nil {
			return nil, "", fmt.Errorf("photo library: encode photo library audit cursor: %w", err)
		}
		next = base64.RawURLEncoding.EncodeToString(encoded)
	}
	return items, next, nil
}

func (r *SQLRepository) RecordExportRequest(ctx context.Context, ownerKey, libraryID string, assetCount int) error {
	if strings.TrimSpace(ownerKey) == "" || strings.TrimSpace(libraryID) == "" || assetCount < 1 || assetCount > maxBatchAssetCount {
		return ErrInvalid
	}
	transactor, ok := r.db.(sqlTransactor)
	if !ok {
		return errors.New("photo library: database does not support transactions")
	}
	tx, err := transactor.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("photo library: begin export audit record: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	var owned int
	if err := tx.QueryRowContext(ctx, `SELECT 1 FROM photo_library WHERE id=? AND owner_key=?`, libraryID, ownerKey).Scan(&owned); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		return fmt.Errorf("photo library: verify export owner: %w", err)
	}
	if err := recordLibraryAudit(ctx, tx, libraryID, "photo_export_requested", "", "", assetCount, "zip"); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("photo library: commit export audit record: %w", err)
	}
	return nil
}

func (r *SQLRepository) GetAsset(ctx context.Context, ownerKey, libraryID, assetID string) (Asset, error) {
	if strings.TrimSpace(ownerKey) == "" || strings.TrimSpace(libraryID) == "" || strings.TrimSpace(assetID) == "" {
		return Asset{}, ErrInvalid
	}
	var asset Asset
	var importedAt string
	err := r.db.QueryRowContext(ctx, `SELECT a.id,a.library_id,a.sha256,a.media_kind,a.media_type,a.format,a.width,a.height,a.exif_orientation,a.size_bytes,a.blob_ref,a.metadata_json,a.imported_at,
(SELECT COALESCE(MIN(relative_path),'') FROM photo_asset_location WHERE library_id=a.library_id AND asset_id=a.id),
(SELECT COUNT(*) FROM photo_asset_location WHERE library_id=a.library_id AND asset_id=a.id)
FROM photo_asset a JOIN photo_library l ON l.id=a.library_id
WHERE l.owner_key=? AND l.id=? AND a.id=?`, ownerKey, libraryID, assetID).Scan(
		&asset.ID, &asset.LibraryID, &asset.SHA256, &asset.MediaKind, &asset.MediaType, &asset.Format, &asset.Width, &asset.Height,
		&asset.Orientation, &asset.SizeBytes, &asset.BlobRef, &asset.MetadataJSON, &importedAt, &asset.RelativePath, &asset.LocationCount)
	if errors.Is(err, sql.ErrNoRows) {
		return Asset{}, ErrNotFound
	}
	if err != nil {
		return Asset{}, fmt.Errorf("photo library: get asset: %w", err)
	}
	asset.ImportedAt, err = time.Parse(timestampFormat, importedAt)
	if err != nil {
		return Asset{}, fmt.Errorf("photo library: parse import time: %w", err)
	}
	return asset, nil
}

func (r *SQLRepository) ListUnknownOrientationAssets(ctx context.Context, ownerKey, libraryID string, limit int, cursor string) ([]Asset, string, error) {
	if strings.TrimSpace(ownerKey) == "" || strings.TrimSpace(libraryID) == "" {
		return nil, "", ErrInvalid
	}
	if limit <= 0 {
		limit = 50
	}
	if limit > 200 {
		limit = 200
	}
	anchor := unknownOrientationCursor{LibraryID: libraryID}
	if cursor != "" {
		if len(cursor) > 2048 {
			return nil, "", ErrInvalidCursor
		}
		decoded, err := base64.RawURLEncoding.DecodeString(cursor)
		if err != nil || json.Unmarshal(decoded, &anchor) != nil || anchor.LibraryID != libraryID || anchor.ID == "" {
			return nil, "", ErrInvalidCursor
		}
	}
	rows, err := r.db.QueryContext(ctx, `SELECT a.id,a.library_id,a.sha256,a.width,a.height,a.size_bytes,a.blob_ref
FROM photo_asset a JOIN photo_library l ON l.id=a.library_id
WHERE l.id=? AND l.owner_key=? AND a.exif_orientation=0 AND a.id>?
ORDER BY a.id LIMIT ?`, libraryID, ownerKey, anchor.ID, limit+1)
	if err != nil {
		return nil, "", fmt.Errorf("photo library: list unknown-orientation assets: %w", err)
	}
	defer rows.Close()
	items := make([]Asset, 0, limit+1)
	for rows.Next() {
		var item Asset
		if err := rows.Scan(&item.ID, &item.LibraryID, &item.SHA256, &item.Width, &item.Height, &item.SizeBytes, &item.BlobRef); err != nil {
			return nil, "", fmt.Errorf("photo library: scan unknown-orientation asset: %w", err)
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, "", fmt.Errorf("photo library: read unknown-orientation assets: %w", err)
	}
	next := ""
	if len(items) > limit {
		items = items[:limit]
		encoded, err := json.Marshal(unknownOrientationCursor{LibraryID: libraryID, ID: items[len(items)-1].ID})
		if err != nil {
			return nil, "", fmt.Errorf("photo library: encode unknown-orientation cursor: %w", err)
		}
		next = base64.RawURLEncoding.EncodeToString(encoded)
	}
	return items, next, nil
}

func (r *SQLRepository) UpdateUnknownAssetOrientation(ctx context.Context, ownerKey, libraryID, assetID, expectedSHA256 string, width, height, orientation int) (bool, error) {
	if strings.TrimSpace(ownerKey) == "" || libraryID == "" || assetID == "" || len(expectedSHA256) != 64 || width <= 0 || height <= 0 || orientation < 1 || orientation > 8 {
		return false, ErrInvalid
	}
	transactor, ok := r.db.(sqlTransactor)
	if !ok {
		return false, errors.New("photo library: database does not support transactions")
	}
	tx, err := transactor.BeginTx(ctx, nil)
	if err != nil {
		return false, fmt.Errorf("photo library: begin orientation update: %w", err)
	}
	defer tx.Rollback()
	result, err := tx.ExecContext(ctx, `UPDATE photo_asset SET width=?,height=?,exif_orientation=?
WHERE id=? AND library_id=? AND sha256=? AND exif_orientation=0
AND EXISTS (SELECT 1 FROM photo_library l WHERE l.id=photo_asset.library_id AND l.owner_key=?)`,
		width, height, orientation, assetID, libraryID, expectedSHA256, ownerKey)
	if err != nil {
		return false, fmt.Errorf("photo library: update unknown asset orientation: %w", err)
	}
	changed, err := result.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("photo library: inspect orientation update: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return false, fmt.Errorf("photo library: commit orientation update: %w", err)
	}
	return changed == 1, nil
}

func (r *SQLRepository) SetAssetTrash(ctx context.Context, ownerKey, libraryID, assetID string, trashed bool) error {
	if strings.TrimSpace(ownerKey) == "" || libraryID == "" || assetID == "" {
		return ErrInvalid
	}
	target, timestamp := "active", ""
	eventType := "asset_restored"
	if trashed {
		target = "trashed"
		timestamp = time.Now().UTC().Format(timestampFormat)
		eventType = "asset_trashed"
	}
	transactor, ok := r.db.(sqlTransactor)
	if !ok {
		return errors.New("photo library: database does not support transactions")
	}
	tx, err := transactor.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("photo library: begin asset trash update: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	var current string
	if err := tx.QueryRowContext(ctx, `SELECT a.lifecycle_state FROM photo_asset a JOIN photo_library l ON l.id=a.library_id
WHERE a.id=? AND a.library_id=? AND l.owner_key=?`, assetID, libraryID, ownerKey).Scan(&current); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		return fmt.Errorf("photo library: read asset trash state: %w", err)
	}
	if current == target {
		return tx.Commit()
	}
	if _, err := tx.ExecContext(ctx, `UPDATE photo_asset SET lifecycle_state=?,trashed_at=? WHERE id=? AND library_id=?`, target, timestamp, assetID, libraryID); err != nil {
		return fmt.Errorf("photo library: update asset trash state: %w", err)
	}
	if err := recordLibraryAudit(ctx, tx, libraryID, eventType, assetID, "", 1, ""); err != nil {
		return err
	}
	return tx.Commit()
}

func (r *SQLRepository) SetAssetsTrash(ctx context.Context, ownerKey, libraryID string, assetIDs []string, trashed bool) (int, error) {
	if err := validateBatchAssetIDs(ownerKey, libraryID, assetIDs); err != nil {
		return 0, err
	}
	transactor, ok := r.db.(sqlTransactor)
	if !ok {
		return 0, errors.New("photo library: database does not support transactions")
	}
	tx, err := transactor.BeginTx(ctx, nil)
	if err != nil {
		return 0, fmt.Errorf("photo library: begin batch asset lifecycle update: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := verifyBatchAssetOwnership(ctx, tx, ownerKey, libraryID, assetIDs); err != nil {
		return 0, err
	}
	state, timestamp := "active", ""
	eventType := "assets_restored"
	if trashed {
		state = "trashed"
		timestamp = time.Now().UTC().Format(timestampFormat)
		eventType = "assets_trashed"
	}
	placeholders := make([]string, len(assetIDs))
	args := []any{state, timestamp, libraryID}
	for i, assetID := range assetIDs {
		placeholders[i] = "?"
		args = append(args, assetID)
	}
	args = append(args, state)
	result, err := tx.ExecContext(ctx, `UPDATE photo_asset SET lifecycle_state=?,trashed_at=?
WHERE library_id=? AND id IN (`+strings.Join(placeholders, ",")+") AND lifecycle_state<>?", args...)
	if err != nil {
		return 0, fmt.Errorf("photo library: update batch asset lifecycle: %w", err)
	}
	updated, err := result.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("photo library: inspect batch asset lifecycle: %w", err)
	}
	if updated > 0 {
		if err := recordLibraryAudit(ctx, tx, libraryID, eventType, "", "", int(updated), ""); err != nil {
			return 0, err
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("photo library: commit batch asset lifecycle: %w", err)
	}
	return int(updated), nil
}

func (r *SQLRepository) GetAssetReview(ctx context.Context, ownerKey, libraryID, assetID string) (AssetReview, error) {
	if _, err := r.GetAsset(ctx, ownerKey, libraryID, assetID); err != nil {
		return AssetReview{}, err
	}
	item := AssetReview{LibraryID: libraryID, AssetID: assetID, ReviewState: "unreviewed"}
	var favorite int
	var updatedAt string
	err := r.db.QueryRowContext(ctx, `SELECT rating,favorite,review_state,note,updated_at
FROM photo_asset_review WHERE library_id=? AND asset_id=?`, libraryID, assetID).Scan(
		&item.Rating, &favorite, &item.ReviewState, &item.Note, &updatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return item, nil
	}
	if err != nil {
		return AssetReview{}, fmt.Errorf("photo library: get asset review: %w", err)
	}
	item.Favorite = favorite != 0
	parsed, err := time.Parse(timestampFormat, updatedAt)
	if err != nil {
		return AssetReview{}, fmt.Errorf("photo library: parse asset review time: %w", err)
	}
	item.UpdatedAt = &parsed
	return item, nil
}

func (r *SQLRepository) SaveAssetReview(ctx context.Context, ownerKey, libraryID, assetID string, review AssetReview) (AssetReview, error) {
	if err := validateAssetReview(review); err != nil {
		return AssetReview{}, ErrInvalid
	}
	if strings.TrimSpace(ownerKey) == "" || libraryID == "" || assetID == "" {
		return AssetReview{}, ErrInvalid
	}
	transactor, ok := r.db.(sqlTransactor)
	if !ok {
		return AssetReview{}, errors.New("photo library: database does not support transactions")
	}
	tx, err := transactor.BeginTx(ctx, nil)
	if err != nil {
		return AssetReview{}, fmt.Errorf("photo library: begin asset review: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	var owned int
	if err := tx.QueryRowContext(ctx, `SELECT 1 FROM photo_asset a JOIN photo_library l ON l.id=a.library_id WHERE a.id=? AND a.library_id=? AND l.owner_key=?`, assetID, libraryID, ownerKey).Scan(&owned); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return AssetReview{}, ErrNotFound
		}
		return AssetReview{}, fmt.Errorf("photo library: verify asset review owner: %w", err)
	}
	now := time.Now().UTC().Format(timestampFormat)
	favorite := 0
	if review.Favorite {
		favorite = 1
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO photo_asset_review(library_id,asset_id,rating,favorite,review_state,note,updated_at)
VALUES(?,?,?,?,?,?,?)
ON CONFLICT(library_id,asset_id) DO UPDATE SET rating=excluded.rating,favorite=excluded.favorite,review_state=excluded.review_state,note=excluded.note,updated_at=excluded.updated_at`,
		libraryID, assetID, review.Rating, favorite, review.ReviewState, review.Note, now)
	if err != nil {
		return AssetReview{}, fmt.Errorf("photo library: save asset review: %w", err)
	}
	if err := recordLibraryAudit(ctx, tx, libraryID, "asset_review_changed", assetID, "", 1, review.ReviewState); err != nil {
		return AssetReview{}, err
	}
	if err := tx.Commit(); err != nil {
		return AssetReview{}, fmt.Errorf("photo library: commit asset review: %w", err)
	}
	return r.GetAssetReview(ctx, ownerKey, libraryID, assetID)
}

func (r *SQLRepository) BatchSaveAssetReview(ctx context.Context, ownerKey, libraryID string, assetIDs []string, review AssetReview) (int, error) {
	if err := validateBatchAssetIDs(ownerKey, libraryID, assetIDs); err != nil {
		return 0, err
	}
	if err := validateAssetReview(review); err != nil {
		return 0, err
	}
	transactor, ok := r.db.(sqlTransactor)
	if !ok {
		return 0, errors.New("photo library: database does not support transactions")
	}
	tx, err := transactor.BeginTx(ctx, nil)
	if err != nil {
		return 0, fmt.Errorf("photo library: begin batch asset review: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := verifyBatchAssetOwnership(ctx, tx, ownerKey, libraryID, assetIDs); err != nil {
		return 0, err
	}
	now := time.Now().UTC().Format(timestampFormat)
	favorite := 0
	if review.Favorite {
		favorite = 1
	}
	for _, assetID := range assetIDs {
		if _, err := tx.ExecContext(ctx, `INSERT INTO photo_asset_review(library_id,asset_id,rating,favorite,review_state,note,updated_at)
VALUES(?,?,?,?,?,?,?)
ON CONFLICT(library_id,asset_id) DO UPDATE SET rating=excluded.rating,favorite=excluded.favorite,review_state=excluded.review_state,note=excluded.note,updated_at=excluded.updated_at`,
			libraryID, assetID, review.Rating, favorite, review.ReviewState, review.Note, now); err != nil {
			return 0, fmt.Errorf("photo library: batch save asset review: %w", err)
		}
	}
	if err := recordLibraryAudit(ctx, tx, libraryID, "asset_reviews_changed", "", "", len(assetIDs), review.ReviewState); err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("photo library: commit batch asset review: %w", err)
	}
	return len(assetIDs), nil
}

func validateAssetReview(review AssetReview) error {
	if review.Rating < 0 || review.Rating > 5 || (review.ReviewState != "unreviewed" && review.ReviewState != "keep" && review.ReviewState != "reject") || utf8.RuneCountInString(review.Note) > 2000 {
		return ErrInvalid
	}
	return nil
}

type assetLocationCursor struct {
	AssetID  string `json:"asset_id"`
	FolderID string `json:"folder_id"`
	Path     string `json:"path"`
}

func (r *SQLRepository) ListAssetLocations(ctx context.Context, ownerKey, libraryID, assetID string, limit int, cursor string) ([]AssetLocation, string, error) {
	if strings.TrimSpace(ownerKey) == "" || strings.TrimSpace(libraryID) == "" || strings.TrimSpace(assetID) == "" {
		return nil, "", ErrInvalid
	}
	if limit <= 0 {
		limit = 100
	}
	if limit > maxPageSize {
		limit = maxPageSize
	}
	if err := r.requireOwnedAsset(ctx, ownerKey, libraryID, assetID); err != nil {
		return nil, "", err
	}
	var anchor assetLocationCursor
	if cursor != "" {
		if len(cursor) > 2048 {
			return nil, "", ErrInvalidCursor
		}
		decoded, err := base64.RawURLEncoding.DecodeString(cursor)
		if err != nil || json.Unmarshal(decoded, &anchor) != nil || anchor.AssetID != assetID || anchor.FolderID == "" {
			return nil, "", ErrInvalidCursor
		}
		path, err := NormalizeRelativePath(anchor.Path)
		if err != nil || path != anchor.Path {
			return nil, "", ErrInvalidCursor
		}
	}
	rows, err := r.db.QueryContext(ctx, `SELECT f.id,f.label,f.removed_at,loc.relative_path,loc.source_modified_at,loc.imported_at
FROM photo_asset_location loc
JOIN photo_source_folder f ON f.id=loc.source_folder_id AND f.library_id=loc.library_id
JOIN photo_asset a ON a.id=loc.asset_id AND a.library_id=loc.library_id
JOIN photo_library l ON l.id=a.library_id
WHERE l.owner_key=? AND l.id=? AND a.id=?
AND (f.id>? OR (f.id=? AND loc.relative_path>?))
ORDER BY f.id,loc.relative_path LIMIT ?`, ownerKey, libraryID, assetID, anchor.FolderID, anchor.FolderID, anchor.Path, limit+1)
	if err != nil {
		return nil, "", fmt.Errorf("photo library: list asset source locations: %w", err)
	}
	defer rows.Close()
	locations := make([]AssetLocation, 0, limit+1)
	for rows.Next() {
		var item AssetLocation
		var removedAt sql.NullString
		var importedAt string
		if err := rows.Scan(&item.SourceFolderID, &item.SourceFolderLabel, &removedAt, &item.RelativePath, &item.SourceModifiedAt, &importedAt); err != nil {
			return nil, "", fmt.Errorf("photo library: scan asset source location: %w", err)
		}
		item.SourceFolderRemoved = removedAt.Valid
		item.ImportedAt, err = time.Parse(timestampFormat, importedAt)
		if err != nil {
			return nil, "", fmt.Errorf("photo library: parse asset location import time: %w", err)
		}
		locations = append(locations, item)
	}
	if err := rows.Err(); err != nil {
		return nil, "", err
	}
	next := ""
	if len(locations) > limit {
		locations = locations[:limit]
		last := locations[len(locations)-1]
		encoded, err := json.Marshal(assetLocationCursor{AssetID: assetID, FolderID: last.SourceFolderID, Path: last.RelativePath})
		if err != nil {
			return nil, "", fmt.Errorf("photo library: encode asset location cursor: %w", err)
		}
		next = base64.RawURLEncoding.EncodeToString(encoded)
	}
	return locations, next, nil
}

func (r *SQLRepository) ListAssetTags(ctx context.Context, ownerKey, libraryID, assetID string) ([]Tag, error) {
	if err := r.requireOwnedAsset(ctx, ownerKey, libraryID, assetID); err != nil {
		return nil, err
	}
	rows, err := r.db.QueryContext(ctx, `SELECT t.id,t.library_id,t.label,at.assignment_source,at.review_state,at.confidence,at.created_at,at.removed_at
FROM photo_asset_tag at
JOIN photo_tag t ON t.id=at.tag_id AND t.library_id=at.library_id
WHERE at.library_id=? AND at.asset_id=?
ORDER BY at.assignment_source,t.normalized_label`, libraryID, assetID)
	if err != nil {
		return nil, fmt.Errorf("photo library: list asset tags: %w", err)
	}
	defer rows.Close()
	tags := make([]Tag, 0)
	for rows.Next() {
		var tag Tag
		var createdAt string
		var removedAt sql.NullString
		if err := rows.Scan(&tag.ID, &tag.LibraryID, &tag.Label, &tag.AssignmentSource, &tag.ReviewState, &tag.Confidence, &createdAt, &removedAt); err != nil {
			return nil, fmt.Errorf("photo library: scan asset tag: %w", err)
		}
		tag.CreatedAt, err = time.Parse(timestampFormat, createdAt)
		if err != nil {
			return nil, fmt.Errorf("photo library: parse tag time: %w", err)
		}
		if removedAt.Valid {
			removed, parseErr := time.Parse(timestampFormat, removedAt.String)
			if parseErr != nil {
				return nil, fmt.Errorf("photo library: parse tag removal time: %w", parseErr)
			}
			tag.RemovedAt = &removed
		}
		tags = append(tags, tag)
	}
	return tags, rows.Err()
}

func (r *SQLRepository) ListUserTagCatalog(ctx context.Context, ownerKey, libraryID, query string, limit int, cursor string) ([]UserTagSummary, string, error) {
	ownerKey = strings.TrimSpace(ownerKey)
	query = norm.NFC.String(strings.TrimSpace(query))
	if ownerKey == "" || libraryID == "" || !utf8.ValidString(query) || utf8.RuneCountInString(query) > maxSearchQueryRunes {
		return nil, "", ErrInvalid
	}
	if limit <= 0 {
		limit = 50
	}
	if limit > maxPageSize {
		limit = maxPageSize
	}
	search := norm.NFC.String(strings.ToLower(query))
	anchor := userTagCatalogCursor{}
	if cursor != "" {
		if len(cursor) > 2048 {
			return nil, "", ErrInvalidCursor
		}
		decoded, err := base64.RawURLEncoding.DecodeString(cursor)
		if err != nil || json.Unmarshal(decoded, &anchor) != nil || anchor.AfterLabel == "" || anchor.AfterID == "" || anchor.LibraryID != libraryID || anchor.Query != search {
			return nil, "", ErrInvalidCursor
		}
	}
	queryText := `SELECT t.id,t.library_id,t.label,t.created_at,
SUM(CASE WHEN at.assignment_source='user' AND at.removed_at IS NULL THEN 1 ELSE 0 END),
SUM(CASE WHEN at.assignment_source='user' AND at.removed_at IS NOT NULL THEN 1 ELSE 0 END),
SUM(CASE WHEN at.assignment_source='model' AND at.review_state='suggested' THEN 1 ELSE 0 END),
SUM(CASE WHEN at.assignment_source='model' AND at.review_state='accepted' THEN 1 ELSE 0 END),
SUM(CASE WHEN at.assignment_source='model' AND at.review_state='rejected' THEN 1 ELSE 0 END)
FROM photo_tag t
JOIN photo_library l ON l.id=t.library_id
LEFT JOIN photo_asset_tag at ON at.library_id=t.library_id AND at.tag_id=t.id
WHERE l.id=? AND l.owner_key=? AND (?='' OR INSTR(t.normalized_label,?)>0)`
	args := []any{libraryID, ownerKey, search, search}
	if cursor != "" {
		queryText += ` AND (t.normalized_label>? OR (t.normalized_label=? AND t.id>?))`
		args = append(args, anchor.AfterLabel, anchor.AfterLabel, anchor.AfterID)
	}
	queryText += ` GROUP BY t.id,t.library_id,t.label,t.created_at,t.normalized_label
ORDER BY t.normalized_label,t.id LIMIT ?`
	args = append(args, limit+1)
	rows, err := r.db.QueryContext(ctx, queryText, args...)
	if err != nil {
		return nil, "", fmt.Errorf("photo library: list user tag catalog: %w", err)
	}
	defer rows.Close()
	items := make([]UserTagSummary, 0, limit+1)
	for rows.Next() {
		var item UserTagSummary
		var createdAt string
		if err := rows.Scan(&item.ID, &item.LibraryID, &item.Label, &createdAt,
			&item.ActiveUserAssignments, &item.RemovedUserAssignments,
			&item.SuggestedModelAssignments, &item.AcceptedModelAssignments, &item.RejectedModelAssignments); err != nil {
			return nil, "", fmt.Errorf("photo library: scan user tag catalog: %w", err)
		}
		item.CreatedAt, err = time.Parse(timestampFormat, createdAt)
		if err != nil {
			return nil, "", fmt.Errorf("photo library: parse user tag catalog time: %w", err)
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, "", err
	}
	next := ""
	if len(items) > limit {
		items = items[:limit]
		last := items[len(items)-1]
		encoded, err := json.Marshal(userTagCatalogCursor{AfterLabel: norm.NFC.String(strings.ToLower(last.Label)), AfterID: last.ID, LibraryID: libraryID, Query: search})
		if err != nil {
			return nil, "", fmt.Errorf("photo library: encode user tag catalog cursor: %w", err)
		}
		next = base64.RawURLEncoding.EncodeToString(encoded)
	}
	return items, next, nil
}

func (r *SQLRepository) AssignUserTag(ctx context.Context, ownerKey, libraryID, assetID, label string) (Tag, error) {
	label = norm.NFC.String(strings.TrimSpace(label))
	normalized := norm.NFC.String(strings.ToLower(label))
	if strings.TrimSpace(ownerKey) == "" || libraryID == "" || assetID == "" || label == "" || !utf8.ValidString(label) || len([]rune(label)) > 64 {
		return Tag{}, ErrInvalid
	}
	transactor, ok := r.db.(sqlTransactor)
	if !ok {
		return Tag{}, errors.New("photo library: database does not support transactions")
	}
	tx, err := transactor.BeginTx(ctx, nil)
	if err != nil {
		return Tag{}, fmt.Errorf("photo library: begin tag assignment: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	now := time.Now().UTC().Format(timestampFormat)
	_, err = tx.ExecContext(ctx, `INSERT INTO photo_tag(id,library_id,label,normalized_label,created_at)
SELECT ?,l.id,?,?,? FROM photo_asset a JOIN photo_library l ON l.id=a.library_id
WHERE a.id=? AND a.library_id=? AND l.owner_key=?
ON CONFLICT(library_id,normalized_label) DO NOTHING`, uuid.NewString(), libraryID, label, normalized, now, assetID, libraryID, ownerKey)
	if err != nil {
		return Tag{}, fmt.Errorf("photo library: create tag: %w", err)
	}
	var tagID string
	if err := tx.QueryRowContext(ctx, `SELECT id FROM photo_tag WHERE library_id=? AND normalized_label=?`, libraryID, normalized).Scan(&tagID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return Tag{}, ErrNotFound
		}
		return Tag{}, fmt.Errorf("photo library: read tag: %w", err)
	}
	result, err := tx.ExecContext(ctx, `INSERT INTO photo_asset_tag(library_id,asset_id,tag_id,assignment_source,confidence,model_id,review_state,created_at)
SELECT a.library_id,a.id,t.id,'user',1.0,'','accepted',?
FROM photo_asset a JOIN photo_library l ON l.id=a.library_id JOIN photo_tag t ON t.library_id=a.library_id
WHERE a.id=? AND a.library_id=? AND t.id=? AND l.owner_key=?
ON CONFLICT(asset_id,tag_id,assignment_source) DO UPDATE SET review_state='accepted',removed_at=NULL`, now, assetID, libraryID, tagID, ownerKey)
	if err != nil {
		return Tag{}, fmt.Errorf("photo library: assign tag: %w", err)
	}
	count, err := result.RowsAffected()
	if err != nil {
		return Tag{}, fmt.Errorf("photo library: inspect tag assignment: %w", err)
	}
	if count != 1 {
		return Tag{}, ErrNotFound
	}
	if err := recordLibraryAudit(ctx, tx, libraryID, "user_tag_assigned", assetID, tagID, 1, ""); err != nil {
		return Tag{}, err
	}
	if err := tx.Commit(); err != nil {
		return Tag{}, fmt.Errorf("photo library: commit tag assignment: %w", err)
	}
	return Tag{ID: tagID, LibraryID: libraryID, Label: label, AssignmentSource: "user", ReviewState: "accepted", Confidence: 1, CreatedAt: time.Now().UTC()}, nil
}

func validateBatchAssetIDs(ownerKey, libraryID string, assetIDs []string) error {
	if strings.TrimSpace(ownerKey) == "" || strings.TrimSpace(libraryID) == "" || len(assetIDs) == 0 || len(assetIDs) > maxBatchAssetCount {
		return ErrInvalid
	}
	seen := make(map[string]struct{}, len(assetIDs))
	for _, assetID := range assetIDs {
		if strings.TrimSpace(assetID) == "" || strings.TrimSpace(assetID) != assetID {
			return ErrInvalid
		}
		if _, exists := seen[assetID]; exists {
			return ErrInvalid
		}
		seen[assetID] = struct{}{}
	}
	return nil
}

func verifyBatchAssetOwnership(ctx context.Context, queryer SQLExecutor, ownerKey, libraryID string, assetIDs []string) error {
	args := []any{libraryID}
	placeholders := make([]string, len(assetIDs))
	for i, assetID := range assetIDs {
		placeholders[i] = "?"
		args = append(args, assetID)
	}
	args = append(args, ownerKey)
	var owned int
	if err := queryer.QueryRowContext(ctx, `SELECT COUNT(*) FROM photo_asset a JOIN photo_library l ON l.id=a.library_id
WHERE a.library_id=? AND a.id IN (`+strings.Join(placeholders, ",")+`) AND l.owner_key=?`, args...).Scan(&owned); err != nil {
		return fmt.Errorf("photo library: verify batch asset ownership: %w", err)
	}
	if owned != len(assetIDs) {
		return ErrNotFound
	}
	return nil
}

// BatchAssignUserTag assigns one user-authored tag to a bounded set of assets
// atomically. Every asset must belong to the same owner-scoped library.
func (r *SQLRepository) BatchAssignUserTag(ctx context.Context, ownerKey, libraryID string, assetIDs []string, label string) (int, error) {
	label = norm.NFC.String(strings.TrimSpace(label))
	normalized := norm.NFC.String(strings.ToLower(label))
	if label == "" || !utf8.ValidString(label) || len([]rune(label)) > 64 {
		return 0, ErrInvalid
	}
	if err := validateBatchAssetIDs(ownerKey, libraryID, assetIDs); err != nil {
		return 0, err
	}
	transactor, ok := r.db.(sqlTransactor)
	if !ok {
		return 0, errors.New("photo library: database does not support transactions")
	}
	tx, err := transactor.BeginTx(ctx, nil)
	if err != nil {
		return 0, fmt.Errorf("photo library: begin batch tag assignment: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := verifyBatchAssetOwnership(ctx, tx, ownerKey, libraryID, assetIDs); err != nil {
		return 0, err
	}
	now := time.Now().UTC().Format(timestampFormat)
	_, err = tx.ExecContext(ctx, `INSERT INTO photo_tag(id,library_id,label,normalized_label,created_at)
SELECT ?,id,?,?,? FROM photo_library WHERE id=? AND owner_key=?
ON CONFLICT(library_id,normalized_label) DO NOTHING`, uuid.NewString(), label, normalized, now, libraryID, ownerKey)
	if err != nil {
		return 0, fmt.Errorf("photo library: create batch tag: %w", err)
	}
	var tagID string
	if err := tx.QueryRowContext(ctx, `SELECT id FROM photo_tag WHERE library_id=? AND normalized_label=?`, libraryID, normalized).Scan(&tagID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return 0, ErrNotFound
		}
		return 0, fmt.Errorf("photo library: read batch tag: %w", err)
	}
	for _, assetID := range assetIDs {
		if _, err := tx.ExecContext(ctx, `INSERT INTO photo_asset_tag(library_id,asset_id,tag_id,assignment_source,confidence,model_id,review_state,created_at)
VALUES (?, ?, ?, 'user', 1.0, '', 'accepted', ?)
ON CONFLICT(asset_id,tag_id,assignment_source) DO UPDATE SET review_state='accepted',removed_at=NULL`, libraryID, assetID, tagID, now); err != nil {
			return 0, fmt.Errorf("photo library: assign batch tag: %w", err)
		}
	}
	if err := recordLibraryAudit(ctx, tx, libraryID, "user_tags_assigned", "", tagID, len(assetIDs), ""); err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("photo library: commit batch tag assignment: %w", err)
	}
	return len(assetIDs), nil
}

// BatchRemoveUserTag soft-removes one user-authored tag from a bounded set of
// assets atomically. Model suggestions are separate assignments and survive.
func (r *SQLRepository) BatchRemoveUserTag(ctx context.Context, ownerKey, libraryID string, assetIDs []string, label string) (int, error) {
	label = norm.NFC.String(strings.TrimSpace(label))
	normalized := norm.NFC.String(strings.ToLower(label))
	if label == "" || !utf8.ValidString(label) || len([]rune(label)) > 64 {
		return 0, ErrInvalid
	}
	if err := validateBatchAssetIDs(ownerKey, libraryID, assetIDs); err != nil {
		return 0, err
	}
	transactor, ok := r.db.(sqlTransactor)
	if !ok {
		return 0, errors.New("photo library: database does not support transactions")
	}
	tx, err := transactor.BeginTx(ctx, nil)
	if err != nil {
		return 0, fmt.Errorf("photo library: begin batch tag removal: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := verifyBatchAssetOwnership(ctx, tx, ownerKey, libraryID, assetIDs); err != nil {
		return 0, err
	}
	args := []any{libraryID, libraryID, normalized}
	placeholders := make([]string, len(assetIDs))
	for i, assetID := range assetIDs {
		placeholders[i] = "?"
		args = append(args, assetID)
	}
	args = append(args, libraryID, ownerKey)
	now := time.Now().UTC().Format(timestampFormat)
	result, err := tx.ExecContext(ctx, `UPDATE photo_asset_tag SET removed_at=?
WHERE library_id=? AND assignment_source='user' AND removed_at IS NULL
AND tag_id=(SELECT id FROM photo_tag WHERE library_id=? AND normalized_label=?)
AND asset_id IN (`+strings.Join(placeholders, ",")+`)
AND EXISTS (SELECT 1 FROM photo_library WHERE id=? AND owner_key=?)`, append([]any{now}, args...)...)
	if err != nil {
		return 0, fmt.Errorf("photo library: soft-remove batch user tag: %w", err)
	}
	count, err := result.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("photo library: inspect batch tag removal: %w", err)
	}
	var tagID string
	if err := tx.QueryRowContext(ctx, `SELECT id FROM photo_tag WHERE library_id=? AND normalized_label=?`, libraryID, normalized).Scan(&tagID); err != nil {
		if !errors.Is(err, sql.ErrNoRows) {
			return 0, fmt.Errorf("photo library: read removed user tag: %w", err)
		}
	}
	if count > 0 {
		if err := recordLibraryAudit(ctx, tx, libraryID, "user_tags_removed", "", tagID, int(count), ""); err != nil {
			return 0, err
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("photo library: commit batch tag removal: %w", err)
	}
	return int(count), nil
}

// BatchRestoreUserTag restores one removed user-authored tag assignment across
// a bounded, owner-checked set of assets atomically.
func (r *SQLRepository) BatchRestoreUserTag(ctx context.Context, ownerKey, libraryID string, assetIDs []string, label string) (int, error) {
	label = norm.NFC.String(strings.TrimSpace(label))
	normalized := norm.NFC.String(strings.ToLower(label))
	if label == "" || !utf8.ValidString(label) || len([]rune(label)) > 64 {
		return 0, ErrInvalid
	}
	if err := validateBatchAssetIDs(ownerKey, libraryID, assetIDs); err != nil {
		return 0, err
	}
	transactor, ok := r.db.(sqlTransactor)
	if !ok {
		return 0, errors.New("photo library: database does not support transactions")
	}
	tx, err := transactor.BeginTx(ctx, nil)
	if err != nil {
		return 0, fmt.Errorf("photo library: begin batch tag restore: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := verifyBatchAssetOwnership(ctx, tx, ownerKey, libraryID, assetIDs); err != nil {
		return 0, err
	}
	args := []any{libraryID, libraryID, normalized}
	placeholders := make([]string, len(assetIDs))
	for i, assetID := range assetIDs {
		placeholders[i] = "?"
		args = append(args, assetID)
	}
	args = append(args, libraryID, ownerKey)
	result, err := tx.ExecContext(ctx, `UPDATE photo_asset_tag SET removed_at=NULL
WHERE library_id=? AND assignment_source='user' AND removed_at IS NOT NULL
AND tag_id=(SELECT id FROM photo_tag WHERE library_id=? AND normalized_label=?)
AND asset_id IN (`+strings.Join(placeholders, ",")+`)
AND EXISTS (SELECT 1 FROM photo_library WHERE id=? AND owner_key=?)`, args...)
	if err != nil {
		return 0, fmt.Errorf("photo library: restore batch user tag: %w", err)
	}
	count, err := result.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("photo library: inspect batch tag restore: %w", err)
	}
	var tagID string
	if err := tx.QueryRowContext(ctx, `SELECT id FROM photo_tag WHERE library_id=? AND normalized_label=?`, libraryID, normalized).Scan(&tagID); err != nil {
		if !errors.Is(err, sql.ErrNoRows) {
			return 0, fmt.Errorf("photo library: read restored user tag: %w", err)
		}
	}
	if count > 0 {
		if err := recordLibraryAudit(ctx, tx, libraryID, "user_tags_restored", "", tagID, int(count), ""); err != nil {
			return 0, err
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("photo library: commit batch tag restore: %w", err)
	}
	return int(count), nil
}

func (r *SQLRepository) RemoveUserTagAcrossLibrary(ctx context.Context, ownerKey, libraryID, label string) (int, error) {
	return r.setUserTagRemovedAcrossLibrary(ctx, ownerKey, libraryID, label, true)
}

func (r *SQLRepository) RestoreUserTagAcrossLibrary(ctx context.Context, ownerKey, libraryID, label string) (int, error) {
	return r.setUserTagRemovedAcrossLibrary(ctx, ownerKey, libraryID, label, false)
}

// setUserTagRemovedAcrossLibrary changes all user-authored assignments for one
// normalized label in a single owner-checked transaction. It never touches
// model assignments or deletes the tag/assignment rows, so the inverse action
// can restore the same assignments.
func (r *SQLRepository) setUserTagRemovedAcrossLibrary(ctx context.Context, ownerKey, libraryID, label string, removed bool) (int, error) {
	ownerKey = strings.TrimSpace(ownerKey)
	label = norm.NFC.String(strings.TrimSpace(label))
	normalized := norm.NFC.String(strings.ToLower(label))
	if ownerKey == "" || libraryID == "" || label == "" || !utf8.ValidString(label) || len([]rune(label)) > 64 {
		return 0, ErrInvalid
	}
	transactor, ok := r.db.(sqlTransactor)
	if !ok {
		return 0, errors.New("photo library: database does not support transactions")
	}
	tx, err := transactor.BeginTx(ctx, nil)
	if err != nil {
		return 0, fmt.Errorf("photo library: begin collection tag lifecycle: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	var owned int
	if err := tx.QueryRowContext(ctx, `SELECT 1 FROM photo_library WHERE id=? AND owner_key=?`, libraryID, ownerKey).Scan(&owned); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return 0, ErrNotFound
		}
		return 0, fmt.Errorf("photo library: verify collection tag lifecycle owner: %w", err)
	}
	var tagID string
	if err := tx.QueryRowContext(ctx, `SELECT id FROM photo_tag WHERE library_id=? AND normalized_label=?`, libraryID, normalized).Scan(&tagID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return 0, ErrNotFound
		}
		return 0, fmt.Errorf("photo library: find collection tag: %w", err)
	}
	var result sql.Result
	if removed {
		now := time.Now().UTC().Format(timestampFormat)
		result, err = tx.ExecContext(ctx, `UPDATE photo_asset_tag SET removed_at=?
WHERE library_id=? AND tag_id=? AND assignment_source='user' AND removed_at IS NULL`, now, libraryID, tagID)
	} else {
		result, err = tx.ExecContext(ctx, `UPDATE photo_asset_tag SET removed_at=NULL
WHERE library_id=? AND tag_id=? AND assignment_source='user' AND removed_at IS NOT NULL`, libraryID, tagID)
	}
	if err != nil {
		return 0, fmt.Errorf("photo library: update collection user tag assignments: %w", err)
	}
	count, err := result.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("photo library: inspect collection tag lifecycle: %w", err)
	}
	if count == 0 {
		return 0, ErrNotFound
	}
	event, outcome := "user_tags_removed", "collection"
	if !removed {
		event = "user_tags_restored"
	}
	if err := recordLibraryAudit(ctx, tx, libraryID, event, "", tagID, int(count), outcome); err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("photo library: commit collection tag lifecycle: %w", err)
	}
	return int(count), nil
}

func (r *SQLRepository) BatchAssignSubject(ctx context.Context, ownerKey, libraryID, subjectID string, assetIDs []string) (int, error) {
	if subjectID == "" {
		return 0, ErrInvalid
	}
	if err := validateBatchAssetIDs(ownerKey, libraryID, assetIDs); err != nil {
		return 0, err
	}
	transactor, ok := r.db.(sqlTransactor)
	if !ok {
		return 0, errors.New("photo library: database does not support transactions")
	}
	tx, err := transactor.BeginTx(ctx, nil)
	if err != nil {
		return 0, fmt.Errorf("photo library: begin batch subject assignment: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := verifyBatchAssetOwnership(ctx, tx, ownerKey, libraryID, assetIDs); err != nil {
		return 0, err
	}
	var owned int
	if err := tx.QueryRowContext(ctx, `SELECT 1 FROM photo_subject s JOIN photo_library l ON l.id=s.library_id
WHERE s.id=? AND s.library_id=? AND l.owner_key=?`, subjectID, libraryID, ownerKey).Scan(&owned); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return 0, ErrNotFound
		}
		return 0, fmt.Errorf("photo library: verify batch subject: %w", err)
	}
	args := []any{subjectID, time.Now().UTC().Format(timestampFormat), libraryID}
	placeholders := make([]string, len(assetIDs))
	for i, assetID := range assetIDs {
		placeholders[i] = "?"
		args = append(args, assetID)
	}
	args = append(args, ownerKey)
	result, err := tx.ExecContext(ctx, `INSERT INTO photo_asset_subject(library_id,asset_id,subject_id,assignment_source,created_at)
SELECT a.library_id,a.id,?,'user',? FROM photo_asset a JOIN photo_library l ON l.id=a.library_id
WHERE a.library_id=? AND a.id IN (`+strings.Join(placeholders, ",")+`) AND l.owner_key=? ON CONFLICT(asset_id,subject_id) DO NOTHING`, args...)
	if err != nil {
		return 0, fmt.Errorf("photo library: assign subject to selected photos: %w", err)
	}
	count, err := result.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("photo library: inspect batch subject assignment: %w", err)
	}
	if count > 0 {
		if err := recordLibraryAudit(ctx, tx, libraryID, "subject_assets_assigned", subjectID, "", int(count), ""); err != nil {
			return 0, err
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("photo library: commit batch subject assignment: %w", err)
	}
	return int(count), nil
}

func (r *SQLRepository) BatchRemoveSubject(ctx context.Context, ownerKey, libraryID, subjectID string, assetIDs []string) (int, error) {
	if subjectID == "" {
		return 0, ErrInvalid
	}
	if err := validateBatchAssetIDs(ownerKey, libraryID, assetIDs); err != nil {
		return 0, err
	}
	transactor, ok := r.db.(sqlTransactor)
	if !ok {
		return 0, errors.New("photo library: database does not support transactions")
	}
	tx, err := transactor.BeginTx(ctx, nil)
	if err != nil {
		return 0, fmt.Errorf("photo library: begin batch subject removal: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := verifyBatchAssetOwnership(ctx, tx, ownerKey, libraryID, assetIDs); err != nil {
		return 0, err
	}
	var owned int
	if err := tx.QueryRowContext(ctx, `SELECT 1 FROM photo_subject s JOIN photo_library l ON l.id=s.library_id
WHERE s.id=? AND s.library_id=? AND l.owner_key=?`, subjectID, libraryID, ownerKey).Scan(&owned); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return 0, ErrNotFound
		}
		return 0, fmt.Errorf("photo library: verify batch subject removal: %w", err)
	}
	args := []any{libraryID, subjectID}
	placeholders := make([]string, len(assetIDs))
	for i, assetID := range assetIDs {
		placeholders[i] = "?"
		args = append(args, assetID)
	}
	args = append(args, libraryID, ownerKey)
	result, err := tx.ExecContext(ctx, `DELETE FROM photo_asset_subject
WHERE library_id=? AND subject_id=? AND asset_id IN (`+strings.Join(placeholders, ",")+`)
AND EXISTS (SELECT 1 FROM photo_library WHERE id=? AND owner_key=?)`, args...)
	if err != nil {
		return 0, fmt.Errorf("photo library: remove subject from selected photos: %w", err)
	}
	count, err := result.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("photo library: inspect batch subject removal: %w", err)
	}
	if count > 0 {
		if err := recordLibraryAudit(ctx, tx, libraryID, "subject_assets_removed", subjectID, "", int(count), ""); err != nil {
			return 0, err
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("photo library: commit batch subject removal: %w", err)
	}
	return int(count), nil
}

// RenameUserTag renames or merges a user-authored tag across one owned
// collection. Model assignments remain attached to their original tag label.
func (r *SQLRepository) RenameUserTag(ctx context.Context, ownerKey, libraryID, oldLabel, newLabel string) (int, error) {
	oldLabel = norm.NFC.String(strings.TrimSpace(oldLabel))
	newLabel = norm.NFC.String(strings.TrimSpace(newLabel))
	oldNormalized := norm.NFC.String(strings.ToLower(oldLabel))
	newNormalized := norm.NFC.String(strings.ToLower(newLabel))
	if strings.TrimSpace(ownerKey) == "" || libraryID == "" || oldLabel == "" || newLabel == "" ||
		!utf8.ValidString(oldLabel) || !utf8.ValidString(newLabel) || len([]rune(oldLabel)) > 64 || len([]rune(newLabel)) > 64 || oldNormalized == newNormalized {
		return 0, ErrInvalid
	}
	transactor, ok := r.db.(sqlTransactor)
	if !ok {
		return 0, errors.New("photo library: database does not support transactions")
	}
	tx, err := transactor.BeginTx(ctx, nil)
	if err != nil {
		return 0, fmt.Errorf("photo library: begin tag rename: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	var owned int
	if err := tx.QueryRowContext(ctx, `SELECT 1 FROM photo_library WHERE id=? AND owner_key=?`, libraryID, ownerKey).Scan(&owned); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return 0, ErrNotFound
		}
		return 0, fmt.Errorf("photo library: verify tag rename owner: %w", err)
	}
	var oldTagID string
	if err := tx.QueryRowContext(ctx, `SELECT id FROM photo_tag WHERE library_id=? AND normalized_label=?`, libraryID, oldNormalized).Scan(&oldTagID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return 0, ErrNotFound
		}
		return 0, fmt.Errorf("photo library: find tag to rename: %w", err)
	}
	var sourceAssignments int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM photo_asset_tag WHERE library_id=? AND tag_id=? AND assignment_source='user'`, libraryID, oldTagID).Scan(&sourceAssignments); err != nil {
		return 0, fmt.Errorf("photo library: count user tag assignments: %w", err)
	}
	if sourceAssignments == 0 {
		return 0, ErrNotFound
	}
	now := time.Now().UTC().Format(timestampFormat)
	_, err = tx.ExecContext(ctx, `INSERT INTO photo_tag(id,library_id,label,normalized_label,created_at)
SELECT ?,id,?,?,? FROM photo_library WHERE id=? AND owner_key=?
ON CONFLICT(library_id,normalized_label) DO NOTHING`, uuid.NewString(), newLabel, newNormalized, now, libraryID, ownerKey)
	if err != nil {
		return 0, fmt.Errorf("photo library: create merged tag: %w", err)
	}
	var newTagID string
	if err := tx.QueryRowContext(ctx, `SELECT id FROM photo_tag WHERE library_id=? AND normalized_label=?`, libraryID, newNormalized).Scan(&newTagID); err != nil {
		return 0, fmt.Errorf("photo library: find merged tag: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO photo_asset_tag(library_id,asset_id,tag_id,assignment_source,confidence,model_id,review_state,created_at,removed_at)
SELECT library_id,asset_id,?,'user',1.0,'','accepted',?,removed_at
FROM photo_asset_tag WHERE library_id=? AND tag_id=? AND assignment_source='user'
ON CONFLICT(asset_id,tag_id,assignment_source) DO UPDATE SET
review_state='accepted',
removed_at=CASE WHEN photo_asset_tag.removed_at IS NULL OR excluded.removed_at IS NULL THEN NULL ELSE photo_asset_tag.removed_at END`, newTagID, now, libraryID, oldTagID); err != nil {
		return 0, fmt.Errorf("photo library: move user tag assignments: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM photo_asset_tag WHERE library_id=? AND tag_id=? AND assignment_source='user'`, libraryID, oldTagID); err != nil {
		return 0, fmt.Errorf("photo library: remove old user tag assignments: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM photo_tag WHERE library_id=? AND id=? AND NOT EXISTS (SELECT 1 FROM photo_asset_tag WHERE library_id=? AND tag_id=?)`, libraryID, oldTagID, libraryID, oldTagID); err != nil {
		return 0, fmt.Errorf("photo library: remove unused old tag: %w", err)
	}
	if err := recordLibraryAudit(ctx, tx, libraryID, "user_tag_renamed", oldTagID, newTagID, sourceAssignments, ""); err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("photo library: commit tag rename: %w", err)
	}
	return sourceAssignments, nil
}

func (r *SQLRepository) RemoveUserTag(ctx context.Context, ownerKey, libraryID, assetID, tagID string) error {
	if strings.TrimSpace(ownerKey) == "" || libraryID == "" || assetID == "" || tagID == "" {
		return ErrInvalid
	}
	transactor, ok := r.db.(sqlTransactor)
	if !ok {
		return errors.New("photo library: database does not support transactions")
	}
	tx, err := transactor.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("photo library: begin tag removal: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	now := time.Now().UTC().Format(timestampFormat)
	result, err := tx.ExecContext(ctx, `UPDATE photo_asset_tag SET removed_at=?
WHERE library_id=? AND asset_id=? AND tag_id=? AND assignment_source='user' AND removed_at IS NULL
AND EXISTS (SELECT 1 FROM photo_library WHERE id=? AND owner_key=?)`, now, libraryID, assetID, tagID, libraryID, ownerKey)
	if err != nil {
		return fmt.Errorf("photo library: remove user tag: %w", err)
	}
	count, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("photo library: inspect tag removal: %w", err)
	}
	if count == 0 {
		return ErrNotFound
	}
	if err := recordLibraryAudit(ctx, tx, libraryID, "user_tag_removed", assetID, tagID, 1, ""); err != nil {
		return err
	}
	return tx.Commit()
}

func (r *SQLRepository) RestoreUserTag(ctx context.Context, ownerKey, libraryID, assetID, tagID string) error {
	if strings.TrimSpace(ownerKey) == "" || libraryID == "" || assetID == "" || tagID == "" {
		return ErrInvalid
	}
	transactor, ok := r.db.(sqlTransactor)
	if !ok {
		return errors.New("photo library: database does not support transactions")
	}
	tx, err := transactor.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("photo library: begin tag restore: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	result, err := tx.ExecContext(ctx, `UPDATE photo_asset_tag SET removed_at=NULL
WHERE library_id=? AND asset_id=? AND tag_id=? AND assignment_source='user' AND removed_at IS NOT NULL
AND EXISTS (SELECT 1 FROM photo_library WHERE id=? AND owner_key=?)`, libraryID, assetID, tagID, libraryID, ownerKey)
	if err != nil {
		return fmt.Errorf("photo library: restore user tag: %w", err)
	}
	count, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("photo library: inspect tag restore: %w", err)
	}
	if count == 0 {
		return ErrNotFound
	}
	if err := recordLibraryAudit(ctx, tx, libraryID, "user_tag_restored", assetID, tagID, 1, ""); err != nil {
		return err
	}
	return tx.Commit()
}

func (r *SQLRepository) ListCategorySuggestions(ctx context.Context, ownerKey, libraryID, assetID string) ([]CategorySuggestion, error) {
	if err := r.requireOwnedAsset(ctx, ownerKey, libraryID, assetID); err != nil {
		return nil, err
	}
	rows, err := r.db.QueryContext(ctx, `SELECT id,library_id,asset_id,category,evidence_labels_json,confidence,model_id,model_version,artifact_identity_status,artifact_id,artifact_revision,artifact_digest_kind,artifact_digest,source_job_id,review_state,created_at
FROM photo_category_suggestion WHERE library_id=? AND asset_id=? ORDER BY category,created_at DESC,id DESC`, libraryID, assetID)
	if err != nil {
		return nil, fmt.Errorf("photo library: list category suggestions: %w", err)
	}
	defer rows.Close()
	items := make([]CategorySuggestion, 0)
	for rows.Next() {
		var item CategorySuggestion
		var createdAt, evidenceJSON string
		if err := rows.Scan(&item.ID, &item.LibraryID, &item.AssetID, &item.Category, &evidenceJSON, &item.Confidence, &item.ModelID, &item.ModelVersion, &item.ArtifactIdentityStatus, &item.ArtifactID, &item.ArtifactRevision, &item.ArtifactDigestKind, &item.ArtifactDigest, &item.SourceJobID, &item.ReviewState, &createdAt); err != nil {
			return nil, fmt.Errorf("photo library: scan category suggestion: %w", err)
		}
		if err := json.Unmarshal([]byte(evidenceJSON), &item.EvidenceLabels); err != nil {
			return nil, fmt.Errorf("photo library: decode category evidence: %w", err)
		}
		item.CreatedAt, err = time.Parse(timestampFormat, createdAt)
		if err != nil {
			return nil, fmt.Errorf("photo library: parse category suggestion time: %w", err)
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (r *SQLRepository) ListCategoryReviewAggregates(ctx context.Context, ownerKey, libraryID string, limit int) ([]CategoryReviewAggregate, error) {
	if limit < 1 || limit > 501 {
		return nil, ErrInvalid
	}
	if err := r.requireOwnedLibrary(ctx, ownerKey, libraryID); err != nil {
		return nil, err
	}
	rows, err := r.db.QueryContext(ctx, `SELECT category,model_id,model_version,artifact_identity_status,artifact_id,artifact_revision,artifact_digest_kind,artifact_digest,
SUM(CASE WHEN review_state='suggested' THEN 1 ELSE 0 END),
SUM(CASE WHEN review_state='accepted' THEN 1 ELSE 0 END),
SUM(CASE WHEN review_state='rejected' THEN 1 ELSE 0 END),COUNT(*)
FROM photo_category_suggestion WHERE library_id=?
GROUP BY category,model_id,model_version,artifact_identity_status,artifact_id,artifact_revision,artifact_digest_kind,artifact_digest
ORDER BY category,model_id,model_version,artifact_identity_status,artifact_id,artifact_revision,artifact_digest_kind,artifact_digest LIMIT ?`, libraryID, limit)
	if err != nil {
		return nil, fmt.Errorf("photo library: list category review aggregates: %w", err)
	}
	defer rows.Close()
	items := make([]CategoryReviewAggregate, 0, limit)
	for rows.Next() {
		var item CategoryReviewAggregate
		if err := rows.Scan(&item.Category, &item.ModelID, &item.ModelVersion, &item.ArtifactIdentityStatus, &item.ArtifactID, &item.ArtifactRevision, &item.ArtifactDigestKind, &item.ArtifactDigest,
			&item.SuggestedCount, &item.AcceptedCount, &item.RejectedCount, &item.TotalCount); err != nil {
			return nil, fmt.Errorf("photo library: scan category review aggregate: %w", err)
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (r *SQLRepository) SaveCategorySuggestions(ctx context.Context, ownerKey, libraryID, assetID, modelID, sourceJobID string, provenance CategoryJobProvenance, evidence map[string][]string) ([]CategorySuggestion, error) {
	modelID = strings.TrimSpace(modelID)
	provenance.ModelVersion = strings.TrimSpace(provenance.ModelVersion)
	sourceJobID = strings.TrimSpace(sourceJobID)
	if strings.TrimSpace(ownerKey) == "" || libraryID == "" || assetID == "" || modelID == "" || len(modelID) > 120 || len(provenance.ModelVersion) > 1024 || len(evidence) == 0 || len(evidence) > photocategories.Count() {
		return nil, ErrInvalid
	}
	if provenance.ArtifactIdentityStatus != "verified" && provenance.ArtifactIdentityStatus != "unavailable" {
		return nil, ErrInvalid
	}
	if provenance.ArtifactIdentityStatus == "verified" {
		if provenance.ArtifactID == "" || provenance.ArtifactRevision == "" || provenance.ArtifactDigestKind == "" || provenance.ArtifactDigest == "" ||
			len(provenance.ArtifactID) > 512 || len(provenance.ArtifactRevision) > 512 || len(provenance.ArtifactDigestKind) > 128 || len(provenance.ArtifactDigest) > 256 {
			return nil, ErrInvalid
		}
	} else if provenance.ArtifactID != "" || provenance.ArtifactRevision != "" || provenance.ArtifactDigestKind != "" || provenance.ArtifactDigest != "" {
		return nil, ErrInvalid
	}
	if _, err := uuid.Parse(sourceJobID); err != nil {
		return nil, ErrInvalid
	}
	categories := make([]string, 0, len(evidence))
	for category, labels := range evidence {
		if !photocategories.IsKnown(category) {
			return nil, ErrInvalid
		}
		if len(labels) == 0 || len(labels) > 100 {
			return nil, ErrInvalid
		}
		for _, label := range labels {
			if strings.TrimSpace(label) == "" || len(label) > 200 {
				return nil, ErrInvalid
			}
		}
		categories = append(categories, category)
	}
	sort.Strings(categories)
	transactor, ok := r.db.(sqlTransactor)
	if !ok {
		return nil, errors.New("photo library: database does not support transactions")
	}
	tx, err := transactor.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("photo library: begin category suggestions: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	var owned int
	err = tx.QueryRowContext(ctx, `SELECT 1 FROM photo_asset a JOIN photo_library l ON l.id=a.library_id
WHERE a.library_id=? AND a.id=? AND l.owner_key=?`, libraryID, assetID, ownerKey).Scan(&owned)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("photo library: verify category suggestion owner: %w", err)
	}
	now := time.Now().UTC().Format(timestampFormat)
	for _, category := range categories {
		evidenceJSON, err := json.Marshal(evidence[category])
		if err != nil {
			return nil, fmt.Errorf("photo library: encode category evidence: %w", err)
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO photo_category_suggestion(id,library_id,asset_id,category,evidence_labels_json,confidence,model_id,model_version,artifact_identity_status,artifact_id,artifact_revision,artifact_digest_kind,artifact_digest,source_job_id,review_state,created_at)
VALUES(?,?,?,?,?,0,?,?,?,?,?,?,?,?,'suggested',?)
ON CONFLICT(asset_id,category,model_id,model_version) DO UPDATE SET
evidence_labels_json=excluded.evidence_labels_json,artifact_identity_status=excluded.artifact_identity_status,artifact_id=excluded.artifact_id,artifact_revision=excluded.artifact_revision,artifact_digest_kind=excluded.artifact_digest_kind,artifact_digest=excluded.artifact_digest,source_job_id=excluded.source_job_id,created_at=excluded.created_at
WHERE photo_category_suggestion.review_state='suggested'`,
			uuid.NewString(), libraryID, assetID, category, string(evidenceJSON), modelID, provenance.ModelVersion,
			provenance.ArtifactIdentityStatus, provenance.ArtifactID, provenance.ArtifactRevision, provenance.ArtifactDigestKind, provenance.ArtifactDigest, sourceJobID, now)
		if err != nil {
			return nil, fmt.Errorf("photo library: save category suggestion: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("photo library: commit category suggestions: %w", err)
	}
	return r.ListCategorySuggestions(ctx, ownerKey, libraryID, assetID)
}

func (r *SQLRepository) ReviewCategorySuggestion(ctx context.Context, ownerKey, libraryID, assetID, suggestionID, reviewState string) (CategorySuggestion, error) {
	if strings.TrimSpace(ownerKey) == "" || libraryID == "" || assetID == "" || suggestionID == "" || (reviewState != "accepted" && reviewState != "rejected") {
		return CategorySuggestion{}, ErrInvalid
	}
	transactor, ok := r.db.(sqlTransactor)
	if !ok {
		return CategorySuggestion{}, errors.New("photo library: database does not support transactions")
	}
	tx, err := transactor.BeginTx(ctx, nil)
	if err != nil {
		return CategorySuggestion{}, fmt.Errorf("photo library: begin category review: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	result, err := tx.ExecContext(ctx, `UPDATE photo_category_suggestion SET review_state=?
WHERE id=? AND library_id=? AND asset_id=? AND EXISTS (
  SELECT 1 FROM photo_library l WHERE l.id=? AND l.owner_key=?
)`, reviewState, suggestionID, libraryID, assetID, libraryID, ownerKey)
	if err != nil {
		return CategorySuggestion{}, fmt.Errorf("photo library: review category suggestion: %w", err)
	}
	count, err := result.RowsAffected()
	if err != nil {
		return CategorySuggestion{}, fmt.Errorf("photo library: inspect category review: %w", err)
	}
	if count == 0 {
		return CategorySuggestion{}, ErrNotFound
	}
	if err := recordLibraryAudit(ctx, tx, libraryID, "category_suggestion_reviewed", suggestionID, assetID, 1, reviewState); err != nil {
		return CategorySuggestion{}, err
	}
	if err := tx.Commit(); err != nil {
		return CategorySuggestion{}, fmt.Errorf("photo library: commit category review: %w", err)
	}
	items, err := r.ListCategorySuggestions(ctx, ownerKey, libraryID, assetID)
	if err != nil {
		return CategorySuggestion{}, err
	}
	for _, item := range items {
		if item.ID == suggestionID {
			return item, nil
		}
	}
	return CategorySuggestion{}, ErrNotFound
}

func (r *SQLRepository) GetCategoryOverride(ctx context.Context, ownerKey, libraryID, assetID string) (CategoryOverride, error) {
	if err := r.requireOwnedAsset(ctx, ownerKey, libraryID, assetID); err != nil {
		return CategoryOverride{}, err
	}
	override := CategoryOverride{LibraryID: libraryID, AssetID: assetID, Categories: []string{}}
	var categoriesJSON, updatedAt string
	err := r.db.QueryRowContext(ctx, `SELECT categories_json,updated_at FROM photo_asset_category_override WHERE library_id=? AND asset_id=?`, libraryID, assetID).Scan(&categoriesJSON, &updatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return override, nil
	}
	if err != nil {
		return CategoryOverride{}, fmt.Errorf("photo library: read category override: %w", err)
	}
	if err := json.Unmarshal([]byte(categoriesJSON), &override.Categories); err != nil {
		return CategoryOverride{}, fmt.Errorf("photo library: decode category override: %w", err)
	}
	if override.Categories == nil {
		override.Categories = []string{}
	}
	override.OverrideSet = true
	parsedUpdatedAt, err := time.Parse(timestampFormat, updatedAt)
	if err != nil {
		return CategoryOverride{}, fmt.Errorf("photo library: parse category override time: %w", err)
	}
	override.UpdatedAt = &parsedUpdatedAt
	return override, nil
}

func (r *SQLRepository) SetCategoryOverride(ctx context.Context, ownerKey, libraryID, assetID string, categories []string) (CategoryOverride, error) {
	if strings.TrimSpace(ownerKey) == "" || libraryID == "" || assetID == "" {
		return CategoryOverride{}, ErrInvalid
	}
	categories, categoriesJSON, err := normalizeCategoryOverride(categories)
	if err != nil {
		return CategoryOverride{}, err
	}
	transactor, ok := r.db.(sqlTransactor)
	if !ok {
		return CategoryOverride{}, errors.New("photo library: database does not support transactions")
	}
	tx, err := transactor.BeginTx(ctx, nil)
	if err != nil {
		return CategoryOverride{}, fmt.Errorf("photo library: begin category override: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := requireOwnedAssetTx(ctx, tx, ownerKey, libraryID, assetID); err != nil {
		return CategoryOverride{}, err
	}
	now := time.Now().UTC().Format(timestampFormat)
	if _, err := tx.ExecContext(ctx, `INSERT INTO photo_asset_category_override(library_id,asset_id,categories_json,updated_at) VALUES(?,?,?,?)
ON CONFLICT(library_id,asset_id) DO UPDATE SET categories_json=excluded.categories_json,updated_at=excluded.updated_at`, libraryID, assetID, string(categoriesJSON), now); err != nil {
		return CategoryOverride{}, fmt.Errorf("photo library: save category override: %w", err)
	}
	if err := recordLibraryAudit(ctx, tx, libraryID, "asset_category_override_set", assetID, "", len(categories), "user"); err != nil {
		return CategoryOverride{}, err
	}
	if err := tx.Commit(); err != nil {
		return CategoryOverride{}, fmt.Errorf("photo library: commit category override: %w", err)
	}
	return r.GetCategoryOverride(ctx, ownerKey, libraryID, assetID)
}

func (r *SQLRepository) BatchSetCategoryOverrides(ctx context.Context, ownerKey, libraryID string, assetIDs, categories []string) (int, error) {
	if err := validateBatchAssetIDs(ownerKey, libraryID, assetIDs); err != nil {
		return 0, err
	}
	categories, categoriesJSON, err := normalizeCategoryOverride(categories)
	if err != nil {
		return 0, err
	}
	transactor, ok := r.db.(sqlTransactor)
	if !ok {
		return 0, errors.New("photo library: database does not support transactions")
	}
	tx, err := transactor.BeginTx(ctx, nil)
	if err != nil {
		return 0, fmt.Errorf("photo library: begin batch category override: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := verifyBatchAssetOwnership(ctx, tx, ownerKey, libraryID, assetIDs); err != nil {
		return 0, err
	}
	now := time.Now().UTC().Format(timestampFormat)
	for _, assetID := range assetIDs {
		if _, err := tx.ExecContext(ctx, `INSERT INTO photo_asset_category_override(library_id,asset_id,categories_json,updated_at) VALUES(?,?,?,?)
ON CONFLICT(library_id,asset_id) DO UPDATE SET categories_json=excluded.categories_json,updated_at=excluded.updated_at`, libraryID, assetID, string(categoriesJSON), now); err != nil {
			return 0, fmt.Errorf("photo library: batch save category override: %w", err)
		}
	}
	if err := recordLibraryAudit(ctx, tx, libraryID, "asset_category_overrides_set", "", "", len(assetIDs), "user"); err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("photo library: commit batch category overrides: %w", err)
	}
	return len(assetIDs), nil
}

func (r *SQLRepository) BatchClearCategoryOverrides(ctx context.Context, ownerKey, libraryID string, assetIDs []string) (int, error) {
	if err := validateBatchAssetIDs(ownerKey, libraryID, assetIDs); err != nil {
		return 0, err
	}
	transactor, ok := r.db.(sqlTransactor)
	if !ok {
		return 0, errors.New("photo library: database does not support transactions")
	}
	tx, err := transactor.BeginTx(ctx, nil)
	if err != nil {
		return 0, fmt.Errorf("photo library: begin batch category override clear: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := verifyBatchAssetOwnership(ctx, tx, ownerKey, libraryID, assetIDs); err != nil {
		return 0, err
	}
	placeholders := make([]string, len(assetIDs))
	args := []any{libraryID}
	for i, assetID := range assetIDs {
		placeholders[i] = "?"
		args = append(args, assetID)
	}
	result, err := tx.ExecContext(ctx, `DELETE FROM photo_asset_category_override WHERE library_id=? AND asset_id IN (`+strings.Join(placeholders, ",")+")", args...)
	if err != nil {
		return 0, fmt.Errorf("photo library: batch clear category overrides: %w", err)
	}
	count, err := result.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("photo library: inspect batch category override clear: %w", err)
	}
	if count > 0 {
		if err := recordLibraryAudit(ctx, tx, libraryID, "asset_category_overrides_cleared", "", "", int(count), "model_suggestions_restored"); err != nil {
			return 0, err
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("photo library: commit batch category override clear: %w", err)
	}
	return int(count), nil
}

func normalizeCategoryOverride(categories []string) ([]string, []byte, error) {
	if len(categories) > photocategories.Count() {
		return nil, nil, ErrInvalid
	}
	seen := make(map[string]struct{}, len(categories))
	for _, category := range categories {
		if !photocategories.IsKnown(category) {
			return nil, nil, ErrInvalid
		}
		if _, exists := seen[category]; exists {
			return nil, nil, ErrInvalid
		}
		seen[category] = struct{}{}
	}
	normalized := append([]string{}, categories...)
	sort.Strings(normalized)
	encoded, err := json.Marshal(normalized)
	if err != nil {
		return nil, nil, fmt.Errorf("photo library: encode category override: %w", err)
	}
	return normalized, encoded, nil
}

func (r *SQLRepository) ClearCategoryOverride(ctx context.Context, ownerKey, libraryID, assetID string) error {
	if strings.TrimSpace(ownerKey) == "" || libraryID == "" || assetID == "" {
		return ErrInvalid
	}
	transactor, ok := r.db.(sqlTransactor)
	if !ok {
		return errors.New("photo library: database does not support transactions")
	}
	tx, err := transactor.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("photo library: begin category override clear: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := requireOwnedAssetTx(ctx, tx, ownerKey, libraryID, assetID); err != nil {
		return err
	}
	result, err := tx.ExecContext(ctx, `DELETE FROM photo_asset_category_override WHERE library_id=? AND asset_id=?`, libraryID, assetID)
	if err != nil {
		return fmt.Errorf("photo library: clear category override: %w", err)
	}
	count, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("photo library: inspect category override clear: %w", err)
	}
	if count > 0 {
		if err := recordLibraryAudit(ctx, tx, libraryID, "asset_category_override_cleared", assetID, "", 1, "model_suggestions_restored"); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (r *SQLRepository) ListSubjects(ctx context.Context, ownerKey, libraryID string) ([]Subject, error) {
	if strings.TrimSpace(ownerKey) == "" || libraryID == "" {
		return nil, ErrInvalid
	}
	if err := r.requireOwnedLibrary(ctx, ownerKey, libraryID); err != nil {
		return nil, err
	}
	rows, err := r.db.QueryContext(ctx, `SELECT s.id,s.library_id,s.kind,s.label,s.created_at
FROM photo_subject s JOIN photo_library l ON l.id=s.library_id
WHERE s.library_id=? AND l.owner_key=? ORDER BY s.kind,s.normalized_label,s.id`, libraryID, ownerKey)
	if err != nil {
		return nil, fmt.Errorf("photo library: list subjects: %w", err)
	}
	defer rows.Close()
	items := make([]Subject, 0)
	for rows.Next() {
		item, err := scanSubject(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (r *SQLRepository) CreateSubject(ctx context.Context, ownerKey, libraryID, kind, label string) (Subject, error) {
	ownerKey = strings.TrimSpace(ownerKey)
	label = norm.NFC.String(strings.TrimSpace(label))
	normalized := norm.NFC.String(strings.ToLower(label))
	if ownerKey == "" || libraryID == "" || (kind != "person" && kind != "pet") || label == "" || !utf8.ValidString(label) || len([]rune(label)) > 64 {
		return Subject{}, ErrInvalid
	}
	now := time.Now().UTC().Format(timestampFormat)
	id := uuid.NewString()
	transactor, ok := r.db.(sqlTransactor)
	if !ok {
		return Subject{}, errors.New("photo library: database does not support transactions")
	}
	tx, err := transactor.BeginTx(ctx, nil)
	if err != nil {
		return Subject{}, fmt.Errorf("photo library: begin subject creation: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	result, err := tx.ExecContext(ctx, `INSERT INTO photo_subject(id,library_id,kind,label,normalized_label,created_at)
SELECT ?,l.id,?,?,?,? FROM photo_library l WHERE l.id=? AND l.owner_key=?
ON CONFLICT(library_id,kind,normalized_label) DO NOTHING`, id, kind, label, normalized, now, libraryID, ownerKey)
	if err != nil {
		return Subject{}, fmt.Errorf("photo library: create subject: %w", err)
	}
	inserted, err := result.RowsAffected()
	if err != nil {
		return Subject{}, fmt.Errorf("photo library: inspect subject creation: %w", err)
	}
	item, err := scanSubject(tx.QueryRowContext(ctx, `SELECT s.id,s.library_id,s.kind,s.label,s.created_at
FROM photo_subject s JOIN photo_library l ON l.id=s.library_id
WHERE s.library_id=? AND s.kind=? AND s.normalized_label=? AND l.owner_key=?`, libraryID, kind, normalized, ownerKey))
	if err != nil {
		return Subject{}, err
	}
	if inserted > 0 {
		if err := recordLibraryAudit(ctx, tx, libraryID, "subject_created", item.ID, "", 0, item.Kind); err != nil {
			return Subject{}, err
		}
	}
	if err := tx.Commit(); err != nil {
		return Subject{}, fmt.Errorf("photo library: commit subject creation: %w", err)
	}
	return item, nil
}

// MergeSubjects moves the source group's photo and detected-region assignments
// into a same-kind target group, then removes the source in one transaction.
func (r *SQLRepository) MergeSubjects(ctx context.Context, ownerKey, libraryID, sourceSubjectID, targetSubjectID string) (Subject, error) {
	ownerKey = strings.TrimSpace(ownerKey)
	if ownerKey == "" || libraryID == "" || sourceSubjectID == "" || targetSubjectID == "" || sourceSubjectID == targetSubjectID {
		return Subject{}, ErrInvalid
	}
	transactor, ok := r.db.(sqlTransactor)
	if !ok {
		return Subject{}, errors.New("photo library: database does not support transactions")
	}
	tx, err := transactor.BeginTx(ctx, nil)
	if err != nil {
		return Subject{}, fmt.Errorf("photo library: begin subject merge: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	readOwnedSubject := func(subjectID string) (Subject, error) {
		item, err := scanSubject(tx.QueryRowContext(ctx, `SELECT s.id,s.library_id,s.kind,s.label,s.created_at
FROM photo_subject s JOIN photo_library l ON l.id=s.library_id
WHERE s.id=? AND s.library_id=? AND l.owner_key=?`, subjectID, libraryID, ownerKey))
		if errors.Is(err, ErrNotFound) {
			return Subject{}, ErrNotFound
		}
		if err != nil {
			return Subject{}, fmt.Errorf("photo library: read subject for merge: %w", err)
		}
		return item, nil
	}
	source, err := readOwnedSubject(sourceSubjectID)
	if err != nil {
		return Subject{}, err
	}
	target, err := readOwnedSubject(targetSubjectID)
	if err != nil {
		return Subject{}, err
	}
	if source.Kind != target.Kind {
		return Subject{}, ErrInvalid
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO photo_asset_subject(library_id,asset_id,subject_id,assignment_source,created_at)
SELECT library_id,asset_id,?,assignment_source,created_at FROM photo_asset_subject
WHERE library_id=? AND subject_id=? ON CONFLICT(asset_id,subject_id) DO NOTHING`, targetSubjectID, libraryID, sourceSubjectID); err != nil {
		return Subject{}, fmt.Errorf("photo library: move subject photo assignments: %w", err)
	}
	if source.Kind == "person" {
		if _, err := tx.ExecContext(ctx, `UPDATE photo_face_subject SET subject_id=? WHERE library_id=? AND subject_id=?`, targetSubjectID, libraryID, sourceSubjectID); err != nil {
			return Subject{}, fmt.Errorf("photo library: move face assignments: %w", err)
		}
	} else {
		if _, err := tx.ExecContext(ctx, `UPDATE photo_pet_detection_subject SET subject_id=? WHERE library_id=? AND subject_id=?`, targetSubjectID, libraryID, sourceSubjectID); err != nil {
			return Subject{}, fmt.Errorf("photo library: move pet-region assignments: %w", err)
		}
	}
	result, err := tx.ExecContext(ctx, `DELETE FROM photo_subject WHERE id=? AND library_id=?`, sourceSubjectID, libraryID)
	if err != nil {
		return Subject{}, fmt.Errorf("photo library: remove merged subject: %w", err)
	}
	removed, err := result.RowsAffected()
	if err != nil {
		return Subject{}, fmt.Errorf("photo library: inspect merged subject removal: %w", err)
	}
	if removed != 1 {
		return Subject{}, ErrNotFound
	}
	if err := recordLibraryAudit(ctx, tx, libraryID, "subject_merged", sourceSubjectID, targetSubjectID, 0, source.Kind); err != nil {
		return Subject{}, err
	}
	if err := tx.Commit(); err != nil {
		return Subject{}, fmt.Errorf("photo library: commit subject merge: %w", err)
	}
	return target, nil
}

// SplitSubject creates a same-kind group and moves only the selected photos'
// manual photo and matching detected-region assignments from the source group.
func (r *SQLRepository) SplitSubject(ctx context.Context, ownerKey, libraryID, sourceSubjectID, label string, assetIDs []string) (SubjectSplitResult, error) {
	ownerKey = strings.TrimSpace(ownerKey)
	label = norm.NFC.String(strings.TrimSpace(label))
	normalized := norm.NFC.String(strings.ToLower(label))
	if ownerKey == "" || libraryID == "" || sourceSubjectID == "" || label == "" || !utf8.ValidString(label) || len([]rune(label)) > 64 || len(assetIDs) == 0 || len(assetIDs) > maxBatchAssetCount {
		return SubjectSplitResult{}, ErrInvalid
	}
	seen := make(map[string]struct{}, len(assetIDs))
	for _, assetID := range assetIDs {
		if strings.TrimSpace(assetID) == "" {
			return SubjectSplitResult{}, ErrInvalid
		}
		if _, exists := seen[assetID]; exists {
			return SubjectSplitResult{}, ErrInvalid
		}
		seen[assetID] = struct{}{}
	}
	transactor, ok := r.db.(sqlTransactor)
	if !ok {
		return SubjectSplitResult{}, errors.New("photo library: database does not support transactions")
	}
	tx, err := transactor.BeginTx(ctx, nil)
	if err != nil {
		return SubjectSplitResult{}, fmt.Errorf("photo library: begin subject split: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	source, err := scanSubject(tx.QueryRowContext(ctx, `SELECT s.id,s.library_id,s.kind,s.label,s.created_at
FROM photo_subject s JOIN photo_library l ON l.id=s.library_id
WHERE s.id=? AND s.library_id=? AND l.owner_key=?`, sourceSubjectID, libraryID, ownerKey))
	if err != nil {
		return SubjectSplitResult{}, err
	}
	placeholders := make([]string, len(assetIDs))
	assetArgs := make([]any, 0, len(assetIDs)+2)
	for i, assetID := range assetIDs {
		placeholders[i] = "?"
		assetArgs = append(assetArgs, assetID)
	}
	var owned int
	assetArgs = append([]any{libraryID, ownerKey}, assetArgs...)
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM photo_asset a JOIN photo_library l ON l.id=a.library_id
WHERE a.library_id=? AND l.owner_key=? AND a.id IN (`+strings.Join(placeholders, ",")+")", assetArgs...).Scan(&owned); err != nil {
		return SubjectSplitResult{}, fmt.Errorf("photo library: validate subject split assets: %w", err)
	}
	if owned != len(assetIDs) {
		return SubjectSplitResult{}, ErrNotFound
	}
	var duplicate int
	if err := tx.QueryRowContext(ctx, `SELECT 1 FROM photo_subject WHERE library_id=? AND kind=? AND normalized_label=?`, libraryID, source.Kind, normalized).Scan(&duplicate); err == nil {
		return SubjectSplitResult{}, ErrAlreadyExists
	} else if !errors.Is(err, sql.ErrNoRows) {
		return SubjectSplitResult{}, fmt.Errorf("photo library: check split subject label: %w", err)
	}
	now := time.Now().UTC().Format(timestampFormat)
	newSubjectID := uuid.NewString()
	if _, err := tx.ExecContext(ctx, `INSERT INTO photo_subject(id,library_id,kind,label,normalized_label,created_at)
VALUES(?,?,?,?,?,?)`, newSubjectID, libraryID, source.Kind, label, normalized, now); err != nil {
		return SubjectSplitResult{}, fmt.Errorf("photo library: create split subject: %w", err)
	}
	item, err := scanSubject(tx.QueryRowContext(ctx, `SELECT id,library_id,kind,label,created_at FROM photo_subject WHERE id=?`, newSubjectID))
	if err != nil {
		return SubjectSplitResult{}, err
	}
	assignmentArgs := make([]any, 0, len(assetIDs)+3)
	assignmentArgs = append(assignmentArgs, newSubjectID, libraryID, sourceSubjectID)
	for _, assetID := range assetIDs {
		assignmentArgs = append(assignmentArgs, assetID)
	}
	photoResult, err := tx.ExecContext(ctx, `UPDATE photo_asset_subject SET subject_id=?
WHERE library_id=? AND subject_id=? AND asset_id IN (`+strings.Join(placeholders, ",")+")", assignmentArgs...)
	if err != nil {
		return SubjectSplitResult{}, fmt.Errorf("photo library: move selected photo assignments: %w", err)
	}
	photoCount, err := photoResult.RowsAffected()
	if err != nil {
		return SubjectSplitResult{}, fmt.Errorf("photo library: count moved photo assignments: %w", err)
	}
	regionTable, detectionTable, detectionID := "photo_face_subject", "photo_face_detection", "face_id"
	if source.Kind == "pet" {
		regionTable, detectionTable, detectionID = "photo_pet_detection_subject", "photo_pet_detection", "detection_id"
	}
	regionArgs := []any{newSubjectID, libraryID, sourceSubjectID, libraryID}
	for _, assetID := range assetIDs {
		regionArgs = append(regionArgs, assetID)
	}
	regionResult, err := tx.ExecContext(ctx, `UPDATE `+regionTable+` SET subject_id=?
WHERE library_id=? AND subject_id=? AND `+detectionID+` IN (
SELECT d.id FROM `+detectionTable+` d WHERE d.library_id=? AND d.asset_id IN (`+strings.Join(placeholders, ",")+`))`, regionArgs...)
	if err != nil {
		return SubjectSplitResult{}, fmt.Errorf("photo library: move selected detected-region assignments: %w", err)
	}
	regionCount, err := regionResult.RowsAffected()
	if err != nil {
		return SubjectSplitResult{}, fmt.Errorf("photo library: count moved detected-region assignments: %w", err)
	}
	if photoCount+regionCount == 0 {
		return SubjectSplitResult{}, ErrNotFound
	}
	// The subject gallery is indexed by photo assignments. Preserve visibility
	// for selected photos that were linked only through a face or pet region.
	galleryArgs := []any{libraryID, newSubjectID, now, libraryID, newSubjectID}
	for _, assetID := range assetIDs {
		galleryArgs = append(galleryArgs, assetID)
	}
	galleryResult, err := tx.ExecContext(ctx, `INSERT INTO photo_asset_subject(library_id,asset_id,subject_id,assignment_source,created_at)
SELECT ?,d.asset_id,?,'user',? FROM `+detectionTable+` d
JOIN `+regionTable+` rs ON rs.library_id=d.library_id AND rs.asset_id=d.asset_id AND rs.`+detectionID+`=d.id
WHERE d.library_id=? AND rs.subject_id=? AND d.asset_id IN (`+strings.Join(placeholders, ",")+`)
ON CONFLICT(asset_id,subject_id) DO NOTHING`, galleryArgs...)
	if err != nil {
		return SubjectSplitResult{}, fmt.Errorf("photo library: index split detected-region photos: %w", err)
	}
	addedGalleryCount, err := galleryResult.RowsAffected()
	if err != nil {
		return SubjectSplitResult{}, fmt.Errorf("photo library: count indexed split photos: %w", err)
	}
	if err := recordLibraryAudit(ctx, tx, libraryID, "subject_split", sourceSubjectID, newSubjectID, int(photoCount+addedGalleryCount), source.Kind); err != nil {
		return SubjectSplitResult{}, err
	}
	if err := tx.Commit(); err != nil {
		return SubjectSplitResult{}, fmt.Errorf("photo library: commit subject split: %w", err)
	}
	return SubjectSplitResult{Subject: item, MovedPhotoCount: int(photoCount + addedGalleryCount), MovedRegionCount: int(regionCount)}, nil
}

func (r *SQLRepository) DeleteSubject(ctx context.Context, ownerKey, libraryID, subjectID string) error {
	if strings.TrimSpace(ownerKey) == "" || libraryID == "" || subjectID == "" {
		return ErrInvalid
	}
	transactor, ok := r.db.(sqlTransactor)
	if !ok {
		return errors.New("photo library: database does not support transactions")
	}
	tx, err := transactor.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("photo library: begin subject deletion: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `DELETE FROM photo_saved_search WHERE library_id=? AND subject_id=? AND EXISTS (
SELECT 1 FROM photo_library WHERE id=? AND owner_key=?)`, libraryID, subjectID, libraryID, ownerKey); err != nil {
		return fmt.Errorf("photo library: delete saved searches for subject: %w", err)
	}
	_, err = tx.ExecContext(ctx, `DELETE FROM photo_asset_subject WHERE library_id=? AND subject_id=? AND EXISTS (
SELECT 1 FROM photo_subject s JOIN photo_library l ON l.id=s.library_id
WHERE s.id=? AND s.library_id=? AND l.owner_key=?)`, libraryID, subjectID, subjectID, libraryID, ownerKey)
	if err != nil {
		return fmt.Errorf("photo library: delete subject assignments: %w", err)
	}
	result, err := tx.ExecContext(ctx, `DELETE FROM photo_subject WHERE id=? AND library_id=? AND EXISTS (
SELECT 1 FROM photo_library WHERE id=? AND owner_key=?)`, subjectID, libraryID, libraryID, ownerKey)
	if err != nil {
		return fmt.Errorf("photo library: delete subject: %w", err)
	}
	count, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("photo library: inspect subject deletion: %w", err)
	}
	if count == 0 {
		return ErrNotFound
	}
	if err := recordLibraryAudit(ctx, tx, libraryID, "subject_deleted", subjectID, "", 0, ""); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("photo library: commit subject deletion: %w", err)
	}
	return nil
}

func (r *SQLRepository) ListAssetSubjects(ctx context.Context, ownerKey, libraryID, assetID string) ([]Subject, error) {
	if err := r.requireOwnedAsset(ctx, ownerKey, libraryID, assetID); err != nil {
		return nil, err
	}
	rows, err := r.db.QueryContext(ctx, `SELECT s.id,s.library_id,s.kind,s.label,s.created_at
FROM photo_asset_subject a JOIN photo_subject s ON s.id=a.subject_id AND s.library_id=a.library_id
WHERE a.library_id=? AND a.asset_id=? ORDER BY s.kind,s.normalized_label,s.id`, libraryID, assetID)
	if err != nil {
		return nil, fmt.Errorf("photo library: list asset subjects: %w", err)
	}
	defer rows.Close()
	items := make([]Subject, 0)
	for rows.Next() {
		item, err := scanSubject(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (r *SQLRepository) AssignSubject(ctx context.Context, ownerKey, libraryID, subjectID, assetID string) error {
	if strings.TrimSpace(ownerKey) == "" || libraryID == "" || subjectID == "" || assetID == "" {
		return ErrInvalid
	}
	transactor, ok := r.db.(sqlTransactor)
	if !ok {
		return errors.New("photo library: database does not support transactions")
	}
	tx, err := transactor.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("photo library: begin subject assignment: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	result, err := tx.ExecContext(ctx, `INSERT INTO photo_asset_subject(library_id,asset_id,subject_id,assignment_source,created_at)
SELECT a.library_id,a.id,s.id,'user',? FROM photo_asset a
JOIN photo_library l ON l.id=a.library_id JOIN photo_subject s ON s.library_id=a.library_id
WHERE a.id=? AND a.library_id=? AND s.id=? AND l.owner_key=?
ON CONFLICT(asset_id,subject_id) DO NOTHING`, time.Now().UTC().Format(timestampFormat), assetID, libraryID, subjectID, ownerKey)
	if err != nil {
		return fmt.Errorf("photo library: assign subject: %w", err)
	}
	count, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("photo library: inspect subject assignment: %w", err)
	}
	if count == 0 {
		var found int
		if err := tx.QueryRowContext(ctx, `SELECT 1 FROM photo_asset_subject x JOIN photo_library l ON l.id=x.library_id
WHERE x.library_id=? AND x.asset_id=? AND x.subject_id=? AND l.owner_key=?`, libraryID, assetID, subjectID, ownerKey).Scan(&found); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return ErrNotFound
			}
			return fmt.Errorf("photo library: verify subject assignment: %w", err)
		}
		return tx.Commit()
	}
	if err := recordLibraryAudit(ctx, tx, libraryID, "subject_asset_assigned", assetID, subjectID, 0, ""); err != nil {
		return err
	}
	return tx.Commit()
}

func (r *SQLRepository) RemoveSubjectAssignment(ctx context.Context, ownerKey, libraryID, subjectID, assetID string) error {
	if strings.TrimSpace(ownerKey) == "" || libraryID == "" || subjectID == "" || assetID == "" {
		return ErrInvalid
	}
	transactor, ok := r.db.(sqlTransactor)
	if !ok {
		return errors.New("photo library: database does not support transactions")
	}
	tx, err := transactor.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("photo library: begin subject assignment removal: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	result, err := tx.ExecContext(ctx, `DELETE FROM photo_asset_subject WHERE library_id=? AND subject_id=? AND asset_id=?
AND EXISTS (SELECT 1 FROM photo_library WHERE id=? AND owner_key=?)`, libraryID, subjectID, assetID, libraryID, ownerKey)
	if err != nil {
		return fmt.Errorf("photo library: remove subject assignment: %w", err)
	}
	count, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("photo library: inspect subject assignment removal: %w", err)
	}
	if count == 0 {
		return ErrNotFound
	}
	if err := recordLibraryAudit(ctx, tx, libraryID, "subject_asset_removed", assetID, subjectID, 0, ""); err != nil {
		return err
	}
	return tx.Commit()
}

func (r *SQLRepository) requireOwnedAsset(ctx context.Context, ownerKey, libraryID, assetID string) error {
	if strings.TrimSpace(ownerKey) == "" || libraryID == "" || assetID == "" {
		return ErrInvalid
	}
	var found int
	err := r.db.QueryRowContext(ctx, `SELECT 1 FROM photo_asset a JOIN photo_library l ON l.id=a.library_id
WHERE a.library_id=? AND a.id=? AND l.owner_key=?`, libraryID, assetID, ownerKey).Scan(&found)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("photo library: verify tag owner: %w", err)
	}
	return nil
}

func requireOwnedAssetTx(ctx context.Context, tx *sql.Tx, ownerKey, libraryID, assetID string) error {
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
		return fmt.Errorf("photo library: verify asset owner in transaction: %w", err)
	}
	return nil
}

func (r *SQLRepository) requireOwnedLibrary(ctx context.Context, ownerKey, libraryID string) error {
	if strings.TrimSpace(ownerKey) == "" || strings.TrimSpace(libraryID) == "" {
		return ErrInvalid
	}
	var found int
	if err := r.db.QueryRowContext(ctx, `SELECT 1 FROM photo_library WHERE id=? AND owner_key=?`, libraryID, ownerKey).Scan(&found); err != nil {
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

func (r *SQLRepository) GetFacePolicy(ctx context.Context, ownerKey, libraryID string) (FacePolicy, error) {
	if err := r.requireOwnedLibrary(ctx, ownerKey, libraryID); err != nil {
		return FacePolicy{}, err
	}
	var policy FacePolicy
	var enabled int
	var updatedAt string
	err := r.db.QueryRowContext(ctx, `SELECT enabled,revision,updated_at FROM photo_library_face_policy WHERE library_id=?`, libraryID).
		Scan(&enabled, &policy.Revision, &updatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return FacePolicy{}, nil
	}
	if err != nil {
		return FacePolicy{}, fmt.Errorf("photo library: read face policy: %w", err)
	}
	policy.Enabled = enabled == 1
	parsedUpdatedAt, err := time.Parse(timestampFormat, updatedAt)
	if err != nil {
		return FacePolicy{}, fmt.Errorf("photo library: parse face policy time: %w", err)
	}
	policy.UpdatedAt = &parsedUpdatedAt
	return policy, nil
}

func (r *SQLRepository) SetFaceDetectionEnabled(ctx context.Context, ownerKey, libraryID string, enabled bool) (FacePolicy, error) {
	if strings.TrimSpace(ownerKey) == "" || libraryID == "" {
		return FacePolicy{}, ErrInvalid
	}
	transactor, ok := r.db.(sqlTransactor)
	if !ok {
		return FacePolicy{}, errors.New("photo library: database does not support transactions")
	}
	tx, err := transactor.BeginTx(ctx, nil)
	if err != nil {
		return FacePolicy{}, fmt.Errorf("photo library: begin face policy update: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	var owned int
	if err := tx.QueryRowContext(ctx, `SELECT 1 FROM photo_library WHERE id=? AND owner_key=?`, libraryID, ownerKey).Scan(&owned); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return FacePolicy{}, ErrNotFound
		}
		return FacePolicy{}, fmt.Errorf("photo library: verify face policy owner: %w", err)
	}
	now := time.Now().UTC()
	updatedAt := now.Format(timestampFormat)
	value := 0
	if enabled {
		value = 1
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO photo_library_face_policy(library_id,enabled,revision,updated_at)
VALUES(?,?,1,?)
ON CONFLICT(library_id) DO UPDATE SET enabled=excluded.enabled,revision=photo_library_face_policy.revision+1,updated_at=excluded.updated_at`,
		libraryID, value, updatedAt)
	if err != nil {
		return FacePolicy{}, fmt.Errorf("photo library: save face policy: %w", err)
	}
	var revision int
	if err := tx.QueryRowContext(ctx, `SELECT revision FROM photo_library_face_policy WHERE library_id=?`, libraryID).Scan(&revision); err != nil {
		return FacePolicy{}, fmt.Errorf("photo library: read face policy revision: %w", err)
	}
	outcome := "disabled"
	if enabled {
		outcome = "enabled"
	}
	if err := recordLibraryAudit(ctx, tx, libraryID, "face_policy_changed", "", "", revision, outcome); err != nil {
		return FacePolicy{}, err
	}
	if !enabled {
		if _, err := tx.ExecContext(ctx, `DELETE FROM photo_face_subject WHERE library_id=?`, libraryID); err != nil {
			return FacePolicy{}, fmt.Errorf("photo library: clear face assignments: %w", err)
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM photo_face_detection WHERE library_id=?`, libraryID); err != nil {
			return FacePolicy{}, fmt.Errorf("photo library: clear face detections: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return FacePolicy{}, fmt.Errorf("photo library: commit face policy: %w", err)
	}
	return r.GetFacePolicy(ctx, ownerKey, libraryID)
}

func (r *SQLRepository) ReplaceFaceDetections(ctx context.Context, ownerKey, libraryID, assetID string, expectedRevision int64, detectorID, detectorRev string, faces []FaceGeometry) ([]FaceDetection, error) {
	if strings.TrimSpace(ownerKey) == "" || libraryID == "" || assetID == "" || expectedRevision <= 0 || detectorID == "" || detectorRev == "" || len(faces) > 100 {
		return nil, ErrInvalid
	}
	for _, face := range faces {
		if face.X < 0 || face.Y < 0 || face.Width <= 0 || face.Height <= 0 || face.X+face.Width > 1.000001 || face.Y+face.Height > 1.000001 || face.Confidence < 0 || face.Confidence > 1 {
			return nil, ErrInvalid
		}
	}
	transactor, ok := r.db.(sqlTransactor)
	if !ok {
		return nil, errors.New("photo library: database does not support transactions")
	}
	tx, err := transactor.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("photo library: begin face detection update: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	var enabled int
	var revision int64
	err = tx.QueryRowContext(ctx, `SELECT p.enabled,p.revision FROM photo_library_face_policy p
JOIN photo_library l ON l.id=p.library_id WHERE p.library_id=? AND l.owner_key=?`, libraryID, ownerKey).Scan(&enabled, &revision)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrPolicyDisabled
	}
	if err != nil {
		return nil, fmt.Errorf("photo library: verify face policy: %w", err)
	}
	if enabled != 1 || revision != expectedRevision {
		return nil, ErrPolicyDisabled
	}
	var owned int
	if err := tx.QueryRowContext(ctx, `SELECT 1 FROM photo_asset a JOIN photo_library l ON l.id=a.library_id WHERE a.id=? AND a.library_id=? AND l.owner_key=?`, assetID, libraryID, ownerKey).Scan(&owned); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("photo library: verify face asset: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM photo_face_detection WHERE library_id=? AND asset_id=?`, libraryID, assetID); err != nil {
		return nil, fmt.Errorf("photo library: replace face detections: %w", err)
	}
	now := time.Now().UTC()
	createdAt := now.Format(timestampFormat)
	detections := make([]FaceDetection, 0, len(faces))
	for index, face := range faces {
		id := uuid.NewString()
		if _, err := tx.ExecContext(ctx, `INSERT INTO photo_face_detection(id,library_id,asset_id,face_index,x,y,width,height,confidence,detector_id,detector_revision,created_at)
VALUES(?,?,?,?,?,?,?,?,?,?,?,?)`, id, libraryID, assetID, index, face.X, face.Y, face.Width, face.Height, face.Confidence, detectorID, detectorRev, createdAt); err != nil {
			return nil, fmt.Errorf("photo library: insert face detection: %w", err)
		}
		detections = append(detections, FaceDetection{ID: id, LibraryID: libraryID, AssetID: assetID, Index: index, X: face.X, Y: face.Y, Width: face.Width, Height: face.Height, Confidence: face.Confidence, DetectorID: detectorID, DetectorRev: detectorRev, CreatedAt: now})
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("photo library: commit face detections: %w", err)
	}
	return detections, nil
}

func (r *SQLRepository) ListFaceDetections(ctx context.Context, ownerKey, libraryID, assetID string) ([]FaceDetection, error) {
	if err := r.requireOwnedAsset(ctx, ownerKey, libraryID, assetID); err != nil {
		return nil, err
	}
	policy, err := r.GetFacePolicy(ctx, ownerKey, libraryID)
	if err != nil || !policy.Enabled {
		return []FaceDetection{}, err
	}
	rows, err := r.db.QueryContext(ctx, `SELECT f.id,f.library_id,f.asset_id,f.face_index,f.x,f.y,f.width,f.height,f.confidence,f.detector_id,f.detector_revision,
COALESCE(a.subject_id,''),COALESCE(s.label,''),f.created_at
FROM photo_face_detection f LEFT JOIN photo_face_subject a ON a.face_id=f.id AND a.library_id=f.library_id
LEFT JOIN photo_subject s ON s.id=a.subject_id AND s.library_id=a.library_id
WHERE f.library_id=? AND f.asset_id=? ORDER BY f.face_index`, libraryID, assetID)
	if err != nil {
		return nil, fmt.Errorf("photo library: list face detections: %w", err)
	}
	defer rows.Close()
	items := make([]FaceDetection, 0)
	for rows.Next() {
		var item FaceDetection
		var createdAt string
		if err := rows.Scan(&item.ID, &item.LibraryID, &item.AssetID, &item.Index, &item.X, &item.Y, &item.Width, &item.Height, &item.Confidence, &item.DetectorID, &item.DetectorRev, &item.SubjectID, &item.SubjectLabel, &createdAt); err != nil {
			return nil, fmt.Errorf("photo library: scan face detection: %w", err)
		}
		item.CreatedAt, err = time.Parse(timestampFormat, createdAt)
		if err != nil {
			return nil, fmt.Errorf("photo library: parse face detection time: %w", err)
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (r *SQLRepository) AssignFaceSubject(ctx context.Context, ownerKey, libraryID, assetID, faceID, subjectID string) error {
	if strings.TrimSpace(ownerKey) == "" || libraryID == "" || assetID == "" || faceID == "" || subjectID == "" {
		return ErrInvalid
	}
	transactor, ok := r.db.(sqlTransactor)
	if !ok {
		return errors.New("photo library: database does not support transactions")
	}
	tx, err := transactor.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("photo library: begin face assignment: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	result, err := tx.ExecContext(ctx, `INSERT INTO photo_face_subject(library_id,asset_id,face_id,subject_id,created_at)
SELECT f.library_id,f.asset_id,f.id,s.id,?
FROM photo_face_detection f JOIN photo_subject s ON s.library_id=f.library_id AND s.id=? AND s.kind='person'
JOIN photo_library l ON l.id=f.library_id
JOIN photo_library_face_policy p ON p.library_id=f.library_id AND p.enabled=1
WHERE f.id=? AND f.library_id=? AND f.asset_id=? AND l.owner_key=?
ON CONFLICT(face_id) DO UPDATE SET subject_id=excluded.subject_id,created_at=excluded.created_at`,
		time.Now().UTC().Format(timestampFormat), subjectID, faceID, libraryID, assetID, ownerKey)
	if err != nil {
		return fmt.Errorf("photo library: assign face to person: %w", err)
	}
	count, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("photo library: inspect face assignment: %w", err)
	}
	if count == 0 {
		return ErrNotFound
	}
	if err := recordLibraryAudit(ctx, tx, libraryID, "face_subject_assigned", faceID, subjectID, 0, ""); err != nil {
		return err
	}
	return tx.Commit()
}

func (r *SQLRepository) RemoveFaceSubject(ctx context.Context, ownerKey, libraryID, assetID, faceID string) error {
	if strings.TrimSpace(ownerKey) == "" || libraryID == "" || assetID == "" || faceID == "" {
		return ErrInvalid
	}
	transactor, ok := r.db.(sqlTransactor)
	if !ok {
		return errors.New("photo library: database does not support transactions")
	}
	tx, err := transactor.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("photo library: begin face assignment removal: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	var subjectID string
	if err := tx.QueryRowContext(ctx, `SELECT subject_id FROM photo_face_subject WHERE face_id=? AND library_id=? AND asset_id=? AND EXISTS (
SELECT 1 FROM photo_library l WHERE l.id=photo_face_subject.library_id AND l.owner_key=?)`, faceID, libraryID, assetID, ownerKey).Scan(&subjectID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		return fmt.Errorf("photo library: read face assignment for removal: %w", err)
	}
	result, err := tx.ExecContext(ctx, `DELETE FROM photo_face_subject WHERE face_id=? AND library_id=? AND asset_id=? AND EXISTS (
SELECT 1 FROM photo_library l WHERE l.id=photo_face_subject.library_id AND l.owner_key=?)`, faceID, libraryID, assetID, ownerKey)
	if err != nil {
		return fmt.Errorf("photo library: remove face assignment: %w", err)
	}
	count, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("photo library: inspect face assignment: %w", err)
	}
	if count == 0 {
		return ErrNotFound
	}
	if err := recordLibraryAudit(ctx, tx, libraryID, "face_subject_removed", faceID, subjectID, 0, ""); err != nil {
		return err
	}
	return tx.Commit()
}

func (r *SQLRepository) GetPetDetectionPolicy(ctx context.Context, ownerKey, libraryID string) (PetDetectionPolicy, error) {
	if err := r.requireOwnedLibrary(ctx, ownerKey, libraryID); err != nil {
		return PetDetectionPolicy{}, err
	}
	var policy PetDetectionPolicy
	var enabled int
	var updatedAt string
	err := r.db.QueryRowContext(ctx, `SELECT p.enabled,p.revision,p.updated_at,
(SELECT COUNT(*) FROM photo_pet_detection_job j WHERE j.library_id=p.library_id)
FROM photo_library_pet_policy p WHERE p.library_id=?`, libraryID).Scan(&enabled, &policy.Revision, &updatedAt, &policy.PendingJobCount)
	if errors.Is(err, sql.ErrNoRows) {
		return PetDetectionPolicy{}, nil
	}
	if err != nil {
		return PetDetectionPolicy{}, fmt.Errorf("photo library: read pet detection policy: %w", err)
	}
	policy.Enabled = enabled == 1
	parsed, err := time.Parse(timestampFormat, updatedAt)
	if err != nil {
		return PetDetectionPolicy{}, fmt.Errorf("photo library: parse pet policy time: %w", err)
	}
	policy.UpdatedAt = &parsed
	return policy, nil
}

func (r *SQLRepository) SetPetDetectionEnabled(ctx context.Context, ownerKey, libraryID string, enabled bool) (PetDetectionPolicy, []string, error) {
	if strings.TrimSpace(ownerKey) == "" || libraryID == "" {
		return PetDetectionPolicy{}, nil, ErrInvalid
	}
	transactor, ok := r.db.(sqlTransactor)
	if !ok {
		return PetDetectionPolicy{}, nil, errors.New("photo library: database does not support transactions")
	}
	tx, err := transactor.BeginTx(ctx, nil)
	if err != nil {
		return PetDetectionPolicy{}, nil, fmt.Errorf("photo library: begin pet policy update: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	var owned int
	if err := tx.QueryRowContext(ctx, `SELECT 1 FROM photo_library WHERE id=? AND owner_key=?`, libraryID, ownerKey).Scan(&owned); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return PetDetectionPolicy{}, nil, ErrNotFound
		}
		return PetDetectionPolicy{}, nil, fmt.Errorf("photo library: verify pet policy owner: %w", err)
	}
	jobIDs := make([]string, 0)
	if !enabled {
		if _, err := tx.ExecContext(ctx, `UPDATE photo_pet_detection_reservation SET state='revoked' WHERE library_id=?`, libraryID); err != nil {
			return PetDetectionPolicy{}, nil, fmt.Errorf("photo library: revoke pet job reservations: %w", err)
		}
		rows, err := tx.QueryContext(ctx, `SELECT job_id FROM photo_pet_detection_job WHERE library_id=? ORDER BY created_at,job_id`, libraryID)
		if err != nil {
			return PetDetectionPolicy{}, nil, fmt.Errorf("photo library: list pet jobs for revocation: %w", err)
		}
		for rows.Next() {
			var jobID string
			if err := rows.Scan(&jobID); err != nil {
				_ = rows.Close()
				return PetDetectionPolicy{}, nil, fmt.Errorf("photo library: scan pet job for revocation: %w", err)
			}
			jobIDs = append(jobIDs, jobID)
		}
		if err := rows.Err(); err != nil {
			_ = rows.Close()
			return PetDetectionPolicy{}, nil, fmt.Errorf("photo library: read pet jobs for revocation: %w", err)
		}
		if err := rows.Close(); err != nil {
			return PetDetectionPolicy{}, nil, fmt.Errorf("photo library: close pet job revocation query: %w", err)
		}
	}
	value := 0
	if enabled {
		value = 1
	}
	updatedAt := time.Now().UTC().Format(timestampFormat)
	if _, err := tx.ExecContext(ctx, `INSERT INTO photo_library_pet_policy(library_id,enabled,revision,updated_at)
VALUES(?,?,1,?) ON CONFLICT(library_id) DO UPDATE SET enabled=excluded.enabled,revision=photo_library_pet_policy.revision+1,updated_at=excluded.updated_at`, libraryID, value, updatedAt); err != nil {
		return PetDetectionPolicy{}, nil, fmt.Errorf("photo library: save pet policy: %w", err)
	}
	if !enabled {
		if _, err := tx.ExecContext(ctx, `DELETE FROM photo_pet_detection_subject WHERE library_id=?`, libraryID); err != nil {
			return PetDetectionPolicy{}, nil, fmt.Errorf("photo library: clear pet subject assignments: %w", err)
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM photo_pet_detection WHERE library_id=?`, libraryID); err != nil {
			return PetDetectionPolicy{}, nil, fmt.Errorf("photo library: clear pet detections: %w", err)
		}
	}
	policy := PetDetectionPolicy{Enabled: enabled}
	var currentRevision int64
	var policyUpdatedAt string
	if err := tx.QueryRowContext(ctx, `SELECT enabled,revision,updated_at FROM photo_library_pet_policy WHERE library_id=?`, libraryID).Scan(&value, &currentRevision, &policyUpdatedAt); err != nil {
		return PetDetectionPolicy{}, nil, fmt.Errorf("photo library: read updated pet policy: %w", err)
	}
	policy.Enabled = value == 1
	policy.Revision = currentRevision
	updatedTime, err := time.Parse(timestampFormat, policyUpdatedAt)
	if err != nil {
		return PetDetectionPolicy{}, nil, fmt.Errorf("photo library: parse updated pet policy time: %w", err)
	}
	policy.UpdatedAt = &updatedTime
	outcome := "disabled"
	if policy.Enabled {
		outcome = "enabled"
	}
	if err := recordLibraryAudit(ctx, tx, libraryID, "pet_policy_changed", "", "", int(policy.Revision), outcome); err != nil {
		return PetDetectionPolicy{}, nil, err
	}
	if err := tx.Commit(); err != nil {
		return PetDetectionPolicy{}, nil, fmt.Errorf("photo library: commit pet policy: %w", err)
	}
	return policy, jobIDs, nil
}

func (r *SQLRepository) ReservePetDetectionJob(ctx context.Context, ownerKey, libraryID, assetID string, revision int64, operationID string) error {
	if strings.TrimSpace(ownerKey) == "" || libraryID == "" || assetID == "" || revision <= 0 || strings.TrimSpace(operationID) == "" {
		return ErrInvalid
	}
	transactor, ok := r.db.(sqlTransactor)
	if !ok {
		return errors.New("photo library: database does not support transactions")
	}
	tx, err := transactor.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("photo library: begin pet job reservation: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	var owned int
	if err := tx.QueryRowContext(ctx, `SELECT 1 FROM photo_asset a JOIN photo_library l ON l.id=a.library_id
WHERE a.id=? AND a.library_id=? AND l.owner_key=?`, assetID, libraryID, ownerKey).Scan(&owned); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		return fmt.Errorf("photo library: verify pet reservation asset: %w", err)
	}
	var enabled int
	var currentRevision int64
	if err := tx.QueryRowContext(ctx, `SELECT p.enabled,p.revision FROM photo_library_pet_policy p JOIN photo_library l ON l.id=p.library_id
WHERE p.library_id=? AND l.owner_key=?`, libraryID, ownerKey).Scan(&enabled, &currentRevision); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ErrPetPolicyDisabled
		}
		return fmt.Errorf("photo library: verify pet reservation policy: %w", err)
	}
	if enabled != 1 || currentRevision != revision {
		return ErrPetPolicyDisabled
	}
	if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO photo_pet_detection_reservation(operation_id,library_id,asset_id,policy_revision,state,created_at)
VALUES(?,?,?,?,'reserved',?)`, operationID, libraryID, assetID, revision, time.Now().UTC().Format(timestampFormat)); err != nil {
		return fmt.Errorf("photo library: save pet job reservation: %w", err)
	}
	var state string
	if err := tx.QueryRowContext(ctx, `SELECT state FROM photo_pet_detection_reservation
WHERE operation_id=? AND library_id=? AND asset_id=? AND policy_revision=?`, operationID, libraryID, assetID, revision).Scan(&state); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ErrInvalid
		}
		return fmt.Errorf("photo library: verify pet job reservation: %w", err)
	}
	if state == "revoked" {
		return ErrPetPolicyDisabled
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("photo library: commit pet job reservation: %w", err)
	}
	return nil
}

func (r *SQLRepository) BindPetDetectionJob(ctx context.Context, ownerKey, libraryID, assetID string, revision int64, operationID, jobID string) error {
	if strings.TrimSpace(ownerKey) == "" || libraryID == "" || assetID == "" || revision <= 0 || strings.TrimSpace(operationID) == "" || strings.TrimSpace(jobID) == "" {
		return ErrInvalid
	}
	transactor, ok := r.db.(sqlTransactor)
	if !ok {
		return errors.New("photo library: database does not support transactions")
	}
	tx, err := transactor.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("photo library: begin pet job binding: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	var currentJobID, state string
	if err := tx.QueryRowContext(ctx, `SELECT COALESCE(job_id,''),state FROM photo_pet_detection_reservation
WHERE operation_id=? AND library_id=? AND asset_id=? AND policy_revision=? AND EXISTS(
SELECT 1 FROM photo_library WHERE id=? AND owner_key=?)`, operationID, libraryID, assetID, revision, libraryID, ownerKey).Scan(&currentJobID, &state); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		return fmt.Errorf("photo library: read pet job reservation for binding: %w", err)
	}
	if currentJobID != "" && currentJobID != jobID {
		return ErrInvalid
	}
	if _, err := tx.ExecContext(ctx, `UPDATE photo_pet_detection_reservation SET job_id=?,state=CASE WHEN state='revoked' THEN state ELSE 'claimed' END
WHERE operation_id=? AND library_id=?`, jobID, operationID, libraryID); err != nil {
		return fmt.Errorf("photo library: bind pet job reservation: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO photo_pet_detection_job(job_id,library_id,asset_id,policy_revision,created_at)
VALUES(?,?,?,?,?)`, jobID, libraryID, assetID, revision, time.Now().UTC().Format(timestampFormat)); err != nil {
		return fmt.Errorf("photo library: track bound pet job: %w", err)
	}
	var enabled int
	var currentRevision int64
	if err := tx.QueryRowContext(ctx, `SELECT enabled,revision FROM photo_library_pet_policy WHERE library_id=?`, libraryID).Scan(&enabled, &currentRevision); err != nil {
		return fmt.Errorf("photo library: read pet policy after binding: %w", err)
	}
	stale := state == "revoked" || enabled != 1 || currentRevision != revision
	if stale {
		if _, err := tx.ExecContext(ctx, `UPDATE photo_pet_detection_reservation SET state='revoked' WHERE operation_id=?`, operationID); err != nil {
			return fmt.Errorf("photo library: revoke stale pet job reservation: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("photo library: commit pet job binding: %w", err)
	}
	if stale {
		return ErrPetPolicyDisabled
	}
	return nil
}

func (r *SQLRepository) ClaimPetDetectionJob(ctx context.Context, operationID, jobID, inputBlobRef string) (bool, error) {
	if strings.TrimSpace(operationID) == "" {
		return false, nil
	}
	transactor, ok := r.db.(sqlTransactor)
	if !ok {
		return false, errors.New("photo library: database does not support transactions")
	}
	tx, err := transactor.BeginTx(ctx, nil)
	if err != nil {
		return false, fmt.Errorf("photo library: begin pet job claim: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	var libraryID, assetID, state, priorJobID string
	var revision int64
	err = tx.QueryRowContext(ctx, `SELECT library_id,asset_id,policy_revision,state,COALESCE(job_id,'')
FROM photo_pet_detection_reservation WHERE operation_id=?`, operationID).Scan(&libraryID, &assetID, &revision, &state, &priorJobID)
	if errors.Is(err, sql.ErrNoRows) {
		// Jobs admitted before reservations were introduced still have a durable
		// cancellation row. Apply the same policy fence to those rows on recovery.
		err = tx.QueryRowContext(ctx, `SELECT library_id,asset_id,policy_revision
FROM photo_pet_detection_job WHERE job_id=?`, jobID).Scan(&libraryID, &assetID, &revision)
		if errors.Is(err, sql.ErrNoRows) {
			return false, nil
		}
		if err != nil {
			return false, fmt.Errorf("photo library: read legacy pet job claim: %w", err)
		}
		state = "claimed"
		priorJobID = jobID
	}
	if err != nil {
		return false, fmt.Errorf("photo library: read pet job claim reservation: %w", err)
	}
	var storedBlobRef string
	if err := tx.QueryRowContext(ctx, `SELECT blob_ref FROM photo_asset WHERE id=? AND library_id=?`, assetID, libraryID).Scan(&storedBlobRef); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return true, ErrPetPolicyDisabled
		}
		return true, fmt.Errorf("photo library: verify pet job claim asset: %w", err)
	}
	if inputBlobRef == "" || storedBlobRef != inputBlobRef || (priorJobID != "" && priorJobID != jobID) {
		return true, ErrInvalid
	}
	if state == "revoked" {
		if err := tx.Commit(); err != nil {
			return true, fmt.Errorf("photo library: commit revoked pet job claim: %w", err)
		}
		return true, ErrPetPolicyDisabled
	}
	var enabled int
	var currentRevision int64
	if err := tx.QueryRowContext(ctx, `SELECT enabled,revision FROM photo_library_pet_policy WHERE library_id=?`, libraryID).Scan(&enabled, &currentRevision); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return true, ErrPetPolicyDisabled
		}
		return true, fmt.Errorf("photo library: read pet job claim policy: %w", err)
	}
	if enabled != 1 || currentRevision != revision {
		if _, err := tx.ExecContext(ctx, `UPDATE photo_pet_detection_reservation SET state='revoked' WHERE operation_id=?`, operationID); err != nil {
			return true, fmt.Errorf("photo library: revoke stale pet job claim: %w", err)
		}
		if err := tx.Commit(); err != nil {
			return true, fmt.Errorf("photo library: commit stale pet job claim: %w", err)
		}
		return true, ErrPetPolicyDisabled
	}
	if _, err := tx.ExecContext(ctx, `UPDATE photo_pet_detection_reservation SET state='claimed',job_id=? WHERE operation_id=?`, jobID, operationID); err != nil {
		return true, fmt.Errorf("photo library: claim pet job reservation: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO photo_pet_detection_job(job_id,library_id,asset_id,policy_revision,created_at)
VALUES(?,?,?,?,?)`, jobID, libraryID, assetID, revision, time.Now().UTC().Format(timestampFormat)); err != nil {
		return true, fmt.Errorf("photo library: track claimed pet job: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return true, fmt.Errorf("photo library: commit pet job claim: %w", err)
	}
	return true, nil
}

func (r *SQLRepository) ReleasePetDetectionJobReservation(ctx context.Context, ownerKey, operationID string) error {
	if strings.TrimSpace(ownerKey) == "" || strings.TrimSpace(operationID) == "" {
		return ErrInvalid
	}
	result, err := r.db.ExecContext(ctx, `DELETE FROM photo_pet_detection_reservation WHERE operation_id=? AND state='reserved'
AND EXISTS (SELECT 1 FROM photo_library WHERE id=photo_pet_detection_reservation.library_id AND owner_key=?)`, operationID, ownerKey)
	if err != nil {
		return fmt.Errorf("photo library: release pet job reservation: %w", err)
	}
	if _, err := result.RowsAffected(); err != nil {
		return fmt.Errorf("photo library: inspect released pet job reservation: %w", err)
	}
	return nil
}

func (r *SQLRepository) CompletePetDetectionJob(ctx context.Context, operationID, jobID string) error {
	if strings.TrimSpace(operationID) == "" || strings.TrimSpace(jobID) == "" {
		return ErrInvalid
	}
	transactor, ok := r.db.(sqlTransactor)
	if !ok {
		return errors.New("photo library: database does not support transactions")
	}
	tx, err := transactor.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("photo library: begin completed pet job cleanup: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `DELETE FROM photo_pet_detection_job WHERE job_id=?`, jobID); err != nil {
		return fmt.Errorf("photo library: clear completed pet job tracking: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM photo_pet_detection_reservation WHERE operation_id=? AND (job_id IS NULL OR job_id=?)`, operationID, jobID); err != nil {
		return fmt.Errorf("photo library: clear completed pet job reservation: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("photo library: commit completed pet job cleanup: %w", err)
	}
	return nil
}

func (r *SQLRepository) TrackPetDetectionJobForCancellation(ctx context.Context, ownerKey, libraryID, assetID string, revision int64, jobID string) error {
	if strings.TrimSpace(ownerKey) == "" || libraryID == "" || assetID == "" || revision <= 0 || strings.TrimSpace(jobID) == "" {
		return ErrInvalid
	}
	result, err := r.db.ExecContext(ctx, `INSERT OR IGNORE INTO photo_pet_detection_job(job_id,library_id,asset_id,policy_revision,created_at)
SELECT ?,a.library_id,a.id,?,? FROM photo_asset a JOIN photo_library l ON l.id=a.library_id
WHERE a.id=? AND a.library_id=? AND l.owner_key=?`,
		jobID, revision, time.Now().UTC().Format(timestampFormat), assetID, libraryID, ownerKey)
	if err != nil {
		return fmt.Errorf("photo library: retain pet job cancellation reference: %w", err)
	}
	count, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("photo library: inspect retained pet job reference: %w", err)
	}
	if count == 0 {
		var matching int
		if err := r.db.QueryRowContext(ctx, `SELECT 1 FROM photo_pet_detection_job WHERE job_id=? AND library_id=? AND asset_id=? AND policy_revision=?`, jobID, libraryID, assetID, revision).Scan(&matching); err == nil {
			return nil
		} else if !errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("photo library: verify retained pet job reference: %w", err)
		}
		return ErrNotFound
	}
	return nil
}

func (r *SQLRepository) ClearPetDetectionJob(ctx context.Context, ownerKey, libraryID, jobID string) error {
	if strings.TrimSpace(ownerKey) == "" || libraryID == "" || strings.TrimSpace(jobID) == "" {
		return ErrInvalid
	}
	transactor, ok := r.db.(sqlTransactor)
	if !ok {
		return errors.New("photo library: database does not support transactions")
	}
	tx, err := transactor.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("photo library: begin pet job reference cleanup: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	result, err := tx.ExecContext(ctx, `DELETE FROM photo_pet_detection_job WHERE job_id=? AND library_id=?
AND EXISTS (SELECT 1 FROM photo_library WHERE id=? AND owner_key=?)`, jobID, libraryID, libraryID, ownerKey)
	if err != nil {
		return fmt.Errorf("photo library: clear pet job cancellation reference: %w", err)
	}
	count, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("photo library: inspect cleared pet job reference: %w", err)
	}
	reservation, err := tx.ExecContext(ctx, `DELETE FROM photo_pet_detection_reservation WHERE job_id=? AND library_id=?
AND EXISTS (SELECT 1 FROM photo_library WHERE id=? AND owner_key=?)`, jobID, libraryID, libraryID, ownerKey)
	if err != nil {
		return fmt.Errorf("photo library: clear pet job reservation: %w", err)
	}
	reservationCount, err := reservation.RowsAffected()
	if err != nil {
		return fmt.Errorf("photo library: inspect cleared pet job reservation: %w", err)
	}
	if count == 0 && reservationCount == 0 {
		return ErrNotFound
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("photo library: commit pet job reference cleanup: %w", err)
	}
	return nil
}

func (r *SQLRepository) ReplacePetDetections(ctx context.Context, ownerKey, libraryID, assetID string, expectedRevision int64, modelID, modelVersion, sourceJobID string, detections []PetDetectionGeometry) ([]PetDetection, error) {
	if strings.TrimSpace(ownerKey) == "" || libraryID == "" || assetID == "" || expectedRevision <= 0 || modelID == "" || sourceJobID == "" || len(detections) > 100 {
		return nil, ErrInvalid
	}
	for _, detection := range detections {
		label := strings.TrimSpace(detection.Label)
		if label == "" || utf8.RuneCountInString(label) > 80 || detection.X < 0 || detection.Y < 0 || detection.Width <= 0 || detection.Height <= 0 || detection.X+detection.Width > 1.000001 || detection.Y+detection.Height > 1.000001 || (detection.Confidence != nil && (*detection.Confidence < 0 || *detection.Confidence > 1)) {
			return nil, ErrInvalid
		}
	}
	transactor, ok := r.db.(sqlTransactor)
	if !ok {
		return nil, errors.New("photo library: database does not support transactions")
	}
	tx, err := transactor.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("photo library: begin pet detection update: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	var enabled int
	var revision int64
	err = tx.QueryRowContext(ctx, `SELECT p.enabled,p.revision FROM photo_library_pet_policy p JOIN photo_library l ON l.id=p.library_id
WHERE p.library_id=? AND l.owner_key=?`, libraryID, ownerKey).Scan(&enabled, &revision)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrPetPolicyDisabled
	}
	if err != nil {
		return nil, fmt.Errorf("photo library: verify pet policy: %w", err)
	}
	if enabled != 1 || revision != expectedRevision {
		return nil, ErrPetPolicyDisabled
	}
	var owned int
	if err := tx.QueryRowContext(ctx, `SELECT 1 FROM photo_asset a JOIN photo_library l ON l.id=a.library_id WHERE a.id=? AND a.library_id=? AND l.owner_key=?`, assetID, libraryID, ownerKey).Scan(&owned); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("photo library: verify pet asset: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM photo_pet_detection WHERE library_id=? AND asset_id=?`, libraryID, assetID); err != nil {
		return nil, fmt.Errorf("photo library: replace pet detections: %w", err)
	}
	now := time.Now().UTC()
	createdAt := now.Format(timestampFormat)
	items := make([]PetDetection, 0, len(detections))
	for index, detection := range detections {
		id := uuid.NewString()
		label := strings.TrimSpace(detection.Label)
		if _, err := tx.ExecContext(ctx, `INSERT INTO photo_pet_detection(id,library_id,asset_id,detection_index,x,y,width,height,label,confidence,model_id,model_version,source_job_id,created_at)
VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?)`, id, libraryID, assetID, index, detection.X, detection.Y, detection.Width, detection.Height, label, detection.Confidence, modelID, modelVersion, sourceJobID, createdAt); err != nil {
			return nil, fmt.Errorf("photo library: insert pet detection: %w", err)
		}
		items = append(items, PetDetection{ID: id, LibraryID: libraryID, AssetID: assetID, Index: index, X: detection.X, Y: detection.Y, Width: detection.Width, Height: detection.Height, Label: label, Confidence: detection.Confidence, ModelID: modelID, ModelVersion: modelVersion, SourceJobID: sourceJobID, CreatedAt: now})
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM photo_pet_detection_job WHERE job_id=? AND library_id=? AND asset_id=?`, sourceJobID, libraryID, assetID); err != nil {
		return nil, fmt.Errorf("photo library: clear completed pet job tracking: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM photo_pet_detection_reservation WHERE job_id=? AND library_id=?`, sourceJobID, libraryID); err != nil {
		return nil, fmt.Errorf("photo library: clear completed pet job reservation: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("photo library: commit pet detections: %w", err)
	}
	return items, nil
}

func (r *SQLRepository) ListPetDetections(ctx context.Context, ownerKey, libraryID, assetID string) ([]PetDetection, error) {
	if err := r.requireOwnedAsset(ctx, ownerKey, libraryID, assetID); err != nil {
		return nil, err
	}
	policy, err := r.GetPetDetectionPolicy(ctx, ownerKey, libraryID)
	if err != nil || !policy.Enabled {
		return []PetDetection{}, err
	}
	rows, err := r.db.QueryContext(ctx, `SELECT d.id,d.library_id,d.asset_id,d.detection_index,d.x,d.y,d.width,d.height,d.label,d.confidence,d.model_id,d.model_version,d.source_job_id,
COALESCE(a.subject_id,''),COALESCE(s.label,''),d.created_at FROM photo_pet_detection d
LEFT JOIN photo_pet_detection_subject a ON a.detection_id=d.id AND a.library_id=d.library_id AND a.asset_id=d.asset_id
LEFT JOIN photo_subject s ON s.id=a.subject_id AND s.library_id=a.library_id
WHERE d.library_id=? AND d.asset_id=? ORDER BY d.detection_index`, libraryID, assetID)
	if err != nil {
		return nil, fmt.Errorf("photo library: list pet detections: %w", err)
	}
	defer rows.Close()
	items := make([]PetDetection, 0)
	for rows.Next() {
		var item PetDetection
		var confidence sql.NullFloat64
		var createdAt string
		if err := rows.Scan(&item.ID, &item.LibraryID, &item.AssetID, &item.Index, &item.X, &item.Y, &item.Width, &item.Height, &item.Label, &confidence, &item.ModelID, &item.ModelVersion, &item.SourceJobID, &item.SubjectID, &item.SubjectLabel, &createdAt); err != nil {
			return nil, fmt.Errorf("photo library: scan pet detection: %w", err)
		}
		if confidence.Valid {
			value := confidence.Float64
			item.Confidence = &value
		}
		item.CreatedAt, err = time.Parse(timestampFormat, createdAt)
		if err != nil {
			return nil, fmt.Errorf("photo library: parse pet detection time: %w", err)
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (r *SQLRepository) AssignPetSubject(ctx context.Context, ownerKey, libraryID, assetID, detectionID, subjectID string) error {
	if strings.TrimSpace(ownerKey) == "" || libraryID == "" || assetID == "" || detectionID == "" || subjectID == "" {
		return ErrInvalid
	}
	transactor, ok := r.db.(sqlTransactor)
	if !ok {
		return errors.New("photo library: database does not support transactions")
	}
	tx, err := transactor.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("photo library: begin pet assignment: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	result, err := tx.ExecContext(ctx, `INSERT INTO photo_pet_detection_subject(library_id,asset_id,detection_id,subject_id,created_at)
SELECT d.library_id,d.asset_id,d.id,s.id,? FROM photo_pet_detection d JOIN photo_subject s ON s.library_id=d.library_id AND s.id=? AND s.kind='pet'
JOIN photo_library l ON l.id=d.library_id JOIN photo_library_pet_policy p ON p.library_id=d.library_id AND p.enabled=1
WHERE d.id=? AND d.library_id=? AND d.asset_id=? AND l.owner_key=? ON CONFLICT(detection_id) DO UPDATE SET subject_id=excluded.subject_id,created_at=excluded.created_at`, time.Now().UTC().Format(timestampFormat), subjectID, detectionID, libraryID, assetID, ownerKey)
	if err != nil {
		return fmt.Errorf("photo library: assign pet detection: %w", err)
	}
	count, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("photo library: inspect pet assignment: %w", err)
	}
	if count == 0 {
		return ErrNotFound
	}
	if err := recordLibraryAudit(ctx, tx, libraryID, "pet_subject_assigned", detectionID, subjectID, 0, ""); err != nil {
		return err
	}
	return tx.Commit()
}

func (r *SQLRepository) RemovePetSubject(ctx context.Context, ownerKey, libraryID, assetID, detectionID string) error {
	if strings.TrimSpace(ownerKey) == "" || libraryID == "" || assetID == "" || detectionID == "" {
		return ErrInvalid
	}
	transactor, ok := r.db.(sqlTransactor)
	if !ok {
		return errors.New("photo library: database does not support transactions")
	}
	tx, err := transactor.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("photo library: begin pet assignment removal: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	var subjectID string
	if err := tx.QueryRowContext(ctx, `SELECT subject_id FROM photo_pet_detection_subject WHERE detection_id=? AND library_id=? AND asset_id=? AND EXISTS (SELECT 1 FROM photo_library l WHERE l.id=photo_pet_detection_subject.library_id AND l.owner_key=?)`, detectionID, libraryID, assetID, ownerKey).Scan(&subjectID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		return fmt.Errorf("photo library: read pet assignment for removal: %w", err)
	}
	result, err := tx.ExecContext(ctx, `DELETE FROM photo_pet_detection_subject WHERE detection_id=? AND library_id=? AND asset_id=? AND EXISTS (SELECT 1 FROM photo_library l WHERE l.id=photo_pet_detection_subject.library_id AND l.owner_key=?)`, detectionID, libraryID, assetID, ownerKey)
	if err != nil {
		return fmt.Errorf("photo library: remove pet assignment: %w", err)
	}
	count, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("photo library: inspect pet assignment removal: %w", err)
	}
	if count == 0 {
		return ErrNotFound
	}
	if err := recordLibraryAudit(ctx, tx, libraryID, "pet_subject_removed", detectionID, subjectID, 0, ""); err != nil {
		return err
	}
	return tx.Commit()
}

func (r *SQLRepository) CreateSourceFolder(ctx context.Context, ownerKey, libraryID, label string, settings FolderSettings) (SourceFolder, error) {
	ownerKey = strings.TrimSpace(ownerKey)
	label = strings.TrimSpace(label)
	if ownerKey == "" || libraryID == "" || label == "" || utf8.RuneCountInString(label) > 200 {
		return SourceFolder{}, ErrInvalid
	}
	transactor, ok := r.db.(sqlTransactor)
	if !ok {
		return SourceFolder{}, errors.New("photo library: database does not support transactions")
	}
	tx, err := transactor.BeginTx(ctx, nil)
	if err != nil {
		return SourceFolder{}, err
	}
	defer func() { _ = tx.Rollback() }()
	var defaultMetadataPolicy string
	if err = tx.QueryRowContext(ctx, `SELECT default_metadata_policy FROM photo_library WHERE id=? AND owner_key=?`, libraryID, ownerKey).Scan(&defaultMetadataPolicy); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return SourceFolder{}, ErrNotFound
		}
		return SourceFolder{}, fmt.Errorf("photo library: read source-folder defaults: %w", err)
	}
	if settings.MetadataPolicy == "" {
		settings.MetadataPolicy = defaultMetadataPolicy
	}
	settings, valid := normalizeFolderSettings(settings)
	if !valid {
		return SourceFolder{}, ErrInvalid
	}
	settingsJSON, err := json.Marshal(settings)
	if err != nil {
		return SourceFolder{}, fmt.Errorf("photo library: encode folder settings: %w", err)
	}
	now := time.Now().UTC()
	item := SourceFolder{ID: uuid.NewString(), LibraryID: libraryID, Label: label, Settings: settings, CreatedAt: now, UpdatedAt: now}
	result, err := tx.ExecContext(ctx, `INSERT INTO photo_source_folder(id,library_id,label,settings_json,created_at,updated_at)
VALUES(?,?,?,?,?,?) ON CONFLICT(library_id,label) DO NOTHING`,
		item.ID, libraryID, item.Label, string(settingsJSON), now.Format(timestampFormat), now.Format(timestampFormat))
	if err != nil {
		return SourceFolder{}, fmt.Errorf("photo library: create source folder: %w", err)
	}
	inserted, err := result.RowsAffected()
	if err != nil {
		return SourceFolder{}, fmt.Errorf("photo library: inspect source folder creation: %w", err)
	}
	if inserted == 0 {
		return SourceFolder{}, ErrAlreadyExists
	}
	var createdAt string
	if err := tx.QueryRowContext(ctx, `SELECT id,created_at FROM photo_source_folder WHERE library_id=? AND label=?`, libraryID, label).Scan(&item.ID, &createdAt); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return SourceFolder{}, ErrNotFound
		}
		return SourceFolder{}, fmt.Errorf("photo library: read source folder: %w", err)
	}
	item.CreatedAt, err = time.Parse(timestampFormat, createdAt)
	if err != nil {
		return SourceFolder{}, fmt.Errorf("photo library: parse source folder creation time: %w", err)
	}
	item.UpdatedAt = time.Now().UTC()
	if err = tx.Commit(); err != nil {
		return SourceFolder{}, fmt.Errorf("photo library: commit source folder: %w", err)
	}
	return item, nil
}

func (r *SQLRepository) UpdateSourceFolder(ctx context.Context, ownerKey, libraryID, folderID, label string, settings FolderSettings) (SourceFolder, error) {
	ownerKey = strings.TrimSpace(ownerKey)
	label = strings.TrimSpace(label)
	settings, valid := normalizeFolderSettings(settings)
	if ownerKey == "" || libraryID == "" || folderID == "" || label == "" || utf8.RuneCountInString(label) > 200 || !valid {
		return SourceFolder{}, ErrInvalid
	}
	var conflict string
	err := r.db.QueryRowContext(ctx, `SELECT id FROM photo_source_folder WHERE library_id=? AND label=? AND id<>? AND removed_at IS NULL
AND EXISTS (SELECT 1 FROM photo_library WHERE id=? AND owner_key=?)`, libraryID, label, folderID, libraryID, ownerKey).Scan(&conflict)
	if err == nil {
		return SourceFolder{}, ErrAlreadyExists
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return SourceFolder{}, fmt.Errorf("photo library: check source folder label: %w", err)
	}
	settingsJSON, err := json.Marshal(settings)
	if err != nil {
		return SourceFolder{}, fmt.Errorf("photo library: encode folder settings: %w", err)
	}
	updatedAt := time.Now().UTC()
	result, err := r.db.ExecContext(ctx, `UPDATE photo_source_folder SET label=?,settings_json=?,updated_at=?
WHERE id=? AND library_id=? AND removed_at IS NULL AND EXISTS (SELECT 1 FROM photo_library WHERE id=? AND owner_key=?)`,
		label, string(settingsJSON), updatedAt.Format(timestampFormat), folderID, libraryID, libraryID, ownerKey)
	if err != nil {
		return SourceFolder{}, fmt.Errorf("photo library: update source folder: %w", err)
	}
	count, err := result.RowsAffected()
	if err != nil {
		return SourceFolder{}, fmt.Errorf("photo library: inspect source folder update: %w", err)
	}
	if count == 0 {
		return SourceFolder{}, ErrNotFound
	}
	item, err := r.GetSourceFolder(ctx, ownerKey, libraryID, folderID)
	if err != nil {
		return SourceFolder{}, err
	}
	return item, nil
}

func validFolderSettings(settings FolderSettings) bool {
	if settings.MaxDepth < 0 || settings.MaxDepth > 64 || len(settings.IncludePatterns) > 64 || len(settings.ExcludePatterns) > 64 || len(settings.AcceptedFormats) > 8 {
		return false
	}
	if settings.DuplicateHandling != "merge" && settings.DuplicateHandling != "link_only" {
		return false
	}
	if settings.MetadataPolicy != "" && !validPhotoMetadataPolicy(settings.MetadataPolicy) {
		return false
	}
	for _, patterns := range [][]string{settings.IncludePatterns, settings.ExcludePatterns} {
		for _, pattern := range patterns {
			pattern = strings.TrimSpace(pattern)
			if pattern == "" || len(pattern) > 256 || strings.ContainsAny(pattern, "\\\x00") || strings.HasPrefix(pattern, "/") {
				return false
			}
			for _, component := range strings.Split(pattern, "/") {
				if component == ".." {
					return false
				}
			}
		}
	}
	for _, format := range settings.AcceptedFormats {
		switch format {
		case "jpeg", "png", "gif", "webp", "avif", "heic", "tiff", "bmp":
		default:
			return false
		}
	}
	return true
}

func normalizeFolderSettings(settings FolderSettings) (FolderSettings, bool) {
	switch settings.DuplicateHandling {
	case "", "deduplicate", "merge":
		settings.DuplicateHandling = "merge"
	case "link_only":
	default:
		return FolderSettings{}, false
	}
	if len(settings.DefaultTags) > maxFolderDefaultTags {
		return FolderSettings{}, false
	}
	seen := make(map[string]struct{}, len(settings.DefaultTags))
	tags := make([]string, 0, len(settings.DefaultTags))
	for _, value := range settings.DefaultTags {
		label := norm.NFC.String(strings.TrimSpace(value))
		if label == "" || !utf8.ValidString(label) || utf8.RuneCountInString(label) > 64 {
			return FolderSettings{}, false
		}
		key := norm.NFC.String(strings.ToLower(label))
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		tags = append(tags, label)
	}
	settings.DefaultTags = tags
	formatSet := make(map[string]struct{}, len(settings.AcceptedFormats))
	formats := make([]string, 0, len(settings.AcceptedFormats))
	for _, value := range settings.AcceptedFormats {
		format := strings.ToLower(strings.TrimSpace(value))
		if format == "jpg" {
			format = "jpeg"
		}
		if _, ok := formatSet[format]; ok {
			continue
		}
		formatSet[format] = struct{}{}
		formats = append(formats, format)
	}
	sort.Strings(formats)
	settings.AcceptedFormats = formats
	return settings, validFolderSettings(settings)
}

func decodeFolderSettings(raw string) (FolderSettings, error) {
	var settings FolderSettings
	if err := json.Unmarshal([]byte(raw), &settings); err != nil {
		return FolderSettings{}, err
	}
	settings, valid := normalizeFolderSettings(settings)
	if !valid {
		return FolderSettings{}, errors.New("invalid saved photo folder settings")
	}
	return settings, nil
}

func (r *SQLRepository) ListSourceFolders(ctx context.Context, ownerKey, libraryID string) ([]SourceFolder, error) {
	return r.listSourceFolders(ctx, ownerKey, libraryID, false)
}

func (r *SQLRepository) ListRemovedSourceFolders(ctx context.Context, ownerKey, libraryID string) ([]SourceFolder, error) {
	return r.listSourceFolders(ctx, ownerKey, libraryID, true)
}

func (r *SQLRepository) listSourceFolders(ctx context.Context, ownerKey, libraryID string, removed bool) ([]SourceFolder, error) {
	if strings.TrimSpace(ownerKey) == "" || strings.TrimSpace(libraryID) == "" {
		return nil, ErrInvalid
	}
	stateFilter := `f.removed_at IS NULL`
	if removed {
		stateFilter = `f.removed_at IS NOT NULL`
	}
	rows, err := r.db.QueryContext(ctx, `SELECT f.id,f.library_id,f.label,f.settings_json,f.created_at,f.updated_at,f.removed_at
FROM photo_source_folder f JOIN photo_library l ON l.id=f.library_id
WHERE l.owner_key=? AND l.id=? AND `+stateFilter+` ORDER BY f.created_at DESC,f.id DESC`, ownerKey, libraryID)
	if err != nil {
		return nil, fmt.Errorf("photo library: list source folders: %w", err)
	}
	defer rows.Close()
	folders := make([]SourceFolder, 0)
	for rows.Next() {
		var folder SourceFolder
		var settingsJSON, createdAt, updatedAt string
		var removedAt sql.NullString
		if err := rows.Scan(&folder.ID, &folder.LibraryID, &folder.Label, &settingsJSON, &createdAt, &updatedAt, &removedAt); err != nil {
			return nil, fmt.Errorf("photo library: scan source folder: %w", err)
		}
		if folder.Settings, err = decodeFolderSettings(settingsJSON); err != nil {
			return nil, fmt.Errorf("photo library: decode source folder settings: %w", err)
		}
		folder.CreatedAt, err = time.Parse(timestampFormat, createdAt)
		if err != nil {
			return nil, fmt.Errorf("photo library: parse source folder creation time: %w", err)
		}
		folder.UpdatedAt, err = time.Parse(timestampFormat, updatedAt)
		if err != nil {
			return nil, fmt.Errorf("photo library: parse source folder update time: %w", err)
		}
		if removedAt.Valid {
			removedAtValue, parseErr := time.Parse(timestampFormat, removedAt.String)
			if parseErr != nil {
				return nil, fmt.Errorf("photo library: parse source folder removal time: %w", parseErr)
			}
			folder.RemovedAt = &removedAtValue
		}
		folders = append(folders, folder)
	}
	return folders, rows.Err()
}

func (r *SQLRepository) GetSourceFolder(ctx context.Context, ownerKey, libraryID, folderID string) (SourceFolder, error) {
	if strings.TrimSpace(ownerKey) == "" || strings.TrimSpace(libraryID) == "" || strings.TrimSpace(folderID) == "" {
		return SourceFolder{}, ErrInvalid
	}
	var folder SourceFolder
	var settingsJSON, createdAt, updatedAt string
	err := r.db.QueryRowContext(ctx, `SELECT f.id,f.library_id,f.label,f.settings_json,f.created_at,f.updated_at
FROM photo_source_folder f JOIN photo_library l ON l.id=f.library_id
WHERE l.owner_key=? AND l.id=? AND f.id=? AND f.removed_at IS NULL`, ownerKey, libraryID, folderID).Scan(
		&folder.ID, &folder.LibraryID, &folder.Label, &settingsJSON, &createdAt, &updatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return SourceFolder{}, ErrNotFound
	}
	if err != nil {
		return SourceFolder{}, fmt.Errorf("photo library: get source folder: %w", err)
	}
	if folder.Settings, err = decodeFolderSettings(settingsJSON); err != nil {
		return SourceFolder{}, fmt.Errorf("photo library: decode source folder settings: %w", err)
	}
	folder.CreatedAt, err = time.Parse(timestampFormat, createdAt)
	if err != nil {
		return SourceFolder{}, fmt.Errorf("photo library: parse source folder creation time: %w", err)
	}
	folder.UpdatedAt, err = time.Parse(timestampFormat, updatedAt)
	if err != nil {
		return SourceFolder{}, fmt.Errorf("photo library: parse source folder update time: %w", err)
	}
	return folder, nil
}

func (r *SQLRepository) RemoveSourceFolder(ctx context.Context, ownerKey, libraryID, folderID string) error {
	if strings.TrimSpace(ownerKey) == "" || strings.TrimSpace(libraryID) == "" || strings.TrimSpace(folderID) == "" {
		return ErrInvalid
	}
	now := time.Now().UTC().Format(timestampFormat)
	result, err := r.db.ExecContext(ctx, `UPDATE photo_source_folder SET removed_at=?,updated_at=?
WHERE id=? AND library_id=? AND removed_at IS NULL AND EXISTS (
  SELECT 1 FROM photo_library WHERE id=? AND owner_key=?
)
`, now, now, folderID, libraryID, libraryID, ownerKey)
	if err != nil {
		return fmt.Errorf("photo library: archive source folder: %w", err)
	}
	count, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("photo library: inspect archived source folder: %w", err)
	}
	if count == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *SQLRepository) RestoreSourceFolder(ctx context.Context, ownerKey, libraryID, folderID string) error {
	if strings.TrimSpace(ownerKey) == "" || strings.TrimSpace(libraryID) == "" || strings.TrimSpace(folderID) == "" {
		return ErrInvalid
	}
	now := time.Now().UTC().Format(timestampFormat)
	result, err := r.db.ExecContext(ctx, `UPDATE photo_source_folder SET removed_at=NULL,updated_at=?
WHERE id=? AND library_id=? AND removed_at IS NOT NULL AND EXISTS (
  SELECT 1 FROM photo_library WHERE id=? AND owner_key=?
)`, now, folderID, libraryID, libraryID, ownerKey)
	if err != nil {
		return fmt.Errorf("photo library: restore source folder: %w", err)
	}
	count, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("photo library: inspect restored source folder: %w", err)
	}
	if count == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *SQLRepository) ListSavedSearches(ctx context.Context, ownerKey, libraryID string) ([]SavedSearch, error) {
	if strings.TrimSpace(ownerKey) == "" || strings.TrimSpace(libraryID) == "" {
		return nil, ErrInvalid
	}
	rows, err := r.db.QueryContext(ctx, `SELECT s.id,s.library_id,s.label,s.query_text,s.sort_order,COALESCE(s.subject_id,''),s.review_filters_json,s.structural_filters_json,s.created_at,s.updated_at
FROM photo_saved_search s JOIN photo_library l ON l.id=s.library_id
WHERE l.owner_key=? AND l.id=? ORDER BY s.label,s.id`, ownerKey, libraryID)
	if err != nil {
		return nil, fmt.Errorf("photo library: list saved searches: %w", err)
	}
	defer rows.Close()
	items := make([]SavedSearch, 0)
	for rows.Next() {
		var item SavedSearch
		var reviewFiltersJSON, structuralFiltersJSON, createdAt, updatedAt string
		if err := rows.Scan(&item.ID, &item.LibraryID, &item.Label, &item.Query, &item.Sort, &item.SubjectID, &reviewFiltersJSON, &structuralFiltersJSON, &createdAt, &updatedAt); err != nil {
			return nil, fmt.Errorf("photo library: scan saved search: %w", err)
		}
		if err := json.Unmarshal([]byte(reviewFiltersJSON), &item.ReviewFilters); err != nil {
			return nil, fmt.Errorf("photo library: decode saved search review filters: %w", err)
		}
		if err := json.Unmarshal([]byte(structuralFiltersJSON), &item.StructuralFilters); err != nil {
			return nil, fmt.Errorf("photo library: decode saved search structural filters: %w", err)
		}
		item.StructuralFilters, err = normalizeStructuralAssetFilter(item.StructuralFilters)
		if err != nil {
			return nil, fmt.Errorf("photo library: saved search has invalid structural filters: %w", err)
		}
		item.CreatedAt, err = time.Parse(timestampFormat, createdAt)
		if err != nil {
			return nil, fmt.Errorf("photo library: parse saved search creation time: %w", err)
		}
		item.UpdatedAt, err = time.Parse(timestampFormat, updatedAt)
		if err != nil {
			return nil, fmt.Errorf("photo library: parse saved search update time: %w", err)
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (r *SQLRepository) CreateSavedSearch(ctx context.Context, ownerKey, libraryID, label, query, sort, subjectID string, reviewFilters AssetReviewFilter, structuralFilters StructuralAssetFilter) (SavedSearch, error) {
	ownerKey = strings.TrimSpace(ownerKey)
	subjectID = strings.TrimSpace(subjectID)
	label = norm.NFC.String(strings.TrimSpace(label))
	labelKey := norm.NFC.String(strings.ToLower(label))
	query = norm.NFC.String(strings.TrimSpace(query))
	sort, err := normalizeAssetSort(sort)
	structuralFilters, structuralErr := normalizeStructuralAssetFilter(structuralFilters)
	if ownerKey == "" || libraryID == "" || label == "" || !utf8.ValidString(label) || utf8.RuneCountInString(label) > 64 || utf8.RuneCountInString(query) > maxSearchQueryRunes || err != nil || validateAssetReviewFilter(reviewFilters) != nil || structuralErr != nil {
		return SavedSearch{}, ErrInvalid
	}
	reviewFiltersJSON, err := json.Marshal(reviewFilters)
	if err != nil {
		return SavedSearch{}, fmt.Errorf("photo library: encode saved search review filters: %w", err)
	}
	structuralFiltersJSON, err := json.Marshal(structuralFilters)
	if err != nil {
		return SavedSearch{}, fmt.Errorf("photo library: encode saved search structural filters: %w", err)
	}
	now := time.Now().UTC()
	item := SavedSearch{ID: uuid.NewString(), LibraryID: libraryID, Label: label, Query: query, Sort: sort, SubjectID: subjectID, ReviewFilters: reviewFilters, StructuralFilters: structuralFilters, CreatedAt: now, UpdatedAt: now}
	result, err := r.db.ExecContext(ctx, `INSERT INTO photo_saved_search(id,library_id,label,label_key,query_text,sort_order,subject_id,review_filters_json,structural_filters_json,created_at,updated_at)
SELECT ?,l.id,?,?,?,?,?,?,?,?,? FROM photo_library l WHERE l.id=? AND l.owner_key=?
AND (?='' OR EXISTS (SELECT 1 FROM photo_subject s WHERE s.id=? AND s.library_id=l.id))
ON CONFLICT(library_id,label_key) DO NOTHING`, item.ID, item.Label, labelKey, item.Query, item.Sort, subjectID, string(reviewFiltersJSON), string(structuralFiltersJSON), now.Format(timestampFormat), now.Format(timestampFormat), libraryID, ownerKey, subjectID, subjectID)
	if err != nil {
		return SavedSearch{}, fmt.Errorf("photo library: create saved search: %w", err)
	}
	inserted, err := result.RowsAffected()
	if err != nil {
		return SavedSearch{}, fmt.Errorf("photo library: inspect saved search creation: %w", err)
	}
	if inserted == 0 {
		if err := r.requireOwnedLibrary(ctx, ownerKey, libraryID); err != nil {
			return SavedSearch{}, err
		}
		if subjectID != "" {
			var exists int
			if err := r.db.QueryRowContext(ctx, `SELECT 1 FROM photo_subject WHERE id=? AND library_id=?`, subjectID, libraryID).Scan(&exists); errors.Is(err, sql.ErrNoRows) {
				return SavedSearch{}, ErrNotFound
			} else if err != nil {
				return SavedSearch{}, fmt.Errorf("photo library: verify saved search subject: %w", err)
			}
		}
		return SavedSearch{}, ErrAlreadyExists
	}
	return item, nil
}

func (r *SQLRepository) DeleteSavedSearch(ctx context.Context, ownerKey, libraryID, savedSearchID string) error {
	if strings.TrimSpace(ownerKey) == "" || strings.TrimSpace(libraryID) == "" || strings.TrimSpace(savedSearchID) == "" {
		return ErrInvalid
	}
	result, err := r.db.ExecContext(ctx, `DELETE FROM photo_saved_search
WHERE id=? AND library_id=? AND EXISTS (SELECT 1 FROM photo_library WHERE id=? AND owner_key=?)`, savedSearchID, libraryID, libraryID, ownerKey)
	if err != nil {
		return fmt.Errorf("photo library: delete saved search: %w", err)
	}
	count, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("photo library: inspect deleted saved search: %w", err)
	}
	if count == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *SQLRepository) ListAlbums(ctx context.Context, ownerKey, libraryID string) ([]Album, error) {
	if strings.TrimSpace(ownerKey) == "" || strings.TrimSpace(libraryID) == "" {
		return nil, ErrInvalid
	}
	rows, err := r.db.QueryContext(ctx, `SELECT a.id,a.library_id,a.label,
(SELECT COUNT(*) FROM photo_album_asset aa WHERE aa.album_id=a.id AND aa.library_id=a.library_id),a.created_at,a.updated_at
FROM photo_album a JOIN photo_library l ON l.id=a.library_id
WHERE l.owner_key=? AND l.id=? ORDER BY a.label_key,a.id`, ownerKey, libraryID)
	if err != nil {
		return nil, fmt.Errorf("photo library: list albums: %w", err)
	}
	defer rows.Close()
	items := make([]Album, 0)
	for rows.Next() {
		var item Album
		var createdAt, updatedAt string
		if err := rows.Scan(&item.ID, &item.LibraryID, &item.Label, &item.AssetCount, &createdAt, &updatedAt); err != nil {
			return nil, fmt.Errorf("photo library: scan album: %w", err)
		}
		item.CreatedAt, err = time.Parse(timestampFormat, createdAt)
		if err != nil {
			return nil, fmt.Errorf("photo library: parse album creation time: %w", err)
		}
		item.UpdatedAt, err = time.Parse(timestampFormat, updatedAt)
		if err != nil {
			return nil, fmt.Errorf("photo library: parse album update time: %w", err)
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (r *SQLRepository) CreateAlbum(ctx context.Context, ownerKey, libraryID, label string) (Album, error) {
	ownerKey = strings.TrimSpace(ownerKey)
	label = norm.NFC.String(strings.TrimSpace(label))
	labelKey := norm.NFC.String(strings.ToLower(label))
	if ownerKey == "" || libraryID == "" || label == "" || !utf8.ValidString(label) || utf8.RuneCountInString(label) > 64 {
		return Album{}, ErrInvalid
	}
	now := time.Now().UTC()
	item := Album{ID: uuid.NewString(), LibraryID: libraryID, Label: label, CreatedAt: now, UpdatedAt: now}
	result, err := r.db.ExecContext(ctx, `INSERT INTO photo_album(id,library_id,label,label_key,created_at,updated_at)
SELECT ?,l.id,?,?,?,? FROM photo_library l WHERE l.id=? AND l.owner_key=?
ON CONFLICT(library_id,label_key) DO NOTHING`, item.ID, item.Label, labelKey, now.Format(timestampFormat), now.Format(timestampFormat), libraryID, ownerKey)
	if err != nil {
		return Album{}, fmt.Errorf("photo library: create album: %w", err)
	}
	inserted, err := result.RowsAffected()
	if err != nil {
		return Album{}, fmt.Errorf("photo library: inspect album creation: %w", err)
	}
	if inserted == 0 {
		if err := r.requireOwnedLibrary(ctx, ownerKey, libraryID); err != nil {
			return Album{}, err
		}
		return Album{}, ErrAlreadyExists
	}
	return item, nil
}

func (r *SQLRepository) DeleteAlbum(ctx context.Context, ownerKey, libraryID, albumID string) error {
	if strings.TrimSpace(ownerKey) == "" || libraryID == "" || albumID == "" {
		return ErrInvalid
	}
	result, err := r.db.ExecContext(ctx, `DELETE FROM photo_album WHERE id=? AND library_id=?
AND EXISTS (SELECT 1 FROM photo_library WHERE id=? AND owner_key=?)`, albumID, libraryID, libraryID, ownerKey)
	if err != nil {
		return fmt.Errorf("photo library: delete album: %w", err)
	}
	count, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("photo library: inspect album deletion: %w", err)
	}
	if count == 0 {
		return ErrNotFound
	}
	return nil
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

func (r *SQLRepository) updateAlbumAssets(ctx context.Context, ownerKey, libraryID, albumID string, assetIDs []string, remove bool) (int, error) {
	if strings.TrimSpace(ownerKey) == "" || libraryID == "" || albumID == "" || len(assetIDs) == 0 || len(assetIDs) > maxBatchAssetCount {
		return 0, ErrInvalid
	}
	seen := make(map[string]struct{}, len(assetIDs))
	for _, assetID := range assetIDs {
		if strings.TrimSpace(assetID) == "" {
			return 0, ErrInvalid
		}
		if _, exists := seen[assetID]; exists {
			return 0, ErrInvalid
		}
		seen[assetID] = struct{}{}
	}
	transactor, ok := r.db.(sqlTransactor)
	if !ok {
		return 0, errors.New("photo library: database does not support transactions")
	}
	tx, err := transactor.BeginTx(ctx, nil)
	if err != nil {
		return 0, fmt.Errorf("photo library: begin album membership update: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	var albumOwned int
	if err := tx.QueryRowContext(ctx, `SELECT 1 FROM photo_album a JOIN photo_library l ON l.id=a.library_id
WHERE a.id=? AND a.library_id=? AND l.owner_key=?`, albumID, libraryID, ownerKey).Scan(&albumOwned); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return 0, ErrNotFound
		}
		return 0, fmt.Errorf("photo library: verify album membership owner: %w", err)
	}
	changed := 0
	for _, assetID := range assetIDs {
		var assetOwned int
		if err := tx.QueryRowContext(ctx, `SELECT 1 FROM photo_asset a JOIN photo_library l ON l.id=a.library_id
WHERE a.id=? AND a.library_id=? AND l.owner_key=?`, assetID, libraryID, ownerKey).Scan(&assetOwned); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return 0, ErrNotFound
			}
			return 0, fmt.Errorf("photo library: verify album asset owner: %w", err)
		}
		var result sql.Result
		if remove {
			result, err = tx.ExecContext(ctx, `DELETE FROM photo_album_asset WHERE album_id=? AND library_id=? AND asset_id=?`, albumID, libraryID, assetID)
		} else {
			result, err = tx.ExecContext(ctx, `INSERT INTO photo_album_asset(album_id,library_id,asset_id,added_at) VALUES(?,?,?,?) ON CONFLICT(album_id,asset_id) DO NOTHING`, albumID, libraryID, assetID, time.Now().UTC().Format(timestampFormat))
		}
		if err != nil {
			return 0, fmt.Errorf("photo library: update album membership: %w", err)
		}
		count, err := result.RowsAffected()
		if err != nil {
			return 0, fmt.Errorf("photo library: inspect album membership update: %w", err)
		}
		changed += int(count)
	}
	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("photo library: commit album membership update: %w", err)
	}
	return changed, nil
}

func (r *SQLRepository) AddAlbumAssets(ctx context.Context, ownerKey, libraryID, albumID string, assetIDs []string) (int, error) {
	return r.updateAlbumAssets(ctx, ownerKey, libraryID, albumID, assetIDs, false)
}

func (r *SQLRepository) RemoveAlbumAssets(ctx context.Context, ownerKey, libraryID, albumID string, assetIDs []string) (int, error) {
	return r.updateAlbumAssets(ctx, ownerKey, libraryID, albumID, assetIDs, true)
}

// ImportAsset deduplicates bytes within a library and updates a selected-folder
// path association atomically. Replacing a path never mutates the old asset row.
func (r *SQLRepository) FindUnimportedPaths(ctx context.Context, ownerKey, libraryID, folderID string, candidates []ImportCandidate) ([]string, error) {
	if strings.TrimSpace(ownerKey) == "" || strings.TrimSpace(libraryID) == "" || strings.TrimSpace(folderID) == "" || len(candidates) == 0 || len(candidates) > maxImportCheckpointCandidates {
		return nil, ErrInvalid
	}
	seen := make(map[string]struct{}, len(candidates))
	paths := make([]string, len(candidates))
	args := make([]any, 0, len(candidates)+3)
	for i, candidate := range candidates {
		path, err := NormalizeRelativePath(candidate.RelativePath)
		if err != nil || candidate.SizeBytes <= 0 || candidate.SizeBytes > maxPhotoAssetBytes {
			return nil, ErrInvalid
		}
		if candidate.SHA256 != "" && (len(candidate.SHA256) != 64 || !isLowerHex(candidate.SHA256)) {
			return nil, ErrInvalid
		}
		if _, exists := seen[path]; exists {
			return nil, ErrInvalid
		}
		seen[path] = struct{}{}
		paths[i] = path
	}
	if err := r.requireOwnedLibrary(ctx, ownerKey, libraryID); err != nil {
		return nil, err
	}
	var folderExists int
	if err := r.db.QueryRowContext(ctx, `SELECT 1 FROM photo_source_folder WHERE id=? AND library_id=? AND removed_at IS NULL`, folderID, libraryID).Scan(&folderExists); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("photo library: verify import checkpoint folder: %w", err)
	}
	for _, path := range paths {
		args = append(args, path)
	}
	args = append([]any{folderID, libraryID, ownerKey}, args...)
	placeholders := strings.TrimSuffix(strings.Repeat("?,", len(paths)), ",")
	rows, err := r.db.QueryContext(ctx, `SELECT loc.relative_path,loc.source_modified_at,a.size_bytes,a.sha256
FROM photo_asset_location loc
JOIN photo_asset a ON a.id=loc.asset_id AND a.library_id=loc.library_id
JOIN photo_library l ON l.id=loc.library_id
WHERE loc.source_folder_id=? AND loc.library_id=? AND l.owner_key=? AND loc.relative_path IN (`+placeholders+")", args...)
	if err != nil {
		return nil, fmt.Errorf("photo library: read import checkpoint: %w", err)
	}
	defer rows.Close()
	type fingerprint struct {
		sourceModifiedAt string
		sizeBytes        int64
		sha256           string
	}
	completed := make(map[string]fingerprint, len(paths))
	for rows.Next() {
		var path string
		var stored fingerprint
		if err := rows.Scan(&path, &stored.sourceModifiedAt, &stored.sizeBytes, &stored.sha256); err != nil {
			return nil, fmt.Errorf("photo library: scan import checkpoint: %w", err)
		}
		completed[path] = stored
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("photo library: read import checkpoint rows: %w", err)
	}
	pending := make([]string, 0, len(paths))
	for i, path := range paths {
		candidate := candidates[i]
		stored, exists := completed[path]
		modifiedAt := ""
		if !candidate.SourceModifiedAt.IsZero() {
			modifiedAt = candidate.SourceModifiedAt.UTC().Format(timestampFormat)
		}
		// A browser fingerprint is a transfer optimization, never a storage
		// identity. Only skip when it matches the digest computed from the bytes
		// already retained by Image Tools; older clients without a digest re-send.
		if !exists || stored.sizeBytes != candidate.SizeBytes || stored.sourceModifiedAt != modifiedAt || candidate.SHA256 == "" || stored.sha256 != candidate.SHA256 {
			pending = append(pending, path)
		}
	}
	return pending, nil
}

// ListSourceFolderLocations returns the saved path fingerprints for a selected
// folder so the browser can compare them with a newly selected manifest.
func (r *SQLRepository) ListSourceFolderLocations(ctx context.Context, ownerKey, libraryID, folderID string, limit int, cursor string) ([]SourceFolderLocation, string, error) {
	if strings.TrimSpace(ownerKey) == "" || libraryID == "" || folderID == "" {
		return nil, "", ErrInvalid
	}
	if limit <= 0 {
		limit = 100
	}
	if limit > maxPageSize {
		limit = maxPageSize
	}
	if err := r.requireOwnedLibrary(ctx, ownerKey, libraryID); err != nil {
		return nil, "", err
	}
	var owned int
	err := r.db.QueryRowContext(ctx, `SELECT 1 FROM photo_source_folder WHERE id=? AND library_id=?`, folderID, libraryID).Scan(&owned)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, "", ErrNotFound
	}
	if err != nil {
		return nil, "", fmt.Errorf("photo library: verify source folder locations: %w", err)
	}
	anchor := ""
	if cursor != "" {
		if len(cursor) > 2048 {
			return nil, "", ErrInvalidCursor
		}
		decoded, decodeErr := base64.RawURLEncoding.DecodeString(cursor)
		if decodeErr != nil || len(decoded) == 0 {
			return nil, "", ErrInvalidCursor
		}
		anchor = string(decoded)
		path, pathErr := NormalizeRelativePath(anchor)
		if pathErr != nil || path != anchor {
			return nil, "", ErrInvalidCursor
		}
	}
	rows, err := r.db.QueryContext(ctx, `SELECT loc.relative_path,a.size_bytes,loc.source_modified_at,a.sha256
FROM photo_asset_location loc
JOIN photo_asset a ON a.id=loc.asset_id AND a.library_id=loc.library_id
WHERE loc.source_folder_id=? AND loc.library_id=? AND loc.relative_path>?
ORDER BY loc.relative_path LIMIT ?`, folderID, libraryID, anchor, limit+1)
	if err != nil {
		return nil, "", fmt.Errorf("photo library: list source folder locations: %w", err)
	}
	defer rows.Close()
	locations := make([]SourceFolderLocation, 0, limit+1)
	for rows.Next() {
		var item SourceFolderLocation
		if err := rows.Scan(&item.RelativePath, &item.SizeBytes, &item.SourceModifiedAt, &item.SHA256); err != nil {
			return nil, "", fmt.Errorf("photo library: scan source folder location: %w", err)
		}
		locations = append(locations, item)
	}
	if err := rows.Err(); err != nil {
		return nil, "", err
	}
	next := ""
	if len(locations) > limit {
		locations = locations[:limit]
		next = base64.RawURLEncoding.EncodeToString([]byte(locations[len(locations)-1].RelativePath))
	}
	return locations, next, nil
}

func (r *SQLRepository) RelinkSourceFolderLocation(ctx context.Context, ownerKey, libraryID, folderID string, input RelinkSourceFolderLocationRequest) error {
	if strings.TrimSpace(ownerKey) == "" || libraryID == "" || folderID == "" ||
		len(input.SHA256) != 64 || !isLowerHex(input.SHA256) || input.SizeBytes <= 0 || input.SourceModifiedAt.IsZero() {
		return ErrInvalid
	}
	from, fromErr := NormalizeRelativePath(input.FromRelativePath)
	to, toErr := NormalizeRelativePath(input.ToRelativePath)
	if fromErr != nil || toErr != nil || from != input.FromRelativePath || to != input.ToRelativePath || from == to {
		return ErrInvalid
	}
	transactor, ok := r.db.(sqlTransactor)
	if !ok {
		return errors.New("photo library: database does not support transactions")
	}
	tx, err := transactor.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("photo library: begin source path relink: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	var assetID string
	var storedSHA string
	var storedSize int64
	err = tx.QueryRowContext(ctx, `SELECT a.id,a.sha256,a.size_bytes
FROM photo_source_folder f
JOIN photo_library l ON l.id=f.library_id
JOIN photo_asset_location loc ON loc.source_folder_id=f.id AND loc.library_id=f.library_id
JOIN photo_asset a ON a.id=loc.asset_id AND a.library_id=loc.library_id
WHERE l.owner_key=? AND l.id=? AND f.id=? AND f.removed_at IS NULL AND loc.relative_path=?`,
		ownerKey, libraryID, folderID, from).Scan(&assetID, &storedSHA, &storedSize)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("photo library: verify source path relink: %w", err)
	}
	if storedSHA != input.SHA256 || storedSize != input.SizeBytes {
		return ErrInvalid
	}
	var destinationOwned int
	err = tx.QueryRowContext(ctx, `SELECT 1 FROM photo_asset_location
WHERE library_id=? AND source_folder_id=? AND relative_path=?`, libraryID, folderID, to).Scan(&destinationOwned)
	if err == nil {
		return ErrSourcePathExists
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("photo library: verify source path relink destination: %w", err)
	}
	result, err := tx.ExecContext(ctx, `UPDATE photo_asset_location SET relative_path=?,source_modified_at=?
WHERE library_id=? AND source_folder_id=? AND relative_path=? AND asset_id=?
AND NOT EXISTS (SELECT 1 FROM photo_asset_location dest WHERE dest.library_id=? AND dest.source_folder_id=? AND dest.relative_path=?)`,
		to, input.SourceModifiedAt.UTC().Format(timestampFormat), libraryID, folderID, from, assetID, libraryID, folderID, to)
	if err != nil {
		return fmt.Errorf("photo library: update source path relink: %w", err)
	}
	updated, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("photo library: inspect source path relink: %w", err)
	}
	if updated != 1 {
		var destinationOwned int
		if err := tx.QueryRowContext(ctx, `SELECT 1 FROM photo_asset_location WHERE library_id=? AND source_folder_id=? AND relative_path=?`, libraryID, folderID, to).Scan(&destinationOwned); err == nil {
			return ErrSourcePathExists
		} else if !errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("photo library: recheck source path relink destination: %w", err)
		}
		return ErrNotFound
	}
	if err := recordLibraryAudit(ctx, tx, libraryID, "source_location_relinked", assetID, folderID, 1, "same_content"); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("photo library: commit source path relink: %w", err)
	}
	return nil
}

func (r *SQLRepository) ImportAsset(ctx context.Context, ownerKey string, input AssetInput) (Asset, bool, error) {
	ownerKey = strings.TrimSpace(ownerKey)
	input.RelativePath, _ = NormalizeRelativePath(input.RelativePath)
	if input.Orientation == 0 {
		input.Orientation = 1
	}
	if ownerKey == "" || input.LibraryID == "" || input.SourceFolderID == "" || input.RelativePath == "" ||
		len(input.SHA256) != 64 || !isLowerHex(input.SHA256) || input.MediaType == "" || !strings.HasPrefix(input.MediaType, "image/") ||
		input.Format == "" || input.Width <= 0 || input.Height <= 0 || input.Orientation < 1 || input.Orientation > 8 || input.SizeBytes <= 0 || input.BlobRef == "" {
		return Asset{}, false, ErrInvalid
	}
	if input.ImportRunID != "" && !validImportRunLease(input.ImportRunToken) {
		return Asset{}, false, ErrInvalid
	}
	if input.DataImportRunID != "" && (input.ImportRunID != "" || !validImportRunLease(input.DataImportRunToken) || !validDataImportFingerprint(input.DataImportFingerprint) || input.DataImportAssetSequence < 1 || !validDataImportAssetKey(input.DataImportAssetKey) || input.DataImportAssetKey != "sha256:"+input.SHA256) {
		return Asset{}, false, ErrInvalid
	}
	if input.MetadataJSON == "" {
		input.MetadataJSON = "{}"
	}
	if !json.Valid([]byte(input.MetadataJSON)) {
		return Asset{}, false, ErrInvalid
	}
	transactor, ok := r.db.(sqlTransactor)
	if !ok {
		return Asset{}, false, errors.New("photo library: database does not support transactions")
	}
	tx, err := transactor.BeginTx(ctx, nil)
	if err != nil {
		return Asset{}, false, fmt.Errorf("photo library: begin import: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	var ownsLibrary int
	if err := tx.QueryRowContext(ctx, `SELECT 1 FROM photo_library WHERE id=? AND owner_key=?`, input.LibraryID, ownerKey).Scan(&ownsLibrary); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return Asset{}, false, ErrNotFound
		}
		return Asset{}, false, fmt.Errorf("photo library: verify import owner: %w", err)
	}
	var folderSettingsJSON string
	if err := tx.QueryRowContext(ctx, `SELECT f.settings_json FROM photo_source_folder f WHERE f.id=? AND f.library_id=? AND f.removed_at IS NULL`, input.SourceFolderID, input.LibraryID).Scan(&folderSettingsJSON); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return Asset{}, false, ErrNotFound
		}
		return Asset{}, false, fmt.Errorf("photo library: verify source folder: %w", err)
	}
	var effectiveSettings FolderSettings
	if effectiveSettings, err = decodeFolderSettings(folderSettingsJSON); err != nil {
		return Asset{}, false, fmt.Errorf("photo library: decode source folder settings: %w", err)
	}
	if input.ImportRunID != "" {
		var runFolderID, runStatus, runSettingsJSON string
		if err := tx.QueryRowContext(ctx, `SELECT r.source_folder_id,r.status,r.settings_snapshot_json
FROM photo_import_run r JOIN photo_library l ON l.id=r.library_id
WHERE r.id=? AND r.library_id=? AND l.owner_key=? AND r.lease_token=? AND r.lease_expires_at>?`, input.ImportRunID, input.LibraryID, ownerKey, input.ImportRunToken, time.Now().UTC().Format(timestampFormat)).Scan(&runFolderID, &runStatus, &runSettingsJSON); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return Asset{}, false, importRunClaimErrorOn(ctx, tx, ownerKey, input.LibraryID, input.ImportRunID)
			}
			return Asset{}, false, fmt.Errorf("photo library: verify import run: %w", err)
		}
		if runFolderID != input.SourceFolderID || runStatus != "running" {
			return Asset{}, false, ErrInvalid
		}
		if effectiveSettings, err = decodeFolderSettings(runSettingsJSON); err != nil {
			return Asset{}, false, fmt.Errorf("photo library: decode import run settings: %w", err)
		}
		var expectedSize int64
		var expectedModifiedAt, expectedSHA string
		if err := tx.QueryRowContext(ctx, `SELECT size_bytes,source_modified_at,sha256 FROM photo_import_run_item
WHERE run_id=? AND library_id=? AND relative_path=?`, input.ImportRunID, input.LibraryID, input.RelativePath).Scan(&expectedSize, &expectedModifiedAt, &expectedSHA); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return Asset{}, false, ErrNotFound
			}
			return Asset{}, false, fmt.Errorf("photo library: verify import run item: %w", err)
		}
		actualModifiedAt := ""
		if !input.SourceModifiedAt.IsZero() {
			actualModifiedAt = input.SourceModifiedAt.UTC().Format(timestampFormat)
		}
		if expectedSize != input.SizeBytes || expectedModifiedAt != actualModifiedAt || (expectedSHA != "" && expectedSHA != input.SHA256) {
			return Asset{}, false, ErrInvalid
		}
	} else if input.DataImportRunID != "" {
		var runFolderID, status, storedFingerprint, leaseToken, expires string
		if err := tx.QueryRowContext(ctx, `SELECT destination_folder_id,status,package_fingerprint,lease_token,lease_expires_at FROM photo_data_import_run WHERE id=? AND library_id=?`, input.DataImportRunID, input.LibraryID).Scan(&runFolderID, &status, &storedFingerprint, &leaseToken, &expires); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return Asset{}, false, ErrNotFound
			}
			return Asset{}, false, fmt.Errorf("photo library: verify package asset run: %w", err)
		}
		now := time.Now().UTC()
		parsedExpiry, parseErr := time.Parse(timestampFormat, expires)
		if status != "running" || runFolderID != input.SourceFolderID || storedFingerprint != input.DataImportFingerprint || leaseToken != input.DataImportRunToken || parseErr != nil || !parsedExpiry.After(now) {
			return Asset{}, false, ErrLeaseConflict
		}
		var expectedKey, expectedSHA, expectedFormat, assetState string
		var expectedSize int64
		if err := tx.QueryRowContext(ctx, `SELECT asset_key,sha256,size_bytes,format,state FROM photo_data_import_asset WHERE run_id=? AND library_id=? AND asset_sequence=?`, input.DataImportRunID, input.LibraryID, input.DataImportAssetSequence).Scan(&expectedKey, &expectedSHA, &expectedSize, &expectedFormat, &assetState); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return Asset{}, false, ErrNotFound
			}
			return Asset{}, false, fmt.Errorf("photo library: verify package asset checkpoint: %w", err)
		}
		if assetState != "pending" || expectedKey != input.DataImportAssetKey || expectedSHA != input.SHA256 || expectedSize != input.SizeBytes || expectedFormat != input.Format || input.RelativePath != photoDataImportRelativePath(expectedSHA, expectedFormat) {
			return Asset{}, false, ErrInvalid
		}
	}

	assetID := uuid.NewString()
	now := time.Now().UTC()
	importedAt := now.Format(timestampFormat)
	result, err := tx.ExecContext(ctx, `INSERT INTO photo_asset(id,library_id,sha256,media_kind,media_type,format,width,height,exif_orientation,size_bytes,blob_ref,metadata_json,imported_at)
SELECT ?,l.id,?,'image',?,?,?,?,?,?,?,?,? FROM photo_library l
WHERE l.id=? AND l.owner_key=?
		ON CONFLICT(library_id,sha256) DO NOTHING`, assetID, input.SHA256, input.MediaType, input.Format,
		input.Width, input.Height, input.Orientation, input.SizeBytes, input.BlobRef, input.MetadataJSON, importedAt, input.LibraryID, ownerKey)
	if err != nil {
		return Asset{}, false, fmt.Errorf("photo library: store asset metadata: %w", err)
	}
	createdRows, err := result.RowsAffected()
	if err != nil {
		return Asset{}, false, fmt.Errorf("photo library: inspect asset insert: %w", err)
	}
	var asset Asset
	var storedImportedAt string
	err = tx.QueryRowContext(ctx, `SELECT id,library_id,sha256,media_kind,media_type,format,width,height,exif_orientation,size_bytes,blob_ref,metadata_json,imported_at
FROM photo_asset WHERE library_id=? AND sha256=?`, input.LibraryID, input.SHA256).Scan(
		&asset.ID, &asset.LibraryID, &asset.SHA256, &asset.MediaKind, &asset.MediaType, &asset.Format, &asset.Width, &asset.Height,
		&asset.Orientation, &asset.SizeBytes, &asset.BlobRef, &asset.MetadataJSON, &storedImportedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return Asset{}, false, ErrNotFound
	}
	if err != nil {
		return Asset{}, false, fmt.Errorf("photo library: read asset metadata: %w", err)
	}
	if asset.SizeBytes != input.SizeBytes {
		return Asset{}, false, ErrInvalid
	}
	if createdRows == 0 && (asset.Width != input.Width || asset.Height != input.Height || asset.Orientation != input.Orientation) {
		if _, err := tx.ExecContext(ctx, `UPDATE photo_asset SET width=?,height=?,exif_orientation=? WHERE id=? AND library_id=?`, input.Width, input.Height, input.Orientation, asset.ID, input.LibraryID); err != nil {
			return Asset{}, false, fmt.Errorf("photo library: update duplicate asset orientation: %w", err)
		}
		asset.Width, asset.Height, asset.Orientation = input.Width, input.Height, input.Orientation
	}
	linkOnlyDuplicate := createdRows == 0 && effectiveSettings.DuplicateHandling == "link_only"
	if !linkOnlyDuplicate {
		if merged, changed := mergeBasicPhotoMetadata(asset.MetadataJSON, input.MetadataJSON); changed {
			if _, err := tx.ExecContext(ctx, `UPDATE photo_asset SET metadata_json=? WHERE id=? AND library_id=?`, merged, asset.ID, input.LibraryID); err != nil {
				return Asset{}, false, fmt.Errorf("photo library: enrich asset metadata: %w", err)
			}
			asset.MetadataJSON = merged
		}
		if err := applyFolderDefaultTags(ctx, tx, input.LibraryID, asset.ID, effectiveSettings.DefaultTags, importedAt); err != nil {
			return Asset{}, false, err
		}
	}
	var sourceModified string
	if !input.SourceModifiedAt.IsZero() {
		sourceModified = input.SourceModifiedAt.UTC().Format(timestampFormat)
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO photo_asset_location(id,library_id,source_folder_id,asset_id,relative_path,source_modified_at,imported_at)
SELECT ?,f.library_id,f.id,?,?,?,? FROM photo_source_folder f
JOIN photo_library l ON l.id=f.library_id
WHERE f.id=? AND f.library_id=? AND l.owner_key=?
AND f.removed_at IS NULL
ON CONFLICT(source_folder_id,relative_path) DO UPDATE SET
  asset_id=excluded.asset_id,source_modified_at=excluded.source_modified_at,imported_at=excluded.imported_at`,
		uuid.NewString(), asset.ID, input.RelativePath, sourceModified, importedAt, input.SourceFolderID, input.LibraryID, ownerKey)
	if err != nil {
		return Asset{}, false, fmt.Errorf("photo library: link asset path: %w", err)
	}
	if input.ImportRunID != "" {
		outcomeCode := ""
		if createdRows == 0 {
			outcomeCode = "duplicate_linked"
		}
		result, err := tx.ExecContext(ctx, `UPDATE photo_import_run_item SET state='imported',outcome_code=?,error_text='',updated_at=?
WHERE run_id=? AND library_id=? AND relative_path=? AND EXISTS (
  SELECT 1 FROM photo_import_run WHERE id=? AND library_id=? AND source_folder_id=? AND status='running' AND lease_token=? AND lease_expires_at>?
)`, outcomeCode, now.Format(timestampFormat), input.ImportRunID, input.LibraryID, input.RelativePath,
			input.ImportRunID, input.LibraryID, input.SourceFolderID, input.ImportRunToken, now.Format(timestampFormat))
		if err != nil {
			return Asset{}, false, fmt.Errorf("photo library: checkpoint imported run item: %w", err)
		}
		count, err := result.RowsAffected()
		if err != nil {
			return Asset{}, false, fmt.Errorf("photo library: inspect imported run checkpoint: %w", err)
		}
		if count == 0 {
			return Asset{}, false, ErrInvalid
		}
		if effectiveSettings.SuggestCategoriesOnImport && createdRows > 0 {
			_, err := tx.ExecContext(ctx, `INSERT INTO photo_import_category_task(run_id,library_id,relative_path,asset_id,state,error_text,created_at,updated_at)
VALUES(?,?,?,?,'pending','',?,?) ON CONFLICT(run_id,relative_path) DO NOTHING`, input.ImportRunID, input.LibraryID, input.RelativePath, asset.ID, now.Format(timestampFormat), now.Format(timestampFormat))
			if err != nil {
				return Asset{}, false, fmt.Errorf("photo library: create category retry task: %w", err)
			}
		}
	} else if input.DataImportRunID != "" {
		stamp := now.Format(timestampFormat)
		result, err := tx.ExecContext(ctx, `UPDATE photo_data_import_asset SET state='imported',destination_asset_id=?,outcome_code='',updated_at=?
WHERE run_id=? AND library_id=? AND asset_sequence=? AND asset_key=? AND sha256=? AND size_bytes=? AND state='pending' AND EXISTS (
  SELECT 1 FROM photo_data_import_run WHERE id=? AND library_id=? AND destination_folder_id=? AND package_fingerprint=? AND status='running' AND lease_token=? AND lease_expires_at>?
)`, asset.ID, stamp, input.DataImportRunID, input.LibraryID, input.DataImportAssetSequence, input.DataImportAssetKey, input.SHA256, input.SizeBytes, input.DataImportRunID, input.LibraryID, input.SourceFolderID, input.DataImportFingerprint, input.DataImportRunToken, stamp)
		if err != nil {
			return Asset{}, false, fmt.Errorf("photo library: checkpoint imported package asset: %w", err)
		}
		changed, err := result.RowsAffected()
		if err != nil {
			return Asset{}, false, err
		}
		if changed != 1 {
			return Asset{}, false, ErrLeaseConflict
		}
		if _, err := tx.ExecContext(ctx, `UPDATE photo_data_import_run SET lease_expires_at=?,updated_at=? WHERE id=? AND library_id=? AND status='running' AND lease_token=? AND lease_expires_at>?`, now.Add(importRunLeaseDuration).Format(timestampFormat), stamp, input.DataImportRunID, input.LibraryID, input.DataImportRunToken, stamp); err != nil {
			return Asset{}, false, fmt.Errorf("photo library: renew package import lease: %w", err)
		}
	}
	importOutcome := "new_asset"
	if createdRows == 0 {
		importOutcome = "duplicate_link"
	}
	if err := recordLibraryAudit(ctx, tx, input.LibraryID, "asset_imported", asset.ID, input.SourceFolderID, 1, importOutcome); err != nil {
		return Asset{}, false, err
	}
	var locationCount int
	err = tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM photo_asset_location WHERE library_id=? AND asset_id=?`, input.LibraryID, asset.ID).Scan(&locationCount)
	if err != nil {
		return Asset{}, false, fmt.Errorf("photo library: count asset paths: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return Asset{}, false, fmt.Errorf("photo library: commit import: %w", err)
	}
	asset.RelativePath = input.RelativePath
	asset.LocationCount = locationCount
	asset.ImportedAt, err = time.Parse(timestampFormat, storedImportedAt)
	if err != nil {
		return Asset{}, false, fmt.Errorf("photo library: parse import time: %w", err)
	}
	return asset, createdRows == 0, nil
}

// applyFolderDefaultTags keeps a folder's user-authored defaults attached to
// each imported content asset in the same transaction as its path association.
func applyFolderDefaultTags(ctx context.Context, tx SQLExecutor, libraryID, assetID string, tags []string, createdAt string) error {
	for _, raw := range tags {
		label := norm.NFC.String(strings.TrimSpace(raw))
		if label == "" || !utf8.ValidString(label) || utf8.RuneCountInString(label) > 64 {
			return ErrInvalid
		}
		normalized := norm.NFC.String(strings.ToLower(label))
		_, err := tx.ExecContext(ctx, `INSERT INTO photo_tag(id,library_id,label,normalized_label,created_at)
SELECT ?,l.id,?,?,? FROM photo_asset a JOIN photo_library l ON l.id=a.library_id
WHERE a.id=? AND a.library_id=?
ON CONFLICT(library_id,normalized_label) DO NOTHING`, uuid.NewString(), libraryID, label, normalized, createdAt, assetID, libraryID)
		if err != nil {
			return fmt.Errorf("photo library: create folder default tag: %w", err)
		}
		var tagID string
		if err := tx.QueryRowContext(ctx, `SELECT id FROM photo_tag WHERE library_id=? AND normalized_label=?`, libraryID, normalized).Scan(&tagID); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return ErrNotFound
			}
			return fmt.Errorf("photo library: read folder default tag: %w", err)
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO photo_asset_tag(library_id,asset_id,tag_id,assignment_source,confidence,model_id,review_state,created_at)
SELECT a.library_id,a.id,t.id,'user',1.0,'','accepted',?
FROM photo_asset a JOIN photo_tag t ON t.library_id=a.library_id
WHERE a.id=? AND a.library_id=? AND t.id=?
ON CONFLICT(asset_id,tag_id,assignment_source) DO UPDATE SET review_state='accepted',removed_at=NULL`, createdAt, assetID, libraryID, tagID)
		if err != nil {
			return fmt.Errorf("photo library: assign folder default tag: %w", err)
		}
	}
	return nil
}

func (r *SQLRepository) ListAssets(ctx context.Context, ownerKey, libraryID string, limit int, cursor string) ([]Asset, string, error) {
	return r.listAssets(ctx, ownerKey, libraryID, "", "newest", limit, cursor)
}

func (r *SQLRepository) SearchAssets(ctx context.Context, ownerKey, libraryID, search string, limit int, cursor string) ([]Asset, string, error) {
	return r.SearchAssetsSorted(ctx, ownerKey, libraryID, search, "newest", AssetReviewFilter{}, StructuralAssetFilter{}, "active", limit, cursor)
}

func (r *SQLRepository) SearchAssetsSorted(ctx context.Context, ownerKey, libraryID, search, sort string, reviewFilter AssetReviewFilter, structural StructuralAssetFilter, state string, limit int, cursor string) ([]Asset, string, error) {
	search = norm.NFC.String(strings.TrimSpace(search))
	if utf8.RuneCountInString(search) > maxSearchQueryRunes {
		return nil, "", ErrInvalid
	}
	if err := validateAssetReviewFilter(reviewFilter); err != nil {
		return nil, "", err
	}
	structural, err := normalizeStructuralAssetFilter(structural)
	if err != nil {
		return nil, "", err
	}
	state, err = normalizeAssetViewState(state)
	if err != nil {
		return nil, "", err
	}
	return r.listAssetsInAlbum(ctx, ownerKey, libraryID, "", search, sort, reviewFilter, structural, state, limit, cursor)
}

func (r *SQLRepository) ListAlbumAssetsSorted(ctx context.Context, ownerKey, libraryID, albumID, search, sort string, reviewFilter AssetReviewFilter, structural StructuralAssetFilter, state string, limit int, cursor string) ([]Asset, string, error) {
	if strings.TrimSpace(ownerKey) == "" || libraryID == "" || albumID == "" {
		return nil, "", ErrInvalid
	}
	search = norm.NFC.String(strings.TrimSpace(search))
	if utf8.RuneCountInString(search) > maxSearchQueryRunes {
		return nil, "", ErrInvalid
	}
	if err := validateAssetReviewFilter(reviewFilter); err != nil {
		return nil, "", err
	}
	structural, err := normalizeStructuralAssetFilter(structural)
	if err != nil {
		return nil, "", err
	}
	state, err = normalizeAssetViewState(state)
	if err != nil {
		return nil, "", err
	}
	if err := r.requireOwnedAlbum(ctx, ownerKey, libraryID, albumID); err != nil {
		return nil, "", err
	}
	return r.listAssetsInAlbum(ctx, ownerKey, libraryID, albumID, search, sort, reviewFilter, structural, state, limit, cursor)
}

func (r *SQLRepository) CreateImportRun(ctx context.Context, ownerKey, libraryID, folderID string) (ImportRun, error) {
	folder, err := r.GetSourceFolder(ctx, ownerKey, libraryID, folderID)
	if err != nil {
		return ImportRun{}, err
	}
	settingsJSON, err := json.Marshal(folder.Settings)
	if err != nil {
		return ImportRun{}, fmt.Errorf("photo library: encode import settings snapshot: %w", err)
	}
	now := time.Now().UTC()
	lease := newImportRunLease(uuid.NewString(), now)
	run := ImportRun{
		ID: uuid.NewString(), LibraryID: libraryID, FolderID: folderID,
		FolderLabel: folder.Label, Status: "preparing", CreatedAt: now, UpdatedAt: now,
	}
	lease.RunID = run.ID
	run.LeaseToken = lease.LeaseToken
	run.LeaseExpiresAt = &lease.LeaseExpiresAt
	_, err = r.db.ExecContext(ctx, `INSERT INTO photo_import_run(id,library_id,source_folder_id,source_folder_label,status,settings_snapshot_json,lease_token,lease_expires_at,created_at,updated_at)
SELECT ?,f.library_id,f.id,?,'preparing',?,?,?,?,? FROM photo_source_folder f
JOIN photo_library l ON l.id=f.library_id WHERE f.id=? AND f.library_id=? AND l.owner_key=?`,
		run.ID, folder.Label, string(settingsJSON), lease.LeaseToken, lease.LeaseExpiresAt.UTC().Format(timestampFormat), now.Format(timestampFormat), now.Format(timestampFormat), folderID, libraryID, ownerKey)
	if err != nil {
		return ImportRun{}, fmt.Errorf("photo library: create import run: %w", err)
	}
	var inserted int
	if err := r.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM photo_import_run WHERE id=? AND library_id=?`, run.ID, libraryID).Scan(&inserted); err != nil || inserted == 0 {
		if err != nil {
			return ImportRun{}, fmt.Errorf("photo library: verify created import run: %w", err)
		}
		return ImportRun{}, ErrNotFound
	}
	return run, nil
}

func (r *SQLRepository) StartImportRun(ctx context.Context, ownerKey, libraryID, runID, leaseToken string) (ImportRunLease, error) {
	if strings.TrimSpace(ownerKey) == "" || libraryID == "" || runID == "" || !validImportRunLease(leaseToken) {
		return ImportRunLease{}, ErrInvalid
	}
	now := time.Now().UTC()
	expires := now.Add(importRunLeaseDuration)
	result, err := r.db.ExecContext(ctx, `UPDATE photo_import_run SET status='running',lease_expires_at=?,updated_at=?
WHERE id=? AND library_id=? AND status='preparing' AND lease_token=? AND lease_expires_at>?
AND EXISTS (SELECT 1 FROM photo_library WHERE id=? AND owner_key=?)`,
		expires.Format(timestampFormat), now.Format(timestampFormat), runID, libraryID, leaseToken, now.Format(timestampFormat), libraryID, ownerKey)
	if err != nil {
		return ImportRunLease{}, fmt.Errorf("photo library: start import run: %w", err)
	}
	count, err := result.RowsAffected()
	if err != nil {
		return ImportRunLease{}, fmt.Errorf("photo library: inspect started import run: %w", err)
	}
	if count == 0 {
		return ImportRunLease{}, r.importRunClaimError(ctx, ownerKey, libraryID, runID)
	}
	return ImportRunLease{RunID: runID, LeaseToken: leaseToken, LeaseExpiresAt: expires}, nil
}

// VerifyImportRunCandidates compares one bounded slice of a reselected browser
// manifest with the durable run. The caller also supplies the total so every
// slice can reject additions or removals before a run is reopened.
func (r *SQLRepository) VerifyImportRunCandidates(ctx context.Context, ownerKey, libraryID, runID string, total int, candidates []ImportCandidate) error {
	if strings.TrimSpace(ownerKey) == "" || libraryID == "" || runID == "" || total < 1 || len(candidates) == 0 || len(candidates) > maxImportCheckpointCandidates {
		return ErrInvalid
	}
	var count int
	err := r.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM photo_import_run_item i
JOIN photo_import_run r ON r.id=i.run_id AND r.library_id=i.library_id
JOIN photo_library l ON l.id=r.library_id
WHERE i.run_id=? AND i.library_id=? AND l.owner_key=?`, runID, libraryID, ownerKey).Scan(&count)
	if err != nil {
		return fmt.Errorf("photo library: count import run manifest: %w", err)
	}
	if count != total {
		return ErrInvalid
	}
	seen := make(map[string]struct{}, len(candidates))
	for _, candidate := range candidates {
		path, pathErr := NormalizeRelativePath(candidate.RelativePath)
		if pathErr != nil || path != candidate.RelativePath || candidate.SizeBytes <= 0 || candidate.SizeBytes > maxImportManifestFileBytes {
			return ErrInvalid
		}
		if _, ok := seen[path]; ok {
			return ErrInvalid
		}
		seen[path] = struct{}{}
		modifiedAt := ""
		if !candidate.SourceModifiedAt.IsZero() {
			modifiedAt = candidate.SourceModifiedAt.UTC().Format(timestampFormat)
		}
		var size int64
		var storedModifiedAt, storedSHA string
		err := r.db.QueryRowContext(ctx, `SELECT i.size_bytes,i.source_modified_at,i.sha256 FROM photo_import_run_item i
JOIN photo_library l ON l.id=i.library_id
WHERE i.run_id=? AND i.library_id=? AND i.relative_path=? AND l.owner_key=?`, runID, libraryID, path, ownerKey).Scan(&size, &storedModifiedAt, &storedSHA)
		if errors.Is(err, sql.ErrNoRows) || (err == nil && (size != candidate.SizeBytes || storedModifiedAt != modifiedAt || storedSHA != candidate.SHA256)) {
			return ErrInvalid
		}
		if err != nil {
			return fmt.Errorf("photo library: verify import manifest item: %w", err)
		}
	}
	return nil
}

func (r *SQLRepository) ResumeImportRun(ctx context.Context, ownerKey, libraryID, runID string) (ImportRunLease, error) {
	return r.resumeImportRun(ctx, ownerKey, libraryID, runID, "")
}

func (r *SQLRepository) ResumeImportRunItem(ctx context.Context, ownerKey, libraryID, runID, relativePath string) (ImportRunLease, error) {
	path, err := NormalizeRelativePath(relativePath)
	if err != nil || path != relativePath {
		return ImportRunLease{}, ErrInvalid
	}
	return r.resumeImportRun(ctx, ownerKey, libraryID, runID, path)
}

func (r *SQLRepository) resumeImportRun(ctx context.Context, ownerKey, libraryID, runID, relativePath string) (ImportRunLease, error) {
	if strings.TrimSpace(ownerKey) == "" || libraryID == "" || runID == "" {
		return ImportRunLease{}, ErrInvalid
	}
	transactor, ok := r.db.(sqlTransactor)
	if !ok {
		return ImportRunLease{}, errors.New("photo library: database does not support transactions")
	}
	tx, err := transactor.BeginTx(ctx, nil)
	if err != nil {
		return ImportRunLease{}, fmt.Errorf("photo library: begin import resume: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	now := time.Now().UTC()
	if relativePath != "" {
		var retryable int
		err := tx.QueryRowContext(ctx, `SELECT 1 FROM photo_import_run_item i
JOIN photo_import_run r ON r.id=i.run_id AND r.library_id=i.library_id
JOIN photo_source_folder f ON f.id=r.source_folder_id AND f.library_id=r.library_id
JOIN photo_library l ON l.id=r.library_id
WHERE i.run_id=? AND i.library_id=? AND i.relative_path=? AND i.state='failed'
AND (i.outcome_code='' OR i.outcome_code='upload_failed') AND f.removed_at IS NULL AND l.owner_key=?`, runID, libraryID, relativePath, ownerKey).Scan(&retryable)
		if errors.Is(err, sql.ErrNoRows) {
			return ImportRunLease{}, ErrNotFound
		}
		if err != nil {
			return ImportRunLease{}, fmt.Errorf("photo library: verify failed item for repair: %w", err)
		}
	}
	lease := newImportRunLease(runID, now)
	result, err := tx.ExecContext(ctx, `UPDATE photo_import_run SET status='running',lease_token=?,lease_expires_at=?,updated_at=?
WHERE id=? AND library_id=? AND (
  status IN ('failed','cancelled') OR
  (status IN ('preparing','running') AND (lease_expires_at='' OR lease_expires_at<=?))
)
AND EXISTS (SELECT 1 FROM photo_library WHERE id=? AND owner_key=?)`, lease.LeaseToken, lease.LeaseExpiresAt.Format(timestampFormat), now.Format(timestampFormat), runID, libraryID, now.Format(timestampFormat), libraryID, ownerKey)
	if err != nil {
		return ImportRunLease{}, fmt.Errorf("photo library: reopen import run: %w", err)
	}
	count, err := result.RowsAffected()
	if err != nil {
		return ImportRunLease{}, fmt.Errorf("photo library: inspect resumed import run: %w", err)
	}
	if count == 0 {
		return ImportRunLease{}, importRunClaimErrorOn(ctx, tx, ownerKey, libraryID, runID)
	}
	if relativePath == "" {
		if _, err := tx.ExecContext(ctx, `UPDATE photo_import_run_item SET state='pending',outcome_code='',error_text='',updated_at=?
		WHERE run_id=? AND library_id=? AND state='failed'`, now.Format(timestampFormat), runID, libraryID); err != nil {
			return ImportRunLease{}, fmt.Errorf("photo library: reset failed import items: %w", err)
		}
	} else {
		if _, err := tx.ExecContext(ctx, `UPDATE photo_import_run_item SET state='pending',outcome_code='',error_text='',updated_at=?
		WHERE run_id=? AND library_id=? AND relative_path=? AND state='failed'`, now.Format(timestampFormat), runID, libraryID, relativePath); err != nil {
			return ImportRunLease{}, fmt.Errorf("photo library: reset selected import item: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return ImportRunLease{}, err
	}
	return lease, nil
}

func (r *SQLRepository) importRunClaimError(ctx context.Context, ownerKey, libraryID, runID string) error {
	return importRunClaimErrorOn(ctx, r.db, ownerKey, libraryID, runID)
}

func importRunClaimErrorOn(ctx context.Context, db SQLExecutor, ownerKey, libraryID, runID string) error {
	var owned int
	err := db.QueryRowContext(ctx, `SELECT 1 FROM photo_import_run r JOIN photo_library l ON l.id=r.library_id
WHERE r.id=? AND r.library_id=? AND l.owner_key=?`, runID, libraryID, ownerKey).Scan(&owned)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("photo library: verify import run claim: %w", err)
	}
	return ErrLeaseConflict
}

func (r *SQLRepository) HeartbeatImportRun(ctx context.Context, ownerKey, libraryID, runID, leaseToken string) (time.Time, error) {
	if strings.TrimSpace(ownerKey) == "" || libraryID == "" || runID == "" || !validImportRunLease(leaseToken) {
		return time.Time{}, ErrInvalid
	}
	now := time.Now().UTC()
	expires := now.Add(importRunLeaseDuration)
	result, err := r.db.ExecContext(ctx, `UPDATE photo_import_run SET lease_expires_at=?,updated_at=?
WHERE id=? AND library_id=? AND status IN ('preparing','running','completed') AND lease_token=? AND lease_expires_at>?
AND EXISTS (SELECT 1 FROM photo_library WHERE id=? AND owner_key=?)`,
		expires.Format(timestampFormat), now.Format(timestampFormat), runID, libraryID, leaseToken, now.Format(timestampFormat), libraryID, ownerKey)
	if err != nil {
		return time.Time{}, fmt.Errorf("photo library: heartbeat import run: %w", err)
	}
	count, err := result.RowsAffected()
	if err != nil {
		return time.Time{}, fmt.Errorf("photo library: inspect import run heartbeat: %w", err)
	}
	if count == 0 {
		return time.Time{}, r.importRunClaimError(ctx, ownerKey, libraryID, runID)
	}
	return expires, nil
}

// ClaimImportCategoryRun acquires the same per-run fencing lease for retries
// on a completed import. It leaves the terminal import status unchanged.
func (r *SQLRepository) ClaimImportCategoryRun(ctx context.Context, ownerKey, libraryID, runID string) (ImportRunLease, error) {
	if strings.TrimSpace(ownerKey) == "" || libraryID == "" || runID == "" {
		return ImportRunLease{}, ErrInvalid
	}
	now := time.Now().UTC()
	lease := newImportRunLease(runID, now)
	result, err := r.db.ExecContext(ctx, `UPDATE photo_import_run SET lease_token=?,lease_expires_at=?,updated_at=?
WHERE id=? AND library_id=? AND status='completed' AND (lease_expires_at='' OR lease_expires_at<=?)
AND EXISTS (SELECT 1 FROM photo_import_category_task t WHERE t.run_id=photo_import_run.id AND t.library_id=photo_import_run.library_id AND t.state IN ('pending','running','failed'))
AND EXISTS (SELECT 1 FROM photo_library WHERE id=? AND owner_key=?)`,
		lease.LeaseToken, lease.LeaseExpiresAt.Format(timestampFormat), now.Format(timestampFormat), runID, libraryID, now.Format(timestampFormat), libraryID, ownerKey)
	if err != nil {
		return ImportRunLease{}, fmt.Errorf("photo library: claim import category retry: %w", err)
	}
	count, err := result.RowsAffected()
	if err != nil {
		return ImportRunLease{}, fmt.Errorf("photo library: inspect import category claim: %w", err)
	}
	if count == 0 {
		return ImportRunLease{}, r.importRunClaimError(ctx, ownerKey, libraryID, runID)
	}
	return lease, nil
}

func (r *SQLRepository) ListImportRuns(ctx context.Context, ownerKey, libraryID string) ([]ImportRun, error) {
	if strings.TrimSpace(ownerKey) == "" || strings.TrimSpace(libraryID) == "" {
		return nil, ErrInvalid
	}
	rows, err := r.db.QueryContext(ctx, `SELECT r.id,r.library_id,r.source_folder_id,r.source_folder_label,
CASE WHEN r.status IN ('preparing','running') AND (r.lease_expires_at='' OR r.lease_expires_at<=?) THEN 'interrupted' ELSE r.status END,
r.settings_snapshot_json,
COUNT(i.relative_path),COALESCE(SUM(CASE WHEN i.state='imported' THEN 1 ELSE 0 END),0),
COALESCE(SUM(CASE WHEN i.state='skipped' THEN 1 ELSE 0 END),0),
COALESCE(SUM(CASE WHEN i.outcome_code IN ('unsupported_media','unsupported_format') THEN 1 ELSE 0 END),0),
COALESCE(SUM(CASE WHEN i.outcome_code='duplicate_linked' THEN 1 ELSE 0 END),0),
COALESCE(SUM(CASE WHEN i.state='failed' THEN 1 ELSE 0 END),0),
COALESCE(SUM(CASE WHEN i.state='failed' AND (i.outcome_code='' OR i.outcome_code='upload_failed') THEN 1 ELSE 0 END),0),
COALESCE(SUM(CASE WHEN i.state='pending' THEN 1 ELSE 0 END),0),r.created_at,r.updated_at
FROM photo_import_run r JOIN photo_library l ON l.id=r.library_id
LEFT JOIN photo_import_run_item i ON i.run_id=r.id AND i.library_id=r.library_id
WHERE l.owner_key=? AND l.id=?
GROUP BY r.id ORDER BY r.created_at DESC,r.id DESC LIMIT 50`, time.Now().UTC().Format(timestampFormat), ownerKey, libraryID)
	if err != nil {
		return nil, fmt.Errorf("photo library: list import runs: %w", err)
	}
	defer rows.Close()
	result := make([]ImportRun, 0)
	for rows.Next() {
		var run ImportRun
		var createdAt, updatedAt, settingsJSON string
		if err := rows.Scan(&run.ID, &run.LibraryID, &run.FolderID, &run.FolderLabel, &run.Status, &settingsJSON, &run.Total,
			&run.Imported, &run.Skipped, &run.Unsupported, &run.Duplicates, &run.Failed, &run.Retryable, &run.Pending, &createdAt, &updatedAt); err != nil {
			return nil, fmt.Errorf("photo library: scan import run: %w", err)
		}
		if run.Settings, err = decodeFolderSettings(settingsJSON); err != nil {
			return nil, fmt.Errorf("photo library: decode import run settings: %w", err)
		}
		run.CreatedAt, err = time.Parse(timestampFormat, createdAt)
		if err != nil {
			return nil, fmt.Errorf("photo library: parse import run creation time: %w", err)
		}
		run.UpdatedAt, err = time.Parse(timestampFormat, updatedAt)
		if err != nil {
			return nil, fmt.Errorf("photo library: parse import run update time: %w", err)
		}
		result = append(result, run)
	}
	return result, rows.Err()
}

func (r *SQLRepository) GetImportRun(ctx context.Context, ownerKey, libraryID, runID string) (ImportRun, error) {
	if strings.TrimSpace(ownerKey) == "" || libraryID == "" || runID == "" {
		return ImportRun{}, ErrInvalid
	}
	now := time.Now().UTC().Format(timestampFormat)
	var run ImportRun
	var createdAt, updatedAt, settingsJSON string
	err := r.db.QueryRowContext(ctx, `SELECT r.id,r.library_id,r.source_folder_id,r.source_folder_label,
CASE WHEN r.status IN ('preparing','running') AND (r.lease_expires_at='' OR r.lease_expires_at<=?) THEN 'interrupted' ELSE r.status END,
r.settings_snapshot_json,
COUNT(i.relative_path),COALESCE(SUM(CASE WHEN i.state='imported' THEN 1 ELSE 0 END),0),
COALESCE(SUM(CASE WHEN i.state='skipped' THEN 1 ELSE 0 END),0),
COALESCE(SUM(CASE WHEN i.outcome_code IN ('unsupported_media','unsupported_format') THEN 1 ELSE 0 END),0),
COALESCE(SUM(CASE WHEN i.outcome_code='duplicate_linked' THEN 1 ELSE 0 END),0),
COALESCE(SUM(CASE WHEN i.state='failed' THEN 1 ELSE 0 END),0),
COALESCE(SUM(CASE WHEN i.state='failed' AND (i.outcome_code='' OR i.outcome_code='upload_failed') THEN 1 ELSE 0 END),0),
COALESCE(SUM(CASE WHEN i.state='pending' THEN 1 ELSE 0 END),0),r.created_at,r.updated_at
FROM photo_import_run r JOIN photo_library l ON l.id=r.library_id
LEFT JOIN photo_import_run_item i ON i.run_id=r.id AND i.library_id=r.library_id
WHERE l.owner_key=? AND l.id=? AND r.id=? GROUP BY r.id`, now, ownerKey, libraryID, runID).Scan(
		&run.ID, &run.LibraryID, &run.FolderID, &run.FolderLabel, &run.Status, &settingsJSON, &run.Total,
		&run.Imported, &run.Skipped, &run.Unsupported, &run.Duplicates, &run.Failed, &run.Retryable, &run.Pending, &createdAt, &updatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return ImportRun{}, ErrNotFound
	}
	if err != nil {
		return ImportRun{}, fmt.Errorf("photo library: get import run: %w", err)
	}
	if run.Settings, err = decodeFolderSettings(settingsJSON); err != nil {
		return ImportRun{}, fmt.Errorf("photo library: decode import run settings: %w", err)
	}
	run.CreatedAt, err = time.Parse(timestampFormat, createdAt)
	if err != nil {
		return ImportRun{}, fmt.Errorf("photo library: parse import run creation time: %w", err)
	}
	run.UpdatedAt, err = time.Parse(timestampFormat, updatedAt)
	if err != nil {
		return ImportRun{}, fmt.Errorf("photo library: parse import run update time: %w", err)
	}
	return run, nil
}

func (r *SQLRepository) ListImportRunItems(ctx context.Context, ownerKey, libraryID, runID string, limit int, cursor string) ([]ImportRunItem, string, error) {
	if strings.TrimSpace(ownerKey) == "" || libraryID == "" || runID == "" {
		return nil, "", ErrInvalid
	}
	if limit <= 0 {
		limit = 50
	}
	if limit > maxPageSize {
		limit = maxPageSize
	}
	var owned int
	err := r.db.QueryRowContext(ctx, `SELECT 1 FROM photo_import_run r
JOIN photo_library l ON l.id=r.library_id
WHERE r.id=? AND r.library_id=? AND l.owner_key=?`, runID, libraryID, ownerKey).Scan(&owned)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, "", ErrNotFound
	}
	if err != nil {
		return nil, "", fmt.Errorf("photo library: verify import run owner: %w", err)
	}
	anchor := ""
	if cursor != "" {
		if len(cursor) > 2048 {
			return nil, "", ErrInvalidCursor
		}
		decoded, err := base64.RawURLEncoding.DecodeString(cursor)
		if err != nil || len(decoded) == 0 {
			return nil, "", ErrInvalidCursor
		}
		anchor = string(decoded)
		path, err := NormalizeRelativePath(anchor)
		if err != nil || path != anchor {
			return nil, "", ErrInvalidCursor
		}
	}
	rows, err := r.db.QueryContext(ctx, `SELECT i.relative_path,i.size_bytes,i.state,i.outcome_code,i.error_text,
COALESCE(t.asset_id,''),COALESCE(a.blob_ref,''),COALESCE(t.state,'not_requested'),COALESCE(t.error_text,''),i.updated_at
FROM photo_import_run_item i JOIN photo_library l ON l.id=i.library_id
LEFT JOIN photo_import_category_task t ON t.run_id=i.run_id AND t.library_id=i.library_id AND t.relative_path=i.relative_path
LEFT JOIN photo_asset a ON a.id=t.asset_id AND a.library_id=t.library_id
WHERE i.run_id=? AND i.library_id=? AND l.owner_key=? AND i.relative_path>?
ORDER BY i.relative_path LIMIT ?`, runID, libraryID, ownerKey, anchor, limit+1)
	if err != nil {
		return nil, "", fmt.Errorf("photo library: list import run items: %w", err)
	}
	defer rows.Close()
	result := make([]ImportRunItem, 0, limit+1)
	for rows.Next() {
		var item ImportRunItem
		var updatedAt string
		if err := rows.Scan(&item.RelativePath, &item.SizeBytes, &item.State, &item.OutcomeCode, &item.Error, &item.AssetID, &item.BlobRef, &item.CategoryState, &item.CategoryError, &updatedAt); err != nil {
			return nil, "", fmt.Errorf("photo library: scan import run item: %w", err)
		}
		item.UpdatedAt, err = time.Parse(timestampFormat, updatedAt)
		if err != nil {
			return nil, "", fmt.Errorf("photo library: parse import item update time: %w", err)
		}
		result = append(result, item)
	}
	if err := rows.Err(); err != nil {
		return nil, "", err
	}
	next := ""
	if len(result) > limit {
		result = result[:limit]
		next = base64.RawURLEncoding.EncodeToString([]byte(result[len(result)-1].RelativePath))
	}
	return result, next, nil
}

type importRepairCursor struct {
	UpdatedAt    string `json:"updated_at"`
	RunID        string `json:"run_id"`
	RelativePath string `json:"relative_path"`
	Kind         string `json:"kind"`
}

func (r *SQLRepository) ListImportRepairQueue(ctx context.Context, ownerKey, libraryID string, limit int, cursor string) ([]ImportRepairItem, string, error) {
	if strings.TrimSpace(ownerKey) == "" || libraryID == "" {
		return nil, "", ErrInvalid
	}
	if limit <= 0 {
		limit = 50
	}
	if limit > maxPageSize {
		limit = maxPageSize
	}
	var anchor importRepairCursor
	if cursor != "" {
		if len(cursor) > 2048 {
			return nil, "", ErrInvalidCursor
		}
		decoded, err := base64.RawURLEncoding.DecodeString(cursor)
		if err != nil || json.Unmarshal(decoded, &anchor) != nil || anchor.RunID == "" || anchor.RelativePath == "" || (anchor.Kind != "import" && anchor.Kind != "category") {
			return nil, "", ErrInvalidCursor
		}
		path, err := NormalizeRelativePath(anchor.RelativePath)
		if err != nil || path != anchor.RelativePath {
			return nil, "", ErrInvalidCursor
		}
		if _, err := time.Parse(timestampFormat, anchor.UpdatedAt); err != nil {
			return nil, "", ErrInvalidCursor
		}
	}
	now := time.Now().UTC().Format(timestampFormat)
	query := `SELECT * FROM (
SELECT 'import' AS kind,r.id AS run_id,
CASE WHEN r.status IN ('preparing','running') AND (r.lease_expires_at='' OR r.lease_expires_at<=?) THEN 'interrupted' ELSE r.status END AS run_status,
r.source_folder_id,r.source_folder_label,CASE WHEN COALESCE(f.removed_at,'')<>'' THEN 1 ELSE 0 END AS folder_removed,
i.relative_path,i.size_bytes,i.outcome_code,i.error_text,
CASE WHEN COALESCE(f.removed_at,'')='' AND (i.outcome_code='' OR i.outcome_code='upload_failed') AND (r.status IN ('failed','cancelled') OR (r.status IN ('preparing','running') AND (r.lease_expires_at='' OR r.lease_expires_at<=?))) THEN 1 ELSE 0 END AS can_retry,
'' AS asset_id,'' AS blob_ref,'' AS category_state,i.updated_at
FROM photo_import_run_item i
JOIN photo_import_run r ON r.id=i.run_id AND r.library_id=i.library_id
JOIN photo_library l ON l.id=r.library_id
LEFT JOIN photo_source_folder f ON f.id=r.source_folder_id AND f.library_id=r.library_id
WHERE l.owner_key=? AND l.id=? AND i.state='failed'
UNION ALL
SELECT 'category' AS kind,r.id AS run_id,r.status AS run_status,
r.source_folder_id,r.source_folder_label,CASE WHEN COALESCE(f.removed_at,'')<>'' THEN 1 ELSE 0 END AS folder_removed,
t.relative_path,i.size_bytes,'' AS outcome_code,t.error_text,
CASE WHEN r.status='completed' AND (r.lease_expires_at='' OR r.lease_expires_at<=?) THEN 1 ELSE 0 END AS can_retry,
t.asset_id,COALESCE(a.blob_ref,''),t.state,t.updated_at
FROM photo_import_category_task t
JOIN photo_import_run r ON r.id=t.run_id AND r.library_id=t.library_id
JOIN photo_import_run_item i ON i.run_id=t.run_id AND i.library_id=t.library_id AND i.relative_path=t.relative_path AND i.state='imported'
JOIN photo_library l ON l.id=r.library_id
LEFT JOIN photo_source_folder f ON f.id=r.source_folder_id AND f.library_id=r.library_id
LEFT JOIN photo_asset a ON a.id=t.asset_id AND a.library_id=t.library_id
WHERE l.owner_key=? AND l.id=? AND r.status='completed' AND t.state IN ('pending','running','failed')
) AS repair_items`
	args := []any{now, now, ownerKey, libraryID, now, ownerKey, libraryID}
	if cursor != "" {
		query += ` WHERE (updated_at<? OR (updated_at=? AND (run_id<? OR (run_id=? AND (relative_path>? OR (relative_path=? AND kind>?))))))`
		args = append(args, anchor.UpdatedAt, anchor.UpdatedAt, anchor.RunID, anchor.RunID, anchor.RelativePath, anchor.RelativePath, anchor.Kind)
	}
	query += ` ORDER BY updated_at DESC,run_id DESC,relative_path,kind LIMIT ?`
	args = append(args, limit+1)
	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, "", fmt.Errorf("photo library: list import repair queue: %w", err)
	}
	defer rows.Close()
	items := make([]ImportRepairItem, 0, limit+1)
	for rows.Next() {
		var item ImportRepairItem
		var removed int
		var updatedAt string
		var canRetry int
		if err := rows.Scan(&item.Kind, &item.RunID, &item.RunStatus, &item.SourceFolderID, &item.SourceFolderLabel, &removed,
			&item.RelativePath, &item.SizeBytes, &item.OutcomeCode, &item.Error, &canRetry, &item.AssetID, &item.BlobRef, &item.CategoryState, &updatedAt); err != nil {
			return nil, "", fmt.Errorf("photo library: scan import repair item: %w", err)
		}
		item.SourceFolderRemoved = removed != 0
		item.CanRetry = canRetry != 0 && (item.Kind != "category" || (item.AssetID != "" && item.BlobRef != ""))
		item.UpdatedAt, err = time.Parse(timestampFormat, updatedAt)
		if err != nil {
			return nil, "", fmt.Errorf("photo library: parse import repair update time: %w", err)
		}
		item.CanRetry = !item.SourceFolderRemoved &&
			(item.OutcomeCode == "" || item.OutcomeCode == "upload_failed") &&
			(item.RunStatus == "failed" || item.RunStatus == "cancelled" || item.RunStatus == "interrupted")
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, "", err
	}
	next := ""
	if len(items) > limit {
		items = items[:limit]
		last := items[len(items)-1]
		encoded, err := json.Marshal(importRepairCursor{UpdatedAt: last.UpdatedAt.UTC().Format(timestampFormat), RunID: last.RunID, RelativePath: last.RelativePath, Kind: last.Kind})
		if err != nil {
			return nil, "", fmt.Errorf("photo library: encode import repair cursor: %w", err)
		}
		next = base64.RawURLEncoding.EncodeToString(encoded)
	}
	return items, next, nil
}

func (r *SQLRepository) UpdateImportCategoryTasks(ctx context.Context, ownerKey, libraryID, runID, leaseToken string, updates []ImportCategoryTaskUpdate) error {
	if strings.TrimSpace(ownerKey) == "" || libraryID == "" || runID == "" || !validImportRunLease(leaseToken) || len(updates) == 0 || len(updates) > maxImportCheckpointCandidates {
		return ErrInvalid
	}
	transactor, ok := r.db.(sqlTransactor)
	if !ok {
		return errors.New("photo library: database does not support transactions")
	}
	tx, err := transactor.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("photo library: begin category task update: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	now := time.Now().UTC().Format(timestampFormat)
	var owned int
	if err := tx.QueryRowContext(ctx, `SELECT 1 FROM photo_import_run r JOIN photo_library l ON l.id=r.library_id
WHERE r.id=? AND r.library_id=? AND l.owner_key=? AND r.status IN ('running','completed') AND r.lease_token=? AND r.lease_expires_at>?`, runID, libraryID, ownerKey, leaseToken, now).Scan(&owned); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return importRunClaimErrorOn(ctx, tx, ownerKey, libraryID, runID)
		}
		return fmt.Errorf("photo library: verify category task owner: %w", err)
	}
	seen := make(map[string]struct{}, len(updates))
	stateOutcome := ""
	for _, update := range updates {
		path, err := NormalizeRelativePath(update.RelativePath)
		if err != nil || path != update.RelativePath || (update.State != "pending" && update.State != "running" && update.State != "completed" && update.State != "failed") {
			return ErrInvalid
		}
		if _, ok := seen[path]; ok {
			return ErrInvalid
		}
		seen[path] = struct{}{}
		if stateOutcome == "" {
			stateOutcome = update.State
		} else if stateOutcome != update.State {
			stateOutcome = "mixed"
		}
		errorText := update.Error
		if utf8.RuneCountInString(errorText) > 1000 {
			errorText = string([]rune(errorText)[:1000])
		}
		result, err := tx.ExecContext(ctx, `UPDATE photo_import_category_task SET state=?,error_text=?,updated_at=?
		WHERE run_id=? AND library_id=? AND relative_path=? AND EXISTS (
  SELECT 1 FROM photo_import_run r WHERE r.id=? AND r.library_id=? AND r.lease_token=? AND r.lease_expires_at>? AND r.status IN ('running','completed')
)`, update.State, errorText, now, runID, libraryID, path, runID, libraryID, leaseToken, now)
		if err != nil {
			return fmt.Errorf("photo library: update category task: %w", err)
		}
		count, err := result.RowsAffected()
		if err != nil {
			return fmt.Errorf("photo library: inspect category task update: %w", err)
		}
		if count == 0 {
			return ErrNotFound
		}
	}
	if err := recordLibraryAudit(ctx, tx, libraryID, "category_tasks_updated", runID, "", len(updates), stateOutcome); err != nil {
		return err
	}
	return tx.Commit()
}

func (r *SQLRepository) AppendImportRunCandidates(ctx context.Context, ownerKey, libraryID, runID, leaseToken string, candidates []ImportCandidate) error {
	if strings.TrimSpace(ownerKey) == "" || strings.TrimSpace(libraryID) == "" || strings.TrimSpace(runID) == "" || !validImportRunLease(leaseToken) || len(candidates) == 0 || len(candidates) > maxImportCheckpointCandidates {
		return ErrInvalid
	}
	transactor, ok := r.db.(sqlTransactor)
	if !ok {
		return errors.New("photo library: database does not support transactions")
	}
	tx, err := transactor.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("photo library: begin import manifest append: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	var status string
	now := time.Now().UTC().Format(timestampFormat)
	err = tx.QueryRowContext(ctx, `SELECT r.status FROM photo_import_run r JOIN photo_library l ON l.id=r.library_id
WHERE r.id=? AND r.library_id=? AND l.owner_key=? AND r.lease_token=? AND r.lease_expires_at>?`, runID, libraryID, ownerKey, leaseToken, now).Scan(&status)
	if errors.Is(err, sql.ErrNoRows) {
		return importRunClaimErrorOn(ctx, tx, ownerKey, libraryID, runID)
	}
	if err != nil {
		return fmt.Errorf("photo library: verify import run: %w", err)
	}
	if status != "preparing" {
		return ErrInvalid
	}
	seen := make(map[string]struct{}, len(candidates))
	for _, candidate := range candidates {
		path, err := NormalizeRelativePath(candidate.RelativePath)
		if err != nil || path != candidate.RelativePath || candidate.SizeBytes <= 0 || candidate.SizeBytes > maxImportManifestFileBytes {
			return ErrInvalid
		}
		if candidate.SHA256 != "" && (len(candidate.SHA256) != 64 || !isLowerHex(candidate.SHA256)) {
			return ErrInvalid
		}
		if _, exists := seen[path]; exists {
			return ErrInvalid
		}
		seen[path] = struct{}{}
		modifiedAt := ""
		if !candidate.SourceModifiedAt.IsZero() {
			modifiedAt = candidate.SourceModifiedAt.UTC().Format(timestampFormat)
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO photo_import_run_item(run_id,library_id,relative_path,size_bytes,source_modified_at,sha256,state,outcome_code,error_text,created_at,updated_at)
VALUES(?,?,?,?,?,?,'pending','','',?,?) ON CONFLICT(run_id,relative_path) DO NOTHING`,
			runID, libraryID, path, candidate.SizeBytes, modifiedAt, candidate.SHA256, time.Now().UTC().Format(timestampFormat), time.Now().UTC().Format(timestampFormat))
		if err != nil {
			return fmt.Errorf("photo library: append import manifest item: %w", err)
		}
		var storedSize int64
		var storedModifiedAt, storedSHA string
		if err := tx.QueryRowContext(ctx, `SELECT size_bytes,source_modified_at,sha256 FROM photo_import_run_item
WHERE run_id=? AND relative_path=?`, runID, path).Scan(&storedSize, &storedModifiedAt, &storedSHA); err != nil {
			return fmt.Errorf("photo library: verify import manifest item: %w", err)
		}
		if storedSize != candidate.SizeBytes || storedModifiedAt != modifiedAt || storedSHA != candidate.SHA256 {
			return ErrInvalid
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("photo library: commit import manifest: %w", err)
	}
	return nil
}

func (r *SQLRepository) UpdateImportRunItem(ctx context.Context, ownerKey, libraryID, runID, leaseToken, relativePath, state, errorText string) error {
	return r.UpdateImportRunItems(ctx, ownerKey, libraryID, runID, leaseToken, []ImportRunItemUpdate{{RelativePath: relativePath, State: state, Error: errorText}})
}

func validImportRunOutcome(state, code string) bool {
	if code == "" {
		return true
	}
	switch state {
	case "skipped":
		return code == "unsupported_media" || code == "unsupported_format" || code == "excluded_by_settings"
	case "failed":
		return code == "too_large" || code == "image_dimensions_limit" || code == "invalid_image" || code == "upload_failed"
	case "imported":
		return code == "duplicate_linked"
	default:
		return false
	}
}

func (r *SQLRepository) UpdateImportRunItems(ctx context.Context, ownerKey, libraryID, runID, leaseToken string, updates []ImportRunItemUpdate) error {
	if strings.TrimSpace(ownerKey) == "" || libraryID == "" || runID == "" || !validImportRunLease(leaseToken) || len(updates) == 0 || len(updates) > maxImportCheckpointCandidates {
		return ErrInvalid
	}
	transactor, ok := r.db.(sqlTransactor)
	if !ok {
		return errors.New("photo library: database does not support transactions")
	}
	tx, err := transactor.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("photo library: begin import item update: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	var status string
	now := time.Now().UTC().Format(timestampFormat)
	err = tx.QueryRowContext(ctx, `SELECT r.status FROM photo_import_run r JOIN photo_library l ON l.id=r.library_id
WHERE r.id=? AND r.library_id=? AND l.owner_key=? AND r.lease_token=? AND r.lease_expires_at>?`, runID, libraryID, ownerKey, leaseToken, now).Scan(&status)
	if errors.Is(err, sql.ErrNoRows) {
		return importRunClaimErrorOn(ctx, tx, ownerKey, libraryID, runID)
	}
	if err != nil {
		return fmt.Errorf("photo library: verify import run: %w", err)
	}
	if status != "running" {
		return ErrInvalid
	}
	seen := make(map[string]struct{}, len(updates))
	for _, update := range updates {
		path, err := NormalizeRelativePath(update.RelativePath)
		if err != nil || path != update.RelativePath || (update.State != "pending" && update.State != "imported" && update.State != "skipped" && update.State != "failed") || !validImportRunOutcome(update.State, update.OutcomeCode) {
			return ErrInvalid
		}
		if _, exists := seen[path]; exists {
			return ErrInvalid
		}
		seen[path] = struct{}{}
		errorText := update.Error
		if utf8.RuneCountInString(errorText) > 1000 {
			errorText = string([]rune(errorText)[:1000])
		}
		result, err := tx.ExecContext(ctx, `UPDATE photo_import_run_item
SET state=CASE WHEN state='imported' AND ?='skipped' THEN state ELSE ? END,
    outcome_code=CASE WHEN state='imported' AND ?='skipped' THEN outcome_code ELSE ? END,error_text=?,updated_at=?
WHERE run_id=? AND library_id=? AND relative_path=? AND EXISTS (
  SELECT 1 FROM photo_import_run r WHERE r.id=? AND r.library_id=? AND r.lease_token=? AND r.lease_expires_at>? AND r.status='running'
)`, update.State, update.State, update.State, update.OutcomeCode, errorText, now, runID, libraryID, path, runID, libraryID, leaseToken, now)
		if err != nil {
			return fmt.Errorf("photo library: update import item: %w", err)
		}
		count, err := result.RowsAffected()
		if err != nil {
			return fmt.Errorf("photo library: inspect import item update: %w", err)
		}
		if count == 0 {
			return ErrNotFound
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("photo library: commit import item update: %w", err)
	}
	return nil
}

func (r *SQLRepository) FinishImportRun(ctx context.Context, ownerKey, libraryID, runID, leaseToken, state string) error {
	if strings.TrimSpace(ownerKey) == "" || libraryID == "" || runID == "" || !validImportRunLease(leaseToken) || (state != "completed" && state != "failed" && state != "cancelled") {
		return ErrInvalid
	}
	allowedCurrent := "status IN ('running','completed')"
	completionClause := ""
	if state != "completed" {
		allowedCurrent = "status IN ('preparing','running')"
	} else {
		completionClause = ` AND NOT EXISTS (
  SELECT 1 FROM photo_import_run_item i WHERE i.run_id=photo_import_run.id AND i.library_id=photo_import_run.library_id AND i.state IN ('pending','failed')
)`
	}
	transactor, ok := r.db.(sqlTransactor)
	if !ok {
		return errors.New("photo library: database does not support transactions")
	}
	tx, err := transactor.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("photo library: begin import run finish: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	now := time.Now().UTC()
	result, err := tx.ExecContext(ctx, `UPDATE photo_import_run SET status=?,lease_token='',lease_expires_at='',updated_at=?
WHERE id=? AND library_id=? AND `+allowedCurrent+` AND lease_token=? AND lease_expires_at>?`+completionClause+`
AND EXISTS (SELECT 1 FROM photo_library WHERE id=? AND owner_key=?)`,
		state, now.Format(timestampFormat), runID, libraryID, leaseToken, now.Format(timestampFormat), libraryID, ownerKey)
	if err != nil {
		return fmt.Errorf("photo library: finish import run: %w", err)
	}
	count, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("photo library: inspect import run update: %w", err)
	}
	if count == 0 {
		return importRunClaimErrorOn(ctx, tx, ownerKey, libraryID, runID)
	}
	if err := recordLibraryAudit(ctx, tx, libraryID, "import_run_finished", runID, "", 1, state); err != nil {
		return err
	}
	return tx.Commit()
}

func (r *SQLRepository) listAssets(ctx context.Context, ownerKey, libraryID, search, sort string, limit int, cursor string) ([]Asset, string, error) {
	return r.listAssetsInAlbum(ctx, ownerKey, libraryID, "", search, sort, AssetReviewFilter{}, StructuralAssetFilter{}, "active", limit, cursor)
}

func (r *SQLRepository) listAssetsInAlbum(ctx context.Context, ownerKey, libraryID, albumID, search, sort string, reviewFilter AssetReviewFilter, structural StructuralAssetFilter, state string, limit int, cursor string) ([]Asset, string, error) {
	if strings.TrimSpace(ownerKey) == "" || strings.TrimSpace(libraryID) == "" {
		return nil, "", ErrInvalid
	}
	sort, err := normalizeAssetSort(sort)
	if err != nil {
		return nil, "", err
	}
	state, err = normalizeAssetViewState(state)
	if err != nil {
		return nil, "", err
	}
	if limit <= 0 {
		limit = 50
	}
	if limit > maxPageSize {
		limit = maxPageSize
	}
	filterScope := ""
	if albumID != "" {
		filterScope = "album:" + albumID
	}
	if err := validateAssetReviewFilter(reviewFilter); err != nil {
		return nil, "", err
	}
	structural, err = normalizeStructuralAssetFilter(structural)
	if err != nil {
		return nil, "", err
	}
	filter := assetFilterFingerprint(search, reviewFilterCursorScope(filterScope+"\x00state:"+state+structuralAssetFilterCursorScope(structural), reviewFilter))
	var anchor assetCursor
	if cursor != "" {
		if len(cursor) > 1024 {
			return nil, "", ErrInvalidCursor
		}
		decoded, err := base64.RawURLEncoding.DecodeString(cursor)
		if err != nil || json.Unmarshal(decoded, &anchor) != nil || anchor.ID == "" {
			return nil, "", ErrInvalidCursor
		}
		if !validAssetCursor(anchor, sort, filter) {
			return nil, "", ErrInvalidCursor
		}
	}
	query := `SELECT a.id,a.library_id,a.sha256,a.media_kind,a.media_type,a.format,a.width,a.height,a.exif_orientation,a.size_bytes,a.blob_ref,a.metadata_json,a.imported_at,
COALESCE(json_extract(a.metadata_json,'$.capture_time_utc'),''),
MIN(loc.relative_path),COUNT(*)
FROM photo_asset a JOIN photo_library l ON l.id=a.library_id
JOIN photo_asset_location loc ON loc.asset_id=a.id AND loc.library_id=a.library_id
WHERE l.owner_key=? AND l.id=? AND a.lifecycle_state=?`
	assetState := state
	if state == "trash" {
		assetState = "trashed"
	}
	args := []any{ownerKey, libraryID, assetState}
	if albumID != "" {
		query += ` AND EXISTS (SELECT 1 FROM photo_album_asset aa WHERE aa.album_id=? AND aa.library_id=a.library_id AND aa.asset_id=a.id)`
		args = append(args, albumID)
	}
	if search != "" {
		query, args = appendAssetSearch(query, args, search)
	}
	query, args = appendStructuralAssetFilters(query, args, structural)
	query, args = appendAssetReviewFilters(query, args, libraryID, reviewFilter)
	if cursor != "" && !isAssetPathSort(sort) {
		query, args = appendAssetCursor(query, args, sort, anchor)
	}
	query += ` GROUP BY a.id`
	if cursor != "" && isAssetPathSort(sort) {
		_, _, operator := assetSortSQL(sort)
		query += ` HAVING (MIN(loc.relative_path)` + operator + `? OR (MIN(loc.relative_path)=? AND a.id` + operator + `?))`
		args = append(args, anchor.Path, anchor.Path, anchor.ID)
	}
	query += ` ORDER BY ` + assetOrderSQL(sort) + ` LIMIT ?`
	args = append(args, limit+1)
	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, "", fmt.Errorf("photo library: list assets: %w", err)
	}
	defer rows.Close()
	assets := make([]Asset, 0, limit+1)
	for rows.Next() {
		var asset Asset
		var importedAt string
		if err := rows.Scan(&asset.ID, &asset.LibraryID, &asset.SHA256, &asset.MediaKind, &asset.MediaType, &asset.Format,
			&asset.Width, &asset.Height, &asset.Orientation, &asset.SizeBytes, &asset.BlobRef, &asset.MetadataJSON, &importedAt, &asset.CaptureTimeUTC, &asset.RelativePath, &asset.LocationCount); err != nil {
			return nil, "", fmt.Errorf("photo library: scan asset: %w", err)
		}
		asset.ImportedAt, err = time.Parse(timestampFormat, importedAt)
		if err != nil {
			return nil, "", fmt.Errorf("photo library: parse import time: %w", err)
		}
		assets = append(assets, asset)
	}
	if err := rows.Err(); err != nil {
		return nil, "", fmt.Errorf("photo library: list asset rows: %w", err)
	}
	if len(assets) <= limit {
		return assets, "", nil
	}
	assets = assets[:limit]
	last := assets[len(assets)-1]
	encoded, err := json.Marshal(assetCursor{ImportedAt: last.ImportedAt.UTC().Format(timestampFormat), CaptureTimeUTC: last.CaptureTimeUTC, Path: last.RelativePath, SizeBytes: last.SizeBytes, Sort: sort, Filter: filter, ID: last.ID})
	if err != nil {
		return nil, "", fmt.Errorf("photo library: encode asset cursor: %w", err)
	}
	return assets, base64.RawURLEncoding.EncodeToString(encoded), nil
}

func normalizeAssetSort(sort string) (string, error) {
	sort = strings.TrimSpace(strings.ToLower(sort))
	if sort == "" {
		return "newest", nil
	}
	if sort != "newest" && sort != "oldest" && sort != "largest" && sort != "smallest" && sort != "path_asc" && sort != "path_desc" && sort != "capture_asc" && sort != "capture_desc" {
		return "", ErrInvalid
	}
	return sort, nil
}

func validAssetCursor(anchor assetCursor, sort, filter string) bool {
	if anchor.Filter != filter {
		return false
	}
	if anchor.Sort != "" && anchor.Sort != sort || (anchor.Sort == "" && sort != "newest") {
		return false
	}
	if sort == "largest" || sort == "smallest" {
		return anchor.SizeBytes > 0
	}
	if isAssetPathSort(sort) {
		return anchor.Path != ""
	}
	if isAssetCaptureSort(sort) {
		if anchor.CaptureTimeUTC == "" {
			return true
		}
		_, err := time.Parse(timestampFormat, anchor.CaptureTimeUTC)
		return err == nil
	}
	_, err := time.Parse(timestampFormat, anchor.ImportedAt)
	return err == nil
}

func normalizeStructuralAssetFilter(filter StructuralAssetFilter) (StructuralAssetFilter, error) {
	if filter.MinWidth < 0 || filter.MaxWidth < 0 || filter.MinHeight < 0 || filter.MaxHeight < 0 ||
		filter.MinWidth > 30000 || filter.MaxWidth > 30000 || filter.MinHeight > 30000 || filter.MaxHeight > 30000 ||
		(filter.MinWidth > 0 && filter.MaxWidth > 0 && filter.MinWidth > filter.MaxWidth) ||
		(filter.MinHeight > 0 && filter.MaxHeight > 0 && filter.MinHeight > filter.MaxHeight) {
		return StructuralAssetFilter{}, ErrInvalid
	}
	filter.Format = strings.ToLower(strings.TrimSpace(filter.Format))
	filter.MediaType = strings.ToLower(strings.TrimSpace(filter.MediaType))
	filter.OrientationState = strings.ToLower(strings.TrimSpace(filter.OrientationState))
	if filter.OrientationState != "" && filter.OrientationState != "known" && filter.OrientationState != "unknown" {
		return StructuralAssetFilter{}, ErrInvalid
	}
	if !validStructuralFilterToken(filter.Format, false) || !validStructuralFilterToken(filter.MediaType, true) {
		return StructuralAssetFilter{}, ErrInvalid
	}
	return filter, nil
}

func validStructuralFilterToken(value string, mediaType bool) bool {
	if value == "" || value == "unknown" {
		return true
	}
	if len(value) > 128 {
		return false
	}
	for _, char := range value {
		if char >= 'a' && char <= 'z' || char >= '0' && char <= '9' || char == '.' || char == '+' || char == '-' || mediaType && char == '/' {
			continue
		}
		return false
	}
	if mediaType {
		return strings.Count(value, "/") == 1 && strings.IndexByte(value, '/') > 0 && strings.IndexByte(value, '/') < len(value)-1
	}
	return true
}

func structuralAssetFilterCursorScope(filter StructuralAssetFilter) string {
	encoded, _ := json.Marshal(filter)
	return "\x00struct:" + string(encoded)
}

func appendStructuralAssetFilters(query string, args []any, filter StructuralAssetFilter) (string, []any) {
	if filter.MinWidth > 0 {
		query += ` AND a.width>=?`
		args = append(args, filter.MinWidth)
	}
	if filter.MaxWidth > 0 {
		query += ` AND a.width<=?`
		args = append(args, filter.MaxWidth)
	}
	if filter.MinHeight > 0 {
		query += ` AND a.height>=?`
		args = append(args, filter.MinHeight)
	}
	if filter.MaxHeight > 0 {
		query += ` AND a.height<=?`
		args = append(args, filter.MaxHeight)
	}
	if filter.Format == "unknown" {
		query += ` AND TRIM(a.format)=''`
	} else if filter.Format != "" {
		query += ` AND LOWER(a.format)=?`
		args = append(args, filter.Format)
	}
	if filter.MediaType == "unknown" {
		query += ` AND TRIM(a.media_type)=''`
	} else if filter.MediaType != "" {
		query += ` AND LOWER(a.media_type)=?`
		args = append(args, filter.MediaType)
	}
	switch filter.OrientationState {
	case "known":
		query += ` AND a.exif_orientation BETWEEN 1 AND 8`
	case "unknown":
		query += ` AND a.exif_orientation=0`
	}
	return query, args
}

func assetFilterFingerprint(search, subjectID string) string {
	if search == "" && subjectID == "" {
		return ""
	}
	digest := sha256.Sum256([]byte(subjectID + "\x00" + search))
	return hex.EncodeToString(digest[:])
}

func assetSortSQL(sort string) (column, order, operator string) {
	switch sort {
	case "oldest":
		return "a.imported_at", "ASC", ">"
	case "largest":
		return "a.size_bytes", "DESC", ">"
	case "smallest":
		return "a.size_bytes", "ASC", "<"
	case "path_asc":
		return "MIN(loc.relative_path)", "ASC", ">"
	case "path_desc":
		return "MIN(loc.relative_path)", "DESC", "<"
	case "capture_asc":
		return "COALESCE(json_extract(a.metadata_json,'$.capture_time_utc'),'')", "ASC", ">"
	case "capture_desc":
		return "COALESCE(json_extract(a.metadata_json,'$.capture_time_utc'),'')", "DESC", "<"
	default:
		return "a.imported_at", "DESC", "<"
	}
}

func isAssetPathSort(sort string) bool {
	return sort == "path_asc" || sort == "path_desc"
}

func isAssetCaptureSort(sort string) bool {
	return sort == "capture_asc" || sort == "capture_desc"
}

func assetOrderSQL(sort string) string {
	column, order, _ := assetSortSQL(sort)
	if isAssetCaptureSort(sort) {
		return `CASE WHEN ` + column + `='' THEN 1 ELSE 0 END ASC,` + column + ` ` + order + `,a.id ` + order
	}
	return column + ` ` + order + `,a.id ` + order
}

func appendAssetCursor(query string, args []any, sort string, anchor assetCursor) (string, []any) {
	column, _, operator := assetSortSQL(sort)
	if isAssetCaptureSort(sort) {
		missing := `COALESCE(json_extract(a.metadata_json,'$.capture_time_utc'),'')=''`
		if anchor.CaptureTimeUTC == "" {
			query += ` AND ` + missing + ` AND a.id` + operator + `?`
			return query, append(args, anchor.ID)
		}
		query += ` AND (` + missing + ` OR (NOT ` + missing + ` AND (` + column + operator + `? OR (` + column + `=? AND a.id` + operator + `?))))`
		return query, append(args, anchor.CaptureTimeUTC, anchor.CaptureTimeUTC, anchor.ID)
	}
	var value any = anchor.ImportedAt
	if sort == "largest" || sort == "smallest" {
		value = anchor.SizeBytes
	}
	query += ` AND (` + column + operator + `? OR (` + column + `=? AND a.id` + operator + `?))`
	return query, append(args, value, value, anchor.ID)
}

func appendAssetSearch(query string, args []any, search string) (string, []any) {
	query += ` AND (
  INSTR(LOWER(loc.relative_path),LOWER(?)) > 0 OR INSTR(LOWER(a.metadata_json),LOWER(?)) > 0
  OR EXISTS (SELECT 1 FROM photo_asset_tag ta JOIN photo_tag t ON t.id=ta.tag_id AND t.library_id=ta.library_id WHERE ta.asset_id=a.id AND ta.library_id=a.library_id AND (ta.assignment_source='model' OR ta.removed_at IS NULL) AND INSTR(LOWER(t.label),LOWER(?)) > 0)
  OR EXISTS (SELECT 1 FROM photo_asset_category_override co WHERE co.asset_id=a.id AND co.library_id=a.library_id AND INSTR(LOWER(co.categories_json),LOWER(?)) > 0)
  OR (NOT EXISTS (SELECT 1 FROM photo_asset_category_override co WHERE co.asset_id=a.id AND co.library_id=a.library_id)
    AND EXISTS (SELECT 1 FROM photo_category_suggestion c WHERE c.asset_id=a.id AND c.library_id=a.library_id AND c.review_state<>'rejected' AND INSTR(LOWER(c.category),LOWER(?)) > 0))
  OR EXISTS (SELECT 1 FROM photo_asset_subject sx JOIN photo_subject s ON s.id=sx.subject_id AND s.library_id=sx.library_id WHERE sx.asset_id=a.id AND sx.library_id=a.library_id AND INSTR(LOWER(s.label),LOWER(?)) > 0)
)`
	return query, append(args, search, search, search, search, search, search)
}

func validateAssetReviewFilter(filter AssetReviewFilter) error {
	if filter.ReviewState != "" && filter.ReviewState != "unreviewed" && filter.ReviewState != "keep" && filter.ReviewState != "reject" {
		return ErrInvalid
	}
	if filter.MinRating < 0 || filter.MinRating > 5 {
		return ErrInvalid
	}
	return nil
}

func reviewFilterCursorScope(scope string, filter AssetReviewFilter) string {
	encoded, _ := json.Marshal(filter)
	return scope + "\x00review:" + string(encoded)
}

func appendAssetReviewFilters(query string, args []any, libraryID string, filter AssetReviewFilter) (string, []any) {
	if filter.Favorite != nil {
		favorite := 0
		if *filter.Favorite {
			favorite = 1
		}
		query += ` AND COALESCE((SELECT favorite FROM photo_asset_review WHERE library_id=? AND asset_id=a.id),0)=?`
		args = append(args, libraryID, favorite)
	}
	if filter.ReviewState != "" {
		query += ` AND COALESCE((SELECT review_state FROM photo_asset_review WHERE library_id=? AND asset_id=a.id),'unreviewed')=?`
		args = append(args, libraryID, filter.ReviewState)
	}
	if filter.MinRating > 0 {
		query += ` AND COALESCE((SELECT rating FROM photo_asset_review WHERE library_id=? AND asset_id=a.id),0)>=?`
		args = append(args, libraryID, filter.MinRating)
	}
	return query, args
}

func normalizeAssetViewState(state string) (string, error) {
	state = strings.TrimSpace(strings.ToLower(state))
	if state == "" {
		return "active", nil
	}
	if state != "active" && state != "trash" {
		return "", ErrInvalid
	}
	return state, nil
}

func (r *SQLRepository) ListSubjectAssets(ctx context.Context, ownerKey, libraryID, subjectID, search string, limit int, cursor string) ([]Asset, string, error) {
	return r.ListSubjectAssetsSorted(ctx, ownerKey, libraryID, subjectID, search, "newest", AssetReviewFilter{}, StructuralAssetFilter{}, "active", limit, cursor)
}

func (r *SQLRepository) ListSubjectAssetsSorted(ctx context.Context, ownerKey, libraryID, subjectID, search, sort string, reviewFilter AssetReviewFilter, structural StructuralAssetFilter, state string, limit int, cursor string) ([]Asset, string, error) {
	if strings.TrimSpace(ownerKey) == "" || strings.TrimSpace(libraryID) == "" || strings.TrimSpace(subjectID) == "" {
		return nil, "", ErrInvalid
	}
	search = norm.NFC.String(strings.TrimSpace(search))
	if utf8.RuneCountInString(search) > maxSearchQueryRunes {
		return nil, "", ErrInvalid
	}
	sort, err := normalizeAssetSort(sort)
	if err != nil {
		return nil, "", err
	}
	if err := r.requireOwnedSubject(ctx, ownerKey, libraryID, subjectID); err != nil {
		return nil, "", err
	}
	if err := validateAssetReviewFilter(reviewFilter); err != nil {
		return nil, "", err
	}
	structural, err = normalizeStructuralAssetFilter(structural)
	if err != nil {
		return nil, "", err
	}
	state, err = normalizeAssetViewState(state)
	if err != nil {
		return nil, "", err
	}
	if limit <= 0 {
		limit = 50
	}
	if limit > maxPageSize {
		limit = maxPageSize
	}
	filter := assetFilterFingerprint(search, reviewFilterCursorScope(subjectID+"\x00state:"+state+structuralAssetFilterCursorScope(structural), reviewFilter))
	var anchor assetCursor
	if cursor != "" {
		if len(cursor) > 1024 {
			return nil, "", ErrInvalidCursor
		}
		decoded, err := base64.RawURLEncoding.DecodeString(cursor)
		if err != nil || json.Unmarshal(decoded, &anchor) != nil || anchor.ID == "" {
			return nil, "", ErrInvalidCursor
		}
		if !validAssetCursor(anchor, sort, filter) {
			return nil, "", ErrInvalidCursor
		}
	}
	query := `SELECT a.id,a.library_id,a.sha256,a.media_kind,a.media_type,a.format,a.width,a.height,a.exif_orientation,a.size_bytes,a.blob_ref,a.metadata_json,a.imported_at,
COALESCE(json_extract(a.metadata_json,'$.capture_time_utc'),''),
MIN(loc.relative_path),COUNT(*)
FROM photo_asset a JOIN photo_library l ON l.id=a.library_id
JOIN photo_asset_subject x ON x.asset_id=a.id AND x.library_id=a.library_id
JOIN photo_asset_location loc ON loc.asset_id=a.id AND loc.library_id=a.library_id
WHERE l.owner_key=? AND l.id=? AND x.subject_id=? AND a.lifecycle_state=?`
	assetState := state
	if state == "trash" {
		assetState = "trashed"
	}
	args := []any{ownerKey, libraryID, subjectID, assetState}
	if search != "" {
		query, args = appendAssetSearch(query, args, search)
	}
	query, args = appendStructuralAssetFilters(query, args, structural)
	query, args = appendAssetReviewFilters(query, args, libraryID, reviewFilter)
	if cursor != "" && !isAssetPathSort(sort) {
		query, args = appendAssetCursor(query, args, sort, anchor)
	}
	query += ` GROUP BY a.id`
	if cursor != "" && isAssetPathSort(sort) {
		_, _, operator := assetSortSQL(sort)
		query += ` HAVING (MIN(loc.relative_path)` + operator + `? OR (MIN(loc.relative_path)=? AND a.id` + operator + `?))`
		args = append(args, anchor.Path, anchor.Path, anchor.ID)
	}
	query += ` ORDER BY ` + assetOrderSQL(sort) + ` LIMIT ?`
	args = append(args, limit+1)
	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, "", fmt.Errorf("photo library: list subject assets: %w", err)
	}
	defer rows.Close()
	assets := make([]Asset, 0, limit+1)
	for rows.Next() {
		var asset Asset
		var importedAt string
		if err := rows.Scan(&asset.ID, &asset.LibraryID, &asset.SHA256, &asset.MediaKind, &asset.MediaType, &asset.Format,
			&asset.Width, &asset.Height, &asset.Orientation, &asset.SizeBytes, &asset.BlobRef, &asset.MetadataJSON, &importedAt, &asset.CaptureTimeUTC, &asset.RelativePath, &asset.LocationCount); err != nil {
			return nil, "", fmt.Errorf("photo library: scan subject asset: %w", err)
		}
		asset.ImportedAt, err = time.Parse(timestampFormat, importedAt)
		if err != nil {
			return nil, "", fmt.Errorf("photo library: parse subject asset time: %w", err)
		}
		assets = append(assets, asset)
	}
	if err := rows.Err(); err != nil {
		return nil, "", fmt.Errorf("photo library: list subject asset rows: %w", err)
	}
	if len(assets) <= limit {
		return assets, "", nil
	}
	assets = assets[:limit]
	last := assets[len(assets)-1]
	encoded, err := json.Marshal(assetCursor{ImportedAt: last.ImportedAt.UTC().Format(timestampFormat), CaptureTimeUTC: last.CaptureTimeUTC, Path: last.RelativePath, SizeBytes: last.SizeBytes, Sort: sort, Filter: filter, ID: last.ID})
	if err != nil {
		return nil, "", fmt.Errorf("photo library: encode subject asset cursor: %w", err)
	}
	return assets, base64.RawURLEncoding.EncodeToString(encoded), nil
}

type rowScanner interface{ Scan(...any) error }

func scanSubject(row rowScanner) (Subject, error) {
	var item Subject
	var createdAt string
	if err := row.Scan(&item.ID, &item.LibraryID, &item.Kind, &item.Label, &createdAt); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return Subject{}, ErrNotFound
		}
		return Subject{}, fmt.Errorf("photo library: scan subject: %w", err)
	}
	var err error
	item.CreatedAt, err = time.Parse(timestampFormat, createdAt)
	if err != nil {
		return Subject{}, fmt.Errorf("photo library: parse subject time: %w", err)
	}
	return item, nil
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
