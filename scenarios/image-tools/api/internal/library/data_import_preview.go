package library

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/google/uuid"

	"image-tools/internal/photocategories"
)

// Every legacy and package-v2 observation is owner-scoped, read-only and
// best effort. Only apply can save the results of a comparison.
func (r *SQLRepository) checkPreview(ctx context.Context, owner, library string, n int) error {
	if n > maxPhotoDataImportRecordsPerBatch {
		return ErrInvalid
	}
	return r.requireOwnedLibrary(ctx, owner, library)
}

var localObservations = map[string]string{
	"verified": "", "missing": "missing_local", "unavailable": "local_unavailable", "duplicate": "duplicate_package",
	"size_conflict": "local_size_conflict", "digest_conflict": "local_digest_conflict",
}

func (r *SQLRepository) PreviewPhotoDataImport(ctx context.Context, owner, library string, items []PhotoDataImportPreviewItem) ([]PhotoDataImportPreviewResult, error) {
	if err := r.checkPreview(ctx, owner, library, len(items)); err != nil {
		return nil, err
	}
	counts := map[string]int{}
	for _, item := range items {
		if !validOriginalIdentity(item.AssetKey, item.SHA256, item.SizeBytes) {
			return nil, ErrInvalid
		}
		counts[item.SHA256]++
	}
	results := make([]PhotoDataImportPreviewResult, len(items))
	for i, item := range items {
		outcome, ok := localObservations[item.LocalStatus]
		if !ok {
			return nil, ErrInvalid
		}
		if counts[item.SHA256] > 1 {
			outcome = "duplicate_package"
		}
		result := PhotoDataImportPreviewResult{AssetKey: item.AssetKey, ExpectedSHA256: item.SHA256, SizeBytes: item.SizeBytes, Outcome: outcome}
		if outcome == "" {
			match, err := matchOriginal(ctx, r.db, owner, library, item.SHA256, item.SizeBytes)
			if err != nil {
				return nil, err
			}
			result.Outcome, result.DestinationID = match.preview(), match.id
		}
		results[i] = result
	}
	return results, nil
}

func (r *SQLRepository) PreviewPhotoDataImportReferences(ctx context.Context, owner, library string, refs []PhotoDataImportReference) ([]PhotoDataImportReferenceResult, error) {
	if err := r.checkPreview(ctx, owner, library, len(refs)); err != nil {
		return nil, err
	}
	results := make([]PhotoDataImportReferenceResult, len(refs))
	for i, ref := range refs {
		if !ref.valid() {
			return nil, ErrInvalid
		}
		state, err := r.referenceState(ctx, owner, library, ref)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return nil, fmt.Errorf("resolve import reference: %w", err)
		}
		results[i] = PhotoDataImportReferenceResult{RecordSequence: ref.RecordSequence, AssetKey: ref.AssetKey, RecordKind: ref.RecordKind,
			ReferenceKind: ref.ReferenceKind, Label: ref.Label, DestinationFolderID: ref.DestinationFolderID,
			DestinationState: state, Outcome: ref.outcome(state)}
	}
	return results, nil
}

func (ref PhotoDataImportReference) outcome(state string) string {
	switch state {
	case "":
		if ref.ReferenceKind == "subject" && ref.RecordKind == "subject" {
			return "will_create_on_apply"
		}
		return "missing_reference"
	case "unsupported":
		return "unsupported_reference"
	case "archived":
		return "destination_conflict"
	case "active":
		if ref.SourceArchived && ref.DestinationFolderID == "" {
			return "destination_conflict"
		}
	}
	return "resolved"
}

