package api

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"connectrpc.com/connect"
	scenarioapp "github.com/vrooli/vrooli/internal/app/scenario"
	"github.com/vrooli/vrooli/internal/cliout"
	"github.com/vrooli/vrooli/internal/lifecycle"
	"github.com/vrooli/vrooli/internal/process"
	scenariomodel "github.com/vrooli/vrooli/internal/scenario"
	"github.com/vrooli/vrooli/internal/scenarioruntime"
	cliv1 "github.com/vrooli/vrooli/packages/proto/gen/go/cli/v1"
	cliv1connect "github.com/vrooli/vrooli/packages/proto/gen/go/cli/v1/cliv1connect"
	"google.golang.org/protobuf/types/known/structpb"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// scenarioControlPlaneHandler is the typed control-plane adapter. It delegates
// to the same internal application service used by the root CLI, keeping
// lifecycle policy and host remediation in one place.
type scenarioControlPlaneHandler struct {
	cliv1connect.UnimplementedScenarioControlPlaneServiceHandler
	app *App
	// An optional application boundary supports transport tests without starting
	// real scenarios. Production uses the same orchestrator as the root CLI.
	lifecycleOperations scenarioapp.ScenarioOperations
	phaseRunner         scenarioapp.PhaseRunner
	deployReporter      interface {
		DeployReportByName(context.Context, string, string) (lifecycle.DeployReport, error)
	}
}

func (h *scenarioControlPlaneHandler) lifecycleService() scenarioapp.Service {
	if h.lifecycleOperations != nil {
		return scenarioapp.Service{Scenarios: h.lifecycleOperations}
	}
	return scenarioapp.Service{Scenarios: h.app.Scenarios}
}

func (h *scenarioControlPlaneHandler) ListScenarios(_ context.Context, req *connect.Request[cliv1.ListScenariosRequest]) (*connect.Response[cliv1.ScenarioListResponse], error) {
	if h == nil || h.app == nil {
		return nil, controlPlaneInternalError("control-plane app is unavailable")
	}
	result, err := (scenarioapp.Service{Scenarios: h.app.Scenarios}).List(scenarioapp.ListRequest{IncludePorts: req.Msg.GetIncludePorts()})
	if err != nil {
		return nil, controlPlaneInternalError("list scenarios", err)
	}
	items := make([]*cliv1.Scenario, 0, len(result.Items))
	for _, item := range result.Items {
		ports := make([]*cliv1.ScenarioPort, 0, len(item.Ports))
		for _, port := range item.Ports {
			ports = append(ports, &cliv1.ScenarioPort{Key: port.Key, Step: port.Step, Port: int32(port.Port), ListenerStatus: port.ListenerStatus})
		}
		healthStatus := ""
		if value, ok := item.Health.(string); ok {
			healthStatus = value
		} else if item.Health != nil {
			healthStatus = fmt.Sprint(item.Health)
		}
		items = append(items, &cliv1.Scenario{
			Name: item.Name, Description: item.Description, Version: item.Version,
			Status: item.Status, Tags: item.Tags, Path: item.Path, Ports: ports,
			HealthStatus: healthStatus,
		})
	}
	failures := make([]*cliv1.DiscoveryFailure, 0, len(result.Failures))
	for _, failure := range result.Failures {
		failures = append(failures, &cliv1.DiscoveryFailure{Kind: failure.Kind, Name: failure.Name, Path: failure.Path, Stage: failure.Stage, Error: failure.Error})
	}
	return connect.NewResponse(&cliv1.ScenarioListResponse{
		Success:   true,
		Summary:   &cliv1.ScenarioListSummary{TotalScenarios: int32(len(items)), Running: int32(result.RunningCount), Available: int32(len(items) - result.RunningCount)},
		Scenarios: items, DiscoveryFailures: failures, ObservedAt: timestamppb.Now(),
	}), nil
}

func (h *scenarioControlPlaneHandler) GetScenarioStatus(ctx context.Context, req *connect.Request[cliv1.GetScenarioStatusRequest]) (*connect.Response[cliv1.ScenarioStatusSingle], error) {
	if err := requireScenarioName(req.Msg.GetName()); err != nil {
		return nil, err
	}
	result, err := (scenarioapp.Service{Scenarios: h.app.Scenarios}).StatusContext(ctx, scenarioapp.StatusRequest{Name: req.Msg.GetName()})
	if err != nil {
		return nil, controlPlaneScenarioStatusError(err)
	}
	if result.Single == nil {
		return nil, controlPlaneInternalError("get scenario status returned no single scenario")
	}
	return connect.NewResponse(statusSingleMessage(*result.Single)), nil
}

