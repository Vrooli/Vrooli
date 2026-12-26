package library

import (
	"context"
	"encoding/json"
	"strings"
)

// A source observation remains unverified. It cannot enable a detector,
// assert a local model result, name a local face or change a permission.
type transferEvidence struct {
	table, columns, event, detail string
	values                        []any
}

func evidenceFor(v any) transferEvidence {
	switch x := v.(type) {
	case *categoryLine:
		labels, _ := json.Marshal(x.EvidenceLabels)
		return transferEvidence{"photo_imported_category_evidence",
			"category,evidence_labels_json,source_confidence,source_model_id,source_model_version,source_artifact_identity_claim,source_artifact_id,source_artifact_revision,source_artifact_digest_kind,source_artifact_digest,source_review_state,source_created_at",
			"category_evidence_imported", "unverified_source",
			[]any{x.Category, string(labels), x.Confidence, x.ModelID, x.ModelVersion, x.ArtifactIdentityStatus, x.ArtifactID, x.ArtifactRevision, x.ArtifactDigestKind, x.ArtifactDigest, x.ReviewState, x.CreatedAt}}
	case *tagLine:
		removed := ""
		if x.RemovedAt != nil {
			removed = *x.RemovedAt
		}
		return transferEvidence{"photo_imported_tag_evidence",
			"label,normalized_label,source_assignment_source,source_confidence,source_model_id,source_review_state,source_created_at,source_removed_at",
			"tag_evidence_imported", "unverified_source", []any{x.Label, x.NormalizedLabel, x.AssignmentSource, x.Confidence, x.ModelID, x.ReviewState, x.CreatedAt, removed}}
	case *stateLine:
		return transferEvidence{"photo_imported_asset_state_evidence",
			"source_media_kind,source_media_type,source_format,source_width,source_height,source_orientation,source_metadata_json,source_capture_time_utc,source_imported_at,source_lifecycle_state",
			"asset_state_evidence_imported", "unverified_source",
			[]any{x.MediaKind, x.MediaType, x.Format, x.Width, x.Height, x.Orientation, string(x.Metadata), x.CaptureTimeUTC, x.ImportedAt, x.LifecycleState}}
	case *faceLine:
		return regionEvidence("face", x.regionBox, x.regionAssignment, &x.Confidence, x.DetectorID, x.DetectorRevision, "", "", "")
	case *petLine:
		return regionEvidence("pet", x.regionBox, x.regionAssignment, x.Confidence, "", "", x.Label, x.ModelID, x.ModelVersion)
	}
	return transferEvidence{}
}

func regionEvidence(kind string, box regionBox, who regionAssignment, score *float64, detector, revision, label, model, version string) transferEvidence {
	return transferEvidence{"photo_imported_region_evidence",
		"region_kind,source_index,x,y,width,height,source_confidence,source_detector_id,source_detector_revision,source_label,source_model_id,source_model_version,source_subject_kind,source_subject_label,source_subject_normalized_label,source_created_at",
		"region_evidence_imported", kind + "_unverified_source",
		[]any{kind, box.Index, box.X, box.Y, box.Width, box.Height, score, detector, revision, label, model, version, who.SubjectKind, who.SubjectLabel, who.SubjectNormalizedLabel, who.CreatedAt}}
}

func (b transferBatch) storeEvidence(ctx context.Context, asset string, p portableRecord) (string, error) {
	e := evidenceFor(p.value)
	if e.table == "" {
		return "", ErrInvalid
	}
	if p.origin == "" {
		p.origin, p.sequence = b.fingerprint, p.RecordSequence
	}
	// Only server constants supply SQL identifiers. Evidence identities
	// survive a second export. Reusing one with new content is a conflict.
	query := "INSERT INTO " + e.table + `(library_id,asset_id,source_package_fingerprint,source_record_sequence,source_asset_key,source_payload_sha256,evidence_status,` + e.columns + `,imported_at)
    VALUES(?,?,?,?,?,?,'unverified_source',` + strings.Repeat("?,", len(e.values)) + `?)
    ON CONFLICT(library_id,source_package_fingerprint,source_record_sequence) DO NOTHING`
	args := []any{b.library, asset, p.origin, p.sequence, p.AssetKey, p.evidence}
	args = append(args, e.values...)
	result, err := b.tx.ExecContext(ctx, query, append(args, b.stamp)...)
	if err != nil {
		return "", err
	}
	count, err := result.RowsAffected()
	if err != nil {
		return "", err
	}
	if count == 1 {
		return b.audit(ctx, e.event, asset, b.fingerprint, 1, e.detail)
	}
	var prior, hash string
	err = b.tx.QueryRowContext(ctx, "SELECT asset_id,source_payload_sha256 FROM "+e.table+" WHERE library_id=? AND source_package_fingerprint=? AND source_record_sequence=?", b.library, p.origin, p.sequence).Scan(&prior, &hash)
	if err != nil {
		return "", err
	}
	return sameAssignment(prior == asset && hash == p.evidence)
}
