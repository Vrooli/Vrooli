package ai

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"image-tools/internal/capabilities"
	"image-tools/internal/capacity"
	"image-tools/internal/fetch"
	"image-tools/internal/jobs"
	"image-tools/internal/models"
	"image-tools/internal/video"
)

// VideoGenerationRequirements resolves the active catalog row before accepting
// the model-specific shape and deadline requirements.
func (e *Engine) VideoGenerationRequirements(ctx context.Context, modelID string, request video.GenerationRequest) (bool, error) {
	model, ok := e.effectiveRegistry(ctx).ByID(modelID)
	if !ok || !model.ServesOperation(video.GenerateOperation) {
		return false, fmt.Errorf("unknown local generation model %q", modelID)
	}
	switch model.Architecture {
	case models.ArchWan21, models.ArchWan22:
		return model.Hardware.GPURequired || request.WanNeedsGPU(), request.ValidateWanWithLimits(model.Runtime.VideoLimits)
	case models.ArchLTX23:
		return true, request.ValidateLTX()
	default:
		return false, fmt.Errorf("unsupported local generation architecture %q", model.Architecture)
	}
}

func (e *Engine) GenerateClip(ctx context.Context, tools video.Tools, request video.GenerationRequest, work, output string) (video.Info, error) {
	admitted, ok := ctx.Value(clipModelKey{}).(admittedClipModel)
	if !ok || admitted.operation != video.GenerateOperation {
		return video.Info{}, errors.New("clip generation has no admitted model")
	}
	model, ok := e.effectiveRegistry(ctx).ByID(admitted.profile.ModelID)
	if !ok {
		return video.Info{}, errors.New("admitted video model has been removed")
	}
	if err := e.requireClipRights(ctx, model, admitted.use); err != nil {
		return video.Info{}, err
	}

	if model.Architecture == models.ArchLTX23 {
		weights, err := ltxModelWeights(model, e.absModelDir(model.ID))
		if err != nil {
			return video.Info{}, err
		}
		return tools.GenerateLTX(ctx, admitted.native, weights, request, *model.NativeVideoMemory(), model.Hardware.MinVRAMGB, admittedCPUThreads(ctx), work, output)
	}
	weights, err := wanModelWeights(model, e.absModelDir(model.ID))
	if err != nil {
		return video.Info{}, err
	}
	return tools.GenerateWan(ctx, admitted.native, weights, request, model.NativeVideoMemory(), model.Runtime.VideoSampling, model.Runtime.VideoLimits, model.Hardware.MinVRAMGB, admittedCPUThreads(ctx), work, output)
}

// ConditionedVideoRequirements distinguishes native still generation from VACE
// and validates settings against the selected model before admission.
func (e *Engine) ConditionedVideoRequirements(ctx context.Context, modelID, operation string, request video.Continuation) (bool, error) {
	model, ok := e.effectiveRegistry(ctx).ByID(modelID)
	if !ok {
		return false, fmt.Errorf("unknown conditioned video model %q", modelID)
	}
	native := operation == video.AnimateOperation && model.Backend == "stable-diffusion.cpp" && model.Architecture == models.ArchWan22 && model.ServesOperation(operation)
	if !native {
		if request.HasNativeSettings() {
			return false, errors.New("width, height, frames and steps require a native still-generation model")
		}
		return false, nil
	}
	if !request.HasNativeSettings() {
		return false, errors.New("native still generation requires width, height, frames and steps")
	}
	return model.Hardware.GPURequired || request.GenerationRequest().WanNeedsGPU(), request.GenerationRequest().ValidateWanWithLimits(model.Runtime.VideoLimits)
}

