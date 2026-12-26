package library

import (
	"cmp"
	"context"
	"encoding/json"

	"image-tools/internal/ai"
	"image-tools/internal/jobs"
	"image-tools/internal/library"
	"image-tools/internal/opid"
)

// Use the manager's owner-scoped read. A client-supplied job id, input or
// model cannot act as evidence without a matching successful local job.
type categoryJobVerifier func(context.Context, string) (jobs.Job, error)

func NewCategoryJobVerifier(manager *jobs.Manager) library.DerivedJobVerifier {
	if manager == nil {
		return categoryJobVerifier(nil)
	}
	return categoryJobVerifier(manager.Get)
}

func (get categoryJobVerifier) completed(ctx context.Context, operation, id, input, model string) (jobs.Job, error) {
	if get == nil || id == "" || input == "" || model == "" {
		return jobs.Job{}, library.ErrInvalid
	}
	job, err := get(ctx, id)
	if err != nil {
		return jobs.Job{}, library.ErrNotFound
	}
	if job.Operation != operation || job.State != jobs.StateSucceeded || job.ResultRef == "" || !matchesLocalInput(job, input, model) {
		return jobs.Job{}, library.ErrInvalid
	}
	return job, nil
}

func matchesLocalInput(job jobs.Job, input, model string) bool {
	var p ai.Payload
	return json.Unmarshal(job.Payload, &p) == nil && p.Operation == job.Operation && p.InputKey == input && p.ModelID == model &&
		!p.AllowBYOK && !p.AutoAcquire && p.Route != nil && p.Route.Choice == "local" && !p.Route.Fallback
}

func (v categoryJobVerifier) VerifyCategoryJob(ctx context.Context, id, input, model string) (library.CategoryJobProvenance, error) {
	job, err := v.completed(ctx, opid.Tagging, id, input, model)
	if err != nil {
		return library.CategoryJobProvenance{}, err
	}
	record := library.CategoryJobProvenance{ModelVersion: cmp.Or(job.Meta["model"], model), ResultRef: job.ResultRef, ArtifactIdentityStatus: "unavailable"}
	artifact, revision := job.Meta["gateway_artifact_id"], job.Meta["gateway_artifact_revision"]
	kind, digest := job.Meta["gateway_artifact_digest_kind"], job.Meta["gateway_artifact_digest"]
	if artifact != "" && revision != "" && kind != "" && digest != "" {
		// A refreshed runtime artifact gets a distinct version so a new
		// suggestion cannot overwrite the user's earlier review.
		record.ArtifactIdentityStatus = "verified"
		record.ArtifactID, record.ArtifactRevision = artifact, revision
		record.ArtifactDigestKind, record.ArtifactDigest = kind, digest
		record.ModelVersion += "@" + kind + ":" + digest
	}
	return record, nil
}

func (v categoryJobVerifier) VerifyObjectDetectionJob(ctx context.Context, id, input, model string) (string, string, error) {
	job, err := v.completed(ctx, opid.ObjectDetection, id, input, model)
	if err != nil {
		return "", "", err
	}
	return cmp.Or(job.Meta["model"], model), job.ResultRef, nil
}
