// Package diagnostics records bounded, local startup failure evidence.
//
// Evidence intentionally contains classifications and static descriptions,
// never process errors, environment values, or filesystem paths. Service log
// files remain the place to inspect raw child output.
package diagnostics

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/vrooli/vrooli/scenarios/scenario-to-desktop/runtime/infra"
)

// Stage identifies which startup step failed.
type Stage string

const (
	StagePrepare        Stage = "prepare"
	StageProcessStart   Stage = "process_start"
	StageProcessExit    Stage = "process_exit"
	StageReadinessCheck Stage = "readiness_check"
	StageDependency     Stage = "dependency_check"
	StageRuntimeStart   Stage = "runtime_start"
)

// Reason is an actionable classification of the failure.
type Reason string

const (
	ReasonMissingPath          Reason = "missing_path"
	ReasonAccessDenied         Reason = "access_denied"
	ReasonStorageFull          Reason = "storage_full"
	ReasonPortInUse            Reason = "port_in_use"
	ReasonTimeout              Reason = "timeout"
	ReasonStartFailed          Reason = "start_failed"
	ReasonExited               Reason = "exited"
	ReasonUnhealthy            Reason = "unhealthy"
	ReasonDependencyBlocked    Reason = "dependency_blocked"
	ReasonInvalidConfiguration Reason = "invalid_configuration"
	ReasonCanceled             Reason = "canceled"
	ReasonUnknown              Reason = "unknown"
)

// Failure is the minimal support record for a startup failure. Message text is
// derived from these fields so it cannot leak paths or raw process output.
type Failure struct {
	ServiceID  string    `json:"service_id,omitempty"`
	Stage      Stage     `json:"stage"`
	Operation  string    `json:"operation,omitempty"`
	Reason     Reason    `json:"reason"`
	ExitCode   *int      `json:"exit_code,omitempty"`
	ObservedAt time.Time `json:"observed_at"`
}

// Classify builds a safe failure from an error without retaining the error.
// Stage supplies the fallback reason when no more specific cause is present.
func Classify(serviceID string, stage Stage, operation string, err error, exitCode *int) Failure {
	return Failure{
		ServiceID: serviceID,
		Stage:     stage,
		Operation: operation,
		Reason:    classifyReason(stage, err, exitCode),
		ExitCode:  exitCode,
	}
}

func classifyReason(stage Stage, err error, exitCode *int) Reason {
	switch {
	case err != nil && (errors.Is(err, context.DeadlineExceeded) || errors.Is(err, os.ErrDeadlineExceeded)):
		return ReasonTimeout
	case err != nil && (errors.Is(err, fs.ErrNotExist) || os.IsNotExist(err)):
		return ReasonMissingPath
	case err != nil && (errors.Is(err, fs.ErrPermission) || os.IsPermission(err)):
		return ReasonAccessDenied
	case err != nil && errors.Is(err, syscall.ENOSPC):
		return ReasonStorageFull
	case err != nil && errors.Is(err, syscall.EADDRINUSE):
		return ReasonPortInUse
	case err != nil && errors.Is(err, context.Canceled):
		return ReasonCanceled
	}
	if err != nil {
		// Some platform errors arrive wrapped without an inspectable cause.
		// Classify from bounded keywords, but never retain the original text.
		text := strings.ToLower(err.Error())
		switch {
		case containsAny(text, "access is denied", "permission denied", "operation not permitted", "privilege"):
			return ReasonAccessDenied
		case containsAny(text, "cannot find the file", "cannot find the path", "no such file", "path not found", "file not found"):
			return ReasonMissingPath
		case containsAny(text, "no space left", "not enough space", "disk full"):
			return ReasonStorageFull
		case containsAny(text, "address already in use", "only one usage of each socket address"):
			return ReasonPortInUse
		case containsAny(text, "context deadline exceeded", "timed out", "timeout"):
			return ReasonTimeout
		case containsAny(text, "invalid", "malformed", "missing required", "unsupported"):
			return ReasonInvalidConfiguration
		}
	}
	switch stage {
	case StageProcessStart:
		return ReasonStartFailed
	case StageProcessExit:
		return ReasonExited
	case StageReadinessCheck:
		return ReasonUnhealthy
	case StageDependency:
		return ReasonDependencyBlocked
	case StageRuntimeStart:
		if err != nil {
			return ReasonInvalidConfiguration
		}
		return ReasonUnknown
	default:
		if exitCode != nil {
			return ReasonExited
		}
		return ReasonUnknown
	}
}

