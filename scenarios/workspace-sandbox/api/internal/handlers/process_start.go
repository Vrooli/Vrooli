package handlers

import (
	"encoding/json"
	"io"
	"net/http"
	"sync"

	"github.com/google/uuid"
	"github.com/gorilla/mux"

	"workspace-sandbox/internal/driver"
	driverexec "workspace-sandbox/internal/driver/exec"
	"workspace-sandbox/internal/process"
	"workspace-sandbox/internal/runtime"
	"workspace-sandbox/internal/types"
)

// process_start.go: the StartProcess endpoint for background processes,
// plus the small stdin-pipe helper it uses to wire request-body bytes
// into the running process.

// StartProcessRequest is the body for POST /sandboxes/{id}/processes.
type StartProcessRequest struct {
	Command        string             `json:"command"`
	Args           []string           `json:"args,omitempty"`
	AllowNetwork   *bool              `json:"allowNetwork,omitempty"` // nil inherits the profile; false explicitly denies network
	Env            map[string]string  `json:"env,omitempty"`
	WorkingDir     string             `json:"workingDir,omitempty"`
	SessionID      string             `json:"sessionId,omitempty"`
	WritableMounts []WritableMount    `json:"writableMounts,omitempty"`
	PolicyFiles    []types.PolicyFile `json:"policyFiles,omitempty"`
	Name           string             `json:"name,omitempty"` // Optional friendly name

	// WithStdin requests the driver create a stdin pipe wired to the
	// process. Callers can then stream input via POST /processes/{pid}/stdin
	// and signal EOF via POST /processes/{pid}/stdin?close=true.
	WithStdin bool `json:"withStdin,omitempty"`

	// IsolationLevel controls filesystem access.
	// "full" (default): maximum isolation, only /workspace accessible.
	// "vrooli-aware": can access Vrooli CLIs/configs; its network is unrestricted.
	IsolationLevel string `json:"isolationLevel,omitempty"`
	ExecutionMode  string `json:"executionMode,omitempty"`

	// Resource limits (0 = unlimited)
	// Note: TimeoutSec is not enforced for background processes; use manual kill.
	MemoryLimitMB int `json:"memoryLimitMB,omitempty"`
	CPUTimeSec    int `json:"cpuTimeSec,omitempty"`
	MaxProcesses  int `json:"maxProcesses,omitempty"`
	MaxOpenFiles  int `json:"maxOpenFiles,omitempty"`
}

