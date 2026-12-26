package ops

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"time"

	"github.com/vrooli/api-core/schedule"
	corestorage "github.com/vrooli/api-core/storage"

	"image-tools/internal/ai"
	"image-tools/internal/jobs"
	"image-tools/internal/safety"
	"image-tools/internal/video"
)

const (
	faceClipOperation     = video.FaceSwapOperation
	appearanceClipPath    = "/api/v1/video/appearance"
	faceClipPath          = "/api/v1/video/face-swap"
	maxClipReferenceBytes = 8 << 20
)

type modeledClipEngine interface {
	VideoGenerationRequirements(context.Context, string, video.GenerationRequest) (bool, error)
	GenerateClip(context.Context, video.Tools, video.GenerationRequest, string, string) (video.Info, error)
	ConditionedVideoRequirements(context.Context, string, string, video.Continuation) (bool, error)
	GenerateStillClip(context.Context, video.Tools, video.Continuation, string, string, string) (video.Info, bool, error)
	AdmitClipModel(context.Context, jobs.Job, ai.ClipModelProfile, ai.ClipModelOptions) (jobs.Admission, error)
	PrepareClipInference(context.Context) (context.Context, error)
	ClipModelWorker(context.Context, string, string, ai.ClipWorkerParams) (func(context.Context) *exec.Cmd, error)
}

type ModeledClips struct {
	Engine          modeledClipEngine
	AdmitOCRGPU     func(context.Context, jobs.Job, int64) (jobs.Admission, error)
	Profiles        map[string]ai.ClipModelProfile
	Python          string
	Gate            *safety.Gate
	MaintenanceFile string
	ReviewRAMBytes  int64
}

type referenceClipParams struct {
	FPS        int      `json:"fps"`
	Consent    bool     `json:"consent_affirmed"`
	SourceFace int      `json:"source_face,omitempty"`
	TargetFace int      `json:"target_face,omitempty"`
	Parts      []string `json:"parts,omitempty"`
	Prompt     string   `json:"prompt,omitempty"`
}

func (p referenceClipParams) valid(operation string) bool {
	if p.FPS < 1 || p.FPS > 60 || min(p.SourceFace, p.TargetFace) < 0 {
		return false
	}
	if operation != video.AppearanceOperation {
		return len(p.Parts) == 0 && p.Prompt == ""
	}
	if len(p.Prompt) > 1024 || len(p.Parts) == 0 || len(p.Parts) > 2 || max(p.SourceFace, p.TargetFace) > 0 {
		return false
	}
	for i, part := range p.Parts {
		if (part != "hair" && part != "upper-clothes") || slices.Contains(p.Parts[:i], part) {
			return false
		}
	}
	return true
}

func (f *ModeledClips) enabled(operation string) bool {
	if f == nil || f.Engine == nil || f.Gate == nil {
		return false
	}
	_, ok := f.Profiles[operation]
	return ok
}

func (f *ModeledClips) profile(p *clipCommand) (ai.ClipModelProfile, error) {
	if !f.enabled(p.operation) {
		return ai.ClipModelProfile{}, modelUnavailable
	}
	profile := f.Profiles[p.operation]
	if p.Face != nil && p.Face.Prompt != "" && profile.AppearanceMethod != "vace" {
		return profile, rejectClip(422, "the appearance prompt requires a VACE profile")
	}
	if p.Generate != nil {
		if p.GeneratorID != "" {
			profile.ModelID = p.GeneratorID
		} else if p.Generate.ModelID != "" {
			profile.ModelID = p.Generate.ModelID
		}
	}
	return profile, nil
}

// Admission rechecks the same job settings after a restart. An explicit
// generation model is pinned before submission and never silently rerouted.
func (f *ModeledClips) requirements(ctx context.Context, p *clipCommand) (ai.ClipModelProfile, bool, error) {
	profile, err := f.profile(p)
	if err != nil {
		return profile, false, err
	}
	var gpu bool
	switch {
	case p.Generate != nil:
		gpu, err = f.Engine.VideoGenerationRequirements(ctx, profile.ModelID, *p.Generate)
	case p.Conditioned != nil:
		gpu, err = f.Engine.ConditionedVideoRequirements(ctx, profile.ModelID, p.operation, *p.Conditioned)
	}
	if err != nil {
		return profile, false, &clipError{422, err}
	}
	if gpu && profile.ForceCPU {
		return profile, false, rejectClip(422, "this video generation request requires a GPU-enabled profile")
	}
	return profile, gpu, nil
}

