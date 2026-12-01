package ai

import (
	"context"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"image-tools/internal/modelenv"
	"image-tools/internal/models"
	"image-tools/internal/sidecar"
	"image-tools/internal/technique"
)

type (
	gpuDeviceContextKey  struct{}
	gpuBudgetContextKey  struct{}
	cpuThreadsContextKey struct{}
	pythonRuntimeEnvKey  struct{}
	headlessVulkanKey    struct{}
)

// pythonRuntimeEnv binds probes and workers to the same managed environment.
func pythonRuntimeEnv(python string) map[string]string {
	overrides := make(map[string]string)
	if path := sidecar.RuntimePythonPath(python, os.Getenv("PYTHONPATH")); path != "" {
		overrides["PYTHONPATH"] = path
	}
	if libraries := sidecar.RuntimeLibraries(python); len(libraries) > 0 {
		if current := strings.TrimSpace(os.Getenv("LD_LIBRARY_PATH")); current != "" {
			libraries = append(libraries, current)
		}
		overrides["LD_LIBRARY_PATH"] = strings.Join(libraries, string(os.PathListSeparator))
	}
	return overrides
}

func withPythonRuntime(ctx context.Context, python string) context.Context {
	return context.WithValue(ctx, pythonRuntimeEnvKey{}, pythonRuntimeEnv(python))
}

func pythonProbeCommand(ctx context.Context, python string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, python, args...)
	cmd.Env = inferenceEnvironment(pythonRuntimeEnv(python))
	return cmd
}

func probeTorchCUDA(ctx context.Context, python string) bool {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if python == "" {
		return false
	}
	cmd := pythonProbeCommand(ctx, python, "-c", "import torch; print('cuda-ready' if torch.cuda.is_available() else 'cpu-only')")
	out, err := cmd.Output()
	return err == nil && strings.TrimSpace(string(out)) == "cuda-ready"
}

func probeONNXCUDA(ctx context.Context, python string) bool {
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	if python == "" {
		return false
	}
	code := "import torch, onnxruntime as ort; print('cuda-ready' if torch.cuda.is_available() and 'CUDAExecutionProvider' in ort.get_available_providers() else 'cpu-only')"
	out, err := pythonProbeCommand(ctx, python, "-c", code).Output()
	return err == nil && strings.TrimSpace(string(out)) == "cuda-ready"
}

// SupportsGPUUUID names backends that can bind execution to the exact physical
// device the capacity ledger leased. CUDA backends honor per-process visible
// devices. The ncnn-vulkan backend does not read CUDA variables; it is qualified
// separately because technique.NcnnDeviceArgs maps the leased UUID to the
// Vulkan device index and passes it as `-g`.
func (p *execProvider) SupportsGPUUUID() bool {
	if models.IsTransformersBackend(p.name) {
		return true
	}
	switch p.name {
	case "diffusers", "iopaint", "onnxruntime", "triposr", "realesrgan-ncnn-vulkan":
		return true
	default:
		return false
	}
}

// admittedCPUThreads returns the whole-thread CPU budget Admit reserved for the
// current job, or zero when the context carries no CPU admission.
func admittedCPUThreads(ctx context.Context) int {
	threads, _ := ctx.Value(cpuThreadsContextKey{}).(int)
	return max(threads, 0)
}

// inferenceCommand builds every job-time process: CUDA/CPU admission bindings
// plus the model containment environment (cache variables pinned under the
// managed root, hubs offline, non-loopback network refused). No inference
// process is ever started without the containment overlay.
func inferenceCommand(ctx context.Context, name string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, name, args...)
	uuid, _ := ctx.Value(gpuDeviceContextKey{}).(string)
	threads := admittedCPUThreads(ctx)
	pythonEnv, _ := ctx.Value(pythonRuntimeEnvKey{}).(map[string]string)
	// Never mutate the serving process environment: concurrent jobs and probes
	// must keep their own bindings. CUDA enumerates this one UUID as logical 0.
	overrides := make(map[string]string, len(pythonEnv)+7)
	// Never inherit an unrelated process's budget. Only a live admission may
	// tell a child how much GPU memory its placement is allowed to plan for.
	overrides["IMAGE_TOOLS_GPU_BUDGET_BYTES"] = ""
	if budget, ok := ctx.Value(gpuBudgetContextKey{}).(int64); ok && budget > 0 {
		overrides["IMAGE_TOOLS_GPU_BUDGET_BYTES"] = strconv.FormatInt(budget, 10)
	}
	for key, value := range pythonEnv {
		overrides[key] = value
	}
	if uuid != "" || threads > 0 || pythonEnv["LD_LIBRARY_PATH"] != "" {
		overrides["CUDA_VISIBLE_DEVICES"] = uuid
	}
	if uuid != "" {
		overrides["CUDA_DEVICE_ORDER"] = "PCI_BUS_ID"
	}
	if threads > 0 {
		for _, key := range []string{"OMP_NUM_THREADS", "MKL_NUM_THREADS", "OPENBLAS_NUM_THREADS", "IMAGE_TOOLS_CPU_THREADS"} {
			overrides[key] = strconv.Itoa(threads)
		}
		// Software Vulkan (llvmpipe) sizes its own pool from this variable; a CPU
		// job must stay inside the threads admission reserved.
		overrides["LP_NUM_THREADS"] = strconv.Itoa(threads)
	}
	cmd.Env = inferenceEnvironment(overrides)
	if headless, _ := ctx.Value(headlessVulkanKey{}).(bool); headless {
		cmd.Env = technique.HeadlessVulkanEnv(cmd.Env)
	}
	return cmd
}

func inferenceEnvironment(overrides map[string]string) []string {
	if len(overrides) == 0 {
		return modelenv.Apply(nil, modelenv.ModeInference)
	}
	var env []string
	for _, value := range os.Environ() {
		key, _, _ := strings.Cut(value, "=")
		if _, overridden := overrides[key]; !overridden {
			env = append(env, value)
		}
	}
	for key, value := range overrides {
		env = append(env, key+"="+value)
	}
	return modelenv.Apply(env, modelenv.ModeInference)
}
