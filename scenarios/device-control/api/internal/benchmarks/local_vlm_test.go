package benchmarks

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

const (
	testLocalVLMHelperEnv   = "TEST_LOCAL_VLM_HELPER"
	testLocalVLMGPUFREEEnv  = "TEST_LOCAL_VLM_GPU_FREE_MIB"
	testLocalVLMDenyEnv     = "TEST_LOCAL_VLM_DENY"
	testLocalVLMEventLogEnv = "TEST_LOCAL_VLM_EVENT_LOG"
)

func testLocalVLMArtifacts(t *testing.T) (string, string) {
	t.Helper()
	root := t.TempDir()
	libDir := filepath.Join(root, "lib")
	require.NoError(t, os.MkdirAll(filepath.Join(libDir, "cuda_v13"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(libDir, "cuda_v13", "libggml-cuda.so"), []byte("fake"), 0o644))
	script := "#!/bin/sh\nexec sleep 60\n"
	require.NoError(t, os.WriteFile(filepath.Join(libDir, "llama-server"), []byte(script), 0o755))
	model := filepath.Join(root, "model.gguf")
	require.NoError(t, os.WriteFile(model, []byte("fake"), 0o644))
	return libDir, model
}

func testLocalVLMHealthServer(t *testing.T, healthy *atomic.Bool) (int, string) {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/health" || !healthy.Load() {
			http.Error(w, "unhealthy", http.StatusServiceUnavailable)
			return
		}
		_, _ = w.Write([]byte(`{"status":"ok"}`))
	}))
	t.Cleanup(server.Close)
	parsed, err := url.Parse(server.URL)
	require.NoError(t, err)
	port, err := strconv.Atoi(parsed.Port())
	require.NoError(t, err)
	return port, server.URL
}

func testLocalVLMHelperCommand(extraEnv map[string]string) func(LocalVLMSupervisorConfig) (*exec.Cmd, error) {
	return func(LocalVLMSupervisorConfig) (*exec.Cmd, error) {
		command := exec.CommandContext(context.Background(), os.Args[0], "-test.run=^TestLocalVLMSupervisorHelperProcess$")
		env := append([]string{}, os.Environ()...)
		env = append(env, testLocalVLMHelperEnv+"=1")
		for key, value := range extraEnv {
			env = append(env, key+"="+value)
		}
		command.Env = env
		return command, nil
	}
}

func newTestLocalVLMManager(t *testing.T, extraEnv map[string]string) *LocalVLMManager {
	t.Helper()
	return &LocalVLMManager{
		StateDir:          t.TempDir(),
		SupervisorCommand: testLocalVLMHelperCommand(extraEnv),
		Sleep:             func(time.Duration) { time.Sleep(10 * time.Millisecond) },
	}
}

type testSupervisorReservation struct {
	claimID    string
	amount     int64
	gpu        string
	eventLog   string
	releaseErr error
}

func (r *testSupervisorReservation) ClaimID() string    { return r.claimID }
func (r *testSupervisorReservation) AmountBytes() int64 { return r.amount }
func (r *testSupervisorReservation) GPU() string        { return r.gpu }
func (r *testSupervisorReservation) Release(context.Context) error {
	testAppendSupervisorEvent(r.eventLog, "release "+r.claimID)
	return r.releaseErr
}

type testSupervisorArbiter struct {
	deny     bool
	eventLog string
}

func (a *testSupervisorArbiter) AdmitLocalVLM(_ context.Context, request LocalVLMReservationRequest) (LocalVLMReservation, error) {
	testAppendSupervisorEvent(a.eventLog, fmt.Sprintf("admit port=%d min_free_mib=%d model=%s", request.Port, request.MinFreeMiB, request.ModelBlob))
	if a.deny {
		return nil, fmt.Errorf("shared capacity refused local vlm VRAM reservation: deny: insufficient vram")
	}
	claimID := fmt.Sprintf("claim-%d", request.Port)
	return &testSupervisorReservation{
		claimID: claimID, amount: int64(request.MinFreeMiB) * 1024 * 1024,
		gpu: "GPU-test", eventLog: a.eventLog,
	}, nil
}

