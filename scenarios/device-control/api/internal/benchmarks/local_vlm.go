package benchmarks

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	repocontract "github.com/vrooli/repo-contract-go"
)

const (
	defaultLocalVLMPort        = 11555
	defaultLocalVLMModelAlias  = "qwen3.5:4b"
	defaultLocalVLMModelBlob   = "sha256-81fb60c7daa80fc1123380b98970b320ae233409f0f71a72ed7b9b0d62f40490"
	defaultLocalVLMMinFreeMiB  = 4600
	defaultLocalVLMContextSize = 8192
	minLocalVLMContextSize     = 512
	maxLocalVLMContextSize     = 32768
	defaultLocalVLMTimeoutMS   = 60000
	maxLocalVLMMinFreeMiB      = 200000
	localVLMHealthPollInterval = 200 * time.Millisecond
	localVLMStopWait           = 5 * time.Second
	localVLMStopPollInterval   = 100 * time.Millisecond
	localVLMLogTailBytes       = 1600
)

// LocalVLMStatus reports the durable state and health of the operator-managed
// local CUDA llama-server used by the OpenAI-compatible model backend.
type LocalVLMStatus struct {
	Running       bool       `json:"running"`
	Healthy       bool       `json:"healthy"`
	PID           int        `json:"pid,omitempty"`
	Endpoint      string     `json:"endpoint"`
	Backend       string     `json:"backend"`
	ModelAlias    string     `json:"model_alias"`
	ModelBlob     string     `json:"model_blob,omitempty"`
	LibDir        string     `json:"lib_dir,omitempty"`
	LogPath       string     `json:"log_path,omitempty"`
	Port          int        `json:"port"`
	StartedAt     *time.Time `json:"started_at,omitempty"`
	FreeGPUMiB    int        `json:"free_gpu_mib,omitempty"`
	MinFreeGPUMiB int        `json:"min_free_gpu_mib,omitempty"`
	ContextSize   int        `json:"context_size,omitempty"`
	// CapacityClaimID/ClaimBytes/GPU expose the shared host capacity VRAM
	// reservation held while this manager process owns the server.
	CapacityClaimID    string `json:"capacity_claim_id,omitempty"`
	CapacityClaimBytes int64  `json:"capacity_claim_bytes,omitempty"`
	CapacityGPU        string `json:"capacity_gpu,omitempty"`
	// SupervisorPID/SocketPath identify the detached lifecycle owner that
	// holds the server and capacity claim across API restarts.
	SupervisorPID int    `json:"supervisor_pid,omitempty"`
	SocketPath    string `json:"socket_path,omitempty"`
	Error         string `json:"error,omitempty"`
}

type LocalVLMStartRequest struct {
	Port          int    `json:"port,omitempty"`
	ModelAlias    string `json:"model_alias,omitempty"`
	ModelBlob     string `json:"model_blob,omitempty"`
	LibDir        string `json:"lib_dir,omitempty"`
	MinFreeGPUMiB int    `json:"min_free_gpu_mib,omitempty"`
	ContextSize   int    `json:"context_size,omitempty"`
	TimeoutMS     int    `json:"timeout_ms,omitempty"`
	Force         bool   `json:"force,omitempty"`
}

type LocalVLMStopResult struct {
	Stopped    bool `json:"stopped"`
	WasRunning bool `json:"was_running"`
	PID        int  `json:"pid,omitempty"`
}

type LocalVLMManager struct {
	StateDir   string
	HomeDir    string
	GPUFreeMiB func(context.Context) (int, error)
	CheckPort  func(int) error
	Sleep      func(time.Duration)
	Client     *http.Client
	// SupervisorCommand overrides the detached supervisor executable. The
	// default re-executes the API binary in supervisor mode; tests inject a
	// helper process. The manager still appends the supervisor environment.
	SupervisorCommand func(LocalVLMSupervisorConfig) (*exec.Cmd, error)
}

func NewLocalVLMManager() *LocalVLMManager {
	home, _ := os.UserHomeDir()
	stateDir := strings.TrimSpace(os.Getenv("DEVICE_CONTROL_LOCAL_VLM_STATE_DIR"))
	if stateDir == "" && home != "" {
		if state, err := repocontract.RuntimeHomeEntryPath(home, repocontract.HomeKeyState); err == nil {
			stateDir = filepath.Join(state, "device-control")
		}
	}
	manager := &LocalVLMManager{StateDir: stateDir, HomeDir: home, Sleep: time.Sleep}
	manager.GPUFreeMiB = defaultLocalVLMGPUFreeMiB
	manager.CheckPort = defaultLocalVLMPortCheck
	manager.Client = &http.Client{Timeout: 3 * time.Second}
	return manager
}

