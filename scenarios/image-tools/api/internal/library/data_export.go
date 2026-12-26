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
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"golang.org/x/text/unicode/norm"

	"image-tools/internal/photocategories"
)

type dataExportRunCursor struct {
	Version   int    `json:"version"`
	LibraryID string `json:"library_id"`
	CreatedAt string `json:"created_at"`
	ID        string `json:"id"`
}

type dataExportItemCursor struct {
	Version   int    `json:"version"`
	LibraryID string `json:"library_id"`
	RunID     string `json:"run_id"`
	AssetID   string `json:"asset_id"`
}

type dataExportRecordCursor struct {
	Version   int    `json:"version"`
	LibraryID string `json:"library_id"`
	RunID     string `json:"run_id"`
	Sequence  int64  `json:"sequence"`
}

func (r *SQLRepository) CreatePhotoDataExport(ctx context.Context, owner, libraryID string) (PhotoDataExportRun, error) {
	if strings.TrimSpace(owner) == "" || strings.TrimSpace(libraryID) == "" {
		return PhotoDataExportRun{}, ErrInvalid
	}
	txDriver, ok := r.db.(sqlTransactor)
	if !ok {
		return PhotoDataExportRun{}, fmt.Errorf("photo data export requires transactional database")
	}
	tx, err := txDriver.BeginTx(ctx, nil)
	if err != nil {
		return PhotoDataExportRun{}, err
	}
	defer tx.Rollback()
	now := time.Now().UTC()
	stamp := now.Format(timestampFormat)
	runID := uuid.NewString()
	created, err := tx.ExecContext(ctx, `INSERT INTO photo_data_export_run(
id,library_id,format_version,status,library_name,timezone,total_count,catalog_snapshot_version,record_count,configuration_json,created_at)
SELECT ?,id,1,'snapshot_ready',name,timezone,0,0,0,'',? FROM photo_library WHERE id=? AND owner_key=?`, runID, stamp, libraryID, owner)
	if err != nil {
		return PhotoDataExportRun{}, err
	}
	owned, err := created.RowsAffected()
	if err != nil {
		return PhotoDataExportRun{}, err
	}
	if owned != 1 {
		return PhotoDataExportRun{}, ErrNotFound
	}
	configuration, err := buildPortableConfiguration(ctx, NewSQLRepository(tx), owner, libraryID)
	if err != nil {
		return PhotoDataExportRun{}, err
	}
	configurationJSON, err := json.Marshal(configuration)
	if err != nil {
		return PhotoDataExportRun{}, fmt.Errorf("photo library: encode data export configuration: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `UPDATE photo_data_export_run SET configuration_json=?,catalog_snapshot_version=1 WHERE id=?`, string(configurationJSON), runID); err != nil {
		return PhotoDataExportRun{}, err
	}
	result, err := tx.ExecContext(ctx, `INSERT INTO photo_data_export_item(
run_id,library_id,asset_id,expected_sha256,size_bytes,media_kind,media_type,format,width,height,orientation,metadata_json,capture_time_utc,imported_at,relative_path,lifecycle_state)
SELECT ?,a.library_id,a.id,a.sha256,a.size_bytes,a.media_kind,a.media_type,a.format,a.width,a.height,a.exif_orientation,a.metadata_json,COALESCE(json_extract(a.metadata_json,'$.capture_time_utc'),''),a.imported_at,
COALESCE((SELECT MIN(loc.relative_path) FROM photo_asset_location loc WHERE loc.library_id=a.library_id AND loc.asset_id=a.id),''),a.lifecycle_state
FROM photo_asset a WHERE a.library_id=? ORDER BY a.id`, runID, libraryID)
	if err != nil {
		return PhotoDataExportRun{}, err
	}
	count, err := result.RowsAffected()
	if err != nil {
		return PhotoDataExportRun{}, err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE photo_data_export_run SET total_count=? WHERE id=?`, count, runID); err != nil {
		return PhotoDataExportRun{}, err
	}
	recordCount, err := snapshotPhotoDataExportRecords(ctx, tx, runID, libraryID)
	if err != nil {
		return PhotoDataExportRun{}, err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE photo_data_export_run SET record_count=? WHERE id=?`, recordCount, runID); err != nil {
		return PhotoDataExportRun{}, err
	}
	if err = recordLibraryAudit(ctx, tx, libraryID, "photo_data_export_snapshot_created", runID, "", int(count), "catalog_v1"); err != nil {
		return PhotoDataExportRun{}, err
	}
	if err = tx.Commit(); err != nil {
		return PhotoDataExportRun{}, err
	}
	return r.GetPhotoDataExport(ctx, owner, libraryID, runID)
}

// PreviewPhotoDataImport compares a bounded set of package identities with the
// destination collection. It is deliberately read-only and best-effort; any
// later apply operation must revalidate against current catalog state.
func (r *SQLRepository) PreviewPhotoDataImport(ctx context.Context, owner, libraryID string, items []PhotoDataImportPreviewItem) ([]PhotoDataImportPreviewResult, error) {
	if strings.TrimSpace(owner) == "" || strings.TrimSpace(libraryID) == "" || len(items) > 200 {
		return nil, ErrInvalid
	}
	var owned int
	if err := r.db.QueryRowContext(ctx, `SELECT 1 FROM photo_library WHERE id=? AND owner_key=?`, libraryID, owner).Scan(&owned); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("photo library: verify import-preview owner: %w", err)
	}
	if len(items) == 0 {
		return []PhotoDataImportPreviewResult{}, nil
	}
	results := make([]PhotoDataImportPreviewResult, 0, len(items))
	for _, item := range items {
		result := PhotoDataImportPreviewResult{AssetKey: item.AssetKey, ExpectedSHA256: item.SHA256, SizeBytes: item.SizeBytes}
		switch item.LocalStatus {
		case "missing":
			result.Outcome = "missing_local"
			results = append(results, result)
			continue
		case "unavailable":
			result.Outcome = "local_unavailable"
			results = append(results, result)
			continue
		case "size_conflict":
			result.Outcome = "local_size_conflict"
			results = append(results, result)
			continue
		case "digest_conflict":
			result.Outcome = "local_digest_conflict"
			results = append(results, result)
			continue
		case "duplicate":
			result.Outcome = "duplicate_package"
			results = append(results, result)
			continue
		case "verified":
		default:
			return nil, ErrInvalid
		}
		var id string
		var size int64
		err := r.db.QueryRowContext(ctx, `SELECT a.id,a.size_bytes FROM photo_asset a JOIN photo_library l ON l.id=a.library_id WHERE a.library_id=? AND l.owner_key=? AND a.sha256=?`, libraryID, owner, item.SHA256).Scan(&id, &size)
		switch {
		case errors.Is(err, sql.ErrNoRows):
			result.Outcome = "ready_to_import"
		case err != nil:
			return nil, fmt.Errorf("photo library: compare import-preview asset: %w", err)
		case size != item.SizeBytes:
			result.Outcome = "size_conflict"
			result.DestinationID = id
		default:
			result.Outcome = "already_present"
			result.DestinationID = id
		}
		results = append(results, result)
	}
	return results, nil
}