// PreviewPhotoDataImportConfiguration validates a portable configuration with
// the same normalizer used by apply, then reports the destination rows that
// apply would create or replace. It performs no writes.
func (r *SQLRepository) PreviewPhotoDataImportConfiguration(ctx context.Context, owner, libraryID string, config PortableConfiguration, applyDetectionPolicies bool) ([]PhotoDataImportConfigurationConflict, error) {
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
	if config.Collection.Name != destination.Collection.Name {
		var taken bool
		err = r.db.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM photo_library WHERE owner_key=? AND name=? AND id<>?)", owner, config.Collection.Name, libraryID).Scan(&taken)
		if err != nil {
			return nil, err
		}
		if taken {
			add("collection", "name", "destination_name_conflict")
		} else {
			add("collection", "name", "will_update")
		}
	}
	for _, field := range []struct{ key, incoming, current string }{
		{"timezone", config.Collection.Timezone, destination.Collection.Timezone},
		{"default_metadata_policy", config.Collection.DefaultMetadataPolicy, destination.Collection.DefaultMetadataPolicy},
	} {
		if field.incoming != field.current {
			add("collection", field.key, "will_update")
		}
	}
	compareConfigurationEntries(config, destination, add)
	outcome := "policy_change_requires_explicit_choice"
	if applyDetectionPolicies {
		outcome = "will_change_detection_policy"
	}
	if config.Collection.FaceDetectionEnabled != destination.Collection.FaceDetectionEnabled {
		add("detection_policy", "face", outcome)
	}
	if config.Collection.PetDetectionEnabled != destination.Collection.PetDetectionEnabled {
		add("detection_policy", "pet", outcome)
	}
	return conflicts, nil
}

// PreviewPhotoDataImportAuthoredValues compares source reviews and explicit
// category overrides with same-digest destination assets. Notes are read only
// for this request and are never persisted by preview.
func (r *SQLRepository) PreviewPhotoDataImportAuthoredValues(ctx context.Context, owner, libraryID string, values []PhotoDataImportAuthoredValue) ([]PhotoDataImportAuthoredValueResult, error) {
	if err := r.checkPreview(ctx, owner, libraryID, len(values)); err != nil {
		return nil, err
	}
	results := make([]PhotoDataImportAuthoredValueResult, len(values))
	for i, value := range values {
		if !value.valid() {
			return nil, ErrInvalid
		}
		outcome, err := r.compareAuthored(ctx, libraryID, value)
		if err != nil {
			return nil, err
		}
		result := PhotoDataImportAuthoredValueResult{RecordSequence: value.RecordSequence, AssetKey: value.AssetKey, Kind: value.Kind, Outcome: outcome}
		if outcome == "conflict_owner_choice_required" {
			result.AvailableChoices = []string{"preserve_destination", "replace_destination"}
		}
		results[i] = result
	}
	return results, nil
}

func (r *SQLRepository) compareAuthored(ctx context.Context, library string, value PhotoDataImportAuthoredValue) (string, error) {
	var normalized []byte
	if value.CategoryOverride != nil {
		_, encoded, err := normalizeCategoryOverride(value.CategoryOverride.Categories)
		if err != nil {
			return "unsupported_source_category", nil
		}
		normalized = encoded
	}
	var id string
	err := r.db.QueryRowContext(ctx, "SELECT id FROM photo_asset WHERE library_id=? AND sha256=?", library, strings.TrimPrefix(value.AssetKey, "sha256:")).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return "no_destination_asset", nil
	}
	if err != nil {
		return "", err
	}
	if value.Review != nil {
		return compareReview(ctx, r.db, library, id, *value.Review)
	}
	return compareOverride(ctx, r.db, library, id, normalized)
}

func (value PhotoDataImportAuthoredValue) valid() bool {
	if value.RecordSequence < 1 || !validDataImportAssetKey(value.AssetKey) {
		return false
	}
	switch value.Kind {
	case "review":
		return value.Review != nil && value.CategoryOverride == nil && validTransferReview(*value.Review)
	case "category_override":
		return value.Review == nil && value.CategoryOverride != nil && value.CategoryOverride.valid()
	}
	return false
}

func (value PhotoDataImportOverrideValue) valid() bool {
	if !value.OverrideSet || len(value.Categories) > 10 {
		return false
	}
	seen := map[string]bool{}
	for _, label := range value.Categories {
		if !validTransferLabel(label, 64) || seen[label] {
			return false
		}
		seen[label] = true
	}
	return true
}

