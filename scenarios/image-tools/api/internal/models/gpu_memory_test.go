package models

import (
	"math"
	"testing"
)

func TestGenerationMemoryFollowsTheCanvasAndKeepsTheModelFloorForOtherWork(t *testing.T) {
	r, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	klein, _ := r.ByID("flux-2-klein-4b")
	const gib = int64(1 << 30)
	for _, tc := range []struct {
		name, op                 string
		canvas                   Canvas
		conditioned              bool
		minimum, resident, retry int64
	}{
		{"native", "text_to_image", Canvas{}, false, 3584 << 20, 12 * gib, 6 * gib},
		{"smaller", "text_to_image", Canvas{512, 512}, false, 3584 << 20, 12 * gib, 6 * gib},
		{"larger", "text_to_image", Canvas{1536, 1536}, false, 29 * gib / 4, 63 * gib / 4, 39 * gib / 4},
		{"only width snapped", "text_to_image", Canvas{1542, 0}, false, 5 * gib, 27 * gib / 2, 15 * gib / 2},
		{"adapters", "text_to_image", Canvas{}, true, 6 * gib, 12 * gib, 6 * gib},
		{"edit", "edit_instruct", Canvas{}, false, 6 * gib, 12 * gib, 6 * gib},
	} {
		t.Run(tc.name, func(t *testing.T) {
			demand := klein.GPUMemory(tc.op, tc.canvas, tc.conditioned)
			if demand != (GPUMemory{tc.minimum, tc.resident, tc.retry}) {
				t.Fatalf("got %+v, expected %d/%d/%d", demand, tc.minimum, tc.resident, tc.retry)
			}
		})
	}
	if got := klein.GPUMemory("text_to_image", Canvas{math.MaxInt32, math.MaxInt32}, false); got.Minimum != math.MaxInt64 {
		t.Fatalf("overflowed request fit in memory: %+v", got)
	}
	sd, _ := r.ByID("sd-1.5")
	if got := sd.GPUMemory("text_to_image", Canvas{}, false); got.Minimum != 6*gib || got.Resident != 0 {
		t.Fatalf("changed non-staged model: %+v", got)
	}
}

func TestInvalidGenerationProfileIsRefused(t *testing.T) {
	r, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	base, _ := r.ByID("flux-2-klein-4b")
	for name, mutate := range map[string]func(m *Model){
		"no streamed budget":      func(m *Model) { m.Hardware.GenerationVRAM.MinVRAMMiB = 0 },
		"no allocator headroom":   func(m *Model) { m.Hardware.GenerationVRAM.MinVRAMMiB = 512 },
		"invalid streamed tier":   func(m *Model) { m.Hardware.GenerationVRAM.MinVRAMMiB = 6144 },
		"no resident budget":      func(m *Model) { m.Hardware.ResidentVRAMGB = 0 },
		"invalid placement order": func(m *Model) { m.Hardware.ResidentVRAMGB = m.Hardware.MinVRAMGB },
		"no pixel allowance":      func(m *Model) { m.Hardware.GenerationVRAM.ExtraBytesPerPixel = 0 },
		"no geometry":             func(m *Model) { m.IO.NativeResolution = "" },
		"no staged worker":        func(m *Model) { m.Runtime.Family = "instruct-pix2pix" },
	} {
		t.Run(name, func(t *testing.T) {
			m := base
			clone := *base.Hardware.GenerationVRAM
			m.Hardware.GenerationVRAM = &clone
			mutate(&m)
			if err := m.validateResources(); err == nil {
				t.Fatalf("accepted %+v", m.Hardware)
			}
		})
	}
}