// PreviewPhotoDataImportReferences resolves portable labels against the
// destination's current owner-scoped catalog without mutating it.
func (r *SQLRepository) PreviewPhotoDataImportReferences(ctx context.Context, owner, libraryID string, references []PhotoDataImportReference) ([]PhotoDataImportReferenceResult, error) {
	if strings.TrimSpace(owner) == "" || strings.TrimSpace(libraryID) == "" || len(references) > 200 {
		return nil, ErrInvalid
	}
	if err := r.requireOwnedLibrary(ctx, owner, libraryID); err != nil {
		return nil, err
	}
	results := make([]PhotoDataImportReferenceResult, 0, len(references))
	for _, ref := range references {
		if !validPhotoDataImportReference(ref) {
			return nil, ErrInvalid
		}
		result := PhotoDataImportReferenceResult{RecordSequence: ref.RecordSequence, AssetKey: ref.AssetKey, RecordKind: ref.RecordKind, ReferenceKind: ref.ReferenceKind, Label: ref.Label, DestinationFolderID: ref.DestinationFolderID}
		var state string
		var err error
		switch ref.ReferenceKind {
		case "folder":
			var removedAt sql.NullString
			if ref.DestinationFolderID != "" {
				err = r.db.QueryRowContext(ctx, `SELECT f.removed_at FROM photo_source_folder f JOIN photo_library l ON l.id=f.library_id WHERE f.id=? AND f.library_id=? AND l.owner_key=?`, ref.DestinationFolderID, libraryID, owner).Scan(&removedAt)
			} else {
				err = r.db.QueryRowContext(ctx, `SELECT removed_at FROM photo_source_folder WHERE library_id=? AND label=?`, libraryID, strings.TrimSpace(ref.Label)).Scan(&removedAt)
			}
			if err == nil {
				state = "active"
				if removedAt.Valid {
					state = "archived"
				}
			}
		case "tag":
			key := norm.NFC.String(strings.ToLower(norm.NFC.String(strings.TrimSpace(ref.Label))))
			err = r.db.QueryRowContext(ctx, `SELECT 'present' FROM photo_tag WHERE library_id=? AND normalized_label=?`, libraryID, key).Scan(&state)
		case "album":
			key := norm.NFC.String(strings.ToLower(norm.NFC.String(strings.TrimSpace(ref.Label))))
			err = r.db.QueryRowContext(ctx, `SELECT 'present' FROM photo_album WHERE library_id=? AND label_key=?`, libraryID, key).Scan(&state)
		case "subject":
			key := norm.NFC.String(strings.ToLower(norm.NFC.String(strings.TrimSpace(ref.Label))))
			err = r.db.QueryRowContext(ctx, `SELECT 'present' FROM photo_subject WHERE library_id=? AND kind=? AND normalized_label=?`, libraryID, ref.SubjectKind, key).Scan(&state)
		case "category":
			if photocategories.IsKnown(ref.Label) {
				state, err = "supported", nil
			} else {
				state, err = "unsupported", nil
			}
		}
		if errors.Is(err, sql.ErrNoRows) {
			if ref.ReferenceKind == "subject" && ref.RecordKind == "subject" {
				result.Outcome = "will_create_on_apply"
			} else {
				result.Outcome = "missing_reference"
			}
		} else if err != nil {
			return nil, fmt.Errorf("photo library: resolve import-preview reference: %w", err)
		} else if state == "unsupported" {
			result.Outcome, result.DestinationState = "unsupported_reference", state
		} else if ref.ReferenceKind == "folder" && (state == "archived" || (ref.DestinationFolderID == "" && ref.SourceArchived)) {
			result.Outcome, result.DestinationState = "destination_conflict", state
		} else {
			result.Outcome, result.DestinationState = "resolved", state
		}
		results = append(results, result)
	}
	return results, nil
}

