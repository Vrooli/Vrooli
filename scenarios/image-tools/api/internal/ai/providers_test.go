package ai

import (
	"context"
	"encoding/json"
	"errors"
	"image-tools/internal/modelenv"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"image-tools/internal/backends"
	"image-tools/internal/capability"
	internaljobs "image-tools/internal/jobs"
	"image-tools/internal/models"
	"image-tools/internal/storage"
	"image-tools/internal/technique"
)

type fakeWarmRunner struct {
	calls int
	err   error
}

func (f *fakeWarmRunner) Run(context.Context, string, []string) error {
	f.calls++
	return f.err
}

func (f *fakeWarmRunner) Close() error { return nil }

func TestExecProvider_DiffusersReceivesCapacityDeviceDecision(t *testing.T) {
	for _, gpu := range []bool{false, true} {
		device := "cpu"
		if gpu {
			device = "cuda"
		}
		p := &execProvider{
			backendProcess: backendProcess{
				name: "diffusers", program: "python3", pythonInterpreter: "/private/python",

				run: func(ctx context.Context, program string, args []string) error {
					if got := strings.Join(args, " "); !strings.HasSuffix(got, "--device "+device) {
						t.Fatalf("device decision lost: %s", got)
					}
					return nil
				},
			}, techniques: technique.Single("edit_instruct", func(backends.Request, string) ([]string, error) {
				return []string{"-m", "image_tools_sidecar.edit_instruct"}, nil
			}),
		}
		if _, err := p.Execute(context.Background(), backends.Request{Operation: "edit_instruct", GPU: gpu, Output: storage.OutputTarget{LocalPath: "/out.png"}}); err != nil {
			t.Fatal(err)
		}
	}
}

func TestGPUDeviceBindingIsPerProcess(t *testing.T) {
	t.Setenv("CUDA_VISIBLE_DEVICES", "GPU-operator-default")
	ctx := context.WithValue(context.Background(), gpuDeviceContextKey{}, "GPU-reserved")
	cmd := inferenceCommand(ctx, "/bin/true")
	visible := []string{}
	for _, value := range cmd.Env {
		if strings.HasPrefix(value, "CUDA_VISIBLE_DEVICES=") {
			visible = append(visible, value)
		}
	}
	if len(visible) != 1 || visible[0] != "CUDA_VISIBLE_DEVICES=GPU-reserved" {
		t.Fatalf("subprocess lost or duplicated its binding: %v", visible)
	}
	unrelated := inferenceCommand(context.Background(), "/bin/true")
	for _, value := range unrelated.Env {
		if strings.Contains(value, "GPU-reserved") {
			t.Fatal("per-request binding leaked into an unrelated request")
		}
	}
	if os.Getenv("CUDA_VISIBLE_DEVICES") != "GPU-operator-default" {
		t.Fatal("per-request binding changed the serving process")
	}
}

func TestHeadlessVulkanWorkerUsesProbeEnvironment(t *testing.T) {
	t.Setenv("DISPLAY", ":invalid")
	t.Setenv("WAYLAND_DISPLAY", "invalid")
	ctx := context.WithValue(context.Background(), headlessVulkanKey{}, true)
	for _, entry := range inferenceCommand(ctx, "realesrgan-ncnn-vulkan").Env {
		if strings.HasPrefix(entry, "DISPLAY=") || strings.HasPrefix(entry, "WAYLAND_DISPLAY=") {
			t.Fatalf("headless worker inherited display connection: %s", entry)
		}
	}
}

func TestInferenceCommandUsesOnlyAdmittedGPUBudget(t *testing.T) {
	t.Setenv("IMAGE_TOOLS_GPU_BUDGET_BYTES", "999999")
	ctx := context.WithValue(context.Background(), gpuBudgetContextKey{}, int64(6<<30))
	for _, tc := range []struct {
		ctx  context.Context
		want string
	}{
		{ctx, "IMAGE_TOOLS_GPU_BUDGET_BYTES=6442450944"},
		{context.Background(), "IMAGE_TOOLS_GPU_BUDGET_BYTES="},
	} {
		var got []string
		for _, value := range inferenceCommand(tc.ctx, "/bin/true").Env {
			if strings.HasPrefix(value, "IMAGE_TOOLS_GPU_BUDGET_BYTES=") {
				got = append(got, value)
			}
		}
		if len(got) != 1 || got[0] != tc.want {
			t.Fatalf("budget environment = %v, want %s", got, tc.want)
		}
	}
}

// Contract: no inference process starts without the containment overlay, with
// or without a GPU/CPU admission binding, and the overlay beats any cache the
// serving process inherited.
func TestInferenceCommandsCarryEveryModelCachePin(t *testing.T) {
	root := t.TempDir()
	t.Cleanup(modelenv.SwapRoot(root))
	t.Setenv("HF_HOME", "/home/operator/.cache/huggingface")
	t.Setenv("TORCH_HOME", "/home/operator/.cache/torch")
	contexts := map[string]context.Context{
		"unbound": context.Background(),
		"gpu":     context.WithValue(context.Background(), gpuDeviceContextKey{}, "GPU-reserved"),
		"cpu":     context.WithValue(context.Background(), cpuThreadsContextKey{}, 3),
		"libs":    context.WithValue(context.Background(), pythonRuntimeEnvKey{}, map[string]string{"LD_LIBRARY_PATH": "/venv/nvidia/lib"}),
	}
	builders := map[string]func(context.Context) []string{
		"inference": func(ctx context.Context) []string { return inferenceCommand(ctx, "/bin/true").Env },
		"probe": func(ctx context.Context) []string {
			return pythonProbeCommand(ctx, "/venv/bin/python", "-c", "pass").Env
		},
	}
	for builder, build := range builders {
		for name, ctx := range contexts {
			env := map[string]string{}
			for _, item := range build(ctx) {
				k, v, _ := strings.Cut(item, "=")
				env[k] = v
			}
			for variable, dir := range modelenv.MustLoad().Pins(root) {
				if env[variable] != dir {
					t.Fatalf("%s/%s: %s=%q, want the managed %q", builder, name, variable, env[variable], dir)
				}
			}
			if env["HF_HUB_OFFLINE"] != "1" || env["IMAGE_TOOLS_SIDECAR_NETWORK"] != "blocked" {
				t.Fatalf("%s/%s: inference must run offline with the network guard: %v", builder, name, env)
			}
		}
	}
}

