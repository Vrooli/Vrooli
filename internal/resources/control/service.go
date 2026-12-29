package control

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strings"
	"sync"
	"time"

	"github.com/vrooli/vrooli/internal/shell"
	"github.com/vrooli/vrooli/internal/tuning"

	batchcontrol "github.com/vrooli/vrooli/internal/control"
	"github.com/vrooli/vrooli/internal/resources/catalog"
	manifestpkg "github.com/vrooli/vrooli/internal/resources/manifest"
	"github.com/vrooli/vrooli/internal/scenario"
	"github.com/vrooli/vrooli/internal/vroolierr"
)

const (
	serviceParameterE = 404
	serviceParameterF = 409
	statusWorkerCount = 8
)

const (
	StatusCodeOK                   = "ok"
	StatusCodeUnavailable          = "unavailable"
	StatusCodeTimeout              = "timeout"
	StatusCodeCommandError         = "command_error"
	StatusCodeInvalidStatusPayload = "invalid_status_payload"
)

const (
	ErrorCodeCommandUnavailable = "command_unavailable"
	ErrorCodeOperationFailed    = "operation_failed"
)

type Status struct {
	Resource  catalog.Resource `json:"resource"`
	Installed bool             `json:"installed"`
	Running   bool             `json:"running"`
	// Healthy is false whenever the resource is not fully meeting its contract,
	// which includes running below its declared accelerator backend. Read
	// Serving alongside it: a degraded resource answers requests, and treating
	// it as down starts a restart loop against something that is working.
	Healthy *bool `json:"healthy,omitempty"`
	// Serving is true whenever the resource can answer requests, whether or not
	// it is healthy. It is the field a consumer uses to tell degraded from down.
	Serving    *bool           `json:"serving,omitempty"`
	Health     string          `json:"health,omitempty"`
	StatusCode string          `json:"status_code,omitempty"`
	Message    string          `json:"message,omitempty"`
	ProbeError string          `json:"probe_error,omitempty"`
	Raw        json.RawMessage `json:"raw,omitempty"`
	// Artifact fields separate install/update intent from the owned running image.
	// A missing new release must not hide a healthy retained service.
	DeclaredArtifactVersion string `json:"declared_artifact_version,omitempty"`
	StagedArtifactVersion   string `json:"staged_artifact_version,omitempty"`
	RunningArtifactVersion  string `json:"running_artifact_version,omitempty"`
	ArtifactUpdateAvailable bool   `json:"artifact_update_available,omitempty"`
	ArtifactStagingError    string `json:"artifact_staging_error,omitempty"`
	// ArtifactVerification describes this observation's current byte audit:
	// verified, failed, or not_evaluated. Health is an independent observation.
	ArtifactVerification string `json:"artifact_verification,omitempty"`
	// DeclaredMode is the accelerator backend the resource asked the platform
	// for. Empty when the resource declares no accelerator.
	DeclaredMode string `json:"declared_mode,omitempty"`
	// ObservedMode is the backend the host says the running resource is on.
	// CLI projections use not_evaluated when this is empty.
	// Empty means the placement could not be read, which is never reported as
	// agreement.
	ObservedMode string `json:"observed_mode,omitempty"`
	// ModeDrift is true when the resource is serving below its declared
	// backend. It is the machine-readable form of "Degraded is a state, never
	// a secret".
	ModeDrift bool `json:"mode_drift,omitempty"`
	// ModeReason is the evidence behind ObservedMode, in the words of whatever
	// produced it.
	ModeReason string `json:"mode_reason,omitempty"`
	// ObservedAt is when this was seen. It is zero for a resource nobody has
	// looked at yet, which is not the same as one that is not running.
	ObservedAt time.Time `json:"observed_at,omitzero"`
}

// StatusCodeNotObserved marks a last-known status with nothing behind it yet.
const StatusCodeNotObserved = "not_observed"

// StatusCodeModeDrift marks a resource that is serving on a backend below the
// one it declared. running is true, serving is true, healthy is false.
const StatusCodeModeDrift = "mode_drift"

// StatusCodePlacementUndetermined means the resource is healthy and serving,
// but no workload is resident yet so placement cannot be read.
const StatusCodePlacementUndetermined = "placement_undetermined"

