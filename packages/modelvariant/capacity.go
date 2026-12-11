package modelvariant

import (
	"fmt"
	"math"
	"strings"
)

// CapacityEstimate is a transparent, heuristic training/transform envelope.
// It is not a measurement. The breakdown names every term so an operator can
// see which assumption dominates and replace it with a measured receipt.
type CapacityEstimate struct {
	RAMPeakBytes  int64               `json:"ram_peak_bytes"`
	VRAMPeakBytes int64               `json:"vram_peak_bytes"`
	CPUMilli      int64               `json:"cpu_milli,omitempty"`
	DiskPeakBytes int64               `json:"disk_peak_bytes"`
	GPURequired   bool                `json:"gpu_required"`
	Confidence    string              `json:"confidence"`
	Assumptions   []string            `json:"assumptions"`
	Breakdown     []CapacityComponent `json:"breakdown"`
}

// CapacityComponent is one additive term in an estimate.
type CapacityComponent struct {
	Name    string `json:"name"`
	Bytes   int64  `json:"bytes"`
	Basis   string `json:"basis"`
	Target  string `json:"target"` // ram, vram, or disk
	Comment string `json:"comment,omitempty"`
}

const bytesPerGiB = int64(1) << 30

// EstimateCapacity derives a conservative envelope from the plan's artifacts
// and recipe parameters. Formulas are deliberately simple and documented; an
// owner with a measured training receipt should pin measured peaks instead.
func EstimateCapacity(plan Plan) (CapacityEstimate, error) {
	baseBytes := artifactBytes(plan.Base)
	adapterBytes := int64(0)
	if plan.Adapter != nil {
		adapterBytes = artifactBytes(*plan.Adapter)
	}
	params := estimateParameters(plan.Base, baseBytes, plan.Recipe.Parameters.Quantization)
	estimate := CapacityEstimate{
		Confidence:  "heuristic",
		GPURequired: plan.Recipe.Inputs.RequiresGPU,
		Assumptions: []string{
			"parameter count is derived from the base artifact bytes and its format, not from a measured model config",
			"activation memory assumes gradient checkpointing and a micro-batch of the planned size",
			"peaks do not include a serving process that stays resident during training",
		},
	}
	add := func(target, name string, bytes int64, basis string) {
		if bytes <= 0 {
			return
		}
		estimate.Breakdown = append(estimate.Breakdown, CapacityComponent{Name: name, Bytes: bytes, Basis: basis, Target: target})
		switch target {
		case "ram":
			estimate.RAMPeakBytes += bytes
		case "vram":
			estimate.VRAMPeakBytes += bytes
		case "disk":
			estimate.DiskPeakBytes += bytes
		}
	}

	// Host overhead is real and platform-dependent. Keep it explicit rather
	// than folding it invisibly into a multiplier.
	const hostOverhead = int64(2) << 30
	switch plan.Recipe.Kind {
	case KindLoRASFT, KindQLoRASFT, KindDistill:
		quantized := plan.Recipe.Kind == KindQLoRASFT || plan.Recipe.Parameters.QuantizationBits == 4 || plan.Recipe.Parameters.QuantizationBits == 8
		baseResident := baseBytes
		if quantized {
			baseResident = int64(float64(params) * 0.58)
		}
		add("vram", "base weights", baseResident, "artifact bytes or 4-bit parameter estimate")
		add("ram", "base weights (host copy)", baseResident, "a pinned trainer keeps a host copy while loading")

		rank := plan.Recipe.Parameters.Rank
		if rank <= 0 {
			rank = 16
		}
		modules := len(plan.Recipe.Parameters.TargetModules)
		if modules == 0 {
			modules = 4
		}
		fraction := 0.004 * (float64(rank) / 16.0) * (float64(modules) / 4.0)
		if fraction < 0.0005 {
			fraction = 0.0005
		}
		if fraction > 0.05 {
			fraction = 0.05
		}
		trainable := int64(float64(params) * fraction)
		// AdamW keeps two fp32 moments plus an fp32 parameter; gradients and
		// the adapter weights are stored in compute dtype.
		optimizer := trainable * 8
		gradients := trainable * 2
		adapterWeights := trainable * 2
		add("vram", "adapter optimizer state", optimizer, "8 bytes per trainable parameter (AdamW m/v)")
		add("vram", "adapter gradients", gradients, "2 bytes per trainable parameter")
		add("vram", "adapter weights", adapterWeights, "2 bytes per trainable parameter")
		add("ram", "adapter optimizer state (host copy)", optimizer, "host-side checkpoint and dataloader headroom")

		activation := activationBytes(params, plan.Recipe.Parameters.BatchSize, plan.Recipe.Parameters.MaxSeqLen)
		if quantized {
			activation = int64(float64(activation) * 0.75)
		}
		add("vram", "activations", activation, "parameter-scaled estimate with checkpointing")
		add("ram", "activations and dataloader", activation/2, "host-side staging and collation")
		add("ram", "host overhead", hostOverhead, "process, CUDA context, and filesystem cache headroom")

		// Training writes checkpoints and the final adapter. Adapter export is
		// small, but checkpoints dominate disk.
		checkpointCopies := int64(2)
		add("disk", "adapter checkpoints", adapterWeights*checkpointCopies*2, "final adapter plus bounded checkpoint copies")
	case KindAudioCTCLoRA:
		// Wav2Vec2 CTC keeps the encoder in full precision. Its temporal
		// activations scale with waveform duration (roughly 50 output frames/s),
		// unlike the token-length estimate used for text SFT.
		add("vram", "audio CTC base weights", baseBytes, "pinned unquantized checkpoint bytes")
		add("ram", "audio CTC base weights (host copy)", baseBytes, "processor and checkpoint staging")
		rank := plan.Recipe.Parameters.Rank
		if rank <= 0 {
			rank = 8
		}
		modules := len(plan.Recipe.Parameters.TargetModules)
		if modules <= 0 {
			modules = 2
		}
		trainable := int64(float64(params) * 0.004 * (float64(rank) / 8.0) * (float64(modules) / 2.0))
		optimizer := trainable * 8
		add("vram", "audio CTC LoRA optimizer state", optimizer, "8 bytes per trainable parameter for AdamW moments")
		add("vram", "audio CTC LoRA weights and gradients", trainable*4, "adapter weights and gradients in compute dtype")
		frames := plan.Recipe.Parameters.MaxAudioSeconds * 50
		activation := activationBytes(params, plan.Recipe.Parameters.BatchSize, frames)
		add("vram", "audio CTC temporal activations", activation, "duration-scaled estimate with checkpointing; measured peaks are required for qualification")
		add("ram", "audio CTC waveform and feature staging", int64(plan.Recipe.Parameters.BatchSize)*int64(plan.Recipe.Parameters.MaxAudioSeconds)*32000*4, "mono 16 kHz float32 input staging")
		add("ram", "audio CTC host overhead", hostOverhead, "process, CUDA context, and filesystem cache headroom")
		add("disk", "audio CTC adapter checkpoints", trainable*8, "final adapter and one bounded checkpoint copy")
	case KindImageLoRASFT:
		// Diffusion LoRA keeps the base UNet, VAE, and text encoder resident.
		// Activations scale with pixel area and are the dominant term that the
		// text formula cannot see, so it is estimated separately.
		add("vram", "diffusion base (fp16)", baseBytes/2, "half of the pinned artifact bytes in compute dtype")
		add("ram", "diffusion base (host copy)", baseBytes, "a pinned trainer keeps a host copy while loading")
		rank := plan.Recipe.Parameters.Rank
		if rank <= 0 {
			rank = 8
		}
		modules := len(plan.Recipe.Parameters.TargetModules)
		if modules == 0 {
			modules = 4
		}
		fraction := 0.01 * (float64(rank) / 8.0) * (float64(modules) / 4.0)
		if fraction < 0.001 {
			fraction = 0.001
		}
		if fraction > 0.1 {
			fraction = 0.1
		}
		trainable := int64(float64(params) * fraction)
		optimizer := trainable * 8
		gradients := trainable * 2
		adapterWeights := trainable * 2
		add("vram", "adapter optimizer state", optimizer, "8 bytes per trainable parameter (AdamW m/v)")
		add("vram", "adapter gradients", gradients, "2 bytes per trainable parameter")
		add("vram", "adapter weights", adapterWeights, "2 bytes per trainable parameter")
		resolution := plan.Recipe.Parameters.Resolution
		if resolution <= 0 {
			resolution = 512
		}
		batch := plan.Recipe.Parameters.BatchSize
		if batch <= 0 {
			batch = 1
		}
		// Diffusion activations scale with pixel area, not text sequence length.
		// 1024 bytes per pixel is a checkpointed UNet feature-map estimate for a
		// micro-batch; it grows with resolution as the real workload does.
		imageActivations := int64(resolution) * int64(resolution) * int64(batch) * 1024
		add("vram", "diffusion activations", imageActivations, "pixel-area-scaled estimate with gradient checkpointing")
		add("ram", "diffusion staging", imageActivations/2, "host-side image decode and collation")
		add("ram", "host overhead", hostOverhead, "process, CUDA context, and filesystem cache headroom")
		add("disk", "adapter checkpoints", adapterWeights*8, "final adapter plus bounded checkpoint copies")
	case KindAbliterate:
		// Directional ablation loads the model in compute dtype, captures
		// hidden states, and writes a second full copy. It has no optimizer.
		add("vram", "base weights", baseBytes, "full base in compute dtype")
		add("vram", "modified copy", baseBytes, "second full weight set before save")
		add("vram", "activation capture", activationBytes(params, 1, 2048)/2, "contrast-prompt hidden-state capture")
		add("ram", "base weights (host copy)", baseBytes, "loading and serialization staging")
		add("ram", "host overhead", hostOverhead, "process and filesystem cache headroom")
		add("disk", "modified model", baseBytes, "full output model")
		add("disk", "workspace and receipt", baseBytes/5, "temporary shards and reproduction manifest")
	case KindQuantize:
		add("ram", "input model", baseBytes, "quantizer input")
		add("ram", "host overhead", hostOverhead, "process and filesystem cache headroom")
		outputBytes := int64(float64(baseBytes) * 0.55)
		add("disk", "quantized output", outputBytes, "Q4_K_M-like output estimate")
		add("disk", "temporary workspace", outputBytes/2, "intermediate tensor staging")
	case KindMerge, KindExport:
		add("vram", "base weights", baseBytes, "base model in compute dtype")
		add("vram", "adapter weights", adapterBytes, "adapter file bytes")
		add("vram", "merged output staging", baseBytes, "merged weights before serialization")
		add("ram", "host copy", baseBytes+adapterBytes, "loading and serialization staging")
		add("ram", "host overhead", hostOverhead, "process and filesystem cache headroom")
		add("disk", "merged output", baseBytes+adapterBytes, "merged model or exported artifact")
		add("disk", "temporary workspace", baseBytes/3, "converter and quantization staging")
	default:
		return CapacityEstimate{}, fmt.Errorf("%w: no capacity model for recipe kind %q", ErrInvalidPlan, plan.Recipe.Kind)
	}

	// Recipe authoring floors are lower bounds, not claims. Respect them so a
	// small artifact does not silently under-admit a known-hungry recipe.
	if minimum := plan.Recipe.Requirements.MinVRAMGB; minimum > 0 {
		floor := int64(minimum * float64(bytesPerGiB))
		if estimate.VRAMPeakBytes < floor {
			estimate.VRAMPeakBytes = floor
			estimate.Assumptions = append(estimate.Assumptions, fmt.Sprintf("VRAM raised to the recipe floor of %.1f GiB", minimum))
		}
	}
	if minimum := plan.Recipe.Requirements.MinRAMGB; minimum > 0 {
		floor := int64(minimum * float64(bytesPerGiB))
		if estimate.RAMPeakBytes < floor {
			estimate.RAMPeakBytes = floor
			estimate.Assumptions = append(estimate.Assumptions, fmt.Sprintf("RAM raised to the recipe floor of %.1f GiB", minimum))
		}
	}
	if minimum := plan.Recipe.Requirements.MinDiskGB; minimum > 0 {
		floor := int64(minimum * float64(bytesPerGiB))
		if estimate.DiskPeakBytes < floor {
			estimate.DiskPeakBytes = floor
			estimate.Assumptions = append(estimate.Assumptions, fmt.Sprintf("disk raised to the recipe floor of %.1f GiB", minimum))
		}
	}
	if estimate.GPURequired {
		add("vram", "GPU runtime overhead", int64(1)<<30, "CUDA context and kernel workspace")
	}
	// A GPU transform is not CPU-bound. Two cores cover tokenization, the
	// dataloader, and checkpoint I/O without over-reserving a busy host.
	estimate.CPUMilli = 2000
	return estimate, nil
}

