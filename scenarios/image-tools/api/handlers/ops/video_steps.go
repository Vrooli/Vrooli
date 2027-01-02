package ops

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"math"
	"mime/multipart"

	"image-tools/internal/jobs"
	"image-tools/internal/steps"
	"image-tools/internal/storage"
	"image-tools/internal/video"
)

// ClipSteps and the original video URLs both submit one native step. Jobs owns
// the operation ID, persistence, cancellation, worker and decision lifecycle.
func ClipSteps(queue retainedJobQueue, store *storage.Store, modeled *ModeledClips) steps.Submit {
	h := videoJobs{modeled: modeled, store: store}
	if modeled != nil {
		h.gate = modeled.Gate
	}
	return func(ctx context.Context, s steps.Submission) (string, error) {
		if len(s.Params) > videoParamsBytes {
			return "", errors.New("clip settings are too large")
		}
		if s.Seed < 0 || s.Seed > math.MaxUint32 {
			return "", errors.New("clip seed must fit an unsigned 32-bit value")
		}
		job, err := h.enqueue(ctx, queue, s, nil, true)
		return job.ID, err
	}
}

var modelUnavailable = rejectClip(503, "This video operation needs a qualified model profile")
var clipConflict = rejectClip(409, "Operation id already names a different request")

func (h videoJobs) enqueue(ctx context.Context, q retainedJobQueue, s steps.Submission, parts *multipart.Reader, revision bool) (jobs.Job, error) {
	p, err := decodeClip(ctx, s.Operation, s.Params, false)
	if err != nil {
		return jobs.Job{}, err
	}
	if revision {
		if err := p.useRetained(ctx, h, s); err != nil {
			return jobs.Job{}, err
		}
	}
	var uploads *clipUpload
	if p.Generate == nil {
		if _, err := video.Discover(); err != nil {
			return jobs.Job{}, rejectClip(503, "Local video requires ffmpeg and ffprobe on PATH")
		}
		if err := p.admitRequest(ctx, h); err != nil {
			return jobs.Job{}, err
		}
		if parts != nil {
			uploads, err = h.ingest(ctx, p, parts)
			if err != nil {
				return jobs.Job{}, err
			}
			defer uploads.finish()
			ctx = uploads.ctx
		}
	}
	return p.queue(ctx, h, q, s.OperationID, uploads)
}

func (p *clipCommand) useRetained(ctx context.Context, h videoJobs, s steps.Submission) error {
	if p.Generate != nil {
		p.Generate.Seed = uint32(s.Seed)
		if s.Model != "" {
			p.Generate.ModelID = s.Model
		}
		return nil
	}
	if s.ReferenceRef != "" && !storage.CanReadArtifact(s.ReferenceRef) {
		return errors.New("choose a stored reference")
	}
	if requiresClipModel(s.Operation) && s.Model != "" && (!h.modeled.enabled(s.Operation) || h.modeled.Profiles[s.Operation].ModelID != s.Model) {
		return errors.New("this clip model changed. Choose the current profile")
	}
	if p.Conditioned != nil {
		p.Conditioned.Seed = uint32(s.Seed)
	}
	p.Input, p.FromRevision = s.InputRef, true
	if p.pair() {
		p.NextInput = s.ReferenceRef
	}
	if p.imagePart() != "" {
		p.Reference = s.ReferenceRef
	}
	if err := p.validateMedia(); err != nil {
		return err
	}
	if p.Reference != "" {
		_, err := h.attachment(ctx, p.Reference, p.Face == nil)
		return err
	}
	return nil
}

func (p *clipCommand) admitRequest(ctx context.Context, h videoJobs) error {
	if !requiresClipModel(p.operation) {
		return nil
	}
	profile, _, err := h.modeled.requirements(ctx, p)
	if err != nil {
		return err
	}
	if h.gate == nil || !h.gate.AllowRate() {
		return rejectClip(429, "modeled video rate limit reached")
	}
	if p.Generate != nil {
		p.GeneratorID = profile.ModelID
	}
	return nil
}

// Fingerprint the caller's choices before binding a generation default. This
// lets a retry find its accepted job even after the default model changes.
func (p *clipCommand) queue(ctx context.Context, h videoJobs, q retainedJobQueue, id string, uploads *clipUpload) (jobs.Job, error) {
	raw, err := json.Marshal(p.videoPayload)
	if err != nil {
		return jobs.Job{}, err
	}
	fingerprint := sha256.Sum256(raw)
	spec := jobs.Spec{Operation: p.operation, Lane: jobs.LaneCPU, Payload: raw, ClientOperationID: id, RequestFingerprint: hex.EncodeToString(fingerprint[:])}
	prior, err := q.GetByClientOperation(ctx, id)
	if err == nil {
		if prior.Operation != p.operation || prior.RequestFingerprint != spec.RequestFingerprint {
			return jobs.Job{}, clipConflict
		}
		return prior, nil
	}
	if !errors.Is(err, jobs.ErrNotFound) {
		return jobs.Job{}, rejectClip(500, "Could not inspect the saved operation")
	}
	if p.Generate != nil {
		if err := p.admitRequest(ctx, h); err != nil {
			return jobs.Job{}, err
		}
		spec.Payload, err = json.Marshal(p.videoPayload)
		if err != nil {
			return jobs.Job{}, err
		}
		spec.ExecutionTimeoutSeconds = 1800
	} else {
		slow := p.Edit.Deblur || requiresClipModel(p.operation) || p.OCR != nil
		spec.ExecutionTimeoutSeconds = videoExecutionTimeout(p.operation, slow, h.gate != nil && h.gate.Policy().RequiresMinorReview(p.operation))
	}
	if uploads != nil {
		if err := uploads.retain(h); err != nil {
			return jobs.Job{}, err
		}
	}
	job, err := q.Submit(ctx, spec)
	if errors.Is(err, jobs.ErrIdempotencyConflict) {
		return jobs.Job{}, clipConflict
	}
	return job, err
}

// A reviewed stream or a 96-frame CPU deblur can occupy hours.
func videoExecutionTimeout(operation string, slowRender, review bool) int {
	if review || operation == video.DeblurOperation {
		return videoReviewedTimeoutSeconds
	}
	if slowRender {
		return 900
	}
	return 300
}