// StatusCodeNeedsReacquire marks an artifact that was staged under host facts
// the host no longer reports, so the resolver now selects a different artifact.
// It is distinct from an unavailable artifact on purpose: the bytes are intact,
// the host changed, and one named command repairs it.
const StatusCodeNeedsReacquire = "needs_reacquire"

type CommandResult struct {
	Output []byte
	Err    error
}

type StatusReport struct {
	Items    []Status           `json:"items"`
	Failures []scenario.Failure `json:"failures,omitempty"`
}

type Service struct {
	DiscoverFn        func() ([]catalog.Resource, error)
	DiscoverReportFn  func() (scenario.Report[catalog.Resource], error)
	DiscoverOneFn     func(name string) (*catalog.Resource, error)
	IsDeprecatedFn    func(name string) (bool, error)
	IsBlueprintArchFn func(name string) (bool, error)
	LoadManifestFn    func(path string) (manifestpkg.ResourceManifest, error)
	DriverStatusFn    func(ctx context.Context, item catalog.Resource, manifest manifestpkg.ResourceManifest, fast bool) (Status, error)
	// StartupTimeoutFn supplies the managed driver's effective health budget,
	// including observed manifest-owned budgets. It excludes operation overhead.
	StartupTimeoutFn     func(manifest manifestpkg.ResourceManifest) time.Duration
	DriverRunFn          func(ctx context.Context, item catalog.Resource, manifest manifestpkg.ResourceManifest, operation string, args []string, stdout, stderr io.Writer) error
	RunResourceCommandFn func(ctx context.Context, name, operation string, args []string, stdout, stderr io.Writer) error
	CommandForResourceFn func(name string, args ...string) (*exec.Cmd, error)
	RunCommandFn         func(ctx context.Context, cmd *exec.Cmd) CommandResult
	// BeforeStartFn runs before a start or restart. It waits out a sleep that is
	// already under way, so a start never revives a process that is stopping.
	BeforeStartFn func(ctx context.Context, name string) error
	// AfterChangeFn runs after an operation that may have changed what is
	// installed or running. look asks the resource for its new state.
	AfterChangeFn func(ctx context.Context, item catalog.Resource, look func(context.Context) (Status, error))
}

// changesState names the operations after which the last known state is stale.
func changesState(operation string) bool {
	switch operation {
	case "install", "uninstall", "start", "stop", "restart", "update":
		return true
	}
	return false
}

func (s *Service) ListStatuses(fast bool, onlyEnabled bool) ([]Status, error) {
	report, err := s.ListStatusesReport(fast, onlyEnabled)
	if err != nil {
		return nil, err
	}
	return report.Items, nil
}

func (s *Service) ListStatusesReport(fast bool, onlyEnabled bool) (StatusReport, error) {
	var (
		items    []catalog.Resource
		failures []scenario.Failure
		err      error
	)
	if s.DiscoverReportFn != nil {
		var report scenario.Report[catalog.Resource]
		report, err = s.DiscoverReportFn()
		if err != nil {
			return StatusReport{}, err
		}
		items = report.Items
		failures = append([]scenario.Failure(nil), report.Failures...)
	} else {
		items, err = s.DiscoverFn()
		if err != nil {
			return StatusReport{}, err
		}
	}

	selected := make([]catalog.Resource, 0, len(items))
	for _, item := range items {
		if !onlyEnabled || item.Enabled {
			selected = append(selected, item)
		}
	}
	statuses := make([]Status, len(selected))
	if len(selected) == 0 {
		return StatusReport{Items: statuses, Failures: failures}, nil
	}
	jobs := make(chan int)
	workers := min(statusWorkerCount, len(selected))
	var wg sync.WaitGroup
	wg.Add(workers)
	for range workers {
		go func() {
			defer wg.Done()
			for index := range jobs {
				item := selected[index]
				status, statusErr := s.StatusForResource(item, fast)
				if statusErr != nil {
					status = Status{
						Resource:  item,
						Installed: item.Exists,
						Message:   statusErr.Error(),
					}
				}
				statuses[index] = status
			}
		}()
	}
	for index := range selected {
		jobs <- index
	}
	close(jobs)
	wg.Wait()
	return StatusReport{Items: statuses, Failures: failures}, nil
}

