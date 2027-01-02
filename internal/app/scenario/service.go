package scenarioapp

import (
	"context"
	"fmt"
	"os"
	"time"

	"github.com/vrooli/vrooli/internal/control"
	"github.com/vrooli/vrooli/internal/lifecycle"
	"github.com/vrooli/vrooli/internal/orchestrator"
	"github.com/vrooli/vrooli/internal/resources"
	scenariomodel "github.com/vrooli/vrooli/internal/scenario"
	"github.com/vrooli/vrooli/internal/scenarioruntime"
)

const (
	serviceParameterB = 124
	serviceParameterC = 2
)

type EnvironmentValidator interface {
	ValidateScenarioEnvironment(name string) (resources.ScenarioEnvValidationReport, error)
}

type ScenarioOperations interface {
	StartDetailed(name string, opts lifecycle.StartOptions) (orchestrator.StartResult, error)
	RestartDetailed(name string, opts lifecycle.StartOptions) (orchestrator.StartResult, error)
	Inventory() ([]orchestrator.Detail, error)
	InventoryReport() (orchestrator.InventoryReport, error)
	Detail(name string) (orchestrator.Detail, error)
	DetailAtPath(name, path string) (orchestrator.Detail, error)
	StartAll() (control.StartReport, error)
	StopAll() (control.StopReport, error)
	ResolvePort(name, portName string) (orchestrator.ResolvedPort, error)
}

type PhaseRunner interface {
	Stop(name string, opts lifecycle.StopOptions) error
	RunPhaseDetailed(name, phase string, opts lifecycle.PhaseOptions) (lifecycle.PhaseResult, error)
	RunPhase(name, phase string, opts lifecycle.PhaseOptions) error
	FreshnessReportByName(name, customPath string) (lifecycle.FreshnessReport, error)
	FreshnessInputsByName(name, customPath string) (lifecycle.FreshnessReport, error)
	WaitScenarioContext(ctx context.Context, name string, opts lifecycle.WaitOptions) (lifecycle.WaitOutcome, error)
}

type contextFreshnessRunner interface {
	FreshnessReportByNameContext(context.Context, string, string) (lifecycle.FreshnessReport, error)
	FreshnessInputsByNameContext(context.Context, string, string) (lifecycle.FreshnessReport, error)
}

type Service struct {
	Scenarios ScenarioOperations
	Runner    PhaseRunner
	Validator EnvironmentValidator
	OpenURL   func(string) error
}

// startOptionsWithCeiling applies the request ceiling to the entire operation,
// preserving an owning caller's earlier deadline and cancellation. A transport
// that detaches from its client can leave Context nil.
func startOptionsWithCeiling(opts lifecycle.StartOptions, seconds int) (lifecycle.StartOptions, context.CancelFunc, error) {
	if seconds < 0 || int64(seconds) > int64((1<<63-1)/time.Second) {
		return opts, nil, fmt.Errorf("timeout_seconds is outside the supported duration range")
	}
	if seconds == 0 {
		return opts, func() {}, nil
	}
	parent := opts.Context
	if parent == nil {
		parent = context.Background()
	}
	operationContext, cancel := context.WithTimeout(parent, time.Duration(seconds)*time.Second)
	opts.Context = operationContext
	return opts, cancel, nil
}

func (s Service) Start(req StartRequest) ([]LifecycleItemOutput, error) {
	opts, cancel, err := startOptionsWithCeiling(req.Options, req.TimeoutSeconds)
	if err != nil {
		return nil, err
	}
	defer cancel()
	items := make([]LifecycleItemOutput, 0, len(req.Names))
	for _, name := range req.Names {
		result, err := s.Scenarios.StartDetailed(name, opts)
		if err != nil {
			return nil, err
		}

		status := "started"
		if result.AlreadyRunning {
			status = "already_running"
		}
		items = append(items, lifecycleItemOutput(result, status))

		if req.OpenAfter {
			resolved, err := s.Scenarios.ResolvePort(name, "UI_PORT")
			if err != nil {
				return nil, err
			}
			if err := s.OpenURL(resolved.URL); err != nil {
				return nil, err
			}
		}
	}
	return items, nil
}

func (s Service) Restart(req RestartRequest) ([]LifecycleItemOutput, error) {
	opts, cancel, err := startOptionsWithCeiling(req.Options, req.TimeoutSeconds)
	if err != nil {
		return nil, err
	}
	defer cancel()
	result, err := s.Scenarios.RestartDetailed(req.Name, opts)
	if err != nil {
		return nil, err
	}

	item := lifecycleItemOutput(result, "restarted")

	if req.OpenAfter {
		resolved, err := s.Scenarios.ResolvePort(req.Name, "UI_PORT")
		if err != nil {
			return nil, err
		}
		if err := s.OpenURL(resolved.URL); err != nil {
			return nil, err
		}
	}

	return []LifecycleItemOutput{item}, nil
}