const maxScenarioWaitSeconds = 90

func (h *scenarioControlPlaneHandler) WaitScenario(ctx context.Context, req *connect.Request[cliv1.WaitScenarioRequest]) (*connect.Response[cliv1.ScenarioWaitResponse], error) {
	if err := requireScenarioName(req.Msg.GetName()); err != nil {
		return nil, err
	}
	timeout := req.Msg.GetTimeoutSeconds()
	if timeout < 1 || timeout > maxScenarioWaitSeconds {
		return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("timeout_seconds must be between 1 and %d", maxScenarioWaitSeconds))
	}
	runner := h.phaseRunner
	if runner == nil {
		var err error
		runner, err = h.app.Services.LifecycleRunner()
		if err != nil {
			return nil, controlPlaneInternalError("create lifecycle runner", err)
		}
	}
	result, err := (scenarioapp.Service{Runner: runner}).WaitContext(ctx, scenarioapp.WaitRequest{Name: req.Msg.GetName(), OperationID: req.Msg.GetOperationId(), TimeoutSeconds: int(timeout), JSON: true})
	if err != nil {
		return nil, controlPlaneLifecycleError("wait for scenario", err)
	}
	return connect.NewResponse(&cliv1.ScenarioWaitResponse{
		Success: result.Success, Scenario: result.Scenario, Verdict: result.Verdict,
		ExitCode: int32(result.ExitCode), Source: result.Source, WaitedSeconds: int32(result.WaitedSeconds), Operation: lifecycleStartOperationMessage(result.Operation),
	}), nil
}

const (
	maxDeployArtifacts = 50
	maxDeployItems     = 100
)

func (h *scenarioControlPlaneHandler) GetScenarioDeployReport(ctx context.Context, req *connect.Request[cliv1.GetScenarioDeployReportRequest]) (*connect.Response[cliv1.ScenarioDeployReportResponse], error) {
	if err := requireScenarioName(req.Msg.GetName()); err != nil {
		return nil, err
	}
	reporter := h.deployReporter
	if reporter == nil {
		runner, err := h.app.Services.LifecycleRunner()
		if err != nil {
			return nil, controlPlaneInternalError("create lifecycle runner", err)
		}
		reporter = runner
	}
	report, err := reporter.DeployReportByName(ctx, req.Msg.GetName(), "")
	if err != nil {
		return nil, controlPlaneLifecycleError("read scenario deploy report", err)
	}
	return connect.NewResponse(projectDeployReport(report)), nil
}

// projectDeployReport strips build values, file contents, capture ids and host
// paths before a report crosses the control-plane boundary.
func projectDeployReport(report lifecycle.DeployReport) *cliv1.ScenarioDeployReportResponse {
	out := &cliv1.ScenarioDeployReportResponse{
		Success: true, Scenario: report.Scenario, Changed: report.Changed, SourceRole: report.SourceRole,
		Artifacts: make([]*cliv1.ScenarioDeployArtifactSummary, 0), ChangedPaths: make([]string, 0),
		BuildKeyNames: make([]string, 0), EnvironmentSwitchNames: make([]string, 0),
	}
	switch out.SourceRole {
	case "working_tree", "frozen_serving_tree":
	default:
		out.SourceRole = "unknown"
	}
	projection := deployReportProjection{
		response: out,
		changed:  map[string]struct{}{},
		keys:     map[string]struct{}{},
		switches: map[string]struct{}{},
	}
	if len(report.Artifacts) > maxDeployArtifacts {
		out.Truncated = true
	}
	for i, artifact := range report.Artifacts {
		if i >= maxDeployArtifacts {
			break
		}
		out.Artifacts = append(out.Artifacts, &cliv1.ScenarioDeployArtifactSummary{
			Component: boundedDeployLabel(artifact.Component, 128), CheckType: boundedDeployLabel(artifact.CheckType, 64),
			Baseline: boundedDeployLabel(artifact.Baseline, 64), Running: boundedDeployLabel(artifact.Running, 64),
		})
		projection.addArtifact(artifact)
	}
	return out
}

