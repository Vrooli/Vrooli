package control

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	internalflows "github.com/vrooli/vrooli/scenarios/device-control/api/internal/flows"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/routecapture"
)

type fakeRouteCaptureSink struct {
	mu        sync.Mutex
	bindErr   error
	recordErr error
	runtime   routecapture.Runtime
	metric    *routecapture.Metric
	outcomes  []routecapture.Outcome
}

func (f *fakeRouteCaptureSink) BindRouteDecision(_ context.Context, decisionID string) (routecapture.Binding, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.bindErr != nil {
		return routecapture.Binding{}, f.bindErr
	}
	if decisionID == "missing" {
		return routecapture.Binding{}, routecapture.ErrDecisionNotFound
	}
	metric := routecapture.Metric{Name: "score", Unit: "points", Direction: "higher"}
	if f.metric != nil {
		metric = *f.metric
	}
	return routecapture.Binding{
		DecisionID: decisionID, BenchmarkID: "sample", PolicyID: "context-nearest",
		SelectedConfigKey: "model", Metric: metric,
	}, nil
}

func (f *fakeRouteCaptureSink) ResolveRouteRuntime(ctx context.Context, decisionID string) (routecapture.Binding, routecapture.Runtime, error) {
	binding, err := f.BindRouteDecision(ctx, decisionID)
	if err != nil {
		return routecapture.Binding{}, routecapture.Runtime{}, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	return binding, f.runtime, nil
}

func (f *fakeRouteCaptureSink) RecordRouteOutcome(_ context.Context, outcome routecapture.Outcome) (routecapture.Receipt, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.recordErr != nil {
		return routecapture.Receipt{}, f.recordErr
	}
	f.outcomes = append(f.outcomes, outcome)
	return routecapture.Receipt{
		FeedbackID: "feedback-1", DecisionID: outcome.DecisionID,
		Source: outcome.Source, SourceID: outcome.SourceID,
		Reward: 0.75, Regret: 0.25, ModelVersion: 2,
	}, nil
}

func TestFlowRouteCaptureBindsBeforeRunAndRecordsOutcome(t *testing.T) {
	svc, fixture := sessionTestService(t)
	sink := &fakeRouteCaptureSink{}
	svc.SetRouteOutcomeSink(sink)
	metric := 42.0
	flow := Flow{Steps: []Step{{ID: "home", Kind: "key", Target: "KEYCODE_HOME"}}}

	result, err := svc.RunWithRouteCapture(context.Background(), flow, "session-device", "operator", "", false, &routecapture.Request{
		DecisionID: "decision-1", Metric: &metric, Note: "live flow",
	})
	require.NoError(t, err)
	require.Equal(t, "passed", result.Disposition)
	require.NotNil(t, result.RouteCapture)
	require.Equal(t, "feedback-1", result.RouteCapture.FeedbackID)
	require.Equal(t, "sample", result.RouteCapture.BenchmarkID)
	require.Equal(t, "flow", result.RouteCapture.Source)
	require.Equal(t, result.RunID, result.RouteCapture.SourceID)
	require.NotNil(t, result.RouteCapture.Reward)
	require.InDelta(t, 0.75, *result.RouteCapture.Reward, 1e-9)
	require.NotNil(t, result.RouteCapture.Regret)
	require.InDelta(t, 0.25, *result.RouteCapture.Regret, 1e-9)
	require.Equal(t, 2, result.RouteCapture.ModelVersion)
	require.Len(t, sink.outcomes, 1)
	outcome := sink.outcomes[0]
	require.Equal(t, "decision-1", outcome.DecisionID)
	require.True(t, outcome.Success)
	require.NotNil(t, outcome.Metric)
	require.Equal(t, 42.0, *outcome.Metric)
	require.Equal(t, 1, outcome.Actions)
	require.Equal(t, "live flow", outcome.Note)
	require.GreaterOrEqual(t, outcome.WallMS, int64(0))
	require.NotEmpty(t, fixture.Calls())
}

func TestFlowRouteCaptureFailsClosedAndDoesNotMaskOutcome(t *testing.T) {
	svc, fixture := sessionTestService(t)
	sink := &fakeRouteCaptureSink{}
	svc.SetRouteOutcomeSink(sink)
	flow := Flow{Steps: []Step{{ID: "home", Kind: "key", Target: "KEYCODE_HOME"}}}

	_, err := svc.RunWithRouteCapture(context.Background(), flow, "session-device", "operator", "", false, &routecapture.Request{DecisionID: "missing"})
	require.ErrorIs(t, err, routecapture.ErrDecisionNotFound)
	require.Empty(t, fixture.Calls(), "unknown route decision must fail before any device action")

	preview := Flow{SuppressActuation: true, Steps: []Step{{ID: "home", Kind: "key", Target: "KEYCODE_HOME"}}}
	_, err = svc.RunWithRouteCapture(context.Background(), preview, "session-device", "operator", "", false, &routecapture.Request{DecisionID: "decision-1"})
	require.ErrorIs(t, err, routecapture.ErrInvalidRequest)
	require.Empty(t, fixture.Calls())

	sink.recordErr = errors.New("feedback store unavailable")
	result, err := svc.RunWithRouteCapture(context.Background(), flow, "session-device", "operator", "", false, &routecapture.Request{DecisionID: "decision-1"})
	require.NoError(t, err)
	require.Equal(t, "passed", result.Disposition)
	require.NotNil(t, result.RouteCapture)
	require.Contains(t, result.RouteCapture.Error, "feedback store unavailable")
}

type routeCapturePlanner struct {
	mu    sync.Mutex
	calls int
}

func (p *routeCapturePlanner) Plan(context.Context, internalflows.AgentWorld) (internalflows.AgentPlan, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.calls++
	if p.calls == 1 {
		return internalflows.AgentPlan{StepKind: "key", Value: "KEYCODE_HOME"}, nil
	}
	return internalflows.AgentPlan{GoalMet: true}, nil
}

func TestAgentSessionRouteCaptureRecordsRunOutcome(t *testing.T) {
	svc, _ := sessionTestService(t)
	sink := &fakeRouteCaptureSink{}
	svc.SetRouteOutcomeSink(sink)
	svc.SetAgentPlanner(&routeCapturePlanner{})
	sink.runtime = routecapture.Runtime{
		PlanningMode: routecapture.PlanningModeAutomatic, ObservationPreference: routecapture.ObservationSemanticOnly,
		MaxIterations: 3, MaxDurationMS: 5000,
		PlannerTimeoutMS: 4000, PlannerMaxOutputTokens: 128, NavigationMemory: routecapture.NavigationMemoryDisabled,
	}
	ctx := context.Background()
	session, err := svc.CreateAgentSession(ctx, AgentSessionCreateInput{
		Owner: "operator", DeviceID: "session-device", Goal: "Inspect the app", Modalities: []string{"state"},
	})
	require.NoError(t, err)
	metric := 17.5
	started, err := svc.StartAgentSessionRun(ctx, "operator", session.ID, AgentSessionRunInput{
		ExpectedRevision: sessionRevision(t, svc, "operator", session.ID), SkillAvailable: true,
		ExpectForegroundPkg: "com.example.app",
		Route:               &routecapture.Request{DecisionID: "decision-2", Metric: &metric, Note: "session run"},
	})
	require.NoError(t, err)
	require.NotEmpty(t, started.ActiveRunID)
	runID := started.ActiveRunID

	var final AgentSession
	require.Eventually(t, func() bool {
		snapshot, getErr := svc.GetAgentSession("operator", session.ID)
		if getErr != nil || len(snapshot.Runs) != 1 || snapshot.Runs[0].State == "running" {
			return false
		}
		final = snapshot
		return snapshot.Runs[0].RouteCapture != nil
	}, 5*time.Second, 20*time.Millisecond)
	summary := final.Runs[0]
	require.Equal(t, "completed", summary.State, summary.Error)
	require.True(t, summary.GoalVerified)
	require.Equal(t, "decision-2", summary.RouteDecisionID)
	require.NotNil(t, summary.Runtime)
	require.Equal(t, routecapture.PlanningModeAutomatic, summary.Runtime.PlanningMode)
	require.Equal(t, routecapture.ObservationSemanticOnly, summary.Runtime.ObservationPreference)
	require.Equal(t, 3, summary.Runtime.MaxIterations)
	require.Equal(t, 5000, summary.Runtime.MaxDurationMS)
	require.Equal(t, 4000, summary.Runtime.PlannerTimeoutMS)
	require.Equal(t, 128, summary.Runtime.PlannerMaxOutputTokens)
	require.Equal(t, routecapture.NavigationMemoryDisabled, summary.Runtime.NavigationMemory)
	require.NotNil(t, summary.RouteCapture)
	require.Equal(t, "feedback-1", summary.RouteCapture.FeedbackID)
	require.Equal(t, "agent-session", summary.RouteCapture.Source)
	require.Equal(t, session.ID+"/"+runID, summary.RouteCapture.SourceID)
	require.Len(t, sink.outcomes, 1)
	outcome := sink.outcomes[0]
	require.True(t, outcome.Success)
	require.Equal(t, 17.5, *outcome.Metric)
	require.Equal(t, 1, outcome.Actions)
	require.Equal(t, "session run", outcome.Note)
	eventTypes := map[string]bool{}
	foundRuntimeDetail := false
	for _, event := range final.Events {
		eventTypes[event.Type] = true
		if event.Type == "run_started" && event.Detail["planner_timeout_ms"] == 4000 && event.Detail["planner_max_output_tokens"] == 128 && event.Detail["navigation_memory"] == routecapture.NavigationMemoryDisabled {
			foundRuntimeDetail = true
		}
	}
	require.True(t, foundRuntimeDetail, "run_started must surface planner limits and navigation-memory mode")
	require.True(t, eventTypes["route_capture"])
}

func TestAgentSessionRouteCaptureFailsBeforeStartingRun(t *testing.T) {
	svc, _ := sessionTestService(t)
	sink := &fakeRouteCaptureSink{}
	svc.SetRouteOutcomeSink(sink)
	ctx := context.Background()
	session, err := svc.CreateAgentSession(ctx, AgentSessionCreateInput{
		Owner: "operator", DeviceID: "session-device", Goal: "Inspect the app", Modalities: []string{"state"},
	})
	require.NoError(t, err)
	_, err = svc.StartAgentSessionRun(ctx, "operator", session.ID, AgentSessionRunInput{
		ExpectedRevision: sessionRevision(t, svc, "operator", session.ID), SkillAvailable: true,
		Route: &routecapture.Request{DecisionID: "missing"},
	})
	require.ErrorIs(t, err, routecapture.ErrDecisionNotFound)
	unchanged, err := svc.GetAgentSession("operator", session.ID)
	require.NoError(t, err)
	require.Empty(t, unchanged.Runs)
	require.Empty(t, sink.outcomes)
}

func TestAgentSessionRouteCaptureRejectsConflictingRuntimeBeforeRun(t *testing.T) {
	svc, _ := sessionTestService(t)
	sink := &fakeRouteCaptureSink{runtime: routecapture.Runtime{
		PlanningMode: routecapture.PlanningModeDirect, MaxIterations: 2,
		PlannerTimeoutMS: 4000, PlannerMaxOutputTokens: 128, NavigationMemory: routecapture.NavigationMemoryDisabled,
	}}
	svc.SetRouteOutcomeSink(sink)
	svc.SetAgentPlanner(&routeCapturePlanner{})
	ctx := context.Background()
	session, err := svc.CreateAgentSession(ctx, AgentSessionCreateInput{
		Owner: "operator", DeviceID: "session-device", Goal: "Inspect the app", Modalities: []string{"state"},
	})
	require.NoError(t, err)

	_, err = svc.StartAgentSessionRun(ctx, "operator", session.ID, AgentSessionRunInput{
		ExpectedRevision: sessionRevision(t, svc, "operator", session.ID), SkillAvailable: true,
		PlanningMode: routecapture.PlanningModeAutomatic,
		Route:        &routecapture.Request{DecisionID: "decision-3"},
	})
	require.ErrorIs(t, err, routecapture.ErrRuntimeConflict)
	_, err = svc.StartAgentSessionRun(ctx, "operator", session.ID, AgentSessionRunInput{
		ExpectedRevision: sessionRevision(t, svc, "operator", session.ID), SkillAvailable: true,
		MaxIterations: 5,
		Route:         &routecapture.Request{DecisionID: "decision-3"},
	})
	require.ErrorIs(t, err, routecapture.ErrRuntimeConflict)
	for name, input := range map[string]AgentSessionRunInput{
		"planner timeout":    {ExpectedRevision: sessionRevision(t, svc, "operator", session.ID), SkillAvailable: true, PlannerTimeoutMS: 9000, Route: &routecapture.Request{DecisionID: "decision-3"}},
		"planner max tokens": {ExpectedRevision: sessionRevision(t, svc, "operator", session.ID), SkillAvailable: true, PlannerMaxOutputTokens: 512, Route: &routecapture.Request{DecisionID: "decision-3"}},
		"navigation memory":  {ExpectedRevision: sessionRevision(t, svc, "operator", session.ID), SkillAvailable: true, NavigationMemory: routecapture.NavigationMemoryAuto, Route: &routecapture.Request{DecisionID: "decision-3"}},
	} {
		_, err = svc.StartAgentSessionRun(ctx, "operator", session.ID, input)
		require.ErrorIs(t, err, routecapture.ErrRuntimeConflict, name)
	}
	unchanged, err := svc.GetAgentSession("operator", session.ID)
	require.NoError(t, err)
	require.Empty(t, unchanged.Runs)
	require.Empty(t, sink.outcomes)
}

func TestAgentSessionSelectedRuntimeSetsPlanningMode(t *testing.T) {
	svc, _ := sessionTestService(t)
	sink := &fakeRouteCaptureSink{runtime: routecapture.Runtime{PlanningMode: routecapture.PlanningModeDirect}}
	svc.SetRouteOutcomeSink(sink)
	svc.SetAgentPlanner(&routeCapturePlanner{})
	ctx := context.Background()
	session, err := svc.CreateAgentSession(ctx, AgentSessionCreateInput{
		Owner: "operator", DeviceID: "session-device", Goal: "Inspect the app", Modalities: []string{"state"},
	})
	require.NoError(t, err)
	_, err = svc.StartAgentSessionRun(ctx, "operator", session.ID, AgentSessionRunInput{
		ExpectedRevision: sessionRevision(t, svc, "operator", session.ID), SkillAvailable: true,
		ExpectForegroundPkg: "com.example.app",
		Route:               &routecapture.Request{DecisionID: "decision-4"},
	})
	require.NoError(t, err)
	var final AgentSession
	require.Eventually(t, func() bool {
		snapshot, getErr := svc.GetAgentSession("operator", session.ID)
		if getErr != nil || len(snapshot.Runs) != 1 || snapshot.Runs[0].State == "running" {
			return false
		}
		final = snapshot
		return true
	}, 5*time.Second, 20*time.Millisecond)
	require.Equal(t, "completed", final.Runs[0].State, final.Runs[0].Error)
	require.NotNil(t, final.Runs[0].Runtime)
	require.Equal(t, routecapture.PlanningModeDirect, final.Runs[0].Runtime.PlanningMode)
	foundPlanning := false
	for _, event := range final.Events {
		if event.Type == "run_started" && event.Detail["planning_mode"] == "direct" {
			foundPlanning = true
		}
	}
	require.True(t, foundPlanning)
}

func TestFlowRouteCaptureDerivesDeclaredTelemetryMetric(t *testing.T) {
	svc, _ := sessionTestService(t)
	sink := &fakeRouteCaptureSink{metric: &routecapture.Metric{
		Name: "wall_ms", Unit: "ms", Direction: "lower", Source: routecapture.MetricSourceWallMS,
	}}
	svc.SetRouteOutcomeSink(sink)
	flow := Flow{Steps: []Step{{ID: "home", Kind: "key", Target: "KEYCODE_HOME"}}}
	result, err := svc.RunWithRouteCapture(context.Background(), flow, "session-device", "operator", "", false, &routecapture.Request{
		DecisionID: "decision-telemetry",
	})
	require.NoError(t, err)
	require.NotNil(t, result.RouteCapture)
	require.NotNil(t, result.RouteCapture.Metric)
	require.NotNil(t, result.RouteCapture.Reward)
	require.Len(t, sink.outcomes, 1)
	require.NotNil(t, sink.outcomes[0].Metric)
	require.Equal(t, float64(sink.outcomes[0].WallMS), *sink.outcomes[0].Metric)
}

func TestAgentSessionRouteGraphRuntimeValidatesAndRejectsConflicts(t *testing.T) {
	svc, _ := sessionTestService(t)
	graph := liveGraphCascadeDocument()
	sink := &fakeRouteCaptureSink{runtime: routecapture.Runtime{
		PlanningMode: routecapture.PlanningModeAutomatic, ObservationPreference: routecapture.ObservationSemanticOnly,
		MaxIterations: 2, MaxDurationMS: 5000, Graph: graph,
	}}
	svc.SetRouteOutcomeSink(sink)
	ctx := context.Background()
	session, err := svc.CreateAgentSession(ctx, AgentSessionCreateInput{
		Owner: "operator", DeviceID: "session-device", Goal: "Inspect the app", Modalities: []string{"state"},
	})
	require.NoError(t, err)
	other := map[string]any{"output": "verify", "nodes": []any{map[string]any{"id": "verify", "type": LiveGraphVerifierAction, "inputs": []any{"nope"}}}}
	_, err = svc.StartAgentSessionRun(ctx, "operator", session.ID, AgentSessionRunInput{
		ExpectedRevision: sessionRevision(t, svc, "operator", session.ID), SkillAvailable: true,
		Graph: other, Route: &routecapture.Request{DecisionID: "decision-graph"},
	})
	require.ErrorIs(t, err, routecapture.ErrRuntimeConflict)
	unchanged, err := svc.GetAgentSession("operator", session.ID)
	require.NoError(t, err)
	require.Empty(t, unchanged.Runs)

	sink.runtime = routecapture.Runtime{PlanningMode: routecapture.PlanningModeAutomatic, Graph: map[string]any{
		"output": "x", "nodes": []any{map[string]any{"id": "x", "type": "policy.unknown"}},
	}}
	_, err = svc.StartAgentSessionRun(ctx, "operator", session.ID, AgentSessionRunInput{
		ExpectedRevision: sessionRevision(t, svc, "operator", session.ID), SkillAvailable: true,
		Route: &routecapture.Request{DecisionID: "decision-graph"},
	})
	require.ErrorIs(t, err, routecapture.ErrRuntimeNotApplicable)
}