func testAppendSupervisorEvent(path, line string) {
	if strings.TrimSpace(path) == "" {
		return
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return
	}
	defer file.Close()
	_, _ = fmt.Fprintln(file, line)
}

func testSupervisorEvents(path string) []string {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var lines []string
	for _, line := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
		if strings.TrimSpace(line) != "" {
			lines = append(lines, strings.TrimSpace(line))
		}
	}
	return lines
}

func TestLocalVLMSupervisorHelperProcess(t *testing.T) {
	if os.Getenv(testLocalVLMHelperEnv) != "1" {
		return
	}
	var cfg LocalVLMSupervisorConfig
	if err := json.Unmarshal([]byte(os.Getenv(LocalVLMSupervisorConfigEnv)), &cfg); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	free := 8192
	if raw := os.Getenv(testLocalVLMGPUFREEEnv); raw != "" {
		if parsed, err := strconv.Atoi(raw); err == nil {
			free = parsed
		}
	}
	deps := LocalVLMSupervisorDeps{
		GPUFreeMiB: func(context.Context) (int, error) { return free, nil },
		CheckPort:  func(int) error { return nil },
		Sleep:      func(time.Duration) { time.Sleep(10 * time.Millisecond) },
		Arbiter: &testSupervisorArbiter{
			deny: os.Getenv(testLocalVLMDenyEnv) == "1", eventLog: os.Getenv(testLocalVLMEventLogEnv),
		},
	}
	if err := RunLocalVLMSupervisor(cfg, deps); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	os.Exit(0)
}

func TestLocalVLMManagerStartStatusStop(t *testing.T) {
	healthy := &atomic.Bool{}
	healthy.Store(true)
	port, endpoint := testLocalVLMHealthServer(t, healthy)
	libDir, model := testLocalVLMArtifacts(t)
	manager := newTestLocalVLMManager(t, map[string]string{testLocalVLMGPUFREEEnv: "8192"})
	status, err := manager.Start(context.Background(), LocalVLMStartRequest{
		Port: port, LibDir: libDir, ModelBlob: model, MinFreeGPUMiB: 4600, ContextSize: 4096, TimeoutMS: 3000,
	})
	require.NoError(t, err)
	require.True(t, status.Running)
	require.True(t, status.Healthy)
	require.Greater(t, status.PID, 0)
	require.Greater(t, status.SupervisorPID, 0)
	require.Equal(t, "openai", status.Backend)
	require.Equal(t, "qwen3.5:4b", status.ModelAlias)
	require.Equal(t, 4096, status.ContextSize)
	require.Equal(t, endpoint, status.Endpoint)
	require.Equal(t, 8192, status.FreeGPUMiB)
	require.Equal(t, "claim-"+strconv.Itoa(port), status.CapacityClaimID)
	require.Equal(t, int64(4600)*1024*1024, status.CapacityClaimBytes)
	require.Equal(t, "GPU-test", status.CapacityGPU)

	got := manager.Status(context.Background())
	require.True(t, got.Running)
	require.True(t, got.Healthy)
	require.Equal(t, status.PID, got.PID)
	require.Equal(t, status.SupervisorPID, got.SupervisorPID)
	require.Equal(t, 4096, got.ContextSize)

	// Starting again while healthy is idempotent.
	again, err := manager.Start(context.Background(), LocalVLMStartRequest{Port: port, LibDir: libDir, ModelBlob: model, MinFreeGPUMiB: 4600, TimeoutMS: 3000})
	require.NoError(t, err)
	require.Equal(t, status.PID, again.PID)
	require.Equal(t, status.SupervisorPID, again.SupervisorPID)

	healthy.Store(false)
	unhealthy := manager.Status(context.Background())
	require.True(t, unhealthy.Running)
	require.False(t, unhealthy.Healthy)
	require.Contains(t, unhealthy.Error, "not healthy")
	_, err = manager.Start(context.Background(), LocalVLMStartRequest{Port: port, LibDir: libDir, ModelBlob: model, MinFreeGPUMiB: 4600, TimeoutMS: 3000})
	require.ErrorContains(t, err, "running but not healthy")

	stopped, err := manager.Stop(context.Background())
	require.NoError(t, err)
	require.True(t, stopped.Stopped)
	require.True(t, stopped.WasRunning)
	require.Equal(t, status.PID, stopped.PID)
	after := manager.Status(context.Background())
	require.False(t, after.Running)
	require.False(t, after.Healthy)
	_, err = os.Stat(manager.statePath())
	require.ErrorIs(t, err, os.ErrNotExist)
	require.False(t, processAlive(status.SupervisorPID))
}

