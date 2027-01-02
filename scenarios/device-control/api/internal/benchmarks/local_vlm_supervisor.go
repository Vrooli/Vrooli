package benchmarks

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

const (
	LocalVLMSupervisorEnv       = "DEVICE_CONTROL_LOCAL_VLM_SUPERVISOR"
	LocalVLMSupervisorConfigEnv = "DEVICE_CONTROL_LOCAL_VLM_SUPERVISOR_CONFIG"
	localVLMSupervisorLogName   = "local-vlm-supervisor.log"
	localVLMSupervisorSocket    = "local-vlm.sock"
)

// LocalVLMSupervisorConfig is the complete launch contract handed to the
// detached supervisor. Every path and resource gate is explicit so a restart
// reattaches to the same owned process instead of guessing.
type LocalVLMSupervisorConfig struct {
	StateDir      string `json:"state_dir"`
	Port          int    `json:"port"`
	ModelAlias    string `json:"model_alias,omitempty"`
	ModelBlob     string `json:"model_blob"`
	LibDir        string `json:"lib_dir"`
	MinFreeGPUMiB int    `json:"min_free_gpu_mib,omitempty"`
	ContextSize   int    `json:"context_size,omitempty"`
	TimeoutMS     int    `json:"timeout_ms,omitempty"`
}

// LocalVLMSupervisorDeps holds injectable host observations for tests. Nil
// fields use production probes and the shared capacity ledger.
type LocalVLMSupervisorDeps struct {
	GPUFreeMiB func(context.Context) (int, error)
	CheckPort  func(int) error
	Arbiter    LocalVLMArbiter
	Sleep      func(time.Duration)
	Client     *http.Client
}

type localVLMSupervisorStopResponse struct {
	Result LocalVLMStopResult `json:"result"`
	Error  string             `json:"error,omitempty"`
}

func localVLMSupervisorSocketPath(stateDir string) string {
	path := filepath.Join(stateDir, localVLMSupervisorSocket)
	// Unix domain socket paths are bounded by sockaddr_un (~108 bytes on
	// Linux). Keep the state directory for normal deployments and fall back to
	// a short, state-scoped temp path for deeply nested or test locations.
	if len(path) <= 100 {
		return path
	}
	sum := sha256.Sum256([]byte(filepath.Clean(stateDir)))
	return filepath.Join(os.TempDir(), fmt.Sprintf("device-control-local-vlm-%x.sock", sum[:8]))
}

func localVLMSupervisorLogPath(stateDir string) string {
	return filepath.Join(stateDir, localVLMSupervisorLogName)
}

// RunLocalVLMSupervisorFromEnv is the entry point used by the API binary when
// it is re-executed in detached supervisor mode.
func RunLocalVLMSupervisorFromEnv() error {
	if os.Getenv(LocalVLMSupervisorEnv) != "1" {
		return fmt.Errorf("local vlm supervisor mode is not enabled")
	}
	var config LocalVLMSupervisorConfig
	if err := json.Unmarshal([]byte(os.Getenv(LocalVLMSupervisorConfigEnv)), &config); err != nil {
		return fmt.Errorf("decode local vlm supervisor config: %w", err)
	}
	return RunLocalVLMSupervisor(config, LocalVLMSupervisorDeps{})
}