func TestTripoSRProviderSupportsReservedGPUUUID(t *testing.T) {
	provider := &execProvider{backendProcess: backendProcess{name: "triposr"}}
	if !provider.SupportsGPUUUID() {
		t.Fatal("TripoSR uses torch CUDA and must honor the broker-reserved CUDA_VISIBLE_DEVICES UUID")
	}
}

func TestRealesrganProviderBindsTheLeasedDevice(t *testing.T) {
	provider := &execProvider{backendProcess: backendProcess{name: "realesrgan-ncnn-vulkan", gpuCapable: true}}
	if !provider.SupportsGPUUUID() {
		t.Fatal("ncnn-vulkan must be admitted by UUID so the lease and the Vulkan device are the same GPU")
	}
}

func TestCPUThreadBudgetAlsoBoundsSoftwareVulkan(t *testing.T) {
	ctx := context.WithValue(context.Background(), cpuThreadsContextKey{}, 3)
	got := map[string]string{}
	for _, value := range inferenceCommand(ctx, "/bin/true").Env {
		key, val, _ := strings.Cut(value, "=")
		got[key] = val
	}
	if got["LP_NUM_THREADS"] != "3" || got["OMP_NUM_THREADS"] != "3" {
		t.Fatalf("admitted threads not enforced on every pool: %v", got)
	}
}

// TestRegisterProviders_SatisfiesBootInvariant proves the real provider set
// covers every Phase-3 AI op with a standalone (non-ComfyUI) backend, so the
// boot-time backends.Validate invariant holds.
func TestRegisterProviders_SatisfiesBootInvariant(t *testing.T) {
	reg := backends.New()
	if err := RegisterProviders(reg, func(string) (string, error) { return "/bin/x", nil }, nil, ""); err != nil {
		t.Fatalf("register: %v", err)
	}
	if err := reg.Validate(); err != nil {
		t.Fatalf("boot invariant failed: %v", err)
	}
	for _, op := range Names() {
		// A preset is a product-level door: admission rewrites it into the
		// operation it runs before a job exists, so it never selects a provider
		// of its own. What must be runnable is the operation behind it.
		manifest, ok := capability.Get(op)
		if ok && manifest.Preset != nil {
			if len(reg.Providers(manifest.Preset.Runs)) == 0 {
				t.Errorf("preset %q runs %q, which has no registered provider", op, manifest.Preset.Runs)
			}
			continue
		}
		if len(reg.Providers(op)) == 0 {
			t.Errorf("op %q has no registered provider", op)
		}
	}
}

// TestProgramName_PythonUsesVenvInterpreter proves the isolation seam: a Python
// backend invokes the scenario's absolute venv interpreter when one is set,
// resolves to NO program (empty — never a bare host "python3") when it is not,
// and a non-Python backend is never rewritten to the interpreter (its alias/PATH
// resolution is untouched).
func TestProgramName_PythonUsesVenvInterpreter(t *testing.T) {
	const venv = "/data/image-tools/pyenv/bin/python"

	py := &execProvider{backendProcess: backendProcess{name: "diffusers", program: "python3", pythonInterpreter: venv}}
	if got := py.programName(); got != venv {
		t.Errorf("python backend with venv: programName() = %q, want %q", got, venv)
	}

	// No venv → no fallback to the shared host python3 (that is the contamination
	// the isolation seam exists to prevent). programName() is empty; Availability/
	// Execute then report the backend unavailable.
	pyNoVenv := &execProvider{backendProcess: backendProcess{name: "diffusers", program: "python3"}}
	if got := pyNoVenv.programName(); got != "" {
		t.Errorf("python backend without venv must NOT fall back to PATH python3, got %q", got)
	}

	// A non-python backend must ignore the interpreter entirely.
	sd := &execProvider{backendProcess: backendProcess{name: "sd", program: "sd", pythonInterpreter: venv}}
	if got := sd.programName(); got != "sd" {
		t.Errorf("non-python backend must not use the venv interpreter, got %q", got)
	}

	// GPU-alias resolution for non-python backends is unaffected by the seam.
	sdGPU := &execProvider{
		backendProcess: backendProcess{
			name: "sd", program: "sd", programAliases: []string{"sd-gpu"}, pythonInterpreter: venv,
			lookPath: func(f string) (string, error) {
				if f == "sd-gpu" {
					return "/usr/bin/sd-gpu", nil
				}
				return "", errors.New("not found")
			},
		},
	}
	if got := sdGPU.programName(); got != "sd-gpu" {
		t.Errorf("alias resolution broken by seam: got %q, want sd-gpu", got)
	}
}

// TestPythonBackendUnavailableWithoutVenv proves the isolation contract end to
// end: with no provisioned interpreter a Python backend is reported UNAVAILABLE
// (with remediation) and refuses to Execute — it never probes or runs a bare host
// python3. The lookPath is wired to "succeed" for any program so a regression that
// reintroduced a PATH fallback would wrongly flip the backend available and fail.
func TestPythonBackendUnavailableWithoutVenv(t *testing.T) {
	p := &execProvider{
		backendProcess: backendProcess{
			name:      "diffusers",
			program:   "python3",
			imports:   []string{"diffusers", "torch", "PIL"},
			provision: deriveProvision("uv"),
			lookPath:  func(string) (string, error) { return "/usr/bin/python3", nil },
			checkPy:   func(context.Context, string, []string) error { return nil },
		},
	}

	a := p.Availability(context.Background())
	if a.Available {
		t.Fatalf("python backend must be unavailable without a provisioned venv: %+v", a)
	}
	if !strings.Contains(a.Detail, "not provisioned") {
		t.Errorf("detail should explain the venv is not provisioned: %q", a.Detail)
	}
	if !strings.Contains(a.Provision, "vrooli host install uv") {
		t.Errorf("provision should point at uv: %q", a.Provision)
	}

	req := backends.Request{
		Operation: "edit_instruct",
		Model:     models.Model{ID: "m1"},
		ModelDir:  "/models/m1",
		InputKeys: []string{"/in.png"},
		Output:    storage.OutputTarget{LocalPath: "/out.png"},
	}
	if _, err := p.Execute(context.Background(), req); err == nil || !strings.Contains(err.Error(), "not provisioned") {
		t.Fatalf("Execute must refuse when the venv is unprovisioned, got %v", err)
	}
}