// EffectiveCapacity merges the plan's declared envelope with the estimator.
// Declared values win when they are larger, because an owner may have measured
// a peak the heuristic cannot see.
func EffectiveCapacity(plan Plan) (Capacity, CapacityEstimate, error) {
	estimate, err := EstimateCapacity(plan)
	if err != nil {
		return Capacity{}, CapacityEstimate{}, err
	}
	effective := plan.Capacity
	if estimate.RAMPeakBytes > effective.RAMPeakBytes {
		effective.RAMPeakBytes = estimate.RAMPeakBytes
	}
	if estimate.VRAMPeakBytes > effective.VRAMPeakBytes {
		effective.VRAMPeakBytes = estimate.VRAMPeakBytes
	}
	if estimate.CPUMilli > effective.CPUMilli {
		effective.CPUMilli = estimate.CPUMilli
	}
	effective.GPURequired = effective.GPURequired || estimate.GPURequired
	effective.Notes = append(effective.Notes, "effective capacity includes the modelvariant heuristic estimate; replace it with measured peaks when available")
	return effective, estimate, nil
}

func artifactBytes(pin ArtifactPin) int64 {
	var total int64
	for _, file := range pin.Files {
		if file.Bytes > 0 {
			total += file.Bytes
		}
	}
	return total
}

