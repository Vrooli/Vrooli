package library

import (
	"context"
	"encoding/json"
	"time"
)

const maxImportedEvidencePage = 100

// Evidence stays attached to its destination photo. Each reader reports
// whether additional source observations were omitted at the display limit.
func evidenceRows[T any](ctx context.Context, r *SQLRepository, owner, library, id string, limit int, scan func(rowScanner) (T, error), query string, extra ...any) ([]T, bool, error) {
	if limit < 1 || limit > maxImportedEvidencePage {
		return nil, false, ErrInvalid
	}
	if err := r.requireOwnedAsset(ctx, owner, library, id); err != nil {
		return nil, false, err
	}
	args := append([]any{library, id, owner}, extra...)
	items, err := libraryRows(ctx, r.db, scan, query+" LIMIT ?", append(args, limit+1)...)
	if err != nil {
		return nil, false, err
	}
	if len(items) > limit {
		return items[:limit], true, nil
	}
	return items, false, nil
}

func (r *SQLRepository) ListImportedCategoryEvidence(ctx context.Context, owner, library, id string, limit int) ([]ImportedCategoryEvidence, bool, error) {
	return evidenceRows(ctx, r, owner, library, id, limit, readCategoryEvidence, `SELECT e.evidence_status,e.category,e.evidence_labels_json,e.source_confidence,e.source_model_id,e.source_model_version,
 e.source_artifact_identity_claim,e.source_artifact_id,e.source_artifact_revision,e.source_artifact_digest_kind,e.source_artifact_digest,
 e.source_review_state,e.source_created_at,e.source_package_fingerprint,e.source_record_sequence,e.imported_at
 FROM photo_imported_category_evidence e JOIN photo_library l ON l.id=e.library_id
 WHERE e.library_id=? AND e.asset_id=? AND l.owner_key=?
 ORDER BY e.category,e.imported_at,e.source_package_fingerprint,e.source_record_sequence`)
}

func readCategoryEvidence(row rowScanner) (ImportedCategoryEvidence, error) {
	var item ImportedCategoryEvidence
	var labels []byte
	var imported string
	err := row.Scan(&item.EvidenceStatus, &item.Category, &labels, &item.SourceConfidence, &item.SourceModelID, &item.SourceModelVersion,
		&item.SourceArtifactIdentityClaim, &item.SourceArtifactID, &item.SourceArtifactRevision, &item.SourceArtifactDigestKind, &item.SourceArtifactDigest,
		&item.SourceReviewState, &item.SourceCreatedAt, &item.SourcePackageFingerprint, &item.SourceRecordSequence, &imported)
	if err != nil {
		return item, err
	}
	if err = json.Unmarshal(labels, &item.EvidenceLabels); err != nil {
		return item, err
	}
	item.ImportedAt, err = time.Parse(timestampFormat, imported)
	return item, err
}

func (r *SQLRepository) ListImportedTagEvidence(ctx context.Context, owner, library, id string, limit int) ([]ImportedTagEvidence, bool, error) {
	return evidenceRows(ctx, r, owner, library, id, limit, readTagEvidence, `SELECT e.label,e.normalized_label,e.source_assignment_source,e.source_confidence,e.source_model_id,e.source_review_state,
 e.source_created_at,e.source_removed_at,e.evidence_status,e.source_package_fingerprint,e.source_record_sequence,e.imported_at
 FROM photo_imported_tag_evidence e JOIN photo_library l ON l.id=e.library_id
 WHERE e.library_id=? AND e.asset_id=? AND l.owner_key=?
 ORDER BY e.normalized_label,e.source_created_at,e.source_package_fingerprint,e.source_record_sequence`)
}