func (e *Engine) GenerateStillClip(ctx context.Context, tools video.Tools, request video.Continuation, input, work, output string) (video.Info, bool, error) {
	admitted, ok := ctx.Value(clipModelKey{}).(admittedClipModel)
	if !ok || admitted.operation != video.AnimateOperation {
		return video.Info{}, false, errors.New("still generation has no admitted model")
	}
	model, ok := e.effectiveRegistry(ctx).ByID(admitted.profile.ModelID)
	if !ok {
		return video.Info{}, false, errors.New("admitted video model has been removed")
	}
	if model.Backend != "stable-diffusion.cpp" {
		return video.Info{}, false, nil
	}
	if _, err := e.ConditionedVideoRequirements(ctx, model.ID, admitted.operation, request); err != nil {
		return video.Info{}, true, err
	}
	if err := e.requireClipRights(ctx, model, admitted.use); err != nil {
		return video.Info{}, true, err
	}
	weights, err := wanModelWeights(model, e.absModelDir(model.ID))
	if err != nil {
		return video.Info{}, true, err
	}
	info, err := tools.GenerateWanFromImage(ctx, admitted.native, weights, request.GenerationRequest(), model.NativeVideoMemory(), model.Runtime.VideoSampling, model.Runtime.VideoLimits, model.Hardware.MinVRAMGB, admittedCPUThreads(ctx), work, output, input)
	return info, true, err
}

// The registry pins the transformer as the primary artifact. Its other GGUF
// asset is the text encoder and its safetensors asset is the VAE.
func wanModelWeights(model models.Model, directory string) (video.WanWeights, error) {
	var weights video.WanWeights
	if len(model.Runtime.VideoArtifacts) != 0 {
		roles := []nativeVideoArtifact{
			{"diffusion", &weights.Diffusion, models.ArtifactGGUF},
			{"text_encoder", &weights.TextEncoder, models.ArtifactGGUF},
			{"video_vae", &weights.VAE, models.ArtifactSafetensors},
		}
		if model.UsesHighNoiseDenoiser() {
			roles = append(roles, nativeVideoArtifact{"high_noise_diffusion", &weights.HighNoise, models.ArtifactGGUF})
		}
		if err := bindNativeVideoArtifacts(model, directory, roles); err != nil {
			return video.WanWeights{}, err
		}
		return weights, nil
	}
	if model.Source.LocalPath != "" {
		return weights, fmt.Errorf("local Wan model %q requires video_artifacts", model.ID)
	}
	primary := model.Source.Checksum.Value
	if primary == "" || model.Source.Checksum.Status != "pinned" {
		return weights, fmt.Errorf("Wan model %q needs a pinned primary diffusion artifact", model.ID)
	}
	for _, asset := range model.Source.Assets {
		var role *string
		switch {
		case asset.Kind == models.ArtifactGGUF && asset.SHA256 == primary:
			role = &weights.Diffusion
		case asset.Kind == models.ArtifactGGUF:
			role = &weights.TextEncoder
		case asset.Kind == models.ArtifactSafetensors:
			role = &weights.VAE
		default:
			continue
		}
		if *role != "" || !filepath.IsLocal(asset.Filename) {
			return video.WanWeights{}, fmt.Errorf("Wan model %q has an ambiguous or invalid artifact %q", model.ID, asset.Filename)
		}
		*role = filepath.Join(directory, asset.Filename)
	}
	if weights.Diffusion == "" || weights.TextEncoder == "" || weights.VAE == "" {
		return video.WanWeights{}, fmt.Errorf("Wan model %q needs a diffusion model, text encoder, and VAE", model.ID)
	}
	return weights, nil
}

func ltxModelWeights(model models.Model, directory string) (video.LTXWeights, error) {
	var weights video.LTXWeights
	roles := []nativeVideoArtifact{
		{"diffusion", &weights.Diffusion, models.ArtifactGGUF},
		{"text_encoder", &weights.TextEncoder, models.ArtifactGGUF},
		{"video_vae", &weights.VideoVAE, models.ArtifactSafetensors},
		{"audio_vae", &weights.AudioVAE, models.ArtifactSafetensors},
		{"connectors", &weights.Connectors, models.ArtifactSafetensors},
	}
	if err := bindNativeVideoArtifacts(model, directory, roles); err != nil {
		return video.LTXWeights{}, err
	}
	return weights, nil
}

type nativeVideoArtifact struct {
	role string
	path *string
	kind models.ArtifactKind
}