func lifecycleItemOutput(result orchestrator.StartResult, status string) LifecycleItemOutput {
	return LifecycleItemOutput{
		Name:               result.Scenario.Slug,
		Status:             status,
		Health:             result.Details.Health,
		Ports:              envPortMap(result.Scenario.Manifest, result.AllocatedPorts),
		Endpoints:          endpointOutputs(result.Scenario.Manifest, result.Details.Ports),
		FailedDependencies: append([]string(nil), result.FailedDependencies...),
		FailedResources:    append([]string(nil), result.FailedResources...),
		Verdict:            result.Verdict,
		Operation:          result.StartOperation,
	}
}

func (s Service) Stop(req StopRequest) ([]LifecycleItemOutput, error) {
	ctx := req.Context
	if ctx == nil {
		ctx = context.Background()
	}
	if lifecycle.InSandbox() {
		if _, err := lifecycle.RunScenario(ctx, lifecycle.ScenarioRequest{Action: scenarioruntime.LifecycleOperationStop, Name: req.Name, CustomPath: req.CustomPath}); err != nil {
			return nil, err
		}
		return []LifecycleItemOutput{{Name: req.Name, Status: "stopped"}}, nil
	}
	if err := s.Runner.Stop(req.Name, lifecycle.StopOptions{Context: req.Context, CustomPath: req.CustomPath}); err != nil {
		return nil, err
	}
	return []LifecycleItemOutput{{Name: req.Name, Status: "stopped"}}, nil
}

func (s Service) List(req ListRequest) (ListResponse, error) {
	inventory, err := s.Scenarios.InventoryReport()
	if err != nil {
		return ListResponse{}, err
	}

	resp := ListResponse{
		Items:    make([]ListItemOutput, 0, len(inventory.Items)),
		Failures: append([]scenariomodel.Failure(nil), inventory.Failures...),
	}
	for _, item := range inventory.Items {
		status := "available"
		startFailureReason := ""
		var startFailedAt *time.Time
		projectedStatus, reason, failedAt := scenarioStatus(item)
		if projectedStatus == "start-failed" {
			status = projectedStatus
			startFailureReason = reason
			startFailedAt = failedAt
		}
		if item.Details.Status == scenarioruntime.StatusRunning {
			status = item.Details.Status
			resp.RunningCount++
		}

		listPorts := []ListPortOutput{}
		if req.IncludePorts && item.Details.Status == scenarioruntime.StatusRunning {
			listPorts = RuntimePortOutputs(item.Details.PortBindings)
		}

		resp.Items = append(resp.Items, ListItemOutput{
			Name:               item.Scenario.Slug,
			Description:        item.Scenario.Manifest.Service.Description,
			Version:            item.Scenario.Manifest.Service.Version,
			Status:             status,
			Tags:               CopyStrings(item.Scenario.Manifest.Service.Tags),
			Path:               item.Scenario.Path + string(os.PathSeparator),
			Ports:              listPorts,
			Health:             item.Details.Health,
			StartFailureReason: startFailureReason,
			StartFailedAt:      startFailedAt,
		})
	}
	return resp, nil
}

func (s Service) Info(req InfoRequest) (InfoOutput, error) {
	detail, err := s.Scenarios.Detail(req.Name)
	if err != nil {
		return InfoOutput{}, err
	}
	return InfoOutput{
		Success:  true,
		Scenario: BuildInfoData(detail.Scenario),
		Runtime:  BuildRuntimeDataFromDetail(detail),
	}, nil
}

// Freshness returns the scenario's freshness report (per-check verdicts +
// resolved dependency policies), the data behind `vrooli scenario freshness`.
func (s Service) Freshness(req FreshnessRequest) (lifecycle.FreshnessReport, error) {
	return s.FreshnessContext(context.Background(), req)
}

// FreshnessContext carries request cancellation through lifecycle enumeration
// when the configured runner supports it. Legacy phase runners remain usable
// for CLI and focused test adapters.
func (s Service) FreshnessContext(ctx context.Context, req FreshnessRequest) (lifecycle.FreshnessReport, error) {
	if err := ctx.Err(); err != nil {
		return lifecycle.FreshnessReport{}, err
	}
	if runner, ok := s.Runner.(contextFreshnessRunner); ok {
		if req.Inputs {
			return runner.FreshnessInputsByNameContext(ctx, req.Name, req.Path)
		}
		return runner.FreshnessReportByNameContext(ctx, req.Name, req.Path)
	}
	if req.Inputs {
		return s.Runner.FreshnessInputsByName(req.Name, req.Path)
	}
	return s.Runner.FreshnessReportByName(req.Name, req.Path)
}

