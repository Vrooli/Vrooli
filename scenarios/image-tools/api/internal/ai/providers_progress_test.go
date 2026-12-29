package ai

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"
	"time"

	"image-tools/internal/backends"
	"image-tools/internal/models"
	"image-tools/internal/storage"
	"image-tools/internal/technique"
)

// A native library can write large diagnostics without line breaks. Exercise
// actual process pipes, including a stage split across writes and a final error.
func TestDiffusersDrainsLargeWorkerOutput(t *testing.T) {
	if os.Getenv("IMAGE_TOOLS_TEST_NOISY_WORKER") == "1" {
		fmt.Fprint(os.Stderr, "IMAGE_TOOLS_PROGRESS runtime\r")
		fmt.Fprint(os.Stderr, strings.Repeat("x", 3<<20), "IMAGE_TOOLS_PROGRESS finish\n")
		fmt.Fprint(os.Stderr, strings.Repeat("background output\n", 8192))
		fmt.Fprint(os.Stderr, "IMAGE_TOOLS_PRO")
		fmt.Fprint(os.Stderr, "GRESS step 1/4\nCUDA out of memory")
		os.Exit(1)
	}
	t.Setenv("IMAGE_TOOLS_TEST_NOISY_WORKER", "1")
	binary, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	var messages []string
	process := backendProcess{name: "diffusers", progressScan: scanDiffusersProgress}
	runner, _, _, err := process.execute(ctx, binary,
		[]string{"-test.run=^TestDiffusersDrainsLargeWorkerOutput$", "--", "private-prompt"},
		func(_ float64, msg string) { messages = append(messages, msg) })
	if ctx.Err() != nil || runner != "stream" || !slices.Equal(messages, []string{"Loading image engine", "Sampling step 1 of 4"}) {
		t.Fatalf("worker did not drain, context=%v runner=%s messages=%q", ctx.Err(), runner, messages)
	}
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 1 || len(err.Error()) > 65536 ||
		!strings.Contains(err.Error(), "CUDA out of memory") || strings.Contains(err.Error(), "private-prompt") {
		t.Fatal("expected a bounded diagnostic with the final failure and no request arguments")
	}
}

// TestScanStableDiffusionProgress checks that only the sd-cli SAMPLING bar
// (iteration-rate suffix) drives progress, while the model-load / vae-decode
// byte bars and noise lines are ignored.
func TestScanStableDiffusionProgress(t *testing.T) {
	cases := []struct {
		name     string
		line     string
		wantOK   bool
		wantFrac float64
	}{
		{"sampler mid", "  |============>      | 3/20 - 3.58s/it", true, 0.15},
		{"sampler done", "  |####################| 20/20 - 3.58s/it", true, 1.0},
		{"sampler it/s", "  |=====>              | 1/4 - 2.0it/s", true, 0.25},
		{"tensor byte bar", "  |####| 196/196 - 2.28GB/s", false, 0},
		{"vae byte bar", "  |####| 140/140 - 939.25MB/s", false, 0},
		{"info line", "[INFO ] stable-diffusion.cpp:4432 - generate_image 512x512", false, 0},
		{"empty", "", false, 0},
		{"clamp over-total", "  |####| 21/20 - 3.0s/it", true, 1.0},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			frac, msg, ok := scanStableDiffusionProgress(c.line)
			if ok != c.wantOK {
				t.Fatalf("ok=%v want %v (line=%q)", ok, c.wantOK, c.line)
			}
			if ok && frac != c.wantFrac {
				t.Fatalf("frac=%v want %v (line=%q)", frac, c.wantFrac, c.line)
			}
			if ok && msg == "" {
				t.Fatalf("expected non-empty message for %q", c.line)
			}
		})
	}
}

// TestExecProvider_StreamsProgress verifies that when a Request carries a
// Progress sink and the provider has a progressScan, Execute streams parsed
// progress fractions through it (instead of running silently to completion).
func TestExecProvider_StreamsProgress(t *testing.T) {
	lines := []string{
		"[INFO ] loading model",
		"  |#####| 196/196 - 2.28GB/s", // ignored (byte bar)
		"  |==>  | 1/4 - 3.0s/it",
		"  |#### | 2/4 - 3.0s/it",
		"  |#####| 4/4 - 3.0s/it",
	}
	p := &execProvider{
		backendProcess: backendProcess{
			name:    "stable-diffusion.cpp",
			program: "sd",

			progressScan: scanStableDiffusionProgress,
			stream: func(_ context.Context, _ string, _ []string, onLine func(string)) error {
				for _, l := range lines {
					onLine(l)
				}
				return nil
			},
		}, techniques: technique.Single("text_to_image", technique.StableDiffusionCpp),
	}
	var got []float64
	req := backends.Request{
		Operation: "text_to_image",
		Model:     models.Model{ID: "sd-1.5"},
		ModelDir:  "/models/sd-1.5",
		Output:    storage.OutputTarget{LocalPath: "/out.png"},
		Params:    map[string]string{"prompt": "a cat"},
		Progress:  func(frac float64, _ string) { got = append(got, frac) },
	}
	res, err := p.Execute(context.Background(), req)
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	want := []float64{0.25, 0.5, 1.0}
	if len(got) != len(want) {
		t.Fatalf("progress updates=%v want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("progress[%d]=%v want %v (all=%v)", i, got[i], want[i], got)
		}
	}
	if res.Meta["runner"] != "stream" {
		t.Fatalf("expected stream runner metadata, got %+v", res.Meta)
	}
}

