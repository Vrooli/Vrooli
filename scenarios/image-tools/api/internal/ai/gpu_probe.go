package ai

import (
	"context"
	"strings"
	"time"
)

type gpuResult uint8

const (
	gpuUnknown gpuResult = iota
	gpuCPUOnly
	gpuReady
)

// One probe per runtime, shared across providers and operations. A cold import
// or broken environment is inconclusive. Coalesce retries during provisioning
// without treating a timeout as a verified CPU-only installation.
func cachedGPUProbe(probe func(context.Context, string) gpuResult) func(context.Context, string) bool {
	// A cold import holds the slot for up to 30 seconds. A closed tab
	// can abandon the wait without canceling a different caller's import.
	slot := make(chan struct{}, 1)
	var path string
	var result gpuResult
	var until time.Time
	return func(ctx context.Context, program string) bool {
		select {
		case <-ctx.Done():
			return false
		case slot <- struct{}{}:
			defer func() { <-slot }()
		}
		if ctx.Err() != nil || program == "" {
			return false
		}
		if program != path || !time.Now().Before(until) {
			got := probe(ctx, program)
			if ctx.Err() != nil {
				return false
			}
			ttl := 30 * time.Second
			if got == gpuUnknown {
				ttl = time.Second
			}
			path, result, until = program, got, time.Now().Add(ttl)
		}
		return result == gpuReady
	}
}

func probeTorchCUDA(ctx context.Context, python string) gpuResult {
	return pythonCUDA(ctx, python, "import torch; print('cuda-ready' if torch.cuda.is_available() else 'cpu-only')")
}

func probeONNXCUDA(ctx context.Context, python string) gpuResult {
	return pythonCUDA(ctx, python, "import onnxruntime as ort; print('cuda-ready' if 'CUDAExecutionProvider' in ort.get_available_providers() else 'cpu-only')")
}

func pythonCUDA(ctx context.Context, python, code string) gpuResult {
	if python == "" {
		return gpuUnknown
	}
	// Cold Torch imports can exceed ten seconds during model setup.
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	out, err := pythonProbeCommand(ctx, python, "-c", code).Output()
	if err != nil {
		return gpuUnknown
	}
	switch strings.TrimSpace(string(out)) {
	case "cuda-ready":
		return gpuReady
	case "cpu-only":
		return gpuCPUOnly
	default:
		return gpuUnknown
	}
}