// StartProcess starts a background process in a sandbox.
// [OT-P0-003] Bubblewrap Process Isolation
// [OT-P0-008] Process/Session Tracking
func (h *Handlers) StartProcess(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(mux.Vars(r)["id"])
	if err != nil {
		h.JSONError(w, "invalid sandbox ID", http.StatusBadRequest)
		return
	}

	var req StartProcessRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		h.JSONError(w, "invalid request body", http.StatusBadRequest)
		return
	}

	if req.Command == "" {
		h.JSONError(w, "command is required", http.StatusBadRequest)
		return
	}

	sb, release, err := h.Service.BeginProcess(r.Context(), id)
	if h.HandleDomainError(w, err) {
		return
	}
	defer release()

	if !types.CanRunProcess(sb.Status) {
		h.JSONError(w, "sandbox must be active to start processes", http.StatusConflict)
		return
	}
	if h.lifecycle != nil {
		release, gateErr := h.lifecycle.beginProcess(r.Context())
		if gateErr != nil {
			h.JSONError(w, gateErr.Error(), http.StatusConflict)
			return
		}
		defer release()
	}
	if err := h.validateExecutionMode(r.Context(), req.ExecutionMode); err != nil {
		h.HandleDomainError(w, err)
		return
	}

	// Protected-mode git allowlist enforcement. Mirrors Exec — agent
	// processes launched here would otherwise be able to bypass the
	// /exec allowlist by spawning git directly.
	if reason := runtime.EvaluateProtectedGitAllowlist(sb.Behavior.Protected, runtime.GitDenyMessages{
		Blocked: h.Behavior.Protected.GitDenyMessageTemplate,
		NoVerb:  h.Behavior.Protected.GitNoVerbMessageTemplate,
	}, req.Command, req.Args); reason != "" {
		writeJSONStatus(w, http.StatusForbidden, map[string]any{
			"error":   "git_verb_blocked",
			"verb":    firstArg(req.Args),
			"message": reason,
		})
		return
	}
	if decision := runtime.EvaluateVrooliCommandPolicy(req.Command, req.Args); !decision.Allowed {
		writeJSONStatus(w, http.StatusForbidden, map[string]any{
			"error":                decision.Code,
			"message":              decision.Reason,
			"suggestedAlternative": decision.SuggestedAlternative,
		})
		return
	}

	cfg := driverexec.DefaultBwrapConfig()
	driverexec.CaptureEnv().ApplyTo(&cfg)
	if req.WorkingDir != "" {
		cfg.WorkingDir = req.WorkingDir
	}
	for k, v := range req.Env {
		cfg.Env[k] = v
	}

	if err := h.applyIsolationProfile(sb, &cfg, req.IsolationLevel, req.AllowNetwork); err != nil {
		h.HandleDomainError(w, err)
		return
	}
	if h.LifecycleControlSocket != "" {
		if err := addLifecycleControlSocketBind(&cfg, h.LifecycleControlSocket); err != nil {
			writeJSONStatus(w, http.StatusServiceUnavailable, map[string]any{
				"error":   "private lifecycle control socket is unavailable",
				"reason":  "private_lifecycle_control_unavailable",
				"diagnostic_code": lifecycleBindFailureCode(err),
				"success": false,
			})
			return
		}
	}
	if err := addWritableMounts(&cfg, sb, req.WritableMounts); err != nil {
		h.JSONError(w, err.Error(), http.StatusBadRequest)
		return
	}
	if err := addPolicyFiles(&cfg, sb, req.PolicyFiles); err != nil {
		h.JSONError(w, err.Error(), http.StatusBadRequest)
		return
	}

	// Background processes ignore TimeoutSec — use manual kill.
	requestedLimits := driverexec.ResourceLimits{
		MemoryLimitMB: req.MemoryLimitMB,
		CPUTimeSec:    req.CPUTimeSec,
		MaxProcesses:  req.MaxProcesses,
		MaxOpenFiles:  req.MaxOpenFiles,
		TimeoutSec:    0,
	}
	cfg.ResourceLimits = runtime.ApplyResourceLimitDefaults(requestedLimits, h.Config.Execution)
	cfg.ResourceLimits.TimeoutSec = 0

	// Create pending log pair (stdout + stderr) BEFORE starting process.
	var pendingPair *process.PendingLogPair
	if h.ProcessLogger != nil {
		var logErr error
		pendingPair, logErr = h.ProcessLogger.CreatePendingLogPair(id)
		if logErr == nil {
			cfg.StdoutWriter = pendingPair.Stdout
			cfg.StderrWriter = pendingPair.Stderr
		}
	}

	var stdinWriter *processStdinPipe
	if req.WithStdin {
		stdinReader, sw := newStdinPipe()
		cfg.StdinReader = stdinReader
		stdinWriter = sw
	}

	// The tracker owns Wait and publishes exit state before this callback closes
	// the log pair. pid is set before its reaper starts.
	var pid int
	cfg.OnExit = func(exitCode, signal int, oomKilled bool) {
		info := process.ExitInfo{ExitCode: exitCode, Signal: signal, OOMKilled: oomKilled}
		if h.ProcessLogger != nil {
			_ = h.ProcessLogger.CloseLogPair(id, pid, info)
		}
	}

	d := h.Driver()
	level := d.RequiredContainment()
	handle, backendID, err := driverexec.StartProcessHandle(r.Context(), h.Starter, sb, level, cfg, req.Command, req.Args...)
	if err != nil {
		if pendingPair != nil {
			if abortErr := h.ProcessLogger.AbortPair(pendingPair); abortErr != nil {
				h.JSONError(w, abortErr.Error(), http.StatusInternalServerError)
				return
			}
		}
		if stdinWriter != nil {
			_ = stdinWriter.Close()
		}
		h.JSONError(w, err.Error(), http.StatusInternalServerError)
		return
	}
	pid = handle.PID()

	// The tracker owns the handle on success. Any earlier failure kills the
	// process group and still starts one Wait owner so the child is reaped.
	trackerOwnsHandle := false
	reaperStarted := false
	registered := false
	defer func() {
		if !registered {
			_ = driverexec.KillProcessGroup(pid)
			if !reaperStarted {
				if h.ProcessTracker != nil && trackerOwnsHandle {
					_ = h.ProcessTracker.StartReaper(id, pid, cfg.OnExit)
				} else {
					driverexec.ReapProcess(handle, cfg.OnExit)
				}
			}
		}
	}()

	// Effective containment: the backend that actually launched this process
	// plus the enforcements it provides on this host. Stamped on the tracked
	// process (for /processes) and echoed in the response so the launch's
	// provenance is truth, not inference.
	containmentInfo, _ := driver.GetContainmentInfo(r.Context(), h.Starter)
	effectiveContainment := driver.AdjustForLaunch(
		driver.EffectiveContainment(level, backendID, containmentInfo), cfg.AllowNetwork)

	var stdoutPath, stderrPath string
	if pendingPair != nil {
		var logErr error
		stdoutPath, stderrPath, logErr = h.ProcessLogger.FinalizePair(pendingPair, pid)
		if logErr != nil {
			h.JSONError(w, logErr.Error(), http.StatusInternalServerError)
			return
		}
	}

	var trackedProc *process.TrackedProcess
	if h.ProcessTracker != nil {
		displayName := req.Command
		if req.Name != "" {
			displayName = req.Name
		}
		var trackErr error
		trackedProc, trackErr = h.ProcessTracker.TrackHandle(id, handle, displayName, req.SessionID)
		if trackErr != nil {
			h.JSONError(w, trackErr.Error(), http.StatusInternalServerError)
			return
		}
		trackerOwnsHandle = true
		_ = h.ProcessTracker.SetContainment(id, pid, effectiveContainment)
		if stdinWriter != nil {
			if err := h.ProcessTracker.SetStdin(id, pid, stdinWriter); err != nil {
				h.JSONError(w, err.Error(), http.StatusInternalServerError)
				return
			}
		}
		if err := h.ProcessTracker.StartReaper(id, pid, cfg.OnExit); err != nil {
			h.JSONError(w, err.Error(), http.StatusInternalServerError)
			return
		}
		reaperStarted = true
	} else if stdinWriter != nil {
		// No tracker means there is no place to store the stdin writer;
		// close it so the process gets EOF immediately rather than blocking
		// on stdin forever.
		_ = stdinWriter.Close()
	}
	if h.ProcessTracker == nil {
		driverexec.ReapProcess(handle, cfg.OnExit)
		reaperStarted = true
	}

	registered = true
	response := map[string]interface{}{
		"pid":         pid,
		"sandboxId":   id,
		"command":     req.Command,
		"containment": effectiveContainment,
	}
	if req.Name != "" {
		response["name"] = req.Name
	}
	if trackedProc != nil {
		response["startedAt"] = trackedProc.StartedAt
	}
	if stdoutPath != "" {
		response["stdoutLogPath"] = stdoutPath
	}
	if stderrPath != "" {
		response["stderrLogPath"] = stderrPath
	}
	response["withStdin"] = req.WithStdin

	h.JSONCreated(w, response)
}

// processStdinPipe wraps an *io.PipeWriter so the stdin endpoint can
// close it idempotently (a double-close on a real *io.PipeWriter would
// not panic, but we want to track state for the close-on-EOF flag).
type processStdinPipe struct {
	w        *io.PipeWriter
	closeMu  sync.Mutex
	isClosed bool
}

func newStdinPipe() (*io.PipeReader, *processStdinPipe) {
	r, w := io.Pipe()
	return r, &processStdinPipe{w: w}
}

func (p *processStdinPipe) Write(b []byte) (int, error) {
	return p.w.Write(b)
}

func (p *processStdinPipe) Close() error {
	p.closeMu.Lock()
	defer p.closeMu.Unlock()
	if p.isClosed {
		return nil
	}
	p.isClosed = true
	return p.w.Close()
}