func (m *LocalVLMManager) sleep(d time.Duration) {
	if m.Sleep != nil {
		m.Sleep(d)
		return
	}
	time.Sleep(d)
}

func (m *LocalVLMManager) statePath() string {
	return filepath.Join(m.StateDir, "local-vlm.json")
}

func (m *LocalVLMManager) logPath(port int) string {
	return filepath.Join(m.StateDir, fmt.Sprintf("local-vlm-%d.log", port))
}

func (m *LocalVLMManager) loadState() (LocalVLMStatus, bool, error) {
	raw, err := os.ReadFile(m.statePath())
	if errors.Is(err, os.ErrNotExist) {
		return LocalVLMStatus{}, false, nil
	}
	if err != nil {
		return LocalVLMStatus{}, false, fmt.Errorf("read local vlm state: %w", err)
	}
	var state LocalVLMStatus
	if err := json.Unmarshal(raw, &state); err != nil {
		return LocalVLMStatus{}, false, fmt.Errorf("decode local vlm state: %w", err)
	}
	return state, true, nil
}

func (m *LocalVLMManager) saveState(state LocalVLMStatus) error {
	if err := os.MkdirAll(m.StateDir, 0o755); err != nil {
		return fmt.Errorf("create local vlm state dir: %w", err)
	}
	raw, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return fmt.Errorf("encode local vlm state: %w", err)
	}
	tmp, err := os.CreateTemp(m.StateDir, ".local-vlm-*.tmp")
	if err != nil {
		return fmt.Errorf("create temporary local vlm state: %w", err)
	}
	tmpPath := tmp.Name()
	defer os.Remove(tmpPath)
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("chmod local vlm state: %w", err)
	}
	if _, err := tmp.Write(raw); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("write local vlm state: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close local vlm state: %w", err)
	}
	if err := os.Rename(tmpPath, m.statePath()); err != nil {
		return fmt.Errorf("replace local vlm state: %w", err)
	}
	return nil
}

func (m *LocalVLMManager) removeState() {
	_ = os.Remove(m.statePath())
}

func defaultLocalVLMGPUFreeMiB(ctx context.Context) (int, error) {
	command := exec.CommandContext(ctx, "nvidia-smi", "--query-gpu=memory.free", "--format=csv,noheader,nounits")
	output, err := command.Output()
	if err != nil {
		return 0, fmt.Errorf("query GPU free memory with nvidia-smi: %w", err)
	}
	line := strings.Split(strings.TrimSpace(string(output)), "\n")[0]
	value, err := strconv.Atoi(strings.TrimSpace(line))
	if err != nil {
		return 0, fmt.Errorf("parse nvidia-smi free memory %q: %w", strings.TrimSpace(line), err)
	}
	return value, nil
}

func defaultLocalVLMPortCheck(port int) error {
	listener, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		return fmt.Errorf("port %d is not available on 127.0.0.1: %w", port, err)
	}
	_ = listener.Close()
	return nil
}

func (m *LocalVLMManager) discoverLibDir() (string, error) {
	if configured := strings.TrimSpace(os.Getenv("DEVICE_CONTROL_LOCAL_VLM_LIB_DIR")); configured != "" {
		return configured, nil
	}
	if m.HomeDir == "" {
		return "", fmt.Errorf("cannot locate local vlm lib dir: home directory is unknown")
	}
	artifacts, err := repocontract.RuntimeHomeEntryPath(m.HomeDir, repocontract.HomeKeyArtifacts)
	if err != nil {
		return "", fmt.Errorf("cannot locate local vlm lib dir: %w", err)
	}
	pattern := filepath.Join(artifacts, "ollama", "*", "ollama_linux_amd64", "lib", "ollama")
	matches, _ := filepath.Glob(pattern)
	sort.Sort(sort.Reverse(sort.StringSlice(matches)))
	for _, candidate := range matches {
		if _, err := os.Stat(filepath.Join(candidate, "llama-server")); err == nil {
			if _, err := localVLMCUDADir(candidate); err == nil {
				return candidate, nil
			}
		}
	}
	return "", fmt.Errorf("no installed Ollama llama-server with a CUDA backend found under %s", filepath.Dir(pattern))
}

