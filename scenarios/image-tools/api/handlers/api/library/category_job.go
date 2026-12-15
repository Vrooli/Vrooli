package library

import (
	"context"
	"encoding/json"

	internalai "image-tools/internal/ai"
	internaljobs "image-tools/internal/jobs"
	internallibrary "image-tools/internal/library"
)

type categoryJobVerifier struct{ jobs *internaljobs.Manager }

func NewCategoryJobVerifier(jobs *internaljobs.Manager) internallibrary.DerivedJobVerifier {
	return categoryJobVerifier{jobs: jobs}
}

func (v categoryJobVerifier) VerifyCategoryJob(ctx context.Context, jobID, inputBlobRef, modelID string) (internallibrary.CategoryJobProvenance, error) {
	if v.jobs == nil || jobID == "" || inputBlobRef == "" || modelID == "" {
		return internallibrary.CategoryJobProvenance{}, internallibrary.ErrInvalid
	}
	job, err := v.jobs.Get(ctx, jobID)
	if err != nil {
		return internallibrary.CategoryJobProvenance{}, internallibrary.ErrNotFound
	}
	if job.Operation != "tagging" || job.State != internaljobs.StateSucceeded || job.ResultRef == "" {
		return internallibrary.CategoryJobProvenance{}, internallibrary.ErrInvalid
	}
	var payload internalai.Payload
	if err := json.Unmarshal(job.Payload, &payload); err != nil {
		return internallibrary.CategoryJobProvenance{}, internallibrary.ErrInvalid
	}
	if payload.Operation != "tagging" || payload.InputKey != inputBlobRef || payload.ModelID != modelID || payload.AllowBYOK || payload.AutoAcquire ||
		payload.Route == nil || payload.Route.Choice != "local" || payload.Route.Fallback {
		return internallibrary.CategoryJobProvenance{}, internallibrary.ErrInvalid
	}
	modelVersion := job.Meta["model"]
	if modelVersion == "" {
		modelVersion = payload.ModelID
	}
	provenance := internallibrary.CategoryJobProvenance{
		ModelVersion: modelVersion, ResultRef: job.ResultRef,
		ArtifactIdentityStatus: "unavailable",
		ArtifactID:             job.Meta["gateway_artifact_id"],
		ArtifactRevision:       job.Meta["gateway_artifact_revision"],
		ArtifactDigestKind:     job.Meta["gateway_artifact_digest_kind"],
		ArtifactDigest:         job.Meta["gateway_artifact_digest"],
	}
	if provenance.ArtifactID != "" && provenance.ArtifactRevision != "" && provenance.ArtifactDigestKind != "" && provenance.ArtifactDigest != "" {
		provenance.ArtifactIdentityStatus = "verified"
		// The existing suggestion uniqueness contract keys by model_version.
		// Bind that version to the verified runtime content digest so a refreshed
		// tag creates a distinct suggestion instead of overwriting prior review.
		provenance.ModelVersion = modelVersion + "@" + provenance.ArtifactDigestKind + ":" + provenance.ArtifactDigest
	} else {
		provenance.ArtifactID = ""
		provenance.ArtifactRevision = ""
		provenance.ArtifactDigestKind = ""
		provenance.ArtifactDigest = ""
	}
	return provenance, nil
}

func (v categoryJobVerifier) VerifyObjectDetectionJob(ctx context.Context, jobID, inputBlobRef, modelID string) (string, string, error) {
	if v.jobs == nil || jobID == "" || inputBlobRef == "" || modelID == "" {
		return "", "", internallibrary.ErrInvalid
	}
	job, err := v.jobs.Get(ctx, jobID)
	if err != nil {
		return "", "", internallibrary.ErrNotFound
	}
	if job.Operation != "object_detection" || job.State != internaljobs.StateSucceeded || job.ResultRef == "" {
		return "", "", internallibrary.ErrInvalid
	}
	var payload internalai.Payload
	if err := json.Unmarshal(job.Payload, &payload); err != nil {
		return "", "", internallibrary.ErrInvalid
	}
	if payload.Operation != "object_detection" || payload.InputKey != inputBlobRef || payload.ModelID != modelID || payload.AllowBYOK || payload.AutoAcquire ||
		payload.Route == nil || payload.Route.Choice != "local" || payload.Route.Fallback {
		return "", "", internallibrary.ErrInvalid
	}
	modelVersion := job.Meta["model"]
	if modelVersion == "" {
		modelVersion = payload.ModelID
	}
	return modelVersion, job.ResultRef, nil
}
