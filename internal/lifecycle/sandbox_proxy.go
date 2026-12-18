package lifecycle

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

// HostLifecycleBaseEnv is the workspace-sandbox API base made available to a
// Vrooli-aware process. It is a bootstrap transport for the narrow host
// lifecycle proxy, not a target scenario endpoint: target ports continue to
// be resolved by the host-side Vrooli CLI and its runtime registry.
const HostLifecycleBaseEnv = "VROOLI_HOST_LIFECYCLE_BASE"

// HostLifecycleSocketEnv is injected by workspace-sandbox for a tracked
// process. The socket has a fixed in-sandbox path and conveys peer identity
// through the kernel rather than request fields or shared TCP headers.
const HostLifecycleSocketEnv = "VROOLI_HOST_LIFECYCLE_SOCKET"

type ScenarioRequest struct {
	Action               string `json:"action"`
	Name                 string `json:"name"`
	PortName             string `json:"port_name,omitempty"`
	BestEffort           bool   `json:"best_effort,omitempty"`
	CleanStale           bool   `json:"clean_stale,omitempty"`
	DemandManaged        bool   `json:"demand_managed,omitempty"`
	AcceptCredentialLoss bool   `json:"accept_credential_loss,omitempty"`
	CustomPath           string `json:"custom_path,omitempty"`
}

type ScenarioResponse struct {
	Success  bool   `json:"success"`
	Action   string `json:"action"`
	Name     string `json:"name"`
	ExitCode int    `json:"exit_code"`
	Stdout   string `json:"stdout,omitempty"`
	Stderr   string `json:"stderr,omitempty"`
	Error    string `json:"error,omitempty"`
}

// CLIRefreshRequest names one manager-declared CLI and the executable that
// requested a refresh. The host revalidates that executable against the
// canonical install target before it can build anything.
type CLIRefreshRequest struct {
	Kind              string `json:"kind"`
	Name              string `json:"name"`
	RunningExecutable string `json:"running_executable"`
	Receipt           bool   `json:"receipt,omitempty"`
}

// CLIRefreshResponse is the bounded result of a host-owned CLI refresh.
type CLIRefreshResponse struct {
	Success  bool   `json:"success"`
	ExitCode int    `json:"exit_code"`
	Stdout   string `json:"stdout,omitempty"`
	Stderr   string `json:"stderr,omitempty"`
	Error    string `json:"error,omitempty"`
}

func InSandbox() bool {
	return strings.TrimSpace(os.Getenv("VROOLI_SANDBOX_MERGED")) != ""
}

func RunScenario(ctx context.Context, req ScenarioRequest) (ScenarioResponse, error) {
	if strings.TrimSpace(os.Getenv(HostLifecycleSocketEnv)) != "" {
		if req.Action != "start" || req.PortName != "" || req.BestEffort || req.CleanStale || req.DemandManaged || req.AcceptCredentialLoss || req.CustomPath != "" {
			return ScenarioResponse{}, fmt.Errorf("private sandbox lifecycle control accepts only a scenario start intent")
		}
		if err := RunDisposableScenarioIntent(ctx, req.Name); err != nil {
			return ScenarioResponse{}, err
		}
		return ScenarioResponse{Success: false, Action: req.Action, Name: req.Name, Error: "start intent was recorded; contained scenario launch remains unavailable"}, fmt.Errorf("contained scenario launch remains unavailable")
	}
	baseURL, err := workspaceSandboxBaseURL()
	if err != nil {
		return ScenarioResponse{}, err
	}
	payload, err := json.Marshal(req)
	if err != nil {
		return ScenarioResponse{}, err
	}
	endpoint := baseURL + "/api/v1/host/vrooli/scenario"
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(payload))
	if err != nil {
		return ScenarioResponse{}, err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(httpReq)
	if err != nil {
		return ScenarioResponse{}, fmt.Errorf("call workspace-sandbox host lifecycle proxy: %w", err)
	}
	defer resp.Body.Close()
	var out ScenarioResponse
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return ScenarioResponse{}, fmt.Errorf("decode workspace-sandbox host lifecycle response: %w", err)
	}
	if resp.StatusCode >= 400 || !out.Success {
		msg := strings.TrimSpace(out.Error)
		if msg == "" {
			msg = strings.TrimSpace(out.Stderr)
		}
		if msg == "" {
			msg = fmt.Sprintf("host lifecycle proxy exited with status %d", out.ExitCode)
		}
		return out, fmt.Errorf("%s", msg)
	}
	return out, nil
}