// PreviewPhotoDataImportConfiguration validates a portable configuration with
// the same normalizer used by apply, then reports the destination rows that
// apply would create or replace. It performs no writes.
func (r *SQLRepository) PreviewPhotoDataImportConfiguration(ctx context.Context, owner, libraryID string, config PortableConfiguration, applyDetectionPolicies bool) ([]PhotoDataImportConfigurationConflict, error) {
	if strings.TrimSpace(owner) == "" || strings.TrimSpace(libraryID) == "" {
		return nil, ErrInvalid
	}
	config, err := normalizePortableConfiguration(config)
	if err != nil {
		return nil, err
	}
	destination, err := r.ExportConfiguration(ctx, owner, libraryID)
	if err != nil {
		return nil, err
	}
	destination, err = normalizePortableConfiguration(destination)
	if err != nil {
		return nil, fmt.Errorf("photo library: normalize destination configuration for preview: %w", err)
	}
	conflicts := make([]PhotoDataImportConfigurationConflict, 0)
	add := func(section, key, outcome string) {
		conflicts = append(conflicts, PhotoDataImportConfigurationConflict{Section: section, Key: key, Outcome: outcome})
	}
	var conflictingName int
	err = r.db.QueryRowContext(ctx, `SELECT 1 FROM photo_library WHERE owner_key=? AND name=? AND id<>?`, owner, config.Collection.Name, libraryID).Scan(&conflictingName)
	if err == nil {
		add("collection", "name", "destination_name_conflict")
	} else if !errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("photo library: check import-preview collection name: %w", err)
	}
	if config.Collection.Name != destination.Collection.Name && err != nil {
		add("collection", "name", "will_update")
	}
	for _, field := range []struct{ key, incoming, current string }{
		{"timezone", config.Collection.Timezone, destination.Collection.Timezone},
		{"default_metadata_policy", config.Collection.DefaultMetadataPolicy, destination.Collection.DefaultMetadataPolicy},
	} {
		if field.incoming != field.current {
			add("collection", field.key, "will_update")
		}
	}
	destFolders := make(map[string]PortableFolderConfiguration, len(destination.Folders))
	for _, folder := range destination.Folders {
		destFolders[folder.Label] = folder
	}
	for _, folder := range config.Folders {
		current, exists := destFolders[folder.Label]
		if !exists {
			add("folder", folder.Label, "will_create")
			continue
		}
		incomingJSON, _ := json.Marshal(folder)
		currentJSON, _ := json.Marshal(current)
		if string(incomingJSON) != string(currentJSON) {
			add("folder", folder.Label, "will_overwrite_settings_or_archive_state")
		}
	}
	destViews := make(map[string]struct{}, len(destination.SavedViews))
	for _, view := range destination.SavedViews {
		destViews[norm.NFC.String(strings.ToLower(strings.TrimSpace(view.Label)))] = struct{}{}
	}
	for _, view := range config.SavedViews {
		key := norm.NFC.String(strings.ToLower(strings.TrimSpace(view.Label)))
		if _, exists := destViews[key]; exists {
			add("saved_view", view.Label, "will_overwrite_query_filters_or_subject")
		} else {
			add("saved_view", view.Label, "will_create")
		}
		if view.Subject != nil {
			add("saved_view_subject", view.Label+" -> "+view.Subject.Kind+":"+view.Subject.Label, "resolved_by_configuration_subject_merge")
		}
	}
	if config.Collection.FaceDetectionEnabled != destination.Collection.FaceDetectionEnabled {
		outcome := "policy_change_requires_explicit_choice"
		if applyDetectionPolicies {
			outcome = "will_change_detection_policy"
		}
		add("detection_policy", "face", outcome)
	}
	if config.Collection.PetDetectionEnabled != destination.Collection.PetDetectionEnabled {
		outcome := "policy_change_requires_explicit_choice"
		if applyDetectionPolicies {
			outcome = "will_change_detection_policy"
		}
		add("detection_policy", "pet", outcome)
	}
	return conflicts, nil
}

// PreviewPhotoDataImportAuthoredValues compares source reviews and explicit
// category overrides with same-digest destination assets. Notes are read only
// for this request and are never persisted by preview.
func (r *SQLRepository) PreviewPhotoDataImportAuthoredValues(ctx context.Context, owner, libraryID string, values []PhotoDataImportAuthoredValue) ([]PhotoDataImportAuthoredValueResult, error) {
	if strings.TrimSpace(owner) == "" || strings.TrimSpace(libraryID) == "" || len(values) > 200 {
		return nil, ErrInvalid
	}
	if err := r.requireOwnedLibrary(ctx, owner, libraryID); err != nil {
		return nil, err
	}
	results := make([]PhotoDataImportAuthoredValueResult, 0, len(values))
	for _, value := range values {
		if !validPhotoDataImportAuthoredValue(value) {
			return nil, ErrInvalid
		}
		result := PhotoDataImportAuthoredValueResult{RecordSequence: value.RecordSequence, AssetKey: value.AssetKey, Kind: value.Kind}
		if value.Kind == "category_override" {
			if _, _, sourceErr := normalizeCategoryOverride(value.CategoryOverride.Categories); sourceErr != nil {
				result.Outcome = "unsupported_source_category"
				results = append(results, result)
				continue
			}
		}
		digest := strings.TrimPrefix(value.AssetKey, "sha256:")
		var destinationAssetID string
		err := r.db.QueryRowContext(ctx, `SELECT a.id FROM photo_asset a JOIN photo_library l ON l.id=a.library_id WHERE a.library_id=? AND l.owner_key=? AND a.sha256=?`, libraryID, owner, digest).Scan(&destinationAssetID)
		if errors.Is(err, sql.ErrNoRows) {
			result.Outcome = "no_destination_asset"
			results = append(results, result)
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("photo library: find authored-value import-preview asset: %w", err)
		}
		switch value.Kind {
		case "review":
			var rating, favorite int
			var reviewState, note string
			err = r.db.QueryRowContext(ctx, `SELECT rating,favorite,review_state,note FROM photo_asset_review WHERE library_id=? AND asset_id=?`, libraryID, destinationAssetID).Scan(&rating, &favorite, &reviewState, &note)
			if errors.Is(err, sql.ErrNoRows) {
				if photoImportReviewIsEmpty(*value.Review) {
					result.Outcome = "source_review_empty"
				} else {
					result.Outcome = "will_apply_to_empty_destination"
				}
			} else if err != nil {
				return nil, fmt.Errorf("photo library: read destination review for import preview: %w", err)
			} else {
				destination := PhotoDataImportReviewValue{Rating: rating, Favorite: favorite != 0, ReviewState: reviewState, Note: note}
				switch {
				case photoImportReviewIsEmpty(*value.Review):
					result.Outcome = "source_review_empty_destination_preserved"
				case destination == *value.Review:
					result.Outcome = "already_equal"
				case photoImportReviewIsEmpty(destination):
					result.Outcome = "will_apply_to_empty_destination"
				default:
					result.Outcome = "conflict_owner_choice_required"
					result.AvailableChoices = []string{"preserve_destination", "replace_destination"}
				}
			}
		case "category_override":
			_, normalizedSource, _ := normalizeCategoryOverride(value.CategoryOverride.Categories)
			var categoriesJSON string
			err = r.db.QueryRowContext(ctx, `SELECT categories_json FROM photo_asset_category_override WHERE library_id=? AND asset_id=?`, libraryID, destinationAssetID).Scan(&categoriesJSON)
			if errors.Is(err, sql.ErrNoRows) {
				result.Outcome = "will_apply_to_unset_destination"
			} else if err != nil {
				return nil, fmt.Errorf("photo library: read destination category override for import preview: %w", err)
			} else {
				var destination []string
				if err := json.Unmarshal([]byte(categoriesJSON), &destination); err != nil {
					return nil, fmt.Errorf("photo library: decode destination category override for import preview: %w", err)
				}
				_, normalizedDestination, normalizeErr := normalizeCategoryOverride(destination)
				if normalizeErr != nil {
					return nil, fmt.Errorf("photo library: validate category override for import preview: %w", ErrInvalid)
				}
				if string(normalizedDestination) == string(normalizedSource) {
					result.Outcome = "already_equal"
				} else {
					result.Outcome = "conflict_owner_choice_required"
					result.AvailableChoices = []string{"preserve_destination", "replace_destination"}
				}
			}
		}
		results = append(results, result)
	}
	return results, nil
}

