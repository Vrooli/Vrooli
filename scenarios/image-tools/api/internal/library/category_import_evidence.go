package library

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"
)

const maxImportedEvidencePage = 100

func (r *SQLRepository) ListImportedCategoryEvidence(ctx context.Context, ownerKey, libraryID, assetID string, limit int) ([]ImportedCategoryEvidence, bool, error) {
	if limit < 1 || limit > maxImportedEvidencePage {
		return nil, false, ErrInvalid
	}
	if err := r.requireOwnedAsset(ctx, ownerKey, libraryID, assetID); err != nil {
		return nil, false, err
	}
	rows, err := r.db.QueryContext(ctx, `SELECT e.evidence_status,e.category,e.evidence_labels_json,e.source_confidence,e.source_model_id,e.source_model_version,
e.source_artifact_identity_claim,e.source_artifact_id,e.source_artifact_revision,e.source_artifact_digest_kind,e.source_artifact_digest,
e.source_review_state,e.source_created_at,e.source_package_fingerprint,e.source_record_sequence,e.imported_at
FROM photo_imported_category_evidence e JOIN photo_library l ON l.id=e.library_id
WHERE e.library_id=? AND e.asset_id=? AND l.owner_key=?
	ORDER BY e.category,e.imported_at,e.source_package_fingerprint,e.source_record_sequence LIMIT ?`, libraryID, assetID, ownerKey, limit+1)
	if err != nil {
		return nil, false, fmt.Errorf("photo library: list imported category evidence: %w", err)
	}
	defer rows.Close()
	items := make([]ImportedCategoryEvidence, 0, limit+1)
	for rows.Next() {
		var item ImportedCategoryEvidence
		var evidenceJSON, importedAt string
		if err := rows.Scan(&item.EvidenceStatus, &item.Category, &evidenceJSON, &item.SourceConfidence, &item.SourceModelID, &item.SourceModelVersion,
			&item.SourceArtifactIdentityClaim, &item.SourceArtifactID, &item.SourceArtifactRevision, &item.SourceArtifactDigestKind, &item.SourceArtifactDigest,
			&item.SourceReviewState, &item.SourceCreatedAt, &item.SourcePackageFingerprint, &item.SourceRecordSequence, &importedAt); err != nil {
			return nil, false, fmt.Errorf("photo library: scan imported category evidence: %w", err)
		}
		if err := json.Unmarshal([]byte(evidenceJSON), &item.EvidenceLabels); err != nil {
			return nil, false, fmt.Errorf("photo library: decode imported category evidence labels: %w", err)
		}
		item.ImportedAt, err = time.Parse(timestampFormat, importedAt)
		if err != nil {
			return nil, false, fmt.Errorf("photo library: parse imported category evidence time: %w", err)
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, false, fmt.Errorf("photo library: read imported category evidence: %w", err)
	}
	truncated := len(items) > limit
	if truncated {
		items = items[:limit]
	}
	return items, truncated, nil
}

func (r *SQLRepository) ListImportedTagEvidence(ctx context.Context, ownerKey, libraryID, assetID string, limit int) ([]ImportedTagEvidence, bool, error) {
	if limit < 1 || limit > maxImportedEvidencePage {
		return nil, false, ErrInvalid
	}
	if err := r.requireOwnedAsset(ctx, ownerKey, libraryID, assetID); err != nil {
		return nil, false, err
	}
	rows, err := r.db.QueryContext(ctx, `SELECT e.label,e.normalized_label,e.source_assignment_source,e.source_confidence,e.source_model_id,e.source_review_state,
e.source_created_at,e.source_removed_at,e.evidence_status,e.source_package_fingerprint,e.source_record_sequence,e.imported_at
FROM photo_imported_tag_evidence e JOIN photo_library l ON l.id=e.library_id
WHERE e.library_id=? AND e.asset_id=? AND l.owner_key=?
ORDER BY e.normalized_label,e.source_created_at,e.source_package_fingerprint,e.source_record_sequence LIMIT ?`, libraryID, assetID, ownerKey, limit+1)
	if err != nil {
		return nil, false, fmt.Errorf("photo library: list imported tag evidence: %w", err)
	}
	defer rows.Close()
	items := make([]ImportedTagEvidence, 0, limit+1)
	for rows.Next() {
		var item ImportedTagEvidence
		var createdAt, importedAt string
		if err := rows.Scan(&item.Label, &item.NormalizedLabel, &item.AssignmentSource, &item.Confidence, &item.ModelID, &item.ReviewState,
			&createdAt, &item.RemovedAt, &item.EvidenceStatus, &item.SourcePackageFingerprint, &item.SourceRecordSequence, &importedAt); err != nil {
			return nil, false, fmt.Errorf("photo library: scan imported tag evidence: %w", err)
		}
		item.CreatedAt, err = time.Parse(timestampFormat, createdAt)
		if err != nil {
			return nil, false, fmt.Errorf("photo library: parse imported tag evidence time: %w", err)
		}
		item.ImportedAt, err = time.Parse(timestampFormat, importedAt)
		if err != nil {
			return nil, false, fmt.Errorf("photo library: parse imported tag evidence time: %w", err)
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, false, fmt.Errorf("photo library: read imported tag evidence: %w", err)
	}
	truncated := len(items) > limit
	if truncated {
		items = items[:limit]
	}
	return items, truncated, nil
}

func (r *SQLRepository) ListImportedRegionEvidence(ctx context.Context, ownerKey, libraryID, assetID, regionKind string, limit int) ([]ImportedRegionEvidence, bool, error) {
	if limit < 1 || limit > maxImportedEvidencePage || (regionKind != "face" && regionKind != "pet") {
		return nil, false, ErrInvalid
	}
	if err := r.requireOwnedAsset(ctx, ownerKey, libraryID, assetID); err != nil {
		return nil, false, err
	}
	rows, err := r.db.QueryContext(ctx, `SELECT evidence_status,source_index,x,y,width,height,source_confidence,source_detector_id,source_detector_revision,
source_label,source_model_id,source_model_version,source_subject_kind,source_subject_label,source_subject_normalized_label,source_created_at,source_package_fingerprint,source_record_sequence
FROM photo_imported_region_evidence WHERE library_id=? AND asset_id=? AND region_kind=?
ORDER BY source_index,imported_at,source_package_fingerprint,source_record_sequence LIMIT ?`, libraryID, assetID, regionKind, limit+1)
	if err != nil {
		return nil, false, fmt.Errorf("photo library: list imported region evidence: %w", err)
	}
	defer rows.Close()
	items := make([]ImportedRegionEvidence, 0, limit+1)
	for rows.Next() {
		var item ImportedRegionEvidence
		var confidence sql.NullFloat64
		if err := rows.Scan(&item.EvidenceStatus, &item.Index, &item.X, &item.Y, &item.Width, &item.Height, &confidence,
			&item.DetectorID, &item.DetectorRevision, &item.Label, &item.ModelID, &item.ModelVersion, &item.SubjectKind, &item.SubjectLabel,
			&item.SubjectNormalizedLabel, &item.SourceCreatedAt, &item.SourcePackageFingerprint, &item.SourceRecordSequence); err != nil {
			return nil, false, fmt.Errorf("photo library: scan imported region evidence: %w", err)
		}
		item.RegionKind = regionKind
		if confidence.Valid {
			value := confidence.Float64
			item.Confidence = &value
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, false, fmt.Errorf("photo library: read imported region evidence: %w", err)
	}
	truncated := len(items) > limit
	if truncated {
		items = items[:limit]
	}
	return items, truncated, nil
}

func (r *SQLRepository) ListImportedAssetStateEvidence(ctx context.Context, ownerKey, libraryID, assetID string, limit int) ([]ImportedAssetStateEvidence, bool, error) {
	if limit < 1 || limit > maxImportedEvidencePage {
		return nil, false, ErrInvalid
	}
	if err := r.requireOwnedAsset(ctx, ownerKey, libraryID, assetID); err != nil {
		return nil, false, err
	}
	rows, err := r.db.QueryContext(ctx, `SELECT evidence_status,source_media_kind,source_media_type,source_format,source_width,source_height,source_orientation,
source_metadata_json,source_capture_time_utc,source_imported_at,source_lifecycle_state,source_package_fingerprint,source_record_sequence,imported_at
FROM photo_imported_asset_state_evidence WHERE library_id=? AND asset_id=?
ORDER BY imported_at,source_package_fingerprint,source_record_sequence LIMIT ?`, libraryID, assetID, limit+1)
	if err != nil {
		return nil, false, fmt.Errorf("photo library: list imported asset-state evidence: %w", err)
	}
	defer rows.Close()
	items := make([]ImportedAssetStateEvidence, 0, limit+1)
	for rows.Next() {
		var item ImportedAssetStateEvidence
		var metadata, sourceImportedAt, importedAt string
		if err := rows.Scan(&item.EvidenceStatus, &item.SourceMediaKind, &item.SourceMediaType, &item.SourceFormat, &item.SourceWidth, &item.SourceHeight, &item.SourceOrientation,
			&metadata, &item.SourceCaptureTimeUTC, &sourceImportedAt, &item.SourceLifecycleState, &item.SourcePackageFingerprint, &item.SourceRecordSequence, &importedAt); err != nil {
			return nil, false, fmt.Errorf("photo library: scan imported asset-state evidence: %w", err)
		}
		item.SourceMetadata = json.RawMessage(metadata)
		item.SourceImportedAt, err = time.Parse(timestampFormat, sourceImportedAt)
		if err != nil {
			return nil, false, fmt.Errorf("photo library: parse source asset import time: %w", err)
		}
		item.ImportedAt, err = time.Parse(timestampFormat, importedAt)
		if err != nil {
			return nil, false, fmt.Errorf("photo library: parse imported asset-state time: %w", err)
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, false, fmt.Errorf("photo library: read imported asset-state evidence: %w", err)
	}
	truncated := len(items) > limit
	if truncated {
		items = items[:limit]
	}
	return items, truncated, nil
}
