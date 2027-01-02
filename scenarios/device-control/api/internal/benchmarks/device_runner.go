package benchmarks

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/agentgraph"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/control"
	internalflows "github.com/vrooli/vrooli/scenarios/device-control/api/internal/flows"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
)

// DeviceAgentTarget is one reachable live device matched to a benchmark
// surface. Selection stays explicit in trial evidence.
type DeviceAgentTarget struct {
	ID      string
	Name    string
	Surface string
}

// DeviceAgentRequest is one bounded live agent trial. It carries the resolved
// controller runtime plus the benchmark-owned goal and terminal assertion.
type DeviceAgentRequest struct {
	DeviceID                string
	Goal                    string
	Actor                   string
	PlanningMode            string
	ObservationPreference   string
	InferenceProfile        string
	MaxIterations           int
	MaxDurationMS           int
	PlannerTimeoutMS        int
	PlannerMaxOutputTokens  int
	NavigationMemory        string
	Graph                   map[string]any
	ExpectSelectedControl   string
	ExpectForegroundPackage string
	ExpectScreenState       string
}

// DeviceAgentResult is the measured outcome of one live agent trial.
type DeviceAgentResult struct {
	GoalVerified      bool
	State             string
	Disposition       string
	Reason            string
	WallMS            int64
	ActionAttempts    int
	ActionCompletions int
	PlannerCalls      int
	InferenceCalls    int
	InputTokens       int
	OutputTokens      int
	CostMicros        int64
	ObservationCalls  int
	DirectRouteSteps  int
	Details           map[string]any
}

// DeviceAgentBackend executes bounded agent goals on live devices. Benchmark
// execution depends on this narrow seam; production supplies the control
// service adapter and tests inject fakes.
type DeviceAgentBackend interface {
	ResolveDeviceForSurface(ctx context.Context, surface string) (DeviceAgentTarget, error)
	RunDeviceAgent(ctx context.Context, request DeviceAgentRequest) (DeviceAgentResult, error)
	ResetDeviceHome(ctx context.Context, deviceID, actor string) error
}

// AgentSessionRunner runs device benchmarks through the bounded live agent
// runtime using the selected agent-session controller configuration.
type AgentSessionRunner struct {
	Backend DeviceAgentBackend
	Owner   string
}

func (r *AgentSessionRunner) Gate(ctx context.Context, benchmark Benchmark, controller ControllerSpec) error {
	if controller.Kind != ControllerAgentSession {
		return fmt.Errorf("agent-session runner requires %s, not %q", ControllerAgentSession, controller.Kind)
	}
	if benchmark.Family != FamilyDevice || benchmark.Live == nil {
		return fmt.Errorf("benchmark %q has no live device task", benchmark.ID)
	}
	if err := ValidateLiveTask(*benchmark.Live); err != nil {
		return err
	}
	if _, err := RuntimeFromController(controller); err != nil {
		return err
	}
	source, err := NormalizeMetricSource(benchmark.Metric.Source)
	if err != nil || !TelemetryMetricSource(source) {
		return fmt.Errorf("live device benchmark %q requires a telemetry metric source (%s, %s, or %s)", benchmark.ID, MetricSourceWallMS, MetricSourceActionsPerSecond, MetricSourceInferenceCalls)
	}
	reset := strings.ToLower(strings.TrimSpace(benchmark.Protocol.Reset))
	if reset != "" && reset != "none" && reset != "home" {
		return fmt.Errorf("device benchmark %q reset must be home or none, not %q", benchmark.ID, benchmark.Protocol.Reset)
	}
	if r == nil || r.Backend == nil {
		return fmt.Errorf("agent-session controller is unavailable; no device agent backend is configured")
	}
	if _, err := r.Backend.ResolveDeviceForSurface(ctx, benchmark.Surface); err != nil {
		return fmt.Errorf("agent-session device for surface %q: %w", benchmark.Surface, err)
	}
	return nil
}