// RunLocalVLMSupervisor owns one managed local CUDA VLM server and its shared
// capacity reservation for the server's entire lifetime. It is intentionally
// independent of the API process so an API crash leaves the claim accounted
// for and a restarted API can reattach through the recorded socket.
func RunLocalVLMSupervisor(cfg LocalVLMSupervisorConfig, deps LocalVLMSupervisorDeps) error {
	if cfg.Port == 0 {
		cfg.Port = defaultLocalVLMPort
	}
	if cfg.Port < 1 || cfg.Port > 65535 {
		return fmt.Errorf("local vlm port must be between 1 and 65535")
	}
	cfg.ModelAlias = strings.TrimSpace(cfg.ModelAlias)
	if cfg.ModelAlias == "" {
		cfg.ModelAlias = defaultLocalVLMModelAlias
	}
	if cfg.MinFreeGPUMiB == 0 {
		cfg.MinFreeGPUMiB = defaultLocalVLMMinFreeMiB
	}
	if cfg.MinFreeGPUMiB < 0 || cfg.MinFreeGPUMiB > maxLocalVLMMinFreeMiB {
		return fmt.Errorf("local vlm min_free_gpu_mib must be between 0 and %d", maxLocalVLMMinFreeMiB)
	}
	if cfg.ContextSize == 0 {
		cfg.ContextSize = defaultLocalVLMContextSize
	}
	if cfg.ContextSize < minLocalVLMContextSize || cfg.ContextSize > maxLocalVLMContextSize {
		return fmt.Errorf("local vlm context_size must be between %d and %d", minLocalVLMContextSize, maxLocalVLMContextSize)
	}
	if cfg.TimeoutMS == 0 {
		cfg.TimeoutMS = defaultLocalVLMTimeoutMS
	}
	if cfg.TimeoutMS < 1000 || cfg.TimeoutMS > 300000 {
		return fmt.Errorf("local vlm timeout_ms must be between 1000 and 300000")
	}
	if strings.TrimSpace(cfg.StateDir) == "" || strings.TrimSpace(cfg.LibDir) == "" || strings.TrimSpace(cfg.ModelBlob) == "" {
		return fmt.Errorf("local vlm supervisor requires state_dir, lib_dir and model_blob")
	}
	if info, err := os.Stat(filepath.Join(cfg.LibDir, "llama-server")); err != nil || info.IsDir() {
		return fmt.Errorf("local vlm llama-server binary not found at %s", filepath.Join(cfg.LibDir, "llama-server"))
	}
	cudaDir, err := localVLMCUDADir(cfg.LibDir)
	if err != nil {
		return err
	}
	if info, err := os.Stat(cfg.ModelBlob); err != nil || info.IsDir() {
		return fmt.Errorf("local vlm model blob not found at %s", cfg.ModelBlob)
	}
	if err := os.MkdirAll(cfg.StateDir, 0o755); err != nil {
		return fmt.Errorf("create local vlm state dir: %w", err)
	}
	checkPort := deps.CheckPort
	if checkPort == nil {
		checkPort = defaultLocalVLMPortCheck
	}
	if err := checkPort(cfg.Port); err != nil {
		return err
	}
	arbiter := deps.Arbiter
	if arbiter == nil {
		arbiter = &CapacityLocalVLMArbiter{OwnerID: fmt.Sprintf("device-control:local-vlm:%d", cfg.Port)}
	}
	ctx := context.Background()
	reservation, err := arbiter.AdmitLocalVLM(ctx, LocalVLMReservationRequest{
		Port: cfg.Port, MinFreeMiB: cfg.MinFreeGPUMiB, ModelBlob: cfg.ModelBlob,
	})
	if err != nil {
		return err
	}
	var releaseOnce sync.Once
	releaseLease := func() {
		releaseOnce.Do(func() { _ = reservation.Release(context.Background()) })
	}
	defer releaseLease()
	gpuProbe := deps.GPUFreeMiB
	if gpuProbe == nil {
		gpuProbe = defaultLocalVLMGPUFreeMiB
	}
	freeMiB := 0
	if cfg.MinFreeGPUMiB > 0 {
		freeMiB, err = gpuProbe(ctx)
		if err != nil {
			return fmt.Errorf("local vlm GPU preflight: %w", err)
		}
		if freeMiB < cfg.MinFreeGPUMiB {
			return fmt.Errorf("insufficient free GPU memory for local vlm server: %d MiB free, need at least %d MiB", freeMiB, cfg.MinFreeGPUMiB)
		}
	}
	sleep := deps.Sleep
	if sleep == nil {
		sleep = time.Sleep
	}
	manager := &LocalVLMManager{StateDir: cfg.StateDir, Client: deps.Client, Sleep: sleep}
	logPath := manager.logPath(cfg.Port)
	logFile, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return fmt.Errorf("open local vlm log: %w", err)
	}
	args := []string{
		"--model", cfg.ModelBlob, "--mmproj", cfg.ModelBlob,
		"--port", strconv.Itoa(cfg.Port), "--host", "127.0.0.1",
		"--no-webui", "--offline", "-c", strconv.Itoa(cfg.ContextSize), "-np", "1",
		"--log-verbosity", "4", "--no-log-prefix", "--no-log-timestamps",
		"--jinja", "--reasoning", "off", "--reasoning-budget", "0",
		"--flash-attn", "on", "-b", "1024", "-ub", "1024", "--keep", "4",
	}
	command := exec.CommandContext(context.Background(), filepath.Join(cfg.LibDir, "llama-server"), args...)
	configureSupervisorChild(command)
	command.Env = append(os.Environ(),
		"CUDA_VISIBLE_DEVICES=0",
		"GGML_BACKEND_PATH="+filepath.Join(cudaDir, "libggml-cuda.so"),
		"LD_LIBRARY_PATH="+cfg.LibDir+string(os.PathListSeparator)+cudaDir,
		"OLLAMA_LIBRARY_PATH="+cfg.LibDir,
	)
	command.Stdout, command.Stderr = logFile, logFile
	if err := command.Start(); err != nil {
		_ = logFile.Close()
		return fmt.Errorf("start local vlm llama-server: %w", err)
	}
	_ = logFile.Close()
	childDone := make(chan error, 1)
	go func() { childDone <- command.Wait() }()
	now := time.Now().UTC()
	state := LocalVLMStatus{
		Running: true, PID: command.Process.Pid, SupervisorPID: os.Getpid(),
		Endpoint: fmt.Sprintf("http://127.0.0.1:%d", cfg.Port), Backend: "openai",
		ModelAlias: cfg.ModelAlias, ModelBlob: cfg.ModelBlob, LibDir: cfg.LibDir,
		LogPath: logPath, Port: cfg.Port, StartedAt: &now, FreeGPUMiB: freeMiB,
		MinFreeGPUMiB: cfg.MinFreeGPUMiB, ContextSize: cfg.ContextSize, SocketPath: localVLMSupervisorSocketPath(cfg.StateDir),
		CapacityClaimID: reservation.ClaimID(), CapacityClaimBytes: reservation.AmountBytes(), CapacityGPU: reservation.GPU(),
	}
	deadline := time.Now().Add(time.Duration(cfg.TimeoutMS) * time.Millisecond)
	for {
		if !processAlive(state.PID) {
			select {
			case <-childDone:
			default:
			}
			return fmt.Errorf("local vlm server exited before becoming healthy: %s", localVLMLogTail(logPath))
		}
		if manager.health(ctx, state.Endpoint) {
			state.Healthy, state.Error = true, ""
			break
		}
		if time.Now().After(deadline) {
			terminateLocalVLMChild(state.PID, sleep)
			return fmt.Errorf("local vlm server did not become healthy within %d ms: %s", cfg.TimeoutMS, localVLMLogTail(logPath))
		}
		sleep(localVLMHealthPollInterval)
	}
	socketPath := localVLMSupervisorSocketPath(cfg.StateDir)
	_ = os.Remove(socketPath)
	listener, err := net.Listen("unix", socketPath)
	if err != nil {
		terminateLocalVLMChild(state.PID, sleep)
		return fmt.Errorf("listen local vlm supervisor socket: %w", err)
	}
	_ = os.Chmod(socketPath, 0o600)
	if err := manager.saveState(state); err != nil {
		_ = listener.Close()
		_ = os.Remove(socketPath)
		terminateLocalVLMChild(state.PID, sleep)
		return err
	}
	var stateMu sync.RWMutex
	currentState := state
	var stopOnce sync.Once
	stopCh := make(chan struct{})
	done := make(chan struct{})
	var stopResult LocalVLMStopResult
	snapshot := func() LocalVLMStatus {
		stateMu.RLock()
		defer stateMu.RUnlock()
		return currentState
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/status", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		status := snapshot()
		status.Running = status.PID > 0 && processAlive(status.PID)
		status.Healthy = status.Running && manager.health(r.Context(), status.Endpoint)
		if !status.Running {
			status.Error = "recorded local vlm process is not running"
		} else if !status.Healthy {
			status.Error = "local vlm server is running but not healthy"
		} else {
			status.Error = ""
		}
		writeLocalVLMJSON(w, status)
	})
	mux.HandleFunc("/stop", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		stopOnce.Do(func() { close(stopCh) })
		<-done
		stateMu.RLock()
		result := stopResult
		stateMu.RUnlock()
		writeLocalVLMJSON(w, localVLMSupervisorStopResponse{Result: result})
	})
	server := &http.Server{Handler: mux}
	serveDone := make(chan struct{})
	go func() {
		defer close(serveDone)
		_ = server.Serve(listener)
	}()
	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	defer signal.Stop(sigCh)
	leaseCtx := context.Background()
	if contextual, ok := reservation.(LocalVLMReservationContext); ok {
		if ctx := contextual.Context(); ctx != nil {
			leaseCtx = ctx
		}
	}
	var exitReason string
	select {
	case <-stopCh:
	case err := <-childDone:
		if err != nil {
			exitReason = fmt.Sprintf("local vlm server exited: %v", err)
		} else {
			exitReason = "local vlm server exited"
		}
	case <-leaseCtx.Done():
		exitReason = "local vlm capacity reservation lost"
	case sig := <-sigCh:
		exitReason = fmt.Sprintf("local vlm supervisor received %s", sig)
	}
	wasRunning := state.PID > 0 && processAlive(state.PID)
	if wasRunning {
		terminateLocalVLMChild(state.PID, sleep)
	}
	releaseLease()
	manager.removeState()
	stateMu.Lock()
	stopResult = LocalVLMStopResult{Stopped: wasRunning, WasRunning: wasRunning, PID: state.PID}
	if !wasRunning {
		stopResult.PID = 0
	}
	stateMu.Unlock()
	close(done)
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	_ = server.Shutdown(shutdownCtx)
	cancel()
	<-serveDone
	_ = os.Remove(socketPath)
	if exitReason != "" {
		return fmt.Errorf("%s", exitReason)
	}
	return nil
}

func terminateLocalVLMChild(pid int, sleep func(time.Duration)) {
	if pid <= 0 || !processAlive(pid) {
		return
	}
	_ = terminateLocalVLMProcess(pid, false)
	deadline := time.Now().Add(localVLMStopWait)
	for processAlive(pid) && time.Now().Before(deadline) {
		sleep(localVLMStopPollInterval)
	}
	if !processAlive(pid) {
		return
	}
	_ = terminateLocalVLMProcess(pid, true)
	forceDeadline := time.Now().Add(2 * time.Second)
	for processAlive(pid) && time.Now().Before(forceDeadline) {
		sleep(localVLMStopPollInterval)
	}
}

func writeLocalVLMJSON(w http.ResponseWriter, value any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(value)
}