type deployReportProjection struct {
	response *cliv1.ScenarioDeployReportResponse
	changed  map[string]struct{}
	keys     map[string]struct{}
	switches map[string]struct{}
}

func (p *deployReportProjection) addArtifact(artifact lifecycle.DeployReportArtifact) {
	for _, file := range artifact.Files {
		path, ok := safeDeployRelativePath(file.Path)
		if ok {
			p.appendUnique(&p.response.ChangedPaths, p.changed, path)
		}
	}
	for _, key := range artifact.KeyChanges {
		p.appendUnique(&p.response.BuildKeyNames, p.keys, boundedDeployLabel(key.Name, 128))
	}
	for _, sw := range artifact.NewSwitches {
		p.appendUnique(&p.response.EnvironmentSwitchNames, p.switches, boundedDeployLabel(sw.Name, 128))
	}
	for _, sw := range artifact.SwitchesInChangedFiles {
		p.appendUnique(&p.response.EnvironmentSwitchNames, p.switches, boundedDeployLabel(sw.Name, 128))
	}
}

func (p *deployReportProjection) appendUnique(dst *[]string, seen map[string]struct{}, value string) {
	if value == "" {
		return
	}
	if _, exists := seen[value]; exists {
		return
	}
	seen[value] = struct{}{}
	if len(*dst) < maxDeployItems {
		*dst = append(*dst, value)
	} else {
		p.response.Truncated = true
	}
}

func safeDeployRelativePath(raw string) (string, bool) {
	if strings.TrimSpace(raw) == "" || strings.ContainsRune(raw, '\x00') {
		return "", false
	}
	normalized := strings.ReplaceAll(raw, "\\", "/")
	if strings.HasPrefix(normalized, "/") || (len(normalized) >= 2 && normalized[1] == ':') {
		return "", false
	}
	cleaned := filepath.ToSlash(filepath.Clean(normalized))
	if cleaned == "." || cleaned == ".." || strings.HasPrefix(cleaned, "../") {
		return "", false
	}
	return boundedDeployLabel(cleaned, 512), true
}

func boundedDeployLabel(value string, max int) string {
	if len(value) > max {
		return value[:max]
	}
	return value
}

func (h *scenarioControlPlaneHandler) GetScenarioFreshness(ctx context.Context, req *connect.Request[cliv1.GetScenarioFreshnessRequest]) (*connect.Response[cliv1.ScenarioFreshnessResponse], error) {
	if err := requireScenarioName(req.Msg.GetName()); err != nil {
		return nil, err
	}
	runner := h.phaseRunner
	if runner == nil {
		var err error
		runner, err = h.app.Services.LifecycleRunner()
		if err != nil {
			return nil, controlPlaneInternalError("create lifecycle runner", err)
		}
	}
	report, err := (scenarioapp.Service{Runner: runner}).FreshnessContext(ctx, scenarioapp.FreshnessRequest{Name: req.Msg.GetName()})
	if err != nil {
		return nil, controlPlaneInternalError("get scenario freshness", err)
	}
	checks := make([]*cliv1.ScenarioFreshnessCheck, 0, len(report.Checks))
	for _, check := range report.Checks {
		checks = append(checks, &cliv1.ScenarioFreshnessCheck{
			CheckType: check.CheckType,
			Target:    check.Target,
			Stale:     check.Stale,
			Cause:     check.Cause,
			File:      check.File,
		})
	}
	dependencies := make([]*cliv1.ScenarioFreshnessDependency, 0, len(report.Dependencies))
	for _, dependency := range report.Dependencies {
		dependencies = append(dependencies, &cliv1.ScenarioFreshnessDependency{
			Name:   dependency.Name,
			Policy: dependency.Policy,
		})
	}
	return connect.NewResponse(&cliv1.ScenarioFreshnessResponse{
		Success:      true,
		Scenario:     report.Scenario,
		Stale:        report.Stale,
		Checks:       checks,
		Dependencies: dependencies,
	}), nil
}

// brandingMessage carries the scenario's brand declaration across the RPC. A
// nil declaration stays nil so a reader can distinguish an unbranded scenario
// from one whose brand is merely unset.
func brandingMessage(branding *scenariomodel.Branding) *cliv1.ScenarioBranding {
	if branding == nil {
		return nil
	}
	return &cliv1.ScenarioBranding{Brand: branding.Brand, Targets: append([]string(nil), branding.Targets...)}
}

