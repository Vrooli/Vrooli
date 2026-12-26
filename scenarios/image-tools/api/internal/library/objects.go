package library

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"strings"

	"github.com/google/uuid"
	"image-tools/internal/access"
	"image-tools/internal/opid"
)

const objectModel = "florence-2"

func readObjectLabels(result io.Reader, asset Asset) ([]string, []PetDetectionGeometry, error) {
	const limit = 256 << 10
	raw, err := io.ReadAll(io.LimitReader(result, limit+1))
	var output objectObservations
	if err != nil || len(raw) > limit || json.Unmarshal(raw, &output) != nil || output.Objects == nil && output.Detections == nil {
		return nil, nil, ErrInvalid
	}
	labels, boxes := output.oriented(asset)
	return labels, boxes, nil
}

type objectObservations struct {
	Objects []struct {
		Label string    `json:"label"`
		Box   []float64 `json:"box"`
	} `json:"objects"`
	Detections []struct {
		Label string    `json:"label"`
		Box   []float64 `json:"box"`
		Score *float64  `json:"score"`
	} `json:"detections"`
}

func (output objectObservations) oriented(asset Asset) ([]string, []PetDetectionGeometry) {
	labels := []string{}
	seen := map[string]bool{}
	geometries := make([]PetDetectionGeometry, 0, len(output.Objects)+len(output.Detections))
	appendBox := func(label string, box []float64, confidence *float64, orientedPixelSpace bool) {
		label = strings.TrimSpace(label)
		if !seen[label] && validTransferLabel(label, 80) {
			labels = append(labels, label)
			seen[label] = true
		}
		if !isAnimalDetectionLabel(label) || len(box) != 4 {
			return
		}
		x1, y1, x2, y2 := box[0], box[1], box[2], box[3]
		if orientedPixelSpace {
			// Florence consumes an EXIF-oriented PIL image and reports oriented pixels.
			x1 /= float64(asset.Width)
			x2 /= float64(asset.Width)
			y1 /= float64(asset.Height)
			y2 /= float64(asset.Height)
		} else {
			// The normalized detections form is used by raw-raster ONNX adapters.
			// Convert its encoded-image basis to the catalog's oriented basis.
			var width, height float64
			x1, y1, width, height = orientNormalizedRect(x1, y1, x2-x1, y2-y1, asset.Orientation)
			x2, y2 = x1+width, y1+height
		}
		x1 = math.Max(0, math.Min(1, x1))
		y1 = math.Max(0, math.Min(1, y1))
		x2 = math.Max(0, math.Min(1, x2))
		y2 = math.Max(0, math.Min(1, y2))
		if x2 <= x1 || y2 <= y1 {
			return
		}
		geometries = append(geometries, PetDetectionGeometry{X: x1, Y: y1, Width: x2 - x1, Height: y2 - y1, Label: label, Confidence: confidence})
	}
	for _, object := range output.Objects {
		appendBox(object.Label, object.Box, nil, true)
	}
	for _, detection := range output.Detections {
		appendBox(detection.Label, detection.Box, detection.Score, false)
	}
	return labels, geometries[:min(len(geometries), 100)]
}

func (h *HTTPHandler) objectDetectionAvailable() bool {
	return h.Local.Wait != nil && h.Local.Installed != nil && h.Local.Installed(objectModel) && h.jobSubmitter != nil && h.objectJobVerifier != nil
}