func (s *Service) Status(name string, fast bool) (Status, error) {
	return s.StatusContext(context.Background(), name, fast)
}

func (s *Service) StatusContext(ctx context.Context, name string, fast bool) (Status, error) {
	if err := ctx.Err(); err != nil {
		return Status{}, err
	}
	if err := s.validateActiveResource(name, true); err != nil {
		return Status{}, err
	}
	item, err := s.DiscoverOneFn(name)
	if err != nil {
		return Status{}, err
	}
	if item == nil {
		return Status{}, &vroolierr.Error{
			Code:       "resource_not_found",
			Resource:   name,
			Category:   "Usage",
			HTTPStatus: serviceParameterE,
			Message:    fmt.Sprintf("resource %q not found", name),
		}
	}
	return s.StatusForResourceContext(ctx, *item, fast)
}

// Run preserves contextless compatibility; operation-owned callers use RunContext.
func (s *Service) Run(name string, args []string, stdout, stderr io.Writer) error {
	return s.RunContext(context.Background(), name, args, stdout, stderr)
}

func (s *Service) RunContext(ctx context.Context, name string, args []string, stdout, stderr io.Writer) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := s.validateActiveResource(name, false); err != nil {
		return err
	}
	operation := "invoke"
	if len(args) > 0 && strings.TrimSpace(args[0]) != "" {
		operation = args[0]
	}
	item, err := s.DiscoverOneFn(name)
	if err != nil {
		return err
	}
	if s.BeforeStartFn != nil && (operation == "start" || operation == "restart") {
		if err := s.BeforeStartFn(ctx, name); err != nil {
			return err
		}
	}
	if s.useManifestNativeControl(item) {
		err = s.runNativeResourceCommand(ctx, *item, operation, args[1:], stdout, stderr)
	} else {
		err = s.runResourceCommand(ctx, name, operation, args[1:], stdout, stderr)
	}
	// A tool that refused an operation is as it was. A service may have stopped
	// or half started, so it is looked at either way.
	if s.AfterChangeFn != nil && item != nil && changesState(operation) && (err == nil || item.Driver == manifestpkg.DriverManagedService) {
		s.AfterChangeFn(ctx, *item, func(ctx context.Context) (Status, error) { return s.StatusForResourceContext(ctx, *item, false) })
	}
	return err
}

func (s *Service) validateActiveResource(name string, forStatus bool) error {
	if deprecated, err := s.IsDeprecatedFn(name); err != nil {
		return err
	} else if deprecated {
		message := fmt.Sprintf("resource %q is deprecated and cannot be run from the active control surface", name)
		if forStatus {
			message = fmt.Sprintf("resource %q is deprecated; use `vrooli resource list-deprecated` or `vrooli resource restore %s`", name, name)
		}
		return &vroolierr.Error{
			Code:       "resource_deprecated",
			Resource:   name,
			Category:   "Usage",
			HTTPStatus: serviceParameterF,
			Message:    message,
		}
	}
	if archived, err := s.IsBlueprintArchFn(name); err != nil {
		return err
	} else if archived {
		message := fmt.Sprintf("resource %q is blueprint-archived and cannot be run from the active control surface", name)
		if forStatus {
			message = fmt.Sprintf("resource %q is blueprint-archived; use `vrooli resource list-blueprint-archived` or `vrooli resource restore-blueprint %s`", name, name)
		}
		return &vroolierr.Error{
			Code:       "resource_blueprint_archived",
			Resource:   name,
			Category:   "Usage",
			HTTPStatus: serviceParameterF,
			Message:    message,
		}
	}
	return nil
}

func (s *Service) useManifestNativeControl(item *catalog.Resource) bool {
	return item != nil && item.ManifestPath != "" && item.ControlMode == "manifest-native"
}

