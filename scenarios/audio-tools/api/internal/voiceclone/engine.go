package voiceclone

import (
	"audio-tools/internal/catalog"
	"audio-tools/internal/routejobs"
	"audio-tools/internal/routes"
	"bufio"
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	. "github.com/vrooli/api-core/voicepcm"
	"github.com/vrooli/vrooli/packages/capacity"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"time"
)

//go:embed engines/qwen_clone_worker.py
var qwenCloneWorkerScript []byte

//go:embed engines/enhance_worker.py
var enhanceWorkerScript []byte

var (
	ErrEngineUnavailable = errors.New("local cloning engine unavailable")
	ErrEngineFailed      = errors.New("local cloning engine failed")
	errWorkerLost        = errors.New("clone worker exited")
)

// CloneRequest is the engine-neutral input for one clone synthesis.
type CloneRequest struct {
	ReferenceWAV  []byte
	ReferenceText string
	Text          string
	Language      string
	XVectorOnly   bool
}

// CloneResult is one generated clone clip.
type CloneResult struct {
	WAV        []byte
	SampleRate int
	DurationMs float64
	GenMs      float64
	LoadMs     float64
}

// CloneEngine synthesizes speech in a consented voice profile.
type CloneEngine interface {
	Synthesize(ctx context.Context, req CloneRequest) (CloneResult, error)
	Status() EngineStatus
	Close() error
}

// EngineStatus is a filesystem-only readiness snapshot; it never loads weights.
type EngineStatus struct {
	RouteID       string `json:"route_id"`
	ModelRepo     string `json:"model_repo"`
	ModelRevision string `json:"model_revision"`
	ModelDir      string `json:"model_dir"`
	ModelPresent  bool   `json:"model_present"`
	PythonPath    string `json:"python_path"`
	PythonPresent bool   `json:"python_present"`
	Available     bool   `json:"available"`
}

type workerResponse struct {
	ID         string  `json:"id"`
	OK         bool    `json:"ok"`
	Error      string  `json:"error"`
	SampleRate int     `json:"sample_rate"`
	DurationMs float64 `json:"duration_ms"`
	GenMs      float64 `json:"gen_ms"`
	LoadMs     float64 `json:"load_ms"`
}

type cappedBuffer struct {
	buf bytes.Buffer
	max int
}

func (c *cappedBuffer) Write(p []byte) (int, error) {
	if c.max <= 0 {
		return len(p), nil
	}
	if len(p) >= c.max {
		c.buf.Reset()
		_, _ = c.buf.Write(p[len(p)-c.max:])
		return len(p), nil
	}
	if c.buf.Len()+len(p) > c.max {
		old := c.buf.Bytes()
		keep := c.max - len(p)
		trimmed := append([]byte(nil), old[len(old)-keep:]...)
		c.buf.Reset()
		_, _ = c.buf.Write(trimmed)
	}
	_, _ = c.buf.Write(p)
	return len(p), nil
}

// QwenEngine drives a persistent local Qwen3-TTS Base worker process. The
// model loads once on the first request and stays warm; one request runs at a
// time. Each request receives a private temporary directory containing only
// the reference clip and output path, removed before returning.
type QwenEngine struct {
	cfg    Config
	broker interface {
		routejobs.Admitter
		io.Closer
	}
	done chan error

	mu         sync.Mutex
	cmd        *exec.Cmd
	stdin      io.WriteCloser
	reader     *bufio.Reader
	stderr     *cappedBuffer
	runtimeDir string
	seq        int
	closed     bool
}

// NewQwenEngine constructs the local cloning engine without starting Python.
func NewQwenEngine(cfg Config) *QwenEngine {
	return &QwenEngine{cfg: cfg.withDefaults(), broker: new(capacity.HostBroker)}
}

func execPresent(path string) bool {
	if path == "" {
		return false
	}
	if _, err := os.Stat(path); err == nil {
		return true
	}
	if _, err := exec.LookPath(path); err == nil {
		return true
	}
	return false
}

// Status reports whether the pinned model directory and Python executable are
// present on this host.
func (e *QwenEngine) Status() EngineStatus {
	st := EngineStatus{
		RouteID: RouteID, ModelRepo: QwenModelRepo, ModelRevision: QwenModelRev,
		ModelDir: e.cfg.ModelDir, PythonPath: e.cfg.QwenPython,
	}
	if info, err := os.Stat(filepath.Join(e.cfg.ModelDir, "model.safetensors")); err == nil && !info.IsDir() {
		st.ModelPresent = true
	}
	st.PythonPresent = execPresent(e.cfg.QwenPython)
	st.Available = st.ModelPresent && st.PythonPresent
	return st
}