// TestRegisterProviders_ThreadsInterpreterToPythonBackendsOnly proves the venv
// interpreter reaches every Python backend and no binary backend.
func TestRegisterProviders_ThreadsInterpreterToPythonBackendsOnly(t *testing.T) {
	reg := backends.New()
	const venv = "/data/pyenv/bin/python"
	if err := RegisterProviders(reg, func(string) (string, error) { return venv, nil }, nil, venv); err != nil {
		t.Fatalf("register: %v", err)
	}
	for _, s := range providerSpecs() {
		for _, p := range reg.Providers(s.ops()[0]) {
			ep, ok := p.(*execProvider)
			if !ok || ep.name != s.name {
				continue
			}
			if s.isPython() {
				if ep.pythonInterpreter != venv {
					t.Errorf("python backend %q did not receive venv interpreter (got %q)", s.name, ep.pythonInterpreter)
				}
				if ep.programName() != venv {
					t.Errorf("python backend %q programName = %q, want venv", s.name, ep.programName())
				}
			} else if ep.pythonInterpreter != "" {
				t.Errorf("binary backend %q must not carry a venv interpreter (got %q)", s.name, ep.pythonInterpreter)
			}
		}
	}
}

// TestExecProvider_Availability proves availability tracks the program on PATH.
func TestExecProvider_Availability(t *testing.T) {
	reg := backends.New()
	missing := func(string) (string, error) { return "", errors.New("not found") }
	if err := RegisterProviders(reg, missing, nil, ""); err != nil {
		t.Fatalf("register: %v", err)
	}
	for _, p := range reg.Providers("upscale") {
		if p.Available(context.Background()) {
			t.Errorf("provider %q should be unavailable when its program is missing", p.Name())
		}
	}
}

func TestExecProvider_AvailabilityChecksPythonImports(t *testing.T) {
	p := &execProvider{
		backendProcess: backendProcess{
			name:              "onnxruntime",
			program:           "python3",
			pythonInterpreter: "/data/pyenv/bin/python",
			imports:           []string{"onnxruntime", "PIL", "numpy"},
			lookPath: func(string) (string, error) {
				return "/usr/bin/python3", nil
			},
			checkPy: func(_ context.Context, _ string, modules []string) error {
				if !slices.Equal(modules, []string{"onnxruntime", "PIL", "numpy"}) {
					t.Fatalf("modules = %v", modules)
				}
				return errors.New("missing module")
			},
		},
	}

	a := p.Availability(context.Background())
	if a.Available {
		t.Fatalf("provider should be unavailable when imports fail: %+v", a)
	}
	if !strings.Contains(a.Detail, "imports failed") {
		t.Fatalf("detail should explain import failure: %q", a.Detail)
	}
}

func TestExecProvider_ONNXRuntimeAvailabilityReportsExecutionProviders(t *testing.T) {
	p := &execProvider{
		backendProcess: backendProcess{
			name:              "onnxruntime",
			program:           "python3",
			pythonInterpreter: "/data/pyenv/bin/python",
			imports:           []string{"onnxruntime", "PIL", "numpy"},
			lookPath: func(string) (string, error) {
				return "/usr/bin/python3", nil
			},
			checkPy: func(context.Context, string, []string) error { return nil },
			checkONNX: func(context.Context, string) ([]string, error) {
				return []string{"AzureExecutionProvider", "CPUExecutionProvider"}, nil
			},
		},
	}

	a := p.Availability(context.Background())
	if !a.Available {
		t.Fatalf("CPUExecutionProvider should make ONNX sidecar available: %+v", a)
	}
	if !strings.Contains(a.Detail, "AzureExecutionProvider,CPUExecutionProvider") {
		t.Fatalf("detail should list ONNX Runtime providers: %q", a.Detail)
	}
	if !strings.Contains(a.Detail, "CUDAExecutionProvider unavailable") {
		t.Fatalf("detail should explain CPU-only CUDA state: %q", a.Detail)
	}
}

func TestExecProvider_ONNXRuntimeAvailabilityRequiresCPUProvider(t *testing.T) {
	p := &execProvider{
		backendProcess: backendProcess{
			name:              "onnxruntime",
			program:           "python3",
			pythonInterpreter: "/data/pyenv/bin/python",
			imports:           []string{"onnxruntime", "PIL", "numpy"},
			lookPath: func(string) (string, error) {
				return "/usr/bin/python3", nil
			},
			checkPy: func(context.Context, string, []string) error { return nil },
			checkONNX: func(context.Context, string) ([]string, error) {
				return []string{"CUDAExecutionProvider"}, nil
			},
		},
	}

	a := p.Availability(context.Background())
	if a.Available {
		t.Fatalf("ONNX sidecar should be unavailable without CPUExecutionProvider: %+v", a)
	}
	if !strings.Contains(a.Detail, "CPUExecutionProvider missing") {
		t.Fatalf("detail should explain missing CPU provider: %q", a.Detail)
	}
}

