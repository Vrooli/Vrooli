package voiceclone

import (
	"audio-tools/internal/routejobs"
	"audio-tools/internal/routes"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	. "github.com/vrooli/api-core/voicepcm"
	"github.com/vrooli/vrooli/packages/capacity"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
)

var ErrExtractorBusy = errors.New("extraction queue is full")

// ExtractionStats is the bounded signal-processing telemetry returned by the
// enhancer. It is descriptive evidence, not a ranking score.
type ExtractionStats struct {
	SNREstDB           float64 `json:"snr_est_db"`
	HFRatio            float64 `json:"hf_ratio"`
	LowRatio           float64 `json:"low_ratio"`
	HFFlatness         float64 `json:"hf_flatness"`
	DenoiseApplied     bool    `json:"denoise_applied"`
	MaxEQDB            float64 `json:"max_eq_db"`
	Method             string  `json:"method"`
	Backend            string  `json:"backend"`
	NeuralAvailable    bool    `json:"neural_available"`
	NeuralNote         string  `json:"neural_note,omitempty"`
	AttenuationLimitDB float64 `json:"attenuation_limit_db,omitempty"`
	InputDurationMs    float64 `json:"input_duration_ms"`
	OutputDurationMs   float64 `json:"output_duration_ms"`
	SampleRate         int     `json:"sample_rate"`
	LatencyMs          float64 `json:"latency_ms"`
}

// ExtractRequest is one audio extraction/enhancement request.
type ExtractRequest struct {
	AudioWAV []byte
}

// ExtractResult is the enhanced audio and its statistics.
type ExtractResult struct {
	WAV        []byte
	Stats      ExtractionStats
	SampleRate int
	DurationMs float64
}

// Extractor is the audio-domain extraction/enhancement engine.
type Extractor interface {
	Extract(ctx context.Context, req ExtractRequest) (ExtractResult, error)
	Status() ExtractorStatus
	Close() error
}

// ExtractorStatus reports local readiness for extraction.
type ExtractorStatus struct {
	RouteID            string `json:"route_id"`
	PythonPath         string `json:"python_path"`
	PythonPresent      bool   `json:"python_present"`
	NeuralModel        string `json:"neural_model"`
	NeuralModelPresent bool   `json:"neural_model_present"`
	NeuralSitePresent  bool   `json:"neural_site_present"`
	NeuralAvailable    bool   `json:"neural_available"`
	Available          bool   `json:"available"`
}

// LocalExtractor invokes the embedded numpy/scipy enhancer in a bounded
// one-shot CPU subprocess. Low-SNR clips may also use the local neural model.
type LocalExtractor struct {
	cfg   Config
	slots chan struct{}

	mu         sync.Mutex
	runtimeDir string
	closed     bool
}

func NewLocalExtractor(cfg Config) *LocalExtractor {
	cfg = cfg.withDefaults()
	return &LocalExtractor{cfg: cfg, slots: make(chan struct{}, cfg.MaxExtractTasks)}
}

func (e *LocalExtractor) Status() ExtractorStatus {
	present := execPresent(e.cfg.ExtractPython)
	modelPresent := fileExists(e.cfg.ExtractNeuralModel)
	sitePresent := dirExists(filepath.Join(e.cfg.ExtractNeuralSite, "sherpa_onnx"))
	return ExtractorStatus{
		RouteID: ExtractionRoute, PythonPath: e.cfg.ExtractPython,
		PythonPresent: present, NeuralModel: e.cfg.ExtractNeuralModel,
		NeuralModelPresent: modelPresent, NeuralSitePresent: sitePresent,
		NeuralAvailable: modelPresent && sitePresent,
		Available:       present,
	}
}

