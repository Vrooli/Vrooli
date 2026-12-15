package library

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"

	"image-tools/internal/jobs"
	internallibrary "image-tools/internal/library"
)

type thumbnailIndexPayload struct {
	RunID string `json:"run_id"`
}

type thumbnailIndexJobSubmitter struct{ manager *jobs.Manager }

func NewThumbnailIndexJobSubmitter(manager *jobs.Manager) internallibrary.ThumbnailIndexJobSubmitter {
	if manager == nil {
		return nil
	}
	return thumbnailIndexJobSubmitter{manager: manager}
}

func (s thumbnailIndexJobSubmitter) SubmitThumbnailIndexJob(ctx context.Context, runID string, attempt int) (string, error) {
	payload, err := json.Marshal(thumbnailIndexPayload{RunID: runID})
	if err != nil {
		return "", err
	}
	fingerprint := sha256.Sum256([]byte(runID + ":" + jsonNumber(attempt) + ":v1"))
	job, err := s.manager.Submit(ctx, jobs.Spec{
		Operation:          internallibrary.PhotoThumbnailOperation,
		Payload:            payload,
		ClientOperationID:  "photo-thumbnail-index:" + runID + ":" + jsonNumber(attempt),
		RequestFingerprint: hex.EncodeToString(fingerprint[:]),
		EstimatedSeconds:   1,
	})
	if err != nil {
		return "", err
	}
	return job.ID, nil
}

func jsonNumber(value int) string {
	encoded, _ := json.Marshal(value)
	return string(encoded)
}
