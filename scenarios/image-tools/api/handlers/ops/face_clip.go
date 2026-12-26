package ops

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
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

func hasClipReference(operation string) bool {
	return operation == faceClipOperation || operation == video.AppearanceOperation
}

func (p referenceClipParams) valid(operation string) bool {
	if p.FPS < 1 || p.FPS > 60 || p.SourceFace < 0 || p.TargetFace < 0 {
		return false
	}
	if operation != video.AppearanceOperation {
		return len(p.Parts) == 0 && p.Prompt == ""
	}
	if len(p.Prompt) > 1024 || len(p.Parts) == 0 || len(p.Parts) > 2 || p.SourceFace != 0 || p.TargetFace != 0 {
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

func (f *ModeledClips) admit(ctx context.Context, job jobs.Job) (jobs.Admission, error) {
	if reason := schedule.MaintenanceReasonFor(f.MaintenanceFile, time.Now(), job.Priority == jobs.PriorityInteractive); reason != "" {
		return jobs.Admission{}, fmt.Errorf("%w: %s", jobs.ErrCapacityBusy, reason)
	}
	var payload videoPayload
	if err := json.Unmarshal(job.Payload, &payload); err != nil {
		return jobs.Admission{}, err
	}
	options := ai.ClipModelOptions{Hosted: f.Gate.Policy().Tier == safety.TierPublic}
	if f.Gate.Policy().RequiresMinorReview(job.Operation) {
		options.ReviewRAMBytes = f.ReviewRAMBytes
	}
	if job.Operation == video.GenerateOperation {
		if payload.Generate == nil {
			return jobs.Admission{}, errors.New("missing video generation parameters")
		}
		profile := f.Profiles[job.Operation]
		if payload.GeneratorID != "" {
			profile.ModelID = payload.GeneratorID
		}
		requireGPU, err := f.Engine.VideoGenerationRequirements(ctx, profile.ModelID, *payload.Generate)
		if err != nil {
			return jobs.Admission{}, err
		}
		options.RequireGPU = requireGPU
		return f.Engine.AdmitClipModel(ctx, job, profile, options)
	}
	if video.ConditionedGeneration(job.Operation) {
		if payload.Conditioned == nil || !payload.Conditioned.Consent {
			return jobs.Admission{}, errors.New("conditioned video generation requires parameters and consent")
		}
		if err := payload.Conditioned.Validate(); err != nil {
			return jobs.Admission{}, err
		}
		profile := f.Profiles[job.Operation]
		requireGPU, err := f.Engine.ConditionedVideoRequirements(ctx, profile.ModelID, job.Operation, *payload.Conditioned)
		if err != nil {
			return jobs.Admission{}, err
		}
		options.RequireGPU = requireGPU
		return f.Engine.AdmitClipModel(ctx, job, profile, options)
	}

	if job.Operation == video.DeblurOperation {
		if payload.Deblur == nil {
			return jobs.Admission{}, errors.New("clip deblur requires parameters")
		}
		if err := payload.Deblur.Validate(); err != nil {
			return jobs.Admission{}, err
		}
		return f.Engine.AdmitClipModel(ctx, job, f.Profiles[job.Operation], options)
	}
	if job.Operation == video.SegmentOperation {
		if payload.Segment == nil {
			return jobs.Admission{}, errors.New("clip segmentation requires point prompts")
		}
		if err := payload.Segment.Validate(); err != nil {
			return jobs.Admission{}, err
		}
		return f.Engine.AdmitClipModel(ctx, job, f.Profiles[job.Operation], options)
	}

	if payload.Face == nil || !payload.Face.Consent || !payload.Face.valid(job.Operation) {
		return jobs.Admission{}, errors.New("clip face swap requires valid parameters and consent")
	}
	profile := f.Profiles[job.Operation]
	if payload.Face.Prompt != "" && profile.AppearanceMethod != "vace" {
		return jobs.Admission{}, errors.New("the appearance prompt requires a VACE profile")
	}
	return f.Engine.AdmitClipModel(ctx, job, profile, options)
}

func (h videoJobs) transformReferenceClip(ctx context.Context, tools video.Tools, operation, work, input, output string, payload videoPayload, prepare func() (context.Context, error)) (video.Info, bool, error) {
	source, _, err := h.store.Get(ctx, payload.Reference)
	if err != nil {
		return video.Info{}, false, err
	}
	defer source.Close()
	data, err := io.ReadAll(io.LimitReader(source, maxClipReferenceBytes+1))
	if err != nil || len(data) == 0 || len(data) > maxClipReferenceBytes {
		return video.Info{}, false, errors.New("retained reference could not be read")
	}
	decision := h.gate.ReviewMinor(ctx, operation, [][]byte{data})
	if !decision.Allowed {
		return video.Info{}, false, fmt.Errorf("reference review: %s", decision.Reason)
	}
	reference := filepath.Join(work, "reference")
	if err := corestorage.WriteFileAtomic(reference, data, corestorage.SecretFilePerm); err != nil {
		return video.Info{}, false, err
	}
	ctx, err = prepare()
	if err != nil {
		return video.Info{}, false, err
	}
	if err := h.gate.RecordConsent(ctx, operation, safety.OpWeight(operation), "local clip inference"); err != nil {
		return video.Info{}, false, err
	}
	profile := h.modeled.Profiles[operation]
	return renderModeledClipWithFallback(ctx, output, func(runCtx context.Context) (video.Info, error) {
		worker, err := h.modeled.Engine.ClipModelWorker(runCtx, h.modeled.Python, reference, ai.ClipWorkerParams{
			SourceFace: payload.Face.SourceFace, TargetFace: payload.Face.TargetFace, Parts: payload.Face.Parts, Prompt: payload.Face.Prompt,
		})
		if err != nil {
			return video.Info{}, err
		}
		if operation == video.AppearanceOperation && profile.AppearanceMethod == "vace" {
			return tools.TransformClipBatch(runCtx, input, output, payload.Face.FPS, 25, worker)
		}
		if operation == video.FaceSwapOperation && profile.MotionCompensation {
			return tools.TransformFramesWithLookahead(runCtx, input, output, payload.Face.FPS, worker)
		}
		return tools.TransformFrames(runCtx, input, output, payload.Face.FPS, worker)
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