// TestExecProvider_StreamErrorPropagates ensures a non-zero exit from the
// streaming backend surfaces as an execution failure.
func TestExecProvider_StreamErrorPropagates(t *testing.T) {
	p := &execProvider{
		backendProcess: backendProcess{
			name:    "stable-diffusion.cpp",
			program: "sd",

			progressScan: scanStableDiffusionProgress,
			stream: func(context.Context, string, []string, func(string)) error {
				return errors.New("sd boom")
			},
		}, techniques: technique.Single("text_to_image", technique.StableDiffusionCpp),
	}
	req := backends.Request{
		Operation: "text_to_image",
		Model:     models.Model{ID: "sd-1.5"},
		ModelDir:  "/models/sd-1.5",
		Output:    storage.OutputTarget{LocalPath: "/out.png"},
		Params:    map[string]string{"prompt": "a cat"},
		Progress:  func(float64, string) {},
	}
	if _, err := p.Execute(context.Background(), req); err == nil || !strings.Contains(err.Error(), "execution failed") {
		t.Fatalf("expected execution failed error, got %v", err)
	}
}

// TestExecProvider_NoProgressUsesPlainRunner confirms backward compatibility:
// with no Progress sink, Execute uses the plain run path (not the stream path),
// so existing callers/tests are unaffected.
func TestExecProvider_NoProgressUsesPlainRunner(t *testing.T) {
	var plainCalls, streamCalls int
	p := &execProvider{
		backendProcess: backendProcess{
			name:    "stable-diffusion.cpp",
			program: "sd",

			progressScan: scanStableDiffusionProgress,
			run: func(context.Context, string, []string) error {
				plainCalls++
				return nil
			},
			stream: func(context.Context, string, []string, func(string)) error {
				streamCalls++
				return nil
			},
		}, techniques: technique.Single("text_to_image", technique.StableDiffusionCpp),
	}
	req := backends.Request{
		Operation: "text_to_image",
		Model:     models.Model{ID: "sd-1.5"},
		ModelDir:  "/models/sd-1.5",
		Output:    storage.OutputTarget{LocalPath: "/out.png"},
		Params:    map[string]string{"prompt": "a cat"},
		// Progress nil
	}
	if _, err := p.Execute(context.Background(), req); err != nil {
		t.Fatalf("execute: %v", err)
	}
	if plainCalls != 1 || streamCalls != 0 {
		t.Fatalf("plain=%d stream=%d want 1/0", plainCalls, streamCalls)
	}
}

// TestExecProvider_GPUCapableProbe verifies the install probe overrides the
// static type capability: a GPU-capable backend TYPE whose installed binary has
// no GPU backend (probe=false) is reported CPU-only, so the selector labels its
// runs local-cpu instead of lying with "Running on your GPU".
func TestExecProvider_GPUCapableProbe(t *testing.T) {
	mk := func(typeCap bool, probe func(context.Context, string) bool) *execProvider {
		return &execProvider{
			backendProcess: backendProcess{
				name:       "stable-diffusion.cpp",
				program:    "sd",
				gpuCapable: typeCap,
				gpuProbe: cachedGPUProbe(func(ctx context.Context, path string) gpuResult {
					if probe(ctx, path) {
						return gpuReady
					}
					return gpuCPUOnly
				}),
				lookPath: func(string) (string, error) { return "/usr/bin/sd", nil },
			},
		}
	}
	var probeCalls int
	cpuOnly := mk(true, func(context.Context, string) bool { probeCalls++; return false })
	if cpuOnly.GPUCapable() {
		t.Fatal("expected CPU-only install to report GPUCapable=false")
	}
	// Cached: a second call must not re-probe.
	_ = cpuOnly.GPUCapable()
	if probeCalls != 1 {
		t.Fatalf("probe called %d times, want 1 (cached)", probeCalls)
	}

	gpuBuild := mk(true, func(context.Context, string) bool { return true })
	if !gpuBuild.GPUCapable() {
		t.Fatal("expected GPU build to report GPUCapable=true")
	}

	// A type that is not GPU-capable never probes.
	cpuType := mk(false, func(context.Context, string) bool { t.Fatal("should not probe a non-GPU type"); return true })
	if cpuType.GPUCapable() {
		t.Fatal("non-GPU type must report false")
	}

	// Not installed (lookPath fails) → cannot use a GPU.
	notInstalled := mk(true, func(context.Context, string) bool { return true })
	notInstalled.lookPath = func(string) (string, error) { return "", errors.New("not found") }
	if notInstalled.GPUCapable() {
		t.Fatal("uninstalled backend must report GPUCapable=false")
	}
}

