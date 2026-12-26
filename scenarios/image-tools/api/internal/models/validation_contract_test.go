package models

import (
	"math"
	"slices"
	"strings"
	"testing"

	"image-tools/internal/opid"
)

func TestNativeVideoConstraintsFollowArchitecture(t *testing.T) {
	r := testRegistry(t)
	m, _ := r.ByID("gpu-quality")
	m.ID = "native-video"
	m.Backend = "stable-diffusion.cpp"
	m.Operations = []string{opid.TextToVideo}
	m.Architecture = ArchWan22
	m.Runtime.VideoMemory = &VideoMemoryProfile{ParameterSource: "disk", TextEncoderSource: "host", GraphVRAMMiB: 8191}
	m.Runtime.VideoLimits = &VideoGenerationLimits{MaxFrames: 81, MaxSteps: 50}
	m.Runtime.VideoSampling = &VideoSamplingProfile{GuidanceScale: 1, FlowShift: 20, HighNoiseGuidanceScale: 12, HighNoiseSteps: 30}
	m.Runtime.VideoArtifacts = map[string]string{"high_noise_diffusion": "second"}
	if _, err := r.WithCustom([]Model{m}); err != nil {
		t.Fatalf("valid Wan at bounds: %v", err)
	}
	for name, change := range map[string]func(*Model){
		"memory backend":                func(m *Model) { m.Backend = BackendDiffusers },
		"memory source":                 func(m *Model) { m.Runtime.VideoMemory.ParameterSource = "automatic" },
		"encoder source":                func(m *Model) { m.Runtime.VideoMemory.TextEncoderSource = "automatic" },
		"lease exhausted":               func(m *Model) { m.Runtime.VideoMemory.GraphVRAMMiB++ },
		"second denoiser without steps": func(m *Model) { m.Runtime.VideoSampling.HighNoiseSteps = 0 },
		"missing sampling":              func(m *Model) { m.Runtime.VideoSampling = nil },
		"unbounded guidance":            func(m *Model) { m.Runtime.VideoSampling.GuidanceScale = math.NaN() },
		"unbounded second guidance":     func(m *Model) { m.Runtime.VideoSampling.HighNoiseGuidanceScale = math.Inf(1) },
		"CPU limit override":            func(m *Model) { m.Hardware.CPUCapable = true; m.Hardware.GPURequired = false },
		"invalid frame increment":       func(m *Model) { m.Runtime.VideoLimits.MaxFrames-- },
		"Wan limits on LTX": func(m *Model) {
			m.Architecture = ArchLTX23
			m.Runtime.VideoSampling = nil
			m.Runtime.VideoArtifacts = nil
		},
	} {
		t.Run(name, func(t *testing.T) {
			bad := m
			memory, sampling, limits := *m.Runtime.VideoMemory, *m.Runtime.VideoSampling, *m.Runtime.VideoLimits
			bad.Runtime.VideoMemory = &memory
			bad.Runtime.VideoSampling = &sampling
			bad.Runtime.VideoLimits = &limits
			change(&bad)
			if _, err := r.WithCustom([]Model{bad}); err == nil {
				t.Fatal("accepted invalid native video contract")
			}
		})
	}
}

func TestNativeImageComponentsAreDistinctPinnedWeights(t *testing.T) {
	r := testRegistry(t)
	m, _ := r.ByID("gpu-quality")
	m.ID = "native-image"
	m.Backend = "stable-diffusion.cpp"
	m.Operations = []string{opid.TextToImage}
	m.Architecture = ArchNone
	m.Runtime.ImageArtifacts = &NativeImageArtifacts{Diffusion: "base", TextEncoder: "encoder", VAE: "vae"}
	m.Runtime.ImageSampling = &NativeImageSampling{Steps: 1, CFGScale: 1}
	m.Runtime.ImageGPU = &NativeImageGPU{}
	for _, name := range []string{"base", "encoder", "vae"} {
		m.Source.Assets = append(m.Source.Assets, Asset{Filename: name, Kind: ArtifactGGUF, MinBytes: 1, SHA256: strings.Repeat("a", 64)})
	}
	if err := r.validateModel(m); err != nil {
		t.Fatal(err)
	}
	for name, change := range map[string]func(*Model){
		"missing":           func(m *Model) { m.Source.Assets = m.Source.Assets[:2] },
		"duplicate name":    func(m *Model) { m.Source.Assets = append(m.Source.Assets, m.Source.Assets[0]) },
		"reused":            func(m *Model) { m.Runtime.ImageArtifacts.VAE = "base" },
		"directory":         func(m *Model) { m.Runtime.ImageArtifacts.VAE = ".."; m.Source.Assets[2].Filename = ".." },
		"nested":            func(m *Model) { m.Runtime.ImageArtifacts.VAE = "a/b"; m.Source.Assets[2].Filename = "a/b" },
		"wrong kind":        func(m *Model) { m.Source.Assets[0].Kind = ArtifactONNX },
		"unpinned":          func(m *Model) { m.Source.Assets[0].SHA256 = "" },
		"zero minimum size": func(m *Model) { m.Source.Assets[0].MinBytes = 0 },
		"invalid guidance":  func(m *Model) { m.Runtime.ImageSampling = &NativeImageSampling{Steps: 1, CFGScale: math.Inf(1)} },
		"wrong GPU backend": func(m *Model) {
			m.Runtime.ImageSampling = nil
			m.Runtime.ImageArtifacts = nil
			m.Backend = BackendDiffusers
		},
	} {
		t.Run(name, func(t *testing.T) {
			bad := m
			parts := *m.Runtime.ImageArtifacts
			bad.Runtime.ImageArtifacts = &parts
			bad.Source.Assets = slices.Clone(m.Source.Assets)
			change(&bad)
			if err := r.validateModel(bad); err == nil {
				t.Fatal("accepted invalid native image contract")
			}
		})
	}
}
