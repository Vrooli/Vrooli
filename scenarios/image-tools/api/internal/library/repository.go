package library

import (
	"context"
)

type CategoryJobVerifier interface {
	VerifyCategoryJob(ctx context.Context, jobID, inputBlobRef, modelID string) (CategoryJobProvenance, error)
}

type CategoryJobProvenance struct {
	ModelVersion           string
	ResultRef              string
	ArtifactIdentityStatus string
	ArtifactID             string
	ArtifactRevision       string
	ArtifactDigestKind     string
	ArtifactDigest         string
}

type StoredAIJob struct {
	JobID            string `json:"job_id"`
	ModelID          string `json:"model_id"`
	Tier             string `json:"tier"`
	EstimatedSeconds int32  `json:"estimated_seconds"`
}

type StoredAIJobSubmitter interface {
	SubmitStoredAIJob(ctx context.Context, inputBlobRef, operationID, operation, modelID string) (StoredAIJob, error)
}

type JobCanceler interface {
	Cancel(ctx context.Context, id string) error
}

type ObjectDetectionJobVerifier interface {
	VerifyObjectDetectionJob(ctx context.Context, jobID, inputBlobRef, modelID string) (modelVersion, resultRef string, err error)
}

type DerivedJobVerifier interface {
	CategoryJobVerifier
	ObjectDetectionJobVerifier
}