func TestLocalVLMManagerPreflightAndArtifactValidation(t *testing.T) {
	libDir, model := testLocalVLMArtifacts(t)
	manager := newTestLocalVLMManager(t, map[string]string{testLocalVLMGPUFREEEnv: "1024"})
	_, err := manager.Start(context.Background(), LocalVLMStartRequest{
		Port: 11555, LibDir: libDir, ModelBlob: model, MinFreeGPUMiB: 4600, TimeoutMS: 3000,
	})
	require.ErrorContains(t, err, "insufficient free GPU memory")
	_, err = manager.Start(context.Background(), LocalVLMStartRequest{Port: 0})
	// Port 0 defaults to 11555; invalid options still fail closed.
	require.Error(t, err)
	_, err = manager.Start(context.Background(), LocalVLMStartRequest{Port: 70000})
	require.ErrorContains(t, err, "port must be between 1 and 65535")
	_, err = manager.Start(context.Background(), LocalVLMStartRequest{Port: 11555, TimeoutMS: 100})
	require.ErrorContains(t, err, "timeout_ms must be between 1000 and 300000")
	_, err = manager.Start(context.Background(), LocalVLMStartRequest{Port: 11555, LibDir: t.TempDir(), ModelBlob: model, MinFreeGPUMiB: 0})
	require.ErrorContains(t, err, "llama-server binary not found")
	// Missing artifacts and missing GPU probe fail closed with clear reasons.
	missing := &LocalVLMManager{StateDir: t.TempDir(), HomeDir: t.TempDir()}
	_, err = missing.Start(context.Background(), LocalVLMStartRequest{Port: 11555, MinFreeGPUMiB: 0})
	require.ErrorContains(t, err, "no installed Ollama llama-server")
}

func TestLocalVLMManagerSupervisorHoldsAndReleasesCapacityReservation(t *testing.T) {
	healthy := &atomic.Bool{}
	healthy.Store(true)
	port, _ := testLocalVLMHealthServer(t, healthy)
	libDir, model := testLocalVLMArtifacts(t)
	eventLog := filepath.Join(t.TempDir(), "events.log")
	manager := newTestLocalVLMManager(t, map[string]string{
		testLocalVLMGPUFREEEnv: "8192", testLocalVLMEventLogEnv: eventLog,
	})
	status, err := manager.Start(context.Background(), LocalVLMStartRequest{
		Port: port, LibDir: libDir, ModelBlob: model, MinFreeGPUMiB: 4600, ContextSize: 4096, TimeoutMS: 3000,
	})
	require.NoError(t, err)
	events := testSupervisorEvents(eventLog)
	require.Len(t, events, 1)
	require.Contains(t, events[0], fmt.Sprintf("admit port=%d min_free_mib=4600", port))
	require.Equal(t, "claim-"+strconv.Itoa(port), status.CapacityClaimID)
	require.Equal(t, int64(4600)*1024*1024, status.CapacityClaimBytes)
	require.Equal(t, "GPU-test", status.CapacityGPU)
	require.Equal(t, status.CapacityClaimID, manager.Status(context.Background()).CapacityClaimID)

	again, err := manager.Start(context.Background(), LocalVLMStartRequest{
		Port: port, LibDir: libDir, ModelBlob: model, MinFreeGPUMiB: 4600, TimeoutMS: 3000,
	})
	require.NoError(t, err)
	require.Equal(t, status.PID, again.PID)
	require.Len(t, testSupervisorEvents(eventLog), 1, "an already-supervised reservation is reused for an idempotent start")

	stopped, err := manager.Stop(context.Background())
	require.NoError(t, err)
	require.True(t, stopped.Stopped)
	events = testSupervisorEvents(eventLog)
	require.Len(t, events, 2)
	require.Equal(t, "release claim-"+strconv.Itoa(port), events[1])
	require.Empty(t, manager.Status(context.Background()).CapacityClaimID)
	// Idempotent stop does not release the same reservation again.
	_, err = manager.Stop(context.Background())
	require.NoError(t, err)
	require.Len(t, testSupervisorEvents(eventLog), 2)
}