// An object detection result supplies ordinary search terms. Only an
// enabled pet policy authorizes a reservation and persisted animal boxes.
func (h *HTTPHandler) ObserveObjects(ctx context.Context, asset Asset) ([]string, error) {
	if !h.objectDetectionAvailable() {
		return nil, errUnavailable
	}
	owner := access.Owner(ctx)
	policy, err := h.repository.GetPetDetectionPolicy(ctx, owner, asset.LibraryID)
	if err != nil {
		return nil, err
	}
	track, err := h.shouldLocatePets(ctx, owner, asset, policy)
	if err != nil {
		return nil, err
	}
	job, err := h.runObjectJob(ctx, owner, asset, policy.Revision, track)
	if err != nil {
		return nil, err
	}
	result, err := h.verifiedObjects(ctx, asset, job.JobID, objectModel)
	if err != nil {
		return nil, err
	}
	if track {
		_, err = h.repository.ReplacePetDetections(ctx, owner, asset.LibraryID, asset.ID, policy.Revision, objectModel, result.version, job.JobID, result.boxes)
		if err != nil && !errors.Is(err, ErrPetPolicyDisabled) {
			return nil, err
		}
	}
	return result.labels, nil
}

func (h *HTTPHandler) runObjectJob(ctx context.Context, owner string, asset Asset, revision int64, track bool) (StoredAIJob, error) {
	var err error
	var job StoredAIJob
	op := uuid.NewString()
	if track {
		job, err = h.submitPetJob(ctx, owner, asset, revision, op)
	} else {
		job, err = h.jobSubmitter.SubmitStoredAIJob(ctx, asset.BlobRef, op, opid.ObjectDetection, objectModel)
	}
	if err != nil {
		return job, err
	}
	return job, h.Local.Wait(ctx, job.JobID)
}

func (h *HTTPHandler) shouldLocatePets(ctx context.Context, owner string, asset Asset, policy PetDetectionPolicy) (bool, error) {
	if !policy.Enabled {
		return false, nil
	}
	previous, err := h.repository.ListPetDetections(ctx, owner, asset.LibraryID, asset.ID)
	if err != nil || len(previous) != 0 {
		return false, err
	}
	if h.jobCanceler == nil {
		return false, errUnavailable
	}
	return true, nil
}

type objectResult struct {
	version string
	labels  []string
	boxes   []PetDetectionGeometry
}

// UI and background results must belong to the same original and model.
func (h *HTTPHandler) verifiedObjects(ctx context.Context, asset Asset, job, model string) (objectResult, error) {
	version, ref, err := h.objectJobVerifier.VerifyObjectDetectionJob(ctx, job, asset.BlobRef, model)
	if err != nil {
		return objectResult{}, err
	}
	src, _, err := h.blobs.Get(ctx, ref)
	if err != nil {
		return objectResult{}, ErrNotFound
	}
	defer src.Close()
	labels, boxes, err := readObjectLabels(src, asset)
	return objectResult{version, labels, boxes}, err
}

func (h *HTTPHandler) submitPetJob(ctx context.Context, owner string, asset Asset, revision int64, operationID string) (StoredAIJob, error) {
	if err := h.repository.ReservePetDetectionJob(ctx, owner, asset.LibraryID, asset.ID, revision, operationID); err != nil {
		return StoredAIJob{}, err
	}
	job, err := h.jobSubmitter.SubmitStoredAIJob(ctx, asset.BlobRef, operationID, opid.ObjectDetection, objectModel)
	cleanup := context.WithoutCancel(ctx)
	if err != nil {
		_ = h.repository.ReleasePetDetectionJobReservation(cleanup, owner, operationID)
		return StoredAIJob{}, err
	}
	if err = h.repository.BindPetDetectionJob(ctx, owner, asset.LibraryID, asset.ID, revision, operationID, job.JobID); err != nil {
		if cancelErr := h.jobCanceler.Cancel(cleanup, job.JobID); cancelErr != nil {
			trackErr := h.repository.TrackPetDetectionJobForCancellation(cleanup, owner, asset.LibraryID, asset.ID, revision, job.JobID)
			return StoredAIJob{}, fmt.Errorf("register pet detection: %w", errors.Join(err, cancelErr, trackErr))
		}
		_ = h.repository.ClearPetDetectionJob(cleanup, owner, asset.LibraryID, job.JobID)
		_ = h.repository.ReleasePetDetectionJobReservation(cleanup, owner, operationID)
		return StoredAIJob{}, err
	}
	return job, nil
}