func containsAny(value string, needles ...string) bool {
	for _, needle := range needles {
		if strings.Contains(value, needle) {
			return true
		}
	}
	return false
}

// Description returns a static, path-free explanation suitable for status and
// local runtime logs.
func (f Failure) Description() string {
	detail := reasonDetail(f.Reason)
	switch f.Stage {
	case StageProcessStart:
		if f.Reason == ReasonStartFailed || f.Reason == ReasonUnknown {
			return "the service process could not start"
		}
		return "the service process could not start: " + detail
	case StageProcessExit:
		if f.ExitCode != nil {
			return fmt.Sprintf("the service process exited with code %d", *f.ExitCode)
		}
		return "the service process exited unexpectedly"
	case StageReadinessCheck:
		if f.Reason == ReasonTimeout {
			return "the readiness check timed out"
		}
		return "health check failed"
	case StageDependency:
		return "a required service dependency did not become ready"
	case StageRuntimeStart:
		if f.Reason == ReasonTimeout {
			return "runtime startup timed out"
		}
		return "runtime startup failed: " + detail
	default:
		return "service preparation failed: " + detail
	}
}

func reasonDetail(reason Reason) string {
	switch reason {
	case ReasonMissingPath:
		return "a required file or path is missing"
	case ReasonAccessDenied:
		return "access to a required file or path was denied"
	case ReasonStorageFull:
		return "there is not enough storage space"
	case ReasonPortInUse:
		return "the required local port is already in use"
	case ReasonTimeout:
		return "the operation timed out"
	case ReasonStartFailed:
		return "the service process could not start"
	case ReasonExited:
		return "the service process exited"
	case ReasonUnhealthy:
		return "the health check failed"
	case ReasonDependencyBlocked:
		return "a required service dependency did not become ready"
	case ReasonCanceled:
		return "startup was canceled"
	case ReasonInvalidConfiguration:
		return "the configuration is invalid"
	default:
		return "startup failed for an unknown reason"
	}
}

// Summary is a one-line local log entry with no raw error text.
func (f Failure) Summary() string {
	subject := "runtime"
	if f.ServiceID != "" {
		subject = "service " + f.ServiceID
	}
	return fmt.Sprintf("%s stage=%s operation=%s reason=%s: %s",
		subject, f.Stage, f.Operation, f.Reason, f.Description())
}

// FailurePath is the conventional durable evidence location inside app data.
func FailurePath(appData string) string {
	return filepath.Join(appData, "runtime", "startup-failure.json")
}

// RuntimeLogPath is the local runtime log used when inherited stdio is closed.
func RuntimeLogPath(appData string) string {
	return filepath.Join(appData, "runtime", "runtime.log")
}

// WriteFailure atomically stores the latest failure evidence. The file is a
// local support artifact; it is not uploaded or exposed as a raw error string.
func WriteFailure(files infra.FileSystem, appData string, failure Failure) error {
	if files == nil || appData == "" {
		return errors.New("failure evidence requires app data")
	}
	if failure.ObservedAt.IsZero() {
		failure.ObservedAt = time.Now().UTC()
	}
	failure.ObservedAt = failure.ObservedAt.UTC()
	data, err := json.MarshalIndent(struct {
		Version int `json:"version"`
		Failure
	}{Version: 1, Failure: failure}, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	path := FailurePath(appData)
	if err := files.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := files.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	if err := files.Rename(tmp, path); err != nil {
		_ = files.Remove(tmp)
		return err
	}
	return nil
}

// AppendRuntimeLog records a bounded startup failure line even when the
// desktop shell's inherited stdout/stderr pipes are gone.
func AppendRuntimeLog(files infra.FileSystem, appData string, failure Failure) error {
	if files == nil || appData == "" {
		return errors.New("runtime log requires app data")
	}
	if failure.ObservedAt.IsZero() {
		failure.ObservedAt = time.Now().UTC()
	}
	path := RuntimeLogPath(appData)
	if err := files.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	file, err := files.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	line := fmt.Sprintf("%s %s\n", failure.ObservedAt.UTC().Format(time.RFC3339), failure.Summary())
	_, writeErr := file.Write([]byte(line))
	if writeErr == nil {
		writeErr = file.Sync()
	}
	closeErr := file.Close()
	return errors.Join(writeErr, closeErr)
}

// Record persists evidence and appends the local runtime log. Callers may
// ignore returned errors: diagnostics must never change startup behavior.
func Record(files infra.FileSystem, appData string, failure Failure) error {
	return errors.Join(
		WriteFailure(files, appData, failure),
		AppendRuntimeLog(files, appData, failure),
	)
}
