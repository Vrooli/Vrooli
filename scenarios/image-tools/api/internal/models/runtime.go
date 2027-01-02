package models

import (
	"fmt"
	"math"
	"strings"

	"image-tools/internal/fetch"
	"image-tools/internal/opid"
)

// VideoMemoryProfile declares how native diffusion splits its weights and
// working set. The graph budget leaves room in the brokered VRAM allocation
// for the decoder, activations, and driver allocations.
type VideoMemoryProfile struct {
	ParameterSource          string `json:"parameter_source"`
	TextEncoderSource        string `json:"text_encoder_source,omitempty"`
	GraphVRAMMiB             int    `json:"graph_vram_mib"`
	PrefetchLayers           bool   `json:"prefetch_layers,omitempty"`
	DisableVulkanBufferReuse bool   `json:"disable_vulkan_buffer_reuse,omitempty"`
}

func (p VideoMemoryProfile) Validate(leaseVRAMGiB int) error {
	if p.ParameterSource != "disk" && p.ParameterSource != "host_denoiser" {
		return fmt.Errorf("native video parameter_source %q must be disk or host_denoiser", p.ParameterSource)
	}
	if p.TextEncoderSource != "" && p.TextEncoderSource != "disk" && p.TextEncoderSource != "host" {
		return fmt.Errorf("native video text_encoder_source %q must be disk or host", p.TextEncoderSource)
	}
	if p.GraphVRAMMiB < 1 || p.GraphVRAMMiB/1024 >= leaseVRAMGiB {
		return fmt.Errorf("native video graph_vram_mib must be positive and below the minimum VRAM lease")
	}
	return nil
}

// VideoSamplingProfile records inference values that differ from the runtime
// family's default. High-noise settings apply to a pinned second denoiser;
// an omitted high-noise guidance inherits GuidanceScale.
type VideoSamplingProfile struct {
	GuidanceScale          float64 `json:"guidance_scale"`
	HighNoiseGuidanceScale float64 `json:"high_noise_guidance_scale,omitempty"`
	FlowShift              float64 `json:"flow_shift"`
	HighNoiseSteps         int     `json:"high_noise_steps,omitempty"`
	SeparateGuidancePasses bool    `json:"separate_guidance_passes,omitempty"`
}

// VideoGenerationLimits grants a model-specific workload ceiling. Larger
// workloads require an explicitly GPU-only model and remain bounded by the
// globally qualified native-video envelope.
type VideoGenerationLimits struct {
	MaxFrames int `json:"max_frames"`
	MaxSteps  int `json:"max_steps"`
}

func (p VideoGenerationLimits) Validate() error {
	if p.MaxFrames < 5 || p.MaxFrames > 81 || (p.MaxFrames-1)%4 != 0 || p.MaxSteps < 1 || p.MaxSteps > 50 {
		return fmt.Errorf("native Wan generation limits must be 5..81 frames in increments of four and 1..50 steps")
	}
	return nil
}

func (p VideoSamplingProfile) Validate(dualDenoiser bool) error {
	inRange := func(x float64) bool { return x >= 1 && x <= 20 }
	if !inRange(p.GuidanceScale) || !inRange(p.FlowShift) {
		return fmt.Errorf("video sampling guidance_scale and flow_shift must be between 1 and 20")
	}
	if p.HighNoiseSteps < 0 || p.HighNoiseSteps > 30 || dualDenoiser != (p.HighNoiseSteps > 0) {
		return fmt.Errorf("a second denoiser requires high_noise_steps between 1 and 30")
	}

	if p.HighNoiseGuidanceScale != 0 && (!dualDenoiser || !inRange(p.HighNoiseGuidanceScale)) {
		return fmt.Errorf("high_noise_guidance_scale requires a second denoiser and must be between 1 and 20")
	}
	return nil
}

func (m Model) UsesHighNoiseDenoiser() bool {
	return m.Runtime.VideoArtifacts["high_noise_diffusion"] != ""
}