func estimateParameters(base ArtifactPin, bytes int64, quantization string) float64 {
	if bytes <= 0 {
		return 0
	}
	bytesPerParameter := 2.0
	switch strings.ToLower(strings.TrimSpace(base.Format)) {
	case "gguf":
		bytesPerParameter = bytesPerParameterForQuantization(quantization)
	case "safetensors", "pytorch", "pt", "bin":
		bytesPerParameter = 2.0
	}
	parameters := float64(bytes) / bytesPerParameter
	if parameters < 1 {
		return 1
	}
	return parameters
}

func bytesPerParameterForQuantization(quantization string) float64 {
	switch strings.ToUpper(strings.TrimSpace(quantization)) {
	case "Q2_K":
		return 0.35
	case "Q3_K_S", "Q3_K_M", "Q3_K_L":
		return 0.45
	case "Q4_0", "Q4_1", "Q4_K_S", "Q4_K_M":
		return 0.60
	case "Q5_0", "Q5_1", "Q5_K_S", "Q5_K_M":
		return 0.75
	case "Q6_K":
		return 0.85
	case "Q8_0":
		return 1.06
	case "F16", "BF16", "":
		return 2.0
	default:
		return 0.75
	}
}

func activationBytes(parameters float64, batchSize, maxSeqLen int) int64 {
	if parameters <= 0 {
		return 0
	}
	if batchSize <= 0 {
		batchSize = 1
	}
	if maxSeqLen <= 0 {
		maxSeqLen = 2048
	}
	// Normalize to a 2048-token window, then assume gradient checkpointing
	// halves the retained activation set. This remains an estimate; a measured
	// peak from a real run is the only promotion-grade number.
	windows := float64(batchSize) * (float64(maxSeqLen) / 2048.0)
	value := parameters * 2.0 * windows * 0.5
	if value < float64(bytesPerGiB)/2 {
		value = float64(bytesPerGiB) / 2
	}
	return int64(math.Ceil(value))
}