func localVLMCUDADir(libDir string) (string, error) {
	for _, name := range []string{"cuda_v13", "cuda_v12"} {
		dir := filepath.Join(libDir, name)
		if _, err := os.Stat(filepath.Join(dir, "libggml-cuda.so")); err == nil {
			return dir, nil
		}
	}
	return "", fmt.Errorf("no CUDA llama backend found under %s", libDir)
}

func (m *LocalVLMManager) resolveModelBlob(requested string) (string, error) {
	if configured := strings.TrimSpace(requested); configured != "" {
		return configured, nil
	}
	if configured := strings.TrimSpace(os.Getenv("DEVICE_CONTROL_LOCAL_VLM_MODEL_BLOB")); configured != "" {
		return configured, nil
	}
	if m.HomeDir == "" {
		return "", fmt.Errorf("cannot locate local vlm model blob: home directory is unknown")
	}
	return filepath.Join(m.HomeDir, ".local", "share", "vrooli", "resources", "ollama", "models", "blobs", defaultLocalVLMModelBlob), nil
}

func (m *LocalVLMManager) health(ctx context.Context, endpoint string) bool {
	client := m.Client
	if client == nil {
		client = &http.Client{Timeout: 3 * time.Second}
	}
	probeCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(probeCtx, http.MethodGet, endpoint+"/health", nil)
	if err != nil {
		return false
	}
	resp, err := client.Do(req)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return false
	}
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	return strings.Contains(strings.ToLower(string(body)), `"ok"`) || strings.TrimSpace(string(body)) == "ok"
}

func localVLMLogTail(path string) string {
	file, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return ""
	}
	offset := info.Size() - localVLMLogTailBytes
	if offset < 0 {
		offset = 0
	}
	if _, err := file.Seek(offset, io.SeekStart); err != nil {
		return ""
	}
	raw, _ := io.ReadAll(file)
	return strings.TrimSpace(string(raw))
}

func (m *LocalVLMManager) Status(ctx context.Context) LocalVLMStatus {
	state, found, err := m.loadState()
	if err != nil {
		return LocalVLMStatus{Backend: "openai", ModelAlias: defaultLocalVLMModelAlias, Port: defaultLocalVLMPort, ContextSize: defaultLocalVLMContextSize, Error: err.Error()}
	}
	if !found {
		return LocalVLMStatus{Endpoint: fmt.Sprintf("http://127.0.0.1:%d", defaultLocalVLMPort), Backend: "openai", ModelAlias: defaultLocalVLMModelAlias, Port: defaultLocalVLMPort, ContextSize: defaultLocalVLMContextSize}
	}
	state.Backend = "openai"
	if state.Port == 0 {
		state.Port = defaultLocalVLMPort
	}
	if state.Endpoint == "" {
		state.Endpoint = fmt.Sprintf("http://127.0.0.1:%d", state.Port)
	}
	if state.ModelAlias == "" {
		state.ModelAlias = defaultLocalVLMModelAlias
	}
	if state.ContextSize == 0 {
		state.ContextSize = defaultLocalVLMContextSize
	}
	if state.SupervisorPID > 0 {
		socketPath := strings.TrimSpace(state.SocketPath)
		if socketPath == "" {
			socketPath = localVLMSupervisorSocketPath(m.StateDir)
			state.SocketPath = socketPath
		}
		if processAlive(state.SupervisorPID) {
			live, queryErr := m.supervisorStatus(ctx, state)
			if queryErr == nil {
				return live
			}
			state.Running = state.PID > 0 && processAlive(state.PID)
			state.Healthy = state.Running && m.health(ctx, state.Endpoint)
			state.Error = fmt.Sprintf("local vlm supervisor socket unavailable: %v", queryErr)
			return state
		}
		if state.PID > 0 && processAlive(state.PID) {
			state.Running = true
			state.Healthy = m.health(ctx, state.Endpoint)
			state.Error = "local vlm server is running without its supervisor"
			return state
		}
		state.Running, state.Healthy, state.PID, state.SupervisorPID = false, false, 0, 0
		state.Error = "recorded local vlm process is not running"
		m.removeState()
		_ = os.Remove(socketPath)
		return state
	}
	if state.PID <= 0 || !processAlive(state.PID) {
		state.Running, state.Healthy, state.PID = false, false, 0
		state.Error = "recorded local vlm process is not running"
		m.removeState()
		return state
	}
	state.Running = true
	state.Healthy = m.health(ctx, state.Endpoint)
	if !state.Healthy {
		state.Error = "local vlm server is running but not healthy"
	} else {
		state.Error = ""
	}
	return state
}