// NativeVideoMemory supplies the old LTX recipe to previously saved catalog
// rows written before memory placement became explicit.
func (m Model) NativeVideoMemory() *VideoMemoryProfile {
	if m.Runtime.VideoMemory != nil {
		return m.Runtime.VideoMemory
	}
	if m.Architecture == ArchLTX23 {
		return &VideoMemoryProfile{
			ParameterSource: "host_denoiser", GraphVRAMMiB: 6144, PrefetchLayers: true, DisableVulkanBufferReuse: true,
		}
	}
	return nil
}

// Runtime declares HOW a weight-backed model executes, so a single generic
// sidecar runner can dispatch the correct pipeline class + call kwargs from data
// instead of hardcoded per-model Python (the diffusers backend previously
// supported exactly one model because the class + kwargs were baked into
// edit_instruct.py). It is required for diffusers-backed models — the catalog
// doctor asserts an enabled diffusers model names a registered family adapter —
// and is the zero value for backends that need no such dispatch.
type Runtime struct {
	VideoMemory   *VideoMemoryProfile    `json:"video_memory,omitempty"`
	VideoSampling *VideoSamplingProfile  `json:"video_sampling,omitempty"`
	VideoLimits   *VideoGenerationLimits `json:"video_limits,omitempty"`
	// VideoArtifacts maps native runtime component roles to pinned source assets.
	VideoArtifacts map[string]string     `json:"video_artifacts,omitempty"`
	ImageArtifacts *NativeImageArtifacts `json:"image_artifacts,omitempty"`
	ImageSampling  *NativeImageSampling  `json:"image_sampling,omitempty"`
	ImageGPU       *NativeImageGPU       `json:"image_gpu,omitempty"`
	// Family keys the sidecar adapter table AND the Go-side registered-family set
	// (families.go). One family per pipeline architecture; a genuinely new
	// architecture is one new adapter row, an existing one is reuse.
	Family string `json:"family"`
	// PipelineClass is the diffusers pipeline class the family loads/expects
	// (e.g. "QwenImageEditPlusPipeline"). diffusers auto-resolves the class from
	// model_index.json on load; this is asserted post-load and documents intent.
	PipelineClass string `json:"pipeline_class"`
	// Dtype is the torch dtype the family loads in ("float16", "bfloat16"). Empty
	// means the sidecar's device default (fp16 on cuda, fp32 on cpu).
	Dtype string `json:"dtype"`
	// Variant selects an upstream Diffusers weight variant when a pinned repo
	// intentionally omits full-precision weights (for example fp16 safetensors).
	Variant string `json:"variant"`
	// MinRuntime is the minimum runtime/library constraint surfaced to the
	// provision/availability check (e.g. "diffusers>=0.36.0"; a git ref for a
	// bleeding-edge family). Phase 4 enforces it; informational otherwise.
	MinRuntime string `json:"min_runtime"`
	// GatewayRole names the AI Gateway role a gateway-served vision model runs
	// through (see GatewayServed). The gateway's resource policy maps the role to
	// a concrete model (an Ollama vision model locally, a hosted one remotely), so
	// switching or adding a general vision model is this one field on a row.
	GatewayRole string `json:"gateway_role,omitempty"`
	// BoxOrder and BoxScale say how the model writes detection boxes, because
	// vision LLMs disagree: "xyxy" is [left, top, right, bottom] and "yxyx" is
	// [top, left, bottom, right]; BoxScale is the grid the numbers live on (1000
	// for the normalised 0..1000 grid most use, 0 for source pixels).
	BoxOrder string `json:"box_order,omitempty"`
	BoxScale int    `json:"box_scale,omitempty"`
}

// NativeImageArtifacts binds separate still-image runtime components to asset filenames.
type NativeImageArtifacts struct {
	Diffusion   string `json:"diffusion"`
	TextEncoder string `json:"text_encoder"`
	VAE         string `json:"vae"`
}

func (m Model) nativeGeneration(operation string) bool {
	return m.Backend == "stable-diffusion.cpp" && m.ServesOperation(operation)
}

