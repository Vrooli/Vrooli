package video

import (
	"context"
	"slices"
	"strings"
	"testing"

	"image-tools/internal/models"
)

func TestNativeVideoRuntimeRejectsImageOnlyCLI(t *testing.T) {
	help := "vid_gen --backend --output-begin-idx --video-frames --diffusion-model --t5xxl --vae"
	if err := requireWanCLI(help); err != nil {
		t.Fatal(err)
	}
	if err := requireWanCLI(strings.Replace(help, "vid_gen", "img_gen", 1)); err == nil {
		t.Fatal("image-only CLI accepted for video generation")
	}
}

func TestStagedVideoRequiresRuntimeFlagsAndUsesCatalogSampling(t *testing.T) {
	base := "vid_gen --backend --output-begin-idx --video-frames --diffusion-model --t5xxl --vae"
	model := models.Model{Runtime: models.Runtime{
		VideoArtifacts: map[string]string{"high_noise_diffusion": "high.gguf"},
		VideoSampling:  &models.VideoSamplingProfile{GuidanceScale: 3.5, FlowShift: 3, HighNoiseSteps: 12, SeparateGuidancePasses: true},
	}}
	if requireWanModelCLI(base, model) == nil || requireWanModelCLI(base+" --high-noise-diffusion-model --high-noise-steps --batched-cfg", model) == nil {
		t.Fatal("accepted missing staged denoising or sampling flags")
	}
	if err := requireWanModelCLI(base+" --high-noise-diffusion-model --high-noise-steps --high-noise-cfg-scale --batched-cfg", model); err != nil {
		t.Fatal(err)
	}
	args, err := wanSamplingArgs(GenerationRequest{}, "high.gguf", model.Runtime.VideoSampling)
	want := []string{"--cfg-scale", "3.5", "--flow-shift", "3", "--high-noise-diffusion-model", "high.gguf", "--high-noise-steps", "12", "--high-noise-cfg-scale", "3.5", "--batched-cfg", "off"}
	if err != nil || !slices.Equal(args, want) {
		t.Fatalf("staged sampling = %v, %v", args, err)
	}
	if _, err := wanSamplingArgs(GenerationRequest{}, "high.gguf", nil); err == nil {
		t.Fatal("accepted undeclared staged sampling")
	}
	model.Runtime.VideoSampling.HighNoiseGuidanceScale = 5
	args, err = wanSamplingArgs(GenerationRequest{}, "high.gguf", model.Runtime.VideoSampling)
	if err != nil || !slices.Contains(args, "5") || args[slices.Index(args, "--high-noise-cfg-scale")+1] != "5" {
		t.Fatalf("explicit high-noise guidance = %v, %v", args, err)
	}
	if err := model.Runtime.VideoSampling.Validate(false); err == nil {
		t.Fatal("accepted high-noise settings without a second denoiser")
	}
}

func TestNativeVideoRuntimeUsesOnlyTheAdmittedDevice(t *testing.T) {
	t.Setenv("CUDA_VISIBLE_DEVICES", "inherited")
	t.Setenv("GGML_VK_VISIBLE_DEVICES", "inherited")
	t.Setenv("DISPLAY", ":stale")
	t.Setenv("WAYLAND_DISPLAY", "stale")
	for _, tc := range []struct {
		runtime NativeVideoRuntime
		backend string
		cuda    string
		vulkan  string
	}{
		{NativeVideoRuntime{program: "sd", device: "cpu"}, "cpu", "", ""},
		{NativeVideoRuntime{program: "sd-gpu", device: "vulkan", visible: "2"}, "te=cpu,diffusion=vulkan0,vae=vulkan0", "", "2"},
		{NativeVideoRuntime{program: "sd-gpu", device: "cuda", visible: "GPU-test"}, "te=cpu,diffusion=cuda0,vae=cuda0", "GPU-test", ""},
	} {
		t.Run(tc.runtime.device, func(t *testing.T) {
			cmd := tc.runtime.command(context.Background(), "-M", "vid_gen")
			if !slices.Equal(cmd.Args[1:3], []string{"--backend", tc.backend}) {
				t.Fatalf("unexpected command %v", cmd.Args)
			}
			for _, item := range []string{"CUDA_VISIBLE_DEVICES=" + tc.cuda, "GGML_VK_VISIBLE_DEVICES=" + tc.vulkan} {
				if !slices.Contains(cmd.Env, item) {
					t.Errorf("command environment missing %q", item)
				}
			}
			if tc.runtime.device == "vulkan" {
				for _, item := range cmd.Env {
					if strings.HasPrefix(item, "DISPLAY=") || strings.HasPrefix(item, "WAYLAND_DISPLAY=") {
						t.Fatalf("Vulkan worker inherited display: %s", item)
					}
				}
			}
		})
	}
}