func (e *QwenEngine) ensureRuntimeLocked() error {
	if e.runtimeDir != "" {
		return nil
	}
	dir, err := os.MkdirTemp("", "audio-tools-voiceclone-runtime-*")
	if err != nil {
		return err
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		_ = os.RemoveAll(dir)
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, "qwen_clone_worker.py"), qwenCloneWorkerScript, 0o600); err != nil {
		_ = os.RemoveAll(dir)
		return err
	}
	e.runtimeDir = dir
	return nil
}

func (e *QwenEngine) startLocked(ctx context.Context) (startErr error) {
	if err := ctx.Err(); err != nil {
		return err
	}
	if e.cmd != nil {
		select {
		case err := <-e.done:
			e.cmd, e.stdin, e.reader, e.done = nil, nil, nil, nil
			if err != nil {
				return err
			}
		default:
			return nil
		}
	}
	if e.closed {
		return ErrEngineUnavailable
	}
	if st := e.Status(); !st.Available {
		return fmt.Errorf("%w: model or python runtime missing", ErrEngineUnavailable)
	}
	if err := e.ensureRuntimeLocked(); err != nil {
		return fmt.Errorf("%w: %v", ErrEngineUnavailable, err)
	}
	model, ok := catalog.DefaultModels().ByID(RouteID)
	if !ok {
		return ErrEngineUnavailable
	}
	route := routes.New(model)
	claim, err := routejobs.AdmitWorker(ctx, e.broker, route, filepath.Base(e.runtimeDir))
	if err != nil {
		return fmt.Errorf("%w: %w", ErrEngineUnavailable, err)
	}
	defer func() {
		if startErr != nil {
			startErr = errors.Join(startErr, claim.Release(ctx))
		}
	}()
	gpu := claim.GPUUUID()
	if route.Capacity.VRAMBytes > 0 && gpu == "" {
		return fmt.Errorf("%w: missing admitted GPU identity", ErrEngineUnavailable)
	}
	cmd := exec.CommandContext(claim.Context(),
		e.cfg.QwenPython, filepath.Join(e.runtimeDir, "qwen_clone_worker.py"),
	)
	cmd.Dir = e.runtimeDir
	cmd.Env = append(os.Environ(),
		"CUDA_VISIBLE_DEVICES="+gpu,
		"PYTHONUNBUFFERED=1",
		"HF_HUB_OFFLINE=1",
		"TRANSFORMERS_OFFLINE=1",
		"TOKENIZERS_PARALLELISM=false",
	)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		_ = stdin.Close()
		return err
	}
	stderr := &cappedBuffer{max: 8192}
	cmd.Stderr = stderr
	if err := cmd.Start(); err != nil {
		return err
	}
	done := make(chan error, 1)
	e.done = done
	go func() {
		_ = cmd.Wait()
		err := claim.Release(context.Background())
		if err != nil {
			err = claim.Release(context.Background())
		}
		done <- err
	}()
	e.cmd, e.stdin, e.reader, e.stderr = cmd, stdin, bufio.NewReaderSize(stdout, 64*1024), stderr
	return nil
}

func (e *QwenEngine) stopLocked() error {
	var err error
	if e.stdin != nil {
		_ = e.stdin.Close()
	}
	if e.cmd != nil {
		if e.cmd.Process != nil {
			_ = e.cmd.Process.Kill()
		}
		err = <-e.done
	}
	e.cmd, e.stdin, e.reader, e.done = nil, nil, nil, nil
	return err
}

// Close stops the worker and removes its private runtime directory.
func (e *QwenEngine) Close() error {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.closed = true
	err := errors.Join(e.stopLocked(), e.broker.Close())
	if e.runtimeDir != "" {
		err = errors.Join(err, os.RemoveAll(e.runtimeDir))
		e.runtimeDir = ""
	}
	return err
}