func (r *AgentSessionRunner) Execute(ctx context.Context, trial TrialSpec) (TrialResult, error) {
	if r == nil || r.Backend == nil {
		return TrialResult{}, fmt.Errorf("agent-session controller is unavailable; no device agent backend is configured")
	}
	if trial.Benchmark.Family != FamilyDevice || trial.Benchmark.Live == nil {
		return TrialResult{}, fmt.Errorf("benchmark %q has no live device task", trial.Benchmark.ID)
	}
	runtime, err := RuntimeFromController(trial.Controller)
	if err != nil {
		return TrialResult{}, err
	}
	target, err := r.Backend.ResolveDeviceForSurface(ctx, trial.Benchmark.Surface)
	if err != nil {
		return TrialResult{}, fmt.Errorf("agent-session device for surface %q: %w", trial.Benchmark.Surface, err)
	}
	actor := "benchmark:" + trial.ExperimentID + ":" + trial.Controller.EffectiveID()
	if strings.EqualFold(strings.TrimSpace(trial.Benchmark.Protocol.Reset), "home") {
		if err := r.Backend.ResetDeviceHome(ctx, target.ID, actor); err != nil {
			return TrialResult{}, fmt.Errorf("reset device home: %w", err)
		}
	}
	started := time.Now()
	result, err := r.Backend.RunDeviceAgent(ctx, DeviceAgentRequest{
		DeviceID: target.ID, Goal: trial.Benchmark.Live.Goal, Actor: actor,
		PlanningMode: runtime.PlanningMode, ObservationPreference: runtime.ObservationPreference,
		InferenceProfile: runtime.InferenceProfile,
		MaxIterations:    runtime.MaxIterations, MaxDurationMS: runtime.MaxDurationMS,
		PlannerTimeoutMS: runtime.PlannerTimeoutMS, PlannerMaxOutputTokens: runtime.PlannerMaxOutputTokens,
		NavigationMemory: runtime.NavigationMemory, Graph: runtime.Graph,
		ExpectSelectedControl:   trial.Benchmark.Live.ExpectSelectedControl,
		ExpectForegroundPackage: trial.Benchmark.Live.ExpectForegroundPackage,
		ExpectScreenState:       trial.Benchmark.Live.ExpectScreenState,
	})
	measured := time.Since(started).Milliseconds()
	if err != nil {
		return TrialResult{}, err
	}
	wallMS := result.WallMS
	if wallMS <= 0 {
		wallMS = measured
	}
	metric := TelemetryMetricValue(trial.Benchmark.Metric, wallMS, result.ActionAttempts, result.InferenceCalls)
	if metric == nil {
		return TrialResult{}, fmt.Errorf("benchmark %q metric cannot be derived from execution telemetry", trial.Benchmark.ID)
	}
	details := map[string]any{
		"device_id": target.ID, "device_name": target.Name,
		"planning_mode": runtime.PlanningMode, "observation_preference": runtime.ObservationPreference,
		"inference_profile":  runtime.InferenceProfile,
		"planner_timeout_ms": runtime.PlannerTimeoutMS, "planner_max_output_tokens": runtime.PlannerMaxOutputTokens,
		"navigation_memory": runtime.NavigationMemory,
		"goal_verified":     result.GoalVerified, "direct_route_steps": result.DirectRouteSteps,
	}
	for key, value := range result.Details {
		details[key] = value
	}
	reason := strings.TrimSpace(result.Reason)
	outcome := OutcomeFailed
	if result.GoalVerified {
		outcome = OutcomePassed
	} else if reason == "" {
		reason = "goal not verified"
	}
	return TrialResult{
		BenchmarkID: trial.Benchmark.ID, ControllerID: trial.Controller.EffectiveID(), Trial: trial.Trial,
		Outcome: outcome, Metric: metric, Success: result.GoalVerified, Reason: reason,
		WallMS: wallMS, Actions: result.ActionAttempts, ObservationCalls: result.ObservationCalls,
		InferenceCalls: result.InferenceCalls, InputTokens: result.InputTokens, OutputTokens: result.OutputTokens,
		CostMicros: result.CostMicros, Evidence: details,
	}, nil
}