func controlPlaneScenarioStatusError(cause error) error {
	var compatibilityErr *scenarioruntime.SchemaCompatibilityError
	if errors.As(cause, &compatibilityErr) {
		return connect.NewError(connect.CodeFailedPrecondition, fmt.Errorf(
			"get scenario status: %w; rebuild and restart the root control plane through the supported `vrooli develop` lifecycle",
			cause,
		))
	}
	return controlPlaneInternalError("get scenario status", cause)
}

func (h *scenarioControlPlaneHandler) GetScenarioLogs(_ context.Context, req *connect.Request[cliv1.GetScenarioLogsRequest]) (*connect.Response[cliv1.ScenarioLogsResponse], error) {
	if err := requireScenarioName(req.Msg.GetName()); err != nil {
		return nil, err
	}
	tailLines, err := scenarioLogTailLines(req.Msg.GetTailLines())
	if err != nil {
		return nil, err
	}
	name := req.Msg.GetName()
	if err := requireScenarioForLogs(h, name); err != nil {
		return nil, err
	}
	paths, err := process.ScenarioLogPaths(h.app.Home, req.Msg.GetName(), req.Msg.GetStep(), req.Msg.GetPrevious(), req.Msg.GetRuntime())
	if err != nil {
		return nil, scenarioLogSelectionError(err)
	}
	logs, err := h.app.readLogSnapshots(paths, int(tailLines))
	if err != nil {
		return nil, scenarioLogReadError(err)
	}
	return connect.NewResponse(&cliv1.ScenarioLogsResponse{Success: true, Scenario: name, Logs: logs, TailLines: tailLines}), nil
}

func scenarioLogTailLines(requested int32) (int32, error) {
	lines := requested
	if lines == 0 {
		lines = 50
	}
	if _, err := logSnapshotLines(strconv.FormatInt(int64(lines), 10)); err != nil {
		return 0, connect.NewError(connect.CodeInvalidArgument, err)
	}
	return lines, nil
}

func requireScenarioForLogs(h *scenarioControlPlaneHandler, name string) error {
	_, exists, err := h.app.Scenarios.Status(name)
	if err != nil {
		return controlPlaneInternalError("get scenario logs", err)
	}
	if !exists {
		return connect.NewError(connect.CodeNotFound, fmt.Errorf("scenario %q not found", name))
	}
	return nil
}

func scenarioLogSelectionError(err error) error {
	if errors.Is(err, os.ErrNotExist) {
		return connect.NewError(connect.CodeNotFound, err)
	}
	if errors.Is(err, process.ErrLogSelectionLimit) {
		return connect.NewError(connect.CodeResourceExhausted, err)
	}
	if errors.Is(err, process.ErrInvalidLogSelector) {
		return connect.NewError(connect.CodeInvalidArgument, err)
	}
	return controlPlaneInternalError("select scenario logs", err)
}

func scenarioLogReadError(err error) error {
	if errors.Is(err, errLogSnapshotTooLarge) {
		return connect.NewError(connect.CodeResourceExhausted, err)
	}
	if errors.Is(err, os.ErrNotExist) {
		return connect.NewError(connect.CodeNotFound, err)
	}
	return controlPlaneInternalError("read scenario logs", err)
}

// Aggregate snapshots share one output bound, including file labels.
func (a *App) readLogSnapshots(paths []string, lines int) (string, error) {
	var out strings.Builder
	for _, path := range paths {
		tail, err := a.readTail(path, strconv.Itoa(lines))
		if err != nil {
			return "", err
		}
		if len(paths) > 1 {
			tail = "==> " + filepath.Base(path) + " <==\n" + tail + "\n"
		}
		if out.Len()+len(tail) > maxLogSnapshotBytes {
			return "", errLogSnapshotTooLarge
		}
		out.WriteString(tail)
	}
	return out.String(), nil
}