func validPhotoDataImportAuthoredValue(value PhotoDataImportAuthoredValue) bool {
	if value.RecordSequence < 1 || len(value.AssetKey) != 71 || !strings.HasPrefix(value.AssetKey, "sha256:") {
		return false
	}
	digest, err := hex.DecodeString(strings.TrimPrefix(value.AssetKey, "sha256:"))
	if err != nil || len(digest) != sha256.Size || value.AssetKey != "sha256:"+strings.ToLower(hex.EncodeToString(digest)) {
		return false
	}
	switch value.Kind {
	case "review":
		return value.Review != nil && value.CategoryOverride == nil && validateAssetReview(AssetReview{Rating: value.Review.Rating, Favorite: value.Review.Favorite, ReviewState: value.Review.ReviewState, Note: value.Review.Note}) == nil
	case "category_override":
		if value.Review != nil || value.CategoryOverride == nil || !value.CategoryOverride.OverrideSet {
			return false
		}
		if len(value.CategoryOverride.Categories) > 10 {
			return false
		}
		seen := make(map[string]struct{}, len(value.CategoryOverride.Categories))
		for _, category := range value.CategoryOverride.Categories {
			if strings.TrimSpace(category) != category || !utf8.ValidString(category) || strings.ContainsRune(category, 0) || utf8.RuneCountInString(category) == 0 || utf8.RuneCountInString(category) > 64 {
				return false
			}
			if _, exists := seen[category]; exists {
				return false
			}
			seen[category] = struct{}{}
		}
		return true
	default:
		return false
	}
}

func photoImportReviewIsEmpty(review PhotoDataImportReviewValue) bool {
	return review.Rating == 0 && !review.Favorite && review.ReviewState == "unreviewed" && review.Note == ""
}

func validPhotoDataImportReference(ref PhotoDataImportReference) bool {
	if ref.RecordSequence < 1 || len(ref.AssetKey) != 71 || !strings.HasPrefix(ref.AssetKey, "sha256:") || len(strings.TrimSpace(ref.Label)) == 0 || !utf8.ValidString(ref.Label) || ref.Label != strings.TrimSpace(ref.Label) {
		return false
	}
	if ref.DestinationFolderID != "" {
		if ref.ReferenceKind != "folder" {
			return false
		}
		if _, err := uuid.Parse(ref.DestinationFolderID); err != nil {
			return false
		}
	}
	digest := strings.TrimPrefix(ref.AssetKey, "sha256:")
	decoded, err := hex.DecodeString(digest)
	if err != nil || len(decoded) != sha256.Size || digest != strings.ToLower(digest) {
		return false
	}
	limit := 64
	switch ref.ReferenceKind {
	case "folder":
		limit = 200
		if ref.RecordKind != "location" || ref.SubjectKind != "" {
			return false
		}
	case "tag":
		if ref.RecordKind != "tag" || ref.SubjectKind != "" || ref.SourceArchived {
			return false
		}
	case "album":
		if ref.RecordKind != "album" || ref.SubjectKind != "" || ref.SourceArchived {
			return false
		}
	case "subject":
		if (ref.RecordKind != "subject" && ref.RecordKind != "face_region" && ref.RecordKind != "pet_region") || (ref.SubjectKind != "person" && ref.SubjectKind != "pet") || ref.SourceArchived {
			return false
		}
	case "category":
		if (ref.RecordKind != "category_suggestion" && ref.RecordKind != "category_override") || ref.SubjectKind != "" || ref.SourceArchived {
			return false
		}
	default:
		return false
	}
	if utf8.RuneCountInString(ref.Label) > limit {
		return false
	}
	return true
}