func bindNativeVideoArtifacts(model models.Model, directory string, roles []nativeVideoArtifact) error {
	if len(model.Runtime.VideoArtifacts) != len(roles) {
		return fmt.Errorf("native video model %q needs a complete component map", model.ID)
	}
	external := model.Source.LocalPath != ""
	if external {
		var err error
		directory, err = filepath.Abs(model.Source.LocalPath)
		if err != nil {
			return fmt.Errorf("resolve local native video model %q: %w", model.ID, err)
		}
		info, err := os.Stat(directory)
		if err != nil {
			return fmt.Errorf("open local native video model %q: %w", model.ID, err)
		}
		if !info.IsDir() {
			return fmt.Errorf("local native video model %q needs a weight directory", model.ID)
		}
	} else if model.Source.Checksum.Status != "pinned" {
		return fmt.Errorf("native video model %q needs a pinned primary checkpoint", model.ID)
	}
	seen := make(map[string]bool, len(roles))
	for _, declared := range roles {
		filename := model.Runtime.VideoArtifacts[declared.role]
		if filename == "" || !filepath.IsLocal(filename) || seen[filename] {
			return fmt.Errorf("invalid native video asset for role %q", declared.role)
		}
		seen[filename] = true
		for _, asset := range model.Source.Assets {
			if asset.Filename != filename || asset.Kind != declared.kind || !fetch.ValidSHA256(asset.SHA256) {
				continue
			}
			if !external && declared.role == "diffusion" && asset.SHA256 != model.Source.Checksum.Value {
				return fmt.Errorf("native video model %q diffusion component must match the primary checkpoint digest", model.ID)
			}
			*declared.path = filepath.Join(directory, filename)
			break
		}
		if *declared.path == "" {
			return fmt.Errorf("native video role %q must name a pinned %s asset", declared.role, declared.kind)
		}
	}
	return nil
}

// NativeVideoRuntimeReady uses the same runtime discovery as video admission.
// Installation may proceed before an idle accelerator is available.
func NativeVideoRuntimeReady(ctx context.Context, model models.Model, probe capabilities.Probe) error {
	var cpuErr error
	switch model.Architecture {
	case models.ArchWan21, models.ArchWan22:
		if model.Hardware.CPUCapable && !model.Hardware.GPURequired {
			if _, cpuErr = video.DiscoverWan(ctx, model); cpuErr == nil {
				return nil
			}
		}
	case models.ArchLTX23:
	default:
		return fmt.Errorf("unsupported native video architecture %q", model.Architecture)
	}
	host, err := probe.Inventory(ctx)
	if err != nil {
		return errors.Join(cpuErr, err)
	}
	devices, err := nativeVideoDevices(ctx, host, model)
	if err != nil {
		return errors.Join(cpuErr, err)
	}
	compatible := capacity.GPUCandidates(host, modelVRAMClaimBytes(model), func(gpu capabilities.GPU) bool {
		return devices[gpu.UUID].Device() != ""
	})
	if len(compatible) > 0 {
		return nil
	}
	return errors.Join(cpuErr, fmt.Errorf("model %q needs a compatible accelerator and sd-gpu video runtime", model.ID))
}

func nativeVideoDevices(ctx context.Context, host capabilities.Host, model models.Model) (map[string]video.NativeVideoRuntime, error) {
	uuids := make([]string, 0, len(host.GPUs))
	for _, gpu := range host.GPUs {
		uuids = append(uuids, gpu.UUID)
	}
	return video.DiscoverNativeVideoGPUs(ctx, host.OS, uuids, model)
}

func (e *Engine) admitNativeVideoGPU(group *leaseGroup, job jobs.Job, model models.Model, meta map[string]string) (video.NativeVideoRuntime, error) {
	ctx := group.ctx
	var none video.NativeVideoRuntime
	bytes := modelVRAMClaimBytes(model)
	if e.deps.Capacity == nil || bytes <= 0 {
		meta["capacity_fallback"] = "gpu_admission_unavailable"
		return none, nil
	}
	host, err := e.deps.Probe.Inventory(ctx)
	if err != nil {
		return none, err
	}
	if len(host.GPUs) == 0 {
		meta["capacity_fallback"] = "gpu_not_observed"
		return none, nil
	}
	devices, err := nativeVideoDevices(ctx, host, model)
	if err != nil || len(devices) == 0 {
		meta["capacity_fallback"] = "gpu_runtime_unavailable"
		return none, ctx.Err()
	}
	candidates := capacity.GPUCandidates(host, bytes, func(gpu capabilities.GPU) bool {
		_, ok := devices[gpu.UUID]
		return ok
	})
	uuid, err := e.claimClipDevices(group, job, candidates, bytes, func(uuid string) string {
		return devices[uuid].Device()
	}, meta)
	return devices[uuid], err
}