func photoImportReviewIsEmpty(review PhotoDataImportReviewValue) bool {
	return review.Rating == 0 && !review.Favorite && review.ReviewState == "unreviewed" && review.Note == ""
}

var referenceKinds = map[string][]string{
	"folder": {"location"}, "tag": {"tag"}, "album": {"album"},
	"subject":  {"subject", "face_region", "pet_region"},
	"category": {"category_suggestion", "category_override"},
}

func (ref PhotoDataImportReference) valid() bool {
	if ref.RecordSequence < 1 || !validDataImportAssetKey(ref.AssetKey) || !slices.Contains(referenceKinds[ref.ReferenceKind], ref.RecordKind) {
		return false
	}
	if ref.ReferenceKind == "folder" {
		return ref.validFolder()
	}
	if !validTransferLabel(ref.Label, 64) || ref.DestinationFolderID != "" || ref.SourceArchived {
		return false
	}
	if ref.ReferenceKind == "subject" {
		return ref.SubjectKind == "person" || ref.SubjectKind == "pet"
	}
	return ref.SubjectKind == ""
}

func (ref PhotoDataImportReference) validFolder() bool {
	if ref.DestinationFolderID != "" {
		if _, err := uuid.Parse(ref.DestinationFolderID); err != nil {
			return false
		}
	}
	return ref.SubjectKind == "" && validTransferLabel(ref.Label, maxFolderLabel)
}

func (r *SQLRepository) referenceState(ctx context.Context, owner, libraryID string, ref PhotoDataImportReference) (string, error) {
	var state string
	var err error
	switch ref.ReferenceKind {
	case "folder":
		const folderState = `SELECT CASE WHEN f.removed_at IS NULL THEN 'active' ELSE 'archived' END
 FROM photo_source_folder f JOIN photo_library l ON l.id=f.library_id
 WHERE f.library_id=? AND l.owner_key=?`
		if ref.DestinationFolderID != "" {
			err = r.db.QueryRowContext(ctx, folderState+" AND f.id=?", libraryID, owner, ref.DestinationFolderID).Scan(&state)
		} else {
			err = r.db.QueryRowContext(ctx, folderState+" AND f.label=?", libraryID, owner, ref.Label).Scan(&state)
		}
	case "tag":
		key := transferLabelKey(ref.Label)
		err = r.db.QueryRowContext(ctx, `SELECT 'present' FROM photo_tag WHERE library_id=? AND normalized_label=?`, libraryID, key).Scan(&state)
	case "album":
		key := transferLabelKey(ref.Label)
		err = r.db.QueryRowContext(ctx, `SELECT 'present' FROM photo_album WHERE library_id=? AND label_key=?`, libraryID, key).Scan(&state)
	case "subject":
		key := transferLabelKey(ref.Label)
		err = r.db.QueryRowContext(ctx, `SELECT 'present' FROM photo_subject WHERE library_id=? AND kind=? AND normalized_label=?`, libraryID, ref.SubjectKind, key).Scan(&state)
	case "category":
		if photocategories.IsKnown(ref.Label) {
			state, err = "supported", nil
		} else {
			state, err = "unsupported", nil
		}
	}
	return state, err
}

func compareConfigurationEntries(config, destination PortableConfiguration, add func(string, string, string)) {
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
		destViews[transferLabelKey(view.Label)] = struct{}{}
	}
	for _, view := range config.SavedViews {
		key := transferLabelKey(view.Label)
		if _, exists := destViews[key]; exists {
			add("saved_view", view.Label, "will_overwrite_query_filters_or_subject")
		} else {
			add("saved_view", view.Label, "will_create")
		}
		if view.Subject != nil {
			add("saved_view_subject", view.Label+" -> "+view.Subject.Kind+":"+view.Subject.Label, "resolved_by_configuration_subject_merge")
		}
	}
}