// snapshotPhotoDataExportRecords copies relationships into run-owned rows. The
// caller holds the same SQLite transaction that created the run and asset
// inventory, so subsequent edits cannot change this export's catalog view.
func snapshotPhotoDataExportRecords(ctx context.Context, tx *sql.Tx, runID, libraryID string) (int64, error) {
	statements := []string{
		`INSERT INTO photo_data_export_record(run_id,library_id,asset_key,record_kind,payload_json)
SELECT ?,i.library_id,'sha256:'||i.expected_sha256,'location',json_object(
  'folder_label',f.label,'folder_archived',json(CASE WHEN f.removed_at IS NULL THEN 'false' ELSE 'true' END),
  'relative_path',loc.relative_path,'source_modified_at',loc.source_modified_at,'imported_at',loc.imported_at)
FROM photo_data_export_item i JOIN photo_asset_location loc ON loc.library_id=i.library_id AND loc.asset_id=i.asset_id
JOIN photo_source_folder f ON f.id=loc.source_folder_id AND f.library_id=loc.library_id
WHERE i.run_id=? ORDER BY i.asset_id,f.label,loc.relative_path`,
		`INSERT INTO photo_data_export_record(run_id,library_id,asset_key,record_kind,payload_json)
SELECT ?,i.library_id,'sha256:'||i.expected_sha256,'tag',json_object(
  'label',t.label,'normalized_label',t.normalized_label,'assignment_source',at.assignment_source,'confidence',at.confidence,
  'model_id',at.model_id,'review_state',at.review_state,'created_at',at.created_at,'removed_at',at.removed_at)
FROM photo_data_export_item i JOIN photo_asset_tag at ON at.library_id=i.library_id AND at.asset_id=i.asset_id
JOIN photo_tag t ON t.id=at.tag_id AND t.library_id=at.library_id
WHERE i.run_id=? ORDER BY i.asset_id,t.normalized_label,at.assignment_source`,
		`INSERT INTO photo_data_export_record(run_id,library_id,asset_key,record_kind,payload_json)
SELECT ?,i.library_id,'sha256:'||i.expected_sha256,'tag',json_object(
  'label',e.label,'normalized_label',e.normalized_label,'assignment_source',e.source_assignment_source,'confidence',e.source_confidence,
  'model_id',e.source_model_id,'review_state',e.source_review_state,'created_at',e.source_created_at,'removed_at',NULLIF(e.source_removed_at,''),
  'source_evidence_package_fingerprint',e.source_package_fingerprint,'source_evidence_record_sequence',e.source_record_sequence)
FROM photo_data_export_item i JOIN photo_imported_tag_evidence e ON e.library_id=i.library_id AND e.asset_id=i.asset_id
WHERE i.run_id=? ORDER BY i.asset_id,e.normalized_label,e.imported_at,e.source_package_fingerprint,e.source_record_sequence`,
		`INSERT INTO photo_data_export_record(run_id,library_id,asset_key,record_kind,payload_json)
SELECT ?,i.library_id,'sha256:'||i.expected_sha256,'review',json_object(
  'rating',COALESCE(rv.rating,0),'favorite',json(CASE WHEN COALESCE(rv.favorite,0)=1 THEN 'true' ELSE 'false' END),'review_state',COALESCE(rv.review_state,'unreviewed'),
  'note',COALESCE(rv.note,''),'updated_at',COALESCE(rv.updated_at,''))
FROM photo_data_export_item i LEFT JOIN photo_asset_review rv ON rv.library_id=i.library_id AND rv.asset_id=i.asset_id
WHERE i.run_id=? ORDER BY i.asset_id`,
		`INSERT INTO photo_data_export_record(run_id,library_id,asset_key,record_kind,payload_json)
SELECT ?,i.library_id,'sha256:'||i.expected_sha256,'asset_state_evidence',json_object(
  'media_kind',i.media_kind,'media_type',i.media_type,'format',i.format,'width',i.width,'height',i.height,'orientation',i.orientation,
  'metadata',json(i.metadata_json),'capture_time_utc',i.capture_time_utc,'imported_at',i.imported_at,'lifecycle_state',i.lifecycle_state)
FROM photo_data_export_item i WHERE i.run_id=? ORDER BY i.asset_id`,
		`INSERT INTO photo_data_export_record(run_id,library_id,asset_key,record_kind,payload_json)
SELECT ?,i.library_id,'sha256:'||i.expected_sha256,'asset_state_evidence',json_object(
  'media_kind',e.source_media_kind,'media_type',e.source_media_type,'format',e.source_format,'width',e.source_width,'height',e.source_height,'orientation',e.source_orientation,
  'metadata',json(e.source_metadata_json),'capture_time_utc',e.source_capture_time_utc,'imported_at',e.source_imported_at,'lifecycle_state',e.source_lifecycle_state,
  'source_evidence_package_fingerprint',e.source_package_fingerprint,'source_evidence_record_sequence',e.source_record_sequence)
FROM photo_data_export_item i JOIN photo_imported_asset_state_evidence e ON e.library_id=i.library_id AND e.asset_id=i.asset_id
WHERE i.run_id=? ORDER BY i.asset_id,e.imported_at,e.source_package_fingerprint,e.source_record_sequence`,
		`INSERT INTO photo_data_export_record(run_id,library_id,asset_key,record_kind,payload_json)
SELECT ?,i.library_id,'sha256:'||i.expected_sha256,'category_suggestion',json_object(
  'category',cs.category,'evidence_labels',json(cs.evidence_labels_json),'confidence',cs.confidence,
  'model_id',cs.model_id,'model_version',cs.model_version,'artifact_identity_status',cs.artifact_identity_status,
  'artifact_id',cs.artifact_id,'artifact_revision',cs.artifact_revision,'artifact_digest_kind',cs.artifact_digest_kind,
  'artifact_digest',cs.artifact_digest,'review_state',cs.review_state,'created_at',cs.created_at)
FROM photo_data_export_item i JOIN photo_category_suggestion cs ON cs.library_id=i.library_id AND cs.asset_id=i.asset_id
WHERE i.run_id=? ORDER BY i.asset_id,cs.category,cs.created_at,cs.id`,
		`INSERT INTO photo_data_export_record(run_id,library_id,asset_key,record_kind,payload_json)
SELECT ?,i.library_id,'sha256:'||i.expected_sha256,'category_suggestion',json_object(
  'category',e.category,'evidence_labels',json(e.evidence_labels_json),'confidence',e.source_confidence,
  'model_id',e.source_model_id,'model_version',e.source_model_version,'artifact_identity_status',e.source_artifact_identity_claim,
  'artifact_id',e.source_artifact_id,'artifact_revision',e.source_artifact_revision,'artifact_digest_kind',e.source_artifact_digest_kind,
  'artifact_digest',e.source_artifact_digest,'review_state',e.source_review_state,'created_at',e.source_created_at,
  'source_evidence_package_fingerprint',e.source_package_fingerprint,'source_evidence_record_sequence',e.source_record_sequence)
FROM photo_data_export_item i JOIN photo_imported_category_evidence e ON e.library_id=i.library_id AND e.asset_id=i.asset_id
WHERE i.run_id=? ORDER BY i.asset_id,e.category,e.imported_at,e.source_package_fingerprint,e.source_record_sequence`,
		`INSERT INTO photo_data_export_record(run_id,library_id,asset_key,record_kind,payload_json)
SELECT ?,i.library_id,'sha256:'||i.expected_sha256,'category_override',json_object(
  'override_set',json('true'),'categories',json(co.categories_json),'updated_at',co.updated_at)
FROM photo_data_export_item i JOIN photo_asset_category_override co ON co.library_id=i.library_id AND co.asset_id=i.asset_id
WHERE i.run_id=? ORDER BY i.asset_id`,
		`INSERT INTO photo_data_export_record(run_id,library_id,asset_key,record_kind,payload_json)
SELECT ?,i.library_id,'sha256:'||i.expected_sha256,'subject',json_object(
  'kind',s.kind,'label',s.label,'normalized_label',s.normalized_label,'assigned_at',asub.created_at)
FROM photo_data_export_item i JOIN photo_asset_subject asub ON asub.library_id=i.library_id AND asub.asset_id=i.asset_id
JOIN photo_subject s ON s.id=asub.subject_id AND s.library_id=asub.library_id
WHERE i.run_id=? ORDER BY i.asset_id,s.kind,s.normalized_label`,
		`INSERT INTO photo_data_export_record(run_id,library_id,asset_key,record_kind,payload_json)
SELECT ?,i.library_id,'sha256:'||i.expected_sha256,'face_region',json_object(
  'index',fd.face_index,'x',fd.x,'y',fd.y,'width',fd.width,'height',fd.height,'confidence',fd.confidence,
  'detector_id',fd.detector_id,'detector_revision',fd.detector_revision,'created_at',fd.created_at,
  'subject_kind',COALESCE(s.kind,''),'subject_label',COALESCE(s.label,''),'subject_normalized_label',COALESCE(s.normalized_label,''))
FROM photo_data_export_item i JOIN photo_face_detection fd ON fd.library_id=i.library_id AND fd.asset_id=i.asset_id
LEFT JOIN photo_face_subject fs ON fs.library_id=fd.library_id AND fs.asset_id=fd.asset_id AND fs.face_id=fd.id
LEFT JOIN photo_subject s ON s.id=fs.subject_id AND s.library_id=fs.library_id
WHERE i.run_id=? ORDER BY i.asset_id,fd.face_index`,
		`INSERT INTO photo_data_export_record(run_id,library_id,asset_key,record_kind,payload_json)
SELECT ?,i.library_id,'sha256:'||i.expected_sha256,'pet_region',json_object(
  'index',pd.detection_index,'x',pd.x,'y',pd.y,'width',pd.width,'height',pd.height,'label',pd.label,'confidence',pd.confidence,
  'model_id',pd.model_id,'model_version',pd.model_version,'created_at',pd.created_at,
  'subject_kind',COALESCE(s.kind,''),'subject_label',COALESCE(s.label,''),'subject_normalized_label',COALESCE(s.normalized_label,''))
FROM photo_data_export_item i JOIN photo_pet_detection pd ON pd.library_id=i.library_id AND pd.asset_id=i.asset_id
LEFT JOIN photo_pet_detection_subject ps ON ps.library_id=pd.library_id AND ps.asset_id=pd.asset_id AND ps.detection_id=pd.id
LEFT JOIN photo_subject s ON s.id=ps.subject_id AND s.library_id=ps.library_id
WHERE i.run_id=? ORDER BY i.asset_id,pd.detection_index`,
		`INSERT INTO photo_data_export_record(run_id,library_id,asset_key,record_kind,payload_json)
SELECT ?,i.library_id,'sha256:'||i.expected_sha256,'face_region',json_object(
  'index',e.source_index,'x',e.x,'y',e.y,'width',e.width,'height',e.height,'confidence',e.source_confidence,
  'detector_id',e.source_detector_id,'detector_revision',e.source_detector_revision,'created_at',e.source_created_at,
  'subject_kind',e.source_subject_kind,'subject_label',e.source_subject_label,'subject_normalized_label',e.source_subject_normalized_label,
  'source_evidence_package_fingerprint',e.source_package_fingerprint,'source_evidence_record_sequence',e.source_record_sequence)
FROM photo_data_export_item i JOIN photo_imported_region_evidence e ON e.library_id=i.library_id AND e.asset_id=i.asset_id AND e.region_kind='face'
WHERE i.run_id=? ORDER BY i.asset_id,e.source_index,e.imported_at,e.source_package_fingerprint,e.source_record_sequence`,
		`INSERT INTO photo_data_export_record(run_id,library_id,asset_key,record_kind,payload_json)
SELECT ?,i.library_id,'sha256:'||i.expected_sha256,'pet_region',json_object(
  'index',e.source_index,'x',e.x,'y',e.y,'width',e.width,'height',e.height,'label',e.source_label,'confidence',e.source_confidence,
  'model_id',e.source_model_id,'model_version',e.source_model_version,'created_at',e.source_created_at,
  'subject_kind',e.source_subject_kind,'subject_label',e.source_subject_label,'subject_normalized_label',e.source_subject_normalized_label,
  'source_evidence_package_fingerprint',e.source_package_fingerprint,'source_evidence_record_sequence',e.source_record_sequence)
FROM photo_data_export_item i JOIN photo_imported_region_evidence e ON e.library_id=i.library_id AND e.asset_id=i.asset_id AND e.region_kind='pet'
WHERE i.run_id=? ORDER BY i.asset_id,e.source_index,e.imported_at,e.source_package_fingerprint,e.source_record_sequence`,
		`INSERT INTO photo_data_export_record(run_id,library_id,asset_key,record_kind,payload_json)
SELECT ?,i.library_id,'sha256:'||i.expected_sha256,'album',json_object('label',al.label,'normalized_label',al.label_key,'added_at',aa.added_at)
FROM photo_data_export_item i JOIN photo_album_asset aa ON aa.library_id=i.library_id AND aa.asset_id=i.asset_id
JOIN photo_album al ON al.id=aa.album_id AND al.library_id=aa.library_id
WHERE i.run_id=? ORDER BY i.asset_id,al.label_key`,
	}
	var total int64
	for _, statement := range statements {
		result, err := tx.ExecContext(ctx, statement, runID, runID)
		if err != nil {
			return 0, fmt.Errorf("photo library: snapshot export relationships: %w", err)
		}
		count, err := result.RowsAffected()
		if err != nil {
			return 0, err
		}
		total += count
	}
	return total, nil
}