func (s Service) Status(req StatusRequest) (StatusResponse, error) {
	return s.StatusContext(context.Background(), req)
}

// StatusContext keeps read-only status work bounded by the caller's lifetime.
func (s Service) StatusContext(ctx context.Context, req StatusRequest) (StatusResponse, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return StatusResponse{}, err
	}
	if req.Name == "" {
		inventory, err := s.Scenarios.InventoryReport()
		if err != nil {
			return StatusResponse{}, err
		}
		items := make([]StatusItemOutput, 0, len(inventory.Items))
		for _, item := range inventory.Items {
			items = append(items, BuildStatusDetail(item))
		}
		return StatusResponse{
			List:     items,
			Failures: append([]scenariomodel.Failure(nil), inventory.Failures...),
		}, nil
	}

	// The concrete orchestrator supports cancellation through its registry and
	// host evidence reads; legacy adapters retain the existing contract.
	var detail orchestrator.Detail
	var err error
	if contextual, ok := s.Scenarios.(interface {
		DetailContext(context.Context, string) (orchestrator.Detail, error)
	}); ok {
		detail, err = contextual.DetailContext(ctx, req.Name)
	} else {
		detail, err = s.Scenarios.Detail(req.Name)
	}
	if err != nil {
		return StatusResponse{}, err
	}
	output := StatusSingleOutput{
		Success:  true,
		Scenario: BuildStatusDetail(detail),
		Info:     BuildInfoData(detail.Scenario),
		Runtime:  BuildRuntimeDataFromDetail(detail),

		Authentication: detail.Authentication,
	}
	return StatusResponse{Single: &output}, nil
}

// Wait attaches to the scenario's in-flight start operation (or evaluates
// current runtime health when none is in flight) and returns one verdict with
// its exit code. Infrastructure failures return an error; every orchestration
// outcome — including the --timeout ceiling — is a WaitResponse.
func (s Service) Wait(req WaitRequest) (WaitResponse, error) {
	return s.WaitContext(context.Background(), req)
}

func (s Service) WaitContext(ctx context.Context, req WaitRequest) (WaitResponse, error) {
	opts := lifecycle.WaitOptions{OperationID: req.OperationID, OnTransition: req.OnTransition}
	if req.TimeoutSeconds > 0 {
		opts.Timeout = time.Duration(req.TimeoutSeconds) * time.Second
	}
	outcome, err := s.Runner.WaitScenarioContext(ctx, req.Name, opts)
	if err != nil {
		return WaitResponse{}, err
	}
	source := "registry"
	if outcome.Attached {
		source = "attached"
	}
	return WaitResponse{
		Success:       outcome.Healthy(),
		Scenario:      outcome.Scenario,
		Verdict:       outcome.Verdict,
		ExitCode:      VerdictExitCode(outcome.Verdict),
		Source:        source,
		WaitedSeconds: int(outcome.Waited / time.Second),
		Error:         outcome.Error,
		Operation:     outcome.Operation,
	}, nil
}

// VerdictExitCode maps a wait/start verdict onto the agent exit-code
// contract: 0 healthy (or running for no-checks scenarios), 1 failed, 2
// degraded-after-timeout success, 124 wait ceiling elapsed.
func VerdictExitCode(verdict string) int {
	switch verdict {
	case lifecycle.WaitVerdictHealthy, lifecycle.WaitVerdictRunning:
		return 0
	case lifecycle.WaitVerdictDegraded:
		return serviceParameterC
	case lifecycle.WaitVerdictTimeout:
		return serviceParameterB
	default:
		return 1
	}
}

func (s Service) ValidateEnv(req ValidateEnvRequest) (ValidateEnvResponse, error) {
	report, err := s.Validator.ValidateScenarioEnvironment(req.Name)
	if err != nil {
		return ValidateEnvResponse{}, err
	}
	return ValidateEnvResponse{Report: report}, nil
}

func (s Service) Setup(req SetupRequest) (lifecycle.PhaseResult, error) {
	return s.Runner.RunPhaseDetailed(req.Name, "setup", req.Opts)
}

// TestDetailed runs the test phase and returns the lifecycle result (run-id,
// timestamps, exit code, log file) so the CLI can persist a typed run record.
func (s Service) StartAll() (BatchResponse, error) {
	report, err := s.Scenarios.StartAll()
	if err != nil {
		return BatchResponse{}, err
	}
	return BatchResponseFromStartReport(report), nil
}

func (s Service) StopAll() (BatchResponse, error) {
	report, err := s.Scenarios.StopAll()
	if err != nil {
		return BatchResponse{}, err
	}
	return BatchResponseFromStopReport(report), nil
}