func (h *scenarioControlPlaneHandler) StartScenario(ctx context.Context, req *connect.Request[cliv1.StartScenarioRequest]) (*connect.Response[cliv1.ScenarioLifecycleResponse], error) {
	if err := requireScenarioName(req.Msg.GetName()); err != nil {
		return nil, err
	}
	if req.Msg.GetTimeoutSeconds() < 0 {
		return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("timeout_seconds must be nonnegative"))
	}
	items, err := h.lifecycleService().Start(scenarioapp.StartRequest{Names: []string{req.Msg.GetName()}, TimeoutSeconds: int(req.Msg.GetTimeoutSeconds()), Options: lifecycle.StartOptions{Context: ctx, CustomPath: req.Msg.GetPath(), BestEffort: req.Msg.GetBestEffort(), CleanStale: req.Msg.GetCleanStale(), ForceSetup: req.Msg.GetForce(), AcceptCredentialLoss: req.Msg.GetAcceptCredentialLoss(), DemandManaged: req.Msg.GetDemandManaged(), VariantDependencies: []string{req.Msg.GetVariantDependencies()}}})
	if err != nil {
		return nil, controlPlaneLifecycleError("start scenario", err)
	}
	return connect.NewResponse(lifecycleResponse(items)), nil
}

func (h *scenarioControlPlaneHandler) StopScenario(ctx context.Context, req *connect.Request[cliv1.StopScenarioRequest]) (*connect.Response[cliv1.ScenarioLifecycleResponse], error) {
	if err := requireScenarioName(req.Msg.GetName()); err != nil {
		return nil, err
	}
	runner := h.phaseRunner
	if runner == nil {
		var err error
		runner, err = h.app.Services.LifecycleRunner()
		if err != nil {
			return nil, controlPlaneInternalError("create lifecycle runner", err)
		}
	}
	items, err := (scenarioapp.Service{Scenarios: h.app.Scenarios, Runner: runner}).Stop(scenarioapp.StopRequest{Name: req.Msg.GetName(), Context: ctx})
	if err != nil {
		return nil, controlPlaneLifecycleError("stop scenario", err)
	}
	return connect.NewResponse(lifecycleResponse(items)), nil
}

func (h *scenarioControlPlaneHandler) RestartScenario(ctx context.Context, req *connect.Request[cliv1.RestartScenarioRequest]) (*connect.Response[cliv1.ScenarioLifecycleResponse], error) {
	if err := requireScenarioName(req.Msg.GetName()); err != nil {
		return nil, err
	}
	if req.Msg.GetTimeoutSeconds() < 0 {
		return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("timeout_seconds must be nonnegative"))
	}
	items, err := h.lifecycleService().Restart(scenarioapp.RestartRequest{Name: req.Msg.GetName(), TimeoutSeconds: int(req.Msg.GetTimeoutSeconds()), Options: lifecycle.StartOptions{Context: ctx, CustomPath: req.Msg.GetPath(), BestEffort: req.Msg.GetBestEffort(), CleanStale: req.Msg.GetCleanStale(), ForceSetup: req.Msg.GetForce(), ForceLifecycle: req.Msg.GetForceLifecycle(), LifecycleOverrideReason: req.Msg.GetLifecycleOverrideReason(), AcceptCredentialLoss: req.Msg.GetAcceptCredentialLoss(), DemandManaged: req.Msg.GetDemandManaged(), VariantDependencies: []string{req.Msg.GetVariantDependencies()}}})
	if err != nil {
		return nil, controlPlaneLifecycleError("restart scenario", err)
	}
	return connect.NewResponse(lifecycleResponse(items)), nil
}

func (h *scenarioControlPlaneHandler) SetupScenario(_ context.Context, req *connect.Request[cliv1.SetupScenarioRequest]) (*connect.Response[cliv1.ScenarioSetupResponse], error) {
	if err := requireScenarioName(req.Msg.GetName()); err != nil {
		return nil, err
	}
	runner := h.phaseRunner
	if runner == nil {
		var err error
		runner, err = h.app.Services.LifecycleRunner()
		if err != nil {
			return nil, controlPlaneInternalError("create lifecycle runner", err)
		}
	}
	result, err := (scenarioapp.Service{Runner: runner}).Setup(scenarioapp.SetupRequest{Name: req.Msg.GetName(), Opts: lifecycle.PhaseOptions{CustomPath: req.Msg.GetPath()}})
	if err != nil {
		return nil, controlPlaneInternalError("run scenario setup", err)
	}
	return connect.NewResponse(&cliv1.ScenarioSetupResponse{
		Success: true, Phase: "setup", Status: string(result.Status), Defined: result.Defined,
		Steps: &cliv1.ScenarioSetupSteps{Executed: int32(result.ExecutedSteps), Skipped: int32(result.SkippedSteps)},
	}), nil
}

func requireScenarioName(name string) error {
	if strings.TrimSpace(name) == "" {
		return connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("scenario name is required"))
	}
	return nil
}