func (r *SQLRepository) GetPhotoDataExport(ctx context.Context, owner, libraryID, runID string) (PhotoDataExportRun, error) {
	var run PhotoDataExportRun
	var created string
	err := r.db.QueryRowContext(ctx, `SELECT r.id,r.library_id,r.format_version,r.catalog_snapshot_version,r.record_count,r.status,r.library_name,r.timezone,r.total_count,r.created_at
FROM photo_data_export_run r JOIN photo_library l ON l.id=r.library_id WHERE l.owner_key=? AND r.library_id=? AND r.id=?`, owner, libraryID, runID).
		Scan(&run.ID, &run.LibraryID, &run.FormatVersion, &run.CatalogSnapshotVersion, &run.RecordCount, &run.Status, &run.LibraryName, &run.Timezone, &run.Total, &created)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return PhotoDataExportRun{}, ErrNotFound
		}
		return PhotoDataExportRun{}, err
	}
	run.CreatedAt, _ = time.Parse(timestampFormat, created)
	return run, nil
}

func (r *SQLRepository) GetPhotoDataExportConfiguration(ctx context.Context, owner, libraryID, runID string) (json.RawMessage, error) {
	var configuration string
	var snapshotVersion int
	err := r.db.QueryRowContext(ctx, `SELECT r.configuration_json,r.catalog_snapshot_version
FROM photo_data_export_run r JOIN photo_library l ON l.id=r.library_id
WHERE l.owner_key=? AND r.library_id=? AND r.id=?`, owner, libraryID, runID).Scan(&configuration, &snapshotVersion)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	if snapshotVersion != 1 || configuration == "" || !json.Valid([]byte(configuration)) {
		return nil, ErrDataExportSnapshotUnavailable
	}
	return json.RawMessage(configuration), nil
}

