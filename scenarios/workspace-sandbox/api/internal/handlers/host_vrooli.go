package handlers

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"workspace-sandbox/internal/process"
)

var hostScenarioNamePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)

type hostVrooliScenarioRequest struct {
	Action               string `json:"action"`
	Name                 string `json:"name"`
	PortName             string `json:"port_name,omitempty"`
	BestEffort           bool   `json:"best_effort,omitempty"`
	CleanStale           bool   `json:"clean_stale,omitempty"`
	DemandManaged        bool   `json:"demand_managed,omitempty"`
	AcceptCredentialLoss bool   `json:"accept_credential_loss,omitempty"`
	CustomPath           string `json:"custom_path,omitempty"`
}

type hostVrooliScenarioResponse struct {
	Success  bool   `json:"success"`
	Action   string `json:"action"`
	Name     string `json:"name"`
	ExitCode int    `json:"exit_code"`
	Stdout   string `json:"stdout,omitempty"`
	Stderr   string `json:"stderr,omitempty"`
	Error    string `json:"error,omitempty"`
}

type hostVrooliCLIRefreshRequest struct {
	Kind              string `json:"kind"`
	Name              string `json:"name"`
	RunningExecutable string `json:"running_executable"`
	Receipt           bool   `json:"receipt,omitempty"`
}

type hostVrooliCLIRefreshResponse struct {
	Success  bool   `json:"success"`
	ExitCode int    `json:"exit_code"`
	Stdout   string `json:"stdout,omitempty"`
	Stderr   string `json:"stderr,omitempty"`
	Error    string `json:"error,omitempty"`
}

// HostVrooliScenario runs a narrow set of host-side Vrooli scenario lifecycle
// commands for sandboxed agents. It is intentionally not a generic host exec
// endpoint: the only accepted operations are start, restart, stop, and the
// read-only port lookup used by scenario CLIs.
func (h *Handlers) HostVrooliScenario(w http.ResponseWriter, r *http.Request) {
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	var req hostVrooliScenarioRequest
	if err := decoder.Decode(&req); err != nil {
		writeHostJSON(w, http.StatusBadRequest, hostVrooliScenarioResponse{Success: false, Error: "invalid JSON request: " + err.Error()})
		return
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		writeHostJSON(w, http.StatusBadRequest, hostVrooliScenarioResponse{Success: false, Error: "request must contain exactly one JSON object"})
		return
	}
	if err := validateHostVrooliScenarioRequest(req); err != nil {
		writeHostJSON(w, http.StatusBadRequest, hostVrooliScenarioResponse{Success: false, Action: req.Action, Name: req.Name, Error: err.Error()})
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Minute)
	defer cancel()

	args := []string{"scenario", req.Action, req.Name}
	if req.Action == "port" && req.PortName != "" {
		args = append(args, req.PortName)
	}
	if req.CustomPath != "" {
		args = append(args, "--path", req.CustomPath)
	}
	if req.BestEffort {
		args = append(args, "--best-effort")
	}
	if req.CleanStale {
		args = append(args, "--clean-stale")
	}
	if req.DemandManaged {
		args = append(args, "--demand-managed")
	}
	if req.AcceptCredentialLoss {
		args = append(args, "--accept-credential-loss")
	}

	result, err := process.Run(ctx, h.Starter, process.StartOpts{
		Path:        "vrooli",
		Args:        args,
		Dir:         hostLifecycleDir(),
		Env:         hostLifecycleEnv(os.Environ()),
		SysProcAttr: process.NewProcessGroupSysProcAttr(),
	})
	resp := hostVrooliScenarioResponse{
		Success:  err == nil && result.Exit.ExitCode == 0,
		Action:   req.Action,
		Name:     req.Name,
		ExitCode: result.Exit.ExitCode,
		Stdout:   string(result.Stdout),
		Stderr:   string(result.Stderr),
	}
	if err != nil {
		resp.Error = err.Error()
	}
	status := http.StatusOK
	if !resp.Success {
		status = http.StatusBadGateway
	}
	writeHostJSON(w, status, resp)
}

