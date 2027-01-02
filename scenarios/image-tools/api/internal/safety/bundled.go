package safety

import (
	"context"
	"fmt"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// BundledReviewerConfig locates everything the bundled reviewer runs from.
type BundledReviewerConfig struct {
	// Python is the scenario's private venv interpreter. The reviewer never falls
	// back to a host Python: its weights and wheels are governed inputs.
	Python string
	// SidecarPath is the directory holding the materialized image_tools_sidecar package.
	SidecarPath string
	// ModelsRoot is the data root that holds models/<id>/.
	ModelsRoot string
	// Libraries are the venv's NVIDIA runtime directories; onnxruntime-gpu and torch
	// load them at import time even though the reviewer only computes on the CPU.
	Libraries []string
}

// reviewerExitMissingWeights is minor_review.EXIT_MISSING_WEIGHTS.
const reviewerExitMissingWeights = 4

// MissingWeightsError means the reviewer needs model weights that are not installed.
// It is not a verdict: the caller acquires IDs through managed acquisition and
// retries, and fails closed if that cannot be done.
type MissingWeightsError struct{ IDs []string }

func (e *MissingWeightsError) Error() string {
	return "minor-safety reviewer needs model weights that are not installed: " + strings.Join(e.IDs, ", ")
}

var missingWeightsPattern = regexp.MustCompile(`missing-weights=([A-Za-z0-9._,-]+)`)

// missingWeights reads the model ids the reviewer named on stderr, if any.
func missingWeights(stderr string) []string {
	m := missingWeightsPattern.FindStringSubmatch(stderr)
	if m == nil {
		return nil
	}
	return strings.Split(m[1], ",")
}

const bundledReviewerTimeout = 90 * time.Second

// The bundled reviewer receives the deployment's validated profile on every request.
func NewBundledReviewerWithProfile(cfg BundledReviewerConfig, profile ReviewProfile) (*CommandReviewer, error) {
	if err := profile.Validate(); err != nil {
		return nil, fmt.Errorf("bundled reviewer: %w", err)
	}
	profile = profile.Clone()
	env, err := bundledSidecarEnv("bundled minor-safety reviewer", cfg)
	if err != nil {
		return nil, err
	}
	r := &CommandReviewer{
		program:    cfg.Python,
		args:       []string{"-m", "image_tools_sidecar.minor_review", "--models-root", cfg.ModelsRoot},
		env:        env,
		timeout:    bundledReviewerTimeout,
		maxBytes:   minorReviewMaxBytes,
		profile:    profile,
		clipStream: true,
	}
	r.health.setConfigured("bundled reviewer")
	return r, nil
}

const reviewThreads = 4

// bundledSidecarEnv validates the sidecar locations and builds the CPU-only
// environment every bundled safety program (the reviewer, the face counter) runs
// in, so neither can take VRAM from a generation.
func bundledSidecarEnv(who string, cfg BundledReviewerConfig) ([]string, error) {
	for name, value := range map[string]string{"python": cfg.Python, "sidecar path": cfg.SidecarPath, "models root": cfg.ModelsRoot} {
		if strings.TrimSpace(value) == "" {
			return nil, fmt.Errorf("%s: %s is required", who, name)
		}
	}
	env := []string{
		"PYTHONPATH=" + cfg.SidecarPath,
		"CUDA_VISIBLE_DEVICES=",
		"IMAGE_TOOLS_DEVICE=cpu",
		"IMAGE_TOOLS_CPU_THREADS=" + strconv.Itoa(reviewThreads),
		"OMP_NUM_THREADS=" + strconv.Itoa(reviewThreads),
		"MKL_NUM_THREADS=" + strconv.Itoa(reviewThreads),
	}
	if len(cfg.Libraries) > 0 {
		libs := strings.Join(cfg.Libraries, string(os.PathListSeparator))
		if current := os.Getenv("LD_LIBRARY_PATH"); current != "" {
			libs += string(os.PathListSeparator) + current
		}
		env = append(env, "LD_LIBRARY_PATH="+libs)
	}
	return env, nil
}

// UnavailableReviewer is the reviewer used when the configured one cannot even be
// constructed. It fails every review with the cause, so the boundary stays closed
// instead of silently turning off.
func UnavailableReviewer(cause error) MinorReviewer { return unavailableReviewer{cause: cause} }

type unavailableReviewer struct{ cause error }

func (r unavailableReviewer) Review(context.Context, [][]byte) (MinorVerdict, error) {
	return MinorVerdict{}, &ReviewError{Kind: ReasonReviewerUnavailable, Cause: fmt.Errorf("minor-safety reviewer unavailable: %w", r.cause)}
}

// Available reports that this reviewer cannot run; discovery must not claim it.
func (r unavailableReviewer) Available() bool { return false }

// Health reports the construction failure.
func (r unavailableReviewer) Health() ReviewHealth {
	return ReviewHealth{Configured: true, Available: false, Detail: firstLine(r.cause.Error())}
}