func TestWanVAETilesKeepTheSameAreaAcrossRuntimeUnits(t *testing.T) {
	for _, tc := range []struct {
		pixels bool
		size   string
	}{
		{false, "16x16"},
		{true, "128x128"},
	} {
		runtime := NativeVideoRuntime{program: "sd-gpu", device: "vulkan", pixelVAETiles: tc.pixels}
		args := runtime.command(t.Context(), "-M", "vid_gen").Args
		if !slices.Equal(args[len(args)-3:], []string{"--vae-tiling", "--vae-tile-size", tc.size}) {
			t.Errorf("pixel units %v: incorrect Wan VAE tile in %v", tc.pixels, args)
		}
	}
}

func TestProcessLogTailKeepsTerminalError(t *testing.T) {
	var log processLogTail
	if _, err := log.Write([]byte(strings.Repeat("progress ", 2000))); err != nil {
		t.Fatal(err)
	}
	if _, err := log.Write([]byte("unable to allocate VAE workspace")); err != nil {
		t.Fatal(err)
	}
	if len(log) != 4096 || !strings.HasSuffix(string(log), "unable to allocate VAE workspace") {
		t.Fatalf("lost terminal diagnostic in %d bytes", len(log))
	}
}

func TestNativeVideoMemoryCLIRecognizesLayerPrefetch(t *testing.T) {
	const placement = "--params-backend --max-vram --mmap"
	for _, tc := range []struct {
		help   string
		legacy bool
		valid  bool
	}{
		{placement + " --stream-layers", true, true},
		{placement + " --disable-prefetch", false, true},
		{placement, false, false},
	} {
		legacy, err := checkVideoMemoryCLI(tc.help, true)
		if legacy != tc.legacy || (err == nil) != tc.valid {
			t.Errorf("inspect %q: legacy=%v, error=%v", tc.help, legacy, err)
		}
	}
}

func TestNativeVideoMemoryPlacementUsesAdmittedDeviceAndGraphBudget(t *testing.T) {
	ctx := t.Context()
	runtime := NativeVideoRuntime{program: "sd-gpu", device: "vulkan", visible: "2", legacyPrefetch: true}
	for _, tc := range []struct {
		profile models.VideoMemoryProfile
		args    []string
	}{
		{models.VideoMemoryProfile{ParameterSource: "disk", GraphVRAMMiB: 5632},
			[]string{"--params-backend", "disk", "--max-vram", "5.5", "--mmap"}},
		{models.VideoMemoryProfile{ParameterSource: "disk", TextEncoderSource: "host", GraphVRAMMiB: 5632},
			[]string{"--params-backend", "disk,te=cpu", "--max-vram", "5.5", "--mmap"}},
		{models.VideoMemoryProfile{ParameterSource: "host_denoiser", GraphVRAMMiB: 6144, PrefetchLayers: true, DisableVulkanBufferReuse: true},
			[]string{"--params-backend", "disk,diffusion=cpu", "--max-vram", "6", "--mmap", "--stream-layers"}},
	} {
		command, err := runtime.commandWithMemory(ctx, tc.profile, 11, "-M", "vid_gen")
		if err != nil {
			t.Fatal(err)
		}
		want := append([]string{"sd-gpu", "--backend", "vulkan0,te=cpu,vae=vulkan0"}, tc.args...)
		want = append(want, "-M", "vid_gen")
		if !slices.Equal(command.Args, want) || !slices.Contains(command.Env, "GGML_VK_VISIBLE_DEVICES=2") ||
			slices.Contains(command.Env, "GGML_VK_REUSE_BUFFERS=0") != tc.profile.DisableVulkanBufferReuse {
			t.Fatalf("unexpected memory placement %v", command.Args)
		}
		if _, err := runtime.commandWithMemory(ctx, tc.profile, 5); err == nil {
			t.Fatal("accepted a graph budget at or above its VRAM lease")
		}
		automatic := runtime
		automatic.legacyPrefetch = false
		command, err = automatic.commandWithMemory(ctx, tc.profile, 11, "-M", "vid_gen")
		if err != nil || slices.Contains(command.Args, "--stream-layers") {
			t.Fatalf("automatic prefetch added legacy flags: %v, %v", command, err)
		}
	}
}