func (r *SQLRepository) ListPhotoDataExportRecords(ctx context.Context, owner, libraryID, runID string, limit int, rawCursor string) ([]PhotoDataExportRecord, string, error) {
	if limit < 1 || limit > maxPageSize {
		return nil, "", ErrInvalid
	}
	run, err := r.GetPhotoDataExport(ctx, owner, libraryID, runID)
	if err != nil {
		return nil, "", err
	}
	if run.CatalogSnapshotVersion != 1 {
		return nil, "", ErrDataExportSnapshotUnavailable
	}
	sequence := int64(0)
	if rawCursor != "" {
		encoded, err := base64.RawURLEncoding.DecodeString(rawCursor)
		var cursor dataExportRecordCursor
		if err != nil || len(encoded) > 2048 || json.Unmarshal(encoded, &cursor) != nil || cursor.Version != 1 || cursor.LibraryID != libraryID || cursor.RunID != runID || cursor.Sequence < 1 {
			return nil, "", ErrInvalidCursor
		}
		sequence = cursor.Sequence
	}
	rows, err := r.db.QueryContext(ctx, `SELECT rec.sequence,rec.asset_key,rec.record_kind,rec.payload_json
FROM photo_data_export_record rec JOIN photo_data_export_run run ON run.id=rec.run_id AND run.library_id=rec.library_id
JOIN photo_library l ON l.id=run.library_id WHERE l.owner_key=? AND run.library_id=? AND run.id=? AND rec.sequence>?
ORDER BY rec.sequence LIMIT ?`, owner, libraryID, runID, sequence, limit+1)
	if err != nil {
		return nil, "", err
	}
	defer rows.Close()
	type sequencedRecord struct {
		sequence int64
		record   PhotoDataExportRecord
	}
	items := make([]sequencedRecord, 0, limit+1)
	for rows.Next() {
		var item sequencedRecord
		var payload string
		if err := rows.Scan(&item.sequence, &item.record.AssetKey, &item.record.Kind, &payload); err != nil {
			return nil, "", err
		}
		if !json.Valid([]byte(payload)) {
			return nil, "", ErrConfigurationExportInconsistent
		}
		item.record.Payload = json.RawMessage(payload)
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, "", err
	}
	next := ""
	if len(items) > limit {
		last := items[limit-1]
		encoded, _ := json.Marshal(dataExportRecordCursor{Version: 1, LibraryID: libraryID, RunID: runID, Sequence: last.sequence})
		next = base64.RawURLEncoding.EncodeToString(encoded)
		items = items[:limit]
	}
	result := make([]PhotoDataExportRecord, len(items))
	for i := range items {
		result[i] = items[i].record
	}
	return result, next, nil
}

func (r *SQLRepository) ListPhotoDataExports(ctx context.Context, owner, libraryID string, limit int, rawCursor string) ([]PhotoDataExportRun, string, error) {
	if limit < 1 || limit > maxPageSize {
		return nil, "", ErrInvalid
	}
	cursor := dataExportRunCursor{}
	if rawCursor != "" {
		b, err := base64.RawURLEncoding.DecodeString(rawCursor)
		if err != nil || len(b) > 2048 || json.Unmarshal(b, &cursor) != nil || cursor.Version != 1 || cursor.LibraryID != libraryID || cursor.ID == "" {
			return nil, "", ErrInvalidCursor
		}
		if _, err := time.Parse(timestampFormat, cursor.CreatedAt); err != nil {
			return nil, "", ErrInvalidCursor
		}
	}
	query := `SELECT r.id,r.library_id,r.format_version,r.catalog_snapshot_version,r.record_count,r.status,r.library_name,r.timezone,r.total_count,r.created_at
FROM photo_data_export_run r JOIN photo_library l ON l.id=r.library_id
WHERE l.owner_key=? AND r.library_id=?`
	args := []any{owner, libraryID}
	if rawCursor != "" {
		query += ` AND (r.created_at<? OR (r.created_at=? AND r.id<?))`
		args = append(args, cursor.CreatedAt, cursor.CreatedAt, cursor.ID)
	}
	query += ` ORDER BY r.created_at DESC,r.id DESC LIMIT ?`
	args = append(args, limit+1)
	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, "", err
	}
	defer rows.Close()
	runs := make([]PhotoDataExportRun, 0, limit+1)
	for rows.Next() {
		var run PhotoDataExportRun
		var created string
		if err := rows.Scan(&run.ID, &run.LibraryID, &run.FormatVersion, &run.CatalogSnapshotVersion, &run.RecordCount, &run.Status, &run.LibraryName, &run.Timezone, &run.Total, &created); err != nil {
			return nil, "", err
		}
		run.CreatedAt, _ = time.Parse(timestampFormat, created)
		runs = append(runs, run)
	}
	if err := rows.Err(); err != nil {
		return nil, "", err
	}
	next := ""
	if len(runs) > limit {
		last := runs[limit-1]
		b, _ := json.Marshal(dataExportRunCursor{Version: 1, LibraryID: libraryID, CreatedAt: last.CreatedAt.Format(timestampFormat), ID: last.ID})
		next = base64.RawURLEncoding.EncodeToString(b)
		runs = runs[:limit]
	}
	return runs, next, nil
}