func controlPlaneLifecycleError(operation string, err error) error {
	if errors.Is(err, context.DeadlineExceeded) {
		return connect.NewError(connect.CodeDeadlineExceeded, fmt.Errorf("%s: %w", operation, err))
	}
	if errors.Is(err, context.Canceled) {
		return connect.NewError(connect.CodeCanceled, fmt.Errorf("%s: %w", operation, err))
	}
	return controlPlaneInternalError(operation, err)
}

func controlPlaneInternalError(operation string, cause ...error) error {
	if len(cause) > 0 && cause[0] != nil {
		return connect.NewError(connect.CodeInternal, fmt.Errorf("%s: %w", operation, cause[0]))
	}
	return connect.NewError(connect.CodeInternal, fmt.Errorf("%s", operation))
}

func lifecycleResponse(items []scenarioapp.LifecycleItemOutput) *cliv1.ScenarioLifecycleResponse {
	response := &cliv1.ScenarioLifecycleResponse{Success: true, Scenarios: make([]*cliv1.ScenarioLifecycleItem, 0, len(items))}
	for _, item := range items {
		ports := make(map[string]int32, len(item.Ports))
		for key, port := range item.Ports {
			ports[key] = int32(port)
		}
		endpoints := make([]*cliv1.ScenarioEndpoint, 0, len(item.Endpoints))
		for _, endpoint := range item.Endpoints {
			endpoints = append(endpoints, &cliv1.ScenarioEndpoint{Name: endpoint.Name, Key: endpoint.Key, Description: endpoint.Description, Port: int32(endpoint.Port), Url: endpoint.URL})
		}
		response.Scenarios = append(response.Scenarios, &cliv1.ScenarioLifecycleItem{
			Name: item.Name, Status: item.Status, Health: item.Health, Ports: ports, Endpoints: endpoints,
			FailedDependencies: item.FailedDependencies, FailedResources: item.FailedResources, Verdict: item.Verdict,
			Operation: lifecycleStartOperationMessage(item.Operation),
		})
	}
	return response
}

func lifecycleStartOperationMessage(view *lifecycle.StartOperationView) *cliv1.ScenarioStartOperation {
	if view == nil {
		return nil
	}
	steps := make([]*cliv1.ScenarioStartOperationStep, 0, len(view.Steps))
	for _, step := range view.Steps {
		steps = append(steps, &cliv1.ScenarioStartOperationStep{
			Name: step.Name, Status: step.Status,
			StartedAt: renderTimestampValue(step.StartedAt), EndedAt: renderTimestamp(step.EndedAt),
			Evidence: step.Evidence,
		})
	}
	return &cliv1.ScenarioStartOperation{
		OperationId: view.OperationID, Scenario: view.Scenario, Variant: view.Variant,
		Operation: view.Operation, Status: string(view.Status), Verdict: view.Verdict, Error: view.Error,
		CurrentStep: view.CurrentStep, DependencyCurrent: view.DependencyCurrent,
		DependencyIndex: int32(view.DependencyIndex), DependencyTotal: int32(view.DependencyTotal),
		StartedAt: renderTimestampValue(view.StartedAt), FinishedAt: renderTimestamp(view.FinishedAt),
		ElapsedSeconds: int32(view.ElapsedSeconds), Steps: steps, EtaKnown: view.ETAKnown,
		EtaSeconds: int32(view.ETASeconds), RecommendedNextCheckSeconds: int32(view.RecommendedNextCheckSeconds),
		InitiatorPid: int32(view.InitiatorPID), FenceOperationId: view.FenceOperationID,
	}
}