// Only the model components consumed by the runtime must be pinned weights.
// Companions such as tokenizer configurations may have other formats.
func pinnedWeight(a Asset) bool {
	switch a.Filename {
	case "", ".", "..":
		return false
	}
	return !strings.ContainsAny(a.Filename, "/\\:") &&
		fetch.ValidSHA256(a.SHA256) && a.MinBytes > 0 &&
		(a.Kind == fetch.ArtifactGGUF || a.Kind == fetch.ArtifactSafetensors)
}

func (m Model) ValidateNativeImageArtifacts() error {
	parts := m.Runtime.ImageArtifacts
	if parts == nil {
		return nil
	}
	if !m.nativeGeneration(opid.TextToImage) || m.Source.HasRepo() || m.Source.LocalPath != "" {
		return fmt.Errorf("image_artifacts requires an asset-backed native text-to-image model")
	}
	assets := make(map[string]fetch.Asset, len(m.Source.Assets))
	for _, asset := range m.Source.Assets {
		if _, exists := assets[asset.Filename]; exists {
			return fmt.Errorf("image_artifacts has duplicate asset %q", asset.Filename)
		}
		assets[asset.Filename] = asset
	}

	for _, name := range []string{parts.Diffusion, parts.TextEncoder, parts.VAE} {
		if !pinnedWeight(assets[name]) {
			return fmt.Errorf("image_artifacts component %q must name a distinct pinned model weight", name)
		}

		delete(assets, name) // one weight per component
	}
	return nil
}

// NativeImageSampling supplies defaults when a native text-to-image request omits sampling parameters.
type NativeImageSampling struct {
	Steps    int     `json:"steps"`
	CFGScale float64 `json:"cfg_scale"`
}

func (m Model) ValidateNativeImageSampling() error {
	sampling := m.Runtime.ImageSampling
	if sampling == nil {
		return nil
	}
	if !m.nativeGeneration(opid.TextToImage) {
		return fmt.Errorf("image_sampling requires a native text-to-image model")
	}
	if sampling.Steps <= 0 || sampling.CFGScale <= 0 || math.IsNaN(sampling.CFGScale) || math.IsInf(sampling.CFGScale, 0) {
		return fmt.Errorf("image_sampling requires positive steps and a positive finite cfg_scale")
	}
	return nil
}

// NativeImageGPU declares model-specific execution options for admitted GPU generation.
type NativeImageGPU struct {
	OffloadWeightsToCPU     bool `json:"offload_weights_to_cpu,omitempty"`
	DiffusionFlashAttention bool `json:"diffusion_flash_attention,omitempty"`
}

func (m Model) ValidateNativeImageGPU() error {
	if m.Runtime.ImageGPU != nil && !m.nativeGeneration(opid.TextToImage) {
		return fmt.Errorf("image_gpu requires a native text-to-image model")
	}
	return nil
}

func (m Model) validateVideoProfiles() error {
	native := m.nativeGeneration(opid.TextToVideo)
	wan := native && (m.Architecture == ArchWan21 || m.Architecture == ArchWan22)
	if memory := m.NativeVideoMemory(); memory != nil {
		if !wan && !(native && m.Architecture == ArchLTX23) {
			return fmt.Errorf("video_memory requires a native diffusion video generation model")
		}
		if err := memory.Validate(m.Hardware.MinVRAMGB); err != nil {
			return err
		}
	}

	return m.validateWanProfiles(wan)
}

func (m Model) validateWanProfiles(wan bool) error {
	dual := m.UsesHighNoiseDenoiser()
	if sampling := m.Runtime.VideoSampling; sampling != nil || dual {
		if !wan || sampling == nil {
			return fmt.Errorf("video_sampling requires a native Wan generation model and explicit sampling values")
		}
		if err := sampling.Validate(dual); err != nil {
			return err
		}
	}
	if limits := m.Runtime.VideoLimits; limits != nil {
		if !wan || !m.Hardware.GPURequired {
			return fmt.Errorf("video_limits requires a GPU-only native Wan generation model")
		}

		return limits.Validate()
	}
	return nil
}