// HostVrooliCLIRefresh runs the existing root-owned cli-refresh command. It
// accepts only a declared CLI identity and its claimed executable path; the
// root manager remains responsible for canonical-target validation and the
// installer retains shared capacity admission.
func (h *Handlers) HostVrooliCLIRefresh(w http.ResponseWriter, r *http.Request) {
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	var req hostVrooliCLIRefreshRequest
	if err := decoder.Decode(&req); err != nil {
		writeHostCLIRefreshJSON(w, http.StatusBadRequest, hostVrooliCLIRefreshResponse{Error: "invalid JSON request: " + err.Error()})
		return
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		writeHostCLIRefreshJSON(w, http.StatusBadRequest, hostVrooliCLIRefreshResponse{Error: "request must contain exactly one JSON object"})
		return
	}
	if err := validateHostVrooliCLIRefreshRequest(req); err != nil {
		writeHostCLIRefreshJSON(w, http.StatusBadRequest, hostVrooliCLIRefreshResponse{Error: err.Error()})
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Minute)
	defer cancel()
	args := []string{"cli-refresh", req.Kind, req.Name, req.RunningExecutable}
	if req.Receipt {
		args = append(args, "receipt-v1")
	}
	result, err := process.Run(ctx, h.Starter, process.StartOpts{
		Path:        "vrooli",
		Args:        args,
		Dir:         hostLifecycleDir(),
		Env:         hostLifecycleEnv(os.Environ()),
		SysProcAttr: process.NewProcessGroupSysProcAttr(),
	})
	resp := hostVrooliCLIRefreshResponse{
		Success:  err == nil && result.Exit.ExitCode == 0,
		ExitCode: result.Exit.ExitCode,
		Stdout:   string(result.Stdout),
		Stderr:   string(result.Stderr),
	}
	if err != nil {
		resp.Error = err.Error()
	}
	status := http.StatusOK
	if !resp.Success {
		status = http.StatusBadGateway
	}
	writeHostCLIRefreshJSON(w, status, resp)
}

func writeHostCLIRefreshJSON(w http.ResponseWriter, status int, resp hostVrooliCLIRefreshResponse) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(resp)
}

func validateHostVrooliCLIRefreshRequest(req hostVrooliCLIRefreshRequest) error {
	if req.Kind != "scenario" && req.Kind != "resource" {
		return fmt.Errorf("unsupported CLI kind %q", req.Kind)
	}
	if !hostScenarioNamePattern.MatchString(req.Name) {
		return fmt.Errorf("invalid CLI name %q", req.Name)
	}
	if !filepath.IsAbs(req.RunningExecutable) || filepath.Clean(req.RunningExecutable) != req.RunningExecutable || strings.ContainsRune(req.RunningExecutable, '\x00') {
		return fmt.Errorf("running executable must be a clean absolute path")
	}
	return nil
}

func writeHostJSON(w http.ResponseWriter, status int, resp hostVrooliScenarioResponse) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(resp)
}

func hostLifecycleDir() string {
	if root := strings.TrimSpace(os.Getenv("VROOLI_ROOT")); root != "" {
		return filepath.Clean(root)
	}
	return ""
}

func validateHostVrooliScenarioRequest(req hostVrooliScenarioRequest) error {
	switch req.Action {
	case "start", "restart", "stop", "port":
	default:
		return fmt.Errorf("unsupported action %q", req.Action)
	}
	if !hostScenarioNamePattern.MatchString(req.Name) {
		return fmt.Errorf("invalid scenario name %q", req.Name)
	}
	if req.CustomPath != "" && (req.Action == "start" || req.Action == "restart") {
		return fmt.Errorf("host lifecycle proxy cannot start mutable custom source; use canonical scenario source until a sandbox-contained lifecycle backend is available")
	}
	return nil
}

func hostLifecycleEnv(env []string) []string {
	out := make([]string, 0, len(env))
	blocked := map[string]struct{}{
		"VROOLI_SANDBOX_ID":            {},
		"VROOLI_SANDBOX_MERGED":        {},
		"VROOLI_SANDBOX_SCOPE":         {},
		"VROOLI_HOST_LIFECYCLE_SOCKET": {},
	}
	for _, item := range env {
		key, _, ok := strings.Cut(item, "=")
		if !ok {
			continue
		}
		if _, deny := blocked[key]; deny {
			continue
		}
		out = append(out, item)
	}
	return out
}