func TestExecProvider_ONNXRuntimeAvailabilityReportsProviderProbeFailure(t *testing.T) {
	p := &execProvider{
		backendProcess: backendProcess{
			name:              "onnxruntime",
			program:           "python3",
			pythonInterpreter: "/data/pyenv/bin/python",
			imports:           []string{"onnxruntime", "PIL", "numpy"},
			lookPath: func(string) (string, error) {
				return "/usr/bin/python3", nil
			},
			checkPy:   func(context.Context, string, []string) error { return nil },
			checkONNX: func(context.Context, string) ([]string, error) { return nil, errors.New("probe failed") },
		},
	}

	a := p.Availability(context.Background())
	if a.Available {
		t.Fatalf("ONNX sidecar should be unavailable when provider probe fails: %+v", a)
	}
	if !strings.Contains(a.Detail, "provider probe failed") {
		t.Fatalf("detail should explain provider probe failure: %q", a.Detail)
	}
}

func TestExecProvider_ONNXRuntimeProviderDetailReportsCUDAAvailable(t *testing.T) {
	p := &execProvider{backendProcess: backendProcess{program: "python3", imports: []string{"onnxruntime", "PIL", "numpy"}}}
	detail := p.onnxRuntimeProviderDetail("/usr/bin/python3", []string{"CUDAExecutionProvider", "CPUExecutionProvider"})
	if !strings.Contains(detail, "CUDAExecutionProvider available; GPU-capable operations require explicit per-job CUDA admission") || strings.Contains(detail, "remains CPU-labeled") {
		t.Fatalf("detail should report CUDA availability: %q", detail)
	}
}

func TestDefaultCheckONNXRuntimeProviders(t *testing.T) {
	dir := t.TempDir()
	script := filepath.Join(dir, "fake-python")
	if err := os.WriteFile(script, []byte("#!/bin/sh\nprintf 'GPU discovery warning\\n' >&2\nprintf '[\"CPUExecutionProvider\"]\\n'\n"), 0o755); err != nil {
		t.Fatalf("write fake python: %v", err)
	}

	providers, err := defaultCheckONNXRuntimeProviders(context.Background(), script)
	if err != nil {
		t.Fatalf("provider probe: %v", err)
	}
	if !slices.Equal(providers, []string{"CPUExecutionProvider"}) {
		t.Fatalf("providers = %v", providers)
	}
}

func TestDefaultCheckONNXRuntimeProvidersErrors(t *testing.T) {
	dir := t.TempDir()
	badJSON := filepath.Join(dir, "bad-json")
	if err := os.WriteFile(badJSON, []byte("#!/bin/sh\nprintf 'not-json\\n'\n"), 0o755); err != nil {
		t.Fatalf("write bad-json script: %v", err)
	}
	if _, err := defaultCheckONNXRuntimeProviders(context.Background(), badJSON); err == nil || !strings.Contains(err.Error(), "decode") {
		t.Fatalf("expected decode error, got %v", err)
	}

	failing := filepath.Join(dir, "failing")
	if err := os.WriteFile(failing, []byte("#!/bin/sh\nprintf 'boom' >&2\nexit 7\n"), 0o755); err != nil {
		t.Fatalf("write failing script: %v", err)
	}
	if _, err := defaultCheckONNXRuntimeProviders(context.Background(), failing); err == nil || !strings.Contains(err.Error(), "boom") {
		t.Fatalf("expected command output in error, got %v", err)
	}
}

func TestExecProvider_UsesWarmRunnerBeforeOneShot(t *testing.T) {
	warm := &fakeWarmRunner{}
	var oneShotCalls int
	p := &execProvider{
		backendProcess: backendProcess{
			name:              "onnxruntime",
			program:           "python3",
			pythonInterpreter: "/data/pyenv/bin/python",

			warm: warm,
			run: func(context.Context, string, []string) error {
				oneShotCalls++
				return nil
			},
		}, techniques: technique.Single("depth_map", technique.OnnxSidecar),
	}
	req := backends.Request{
		Operation: "depth_map",
		Model:     models.Model{ID: "m1"},
		ModelDir:  "/models/m1",
		InputKeys: []string{"/in.png"},
		Output:    storage.OutputTarget{LocalPath: "/out.png"},
	}
	res, err := p.Execute(context.Background(), req)
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	if warm.calls != 1 || oneShotCalls != 0 {
		t.Fatalf("warm calls=%d one-shot calls=%d", warm.calls, oneShotCalls)
	}
	if res.Meta["runner"] != "warm" {
		t.Fatalf("expected warm runner metadata, got %+v", res.Meta)
	}
}

func TestExecProvider_DoesNotReplayFailedWarmInference(t *testing.T) {
	warm := &fakeWarmRunner{err: errors.New("worker exited")}
	var oneShotCalls int
	p := &execProvider{
		backendProcess: backendProcess{
			name:              "onnxruntime",
			program:           "python3",
			pythonInterpreter: "/data/pyenv/bin/python",

			warm: warm,
			run: func(context.Context, string, []string) error {
				oneShotCalls++
				return nil
			},
		}, techniques: technique.Single("depth_map", technique.OnnxSidecar),
	}
	req := backends.Request{
		Operation: "depth_map",
		Model:     models.Model{ID: "m1"},
		ModelDir:  "/models/m1",
		InputKeys: []string{"/in.png"},
		Output:    storage.OutputTarget{LocalPath: "/out.png"},
	}
	_, err := p.Execute(context.Background(), req)
	if err == nil || !strings.Contains(err.Error(), "worker exited") {
		t.Fatalf("expected original inference failure, got %v", err)
	}
	if warm.calls != 1 || oneShotCalls != 0 {
		t.Fatalf("warm calls=%d one-shot calls=%d", warm.calls, oneShotCalls)
	}
}