func statusSingleMessage(output scenarioapp.StatusSingleOutput) *cliv1.ScenarioStatusSingle {
	item := output.Scenario
	startedAt := renderTimestamp(item.StartedAt)
	ports := make(map[string]int32, len(item.Ports))
	for key, port := range item.Ports {
		ports[key] = int32(port)
	}
	portBindings := make([]*cliv1.ScenarioPort, 0, len(item.PortBindings))
	for _, port := range item.PortBindings {
		portBindings = append(portBindings, &cliv1.ScenarioPort{
			Key: port.Key, Step: port.Step, Port: int32(port.Port), ListenerStatus: port.ListenerStatus,
		})
	}
	health := structpb.NewNullValue()
	if item.Health != nil {
		if value, err := cliout.NewJSONValue(item.Health); err == nil {
			health = value
		}
	}
	processRecords := make([]*cliv1.ScenarioProcessRecord, 0, len(output.Runtime.ProcessInfo))
	for _, record := range output.Runtime.ProcessInfo {
		processRecords = append(processRecords, &cliv1.ScenarioProcessRecord{
			Pid: int32(record.PID), Pgid: int32(record.PGID), ProcessId: record.ProcessID,
			Phase: record.Phase, Scenario: record.Scenario, Step: record.Step,
			Command: record.Command, WorkingDir: record.WorkingDir, LogFile: record.LogFile,
			Port: int32(record.Port), StartedAt: renderTimestampValue(record.StartedAt), Status: record.Status,
		})
	}
	return &cliv1.ScenarioStatusSingle{
		Success: true,
		Scenario: &cliv1.ScenarioStatusItem{
			Name: item.Name, DisplayName: item.DisplayName, Description: item.Description, Tags: item.Tags,
			Status: item.Status, Processes: int32(item.Processes), Runtime: item.Runtime, StartedAt: startedAt,
			Ports: ports, PortBindings: portBindings, HealthStatus: health, HealthError: item.HealthError,
			BuildIdentity: item.BuildIdentity, RuntimeReleaseId: item.RuntimeReleaseID,
			RuntimeReleaseOperationId: item.RuntimeReleaseOperationID, StartOperationId: item.StartOperationID,
			StartOperation: lifecycleStartOperationMessage(item.StartOperation),
			NextAction:     scenarioNextActionMessage(item.NextAction),
		},
		Info:    &cliv1.ScenarioInfoData{Name: output.Info.Name, DisplayName: output.Info.DisplayName, Description: output.Info.Description, Version: output.Info.Version, Type: output.Info.Type, Category: output.Info.Category, Tags: output.Info.Tags, Path: output.Info.Path, ServicePath: output.Info.ServicePath, SandboxRedirected: output.Info.SandboxRedirect, ConfigVersion: output.Info.ConfigVersion, LifecycleVersion: output.Info.LifecycleVersion, Branding: brandingMessage(output.Info.Branding)},
		Runtime: &cliv1.ScenarioRuntimeData{Status: output.Runtime.Status, Processes: int32(output.Runtime.Processes), Runtime: output.Runtime.Runtime, StartedAt: renderTimestamp(output.Runtime.StartedAt), Ports: ports, ProcessRecords: processRecords, ListPorts: portBindings, BuildIdentity: output.Runtime.BuildIdentity},
	}
}

func scenarioNextActionMessage(action scenarioapp.NextAction) *cliv1.ScenarioNextAction {
	kind := cliv1.ScenarioNextActionKind_SCENARIO_NEXT_ACTION_KIND_UNSPECIFIED
	switch action.Kind {
	case scenarioapp.NextActionObserve:
		kind = cliv1.ScenarioNextActionKind_SCENARIO_NEXT_ACTION_KIND_OBSERVE
	case scenarioapp.NextActionWait:
		kind = cliv1.ScenarioNextActionKind_SCENARIO_NEXT_ACTION_KIND_WAIT
	case scenarioapp.NextActionStart:
		kind = cliv1.ScenarioNextActionKind_SCENARIO_NEXT_ACTION_KIND_START
	case scenarioapp.NextActionRetry:
		kind = cliv1.ScenarioNextActionKind_SCENARIO_NEXT_ACTION_KIND_RETRY
	case scenarioapp.NextActionRetryStop:
		kind = cliv1.ScenarioNextActionKind_SCENARIO_NEXT_ACTION_KIND_RETRY_STOP
	case scenarioapp.NextActionUnknown:
		kind = cliv1.ScenarioNextActionKind_SCENARIO_NEXT_ACTION_KIND_UNKNOWN
	}
	return &cliv1.ScenarioNextAction{Kind: kind, ReasonCode: string(action.ReasonCode), OperationId: action.OperationID}
}

func renderTimestamp(value *time.Time) string {
	if value == nil {
		return ""
	}
	return renderTimestampValue(*value)
}

func renderTimestampValue(value time.Time) string {
	if value.Equal(time.Time{}) {
		return ""
	}
	return value.UTC().Format(time.RFC3339Nano)
}

var _ cliv1connect.ScenarioControlPlaneServiceHandler = (*scenarioControlPlaneHandler)(nil)