func (s *Service) runNativeResourceCommand(parent context.Context, item catalog.Resource, operation string, args []string, stdout, stderr io.Writer) error {
	manifest, err := s.LoadManifestFn(item.ManifestPath)
	if err != nil {
		return err
	}
	// Startup must accommodate the driver's health wait after bounded artifact
	// verification/bootstrap overhead; its parent must not silently truncate
	// an authored model-load budget. Other operations retain their old bounds.
	timeout := tuning.ResourceControlExtendedTimeout()
	if operation == "install" {
		timeout = tuning.RepairDeadline()
	} else if manifest.Driver == "managed-service" && (operation == "start" || operation == "restart") {
		seconds := manifest.Lifecycle.StartTimeoutSeconds
		if seconds <= 0 {
			seconds = 60
		}
		if uint64(seconds) > uint64((1<<63-1)/time.Second) {
			return fmt.Errorf("invalid managed-service startup operation budget")
		}
		startup := tuning.ManagedServiceConfiguredTimeout(time.Duration(seconds) * time.Second)
		if s.StartupTimeoutFn != nil {
			startup = s.StartupTimeoutFn(manifest)
		}
		if startup <= 0 || timeout > time.Duration(1<<63-1)-startup {
			return fmt.Errorf("invalid managed-service startup operation budget")
		}
		timeout += startup
	}
	ctx, cancel := context.WithTimeout(parent, tuning.ResourceOperationTimeout(timeout))
	defer cancel()
	if err := ctx.Err(); err != nil {
		return err
	}
	runErr := s.DriverRunFn(ctx, item, manifest, operation, args, stdout, stderr)
	if ctx.Err() != nil {
		runErr = errors.Join(ctx.Err(), runErr)
	}
	if err := runErr; err != nil {
		var resourceErr *vroolierr.Error
		if errors.As(err, &resourceErr) {
			return err
		}
		return &vroolierr.Error{
			Code:      ErrorCodeOperationFailed,
			Resource:  item.Name,
			Operation: operation,
			Category:  "Runtime",
			Err:       err,
		}
	}
	return nil
}

func (s *Service) runResourceCommand(ctx context.Context, name, operation string, args []string, stdout, stderr io.Writer) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	err := s.RunResourceCommandFn(ctx, name, operation, args, stdout, stderr)
	if ctx.Err() != nil {
		return errors.Join(ctx.Err(), err)
	}
	return err
}

func (s *Service) StartAll(stdout, stderr io.Writer) (batchcontrol.StartReport, error) {
	statuses, err := s.ListStatuses(true, true)
	if err != nil {
		return batchcontrol.StartReport{}, err
	}
	started := make([]batchcontrol.ResultItem, 0)
	failed := make([]batchcontrol.ResultItem, 0)
	for _, status := range statuses {
		if !status.Resource.Enabled {
			continue
		}
		bestEffort := status.StatusCode != "" && status.StatusCode != StatusCodeOK
		if status.Running {
			started = append(started, batchcontrol.Started(status.Resource.Name, "Already running"))
			continue
		}
		if err := s.Run(status.Resource.Name, []string{"start"}, stdout, stderr); err != nil {
			failed = append(failed, batchcontrol.Failed(status.Resource.Name, err))
			continue
		}
		message := "Started successfully"
		if bestEffort {
			message = "Started successfully after degraded status probe"
		}
		started = append(started, batchcontrol.Started(status.Resource.Name, message))
	}
	return batchcontrol.StartReport{
		Started: started,
		Failed:  failed,
		Message: batchcontrol.StartSummary(len(started), len(failed)),
	}, nil
}

func (s *Service) StopAll(stdout, stderr io.Writer) (batchcontrol.StopReport, error) {
	statuses, err := s.ListStatuses(true, false)
	if err != nil {
		return batchcontrol.StopReport{}, err
	}
	stopped := make([]batchcontrol.ResultItem, 0)
	failed := make([]batchcontrol.ResultItem, 0)
	for _, status := range statuses {
		bestEffort := false
		if !status.Running {
			if status.StatusCode == StatusCodeOK || !status.Resource.DeclaresCLI {
				continue
			}
			bestEffort = true
		}
		if err := s.Run(status.Resource.Name, []string{"stop"}, stdout, stderr); err != nil {
			failed = append(failed, batchcontrol.Failed(status.Resource.Name, err))
			continue
		}
		message := "Stopped successfully"
		if bestEffort {
			message = "Stopped successfully after degraded status probe"
		}
		stopped = append(stopped, batchcontrol.Stopped(status.Resource.Name, message))
	}
	return batchcontrol.StopReport{
		Stopped: stopped,
		Failed:  failed,
		Message: batchcontrol.StopSummary(len(stopped), len(failed)),
	}, nil
}

