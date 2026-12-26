package library

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
)

func (r *SQLRepository) GetPetDetectionPolicy(ctx context.Context, ownerKey, libraryID string) (PetDetectionPolicy, error) {
	if err := r.requireOwnedLibrary(ctx, ownerKey, libraryID); err != nil {
		return PetDetectionPolicy{}, err
	}
	state, err := petRegions.read(ctx, r.db, libraryID)
	return PetDetectionPolicy{Enabled: state.enabled, Revision: state.revision, UpdatedAt: state.updated, PendingJobCount: state.pending}, err
}

func (r *SQLRepository) SetPetDetectionEnabled(ctx context.Context, ownerKey, libraryID string, enabled bool) (PetDetectionPolicy, []string, error) {
	change, err := withLibraryTx(ctx, r, ownerKey, libraryID, func(tx *sql.Tx) (policyChange, error) {
		return petRegions.set(ctx, tx, libraryID, enabled, false)
	})
	return PetDetectionPolicy{Enabled: change.enabled, Revision: change.revision, UpdatedAt: change.updated}, change.cancel, err
}

func (r *SQLRepository) ReplacePetDetections(ctx context.Context, ownerKey, libraryID, assetID string, expectedRevision int64, modelID, modelVersion, sourceJobID string, detections []PetDetectionGeometry) ([]PetDetection, error) {
	if modelID == "" || sourceJobID == "" || len(detections) > 100 {
		return nil, ErrInvalid
	}
	for _, item := range detections {
		if !item.valid() {
			return nil, ErrInvalid
		}
	}
	return withLibraryTx(ctx, r, ownerKey, libraryID, func(tx *sql.Tx) ([]PetDetection, error) {
		if err := petRegions.replace(ctx, tx, libraryID, assetID, expectedRevision); err != nil {
			return nil, err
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
		_, err := clearTracking(ctx, tx, libraryID, sourceJobID, assetID)
		return items, err
	})
}

func (r *SQLRepository) ListPetDetections(ctx context.Context, ownerKey, libraryID, assetID string) ([]PetDetection, error) {
	if err := r.requireOwnedAsset(ctx, ownerKey, libraryID, assetID); err != nil {
		return nil, err
	}
	policy, err := r.GetPetDetectionPolicy(ctx, ownerKey, libraryID)
	if err != nil || !policy.Enabled {
		return []PetDetection{}, err
	}
	return libraryRows(ctx, r.db, scanPetDetection, `SELECT d.id,d.library_id,d.asset_id,d.detection_index,d.x,d.y,d.width,d.height,d.label,d.confidence,d.model_id,d.model_version,d.source_job_id,
COALESCE(a.subject_id,''),COALESCE(s.label,''),d.created_at FROM photo_pet_detection d
LEFT JOIN photo_pet_detection_subject a ON a.detection_id=d.id AND a.library_id=d.library_id AND a.asset_id=d.asset_id
LEFT JOIN photo_subject s ON s.id=a.subject_id AND s.library_id=a.library_id
WHERE d.library_id=? AND d.asset_id=? ORDER BY d.detection_index`, libraryID, assetID)
}

func scanPetDetection(row rowScanner) (item PetDetection, err error) {
	var createdAt string
	err = row.Scan(&item.ID, &item.LibraryID, &item.AssetID, &item.Index, &item.X, &item.Y, &item.Width, &item.Height, &item.Label, &item.Confidence, &item.ModelID, &item.ModelVersion, &item.SourceJobID, &item.SubjectID, &item.SubjectLabel, &createdAt)
	if err == nil {
		item.CreatedAt, err = time.Parse(timestampFormat, createdAt)
	}
	return
}

func (v PetDetectionGeometry) valid() bool {
	return validTransferLabel(strings.TrimSpace(v.Label), 80) && validSpan(v.X, v.Width) && validSpan(v.Y, v.Height) && (v.Confidence == nil || validScore(*v.Confidence))
}

func (r *SQLRepository) AssignPetSubject(ctx context.Context, ownerKey, libraryID, assetID, detectionID, subjectID string) error {
	return petRegions.assign(ctx, r, ownerKey, libraryID, assetID, detectionID, subjectID)
}

func (r *SQLRepository) RemovePetSubject(ctx context.Context, ownerKey, libraryID, assetID, detectionID string) error {
	return petRegions.remove(ctx, r, ownerKey, libraryID, assetID, detectionID)
}