func TestExecProvider_ExecutionErrors(t *testing.T) {
	req := backends.Request{
		Operation: "depth_map",
		Model:     models.Model{ID: "m1"},
		InputKeys: []string{"/in.png"},
		Output:    storage.OutputTarget{LocalPath: "/out.png"},
	}
	p := &execProvider{backendProcess: backendProcess{name: "onnxruntime", program: "python3", pythonInterpreter: "/data/pyenv/bin/python"}, techniques: technique.Single("depth_map", technique.OnnxSidecar)}
	if _, err := p.Execute(context.Background(), backends.Request{Operation: "depth_map", Model: models.Model{ID: "m1"}, InputKeys: []string{"/in.png"}}); err == nil {
		t.Fatal("expected missing output path error")
	}
	p.run = func(context.Context, string, []string) error { return errors.New("boom") }
	if _, err := p.Execute(context.Background(), req); err == nil || !strings.Contains(err.Error(), "execution failed") {
		t.Fatalf("expected execution failure, got %v", err)
	}
	p.techniques = technique.Single("depth_map", func(backends.Request, string) ([]string, error) { return nil, errors.New("bad args") })
	if _, err := p.Execute(context.Background(), req); err == nil || !strings.Contains(err.Error(), "build args") {
		t.Fatalf("expected build error, got %v", err)
	}
}

func TestDefaultRunHelpers(t *testing.T) {
	if err := defaultRun(context.Background(), "sh", []string{"-c", "printf ok"}); err != nil {
		t.Fatalf("defaultRun success: %v", err)
	}
	if err := defaultRun(context.Background(), "sh", []string{"-c", "printf bad; exit 7"}); err == nil || !strings.Contains(err.Error(), "bad") {
		t.Fatalf("defaultRun should include command output on failure, got %v", err)
	}
	out, err := defaultRunOutput(context.Background(), "sh", []string{"-c", "printf caption"})
	if err != nil || string(out) != "caption" {
		t.Fatalf("defaultRunOutput = %q, %v", out, err)
	}
	if _, err := defaultRunOutput(context.Background(), "sh", []string{"-c", "printf bad; exit 8"}); err == nil || !strings.Contains(err.Error(), "bad") {
		t.Fatalf("defaultRunOutput should include command output on failure, got %v", err)
	}
}

func TestLlamaCppProvider_AvailabilityAndExecute(t *testing.T) {
	outPath := filepath.Join(t.TempDir(), "caption.json")
	provider := &llamaCppProvider{
		lookPath: func(file string) (string, error) {
			if file == "llama-mtmd-cli" {
				return "/usr/bin/llama-mtmd-cli", nil
			}
			return "", errors.New("not found")
		},
		run: func(_ context.Context, name string, args []string) ([]byte, error) {
			if name != "/usr/bin/llama-mtmd-cli" {
				t.Fatalf("program = %q", name)
			}
			for _, want := range []string{"--image", "/in.png", "--mmproj", "/models/m1/mmproj.gguf"} {
				if !slices.Contains(args, want) {
					t.Fatalf("argv %v missing %q", args, want)
				}
			}
			return []byte("a small red square\n"), nil
		},
	}
	if !provider.Available(context.Background()) {
		t.Fatalf("provider should be available when llama-mtmd-cli resolves")
	}
	if provider.GPUCapable() {
		t.Fatal("the pinned llama-cpp host-tool bundle is CPU-only and must not claim GPU capability")
	}
	req := backends.Request{
		Operation: "caption",
		Model: models.Model{
			ID: "m1",
			Source: models.Source{Assets: []models.Asset{
				{Filename: "model.gguf", Kind: models.ArtifactGGUF},
				{Filename: "mmproj.gguf", Kind: models.ArtifactGGUF},
			}},
		},
		ModelDir:  "/models/m1",
		InputKeys: []string{"/in.png"},
		Output:    storage.OutputTarget{LocalPath: outPath},
	}
	res, err := provider.Execute(context.Background(), req)
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	if res.OutputRef != outPath {
		t.Fatalf("output ref = %q", res.OutputRef)
	}
	data, err := os.ReadFile(outPath)
	if err != nil {
		t.Fatalf("read output: %v", err)
	}
	var got map[string]string
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatalf("decode output: %v", err)
	}
	if got["caption"] != "a small red square" || got["backend"] != "llama.cpp" || got["model"] != "m1" {
		t.Fatalf("bad caption payload: %+v", got)
	}
	if res.Meta["process_peak_rss_status"] != "unavailable" || !strings.Contains(res.Meta["process_peak_rss_reason"], "attributable completed-child peak RSS") {
		t.Fatalf("injected runner must state why peak RSS is unavailable: %+v", res.Meta)
	}
}

