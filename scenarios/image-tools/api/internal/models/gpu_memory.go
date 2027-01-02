package models

import (
	"fmt"
	"math"
	"slices"

	"image-tools/internal/opid"
)

// GenerationVRAM describes one qualified, staged text-to-image pipeline.
// The normal model minimum still covers adapters and a more conservative
// streamed retry. Only unconditioned generation uses the lower floor.
type GenerationVRAM struct {
	MinVRAMMiB         int64 `json:"min_vram_mib"`
	ExtraBytesPerPixel int64 `json:"extra_bytes_per_pixel"`
}

// Canvas matches the generation request. An omitted axis uses the model's
// native size. The runtime snaps the other axes down to its latent stride.
type Canvas struct{ Width, Height int32 }

// GPUMemory is the demand for one inference, in bytes. Variations execute
// sequentially. Resident is optional, and zero for a single-placement model.
type GPUMemory struct {
	Minimum, Resident, Conservative int64
}

func (m Model) GPUMemory(operation string, canvas Canvas, conditioned bool) GPUMemory {
	h := m.Hardware
	normal := int64(h.MinVRAMGB) << 30
	d := GPUMemory{Minimum: normal, Conservative: normal, Resident: int64(h.ResidentVRAMGB) << 30}
	p := h.GenerationVRAM
	if p == nil || operation != opid.TextToImage {
		return d
	}
	if !conditioned {
		d.Minimum = p.MinVRAMMiB << 20
	}
	g := m.Geometry()
	axis := func(requested int32, native int) int64 {
		if requested <= 0 {
			return int64(native)
		}
		return int64(g.snap(int(requested)))
	}
	pixels := axis(canvas.Width, g.NativeWidth) * axis(canvas.Height, g.NativeHeight)
	extra := max(0, pixels-int64(g.NativeWidth)*int64(g.NativeHeight))
	// Saturate absurd requests at an unserviceable demand rather than
	// wrapping into a small claim. The protocol permits two int32 axes.
	if extra > (math.MaxInt64-d.Resident)/p.ExtraBytesPerPixel {
		return GPUMemory{Minimum: math.MaxInt64, Conservative: math.MaxInt64}
	}
	delta := extra * p.ExtraBytesPerPixel
	d.Minimum += delta
	d.Resident += delta
	d.Conservative += delta
	return d
}

func (m Model) validateGPUMemory() error {
	h := m.Hardware
	if int64(h.MinVRAMGB) > math.MaxInt64>>30 || int64(h.ResidentVRAMGB) > math.MaxInt64>>30 ||
		h.ResidentVRAMGB != 0 && (h.MinVRAMGB <= 0 || h.ResidentVRAMGB <= h.MinVRAMGB) {
		return fmt.Errorf("resident_vram_gb must exceed a positive min_vram_gb and fit in bytes")
	}
	p := h.GenerationVRAM
	if p == nil {
		return nil
	}
	// The worker leaves 512 MiB for allocations outside PyTorch.
	g := m.Geometry()
	family, ok := DiffusersFamilyByName(m.Runtime.Family)
	if m.Backend != BackendDiffusers || !ok || !family.Staged || !slices.Contains(family.Operations, opid.TextToImage) || !m.Source.HasRepo() ||
		!m.ServesOperation(opid.TextToImage) || !g.Declared() || max(g.NativeWidth, g.NativeHeight) > math.MaxInt32 ||
		p.MinVRAMMiB <= 512 || p.MinVRAMMiB >= int64(h.MinVRAMGB)<<10 || p.ExtraBytesPerPixel <= 0 || h.ResidentVRAMGB == 0 {
		return fmt.Errorf("generation_vram requires staged generation, native geometry, a lower streamed floor, positive pixel sizing and a resident tier")
	}
	return nil
}