func (r *SQLRepository) ListPhotoDataExportItems(ctx context.Context, owner, libraryID, runID string, limit int, rawCursor string) ([]PhotoDataExportItem, string, error) {
	if limit < 1 || limit > maxPageSize {
		return nil, "", ErrInvalid
	}
	if _, err := r.GetPhotoDataExport(ctx, owner, libraryID, runID); err != nil {
		return nil, "", err
	}
	lastAssetID := ""
	if rawCursor != "" {
		b, err := base64.RawURLEncoding.DecodeString(rawCursor)
		var cursor dataExportItemCursor
		if err != nil || len(b) > 2048 || json.Unmarshal(b, &cursor) != nil || cursor.Version != 1 || cursor.LibraryID != libraryID || cursor.RunID != runID || cursor.AssetID == "" {
			return nil, "", ErrInvalidCursor
		}
		lastAssetID = cursor.AssetID
	}
	rows, err := r.db.QueryContext(ctx, `SELECT i.asset_id,i.expected_sha256,i.size_bytes,i.media_kind,i.media_type,i.format,i.width,i.height,i.orientation,i.metadata_json,i.capture_time_utc,i.imported_at,i.relative_path,i.lifecycle_state
FROM photo_data_export_item i JOIN photo_data_export_run r ON r.id=i.run_id JOIN photo_library l ON l.id=r.library_id
WHERE l.owner_key=? AND r.library_id=? AND r.id=? AND i.asset_id>?
ORDER BY i.asset_id LIMIT ?`, owner, libraryID, runID, lastAssetID, limit+1)
	if err != nil {
		return nil, "", err
	}
	defer rows.Close()
	items := make([]PhotoDataExportItem, 0, limit+1)
	for rows.Next() {
		var item PhotoDataExportItem
		var metadata, imported string
		if err := rows.Scan(&item.AssetID, &item.ExpectedSHA256, &item.SizeBytes, &item.MediaKind, &item.MediaType, &item.Format, &item.Width, &item.Height, &item.Orientation, &metadata, &item.CaptureTimeUTC, &imported, &item.RelativePath, &item.LifecycleState); err != nil {
			return nil, "", err
		}
		item.MetadataJSON = json.RawMessage(metadata)
		item.ImportedAt, _ = time.Parse(timestampFormat, imported)
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, "", err
	}
	next := ""
	if len(items) > limit {
		last := items[limit-1]
		b, _ := json.Marshal(dataExportItemCursor{Version: 1, LibraryID: libraryID, RunID: runID, AssetID: last.AssetID})
		next = base64.RawURLEncoding.EncodeToString(b)
		items = items[:limit]
	}
	return items, next, nil
}

func (r *SQLRepository) GetPhotoDataExportItem(ctx context.Context, owner, libraryID, runID, assetID string) (PhotoDataExportItem, error) {
	var item PhotoDataExportItem
	var metadata, imported string
	err := r.db.QueryRowContext(ctx, `SELECT i.asset_id,i.expected_sha256,i.size_bytes,i.media_kind,i.media_type,i.format,i.width,i.height,i.orientation,i.metadata_json,i.capture_time_utc,i.imported_at,i.relative_path,i.lifecycle_state
FROM photo_data_export_item i JOIN photo_data_export_run r ON r.id=i.run_id JOIN photo_library l ON l.id=r.library_id
WHERE l.owner_key=? AND r.library_id=? AND r.id=? AND i.asset_id=?`, owner, libraryID, runID, assetID).
		Scan(&item.AssetID, &item.ExpectedSHA256, &item.SizeBytes, &item.MediaKind, &item.MediaType, &item.Format, &item.Width, &item.Height, &item.Orientation, &metadata, &item.CaptureTimeUTC, &imported, &item.RelativePath, &item.LifecycleState)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return PhotoDataExportItem{}, ErrNotFound
		}
		return PhotoDataExportItem{}, err
	}
	item.MetadataJSON = json.RawMessage(metadata)
	item.ImportedAt, _ = time.Parse(timestampFormat, imported)
	return item, nil
}

func (r *SQLRepository) DeletePhotoDataExport(ctx context.Context, owner, libraryID, runID string) error {
	txDriver, ok := r.db.(sqlTransactor)
	if !ok {
		return fmt.Errorf("photo data export requires transactional database")
	}
	tx, err := txDriver.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var exists int
	if err := tx.QueryRowContext(ctx, `SELECT 1 FROM photo_data_export_run r JOIN photo_library l ON l.id=r.library_id WHERE l.owner_key=? AND r.library_id=? AND r.id=?`, owner, libraryID, runID).Scan(&exists); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM photo_data_export_run WHERE id=? AND library_id=?`, runID, libraryID); err != nil {
		return err
	}
	if err := recordLibraryAudit(ctx, tx, libraryID, "photo_data_export_snapshot_deleted", runID, "", 0, "metadata_only"); err != nil {
		return err
	}
	return tx.Commit()
}