func exchange(stdin io.Writer, reader *bufio.Reader, req map[string]any) (workerResponse, error) {
	line, err := json.Marshal(req)
	if err != nil {
		return workerResponse{}, err
	}
	if _, err := stdin.Write(append(line, '\n')); err != nil {
		return workerResponse{}, errWorkerLost
	}
	for i := 0; i < 32; i++ {
		raw, err := reader.ReadBytes('\n')
		if err != nil {
			return workerResponse{}, errWorkerLost
		}
		trimmed := bytes.TrimSpace(raw)
		if len(trimmed) == 0 || trimmed[0] != '{' {
			continue
		}
		var resp workerResponse
		if err := json.Unmarshal(trimmed, &resp); err != nil {
			continue
		}
		if !resp.OK {
			msg := resp.Error
			if msg == "" {
				msg = "worker reported failure"
			}
			return workerResponse{}, fmt.Errorf("%w: %s", ErrEngineFailed, msg)
		}
		return resp, nil
	}
	return workerResponse{}, errWorkerLost
}

// Synthesize runs one clone request through the persistent worker, bounded by
// the configured timeout. A worker crash is retried once with a fresh process;
// a model-reported failure is returned without retrying.
func (e *QwenEngine) Synthesize(ctx context.Context, req CloneRequest) (CloneResult, error) {
	if err := ValidateText(req.Text, MaxSynthesizeTextRunes); err != nil {
		return CloneResult{}, err
	}
	timeout := e.cfg.CloneTimeout
	if deadline, ok := ctx.Deadline(); ok {
		if remaining := time.Until(deadline); remaining > 0 && remaining < timeout {
			timeout = remaining
		}
	}
	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	e.mu.Lock()
	defer e.mu.Unlock()
	if e.closed {
		return CloneResult{}, ErrEngineUnavailable
	}
	var lastErr error
	for attempt := 0; attempt < 2; attempt++ {
		if err := e.startLocked(runCtx); err != nil {
			return CloneResult{}, err
		}
		res, err := e.synthesizeOnceLocked(runCtx, req)
		if err == nil {
			return res, nil
		}
		if runCtx.Err() != nil {
			return CloneResult{}, errors.Join(runCtx.Err(), e.stopLocked())
		}
		if errors.Is(err, ErrEngineFailed) || errors.Is(err, ErrEngineUnavailable) {
			return CloneResult{}, err
		}
		lastErr = err
		if stopErr := e.stopLocked(); stopErr != nil {
			return CloneResult{}, errors.Join(err, stopErr)
		}
	}
	return CloneResult{}, fmt.Errorf("%w: %v", ErrEngineFailed, lastErr)
}

func (e *QwenEngine) synthesizeOnceLocked(ctx context.Context, req CloneRequest) (CloneResult, error) {
	dir, err := os.MkdirTemp("", "audio-tools-clone-*")
	if err != nil {
		return CloneResult{}, err
	}
	defer os.RemoveAll(dir)
	if err := os.Chmod(dir, 0o700); err != nil {
		return CloneResult{}, err
	}
	refPath := filepath.Join(dir, "reference.wav")
	outPath := filepath.Join(dir, "output.wav")
	if err := os.WriteFile(refPath, req.ReferenceWAV, 0o600); err != nil {
		return CloneResult{}, err
	}
	e.seq++
	id := fmt.Sprintf("clone-%d", e.seq)
	language := req.Language
	if language == "" {
		language = defaultLanguage
	}
	payload := map[string]any{
		"id": id, "model_dir": e.cfg.ModelDir, "ref_audio_path": refPath,
		"ref_text": req.ReferenceText, "text": req.Text, "language": language,
		"x_vector_only_mode": req.XVectorOnly, "output_path": outPath,
	}
	type result struct {
		resp workerResponse
		err  error
	}
	stdin, reader := e.stdin, e.reader
	ch := make(chan result, 1)
	go func() {
		resp, err := exchange(stdin, reader, payload)
		ch <- result{resp: resp, err: err}
	}()
	select {
	case <-ctx.Done():
		return CloneResult{}, errors.Join(ctx.Err(), e.stopLocked())
	case r := <-ch:
		if r.err != nil {
			return CloneResult{}, r.err
		}
		wav, err := os.ReadFile(outPath)
		if err != nil {
			return CloneResult{}, fmt.Errorf("%w: output missing", ErrEngineFailed)
		}
		info, err := WAVInfo(wav)
		if err != nil {
			return CloneResult{}, fmt.Errorf("%w: generated audio invalid: %v", ErrEngineFailed, err)
		}
		return CloneResult{
			WAV: wav, SampleRate: info.SampleRate, DurationMs: info.DurationMs,
			GenMs: r.resp.GenMs, LoadMs: r.resp.LoadMs,
		}, nil
	}
}