func fileExists(path string) bool {
	if path == "" {
		return false
	}
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

func dirExists(path string) bool {
	if path == "" {
		return false
	}
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

func (e *LocalExtractor) scriptPathLocked() (string, error) {
	if e.closed {
		return "", ErrEngineUnavailable
	}
	if e.runtimeDir == "" {
		dir, err := os.MkdirTemp("", "audio-tools-extract-runtime-*")
		if err != nil {
			return "", err
		}
		if err := os.Chmod(dir, 0o700); err != nil {
			_ = os.RemoveAll(dir)
			return "", err
		}
		if err := os.WriteFile(filepath.Join(dir, "enhance_worker.py"), enhanceWorkerScript, 0o600); err != nil {
			_ = os.RemoveAll(dir)
			return "", err
		}
		e.runtimeDir = dir
	}
	return filepath.Join(e.runtimeDir, "enhance_worker.py"), nil
}

func (e *LocalExtractor) Close() error {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.closed = true
	if e.runtimeDir != "" {
		_ = os.RemoveAll(e.runtimeDir)
		e.runtimeDir = ""
	}
	return nil
}

// extractionDemand covers the one-shot interpreter, optional DPDFNet8 and
// whole-clip spectral buffers. Reserve 384 MiB plus 128 bytes per PCM byte
// through the validation limit of 120 s at 48 kHz mono PCM16. Extra WAV
// metadata cannot increase the number of frames beyond that limit.
func extractionDemand(wavBytes int) capacity.Demand {
	const maxPCM = int64(MaxExtractDurationMs) * 48 * 2
	return capacity.Demand{CPUMilli: 2000, RAMBytes: 384*routes.MiB + 128*min(int64(wavBytes), maxPCM)}
}

// Extract enhances one clip. Work is bounded by a concurrency semaphore and
// the configured timeout; every temporary file lives in a 0700 directory that
// is removed before returning.
func (e *LocalExtractor) Extract(ctx context.Context, req ExtractRequest) (ExtractResult, error) {
	if !e.Status().Available {
		return ExtractResult{}, fmt.Errorf("%w: extraction runtime missing", ErrEngineUnavailable)
	}
	select {
	case e.slots <- struct{}{}:
		defer func() { <-e.slots }()
	case <-ctx.Done():
		return ExtractResult{}, ctx.Err()
	default:
		return ExtractResult{}, ErrExtractorBusy
	}
	e.mu.Lock()
	script, err := e.scriptPathLocked()
	e.mu.Unlock()
	if err != nil {
		return ExtractResult{}, fmt.Errorf("%w: %v", ErrEngineUnavailable, err)
	}
	dir, err := os.MkdirTemp("", "audio-tools-extract-*")
	if err != nil {
		return ExtractResult{}, err
	}
	defer os.RemoveAll(dir)
	if err := os.Chmod(dir, 0o700); err != nil {
		return ExtractResult{}, err
	}
	inPath := filepath.Join(dir, "input.wav")
	outPath := filepath.Join(dir, "output.wav")
	reqPath := filepath.Join(dir, "request.json")
	if err := os.WriteFile(inPath, req.AudioWAV, 0o600); err != nil {
		return ExtractResult{}, err
	}
	body, err := json.Marshal(map[string]any{
		"input_path": inPath, "output_path": outPath,
		"neural_model": e.cfg.ExtractNeuralModel, "neural_site": e.cfg.ExtractNeuralSite,
		"attenuation_limit_db": 12.0,
	})
	if err != nil {
		return ExtractResult{}, err
	}
	if err := os.WriteFile(reqPath, body, 0o600); err != nil {
		return ExtractResult{}, err
	}
	runCtx, cancel := context.WithTimeout(ctx, e.cfg.ExtractTimeout)
	defer cancel()
	var stdout, stderr bytes.Buffer
	err = routejobs.RunOnce(runCtx, ExtractionRoute, extractionDemand(len(req.AudioWAV)), func(work context.Context) error {
		cmd := exec.CommandContext(work, e.cfg.ExtractPython, script, reqPath)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "PYTHONUNBUFFERED=1", "CUDA_VISIBLE_DEVICES=", "OPENBLAS_NUM_THREADS=1", "OMP_NUM_THREADS=1")
		cmd.Stdout = &stdout
		cmd.Stderr = &stderr
		return cmd.Run()
	})
	if err != nil {
		if runCtx.Err() != nil {
			return ExtractResult{}, runCtx.Err()
		}
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			return ExtractResult{}, fmt.Errorf("%w: %w", ErrEngineFailed, err)
		}
		if len(msg) > 240 {
			msg = msg[len(msg)-240:]
		}
		return ExtractResult{}, fmt.Errorf("%w: enhancer failed: %s", ErrEngineFailed, msg)
	}
	line := strings.TrimSpace(stdout.String())
	if idx := strings.LastIndexByte(line, '\n'); idx >= 0 {
		line = line[idx+1:]
	}
	var stats ExtractionStats
	if err := json.Unmarshal([]byte(line), &stats); err != nil {
		return ExtractResult{}, fmt.Errorf("%w: decode enhancer response: %v", ErrEngineFailed, err)
	}
	wav, err := os.ReadFile(outPath)
	if err != nil {
		return ExtractResult{}, fmt.Errorf("%w: enhancer produced no audio", ErrEngineFailed)
	}
	info, err := ValidateAudioWAV(wav)
	if err != nil {
		return ExtractResult{}, fmt.Errorf("%w: enhanced audio invalid: %v", ErrEngineFailed, err)
	}
	return ExtractResult{WAV: wav, Stats: stats, SampleRate: info.SampleRate, DurationMs: info.DurationMs}, nil
}