func (f *ModeledClips) admit(ctx context.Context, job jobs.Job) (jobs.Admission, error) {
	if reason := schedule.MaintenanceReasonFor(f.MaintenanceFile, time.Now(), job.Priority == jobs.PriorityInteractive); reason != "" {
		return jobs.Admission{}, fmt.Errorf("%w: %s", jobs.ErrCapacityBusy, reason)
	}
	p, err := decodeClip(ctx, job.Operation, job.Payload, true)
	if err != nil {
		return jobs.Admission{}, err
	}
	profile, gpu, err := f.requirements(ctx, p)
	if err != nil {
		return jobs.Admission{}, err
	}
	policy := f.Gate.Policy()
	options := ai.ClipModelOptions{Hosted: policy.Tier == safety.TierPublic, RequireGPU: gpu}
	if policy.RequiresMinorReview(job.Operation) {
		options.ReviewRAMBytes = f.ReviewRAMBytes
	}
	return f.Engine.AdmitClipModel(ctx, job, profile, options)
}

func (r *clipRun) reference(p referenceClipParams) (video.Info, error) {
	source, err := r.attachment(r.ctx, r.Reference, false)
	if err != nil {
		return video.Info{}, err
	}
	data := source.Bytes
	if decision := r.gate.ReviewMinor(r.review, r.operation, [][]byte{data}); !decision.Allowed {
		return video.Info{}, fmt.Errorf("reference review: %s", decision.Reason)
	}
	reference := filepath.Join(r.dir, "reference")
	if err := corestorage.WriteFileAtomic(reference, data, corestorage.SecretFilePerm); err != nil {
		return video.Info{}, err
	}
	params := ai.ClipWorkerParams{SourceFace: p.SourceFace, TargetFace: p.TargetFace, Parts: p.Parts, Prompt: p.Prompt}
	return r.transform(reference, params, func(ctx context.Context, worker func(context.Context) *exec.Cmd) (video.Info, error) {
		profile := r.modeled.Profiles[r.operation]
		if r.operation == video.AppearanceOperation && profile.AppearanceMethod == "vace" {
			return r.tools.TransformClipBatch(ctx, r.input, r.output, p.FPS, 25, worker)
		}
		if r.operation == video.FaceSwapOperation && profile.MotionCompensation {
			return r.tools.TransformFramesWithLookahead(ctx, r.input, r.output, p.FPS, worker)
		}
		return r.tools.TransformFrames(ctx, r.input, r.output, p.FPS, worker)
	})
}

// A retry is safe only after the failed renderer removed its partial output.
// The original job's input, safety review, consent, and CPU/RAM leases remain.
func renderModeledClipWithFallback(ctx context.Context, output string, render func(context.Context) (video.Info, error)) (video.Info, bool, error) {
	return renderModeledClipWithRetry(ctx, output, render, ai.RetryModeledClipOnCPU)
}

func renderModeledClipWithRetry(ctx context.Context, output string, render func(context.Context) (video.Info, error), retryCPU func(context.Context, error) (context.Context, bool, error)) (video.Info, bool, error) {
	info, err := render(ctx)
	if err == nil {
		return info, false, nil
	}
	if errors.Is(err, video.ErrFrameCleanup) {
		return video.Info{}, false, err
	}
	if _, statErr := os.Lstat(output); !errors.Is(statErr, os.ErrNotExist) {
		return video.Info{}, false, err
	}
	cpuCtx, retry, retryErr := retryCPU(ctx, err)
	if !retry {
		return video.Info{}, false, retryErr
	}
	gpuErr := err
	info, err = render(cpuCtx)
	if err != nil {
		return video.Info{}, true, errors.Join(fmt.Errorf("GPU attempt: %w", gpuErr), fmt.Errorf("CPU retry: %w", err))
	}
	return info, true, nil
}