func TestLlamaCppProvider_RecordsDefaultRunnerChildPeakRSS(t *testing.T) {
	if runtime.GOOS != "linux" && runtime.GOOS != "darwin" && runtime.GOOS != "freebsd" && runtime.GOOS != "openbsd" && runtime.GOOS != "netbsd" && runtime.GOOS != "dragonfly" {
		t.Skipf("child rusage peak RSS is unsupported on %s", runtime.GOOS)
	}
	program := filepath.Join(t.TempDir(), "llama-mtmd-cli")
	if err := os.WriteFile(program, []byte("#!/bin/sh\nprintf 'a small red square\\n'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	provider := &llamaCppProvider{lookPath: func(string) (string, error) { return program, nil }}
	req := backends.Request{
		Operation: "caption",
		Model: models.Model{
			ID:     "m1",
			Source: models.Source{Assets: []models.Asset{{Filename: "model.gguf", Kind: models.ArtifactGGUF}, {Filename: "mmproj.gguf", Kind: models.ArtifactGGUF}}},
		},
		ModelDir:  "/models/m1",
		InputKeys: []string{"/in.png"},
		Output:    storage.OutputTarget{LocalPath: filepath.Join(t.TempDir(), "caption.json")},
	}
	res, err := provider.Execute(context.Background(), req)
	if err != nil {
		t.Fatalf("execute with default runner: %v", err)
	}
	if res.Meta["process_peak_rss_source"] != "child_wait4_rusage_maxrss" {
		t.Fatalf("source = %q; metadata = %+v", res.Meta["process_peak_rss_source"], res.Meta)
	}
	if bytes, err := strconv.ParseInt(res.Meta["process_peak_rss_bytes"], 10, 64); err != nil || bytes <= 0 {
		t.Fatalf("peak RSS bytes = %q, err=%v; metadata = %+v", res.Meta["process_peak_rss_bytes"], err, res.Meta)
	}
}

func TestLlamaCppProvider_AvailabilityMissingBinary(t *testing.T) {
	provider := &llamaCppProvider{lookPath: func(string) (string, error) { return "", errors.New("not found") }}
	a := provider.Availability(context.Background())
	if a.Available {
		t.Fatalf("provider should be unavailable when llama.cpp binaries are absent")
	}
	if !strings.Contains(a.Detail, "llama-mtmd-cli/llama-cli") || !strings.Contains(a.Provision, "vrooli host install llama-cpp") {
		t.Fatalf("availability should include binary and derived host-tool remediation: %+v", a)
	}
}

func TestLlamaCppProvider_FallsBackToLlamaCli(t *testing.T) {
	provider := &llamaCppProvider{lookPath: func(file string) (string, error) {
		if file == "llama-cli" {
			return "/usr/bin/llama-cli", nil
		}
		return "", errors.New("not found")
	}}
	a := provider.Availability(context.Background())
	if !a.Available || !strings.Contains(a.Detail, "/usr/bin/llama-cli") {
		t.Fatalf("expected llama-cli fallback availability, got %+v", a)
	}
}

func TestLlamaCppProvider_ExecuteErrors(t *testing.T) {
	baseReq := backends.Request{
		Operation: "caption",
		Model: models.Model{
			ID: "m1",
			Source: models.Source{Assets: []models.Asset{
				{Filename: "model.gguf", Kind: models.ArtifactGGUF},
				{Filename: "mmproj.gguf", Kind: models.ArtifactGGUF},
			}},
		},
		ModelDir:  "/models/m1",
		InputKeys: []string{"/in.png"},
		Output:    storage.OutputTarget{LocalPath: filepath.Join(t.TempDir(), "caption.json")},
	}
	provider := &llamaCppProvider{
		lookPath: func(string) (string, error) { return "/usr/bin/llama-mtmd-cli", nil },
		run:      func(context.Context, string, []string) ([]byte, error) { return nil, errors.New("run failed") },
	}
	if _, err := provider.Execute(context.Background(), baseReq); err == nil || !strings.Contains(err.Error(), "execution failed") {
		t.Fatalf("expected run failure, got %v", err)
	}
	provider.run = func(context.Context, string, []string) ([]byte, error) { return []byte(" \n\t"), nil }
	if _, err := provider.Execute(context.Background(), baseReq); err == nil || !strings.Contains(err.Error(), "empty caption") {
		t.Fatalf("expected empty caption error, got %v", err)
	}
	if _, err := provider.Execute(context.Background(), backends.Request{Operation: "caption"}); err == nil || !strings.Contains(err.Error(), "requires a local output path") {
		t.Fatalf("expected missing output error, got %v", err)
	}
	badReq := baseReq
	badReq.Model.Source.Assets = nil
	if _, err := provider.Execute(context.Background(), badReq); err == nil || !strings.Contains(err.Error(), "build args") {
		t.Fatalf("expected build args error, got %v", err)
	}
	missing := &llamaCppProvider{lookPath: func(string) (string, error) { return "", errors.New("not found") }}
	if _, err := missing.Execute(context.Background(), baseReq); err == nil || !strings.Contains(err.Error(), "unavailable") {
		t.Fatalf("expected unavailable error, got %v", err)
	}
}

// TestExecProvider_PrefersGPUAlias verifies the stable-diffusion.cpp provider
// resolves its GPU-build alias ("sd-gpu") ahead of the base "sd" command when
// the alias is on PATH, and falls back to "sd" otherwise. This is what lets
// `vrooli host install sd-gpu` flip the backend to the GPU build (and the tier
// to local-gpu) without a restart or a launcher collision.
func TestExecProvider_PrefersGPUAlias(t *testing.T) {
	tests := []struct {
		name    string
		present map[string]bool
		want    string
	}{
		{name: "alias present wins", present: map[string]bool{"sd-gpu": true, "sd": true}, want: "sd-gpu"},
		{name: "only base present", present: map[string]bool{"sd": true}, want: "sd"},
		{name: "alias only", present: map[string]bool{"sd-gpu": true}, want: "sd-gpu"},
		{name: "neither present falls back to base", present: map[string]bool{}, want: "sd"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			p := &execProvider{
				backendProcess: backendProcess{
					program:        "sd",
					programAliases: []string{"sd-gpu"},
					lookPath: func(name string) (string, error) {
						if tc.present[name] {
							return "/fake/bin/" + name, nil
						}
						return "", errors.New("not found")
					},
				},
			}
			if got := p.programName(); got != tc.want {
				t.Errorf("programName() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestTorchCUDAProbeRejectsCPUOnlyAndBrokenRuntimes(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		want       gpuResult
	}{
		{"cuda", "#!/bin/sh\nprintf 'cuda-ready\\n'\n", gpuReady},
		{"cpu", "#!/bin/sh\nprintf 'cpu-only\\n'\n", gpuCPUOnly},
		{"failed", "#!/bin/sh\nprintf 'cuda-ready\\n'\nexit 1\n", gpuUnknown},
		{"unrecognized", "#!/bin/sh\nprintf 'unexpected\\n'\n", gpuUnknown},
	} {
		t.Run(tc.name, func(t *testing.T) {
			python := filepath.Join(t.TempDir(), "python")
			if err := os.WriteFile(python, []byte(tc.body), 0o700); err != nil {
				t.Fatal(err)
			}
			if got := probeTorchCUDA(context.Background(), python); got != tc.want {
				t.Fatalf("GPU capability=%v want %v", got, tc.want)
			}
		})
	}
	if probeTorchCUDA(context.Background(), "") != gpuUnknown {
		t.Fatal("missing runtime advertised CUDA")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if probeTorchCUDA(ctx, "/bin/sh") != gpuUnknown {
		t.Fatal("cancelled probe advertised CUDA")
	}
}

func TestPythonGPUCapabilityRecoversAfterEnvironmentConverges(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		probes := 0
		status := gpuUnknown
		probe := cachedGPUProbe(func(ctx context.Context, path string) gpuResult {
			probes++
			return status
		})
		provider := func() *backendProcess {
			return &backendProcess{program: pythonProgram, pythonInterpreter: "/private/pyenv/bin/python", gpuCapable: true, gpuProbe: probe}
		}
		first, second := provider(), provider()
		if first.GPUCapable() || second.GPUCapable() || probes != 1 {
			t.Fatal("unverified CUDA or repeated imports during setup")
		}
		status = gpuReady
		time.Sleep(time.Second)
		if !first.GPUCapable() || !second.GPUCapable() || probes != 2 {
			t.Fatalf("failed probe did not recover once across both providers: %d", probes)
		}
		status = gpuCPUOnly
		time.Sleep(30 * time.Second)
		if second.GPUCapable() || first.GPUCapable() || probes != 3 {
			t.Fatal("one provider retained stale GPU support")
		}
	})
}

// A GPU run that dies because another service took the GPU memory the lease
// promised repeats once on the CPU in the same job, and says so. Anything else
// that fails, a caller's explicit require_gpu, and a backend whose CPU path is not
// a sane substitute are left to fail.
func TestExecProviderRepeatsAGPUOutOfMemoryRunOnTheCPU(t *testing.T) {
	oom := errors.New("onnxruntime: Failed to allocate memory for requested buffer of size 1811939328")
	cases := []struct {
		name       string
		backend    string
		retry      bool
		req        backends.Request
		firstErr   error
		wantErr    bool
		wantDevice []string
		wantMeta   string
	}{
		{"out of memory on a qualified backend", "onnxruntime", true, backends.Request{GPU: true, Model: models.Model{Hardware: models.Hardware{CPUCapable: true}}}, oom, false, []string{"cuda", "cpu"}, "cpu_after_oom"},
		{"another failure is not retried", "onnxruntime", true, backends.Request{GPU: true, Model: models.Model{Hardware: models.Hardware{CPUCapable: true}}}, errors.New("image is not decodable"), true, []string{"cuda"}, ""},
		{"require_gpu is never moved", "onnxruntime", true, backends.Request{GPU: true, GPURequired: true, Model: models.Model{Hardware: models.Hardware{CPUCapable: true}}}, oom, true, []string{"cuda"}, ""},
		{"a model with no CPU path is not retried", "onnxruntime", true, backends.Request{GPU: true}, oom, true, []string{"cuda"}, ""},
		{"a backend that did not opt in is not retried", "diffusers", false, backends.Request{GPU: true, Model: models.Model{Hardware: models.Hardware{CPUCapable: true}}}, oom, true, []string{"cuda"}, ""},
		{"a CPU run is never retried", "onnxruntime", true, backends.Request{GPU: false, Model: models.Model{Hardware: models.Hardware{CPUCapable: true}}}, oom, true, []string{"cpu"}, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var devices []string
			p := &execProvider{
				backendProcess: backendProcess{
					name: tc.backend, program: "python3", pythonInterpreter: "/private/python",
					run: func(_ context.Context, _ string, args []string) error {
						devices = append(devices, args[len(args)-1])
						if len(devices) == 1 {
							return tc.firstErr
						}
						return nil
					},
				},
				cpuRetry: tc.retry,
				techniques: technique.Single("colorize", func(backends.Request, string) ([]string, error) {
					return []string{"-m", "image_tools_sidecar.colorize"}, nil
				}),
			}
			tc.req.Operation = "colorize"
			tc.req.Output = storage.OutputTarget{LocalPath: "/out.png"}
			res, err := p.Execute(context.Background(), tc.req)
			if (err != nil) != tc.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, tc.wantErr)
			}
			if strings.Join(devices, ",") != strings.Join(tc.wantDevice, ",") {
				t.Fatalf("devices tried = %v, want %v", devices, tc.wantDevice)
			}
			if got := res.Meta["capacity_fallback"]; got != tc.wantMeta {
				t.Errorf("capacity_fallback = %q, want %q", got, tc.wantMeta)
			}
			if tc.wantMeta != "" && (res.Meta[MetaExecutionDevice] != "cpu" || res.Meta[MetaExecutionTier] != "local-cpu") {
				t.Errorf("a retried job must report the CPU it ran on: %v", res.Meta)
			}
		})
	}
}

// The planned tier never overwrites where a provider says the job ran.
func TestExecutionDeviceMetaKeepsWhatTheProviderReported(t *testing.T) {
	meta := withExecutionDevice(map[string]string{MetaExecutionDevice: "cpu", MetaExecutionTier: "local-cpu"}, backends.TierLocalGPU)
	if meta[MetaExecutionDevice] != "cpu" || meta[MetaExecutionTier] != "local-cpu" {
		t.Fatalf("meta = %v", meta)
	}
}

// A GPU out-of-memory that no fallback recovered is the host failing to deliver
// what the lease promised: it must not lower the model's record, while any other
// failure of the same run stays a fault.
func TestExecProvider_UnrecoveredGPUOutOfMemoryIsACapacityFailureNotAModelFault(t *testing.T) {
	for name, tc := range map[string]struct {
		failure string
		want    internaljobs.FailureKind
	}{
		"out of memory": {"CUDA out of memory. Tried to allocate 3.1 GiB", internaljobs.FailureCapacity},
		"a crash":       {"illegal memory access", internaljobs.FailureFault},
	} {
		t.Run(name, func(t *testing.T) {
			warm := &fakeWarmRunner{err: errors.New(tc.failure)}
			p := &execProvider{
				backendProcess: backendProcess{name: "diffusers", program: "python3", pythonInterpreter: "/data/pyenv/bin/python", warm: warm},
				techniques:     technique.Single("depth_map", technique.OnnxSidecar),
				gpuHolders: func(context.Context) []gpuHolder {
					return []gpuHolder{{PID: 2874707, MiB: 6800, Detail: "python -m other_service"}}
				},
			}
			req := backends.Request{
				Operation: "depth_map", GPU: true, GPURequired: true,
				Model:     models.Model{ID: "flux-2-klein-4b"},
				ModelDir:  "/models/klein",
				InputKeys: []string{"/in.png"},
				Output:    storage.OutputTarget{LocalPath: "/out.png"},
			}
			_, err := p.Execute(context.Background(), req)
			if err == nil || !strings.Contains(err.Error(), tc.failure) || internaljobs.KindOf(err) != tc.want {
				t.Fatalf("err=%v kind=%q, want kind %q", err, internaljobs.KindOf(err), tc.want)
			}
			// Only a memory failure names who held the GPU: a crash is not about the neighbours.
			if named := strings.Contains(err.Error(), "pid 2874707 6800 MiB (python -m other_service)"); named != (tc.want == internaljobs.FailureCapacity) {
				t.Fatalf("holders named=%v for %q: %v", named, name, err)
			}
		})
	}
}

func TestReservedWarmGPUFailureWaitsForReadmissionInsteadOfUnleasedCPURetry(t *testing.T) {
	warm := &fakeWarmRunner{err: errors.New("CUDA out of memory")}
	p := &execProvider{backendProcess: backendProcess{name: "onnxruntime", program: "python3", pythonInterpreter: "/private/python", warm: warm}, cpuRetry: true,
		gpuHolders: func(context.Context) []gpuHolder { return nil },
		techniques: technique.Single("colorize", func(backends.Request, string) ([]string, error) {
			return []string{"-m", "image_tools_sidecar.colorize"}, nil
		}),
	}
	req := backends.Request{Operation: "colorize", GPU: true, Model: models.Model{Hardware: models.Hardware{CPUCapable: true}}, Output: storage.OutputTarget{LocalPath: "/out.png"}}
	ctx := context.WithValue(context.Background(), warmReservationKey{}, &warmSidecarRunner{})
	_, err := p.Execute(ctx, req)
	if err == nil || internaljobs.KindOf(err) != internaljobs.FailureCapacity || !errors.Is(err, internaljobs.ErrRetryOnCPU) || warm.calls != 1 {
		t.Fatalf("err=%v kind=%s calls=%d", err, internaljobs.KindOf(err), warm.calls)
	}
}

func TestWarmGPUOOMDoesNotRequestCPUWhenIneligible(t *testing.T) {
	for _, tc := range []struct {
		name               string
		reqGPU, cpuCapable bool
		failure            error
	}{
		{"GPU required", true, true, errors.New("CUDA out of memory")},
		{"no CPU support", false, false, errors.New("CUDA out of memory")},
		{"unattributed memory", false, true, errors.New("out of memory")},
		{"unattributed ONNX arena limit", false, true, errors.New("BFCArena::AllocateRawInternal Available memory of 1048576 is smaller than requested bytes of 16777216")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			warm := &fakeWarmRunner{err: tc.failure}
			p := &execProvider{backendProcess: backendProcess{name: "onnxruntime", program: "python3", pythonInterpreter: "/private/python", warm: warm}, cpuRetry: true, gpuHolders: func(context.Context) []gpuHolder { return nil }, techniques: technique.Single("colorize", func(backends.Request, string) ([]string, error) {
				return []string{"-m", "image_tools_sidecar.colorize"}, nil
			})}
			req := backends.Request{Operation: "colorize", GPU: true, GPURequired: tc.reqGPU, Model: models.Model{Hardware: models.Hardware{CPUCapable: tc.cpuCapable}}, Output: storage.OutputTarget{LocalPath: "/out.png"}}
			ctx := context.WithValue(context.Background(), warmReservationKey{}, &warmSidecarRunner{})
			_, err := p.Execute(ctx, req)
			if err == nil || errors.Is(err, internaljobs.ErrRetryOnCPU) || warm.calls != 1 {
				t.Fatalf("err=%v calls=%d", err, warm.calls)
			}
		})
	}
}