func readTagEvidence(row rowScanner) (ImportedTagEvidence, error) {
	var item ImportedTagEvidence
	var created, imported string
	err := row.Scan(&item.Label, &item.NormalizedLabel, &item.AssignmentSource, &item.Confidence, &item.ModelID, &item.ReviewState,
		&created, &item.RemovedAt, &item.EvidenceStatus, &item.SourcePackageFingerprint, &item.SourceRecordSequence, &imported)
	if err != nil {
		return item, err
	}
	item.CreatedAt, err = time.Parse(time.RFC3339Nano, created)
	if err != nil {
		return item, err
	}
	item.ImportedAt, err = time.Parse(timestampFormat, imported)
	return item, err
}

func (r *SQLRepository) ListImportedRegionEvidence(ctx context.Context, owner, library, id, kind string, limit int) ([]ImportedRegionEvidence, bool, error) {
	if kind != "face" && kind != "pet" {
		return nil, false, ErrInvalid
	}
	return evidenceRows(ctx, r, owner, library, id, limit, readRegionEvidence, `SELECT e.region_kind,e.evidence_status,e.source_index,e.x,e.y,e.width,e.height,e.source_confidence,e.source_detector_id,e.source_detector_revision,
 e.source_label,e.source_model_id,e.source_model_version,e.source_subject_kind,e.source_subject_label,e.source_subject_normalized_label,e.source_created_at,e.source_package_fingerprint,e.source_record_sequence
 FROM photo_imported_region_evidence e JOIN photo_library l ON l.id=e.library_id
 WHERE e.library_id=? AND e.asset_id=? AND l.owner_key=? AND e.region_kind=?
 ORDER BY e.source_index,e.imported_at,e.source_package_fingerprint,e.source_record_sequence`, kind)
}

func readRegionEvidence(row rowScanner) (ImportedRegionEvidence, error) {
	var item ImportedRegionEvidence
	err := row.Scan(&item.RegionKind, &item.EvidenceStatus, &item.Index, &item.X, &item.Y, &item.Width, &item.Height, &item.Confidence,
		&item.DetectorID, &item.DetectorRevision, &item.Label, &item.ModelID, &item.ModelVersion, &item.SubjectKind, &item.SubjectLabel,
		&item.SubjectNormalizedLabel, &item.SourceCreatedAt, &item.SourcePackageFingerprint, &item.SourceRecordSequence)
	return item, err
}

func (r *SQLRepository) ListImportedAssetStateEvidence(ctx context.Context, owner, library, id string, limit int) ([]ImportedAssetStateEvidence, bool, error) {
	return evidenceRows(ctx, r, owner, library, id, limit, readStateEvidence, `SELECT e.evidence_status,e.source_media_kind,e.source_media_type,e.source_format,e.source_width,e.source_height,e.source_orientation,
 e.source_metadata_json,e.source_capture_time_utc,e.source_imported_at,e.source_lifecycle_state,e.source_package_fingerprint,e.source_record_sequence,e.imported_at
 FROM photo_imported_asset_state_evidence e JOIN photo_library l ON l.id=e.library_id
 WHERE e.library_id=? AND e.asset_id=? AND l.owner_key=?
 ORDER BY e.imported_at,e.source_package_fingerprint,e.source_record_sequence`)
}

func readStateEvidence(row rowScanner) (ImportedAssetStateEvidence, error) {
	var item ImportedAssetStateEvidence
	var metadata []byte
	var source, imported string
	err := row.Scan(&item.EvidenceStatus, &item.SourceMediaKind, &item.SourceMediaType, &item.SourceFormat, &item.SourceWidth, &item.SourceHeight, &item.SourceOrientation,
		&metadata, &item.SourceCaptureTimeUTC, &source, &item.SourceLifecycleState, &item.SourcePackageFingerprint, &item.SourceRecordSequence, &imported)
	if err != nil {
		return item, err
	}
	item.SourceMetadata = metadata
	item.SourceImportedAt, err = time.Parse(time.RFC3339Nano, source)
	if err != nil {
		return item, err
	}
	item.ImportedAt, err = time.Parse(timestampFormat, imported)
	return item, err
}