// ControlDeviceAgentBackend adapts Device Control's live control service to
// the benchmark runner seam. Device probing, leases, planning policy and
// independent outcome verification stay owned by the control service.
type ControlDeviceAgentBackend struct {
	Service *control.Service
}

func (b *ControlDeviceAgentBackend) ResolveDeviceForSurface(ctx context.Context, surface string) (DeviceAgentTarget, error) {
	if b == nil || b.Service == nil {
		return DeviceAgentTarget{}, fmt.Errorf("device control service is unavailable")
	}
	_ = b.Service.Devices(ctx)
	return resolveDeviceForSurface(b.Service.ActionableDevices(), surface)
}

func resolveDeviceForSurface(devices []control.Device, surface string) (DeviceAgentTarget, error) {
	surface = strings.ToLower(strings.TrimSpace(surface))
	candidates := make([]control.Device, 0, len(devices))
	for _, device := range devices {
		if strings.TrimSpace(device.ID) == "" || strings.EqualFold(strings.TrimSpace(device.Status), "unreachable") || strings.EqualFold(strings.TrimSpace(device.Health), strategy.HealthUnreachable) {
			continue
		}
		if deviceMatchesSurface(device, surface) {
			candidates = append(candidates, device)
		}
	}
	if len(candidates) == 0 {
		return DeviceAgentTarget{}, fmt.Errorf("no reachable %q device is available; connect and authorize a device for this surface", surface)
	}
	sort.Slice(candidates, func(i, j int) bool { return candidates[i].ID < candidates[j].ID })
	selected := candidates[0]
	return DeviceAgentTarget{ID: selected.ID, Name: selected.Name, Surface: surface}, nil
}

func deviceMatchesSurface(device control.Device, surface string) bool {
	onboarding := strings.ToLower(strings.TrimSpace(device.OnboardingKind))
	strategyID := strings.ToLower(strings.TrimSpace(device.StrategyID))
	switch surface {
	case "android":
		return onboarding == "android" || onboarding == "android-phone" || (onboarding == "" && strings.Contains(strategyID, "android") && !strings.Contains(strategyID, "tv"))
	case "android-tv":
		return onboarding == "google-tv" || strings.Contains(onboarding, "tv") || strings.Contains(strategyID, "tv")
	case "desktop":
		return onboarding == "desktop" || strings.Contains(strategyID, "desktop")
	case "ios":
		return strings.HasPrefix(onboarding, "ios") || strings.Contains(strategyID, "ios")
	default:
		if surface == "" {
			return false
		}
		return onboarding == surface || strategyID == surface
	}
}