// Every generated technique needs a host provider. In the other direction,
// listing an executable without a technique makes it impossible to use.
func TestDeclaredProviderBindings(t *testing.T) {
	pending := declaredTechniques()
	for _, p := range providerSpecs() {
		if len(p.techniques) == 0 {
			t.Errorf("%s has no runner", p.name)
		}
		delete(pending, p.name)
	}
	for name := range pending {
		t.Errorf("undeclared local provider %q", name)
	}
}

func TestCanceledProbeWaiterReturnsWhileAnotherImportRuns(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		release := make(chan struct{})
		probe := cachedGPUProbe(func(context.Context, string) gpuResult { <-release; return gpuReady })
		first := make(chan bool, 1)
		go func() { first <- probe(t.Context(), "python") }()
		synctest.Wait()
		ctx, cancel := context.WithCancel(t.Context())
		second := make(chan bool, 1)
		go func() { second <- probe(ctx, "python") }()
		synctest.Wait()
		cancel()
		synctest.Wait()
		select {
		case result := <-second:
			if result {
				t.Error("canceled waiter advertised a GPU")
			}
		default:
			t.Error("canceled check blocked on the cold import")
		}
		close(release)
		if !<-first {
			t.Error("losing a waiter interrupted the import")
		}
	})
}

func TestProbeAndInferenceBoundNativePools(t *testing.T) {
	t.Setenv("RAYON_NUM_THREADS", "64")
	t.Setenv("OPENBLAS_NUM_THREADS", "64")
	ctx := context.WithValue(t.Context(), cpuThreadsContextKey{}, 3)
	for limit, cmd := range map[string]*exec.Cmd{"1": pythonProbeCommand(ctx, "python"), "3": inferenceCommand(ctx, "python")} {
		for _, key := range []string{"OPENBLAS_NUM_THREADS", "RAYON_NUM_THREADS", "NUMEXPR_NUM_THREADS"} {
			if !slices.Contains(cmd.Env, key+"="+limit) {
				t.Errorf("%s did not follow %s-thread budget", key, limit)
			}
		}
	}
}