func (m *LocalVLMManager) Start(ctx context.Context, request LocalVLMStartRequest) (LocalVLMStatus, error) {
	if request.Port == 0 {
		request.Port = defaultLocalVLMPort
	}
	if request.Port < 1 || request.Port > 65535 {
		return LocalVLMStatus{}, fmt.Errorf("local vlm port must be between 1 and 65535")
	}
	if request.ModelAlias = strings.TrimSpace(request.ModelAlias); request.ModelAlias == "" {
		request.ModelAlias = defaultLocalVLMModelAlias
	}
	if request.MinFreeGPUMiB == 0 {
		request.MinFreeGPUMiB = defaultLocalVLMMinFreeMiB
	}
	if request.MinFreeGPUMiB < 0 || request.MinFreeGPUMiB > maxLocalVLMMinFreeMiB {
		return LocalVLMStatus{}, fmt.Errorf("local vlm min_free_gpu_mib must be between 0 and %d", maxLocalVLMMinFreeMiB)
	}
	if request.ContextSize == 0 {
		request.ContextSize = defaultLocalVLMContextSize
	}
	if request.ContextSize < minLocalVLMContextSize || request.ContextSize > maxLocalVLMContextSize {
		return LocalVLMStatus{}, fmt.Errorf("local vlm context_size must be between %d and %d", minLocalVLMContextSize, maxLocalVLMContextSize)
	}
	if request.TimeoutMS == 0 {
		request.TimeoutMS = defaultLocalVLMTimeoutMS
	}
	if request.TimeoutMS < 1000 || request.TimeoutMS > 300000 {
		return LocalVLMStatus{}, fmt.Errorf("local vlm timeout_ms must be between 1000 and 300000")
	}
	if existing, found, err := m.loadState(); err == nil && found {
		supervised := existing.SupervisorPID > 0 && processAlive(existing.SupervisorPID)
		legacyAlive := existing.SupervisorPID == 0 && existing.PID > 0 && processAlive(existing.PID)
		if supervised || legacyAlive {
			existing = m.Status(ctx)
			if existing.Healthy {
				return existing, nil
			}
			if !request.Force {
				return existing, fmt.Errorf("local vlm server pid %d is running but not healthy; stop it or set force", existing.PID)
			}
			if _, err := m.Stop(ctx); err != nil {
				return LocalVLMStatus{}, fmt.Errorf("replace unhealthy local vlm server: %w", err)
			}
		}
	}
	m.removeState()
	_ = os.Remove(localVLMSupervisorSocketPath(m.StateDir))
	libDir := strings.TrimSpace(request.LibDir)
	if libDir == "" {
		var err error
		libDir, err = m.discoverLibDir()
		if err != nil {
			return LocalVLMStatus{}, err
		}
	}
	libDir, err := filepath.Abs(libDir)
	if err != nil {
		return LocalVLMStatus{}, fmt.Errorf("resolve local vlm lib dir: %w", err)
	}
	binary := filepath.Join(libDir, "llama-server")
	if info, err := os.Stat(binary); err != nil || info.IsDir() {
		return LocalVLMStatus{}, fmt.Errorf("local vlm llama-server binary not found at %s", binary)
	}
	if _, err := localVLMCUDADir(libDir); err != nil {
		return LocalVLMStatus{}, err
	}
	modelBlob, err := m.resolveModelBlob(request.ModelBlob)
	if err != nil {
		return LocalVLMStatus{}, err
	}
	modelBlob, err = filepath.Abs(modelBlob)
	if err != nil {
		return LocalVLMStatus{}, fmt.Errorf("resolve local vlm model blob: %w", err)
	}
	if info, err := os.Stat(modelBlob); err != nil || info.IsDir() {
		return LocalVLMStatus{}, fmt.Errorf("local vlm model blob not found at %s", modelBlob)
	}
	stateDir, err := filepath.Abs(m.StateDir)
	if err != nil {
		return LocalVLMStatus{}, fmt.Errorf("resolve local vlm state dir: %w", err)
	}
	cfg := LocalVLMSupervisorConfig{
		StateDir: stateDir, Port: request.Port, ModelAlias: request.ModelAlias,
		ModelBlob: modelBlob, LibDir: libDir, MinFreeGPUMiB: request.MinFreeGPUMiB,
		ContextSize: request.ContextSize, TimeoutMS: request.TimeoutMS,
	}
	return m.launchSupervisor(ctx, cfg)
}

