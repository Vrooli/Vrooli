package ai

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"strconv"

	"image-tools/internal/models"
	"image-tools/internal/video"
)

// ClipModelWorker builds the same isolated inference command used for image
// models, bound to the profile and model lease acquired by AdmitClipModel.
func (e *Engine) ClipModelWorker(ctx context.Context, python, reference string, params ClipWorkerParams) (func(context.Context) *exec.Cmd, error) {
	admitted, ok := ctx.Value(clipModelKey{}).(admittedClipModel)
	profile := admitted.profile
	if !ok {
		return nil, errors.New("clip worker has no admitted model")
	}

	registry := e.effectiveRegistry(ctx)
	model, err := e.currentClipModel(ctx, registry, profile.ModelID, admitted.use)
	if err != nil {
		return nil, err
	}
	device := "cpu"
	if uuid, _ := ctx.Value(gpuDeviceContextKey{}).(string); uuid != "" {
		device = "cuda"
	}
	var args []string
	switch admitted.operation {
	case video.DeblurOperation:
		args = []string{"-m", "image_tools_sidecar.deblur", "--clip-stream", "--device", device}

	case video.ContinueOperation, video.AnimateOperation:
		args, err = params.conditionedArgs(admitted.operation, device, reference, model)
		if admitted.operation == video.AnimateOperation {
			reference = ""
		}

	case video.SegmentOperation:
		args, err = params.segmentArgs(device, reference)
		reference = ""
	case video.FaceSwapOperation:
		args, err = profile.faceArgs(params, device)
	case video.AppearanceOperation:
		args, err = e.appearanceArgs(ctx, registry, admitted, params, device)
	default:
		return nil, fmt.Errorf("unsupported admitted clip operation %q", admitted.operation)
	}
	if err != nil {
		return nil, err
	}
	args = append(args, "--model", e.absModelDir(model.ID))
	if reference != "" {
		args = append(args, "--reference", reference)
	}
	return func(runCtx context.Context) *exec.Cmd {
		return inferenceCommand(withPythonRuntime(runCtx, python), python, args...)
	}, nil
}

func (params ClipWorkerParams) conditionedArgs(op, device, reference string, model models.Model) ([]string, error) {
	var args []string
	if device != "cuda" {
		return nil, errors.New("conditioned video worker requires an admitted CUDA device")
	}
	args = []string{
		"-m", "image_tools_sidecar.clip_continue",
		"--vram-gb", strconv.Itoa(model.Hardware.MinVRAMGB),
		"--prompt=" + params.Prompt, "--negative-prompt=" + params.NegativePrompt,
		"--seed", strconv.FormatUint(uint64(params.Seed), 10),
	}
	if op == video.AnimateOperation {
		if reference == "" {
			return nil, errors.New("still animation worker requires an input image")
		}
		args = append(args, "--image", reference)
	}
	return args, nil
}

func (params ClipWorkerParams) segmentArgs(device, reference string) ([]string, error) {
	var args []string
	if params.Segment == nil {
		return nil, errors.New("clip segmentation requires its point prompts")
	}
	if err := params.Segment.Validate(); err != nil {
		return nil, err
	}
	raw, err := json.Marshal(params.Segment)
	if err != nil {
		return nil, err
	}
	args = []string{"-m", "image_tools_sidecar.clip_segment", "--device", device, "--params=" + string(raw)}
	if params.Segment.UseBackgroundImage != (reference != "") {
		return nil, errors.New("clip cutout requires its staged background image")
	}
	if reference != "" {
		args = append(args, "--background-image", reference)
	}
	return args, nil
}

func (profile ClipModelProfile) faceArgs(params ClipWorkerParams, device string) ([]string, error) {
	raw, err := json.Marshal(params)
	if err != nil {
		return nil, err
	}
	args := []string{
		"-m", "image_tools_sidecar.face_swap", "--clip-stream", "--device", device,
		"--track-similarity", strconv.FormatFloat(profile.MinimumSimilarity, 'g', -1, 64),
		"--track-margin", strconv.FormatFloat(profile.MinimumMargin, 'g', -1, 64), "--params", string(raw),
	}
	if profile.LandmarkTracking {
		args = append(args, "--landmark-tracking")
	}
	if profile.MotionCompensation {
		args = append(args, "--motion-compensation")
	}
	if profile.MinimumPoseSimilarity > 0 {
		args = append(args, "--track-pose-similarity", strconv.FormatFloat(profile.MinimumPoseSimilarity, 'g', -1, 64),
			"--track-iou", strconv.FormatFloat(profile.MinimumIOU, 'g', -1, 64))
	}
	return args, nil
}

func (e *Engine) appearanceArgs(ctx context.Context, registry *models.Registry, admitted admittedClipModel, params ClipWorkerParams, device string) ([]string, error) {
	profile := admitted.profile
	args := []string{
		"-m", "image_tools_sidecar.clip_appearance", "--device", device,
		"--minimum-iou", strconv.FormatFloat(profile.MinimumIOU, 'g', -1, 64),
	}
	if profile.AppearanceMethod != "" {
		args = append(args, "--method", profile.AppearanceMethod)
	}
	if admitted.generator.ID != "" {
		generator, err := e.currentClipModel(ctx, registry, admitted.generator.ID, admitted.use)
		if err != nil {
			return nil, err
		}
		args = append(args, "--generator-model", e.absModelDir(generator.ID), "--prompt", params.Prompt,
			"--vram-gb", strconv.Itoa(admitted.generator.Hardware.MinVRAMGB))
	}
	for _, part := range params.Parts {
		args = append(args, "--part", part)
	}
	return args, nil
}

// Never rely on the admission-time rights check after a queued wait.
func (e *Engine) currentClipModel(ctx context.Context, registry *models.Registry, id, use string) (models.Model, error) {
	model, ok := registry.ByID(id)
	if !ok {
		return models.Model{}, fmt.Errorf("admitted clip model %q has been removed", id)
	}
	return model, e.requireClipRights(ctx, model, use)
}