func TestLocalVLMManagerCapacityDenialPreventsStartAndFailedStartReleases(t *testing.T) {
	libDir, model := testLocalVLMArtifacts(t)
	denyLog := filepath.Join(t.TempDir(), "deny.log")
	denied := newTestLocalVLMManager(t, map[string]string{
		testLocalVLMGPUFREEEnv: "8192", testLocalVLMDenyEnv: "1", testLocalVLMEventLogEnv: denyLog,
	})
	_, err := denied.Start(context.Background(), LocalVLMStartRequest{Port: 11555, LibDir: libDir, ModelBlob: model, MinFreeGPUMiB: 4600, TimeoutMS: 1000})
	require.ErrorContains(t, err, "shared capacity refused")
	_, statErr := os.Stat(denied.statePath())
	require.ErrorIs(t, statErr, os.ErrNotExist)

	// A process that exits before health must release its reservation.
	root := t.TempDir()
	exitLib := filepath.Join(root, "lib")
	require.NoError(t, os.MkdirAll(filepath.Join(exitLib, "cuda_v13"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(exitLib, "cuda_v13", "libggml-cuda.so"), []byte("fake"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(exitLib, "llama-server"), []byte("#!/bin/sh\nexit 1\n"), 0o755))
	eventLog := filepath.Join(t.TempDir(), "events.log")
	failing := newTestLocalVLMManager(t, map[string]string{
		testLocalVLMGPUFREEEnv: "8192", testLocalVLMEventLogEnv: eventLog,
	})
	_, err = failing.Start(context.Background(), LocalVLMStartRequest{Port: 11555, LibDir: exitLib, ModelBlob: model, MinFreeGPUMiB: 4600, TimeoutMS: 2000})
	require.ErrorContains(t, err, "exited before becoming healthy")
	events := testSupervisorEvents(eventLog)
	require.Contains(t, events, "admit port=11555 min_free_mib=4600 model="+model)
	require.Contains(t, events, "release claim-11555")
	_, statErr = os.Stat(failing.statePath())
	require.ErrorIs(t, statErr, os.ErrNotExist)
}

func TestLocalVLMManagerReattachesAfterAPIRestart(t *testing.T) {
	healthy := &atomic.Bool{}
	healthy.Store(true)
	port, _ := testLocalVLMHealthServer(t, healthy)
	libDir, model := testLocalVLMArtifacts(t)
	eventLog := filepath.Join(t.TempDir(), "events.log")
	first := newTestLocalVLMManager(t, map[string]string{
		testLocalVLMGPUFREEEnv: "8192", testLocalVLMEventLogEnv: eventLog,
	})
	status, err := first.Start(context.Background(), LocalVLMStartRequest{
		Port: port, LibDir: libDir, ModelBlob: model, MinFreeGPUMiB: 4600, TimeoutMS: 3000,
	})
	require.NoError(t, err)
	require.True(t, processAlive(status.SupervisorPID))
	require.True(t, processAlive(status.PID))
	require.Len(t, testSupervisorEvents(eventLog), 1)

	// Simulate an API crash/restart: a fresh manager sees only durable state
	// and must reattach through the supervisor socket without re-admitting.
	restarted := &LocalVLMManager{StateDir: first.StateDir}
	reattached := restarted.Status(context.Background())
	require.True(t, reattached.Running)
	require.True(t, reattached.Healthy)
	require.Equal(t, status.PID, reattached.PID)
	require.Equal(t, status.SupervisorPID, reattached.SupervisorPID)
	require.Equal(t, status.CapacityClaimID, reattached.CapacityClaimID)
	require.Equal(t, status.CapacityClaimBytes, reattached.CapacityClaimBytes)

	again, err := restarted.Start(context.Background(), LocalVLMStartRequest{
		Port: port, LibDir: libDir, ModelBlob: model, MinFreeGPUMiB: 4600, TimeoutMS: 3000,
	})
	require.NoError(t, err)
	require.Equal(t, status.PID, again.PID)
	require.Equal(t, status.SupervisorPID, again.SupervisorPID)
	require.Len(t, testSupervisorEvents(eventLog), 1, "restart reuses the surviving supervisor reservation")

	stopped, err := restarted.Stop(context.Background())
	require.NoError(t, err)
	require.True(t, stopped.Stopped)
	require.True(t, stopped.WasRunning)
	require.Equal(t, status.PID, stopped.PID)
	require.False(t, processAlive(status.SupervisorPID))
	require.False(t, processAlive(status.PID))
	require.Equal(t, []string{
		testSupervisorEvents(eventLog)[0],
		"release " + status.CapacityClaimID,
	}, testSupervisorEvents(eventLog))
	require.False(t, restarted.Status(context.Background()).Running)
}

func TestLocalVLMManagerStopFallsBackToSupervisorProcessGroup(t *testing.T) {
	healthy := &atomic.Bool{}
	healthy.Store(true)
	port, _ := testLocalVLMHealthServer(t, healthy)
	libDir, model := testLocalVLMArtifacts(t)
	manager := newTestLocalVLMManager(t, map[string]string{testLocalVLMGPUFREEEnv: "8192"})
	status, err := manager.Start(context.Background(), LocalVLMStartRequest{
		Port: port, LibDir: libDir, ModelBlob: model, MinFreeGPUMiB: 4600, ContextSize: 4096, TimeoutMS: 3000,
	})
	require.NoError(t, err)
	require.NoError(t, os.Remove(localVLMSupervisorSocketPath(manager.StateDir)))

	stopped, err := manager.Stop(context.Background())
	require.NoError(t, err)
	require.True(t, stopped.Stopped)
	require.True(t, stopped.WasRunning)
	require.Equal(t, status.PID, stopped.PID)
	require.False(t, processAlive(status.SupervisorPID))
	require.False(t, processAlive(status.PID))
	_, statErr := os.Stat(manager.statePath())
	require.ErrorIs(t, statErr, os.ErrNotExist)
}

func TestLocalVLMContextSizeValidationAndDefaultStatus(t *testing.T) {
	manager := &LocalVLMManager{StateDir: t.TempDir()}
	status := manager.Status(context.Background())
	require.Equal(t, defaultLocalVLMContextSize, status.ContextSize)

	_, err := manager.Start(context.Background(), LocalVLMStartRequest{ContextSize: 100})
	require.ErrorContains(t, err, "local vlm context_size must be between 512 and 32768")
	_, err = manager.Start(context.Background(), LocalVLMStartRequest{ContextSize: 40000})
	require.ErrorContains(t, err, "local vlm context_size must be between 512 and 32768")
}
