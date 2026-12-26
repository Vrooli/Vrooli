package handlers

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	driverexec "workspace-sandbox/internal/driver/exec"
	"workspace-sandbox/internal/lifecyclecontrol"
	"workspace-sandbox/internal/process"
)

const lifecycleControlSocketEnv = "VROOLI_HOST_LIFECYCLE_SOCKET"

type lifecycleControlBindError struct {
	code  string
	cause error
}

func (e *lifecycleControlBindError) Error() string {
	return "private lifecycle control socket bind failed: " + e.code
}

func (e *lifecycleControlBindError) Unwrap() error { return e.cause }

func lifecycleBindFailure(code string, cause error) error {
	return &lifecycleControlBindError{code: code, cause: cause}
}

func lifecycleBindFailureCode(err error) string {
	var bindErr *lifecycleControlBindError
	if errors.As(err, &bindErr) && bindErr.code != "" {
		return bindErr.code
	}
	return "socket_bind_failed"
}

// addLifecycleControlSocketBind adds only the server-owned socket at a fixed
// destination. The source is validated here so callers cannot turn this into
// a general host-path bind mechanism.
func addLifecycleControlSocketBind(cfg *driverexec.BwrapConfig, path string) error {
	if cfg == nil || !filepath.IsAbs(path) {
		return lifecycleBindFailure("socket_path_invalid", os.ErrInvalid)
	}
	info, err := os.Lstat(path)
	if err != nil {
		code := "socket_stat_failed"
		if errors.Is(err, os.ErrNotExist) {
			code = "socket_missing"
		}
		return lifecycleBindFailure(code, err)
	}
	if info.Mode()&os.ModeSocket == 0 || info.Mode()&os.ModeSymlink != 0 {
		return lifecycleBindFailure("socket_type_invalid", os.ErrInvalid)
	}
	parent, err := os.Lstat(filepath.Dir(path))
	if err != nil {
		code := "socket_parent_stat_failed"
		if errors.Is(err, os.ErrNotExist) {
			code = "socket_parent_missing"
		}
		return lifecycleBindFailure(code, err)
	}
	if !parent.IsDir() {
		return lifecycleBindFailure("socket_parent_not_directory", os.ErrInvalid)
	}
	if parent.Mode().Perm()&0077 != 0 {
		return lifecycleBindFailure("socket_parent_not_private", os.ErrPermission)
	}
	for _, target := range cfg.ReadOnlyBinds {
		if bindTargetsOverlap(target, lifecycleControlSocketDestination) {
			return lifecycleBindFailure("socket_mount_target_overlap", os.ErrInvalid)
		}
	}
	for _, target := range cfg.ReadWriteBinds {
		if bindTargetsOverlap(target, lifecycleControlSocketDestination) {
			return lifecycleBindFailure("socket_mount_target_overlap", os.ErrInvalid)
		}
	}
	for _, masked := range cfg.MaskPaths {
		if bindTargetsOverlap(masked, lifecycleControlSocketDestination) {
			return lifecycleBindFailure("socket_mount_target_overlap", os.ErrInvalid)
		}
	}
	cfg.ReadOnlyBinds[path] = lifecycleControlSocketDestination
	cfg.Env[lifecycleControlSocketEnv] = lifecycleControlSocketDestination
	return nil
}

func bindTargetsOverlap(left, right string) bool {
	if !filepath.IsAbs(left) || !filepath.IsAbs(right) {
		return false
	}
	left, right = filepath.Clean(left), filepath.Clean(right)
	return left == right || strings.HasPrefix(right, left+string(filepath.Separator)) || strings.HasPrefix(left, right+string(filepath.Separator))
}

const lifecycleControlSocketDestination = lifecyclecontrol.SocketPath

// DisposableScenarioIntent accepts only a scenario name. Sandbox identity,
// source and state roots are derived by the server from the peer principal.
type DisposableScenarioIntent struct {
	Scenario string `json:"scenario"`
}

// LifecycleControlHandler is mounted only on lifecyclecontrol's private UDS
// server. It records the retry identity but remains fail-closed until a
// contained launch backend, scoped writable roots and loopback policy exist.
func (h *Handlers) LifecycleControlHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/v1/disposable-scenario-intents" {
			http.NotFound(w, r)
			return
		}
		principal, ok := process.SandboxPrincipalFromContext(r.Context())
		if !ok {
			h.JSONError(w, "authenticated sandbox process principal required", http.StatusUnauthorized)
			return
		}
		var intent DisposableScenarioIntent
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&intent); err != nil {
			h.JSONError(w, "invalid disposable scenario intent", http.StatusBadRequest)
			return
		}
		if err := dec.Decode(new(any)); err != io.EOF {
			h.JSONError(w, "invalid disposable scenario intent", http.StatusBadRequest)
			return
		}
		if !hostScenarioNamePattern.MatchString(intent.Scenario) {
			h.JSONError(w, "invalid scenario name", http.StatusBadRequest)
			return
		}
		if h.DisposableScenarioManager == nil {
			h.JSONError(w, "disposable scenario store is unavailable", http.StatusServiceUnavailable)
			return
		}
		sb, release, err := h.Service.BeginProcess(r.Context(), principal.SandboxID)
		if h.HandleDomainError(w, err) {
			return
		}
		defer release()
		stored, err := h.DisposableScenarioManager.RecordBlockedIntent(r.Context(), sb, intent.Scenario, h.Config.Driver.BaseDir)
		if err != nil {
			h.JSONError(w, "could not persist disposable scenario intent: "+err.Error(), http.StatusInternalServerError)
			return
		}
		h.writeDisposableLaunchUnavailable(w, stored, "intent was recorded but no host process was started")
	})
}
