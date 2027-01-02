package library

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/google/uuid"
)

func (r *SQLRepository) GetFacePolicy(ctx context.Context, ownerKey, libraryID string) (FacePolicy, error) {
	if err := r.requireOwnedLibrary(ctx, ownerKey, libraryID); err != nil {
		return FacePolicy{}, err
	}
	state, err := faceRegions.read(ctx, r.db, libraryID)
	return FacePolicy{Enabled: state.enabled, Revision: state.revision, UpdatedAt: state.updated}, err
}

func (r *SQLRepository) SetFaceDetectionEnabled(ctx context.Context, ownerKey, libraryID string, enabled bool) (FacePolicy, error) {
	change, err := withLibraryTx(ctx, r, ownerKey, libraryID, func(tx *sql.Tx) (policyChange, error) {
		return faceRegions.set(ctx, tx, libraryID, enabled, false)
	})
	return FacePolicy{Enabled: change.enabled, Revision: change.revision, UpdatedAt: change.updated}, err
}

func (r *SQLRepository) ReplaceFaceDetections(ctx context.Context, ownerKey, libraryID, assetID string, expectedRevision int64, detectorID, detectorRev string, faces []FaceGeometry) ([]FaceDetection, error) {
	if detectorID == "" || detectorRev == "" || len(faces) > 100 {
		return nil, ErrInvalid
	}
	for _, item := range faces {
		if !item.valid() {
			return nil, ErrInvalid
		}
	}
	return withLibraryTx(ctx, r, ownerKey, libraryID, func(tx *sql.Tx) ([]FaceDetection, error) {
		if err := faceRegions.replace(ctx, tx, libraryID, assetID, expectedRevision); err != nil {
			return nil, err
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
		return detections, nil
	})
}

func (r *SQLRepository) ListFaceDetections(ctx context.Context, ownerKey, libraryID, assetID string) ([]FaceDetection, error) {
	if err := r.requireOwnedAsset(ctx, ownerKey, libraryID, assetID); err != nil {
		return nil, err
	}
	policy, err := r.GetFacePolicy(ctx, ownerKey, libraryID)
	if err != nil || !policy.Enabled {
		return []FaceDetection{}, err
	}
	return libraryRows(ctx, r.db, scanFaceDetection, `SELECT f.id,f.library_id,f.asset_id,f.face_index,f.x,f.y,f.width,f.height,f.confidence,f.detector_id,f.detector_revision,
COALESCE(a.subject_id,''),COALESCE(s.label,''),f.created_at
FROM photo_face_detection f LEFT JOIN photo_face_subject a ON a.face_id=f.id AND a.library_id=f.library_id
LEFT JOIN photo_subject s ON s.id=a.subject_id AND s.library_id=a.library_id
WHERE f.library_id=? AND f.asset_id=? ORDER BY f.face_index`, libraryID, assetID)
}

func scanFaceDetection(row rowScanner) (item FaceDetection, err error) {
	var createdAt string
	err = row.Scan(&item.ID, &item.LibraryID, &item.AssetID, &item.Index, &item.X, &item.Y, &item.Width, &item.Height, &item.Confidence, &item.DetectorID, &item.DetectorRev, &item.SubjectID, &item.SubjectLabel, &createdAt)
	if err == nil {
		item.CreatedAt, err = time.Parse(timestampFormat, createdAt)
	}
	return
}

func (v FaceGeometry) valid() bool {
	return validSpan(v.X, v.Width) && validSpan(v.Y, v.Height) && validScore(v.Confidence)
}

func (r *SQLRepository) AssignFaceSubject(ctx context.Context, ownerKey, libraryID, assetID, faceID, subjectID string) error {
	return faceRegions.assign(ctx, r, ownerKey, libraryID, assetID, faceID, subjectID)
}

func (r *SQLRepository) RemoveFaceSubject(ctx context.Context, ownerKey, libraryID, assetID, faceID string) error {
	return faceRegions.remove(ctx, r, ownerKey, libraryID, assetID, faceID)
}