func (b *ControlDeviceAgentBackend) RunDeviceAgent(ctx context.Context, request DeviceAgentRequest) (DeviceAgentResult, error) {
	if b == nil || b.Service == nil {
		return DeviceAgentResult{}, fmt.Errorf("device control service is unavailable")
	}
	policy, err := internalflows.AgentPolicyWithRunBounds(request.MaxIterations, request.MaxDurationMS)
	if err != nil {
		return DeviceAgentResult{}, err
	}
	if strings.TrimSpace(request.ObservationPreference) != "" {
		policy.ObservationPreference = request.ObservationPreference
	}
	var graphSpec *agentgraph.Spec
	if len(request.Graph) > 0 {
		spec, err := control.DecodeLiveGraphSpec(request.Graph)
		if err != nil {
			return DeviceAgentResult{}, fmt.Errorf("live graph runtime: %w", err)
		}
		graphSpec = &spec
	}
	ctx, err = internalflows.WithAgentRuntimeOptions(ctx, internalflows.AgentRuntimeOptions{
		PlannerTimeoutMS:       request.PlannerTimeoutMS,
		PlannerMaxOutputTokens: request.PlannerMaxOutputTokens,
		NavigationMemory:       request.NavigationMemory,
		InferenceProfile:       request.InferenceProfile,
		GraphSpec:              graphSpec,
	})
	if err != nil {
		return DeviceAgentResult{}, err
	}
	mode := control.AgentPlanningMode(strings.TrimSpace(request.PlanningMode))
	if mode == "" {
		mode = control.AgentPlanningAutomatic
	}
	started := time.Now()
	run, err := b.Service.StartAgentWithPlanningMode(ctx, request.Goal, request.DeviceID, request.Actor, true, false, policy, false,
		control.AgentOutcomeAssertions{
			SelectedControl:   request.ExpectSelectedControl,
			ForegroundPackage: request.ExpectForegroundPackage,
			ScreenState:       request.ExpectScreenState,
		}, mode)
	if err != nil {
		return DeviceAgentResult{}, err
	}
	wallMS := run.DurationMS
	if wallMS <= 0 {
		wallMS = time.Since(started).Milliseconds()
	}
	result := DeviceAgentResult{
		GoalVerified: run.GoalVerified, State: run.State, Disposition: run.Result.Disposition,
		WallMS: wallMS, ActionAttempts: run.ActionAttempts, ActionCompletions: run.ActionCompletions,
		PlannerCalls: run.PlannerCalls, InferenceCalls: len(run.InferenceCalls),
		DirectRouteSteps: run.StageMetrics.DirectRouteSteps,
		ObservationCalls: run.StageMetrics.VisualObservationCalls + run.StageMetrics.SemanticObservationCalls + run.StageMetrics.StateObservationReads,
	}
	for _, call := range run.InferenceCalls {
		if call.InputTokens != nil {
			result.InputTokens += int(*call.InputTokens)
		}
		if call.OutputTokens != nil {
			result.OutputTokens += int(*call.OutputTokens)
		}
		if call.CostMicros != nil {
			result.CostMicros += *call.CostMicros
		}
	}
	if !run.GoalVerified && len(run.Result.Chapters) > 0 {
		result.Reason = run.Result.Chapters[len(run.Result.Chapters)-1].Message
	}
	result.Details = map[string]any{
		"state": run.State, "disposition": run.Result.Disposition,
		"observation_policy": run.StageMetrics.ObservationPolicy,
		"observation_ms":     run.StageMetrics.ObservationMS, "decision_ms": run.StageMetrics.DecisionMS,
		"action_ms": run.StageMetrics.ActionMS, "verification_ms": run.StageMetrics.VerificationMS,
	}
	if run.StageMetrics.Graph != nil {
		result.Details["graph"] = run.StageMetrics.Graph
		result.Details["graph_spec_hash"] = run.StageMetrics.GraphSpecHash
		result.Details["graph_used_gateway"] = run.StageMetrics.GraphUsedGateway
	}
	return result, nil
}

func (b *ControlDeviceAgentBackend) ResetDeviceHome(ctx context.Context, deviceID, actor string) error {
	if b == nil || b.Service == nil {
		return fmt.Errorf("device control service is unavailable")
	}
	lease, err := b.Service.AcquireContext(ctx, deviceID, actor, 2*time.Minute)
	if err != nil {
		return err
	}
	defer func() { _, _ = b.Service.ReleaseContext(context.Background(), lease.ID) }()
	result, err := b.Service.RunWithLease(ctx, control.Flow{
		ID: "benchmark-reset-home", Name: "benchmark reset home",
		Steps: []control.Step{{ID: "home", Kind: "key", Target: "KEYCODE_HOME"}},
	}, deviceID, actor, lease.LeaseToken)
	if err != nil {
		return err
	}
	if result.Disposition != "passed" {
		return fmt.Errorf("reset home disposition was %q", result.Disposition)
	}
	return nil
}
