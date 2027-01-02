package benchmarks

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"time"
)

func localVLMHTTPClient(socketPath string, timeout time.Duration) *http.Client {
	transport := &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			var dialer net.Dialer
			return dialer.DialContext(ctx, "unix", socketPath)
		},
	}
	return &http.Client{Transport: transport, Timeout: timeout}
}

func localVLMSupervisorRequest(ctx context.Context, socketPath, method, path string, timeout time.Duration, output any) error {
	if strings.TrimSpace(socketPath) == "" {
		return fmt.Errorf("local vlm supervisor socket path is empty")
	}
	request, err := http.NewRequestWithContext(ctx, method, "http://unix"+path, nil)
	if err != nil {
		return err
	}
	client := localVLMHTTPClient(socketPath, timeout)
	response, err := client.Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	body, err := io.ReadAll(io.LimitReader(response.Body, 1<<20))
	if err != nil {
		return err
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return fmt.Errorf("local vlm supervisor %s %s: %s: %s", method, path, response.Status, strings.TrimSpace(string(body)))
	}
	if err := json.Unmarshal(body, output); err != nil {
		return fmt.Errorf("decode local vlm supervisor response: %w", err)
	}
	return nil
}

func (m *LocalVLMManager) supervisorStatus(ctx context.Context, state LocalVLMStatus) (LocalVLMStatus, error) {
	socketPath := strings.TrimSpace(state.SocketPath)
	if socketPath == "" {
		socketPath = localVLMSupervisorSocketPath(m.StateDir)
	}
	var status LocalVLMStatus
	if err := localVLMSupervisorRequest(ctx, socketPath, http.MethodGet, "/status", 4*time.Second, &status); err != nil {
		return LocalVLMStatus{}, err
	}
	if strings.TrimSpace(status.SocketPath) == "" {
		status.SocketPath = socketPath
	}
	return status, nil
}

func (m *LocalVLMManager) supervisorStop(ctx context.Context, state LocalVLMStatus) (LocalVLMStopResult, error) {
	socketPath := strings.TrimSpace(state.SocketPath)
	if socketPath == "" {
		socketPath = localVLMSupervisorSocketPath(m.StateDir)
	}
	var response localVLMSupervisorStopResponse
	if err := localVLMSupervisorRequest(ctx, socketPath, http.MethodPost, "/stop", 15*time.Second, &response); err != nil {
		return LocalVLMStopResult{}, err
	}
	if strings.TrimSpace(response.Error) != "" {
		return response.Result, fmt.Errorf("%s", response.Error)
	}
	return response.Result, nil
}

func (m *LocalVLMManager) launchSupervisor(ctx context.Context, cfg LocalVLMSupervisorConfig) (LocalVLMStatus, error) {
	if err := os.MkdirAll(m.StateDir, 0o755); err != nil {
		return LocalVLMStatus{}, fmt.Errorf("create local vlm state dir: %w", err)
	}
	socketPath := localVLMSupervisorSocketPath(m.StateDir)
	_ = os.Remove(socketPath)
	var command *exec.Cmd
	var err error
	if m.SupervisorCommand != nil {
		command, err = m.SupervisorCommand(cfg)
	} else {
		executable, execErr := os.Executable()
		if execErr != nil {
			return LocalVLMStatus{}, fmt.Errorf("resolve local vlm supervisor executable: %w", execErr)
		}
		command = exec.CommandContext(context.Background(), executable)
	}
	if err != nil {
		return LocalVLMStatus{}, fmt.Errorf("build local vlm supervisor command: %w", err)
	}
	rawConfig, err := json.Marshal(cfg)
	if err != nil {
		return LocalVLMStatus{}, fmt.Errorf("encode local vlm supervisor config: %w", err)
	}
	baseEnv := command.Env
	if baseEnv == nil {
		baseEnv = os.Environ()
	}
	command.Env = append(append([]string{}, baseEnv...), LocalVLMSupervisorEnv+"=1", LocalVLMSupervisorConfigEnv+"="+string(rawConfig))
	configureProcessGroup(command)
	logPath := localVLMSupervisorLogPath(m.StateDir)
	logFile, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return LocalVLMStatus{}, fmt.Errorf("open local vlm supervisor log: %w", err)
	}
	command.Stdout, command.Stderr = logFile, logFile
	if err := command.Start(); err != nil {
		_ = logFile.Close()
		return LocalVLMStatus{}, fmt.Errorf("start local vlm supervisor: %w", err)
	}
	_ = logFile.Close()
	waitCh := make(chan error, 1)
	go func() { waitCh <- command.Wait() }()
	deadline := time.Now().Add(time.Duration(cfg.TimeoutMS+5000) * time.Millisecond)
	for {
		if state, found, loadErr := m.loadState(); loadErr == nil && found && state.SupervisorPID == command.Process.Pid && processAlive(state.SupervisorPID) && state.Healthy {
			if strings.TrimSpace(state.SocketPath) == "" {
				state.SocketPath = socketPath
			}
			return state, nil
		}
		select {
		case waitErr := <-waitCh:
			tail := localVLMLogTail(logPath)
			if waitErr != nil {
				return LocalVLMStatus{}, fmt.Errorf("local vlm supervisor exited before becoming healthy: %v: %s", waitErr, tail)
			}
			return LocalVLMStatus{}, fmt.Errorf("local vlm supervisor exited before becoming healthy: %s", tail)
		case <-ctx.Done():
			m.abortSupervisor(command.Process.Pid, waitCh)
			return LocalVLMStatus{}, ctx.Err()
		default:
		}
		if time.Now().After(deadline) {
			m.abortSupervisor(command.Process.Pid, waitCh)
			return LocalVLMStatus{}, fmt.Errorf("local vlm supervisor did not become healthy within %d ms: %s", cfg.TimeoutMS, localVLMLogTail(logPath))
		}
		m.sleep(50 * time.Millisecond)
	}
}

func (m *LocalVLMManager) abortSupervisor(pid int, waitCh <-chan error) {
	if pid <= 0 {
		return
	}
	_ = terminateLocalVLMProcess(pid, false)
	select {
	case <-waitCh:
		return
	case <-time.After(localVLMStopWait):
	}
	_ = terminateLocalVLMProcess(pid, true)
	select {
	case <-waitCh:
	case <-time.After(2 * time.Second):
	}
	_ = os.Remove(localVLMSupervisorSocketPath(m.StateDir))
	_ = os.Remove(m.statePath())
}