// RunDisposableScenarioIntent records a sandbox-derived, fail-closed start
// intent. It cannot choose a sandbox, source path, variant or host command.
func RunDisposableScenarioIntent(ctx context.Context, scenario string) error {
	socket := strings.TrimSpace(os.Getenv(HostLifecycleSocketEnv))
	if socket != "/tmp/vrooli-lifecycle-control.sock" {
		return fmt.Errorf("sandbox lifecycle control socket is unavailable")
	}
	return runDisposableScenarioIntentAt(ctx, scenario, socket)
}

func runDisposableScenarioIntentAt(ctx context.Context, scenario, socket string) error {
	if !filepath.IsAbs(socket) {
		return fmt.Errorf("sandbox lifecycle control socket path must be absolute")
	}
	payload, err := json.Marshal(struct {
		Scenario string `json:"scenario"`
	}{Scenario: scenario})
	if err != nil {
		return err
	}
	transport := &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "unix", socket)
	}}
	defer transport.CloseIdleConnections()
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://lifecycle/v1/disposable-scenario-intents", bytes.NewReader(payload))
	if err != nil {
		return err
	}
	request.Header.Set("Content-Type", "application/json")
	response, err := (&http.Client{Transport: transport}).Do(request)
	if err != nil {
		return fmt.Errorf("call private workspace-sandbox lifecycle control: %w", err)
	}
	defer response.Body.Close()
	var result struct {
		Error string `json:"error"`
	}
	if err := json.NewDecoder(response.Body).Decode(&result); err != nil {
		return fmt.Errorf("decode private lifecycle control response: %w", err)
	}
	if response.StatusCode != http.StatusServiceUnavailable || !strings.Contains(result.Error, "intent was recorded but no host process was started") {
		return fmt.Errorf("sandbox lifecycle start remains unavailable: %s", strings.TrimSpace(result.Error))
	}
	return nil
}

// RunCLIRefresh delegates a stale CLI refresh to the host. Protected sandboxes
// mount the host artifact state read-only, so compilation and capacity
// admission must stay on the host-owned cli-refresh path.
func RunCLIRefresh(ctx context.Context, req CLIRefreshRequest) (CLIRefreshResponse, error) {
	baseURL, err := workspaceSandboxBaseURL()
	if err != nil {
		return CLIRefreshResponse{}, err
	}
	payload, err := json.Marshal(req)
	if err != nil {
		return CLIRefreshResponse{}, err
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, baseURL+"/api/v1/host/vrooli/cli-refresh", bytes.NewReader(payload))
	if err != nil {
		return CLIRefreshResponse{}, err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(httpReq)
	if err != nil {
		return CLIRefreshResponse{}, fmt.Errorf("call workspace-sandbox host CLI refresh proxy: %w", err)
	}
	defer resp.Body.Close()
	var out CLIRefreshResponse
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return CLIRefreshResponse{}, fmt.Errorf("decode workspace-sandbox host CLI refresh response: %w", err)
	}
	if resp.StatusCode >= 400 || !out.Success {
		msg := strings.TrimSpace(out.Error)
		if msg == "" {
			msg = strings.TrimSpace(out.Stderr)
		}
		if msg == "" {
			msg = fmt.Sprintf("host CLI refresh exited with status %d", out.ExitCode)
		}
		return out, fmt.Errorf("%s", msg)
	}
	return out, nil
}

func StartOptionsRequest(action, name string, opts StartOptions) ScenarioRequest {
	return ScenarioRequest{
		Action:               action,
		Name:                 name,
		BestEffort:           opts.BestEffort,
		CleanStale:           opts.CleanStale,
		DemandManaged:        opts.DemandManaged,
		AcceptCredentialLoss: opts.AcceptCredentialLoss,
		CustomPath:           opts.CustomPath,
	}
}

func workspaceSandboxBaseURL() (string, error) {
	raw := strings.TrimSpace(os.Getenv(HostLifecycleBaseEnv))
	if raw == "" {
		return "", fmt.Errorf("sandbox host lifecycle transport is unavailable: %s is not set", HostLifecycleBaseEnv)
	}
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return "", fmt.Errorf("sandbox host lifecycle transport is invalid: %s=%q", HostLifecycleBaseEnv, raw)
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return "", fmt.Errorf("sandbox host lifecycle transport must use http or https: %s=%q", HostLifecycleBaseEnv, raw)
	}
	return strings.TrimRight(raw, "/"), nil
}