//nolint:gocyclo // resource status combines driver selection, health, lifecycle, and fast-path outcomes.
func (s *Service) StatusForResource(item catalog.Resource, fast bool) (Status, error) {
	return s.StatusForResourceContext(context.Background(), item, fast)
}

func (s *Service) StatusForResourceContext(ctx context.Context, item catalog.Resource, fast bool) (Status, error) {
	observedAt := time.Now().UTC()
	status, err := s.probeResource(ctx, item, fast)
	status.ObservedAt = observedAt
	return status, err
}

func (s *Service) probeResource(ctx context.Context, item catalog.Resource, fast bool) (Status, error) {
	if err := ctx.Err(); err != nil {
		return Status{}, err
	}
	if item.ManifestPath != "" && item.ControlMode == "manifest-native" {
		manifest, err := s.LoadManifestFn(item.ManifestPath)
		if err != nil {
			return Status{}, err
		}
		probeCtx, cancel := context.WithTimeout(ctx, tuning.ResourceControlTimeout())
		defer cancel()
		return s.DriverStatusFn(probeCtx, item, manifest, fast)
	}

	status := Status{
		Resource:   item,
		Installed:  item.Exists,
		Running:    false,
		StatusCode: StatusCodeOK,
		Message:    "not running",
	}

	cmd, err := s.CommandForResourceFn(item.Name, append([]string{"status", "--format", "json"}, fastArgs(fast)...)...)
	if err != nil {
		status.StatusCode = StatusCodeUnavailable
		status.Message = "resource status command is unavailable"
		status.ProbeError = err.Error()
		return status, nil
	}

	probeCtx, cancel := context.WithTimeout(ctx, tuning.ResourceControlTimeout())
	defer cancel()
	origCmd := cmd
	cmd = shell.NewCommandContext(probeCtx, origCmd.Path, origCmd.Args[1:]...)
	cmd.Dir = origCmd.Dir
	cmd.Env = origCmd.Env

	result := s.RunCommandFn(probeCtx, cmd)
	if ctx.Err() != nil {
		return Status{}, ctx.Err()
	}
	if errors.Is(probeCtx.Err(), context.DeadlineExceeded) || errors.Is(result.Err, context.DeadlineExceeded) {
		status.StatusCode = StatusCodeTimeout
		status.Message = "resource status command timed out"
		if probeCtx.Err() != nil {
			status.ProbeError = probeCtx.Err().Error()
		} else if result.Err != nil {
			status.ProbeError = result.Err.Error()
		}
		return status, nil
	}

	rawJSON, ok := extractJSONPayload(result.Output)
	if !ok {
		if result.Err != nil {
			status.StatusCode = StatusCodeCommandError
			status.Message = "resource status command failed"
			status.ProbeError = result.Err.Error()
			return status, nil
		}
		status.StatusCode = StatusCodeInvalidStatusPayload
		status.Message = "resource status command did not emit valid JSON"
		status.ProbeError = strings.TrimSpace(string(result.Output))
		return status, nil
	}

	status.Raw = rawJSON
	var payload map[string]any
	if err := json.Unmarshal(rawJSON, &payload); err != nil {
		status.StatusCode = StatusCodeInvalidStatusPayload
		status.Message = "resource status command emitted invalid JSON"
		status.ProbeError = err.Error()
		return status, nil
	}

	status.Installed = boolValue(payload["installed"], status.Installed)
	status.Running = boolValue(payload["running"], false)
	status.Message = stringValue(payload["message"])
	if status.Message == "" {
		status.Message = stringValue(payload["status"])
	}
	status.Health = stringValue(payload["health"])
	if healthy, ok := payload["healthy"]; ok {
		value := boolValue(healthy, false)
		status.Healthy = &value
	} else if status.Health != "" {
		value := strings.EqualFold(status.Health, "healthy")
		status.Healthy = &value
	}
	if status.Message == "" {
		switch {
		case status.Running && status.Healthy != nil && *status.Healthy:
			status.Message = "healthy"
		case status.Running:
			status.Message = "running"
		default:
			status.Message = "stopped"
		}
	}
	if result.Err != nil {
		status.ProbeError = result.Err.Error()
	}

	return status, nil
}

func fastArgs(fast bool) []string {
	if fast {
		return []string{"--fast"}
	}
	return nil
}