func TestStableDiffusionGPUCapabilityRecoversWhenPreferredExecutableAppears(t *testing.T) {
	installed := false
	probeCalls := 0
	p := &execProvider{backendProcess: backendProcess{
		name: "stable-diffusion.cpp", program: "sd", programAliases: []string{"sd-gpu"}, gpuCapable: true,
		lookPath: func(name string) (string, error) {
			if name == "sd-gpu" {
				if installed {
					return "/opt/vrooli/bin/sd-gpu", nil
				}
				return "", errors.New("not installed")
			}
			if name == "sd" {
				return "/usr/bin/sd", nil
			}
			return "", errors.New("not found")
		},
		gpuProbe: cachedGPUProbe(func(_ context.Context, program string) gpuResult {
			probeCalls++
			if program == "/opt/vrooli/bin/sd-gpu" {
				return gpuReady
			}
			return gpuCPUOnly
		}),
	}}
	if p.GPUCapable() {
		t.Fatal("CPU-only sd executable was reported GPU-capable")
	}
	installed = true
	if !p.GPUCapable() {
		t.Fatal("installing sd-gpu while image-tools is running did not recover GPU capability")
	}
	if probeCalls != 2 {
		t.Fatalf("GPU probe calls = %d, want one probe per distinct executable", probeCalls)
	}
}

func TestExecProviderGPUCapabilityIsRestrictedToGPUQualifiedOperations(t *testing.T) {
	var onnxSpec providerSpec
	for _, s := range providerSpecs() {
		if s.name == "onnxruntime" {
			onnxSpec = s
		}
	}
	provider := &execProvider{backendProcess: backendProcess{
		name: "onnxruntime", program: pythonProgram, pythonInterpreter: "/venv/bin/python", gpuCapable: true,
		gpuProbe: func(context.Context, string) bool { return true },
	}, gpuOps: opSet(onnxSpec.gpuQualifiedOps)}
	for _, operation := range []string{"background_removal", "segment", "depth_map", "face_restore", "face_swap", "colorize", "denoise"} {
		if !provider.GPUCapableFor(operation) {
			t.Errorf("ONNX Runtime %s should be GPU-capable when CUDAExecutionProvider is present", operation)
		}
	}
	for _, operation := range []string{"deblur", "object_detection", "ocr", "nsfw_classify", "age_estimate", "embedding"} {
		if provider.GPUCapableFor(operation) {
			t.Errorf("ONNX Runtime %s must not claim GPU support before operation qualification", operation)
		}
	}

	sam2 := &execProvider{backendProcess: backendProcess{
		name: "sam2-transformers", program: pythonProgram, pythonInterpreter: "/venv/bin/python", gpuCapable: true,
		gpuProbe: func(context.Context, string) bool { return true },
	}, techniques: technique.Single("segment", technique.SAM2Sidecar)}
	if !sam2.GPUCapableFor("segment") {
		t.Fatal("qualified SAM2 segment operation should retain its CUDA path")
	}
}

func TestDiffusersProgressOnlyReportsKnownStagesAndRealSteps(t *testing.T) {
	for _, line := range []string{"step 1/3", "1/3 1.4s/it", "log IMAGE_TOOLS_PROGRESS sample", "IMAGE_TOOLS_PROGRESS model /path", "IMAGE_TOOLS_PROGRESS step 0/1", "IMAGE_TOOLS_PROGRESS step 1/0", "IMAGE_TOOLS_PROGRESS step 3/2", "IMAGE_TOOLS_PROGRESS step 2/3 more", "IMAGE_TOOLS_PROGRESS sample-layer 1/4 2/1", "IMAGE_TOOLS_PROGRESS encode-layer 1/36 prompt", "IMAGE_TOOLS_PROGRESS sample-layer 0/4 1/25", "IMAGE_TOOLS_PROGRESS encoder-load 2/1", "IMAGE_TOOLS_PROGRESS denoiser-load 2/25 /home/user", "IMAGE_TOOLS_PROGRESS step 1/999999"} {
		if _, msg, ok := scanDiffusersProgress(line); ok || msg != "" {
			t.Errorf("unexpected job message %q from %q", msg, line)
		}
	}
	last := 0.0
	for _, stage := range []string{"runtime", "encoder", "encoder-load 1/27", "encoder-load 27/27", "encode", "encode-layer 36/36", "denoiser", "denoiser-load 25/25", "sample", "sample-layer 1/4 25/25", "step 1/4", "sample-layer 2/4 3/25", "step 4/4", "finish", "saved"} {
		frac, msg, ok := scanDiffusersProgress("IMAGE_TOOLS_PROGRESS " + stage)
		if !ok || msg == "" || frac <= last || frac >= 1 || stage == "step 4/4" && msg != "Sampling step 4 of 4" {
			t.Errorf("stage %q yielded %v %q %v", stage, frac, msg, ok)
		}
		last = frac
	}
}