func (m *LocalVLMManager) Stop(ctx context.Context) (LocalVLMStopResult, error) {
	state, found, err := m.loadState()
	if err != nil {
		return LocalVLMStopResult{}, err
	}
	if !found || (state.SupervisorPID <= 0 && (state.PID <= 0 || !processAlive(state.PID))) {
		m.removeState()
		_ = os.Remove(localVLMSupervisorSocketPath(m.StateDir))
		return LocalVLMStopResult{Stopped: false, WasRunning: false}, nil
	}
	if state.SupervisorPID > 0 && processAlive(state.SupervisorPID) {
		result, stopErr := m.supervisorStop(ctx, state)
		if stopErr == nil {
			deadline := time.Now().Add(localVLMStopWait)
			for processAlive(state.SupervisorPID) && time.Now().Before(deadline) {
				m.sleep(localVLMStopPollInterval)
			}
			m.removeState()
			_ = os.Remove(localVLMSupervisorSocketPath(m.StateDir))
			return result, nil
		}
		// Socket failure must not strand an accounted supervisor. Terminate
		// its process group, which includes the inherited-group llama-server.
		pid := state.SupervisorPID
		if err := terminateLocalVLMProcess(pid, false); err != nil {
			return LocalVLMStopResult{}, fmt.Errorf("stop local vlm supervisor: %w", err)
		}
		deadline := time.Now().Add(localVLMStopWait)
		for processAlive(pid) && time.Now().Before(deadline) {
			m.sleep(localVLMStopPollInterval)
		}
		if processAlive(pid) {
			if err := terminateLocalVLMProcess(pid, true); err != nil {
				return LocalVLMStopResult{}, fmt.Errorf("force stop local vlm supervisor: %w", err)
			}
			for processAlive(pid) && time.Now().Before(deadline.Add(2*time.Second)) {
				m.sleep(localVLMStopPollInterval)
			}
		}
		if processAlive(pid) {
			return LocalVLMStopResult{}, fmt.Errorf("local vlm supervisor pid %d did not stop", pid)
		}
		m.removeState()
		_ = os.Remove(localVLMSupervisorSocketPath(m.StateDir))
		return LocalVLMStopResult{Stopped: true, WasRunning: true, PID: state.PID}, nil
	}
	pid := state.PID
	if pid <= 0 || !processAlive(pid) {
		m.removeState()
		_ = os.Remove(localVLMSupervisorSocketPath(m.StateDir))
		return LocalVLMStopResult{Stopped: false, WasRunning: false}, nil
	}
	if err := terminateLocalVLMProcess(pid, false); err != nil {
		return LocalVLMStopResult{}, fmt.Errorf("stop local vlm server: %w", err)
	}
	deadline := time.Now().Add(localVLMStopWait)
	for processAlive(pid) && time.Now().Before(deadline) {
		m.sleep(localVLMStopPollInterval)
	}
	if processAlive(pid) {
		if err := terminateLocalVLMProcess(pid, true); err != nil {
			return LocalVLMStopResult{}, fmt.Errorf("force stop local vlm server: %w", err)
		}
		for processAlive(pid) && time.Now().Before(deadline.Add(2*time.Second)) {
			m.sleep(localVLMStopPollInterval)
		}
	}
	if processAlive(pid) {
		return LocalVLMStopResult{}, fmt.Errorf("local vlm server pid %d did not stop", pid)
	}
	m.removeState()
	_ = os.Remove(localVLMSupervisorSocketPath(m.StateDir))
	return LocalVLMStopResult{Stopped: true, WasRunning: true, PID: pid}, nil
}

// Shutdown stops the managed server and releases its capacity reservation so
// scenario lifecycle cleanup never leaves an unaccounted GPU worker behind.
func (m *LocalVLMManager) Shutdown(ctx context.Context) (LocalVLMStopResult, error) {
	if m == nil {
		return LocalVLMStopResult{}, nil
	}
	return m.Stop(ctx)
}
