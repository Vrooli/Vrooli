package control

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	inferencev1 "github.com/vrooli/vrooli/packages/proto/gen/go/ai-gateway/v1/inference"
	devicedomain "github.com/vrooli/vrooli/scenarios/device-control/api/internal/devices"
	internalflows "github.com/vrooli/vrooli/scenarios/device-control/api/internal/flows"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/navigationmemory"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy/fakes"
	strategyregistry "github.com/vrooli/vrooli/scenarios/device-control/api/strategy/registry"
	_ "modernc.org/sqlite"
)

func TestAgentRefusesWithoutSkillAndDoesNotPromoteUnassertedRun(t *testing.T) {
	svc, _ := testService(t)
	_, err := svc.StartAgent(context.Background(), "observe the screen", "fake", "operator", false)
	require.ErrorContains(t, err, "prompt-manager device-control skill is unavailable")

	run, err := svc.StartAgent(context.Background(), "observe the screen", "fake", "operator", true)
	require.NoError(t, err)
	require.Equal(t, "completed", run.State)
	_, err = svc.PromoteAgent(run.ID)
	require.ErrorContains(t, err, "terminal outcome assertion", "a successful observation alone does not verify a reusable outcome")
}

func TestPromoteAgentRejectsUnverifiedModelAssertion(t *testing.T) {
	svc, _ := testService(t)
	svc.agents["unverified"] = AgentRun{ID: "unverified", State: "completed", ExpectedForegroundPackage: "com.example", PlannedSteps: []Step{{ID: "iteration-1", Kind: "launch", Target: "com.example"}}, Result: RunResult{Disposition: "passed"}}
	_, err := svc.PromoteAgent("unverified")
	require.ErrorContains(t, err, "verified flow chapter")
	candidate := svc.agents["unverified"]
	candidate.Result.Chapters = []Chapter{{ID: "iteration-1", Title: "Agent iteration-1", Disposition: "passed", Outcome: &OperationOutcome{Action: "launch", DispatchStatus: "acknowledged"}}}
	svc.agents["unverified"] = candidate
	_, err = svc.PromoteAgent("unverified")
	require.ErrorContains(t, err, "independently verified goal")
}

func TestPromoteAgentAddsTypedTerminalAssertionForReplay(t *testing.T) {
	for _, tc := range []struct {
		name       string
		foreground string
		selected   string
		wantKind   string
		wantTarget string
	}{
		{name: "foreground package", foreground: "com.google.android.gm", wantKind: "assert-foreground", wantTarget: "com.google.android.gm"},
		{name: "selected control", selected: "Gmail", wantKind: "semantic-assert", wantTarget: "Gmail"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			svc, _ := testService(t)
			id := "verified-agent"
			svc.agents[id] = AgentRun{
				ID: id, Goal: "Find Gmail", State: "completed", GoalVerified: true,
				ExpectedForegroundPackage: tc.foreground, ExpectedSelectedControl: tc.selected,
				PlannedSteps: []Step{{ID: "iteration-1", Kind: "semantic-target", Target: "Gmail"}},
				Result:       RunResult{Disposition: "passed", Chapters: []Chapter{{ID: "iteration-1", Title: "Agent iteration-1", Disposition: "passed", Outcome: &OperationOutcome{Action: "semantic-target", DispatchStatus: "acknowledged"}}}},
			}
			promoted, err := svc.PromoteAgent(id)
			require.NoError(t, err)
			require.NotEmpty(t, promoted.PromotedFlowID)
			exported, err := svc.ExportFlow(promoted.PromotedFlowID)
			require.NoError(t, err)
			require.Len(t, exported.Flow.Steps, 2)
			terminal := exported.Flow.Steps[1]
			require.Equal(t, tc.wantKind, terminal.Kind)
			require.Equal(t, tc.wantTarget, terminal.Target)
			require.Equal(t, "passed", svc.runs[promoted.PromotedFlowID].Chapters[len(svc.runs[promoted.PromotedFlowID].Chapters)-1].Disposition)
		})
	}
}

func TestAgentSelectedTerminalExpectationStaysOutOfJSON(t *testing.T) {
	run := AgentRun{ID: "agent-private-selected", ExpectedSelectedControl: "private visible label"}
	encoded, err := json.Marshal(run)
	require.NoError(t, err)
	require.NotContains(t, string(encoded), "private visible label")
	require.NotContains(t, string(encoded), "expected_selected_control")
}

func TestFramelessAgentUsesTypedStateAndDryRunDoesNotActuate(t *testing.T) {
	strategyUnderTest := &framelessAgentStrategy{Strategy: fakes.New("frameless", strategy.StatusAvailable, strategy.CapMedia)}
	svc := New(strategyregistry.New(strategyUnderTest))
	svc.devices.Upsert(devicedomain.Record{ID: "frameless", StrategyID: "frameless", Transport: "frameless", Status: strategy.StatusAvailable, Health: strategy.StatusAvailable, Capabilities: []strategy.Capability{{Name: strategy.CapMedia, Status: strategy.StatusAvailable}}})

	run, err := svc.StartAgentWithOptions(context.Background(), "pause whatever is playing", "frameless", "operator", true, true)
	require.NoError(t, err)
	require.Equal(t, "planned", run.State)
	require.Equal(t, "planned", run.Result.Disposition)
	require.True(t, run.DryRun)
	require.Empty(t, strategyUnderTest.commands)
	require.Contains(t, run.Result.Chapters[len(run.Result.Chapters)-1].Message, "no actuation was sent")
	require.Equal(t, "media-pause", run.ProposedStep.Kind)
}

func TestAgentPlannerReceivesSemanticSnapshotAndActionHistory(t *testing.T) {
	fixture := &semanticAgentFixture{semanticSnapshotFixture: &semanticSnapshotFixture{Strategy: fakes.New("semantic-agent", strategy.StatusAvailable, strategy.CapSemanticTree, strategy.CapScreenshot, strategy.CapInput)}}
	svc := New(strategyregistry.New(fixture))
	svc.devices.Upsert(devicedomain.Record{ID: "target", StrategyID: fixture.ID(), Transport: "usb", Status: strategy.StatusAvailable, Health: strategy.StatusAvailable})
	planner := &capturingAgentPlanner{}
	svc.SetAgentPlanner(planner)
	run, err := svc.StartAgentWithOptions(context.Background(), "inspect the screen", "target", "test", true, false)
	require.NoError(t, err)
	require.Equal(t, "unverified", run.State)
	require.Equal(t, "unverified", run.Result.Disposition)
	require.False(t, run.GoalVerified)
	require.Equal(t, "unverified", run.Result.Chapters[len(run.Result.Chapters)-1].Disposition)
	require.Contains(t, run.Result.Chapters[len(run.Result.Chapters)-1].Message, "no independent terminal outcome assertion")
	require.Equal(t, 2, run.PlannerCalls)
	require.Equal(t, 1, run.ActionAttempts)
	require.Equal(t, 1, run.ActionCompletions)
	require.NotZero(t, run.CreatedAt)
	require.NotZero(t, run.CompletedAt)
	require.GreaterOrEqual(t, run.DurationMS, int64(0))
	require.Len(t, run.InferenceCalls, 2)
	require.Equal(t, "fixture-model", run.InferenceCalls[0].Model)
	require.Equal(t, int64(41), *run.InferenceCalls[0].InputTokens)
	require.Equal(t, "USAGE_PROVENANCE_GATEWAY_ESTIMATE", run.InferenceCalls[0].CostProvenance)
	encoded, err := json.Marshal(run)
	require.NoError(t, err)
	var response map[string]any
	require.NoError(t, json.Unmarshal(encoded, &response))
	require.Equal(t, float64(2), response["planner_calls"])
	require.Equal(t, float64(1), response["action_attempts"])
	require.Equal(t, "fixture-model", response["inference_calls"].([]any)[0].(map[string]any)["model"])
	require.Len(t, planner.worlds, 2)
	require.NotNil(t, planner.worlds[0].Semantics)
	require.NotContains(t, planner.worlds[0].StepKinds, "observe", "visual observation is captured once by the bounded iteration")
	require.NotContains(t, planner.worlds[0].StepKinds, "tap", "coordinate tap is not offered without a grounded frame")
	require.False(t, planner.worlds[0].FrameAvailable, "fresh, complete semantics avoid the cost of an unnecessary screenshot")
	require.Equal(t, "Settings", planner.worlds[0].Semantics.Elements[0].Text)
	require.Len(t, planner.worlds[1].History, 1)
	require.Equal(t, 2, run.StageMetrics.SemanticObservationCalls)
	require.Equal(t, 1, run.StageMetrics.SemanticSnapshotCacheReuses, "the fresh post-action tree should be reused for the following decision")
	require.Equal(t, "key", planner.worlds[1].History[0].StepKind)
	require.Equal(t, "HOME", planner.worlds[1].History[0].Target)
	require.Equal(t, "completed", planner.worlds[1].History[0].Outcome)
	require.NotEmpty(t, planner.worlds[1].History[0].BeforeSnapshotHash)
	require.Equal(t, planner.worlds[1].History[0].BeforeSnapshotHash, planner.worlds[1].History[0].AfterSnapshotHash)
	require.Equal(t, []string{"Settings"}, planner.worlds[1].History[0].VisibleControls)
	require.NotNil(t, planner.worlds[1].History[0].SnapshotChanged)
	require.False(t, *planner.worlds[1].History[0].SnapshotChanged)
	require.Empty(t, svc.ListLiveSessions())
}

type unavailableSemanticsAgentFixture struct{ *semanticAgentFixture }

func (f *unavailableSemanticsAgentFixture) ObserveSemantics(context.Context) (strategy.SemanticSnapshot, error) {
	return strategy.SemanticSnapshot{}, errors.New("semantics unavailable")
}

type screenOffSemanticAgentFixture struct{ *semanticAgentFixture }

func (*screenOffSemanticAgentFixture) ReadState(context.Context) (strategy.DeviceState, error) {
	return strategy.DeviceState{ScreenState: "off", LockState: "unlocked"}, nil
}

type visualOnlyAgentFixture struct{ *fakes.Strategy }

func (*visualOnlyAgentFixture) ReadState(context.Context) (strategy.DeviceState, error) {
	return strategy.DeviceState{ScreenState: "on", LockState: "unlocked"}, nil
}

func TestAgentUsesVisualFrameWhenSemanticsAreUnavailable(t *testing.T) {
	fixture := &unavailableSemanticsAgentFixture{semanticAgentFixture: &semanticAgentFixture{semanticSnapshotFixture: &semanticSnapshotFixture{Strategy: fakes.New("visual-agent", strategy.StatusAvailable, strategy.CapSemanticTree, strategy.CapScreenshot, strategy.CapInput)}}}
	svc := New(strategyregistry.New(fixture))
	svc.devices.Upsert(devicedomain.Record{ID: "visual-target", StrategyID: fixture.ID(), Transport: "usb", Status: strategy.StatusAvailable, Health: strategy.StatusAvailable})
	planner := &capturingAgentPlanner{}
	svc.SetAgentPlanner(planner)
	_, err := svc.StartAgent(context.Background(), "inspect the screen", "visual-target", "test", true)
	require.NoError(t, err)
	require.NotEmpty(t, planner.worlds)
	require.True(t, planner.worlds[0].FrameAvailable)
	require.NotEmpty(t, planner.worlds[0].FrameBytes)
	require.NotEmpty(t, planner.worlds[0].FrameDigest)
}

func TestAgentUsesImageFallbackWhenSemanticsHaveNoAddressableControls(t *testing.T) {
	fixture := &semanticAgentFixture{semanticSnapshotFixture: &semanticSnapshotFixture{
		Strategy:     fakes.New("ambiguous-semantic-agent", strategy.StatusAvailable, strategy.CapSemanticTree, strategy.CapScreenshot, strategy.CapInput),
		notClickable: true,
	}}
	svc := New(strategyregistry.New(fixture))
	svc.devices.Upsert(devicedomain.Record{ID: "ambiguous-target", StrategyID: fixture.ID(), Transport: "usb", Status: strategy.StatusAvailable, Health: strategy.StatusAvailable})
	planner := &capturingAgentPlanner{}
	svc.SetAgentPlanner(planner)

	run, err := svc.StartAgentWithOptions(context.Background(), "tap the unlabelled control", "ambiguous-target", "test", true, true)
	require.NoError(t, err)
	require.Equal(t, "planned", run.State)
	require.Len(t, planner.worlds, 1)
	require.NotNil(t, planner.worlds[0].Semantics, "the bounded semantic snapshot remains available as context")
	require.True(t, planner.worlds[0].FrameAvailable, "safe key choices must not suppress image fallback when no actionable control is addressable")
	require.NotEmpty(t, planner.worlds[0].FrameBytes)
	require.Contains(t, run.StageMetrics.SelectedObservationModalities, "image")
	require.Contains(t, run.StageMetrics.ObservationFallbackReasons, "semantic snapshot has no uniquely addressable actionable control")
	require.Empty(t, fixture.Calls(), "dry run must not actuate")
}

func TestAgentObservationPreferenceSelectsAndRecordsModality(t *testing.T) {
	for _, tc := range []struct {
		name          string
		preference    string
		wantFrame     bool
		wantSemantics bool
		wantMetric    string
	}{
		{name: "semantic only", preference: internalflows.ObservationSemanticOnly, wantSemantics: true, wantMetric: "semantic"},
		{name: "image only", preference: internalflows.ObservationImageOnly, wantFrame: true, wantMetric: "image"},
		{name: "image first", preference: internalflows.ObservationImageFirst, wantFrame: true, wantMetric: "image"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fixture := &semanticAgentFixture{semanticSnapshotFixture: &semanticSnapshotFixture{Strategy: fakes.New("modality-"+tc.name, strategy.StatusAvailable, strategy.CapSemanticTree, strategy.CapScreenshot, strategy.CapInput)}}
			svc := New(strategyregistry.New(fixture))
			deviceID := "modality-" + strings.ReplaceAll(tc.name, " ", "-")
			svc.devices.Upsert(devicedomain.Record{ID: deviceID, StrategyID: fixture.ID(), Transport: "usb", Status: strategy.StatusAvailable, Health: strategy.StatusAvailable})
			planner := &capturingAgentPlanner{}
			svc.SetAgentPlanner(planner)
			policy := internalflows.DefaultAgentPolicy()
			policy.ObservationPreference = tc.preference
			run, err := svc.StartAgentWithPlanningMode(context.Background(), "inspect the screen", deviceID, "test", true, false, policy, false, AgentOutcomeAssertions{}, AgentPlanningAutomatic)
			require.NoError(t, err)
			require.NotEmpty(t, planner.worlds)
			require.Equal(t, tc.wantFrame, planner.worlds[0].FrameAvailable)
			require.Equal(t, tc.wantSemantics, planner.worlds[0].Semantics != nil)
			require.Contains(t, run.StageMetrics.SelectedObservationModalities, tc.wantMetric)
			require.Equal(t, tc.preference, run.StageMetrics.ObservationPreference)
		})
	}
}

func TestImageFirstFallsBackToSemanticsAndImageOnlyFailsClosed(t *testing.T) {
	fixture := &screenOffSemanticAgentFixture{semanticAgentFixture: &semanticAgentFixture{semanticSnapshotFixture: &semanticSnapshotFixture{Strategy: fakes.New("screen-off-semantic", strategy.StatusAvailable, strategy.CapSemanticTree, strategy.CapScreenshot, strategy.CapInput)}}}
	newService := func() *Service {
		svc := New(strategyregistry.New(fixture))
		svc.devices.Upsert(devicedomain.Record{ID: "screen-off", StrategyID: fixture.ID(), Transport: "usb", Status: strategy.StatusAvailable, Health: strategy.StatusAvailable})
		svc.SetAgentPlanner(&capturingAgentPlanner{})
		return svc
	}
	imageFirst := internalflows.DefaultAgentPolicy()
	imageFirst.ObservationPreference = internalflows.ObservationImageFirst
	run, err := newService().StartAgentWithPlanningMode(context.Background(), "inspect the screen", "screen-off", "test", true, false, imageFirst, false, AgentOutcomeAssertions{}, AgentPlanningAutomatic)
	require.NoError(t, err)
	require.Contains(t, run.StageMetrics.SelectedObservationModalities, "semantic")
	require.Contains(t, run.StageMetrics.ObservationFallbackReasons, "preferred image observation was unavailable; using semantic observation")

	imageOnly := internalflows.DefaultAgentPolicy()
	imageOnly.ObservationPreference = internalflows.ObservationImageOnly
	run, err = newService().StartAgentWithPlanningMode(context.Background(), "inspect the screen", "screen-off", "test", true, false, imageOnly, false, AgentOutcomeAssertions{}, AgentPlanningAutomatic)
	require.NoError(t, err)
	require.Equal(t, "failed", run.Result.Disposition)
	require.Empty(t, run.StageMetrics.SelectedObservationModalities)
}

func TestAgentExecutesVisualTargetThroughOwnerResolver(t *testing.T) {
	fixture := &visualOnlyAgentFixture{Strategy: fakes.New("visual-only-agent", strategy.StatusAvailable, strategy.CapScreenshot, strategy.CapInput)}
	svc := New(strategyregistry.New(fixture))
	svc.anchors = internalflows.NewAnchorStoreAt("")
	svc.devices.Upsert(devicedomain.Record{ID: "visual-only", StrategyID: fixture.ID(), Transport: "usb", Status: strategy.StatusAvailable, Health: strategy.StatusAvailable})
	gateway := &visualInferenceFixture{}
	svc.SetVisualInferenceRunner(gateway)
	planner := &sequenceAgentPlanner{plans: []internalflows.AgentPlan{{StepKind: "semantic-target", Action: "Settings"}, {GoalMet: true}}}
	svc.SetAgentPlanner(planner)
	run, err := svc.StartAgent(context.Background(), "open Settings", "visual-only", "test", true)
	require.NoError(t, err, "%+v", run.Result.Chapters)
	require.Equal(t, "unverified", run.State, "a model completion claim without a separate terminal assertion must not verify the run")
	require.Equal(t, 1, run.ActionCompletions)
	require.Len(t, fixture.Actuations, 1)
	require.NotNil(t, gateway.request)
	require.Equal(t, "locate.visual", gateway.request.GetRole())
	require.Contains(t, run.Result.Chapters[1].Message, "actuation=completed")
}

func TestAgentSemanticTargetRunsThroughFlowOwner(t *testing.T) {
	fixture := &streamSemanticAgentFixture{semanticAgentFixture: &semanticAgentFixture{semanticSnapshotFixture: &semanticSnapshotFixture{Strategy: fakes.New("semantic-agent", strategy.StatusAvailable, strategy.CapSemanticTree, strategy.CapScreenshot, strategy.CapInput)}}, observationDelay: 2 * time.Millisecond}
	svc := New(strategyregistry.New(fixture))
	svc.devices.Upsert(devicedomain.Record{ID: "target", StrategyID: fixture.ID(), Transport: "usb", Status: strategy.StatusAvailable, Health: strategy.StatusAvailable})
	svc.SetAgentPlanner(&sequenceAgentPlanner{plans: []internalflows.AgentPlan{{StepKind: "semantic-target", Action: "Settings"}, {GoalMet: true}}})
	run, err := svc.StartAgent(context.Background(), "open settings", "target", "test", true)
	require.NoError(t, err)
	require.Equal(t, "unverified", run.State, "%+v", run.Result.Chapters)
	require.Equal(t, "unverified", run.Result.Disposition)
	require.Len(t, fixture.Actuations, 1)
	require.NotNil(t, fixture.Actuations[0].Pointer)
	require.Equal(t, "semantic-target", fixture.Actuations[0].Pointer.Kind)
	require.Equal(t, float64(50), fixture.Actuations[0].Pointer.X)
	require.Equal(t, float64(45), fixture.Actuations[0].Pointer.Y)
	require.Equal(t, 2, fixture.calls, "planning and post-action verification should observe semantics once each")
	require.Equal(t, 1, fixture.snapshotResolutions, "flow actuation should resolve from the planning snapshot")
	require.Equal(t, "accessibility_event_channel", fixture.resolvedSource)
	require.Zero(t, fixture.frameObservations, "streamed semantic targets must not take per-step screenshots")
	require.Zero(t, fixture.legacyResolutions, "streamed semantic targets must not perform a second tree dump")
	require.Equal(t, "accessibility_event_channel", run.StageMetrics.SemanticSource)
	require.Equal(t, 2, run.StageMetrics.SemanticObservationCalls)
	require.Equal(t, 2, run.StageMetrics.SemanticEventChannelCalls)
	require.Equal(t, 1, fixture.freshObservations, "post-action verification must request a sample newer than the pre-action cache")
	require.GreaterOrEqual(t, run.StageMetrics.SemanticEventChannelObserveUS, int64(4_000), "both actual event-channel reads must contribute to the source latency total")
	require.Equal(t, 1, run.StageMetrics.SemanticSnapshotFlowReuses)
	require.Equal(t, "Settings", run.PlannedSteps[0].Target)
	_, err = svc.PromoteAgent(run.ID)
	require.ErrorContains(t, err, "not eligible for promotion")
}

func TestSemanticTargetFlowRejectsStalePlanningSnapshotAndObservesFreshTree(t *testing.T) {
	fixture := &streamSemanticAgentFixture{semanticAgentFixture: &semanticAgentFixture{semanticSnapshotFixture: &semanticSnapshotFixture{Strategy: fakes.New("semantic-flow-stale", strategy.StatusAvailable, strategy.CapSemanticTree, strategy.CapScreenshot, strategy.CapInput)}}}
	svc := New(strategyregistry.New(fixture))
	svc.devices.Upsert(devicedomain.Record{ID: "target", StrategyID: fixture.ID(), Transport: "usb", Status: strategy.StatusAvailable, Health: strategy.StatusAvailable})
	stale := strategy.SemanticSnapshot{Source: "stale_prior_screen", ObservedAt: time.Now().Add(-time.Second), Elements: []strategy.SemanticElement{{Text: "wrong screen", Bounds: [4]int{1, 1, 2, 2}}}}
	result, err := svc.Run(withAgentSemanticSnapshot(context.Background(), stale), Flow{Steps: []Step{{ID: "target", Kind: "semantic-target", Target: "Settings"}}}, "target", "operator")
	require.NoError(t, err)
	require.Equal(t, "passed", result.Disposition)
	require.Len(t, result.Resolutions, 1)
	require.Equal(t, "semantic-snapshot-observation", result.Resolutions[0].Rung)
	require.Equal(t, "accessibility_event_channel", result.Resolutions[0].Source)
	require.Equal(t, 1, fixture.calls, "stale context snapshot must trigger one fresh semantic observation")
	require.Equal(t, 1, fixture.snapshotResolutions)
	require.Equal(t, "accessibility_event_channel", fixture.resolvedSource)
	require.Zero(t, fixture.frameObservations)
	require.Zero(t, fixture.legacyResolutions)
}

type streamSemanticAgentFixture struct {
	*semanticAgentFixture
	frameObservations   int
	snapshotResolutions int
	legacyResolutions   int
	freshObservations   int
	resolvedSource      string
	observationDelay    time.Duration
}

func (f *streamSemanticAgentFixture) ObserveSemantics(context.Context) (strategy.SemanticSnapshot, error) {
	if f.observationDelay > 0 {
		time.Sleep(f.observationDelay)
	}
	f.calls++
	return strategy.SemanticSnapshot{Source: "accessibility_event_channel", ObservedAt: time.Now().UTC(), Elements: []strategy.SemanticElement{{Text: "Settings", Bounds: [4]int{10, 20, 90, 70}, Clickable: true, Enabled: true}}}, nil
}

func (f *streamSemanticAgentFixture) ObserveSemanticsFresh(ctx context.Context) (strategy.SemanticSnapshot, error) {
	f.freshObservations++
	return f.ObserveSemantics(ctx)
}

func (f *streamSemanticAgentFixture) Observe(context.Context) (strategy.Frame, error) {
	f.frameObservations++
	return strategy.Frame{}, nil
}

func (f *streamSemanticAgentFixture) ResolveSemantic(context.Context, string) (strategy.SemanticResult, error) {
	f.legacyResolutions++
	return strategy.SemanticResult{Bounds: []float64{0, 0, 1, 1}, Confidence: 1}, nil
}

func (f *streamSemanticAgentFixture) ResolveSemanticSnapshot(_ context.Context, target string, snapshot strategy.SemanticSnapshot) ([4]int, error) {
	f.snapshotResolutions++
	f.resolvedSource = snapshot.Source
	if target != "Settings" || snapshot.Source != "accessibility_event_channel" {
		return [4]int{}, errors.New("unexpected target or semantic source")
	}
	return snapshot.Elements[0].Bounds, nil
}

func TestAgentLaunchUsesTypedAppLifecycleAndVerifiesForeground(t *testing.T) {
	const packageName = "com.google.android.calculator"
	fixture := &agentLifecycleStateFixture{Strategy: fakes.New("agent-launch", strategy.StatusAvailable, strategy.CapAppLifecycle), foregroundOnLaunch: packageName}
	svc := New(strategyregistry.New(fixture))
	svc.devices.Upsert(devicedomain.Record{ID: "agent-launch", StrategyID: "agent-launch", Transport: "agent-launch", Status: strategy.StatusAvailable, Health: strategy.StatusAvailable, Capabilities: []strategy.Capability{{Name: strategy.CapAppLifecycle, Status: strategy.StatusAvailable}}})
	svc.SetAgentPlanner(&sequenceAgentPlanner{plans: []internalflows.AgentPlan{{StepKind: "launch", Action: packageName}, {GoalMet: true}}})

	run, err := svc.StartAgent(context.Background(), "open the calculator", "agent-launch", "operator", true)
	require.NoError(t, err)
	require.Equal(t, "unverified", run.State)
	require.Equal(t, "unverified", run.Result.Disposition)
	require.Len(t, run.PlannedSteps, 1)
	require.Equal(t, packageName, run.PlannedSteps[0].Target)
	require.Len(t, fixture.requests, 1)
	require.Equal(t, "launch", fixture.requests[0].Operation)
	require.Equal(t, packageName, fixture.requests[0].Package)
	require.Equal(t, 1, run.ActionCompletions)
}

func TestAgentUsesViableDirectAppRouteBeforePlanner(t *testing.T) {
	const packageName = "com.example.reader"
	fixture := &agentLifecycleStateFixture{Strategy: fakes.New("agent-direct-first", strategy.StatusAvailable, strategy.CapAppLifecycle), foregroundOnLaunch: packageName}
	svc := New(strategyregistry.New(fixture))
	svc.devices.Upsert(devicedomain.Record{ID: fixture.ID(), StrategyID: fixture.ID(), Transport: "usb", Status: strategy.StatusAvailable, Health: strategy.StatusAvailable})
	planner := &sequenceAgentPlanner{plans: []internalflows.AgentPlan{{StepKind: "key", Value: "HOME"}}}
	svc.SetAgentPlanner(planner)

	run, err := svc.StartAgentWithAssertions(context.Background(), "Launch package:"+packageName, fixture.ID(), "operator", true, false, internalflows.DefaultAgentPolicy(), false, AgentOutcomeAssertions{ForegroundPackage: packageName})
	require.NoError(t, err)
	require.Equal(t, "passed", run.Result.Disposition)
	require.True(t, run.GoalVerified)
	require.Zero(t, planner.calls, "a viable typed package route must bypass decision/provider planning")
	require.Zero(t, run.PlannerCalls)
	require.Zero(t, run.StageMetrics.DecisionCalls)
	require.Empty(t, run.InferenceCalls)
	require.Equal(t, 1, run.ActionAttempts)
	require.Equal(t, 1, run.ActionCompletions)
	require.Equal(t, 1, run.StageMetrics.DirectRouteSteps)
	require.Equal(t, []string{"launch"}, lifecycleOperations(fixture.requests))
}

type directSettingsAgentFixture struct {
	*fakes.Strategy
	foreground    string
	expected      string
	semanticTitle string
}

type directRouteSemanticFixture struct {
	*directSettingsAgentFixture
	semanticObservations int
}

func (f *directRouteSemanticFixture) ObserveSemantics(context.Context) (strategy.SemanticSnapshot, error) {
	f.semanticObservations++
	return strategy.SemanticSnapshot{Source: "fixture"}, nil
}

func (f *directSettingsAgentFixture) ReadState(context.Context) (strategy.DeviceState, error) {
	return strategy.DeviceState{ScreenState: "on", LockState: "unlocked", ForegroundPackage: f.foreground}, nil
}

func (f *directSettingsAgentFixture) ObserveSemantics(context.Context) (strategy.SemanticSnapshot, error) {
	if f.semanticTitle == "" {
		return strategy.SemanticSnapshot{Source: "fixture"}, nil
	}
	return strategy.SemanticSnapshot{Elements: []strategy.SemanticElement{{Text: f.semanticTitle}}, Source: "fixture"}, nil
}

func (f *directSettingsAgentFixture) Actuate(ctx context.Context, actuation strategy.Actuation) error {
	if actuation.Action == "settings-open" {
		f.foreground = f.expected
		switch actuation.Value {
		case "display":
			f.semanticTitle = "Display"
		case "accessibility":
			f.semanticTitle = "Accessibility"
		case "sound":
			f.semanticTitle = "Sound"
		case "battery":
			f.semanticTitle = "Battery Saver"
		case "storage":
			f.semanticTitle = "Storage"
		case "apps":
			f.semanticTitle = "App info"
		case "security":
			f.semanticTitle = "Security"
		case "location":
			f.semanticTitle = "Location"
		case "about":
			f.semanticTitle = "About phone"
		}
	}
	return f.Strategy.Actuate(ctx, actuation)
}

func TestAgentRunsFrozenSettingsGoalsAsTypedDirectRoutes(t *testing.T) {
	for _, tc := range []struct {
		goal, expectedPackage, route string
	}{
		{goal: "open_network_settings", expectedPackage: "com.android.tv.settings", route: "network"},
		{goal: "open_display_settings", expectedPackage: "com.android.settings", route: "display"},
		{goal: "open_accessibility", expectedPackage: "com.android.tv.settings", route: "accessibility"},
		{goal: "open_accessibility_settings", expectedPackage: "com.android.settings", route: "accessibility"},
		{goal: "open_sound_settings", expectedPackage: "com.android.settings", route: "sound"},
		{goal: "open_battery_settings", expectedPackage: "com.android.settings", route: "battery"},
		{goal: "open_storage_settings", expectedPackage: "com.android.settings", route: "storage"},
		{goal: "open_app_settings", expectedPackage: "com.android.settings", route: "apps"},
		{goal: "open_security_settings", expectedPackage: "com.android.settings", route: "security"},
		{goal: "open_location_settings", expectedPackage: "com.android.settings", route: "location"},
		{goal: "open_about_settings", expectedPackage: "com.android.settings", route: "about"},
	} {
		t.Run(tc.goal, func(t *testing.T) {
			fixture := &directSettingsAgentFixture{
				Strategy:   fakes.New("android-adb", strategy.StatusAvailable, strategy.CapAppLifecycle, strategy.CapSemanticTree),
				foreground: "com.google.android.apps.tv.launcherx", expected: tc.expectedPackage,
			}
			svc := New(strategyregistry.New(fixture))
			svc.devices.Upsert(devicedomain.Record{ID: fixture.ID(), StrategyID: fixture.ID(), Transport: "usb", Status: strategy.StatusAvailable, Health: strategy.StatusAvailable})
			planner := &sequenceAgentPlanner{plans: []internalflows.AgentPlan{{StepKind: "key", Value: "KEYCODE_HOME"}}}
			svc.SetAgentPlanner(planner)

			run, err := svc.StartAgentWithAssertions(context.Background(), tc.goal, fixture.ID(), "operator", true, false, internalflows.DefaultAgentPolicy(), false, AgentOutcomeAssertions{ForegroundPackage: tc.expectedPackage})
			require.NoError(t, err)
			require.Equal(t, "passed", run.Result.Disposition, "%+v", run.Result.Chapters)
			require.True(t, run.GoalVerified)
			require.Zero(t, planner.calls, "an exact typed settings route must bypass planner/model work")
			require.Zero(t, run.StageMetrics.DecisionCalls)
			require.Empty(t, run.InferenceCalls)
			require.Equal(t, 1, run.ActionAttempts)
			require.Equal(t, 1, run.ActionCompletions)
			require.Equal(t, 1, run.StageMetrics.DirectRouteSteps)
			require.Equal(t, 1, run.StageMetrics.DirectTypedRouteAttempts)
			require.Zero(t, run.StageMetrics.DirectHomeNavigationAttempts)
			require.Zero(t, run.StageMetrics.DirectSemanticLabelMatches)
			require.Zero(t, run.StageMetrics.NavigationMemoryReplayAttempts)
			calls := fixture.Calls()
			require.Len(t, calls, 1)
			require.Equal(t, "settings-open", calls[0].Action)
			require.Equal(t, tc.route, calls[0].Value)
			require.Equal(t, tc.expectedPackage, fixture.foreground)
		})
	}
}

func TestAgentDecisionModeSkipsControllerForTypedSettingsRoute(t *testing.T) {
	fixture := &directRouteSemanticFixture{directSettingsAgentFixture: &directSettingsAgentFixture{
		Strategy:   fakes.New("android-adb", strategy.StatusAvailable, strategy.CapAppLifecycle, strategy.CapSemanticTree),
		foreground: "com.google.android.apps.tv.launcherx",
		expected:   "com.android.tv.settings",
	}}
	svc := New(strategyregistry.New(fixture))
	svc.devices.Upsert(devicedomain.Record{ID: fixture.ID(), StrategyID: fixture.ID(), Transport: "usb", Status: strategy.StatusAvailable, Health: strategy.StatusAvailable})
	decision := &emptySemanticDecisionFixture{}
	svc.SetSemanticOptionController(internalflows.NewSemanticOptionController(decision))

	run, err := svc.StartAgentWithPlanningMode(context.Background(), "open_network_settings", fixture.ID(), "operator", true, false, internalflows.DefaultAgentPolicy(), false, AgentOutcomeAssertions{ForegroundPackage: fixture.expected}, AgentPlanningDecision)
	require.NoError(t, err)
	require.Equal(t, "passed", run.Result.Disposition, "%+v", run.Result.Chapters)
	require.True(t, run.GoalVerified)
	require.Zero(t, run.StageMetrics.DecisionCalls)
	require.Zero(t, run.StageMetrics.SemanticObservationCalls)
	require.Zero(t, fixture.semanticObservations, "a typed route must not capture a semantic snapshot before acting")
	require.Zero(t, decision.calls, "a typed route must not invoke its available decision controller")
	require.Empty(t, run.InferenceCalls)
	require.Equal(t, 1, run.ActionAttempts)
	require.Equal(t, 1, run.ActionCompletions)
	require.Equal(t, 1, run.StageMetrics.DirectRouteSteps)
	calls := fixture.Calls()
	require.Len(t, calls, 1)
	require.Equal(t, "settings-open", calls[0].Action)
	require.Equal(t, "network", calls[0].Value)
}

type selectiveAgentLifecycleFixture struct {
	*agentLifecycleStateFixture
	requestedFields [][]string
}

func (f *selectiveAgentLifecycleFixture) ReadAgentStateFields(_ context.Context, fields []string) (strategy.DeviceState, error) {
	f.requestedFields = append(f.requestedFields, append([]string(nil), fields...))
	state := strategy.DeviceState{Unavailable: map[string]string{}}
	for _, field := range fields {
		switch field {
		case strategy.AgentStateFieldForegroundPackage:
			state.ForegroundPackage = f.foreground
		case strategy.AgentStateFieldScreenState:
			state.ScreenState = "on"
		default:
			state.Unavailable[field] = "field not exposed by this fixture"
		}
	}
	if len(state.Unavailable) == 0 {
		state.Unavailable = nil
	}
	return state, nil
}

func TestDirectPackageRouteReadsOnlyTypedFieldAndAvoidsDuplicateReadback(t *testing.T) {
	const packageName = "com.example.reader"
	base := &agentLifecycleStateFixture{Strategy: fakes.New("agent-selective-state", strategy.StatusAvailable, strategy.CapAppLifecycle), foreground: "com.android.launcher3", foregroundOnLaunch: packageName}
	fixture := &selectiveAgentLifecycleFixture{agentLifecycleStateFixture: base}
	svc := New(strategyregistry.New(fixture))
	svc.devices.Upsert(devicedomain.Record{ID: fixture.ID(), StrategyID: fixture.ID(), Transport: "usb", Status: strategy.StatusAvailable, Health: strategy.StatusAvailable})
	run, err := svc.StartAgentWithAssertions(context.Background(), "launch package:"+packageName, fixture.ID(), "operator", true, false, internalflows.DefaultAgentPolicy(), false, AgentOutcomeAssertions{ForegroundPackage: packageName})
	require.NoError(t, err)
	require.Equal(t, "passed", run.Result.Disposition, "%+v", run.Result.Chapters)
	require.True(t, run.GoalVerified)
	require.Len(t, fixture.requestedFields, 1, "a typed direct route needs no initial world-state read, and its verified launch readback should be reused")
	for _, fields := range fixture.requestedFields {
		require.Equal(t, []string{strategy.AgentStateFieldForegroundPackage}, fields, "a typed package launch must not query unrelated display, dream, orientation or lock data")
	}
	require.Equal(t, 1, run.StageMetrics.StateObservationReads)
	require.Equal(t, "usb", run.StageMetrics.StateObservationSource)
	require.Equal(t, "agent_fields", run.StageMetrics.StateObservationPath)
	require.Equal(t, "live", run.StageMetrics.StateObservationStatus)
	require.Equal(t, []string{strategy.AgentStateFieldForegroundPackage}, run.StageMetrics.StateObservationFields)
}

type inputAgentStateFixture struct{ *fakes.Strategy }

func (*inputAgentStateFixture) ReadState(context.Context) (strategy.DeviceState, error) {
	return strategy.DeviceState{ScreenState: "on", LockState: "unlocked"}, nil
}

func TestAgentFallsBackToPlannerWhenTypedAppRouteIsUnavailable(t *testing.T) {
	fixture := &inputAgentStateFixture{Strategy: fakes.New("agent-no-app-route", strategy.StatusAvailable, strategy.CapInput)}
	svc := New(strategyregistry.New(fixture))
	svc.devices.Upsert(devicedomain.Record{ID: fixture.ID(), StrategyID: fixture.ID(), Transport: "usb", Status: strategy.StatusAvailable, Health: strategy.StatusAvailable})
	planner := &sequenceAgentPlanner{plans: []internalflows.AgentPlan{{StepKind: "key", Value: "HOME"}}}
	svc.SetAgentPlanner(planner)

	run, err := svc.StartAgentWithAssertions(context.Background(), "Launch package:com.example.reader", fixture.ID(), "operator", true, false, internalflows.DefaultAgentPolicy(), false, AgentOutcomeAssertions{ScreenState: "on"})
	require.NoError(t, err)
	require.Equal(t, "passed", run.Result.Disposition)
	require.Equal(t, 1, planner.calls, "missing app-lifecycle capability must fall through to the planner")
	require.Equal(t, 1, run.PlannerCalls)
	require.Equal(t, 0, run.StageMetrics.DirectRouteSteps)
	require.Empty(t, run.InferenceCalls, "the test planner has no provider; no inference is attributed")
	require.Equal(t, 1, run.ActionAttempts)
	require.Len(t, run.PlannedSteps, 1)
	require.Equal(t, "key", run.PlannedSteps[0].Kind)
}

type lostAckLifecycleFixture struct {
	*agentLifecycleStateFixture
	launchCalls        int
	reportedForeground string
}

func (f *lostAckLifecycleFixture) AppLifecycle(ctx context.Context, request strategy.AppLifecycleRequest) (strategy.AppLifecycleResult, error) {
	if request.Operation == "launch" {
		f.launchCalls++
		f.agentLifecycleStateFixture.requests = append(f.agentLifecycleStateFixture.requests, request)
		foreground := f.reportedForeground
		if foreground == "" {
			foreground = request.Package
		}
		f.agentLifecycleStateFixture.foreground = foreground
		return strategy.AppLifecycleResult{Operation: request.Operation, Package: request.Package, Status: strategy.StatusAvailable}, errors.New("launch acknowledgement lost")
	}
	return f.agentLifecycleStateFixture.AppLifecycle(ctx, request)
}

func TestAgentDoesNotReplayDirectActionWhenErrorReadbackMissesTypedTerminal(t *testing.T) {
	const packageName = "com.example.reader"
	fixture := &lostAckLifecycleFixture{
		agentLifecycleStateFixture: &agentLifecycleStateFixture{Strategy: fakes.New("agent-lost-launch-ack-mismatch", strategy.StatusAvailable, strategy.CapAppLifecycle)},
		reportedForeground:         "com.example.other",
	}
	svc := New(strategyregistry.New(fixture))
	svc.devices.Upsert(devicedomain.Record{ID: fixture.ID(), StrategyID: fixture.ID(), Transport: "usb", Status: strategy.StatusAvailable, Health: strategy.StatusAvailable})
	planner := &sequenceAgentPlanner{plans: []internalflows.AgentPlan{{StepKind: "launch", Action: packageName}}}
	svc.SetAgentPlanner(planner)

	run, err := svc.StartAgentWithAssertions(context.Background(), "Launch package:"+packageName, fixture.ID(), "operator", true, false, internalflows.DefaultAgentPolicy(), false, AgentOutcomeAssertions{ForegroundPackage: packageName})
	require.NoError(t, err)
	require.Equal(t, "failed", run.Result.Disposition)
	require.False(t, run.GoalVerified)
	require.Equal(t, 1, fixture.launchCalls, "a failed typed readback must not trigger an unsafe retry")
	require.Equal(t, 1, run.ActionAttempts)
	require.Zero(t, run.ActionCompletions)
	require.Zero(t, planner.calls)
	require.Empty(t, run.InferenceCalls)
	require.Contains(t, run.Result.Chapters[len(run.Result.Chapters)-1].Message, "typed readback did not verify outcome")
}

func TestAgentReadsTypedTerminalAfterDirectAdapterErrorWithoutReplaying(t *testing.T) {
	const packageName = "com.example.reader"
	fixture := &lostAckLifecycleFixture{agentLifecycleStateFixture: &agentLifecycleStateFixture{Strategy: fakes.New("agent-lost-launch-ack", strategy.StatusAvailable, strategy.CapAppLifecycle)}}
	svc := New(strategyregistry.New(fixture))
	svc.devices.Upsert(devicedomain.Record{ID: fixture.ID(), StrategyID: fixture.ID(), Transport: "usb", Status: strategy.StatusAvailable, Health: strategy.StatusAvailable})
	planner := &sequenceAgentPlanner{plans: []internalflows.AgentPlan{{StepKind: "launch", Action: packageName}}}
	svc.SetAgentPlanner(planner)

	run, err := svc.StartAgentWithAssertions(context.Background(), "Launch package:"+packageName, fixture.ID(), "operator", true, false, internalflows.DefaultAgentPolicy(), false, AgentOutcomeAssertions{ForegroundPackage: packageName})
	require.NoError(t, err)
	require.Equal(t, "passed", run.Result.Disposition, "%+v", run.Result.Chapters)
	require.True(t, run.GoalVerified)
	require.Equal(t, 1, fixture.launchCalls, "an ambiguous one-shot action must not be replayed")
	require.Equal(t, 1, run.ActionAttempts)
	require.Equal(t, 1, run.ActionCompletions, "the independently verified terminal resolves the uncertain adapter result")
	require.Zero(t, planner.calls)
	require.Empty(t, run.InferenceCalls)
	require.Equal(t, 1, run.StageMetrics.DirectRouteSteps)
	require.Contains(t, findChapter(run.Result.Chapters, "iteration-1-readback").Message, "not replayed")
}

func lifecycleOperations(requests []strategy.AppLifecycleRequest) []string {
	operations := make([]string, len(requests))
	for i, request := range requests {
		operations[i] = request.Operation
	}
	return operations
}

func findChapter(chapters []Chapter, id string) Chapter {
	for _, chapter := range chapters {
		if chapter.ID == id {
			return chapter
		}
	}
	return Chapter{}
}

func TestAgentLaunchFailsWhenForegroundPackageDoesNotMatch(t *testing.T) {
	const packageName = "com.google.android.calculator"
	fixture := &agentLifecycleStateFixture{Strategy: fakes.New("agent-launch-mismatch", strategy.StatusAvailable, strategy.CapAppLifecycle), foregroundOnLaunch: "com.example.other"}
	svc := New(strategyregistry.New(fixture))
	svc.devices.Upsert(devicedomain.Record{ID: "agent-launch-mismatch", StrategyID: "agent-launch-mismatch", Transport: "agent-launch-mismatch", Status: strategy.StatusAvailable, Health: strategy.StatusAvailable, Capabilities: []strategy.Capability{{Name: strategy.CapAppLifecycle, Status: strategy.StatusAvailable}}})
	svc.SetAgentPlanner(&sequenceAgentPlanner{plans: []internalflows.AgentPlan{{StepKind: "launch", Action: packageName}, {GoalMet: true}}})

	run, err := svc.StartAgent(context.Background(), "open the calculator", "agent-launch-mismatch", "operator", true)
	require.NoError(t, err)
	require.Equal(t, "failed", run.State)
	require.Equal(t, "failed", run.Result.Disposition)
	require.Equal(t, 1, run.ActionAttempts)
	require.Contains(t, run.Result.Chapters[len(run.Result.Chapters)-1].Message, "was not observed in the foreground")
}

func TestAgentVerifiesOperatorForegroundPackageExpectation(t *testing.T) {
	const packageName = "com.vrooli.generated.app.e7candidate"
	fixture := &agentLifecycleStateFixture{Strategy: fakes.New("agent-assert-foreground", strategy.StatusAvailable, strategy.CapAppLifecycle), foregroundOnLaunch: packageName}
	svc := New(strategyregistry.New(fixture))
	svc.devices.Upsert(devicedomain.Record{ID: "agent-assert-foreground", StrategyID: fixture.ID(), Transport: "usb", Status: strategy.StatusAvailable, Health: strategy.StatusAvailable, Capabilities: []strategy.Capability{{Name: strategy.CapAppLifecycle, Status: strategy.StatusAvailable}}})
	svc.SetAgentPlanner(&sequenceAgentPlanner{plans: []internalflows.AgentPlan{{StepKind: "launch", Action: packageName}, {GoalMet: true}}})

	run, err := svc.StartAgentWithAssertions(context.Background(), "launch and verify the app", "agent-assert-foreground", "operator", true, false, internalflows.DefaultAgentPolicy(), false, AgentOutcomeAssertions{ForegroundPackage: packageName})
	require.NoError(t, err)
	require.Equal(t, "completed", run.State)
	require.Equal(t, "passed", run.Result.Disposition, "%+v", run.Result.Chapters)
	require.True(t, run.GoalVerified, "run: %+v", run)
	require.Equal(t, packageName, run.ExpectedForegroundPackage)
	require.Contains(t, run.Result.Chapters[len(run.Result.Chapters)-1].Message, packageName)
}

type foregroundFallbackAgentFixture struct {
	*agentLifecycleStateFixture
	fastReads int
}

func (f *foregroundFallbackAgentFixture) ReadAgentState(context.Context) (strategy.DeviceState, error) {
	f.fastReads++
	return strategy.DeviceState{ScreenState: "on", Unavailable: map[string]string{"foreground_package": "not included by narrow fixture"}}, nil
}

func TestAgentFallsBackToBroadStateWhenTypedForegroundAssertionNeedsIt(t *testing.T) {
	const packageName = "com.example.verified"
	fixture := &foregroundFallbackAgentFixture{agentLifecycleStateFixture: &agentLifecycleStateFixture{Strategy: fakes.New("agent-fast-state-fallback", strategy.StatusAvailable, strategy.CapAppLifecycle), foreground: packageName}}
	svc := New(strategyregistry.New(fixture))
	svc.devices.Upsert(devicedomain.Record{ID: "agent-fast-state-fallback", StrategyID: fixture.ID(), Transport: "usb", Status: strategy.StatusAvailable, Health: strategy.StatusAvailable})
	svc.SetAgentPlanner(&sequenceAgentPlanner{plans: []internalflows.AgentPlan{{GoalMet: true}}})
	run, err := svc.StartAgentWithAssertions(context.Background(), "verify current app", "agent-fast-state-fallback", "operator", true, false, internalflows.DefaultAgentPolicy(), false, AgentOutcomeAssertions{ForegroundPackage: packageName})
	require.NoError(t, err)
	require.Equal(t, "completed", run.State, "%+v", run.Result.Chapters)
	require.Equal(t, 1, fixture.fastReads)
	require.True(t, run.GoalVerified)
}

func TestAgentFailsWhenOperatorForegroundPackageExpectationIsNotObserved(t *testing.T) {
	const expected = "com.vrooli.generated.app.e7candidate"
	fixture := &agentLifecycleStateFixture{Strategy: fakes.New("agent-assert-foreground-mismatch", strategy.StatusAvailable, strategy.CapAppLifecycle), foreground: "com.example.other"}
	svc := New(strategyregistry.New(fixture))
	svc.devices.Upsert(devicedomain.Record{ID: "agent-assert-foreground-mismatch", StrategyID: fixture.ID(), Transport: "usb", Status: strategy.StatusAvailable, Health: strategy.StatusAvailable, Capabilities: []strategy.Capability{{Name: strategy.CapAppLifecycle, Status: strategy.StatusAvailable}}})
	svc.SetAgentPlanner(&sequenceAgentPlanner{plans: []internalflows.AgentPlan{{GoalMet: true}}})

	run, err := svc.StartAgentWithAssertions(context.Background(), "launch and verify the app", "agent-assert-foreground-mismatch", "operator", true, false, internalflows.DefaultAgentPolicy(), false, AgentOutcomeAssertions{ForegroundPackage: expected})
	require.NoError(t, err)
	require.Equal(t, "failed", run.State)
	require.Equal(t, "failed", run.Result.Disposition)
	require.False(t, run.GoalVerified)
	require.Contains(t, run.Result.Chapters[len(run.Result.Chapters)-1].Message, "does not match expected package")
}

func TestAgentVerifiesOperatorScreenStateExpectation(t *testing.T) {
	fixture := &agentLifecycleStateFixture{Strategy: fakes.New("agent-assert-screen", strategy.StatusAvailable, strategy.CapScreenControl)}
	svc := New(strategyregistry.New(fixture))
	svc.devices.Upsert(devicedomain.Record{ID: "agent-assert-screen", StrategyID: fixture.ID(), Transport: "usb", Status: strategy.StatusAvailable, Health: strategy.StatusAvailable})
	svc.SetAgentPlanner(&sequenceAgentPlanner{plans: []internalflows.AgentPlan{{GoalMet: true}}})
	run, err := svc.StartAgentWithAssertions(context.Background(), "keep display awake", "agent-assert-screen", "operator", true, false, internalflows.DefaultAgentPolicy(), false, AgentOutcomeAssertions{ScreenState: "on"})
	require.NoError(t, err)
	require.Equal(t, "completed", run.State)
	require.True(t, run.GoalVerified)
	require.Equal(t, "on", run.ExpectedScreenState)
}

func TestAgentRejectsInvalidOrAmbiguousOutcomeAssertions(t *testing.T) {
	svc, _ := testService(t)
	_, err := svc.StartAgentWithAssertions(context.Background(), "verify app", "fake", "operator", true, false, internalflows.DefaultAgentPolicy(), false, AgentOutcomeAssertions{ForegroundPackage: "not a package"})
	require.ErrorContains(t, err, "not a valid Android package identity")
	_, err = svc.StartAgentWithAssertions(context.Background(), "verify app", "fake", "operator", true, false, internalflows.DefaultAgentPolicy(), false, AgentOutcomeAssertions{SelectedControl: "Home", ForegroundPackage: "com.example.app"})
	require.ErrorContains(t, err, "only one independently observed terminal outcome assertion")
	_, err = svc.StartAgentWithAssertions(context.Background(), "verify app", "fake", "operator", true, false, internalflows.DefaultAgentPolicy(), false, AgentOutcomeAssertions{ScreenState: "asleep"})
	require.ErrorContains(t, err, "screen-state expectation must be on or off")
	_, err = svc.StartAgentWithAssertions(context.Background(), "verify app", "fake", "operator", true, false, internalflows.DefaultAgentPolicy(), false, AgentOutcomeAssertions{VisibleText: "Status: saved", ForegroundPackage: "com.example.app"})
	require.ErrorContains(t, err, "only one independently observed terminal outcome assertion")
	_, err = svc.StartAgentWithAssertions(context.Background(), "verify app", "fake", "operator", true, false, internalflows.DefaultAgentPolicy(), false, AgentOutcomeAssertions{VisibleText: strings.Repeat("a", 513)})
	require.ErrorContains(t, err, "visible-text expectation exceeds 512 bytes")
}

func TestAgentVerifiesOperatorVisibleTextExpectation(t *testing.T) {
	fixture := &semanticAgentFixture{semanticSnapshotFixture: &semanticSnapshotFixture{
		Strategy: fakes.New("agent-assert-visible-text", strategy.StatusAvailable, strategy.CapSemanticTree),
		elements: []strategy.SemanticElement{
			{Text: "Workspace settings", Enabled: true},
			{Text: "Outcome: Team workspace saved with note hello", Enabled: true},
		},
	}}
	svc := New(strategyregistry.New(fixture))
	svc.devices.Upsert(devicedomain.Record{ID: "target", StrategyID: fixture.ID(), Transport: "usb", Status: strategy.StatusAvailable, Health: strategy.StatusAvailable})
	svc.SetAgentPlanner(&sequenceAgentPlanner{plans: []internalflows.AgentPlan{{GoalMet: true}}})
	run, err := svc.StartAgentWithAssertions(context.Background(), "report the saved workflow outcome", "target", "operator", true, false, internalflows.DefaultAgentPolicy(), false,
		AgentOutcomeAssertions{VisibleText: "Outcome: Team workspace saved with note hello"})
	require.NoError(t, err)
	require.Equal(t, "completed", run.State)
	require.True(t, run.GoalVerified)
	require.Equal(t, "Outcome: Team workspace saved with note hello", run.ExpectedVisibleText)
	require.Contains(t, run.Result.Chapters[len(run.Result.Chapters)-1].Message, "visible text")
}

func TestVerifyVisibleSemanticTextRequiresOneCompleteUnredactedMatch(t *testing.T) {
	snapshot := &strategy.SemanticSnapshot{Elements: []strategy.SemanticElement{{Text: "Outcome: saved", Enabled: true}}}
	require.NoError(t, verifyVisibleSemanticText(snapshot, "  Outcome:   saved "))
	require.ErrorContains(t, verifyVisibleSemanticText(snapshot, "Outcome: idle"), "not observed")
	require.ErrorContains(t, verifyVisibleSemanticText(nil, "Outcome: saved"), "complete semantic observation")
	snapshot.Truncated = true
	require.ErrorContains(t, verifyVisibleSemanticText(snapshot, "Outcome: saved"), "complete semantic observation")
	snapshot.Truncated = false
	snapshot.Elements[0].TextRedacted = true
	require.ErrorContains(t, verifyVisibleSemanticText(snapshot, "Outcome: saved"), "not observed")
	snapshot.Elements = []strategy.SemanticElement{{Text: "Outcome: saved"}, {Text: "Outcome: saved"}}
	require.ErrorContains(t, verifyVisibleSemanticText(snapshot, "Outcome: saved"), "ambiguous")
}

func TestAgentHistoryRecordsTextValueForPlannerProgress(t *testing.T) {
	fixture := &semanticAgentFixture{semanticSnapshotFixture: &semanticSnapshotFixture{
		Strategy: fakes.New("agent-text-history", strategy.StatusAvailable, strategy.CapSemanticTree, strategy.CapInput),
		elements: []strategy.SemanticElement{{Text: "Search notes", Editable: true, Focusable: true, Enabled: true}},
	}}
	svc := New(strategyregistry.New(fixture))
	svc.devices.Upsert(devicedomain.Record{ID: "target", StrategyID: fixture.ID(), Transport: "usb", Status: strategy.StatusAvailable, Health: strategy.StatusAvailable})
	planner := &sequenceAgentPlanner{plans: []internalflows.AgentPlan{{StepKind: "text", Value: "hello"}, {GoalMet: true}}}
	svc.SetAgentPlanner(planner)
	run, err := svc.StartAgentWithOptions(context.Background(), "type hello into Search notes", "target", "operator", true, false)
	require.NoError(t, err)
	require.Equal(t, 1, run.ActionCompletions)
	require.Len(t, planner.histories, 2)
	require.Len(t, planner.histories[1], 1)
	require.Equal(t, "text", planner.histories[1][0].StepKind)
	require.Equal(t, "hello", planner.histories[1][0].Target)
}

func TestAgentPlannerOnlyReceivesExecutableStepKinds(t *testing.T) {
	fixture := &executableAgentKindsFixture{Strategy: fakes.New("agent-step-contract", strategy.StatusAvailable, strategy.CapInput, strategy.CapMedia, strategy.CapAppLifecycle, strategy.CapProperty, strategy.CapScreenshot)}
	fixture.Declaration.Properties = []strategy.PropertyDescriptor{{Name: "volume", ValueType: "integer", Writable: true}}
	svc := New(strategyregistry.New(fixture))
	svc.devices.Upsert(devicedomain.Record{ID: "agent-step-contract", StrategyID: fixture.ID(), Transport: "usb", Status: strategy.StatusAvailable, Health: strategy.StatusAvailable})
	planner := &sequenceAgentPlanner{plans: []internalflows.AgentPlan{{GoalMet: true}}}
	svc.SetAgentPlanner(planner)

	run, err := svc.StartAgent(context.Background(), "check current state", "agent-step-contract", "operator", true)
	require.NoError(t, err)
	require.Equal(t, "unverified", run.State)
	require.Equal(t, "unverified", run.Result.Disposition)
	require.Len(t, planner.worlds, 1)
	for _, supported := range []string{"key", "tap", "text", "media-pause", "launch", "property-get", "property-set"} {
		require.Contains(t, planner.worlds[0], supported)
	}
	for _, unsupported := range []string{"swipe", "long-press", "observe"} {
		require.NotContains(t, planner.worlds[0], unsupported)
	}
}

type executableAgentKindsFixture struct{ *fakes.Strategy }

func (*executableAgentKindsFixture) ReadState(context.Context) (strategy.DeviceState, error) {
	return strategy.DeviceState{ScreenState: "on", LockState: "unlocked"}, nil
}
func (*executableAgentKindsFixture) GetProperty(context.Context, string) (any, error) {
	return nil, nil
}
func (*executableAgentKindsFixture) SetProperty(context.Context, strategy.PropertySet) error {
	return nil
}
func (*executableAgentKindsFixture) ControlMedia(context.Context, strategy.MediaCommand) error {
	return nil
}

func TestAgentDryRunReturnsFirstProposalWithoutActuation(t *testing.T) {
	fixture := &semanticAgentFixture{semanticSnapshotFixture: &semanticSnapshotFixture{Strategy: fakes.New("semantic-agent-dry", strategy.StatusAvailable, strategy.CapSemanticTree, strategy.CapScreenshot, strategy.CapInput)}}
	svc := New(strategyregistry.New(fixture))
	svc.devices.Upsert(devicedomain.Record{ID: "target", StrategyID: fixture.ID(), Transport: "usb", Status: strategy.StatusAvailable, Health: strategy.StatusAvailable})
	planner := &sequenceAgentPlanner{plans: []internalflows.AgentPlan{{StepKind: "semantic-target", Action: "Settings"}, {GoalMet: true}}}
	svc.SetAgentPlanner(planner)
	run, err := svc.StartAgentWithOptions(context.Background(), "open settings", "target", "test", true, true)
	require.NoError(t, err)
	require.Equal(t, "planned", run.State)
	require.False(t, run.GoalVerified)
	require.Equal(t, 0, planner.calls, "the unambiguous direct semantic route should avoid model planning")
	require.Equal(t, "Settings", run.ProposedStep.Target)
	require.Empty(t, fixture.Actuations)
	require.Empty(t, svc.ListLiveSessions())
}

func TestAgentVerifiesOperatorSelectedControlExpectation(t *testing.T) {
	selected, unselected := true, false
	for _, tc := range []struct {
		name     string
		selected *bool
		verified bool
	}{
		{name: "selected", selected: &selected, verified: true},
		{name: "not selected", selected: &unselected},
		{name: "unknown"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fixture := &semanticAgentFixture{semanticSnapshotFixture: &semanticSnapshotFixture{Strategy: fakes.New("selected-agent", strategy.StatusAvailable, strategy.CapSemanticTree, strategy.CapInput), selected: tc.selected}}
			svc := New(strategyregistry.New(fixture))
			svc.devices.Upsert(devicedomain.Record{ID: "target", StrategyID: fixture.ID(), Transport: "usb", Status: strategy.StatusAvailable, Health: strategy.StatusAvailable})
			svc.SetAgentPlanner(&sequenceAgentPlanner{plans: []internalflows.AgentPlan{{GoalMet: true}}})
			run, err := svc.StartAgentWithOutcome(context.Background(), "open settings", "target", "test", true, false, internalflows.DefaultAgentPolicy(), false, "Settings")
			require.NoError(t, err)
			require.Equal(t, tc.verified, run.GoalVerified)
			if tc.verified {
				require.Equal(t, "completed", run.State)
			} else {
				require.Equal(t, "failed", run.State)
			}
		})
	}
	snapshot := &strategy.SemanticSnapshot{Elements: []strategy.SemanticElement{{Text: "Settings", Selected: &selected}, {Text: "Settings", Selected: &selected}}}
	require.ErrorContains(t, verifySelectedSemanticControl(snapshot, "Settings"), "ambiguous")
	snapshot.Truncated = true
	require.ErrorContains(t, verifySelectedSemanticControl(snapshot, "Settings"), "complete")
}

func TestAgentBlocksImmediateRepeatedSemanticActionWithoutObservedChange(t *testing.T) {
	unchanged, changed := false, true
	plan := internalflows.AgentPlan{StepKind: "semantic-target", Action: "Settings"}
	history := []internalflows.AgentHistory{{StepKind: "semantic-target", Target: "Settings", SnapshotChanged: &unchanged}}
	require.True(t, shouldBlockRepeatedSemanticAction(history, plan))
	history[0].SnapshotChanged = &changed
	require.False(t, shouldBlockRepeatedSemanticAction(history, plan))
	history[0].SnapshotChanged = nil
	require.False(t, shouldBlockRepeatedSemanticAction(history, plan))
	plan.StepKind = "key"
	require.False(t, shouldBlockRepeatedSemanticAction(history, plan))
}

func TestAgentSemanticTargetRequiresOneActionableUntruncatedControl(t *testing.T) {
	snapshot := &strategy.SemanticSnapshot{Elements: []strategy.SemanticElement{{Text: "Settings", Enabled: true, Clickable: true}}}
	require.NoError(t, validateAgentSemanticTarget(snapshot, "Settings"))
	snapshot.Elements = append(snapshot.Elements, snapshot.Elements[0])
	require.Error(t, validateAgentSemanticTarget(snapshot, "Settings"))
	snapshot.Elements = snapshot.Elements[:1]
	snapshot.Truncated = true
	require.Error(t, validateAgentSemanticTarget(snapshot, "Settings"))
	snapshot.Truncated = false
	snapshot.Elements[0].Editable = true
	require.NoError(t, validateAgentSemanticTarget(snapshot, "Settings"), "an editable focusable control can be focused before typing")
	snapshot.Elements[0].Clickable = false
	snapshot.Elements[0].Focusable = false
	require.Error(t, validateAgentSemanticTarget(snapshot, "Settings"))
}

func TestAgentSemanticTargetPolicyChecksControlLabelsWhenSelectedByID(t *testing.T) {
	snapshot := &strategy.SemanticSnapshot{Elements: []strategy.SemanticElement{{Text: "Uninstall app", ResourceID: "app:id/button1", Enabled: true, Clickable: true}}}
	policy := internalflows.DefaultAgentPolicy()
	require.ErrorContains(t, semanticTargetPolicyViolation(policy, snapshot, "app:id/button1", false), "destructive")
	policy.AllowDestructiveActions = true
	policy.RequireConfirmationFor = []string{"destructive"}
	require.ErrorContains(t, semanticTargetPolicyViolation(policy, snapshot, "app:id/button1", false), "confirmation required")
	require.NoError(t, semanticTargetPolicyViolation(policy, snapshot, "app:id/button1", true))

	consent := &strategy.SemanticSnapshot{Elements: []strategy.SemanticElement{{Text: "Allow while using app", ResourceID: "app:id/allow", Enabled: true, Clickable: true}}}
	policy = internalflows.DefaultAgentPolicy()
	require.ErrorContains(t, semanticTargetPolicyViolation(policy, consent, "app:id/allow", false), "confirmation required")
	require.NoError(t, semanticTargetPolicyViolation(policy, consent, "app:id/allow", true))
}

func TestAgentUsesBoundedGoalLoopAndRecordsEachWorldModel(t *testing.T) {
	strategyUnderTest := &framelessAgentStrategy{Strategy: fakes.New("frameless-loop", strategy.StatusAvailable, strategy.CapMedia)}
	svc := New(strategyregistry.New(strategyUnderTest))
	svc.devices.Upsert(devicedomain.Record{ID: "frameless-loop", StrategyID: "frameless-loop", Transport: "frameless-loop", Status: strategy.StatusAvailable, Health: strategy.StatusAvailable, Capabilities: []strategy.Capability{{Name: strategy.CapMedia, Status: strategy.StatusAvailable}}})
	planner := &sequenceAgentPlanner{plans: []internalflows.AgentPlan{{StepKind: "media-pause", Action: "pause"}, {GoalMet: true}}}
	svc.SetAgentPlanner(planner)

	run, err := svc.StartAgentWithOptions(context.Background(), "inspect the current screen", "frameless-loop", "operator", true, false)
	require.NoError(t, err)
	require.Equal(t, "unverified", run.State)
	require.Equal(t, "unverified", run.Result.Disposition)
	require.Equal(t, 2, planner.calls)
	require.Contains(t, run.Result.Chapters[0].ID, "world-model-1")
	require.Contains(t, run.Result.Chapters[1].ID, "iteration-1")
	require.Contains(t, run.Result.Chapters[2].ID, "world-model-2")
	require.Contains(t, run.Result.Chapters[3].ID, "goal-2")
	require.Len(t, strategyUnderTest.commands, 1)
}

// A declared media or key goal is free: the bounded agent takes it on the first
// iteration without observing or consulting the planner, and the plan endpoint
// reports the same route.
func TestAgentTakesDeclaredMediaStepBeforeObservingOrPlanning(t *testing.T) {
	strategyUnderTest := &framelessAgentStrategy{Strategy: fakes.New("frameless-declared", strategy.StatusAvailable, strategy.CapMedia)}
	svc := New(strategyregistry.New(strategyUnderTest))
	svc.devices.Upsert(devicedomain.Record{ID: "frameless-declared", StrategyID: "frameless-declared", Transport: "frameless-declared", Status: strategy.StatusAvailable, Health: strategy.StatusAvailable, Capabilities: []strategy.Capability{{Name: strategy.CapMedia, Status: strategy.StatusAvailable}}})
	planner := &sequenceAgentPlanner{plans: []internalflows.AgentPlan{{GoalMet: true}}}
	svc.SetAgentPlanner(planner)

	run, err := svc.StartAgentWithOptions(context.Background(), "pause whatever is playing", "frameless-declared", "operator", true, true)
	require.NoError(t, err)
	require.Equal(t, "media-pause", run.ProposedStep.Kind)
	require.Equal(t, 0, planner.calls, "a declared media route must not consult the planner")
	require.Equal(t, 1, run.StageMetrics.DirectDeclaredStepAttempts)
	require.Empty(t, strategyUnderTest.commands, "dry run must not actuate")
}

func TestAgentTerminatesAtBoundedStepBudget(t *testing.T) { // [REQ:DEVICECONTROL-EVERYWHERE-FLOW-07]
	strategyUnderTest := &framelessAgentStrategy{Strategy: fakes.New("budget", strategy.StatusAvailable, strategy.CapMedia)}
	svc := New(strategyregistry.New(strategyUnderTest))
	svc.devices.Upsert(devicedomain.Record{ID: "budget", StrategyID: "budget", Transport: "budget", Status: strategy.StatusAvailable, Health: strategy.StatusAvailable, Capabilities: []strategy.Capability{{Name: strategy.CapMedia, Status: strategy.StatusAvailable}}})
	plans := make([]internalflows.AgentPlan, maxAgentIterations+1)
	for i := range plans {
		plans[i] = internalflows.AgentPlan{StepKind: "media-pause", Action: "pause"}
	}
	svc.SetAgentPlanner(&sequenceAgentPlanner{plans: plans})

	run, err := svc.StartAgentWithOptions(context.Background(), "unfamiliar task", "budget", "operator", true, false)
	require.NoError(t, err)
	require.Equal(t, "failed", run.State)
	require.Equal(t, "failed", run.Result.Disposition)
	require.Equal(t, "budget", run.Result.Chapters[len(run.Result.Chapters)-1].ID)
	require.Contains(t, run.Result.Chapters[len(run.Result.Chapters)-1].Message, "step budget exhausted")
	require.Len(t, run.PlannedSteps, maxAgentIterations)
	require.Len(t, strategyUnderTest.commands, maxAgentIterations)
}

func TestAgentRejectsUndeclaredPlannerStepBeforeActuation(t *testing.T) { // [REQ:DEVICECONTROL-EVERYWHERE-FLOW-10]
	strategyUnderTest := &framelessAgentStrategy{Strategy: fakes.New("binding-guard", strategy.StatusAvailable, strategy.CapMedia)}
	svc := New(strategyregistry.New(strategyUnderTest))
	svc.devices.Upsert(devicedomain.Record{ID: "binding-guard", StrategyID: "binding-guard", Transport: "binding-guard", Status: strategy.StatusAvailable, Health: strategy.StatusAvailable, Capabilities: []strategy.Capability{{Name: strategy.CapMedia, Status: strategy.StatusAvailable}}})
	svc.SetAgentPlanner(&sequenceAgentPlanner{plans: []internalflows.AgentPlan{{StepKind: "undeclared-operation", Action: "host-shell"}}})

	run, err := svc.StartAgentWithOptions(context.Background(), "run undeclared operation", "binding-guard", "operator", true, false)
	require.NoError(t, err)
	require.Equal(t, "failed", run.State)
	require.Equal(t, "failed", run.Result.Disposition)
	require.Contains(t, run.Result.Chapters[len(run.Result.Chapters)-1].Message, "no actuation executed")
	require.Empty(t, strategyUnderTest.commands)
}

func TestAgentRequiresOutOfBandConfirmationForRiskyPlannerStep(t *testing.T) {
	strategyUnderTest := &lifecycleAgentStrategy{Strategy: fakes.New("confirmation-guard", strategy.StatusAvailable, strategy.CapAppLifecycle)}
	svc := New(strategyregistry.New(strategyUnderTest))
	svc.devices.Upsert(devicedomain.Record{ID: "confirmation-guard", StrategyID: "confirmation-guard", Transport: "confirmation-guard", Status: strategy.StatusAvailable, Health: strategy.StatusAvailable, Capabilities: []strategy.Capability{{Name: strategy.CapAppLifecycle, Status: strategy.StatusAvailable}}})
	svc.SetAgentPlanner(&sequenceAgentPlanner{plans: []internalflows.AgentPlan{{StepKind: "share", Action: "send"}}})

	run, err := svc.StartAgentWithPolicy(context.Background(), "share this", "confirmation-guard", "operator", true, false, internalflows.DefaultAgentPolicy(), false)
	require.NoError(t, err)
	require.Equal(t, "awaiting_confirmation", run.State)
	require.Equal(t, "confirmation_required", run.Result.Disposition)
	require.Contains(t, run.Result.Chapters[len(run.Result.Chapters)-1].Message, "no actuation executed")
	require.Empty(t, run.PlannedSteps)
}

func TestAgentRejectsMalformedGoalMetBeforeRiskClassification(t *testing.T) {
	strategyUnderTest := &lifecycleAgentStrategy{Strategy: fakes.New("malformed-goal-risk", strategy.StatusAvailable, strategy.CapAppLifecycle)}
	svc := New(strategyregistry.New(strategyUnderTest))
	svc.devices.Upsert(devicedomain.Record{ID: "malformed-goal-risk", StrategyID: "malformed-goal-risk", Transport: "malformed-goal-risk", Status: strategy.StatusAvailable, Health: strategy.StatusAvailable, Capabilities: []strategy.Capability{{Name: strategy.CapAppLifecycle, Status: strategy.StatusAvailable}}})
	svc.SetAgentPlanner(&sequenceAgentPlanner{plans: []internalflows.AgentPlan{{GoalMet: true, StepKind: "share", Action: "send"}}})

	run, err := svc.StartAgentWithPolicy(context.Background(), "share this", "malformed-goal-risk", "operator", true, false, internalflows.DefaultAgentPolicy(), false)
	require.NoError(t, err)
	require.Equal(t, "failed", run.State)
	require.Equal(t, "failed", run.Result.Disposition)
	require.Contains(t, run.Result.Chapters[len(run.Result.Chapters)-1].Message, "goal_met cannot include")
	require.Empty(t, run.PlannedSteps)
}

func TestAgentUsesKnownUSBWhenPreferredWirelessIsUnavailable(t *testing.T) {
	base := &serialScopedAgentFixture{serialScopedFlowFixture: &serialScopedFlowFixture{Strategy: fakes.New("android-adb", strategy.StatusAvailable, strategy.CapInput)}}
	wireless := fakes.New("wireless", strategy.StatusUnavailable, strategy.CapInput)
	svc := New(strategyregistry.New(base))
	svc.devices.Upsert(devicedomain.Record{ID: "phone", Kind: "physical", Serial: "serial-1", StrategyID: base.ID(), Transport: "wireless", Status: strategy.StatusAvailable, Health: strategy.StatusAvailable, Transports: []strategy.DeviceTransport{
		{Name: "wireless", StrategyID: base.ID(), Health: strategy.StatusUnavailable, Capabilities: map[string]strategy.Capability{"input": {Name: "input", Status: strategy.StatusUnavailable}}},
		{Name: "usb", StrategyID: base.ID(), Health: strategy.StatusAvailable, Capabilities: map[string]strategy.Capability{"input": {Name: "input", Status: strategy.StatusAvailable}}},
	}})
	svc.transportStrategies["phone"] = wireless
	svc.SetAgentPlanner(&sequenceAgentPlanner{plans: []internalflows.AgentPlan{{StepKind: "key", Value: "DPAD_DOWN"}, {GoalMet: true}}})
	run, err := svc.StartAgent(context.Background(), "move down", "phone", "test", true)
	require.NoError(t, err)
	require.Equal(t, "unverified", run.State, "%+v", run.Result.Chapters)
	require.Equal(t, "unverified", run.Result.Disposition)
	require.Len(t, base.Calls(), 1)
	require.Empty(t, wireless.Calls())
	require.Equal(t, "usb", auditRecords(t, svc)[0].Transport)
}

func TestAgentKeepsImplicitUSBFallbackWhenSavedWirelessAdapterIsMissing(t *testing.T) {
	base := &serialScopedAgentFixture{serialScopedFlowFixture: &serialScopedFlowFixture{Strategy: fakes.New("android-adb", strategy.StatusAvailable, strategy.CapInput)}}
	svc := New(strategyregistry.New(base))
	svc.devices.Upsert(devicedomain.Record{ID: "phone", Kind: "physical", Serial: "serial-1", StrategyID: base.ID(), Transport: "wireless", Status: strategy.StatusAvailable, Health: strategy.StatusAvailable, Transports: []strategy.DeviceTransport{
		{Name: "wireless", StrategyID: base.ID(), Health: strategy.StatusAvailable, Capabilities: map[string]strategy.Capability{"input": {Name: "input", Status: strategy.StatusAvailable}}},
		{Name: "usb", StrategyID: base.ID(), Health: strategy.StatusAvailable, Capabilities: map[string]strategy.Capability{"input": {Name: "input", Status: strategy.StatusAvailable}}},
	}})
	svc.SetAgentPlanner(&sequenceAgentPlanner{plans: []internalflows.AgentPlan{{StepKind: "key", Value: "DPAD_DOWN"}, {GoalMet: true}}})

	run, err := svc.StartAgent(context.Background(), "move down", "phone", "test", true)
	require.NoError(t, err)
	require.Equal(t, "unverified", run.State, "%+v", run.Result.Chapters)
	require.Equal(t, "unverified", run.Result.Disposition)
	require.Len(t, base.Calls(), 1)
	require.Equal(t, "usb", auditRecords(t, svc)[0].Transport)
}

func TestAgentRecoversKnownWirelessBeforePlanning(t *testing.T) {
	fixture := &recoveringWirelessStateFixture{Strategy: fakes.New("android-adb", strategy.StatusAvailable, strategy.CapInput)}
	svc := New(strategyregistry.New(fixture))
	svc.devices.Upsert(devicedomain.Record{ID: "phone", Kind: "physical", Serial: "serial-1", StrategyID: fixture.ID(), Transport: "wireless", Status: strategy.StatusAvailable, Health: strategy.StatusAvailable, Transports: []strategy.DeviceTransport{{Name: "wireless", StrategyID: fixture.ID()}}})
	svc.transportStrategies["phone"] = fixture
	run, err := svc.StartAgentWithOptions(context.Background(), "move down", "phone", "test", true, true)
	require.NoError(t, err)
	require.Equal(t, "planned", run.State)
	require.Equal(t, 1, fixture.reconnects)
	require.Empty(t, fixture.Calls())
}

type semanticDPadAgentFixture struct {
	*fakes.Strategy
	agentStateReads  int
	focused          string
	selected         string
	keys             []string
	holdFocus        bool
	reflowAfterFocus bool
}

func (f *semanticDPadAgentFixture) ReadState(context.Context) (strategy.DeviceState, error) {
	return strategy.DeviceState{ScreenState: "on", LockState: "unlocked"}, nil
}
func (f *semanticDPadAgentFixture) ReadAgentState(context.Context) (strategy.DeviceState, error) {
	f.agentStateReads++
	return strategy.DeviceState{ScreenState: "on", LockState: "unlocked", DisplayWidth: 100, DisplayHeight: 100}, nil
}
func (f *semanticDPadAgentFixture) ObserveSemantics(context.Context) (strategy.SemanticSnapshot, error) {
	focused := f.focused
	if focused == "" {
		focused = "Home"
	}
	var selected *bool
	if f.selected == "Settings" {
		value := true
		selected = &value
	}
	settingsBounds := [4]int{120, 0, 160, 40}
	if f.reflowAfterFocus && focused == "Apps" {
		settingsBounds = [4]int{60, 60, 100, 100}
	}
	return strategy.SemanticSnapshot{Elements: []strategy.SemanticElement{
		{Text: "Home", Bounds: [4]int{0, 0, 40, 40}, Focusable: true, Clickable: true, Enabled: true, Focused: focused == "Home"},
		{Text: "Apps", Bounds: [4]int{60, 0, 100, 40}, Focusable: true, Clickable: true, Enabled: true, Focused: focused == "Apps"},
		{Text: "Settings", Bounds: settingsBounds, Focusable: true, Clickable: true, Enabled: true, Focused: focused == "Settings", Selected: selected},
	}}, nil
}

func (f *semanticDPadAgentFixture) ResolveSemantic(_ context.Context, target string) (strategy.SemanticResult, error) {
	if target != "Settings" {
		return strategy.SemanticResult{}, errors.New("unknown semantic target")
	}
	return strategy.SemanticResult{Bounds: []float64{120, 0, 160, 40}, Confidence: 1}, nil
}

func (f *semanticDPadAgentFixture) Actuate(ctx context.Context, action strategy.Actuation) error {
	if err := f.Strategy.Actuate(ctx, action); err != nil {
		return err
	}
	if action.Key != nil {
		f.keys = append(f.keys, action.Key.Key)
		if !f.holdFocus {
			switch {
			case f.focused == "" && action.Key.Key == "KEYCODE_DPAD_RIGHT":
				f.focused = "Apps"
			case f.focused == "Apps" && action.Key.Key == "KEYCODE_DPAD_RIGHT":
				f.focused = "Settings"
			}
		}
	}
	if action.Pointer != nil && action.Pointer.Kind == "semantic-target" {
		f.selected = "Settings"
	}
	return nil
}

type semanticDPadDecisionFixture struct{}

func (semanticDPadDecisionFixture) Decide(_ context.Context, _ *connect.Request[inferencev1.DecideRequest]) (*connect.Response[inferencev1.DecideResponse], error) {
	confidence := 0.99
	return connect.NewResponse(&inferencev1.DecideResponse{Provider: "fixture", Model: "fixture-accurate", Answers: []*inferencev1.DecisionAnswer{{Type: inferencev1.DecisionQuestionType_DECISION_QUESTION_TYPE_CHOICE, Choice: "control_001", Confidence: &confidence}}}), nil
}

type emptySemanticDecisionFixture struct {
	calls int
}

func (f *emptySemanticDecisionFixture) Decide(_ context.Context, _ *connect.Request[inferencev1.DecideRequest]) (*connect.Response[inferencev1.DecideResponse], error) {
	f.calls++
	choice := "press_home"
	if f.calls > 1 {
		choice = "no_suitable_control"
	}
	confidence := 0.99
	return connect.NewResponse(&inferencev1.DecideResponse{Provider: "fixture", Model: "empty-screen-fixture", Answers: []*inferencev1.DecisionAnswer{{Type: inferencev1.DecisionQuestionType_DECISION_QUESTION_TYPE_CHOICE, Choice: choice, Confidence: &confidence}}}), nil
}

type emptySemanticAgentFixture struct {
	*fakes.Strategy
	afterHome bool
}

func (f *emptySemanticAgentFixture) ObserveSemantics(context.Context) (strategy.SemanticSnapshot, error) {
	snapshot := strategy.SemanticSnapshot{Source: "complete-empty-fixture", ObservedAt: time.Now()}
	if f.afterHome {
		selected := true
		snapshot.Elements = []strategy.SemanticElement{{Text: "Home", Clickable: true, Enabled: true, Selected: &selected}}
	}
	return snapshot, nil
}

func (*emptySemanticAgentFixture) ReadState(context.Context) (strategy.DeviceState, error) {
	return strategy.DeviceState{ScreenState: "on", LockState: "unlocked"}, nil
}

func (f *emptySemanticAgentFixture) Actuate(ctx context.Context, action strategy.Actuation) error {
	if err := f.Strategy.Actuate(ctx, action); err != nil {
		return err
	}
	if action.Key != nil && action.Key.Key == "KEYCODE_HOME" {
		f.afterHome = true
	}
	return nil
}

func TestAgentExecutesDeclaredHomeOnCompleteEmptySemanticSnapshot(t *testing.T) {
	base := fakes.New("empty-semantic-agent", strategy.StatusAvailable, strategy.CapSemanticTree, strategy.CapInput)
	fixture := &emptySemanticAgentFixture{Strategy: base}
	svc := New(strategyregistry.New(fixture))
	deviceID := "empty-semantic-agent"
	svc.devices.Upsert(devicedomain.Record{ID: deviceID, StrategyID: fixture.ID(), Transport: "usb", Status: strategy.StatusAvailable, Health: strategy.StatusAvailable})
	planner := &sequenceAgentPlanner{plans: []internalflows.AgentPlan{{GoalMet: true}}}
	svc.SetAgentPlanner(planner)
	decision := &emptySemanticDecisionFixture{}
	svc.SetSemanticOptionController(internalflows.NewSemanticOptionController(decision))

	policy := internalflows.DefaultAgentPolicy()
	policy.MaxIterations = 3
	run, err := svc.StartAgentWithPlanningMode(context.Background(), "Recover safely from a blank screen", deviceID, "operator", true, false, policy, false, AgentOutcomeAssertions{SelectedControl: "Home"}, AgentPlanningDecision)
	require.NoError(t, err)
	require.Equal(t, "passed", run.Result.Disposition, "%+v", run.Result.Chapters)
	require.True(t, run.GoalVerified)
	require.Len(t, base.Actuations, 1)
	require.NotNil(t, base.Actuations[0].Key)
	require.Equal(t, "KEYCODE_HOME", base.Actuations[0].Key.Key)
	require.Equal(t, 1, decision.calls, "the verified Home readback should finish the run without another decision")
	require.Zero(t, planner.calls, "the independently observed terminal should avoid generative fallback")
}

type semanticScrollAgentFixture struct {
	*fakes.Strategy
	scrolled   bool
	foreground string
}

func (f *semanticScrollAgentFixture) ObserveSemantics(context.Context) (strategy.SemanticSnapshot, error) {
	snapshot := strategy.SemanticSnapshot{Source: "scroll-fixture", ObservedAt: time.Now()}
	if f.scrolled {
		snapshot.Elements = []strategy.SemanticElement{{Text: "Gmail", Clickable: true, Enabled: true, Bounds: [4]int{0, 0, 100, 40}}}
	} else {
		snapshot.Elements = []strategy.SemanticElement{{Scrollable: true, Enabled: true}}
	}
	return snapshot, nil
}

func (f *semanticScrollAgentFixture) ReadState(context.Context) (strategy.DeviceState, error) {
	return strategy.DeviceState{ScreenState: "on", LockState: "unlocked", ForegroundPackage: f.foreground}, nil
}

func (f *semanticScrollAgentFixture) ResolveSemantic(_ context.Context, target string) (strategy.SemanticResult, error) {
	if !f.scrolled || target != "Gmail" {
		return strategy.SemanticResult{}, errors.New("target is not visible")
	}
	return strategy.SemanticResult{Bounds: []float64{0, 0, 100, 40}, Confidence: 1}, nil
}

func (f *semanticScrollAgentFixture) ResolveSemanticSnapshot(_ context.Context, target string, snapshot strategy.SemanticSnapshot) ([4]int, error) {
	if !f.scrolled || target != "Gmail" || len(snapshot.Elements) != 1 || snapshot.Elements[0].Text != target {
		return [4]int{}, errors.New("target is not visible in the supplied snapshot")
	}
	return snapshot.Elements[0].Bounds, nil
}

func (f *semanticScrollAgentFixture) Actuate(ctx context.Context, action strategy.Actuation) error {
	if err := f.Strategy.Actuate(ctx, action); err != nil {
		return err
	}
	if action.Action == "scroll-to" {
		f.scrolled = true
	}
	if action.Pointer != nil && action.Pointer.Kind == "semantic-target" {
		f.foreground = "com.google.android.gm"
	}
	return nil
}

type semanticScrollDecisionFixture struct {
	calls       int
	firstChoice string
}

func (f *semanticScrollDecisionFixture) Decide(_ context.Context, _ *connect.Request[inferencev1.DecideRequest]) (*connect.Response[inferencev1.DecideResponse], error) {
	f.calls++
	choice := f.firstChoice
	if choice == "" {
		choice = "scroll_down"
	}
	if f.calls > 1 {
		choice = "control_000"
	}
	confidence := 0.95
	return connect.NewResponse(&inferencev1.DecideResponse{Provider: "fixture", Model: "scroll-target-fixture", Answers: []*inferencev1.DecisionAnswer{{Type: inferencev1.DecisionQuestionType_DECISION_QUESTION_TYPE_CHOICE, Choice: choice, Confidence: &confidence}}}), nil
}

func TestAgentScrollsOnceThenExecutesNewlyVisibleSemanticTarget(t *testing.T) {
	for _, direction := range []string{"down", "up"} {
		t.Run(direction, func(t *testing.T) {
			base := fakes.New("scroll-semantic-agent-"+direction, strategy.StatusAvailable, strategy.CapSemanticTree, strategy.CapInput, strategy.CapScreenshot, strategy.CapAppLifecycle)
			fixture := &semanticScrollAgentFixture{Strategy: base, foreground: "com.android.settings"}
			svc := New(strategyregistry.New(fixture))
			deviceID := "scroll-semantic-agent-" + direction
			svc.devices.Upsert(devicedomain.Record{ID: deviceID, StrategyID: fixture.ID(), Transport: "usb", Status: strategy.StatusAvailable, Health: strategy.StatusAvailable})
			decision := &semanticScrollDecisionFixture{firstChoice: "scroll_" + direction}
			planner := &sequenceAgentPlanner{}
			svc.SetAgentPlanner(planner)
			svc.SetSemanticOptionController(internalflows.NewSemanticOptionController(decision))

			run, err := svc.StartAgentWithPlanningMode(context.Background(), "Find the mail app by scrolling", deviceID, "operator", true, false, internalflows.DefaultAgentPolicy(), false, AgentOutcomeAssertions{ForegroundPackage: "com.google.android.gm"}, AgentPlanningDecision)
			require.NoError(t, err)
			require.Equal(t, "passed", run.Result.Disposition, "%+v", run.Result.Chapters)
			require.True(t, run.GoalVerified)
			require.True(t, fixture.scrolled)
			require.Equal(t, 2, decision.calls)
			require.Zero(t, planner.calls, "the semantic controller should reach and verify the target without generative fallback")
			calls := base.Calls()
			require.Len(t, calls, 2)
			require.Equal(t, "scroll-to", calls[0].Action, "the bounded scroll must execute through the existing flow owner")
			require.Equal(t, direction, calls[0].Direction)
			require.NotNil(t, calls[1].Pointer)
			require.Equal(t, "semantic-target", calls[1].Pointer.Kind)
		})
	}
}

func TestAgentUsesPlannedDPadMoveForVisibleTVControl(t *testing.T) {
	base := fakes.New("semantic-dpad-tv", strategy.StatusAvailable, strategy.CapInput, strategy.CapSemanticTree, strategy.CapScreenshot)
	fixture := &semanticDPadAgentFixture{Strategy: base}
	svc := New(strategyregistry.New(fixture))
	svc.devices.Upsert(devicedomain.Record{ID: "dpad-tv", Name: "Hisense Google TV", StrategyID: fixture.ID(), Transport: "usb", Status: strategy.StatusAvailable, Health: strategy.StatusAvailable})
	svc.SetAgentPlanner(&sequenceAgentPlanner{plans: []internalflows.AgentPlan{{GoalMet: true}}})
	svc.SetSemanticOptionController(internalflows.NewSemanticOptionController(semanticDPadDecisionFixture{}))
	policy := internalflows.DefaultAgentPolicy()
	policy.MaxIterations = 1
	_, err := svc.StartAgentWithAssertions(context.Background(), "open Settings", "dpad-tv", "operator", true, false, policy, false, AgentOutcomeAssertions{})
	require.NoError(t, err)
	require.Equal(t, 2, fixture.agentStateReads, "the agent should use bounded exact-transport state for both the initial and post-action observations")
	require.Len(t, base.Actuations, 1)
	require.NotNil(t, base.Actuations[0].Key)
	require.Equal(t, "KEYCODE_DPAD_RIGHT", base.Actuations[0].Key.Key)
}

func TestAgentVerifiesEveryPlannedDPadFocusBeforeContinuing(t *testing.T) {
	newService := func(t *testing.T, holdFocus bool) (*Service, *semanticDPadAgentFixture) {
		t.Helper()
		base := fakes.New("semantic-dpad-focus", strategy.StatusAvailable, strategy.CapInput, strategy.CapSemanticTree, strategy.CapScreenshot)
		fixture := &semanticDPadAgentFixture{Strategy: base, holdFocus: holdFocus}
		svc := New(strategyregistry.New(fixture))
		svc.devices.Upsert(devicedomain.Record{ID: "dpad-focus-tv", Name: "Hisense Google TV", StrategyID: fixture.ID(), Transport: "usb", Status: strategy.StatusAvailable, Health: strategy.StatusAvailable})
		return svc, fixture
	}

	t.Run("fresh focus advances each queued edge", func(t *testing.T) {
		svc, fixture := newService(t, false)
		policy := internalflows.DefaultAgentPolicy()
		policy.MaxIterations = 2
		run, err := svc.StartAgentWithPlanningMode(context.Background(), "Open Settings", "dpad-focus-tv", "operator", true, false, policy, false, AgentOutcomeAssertions{}, AgentPlanningDirect)
		require.NoError(t, err)
		require.Equal(t, []string{"KEYCODE_DPAD_RIGHT", "KEYCODE_DPAD_RIGHT"}, fixture.keys)
		require.False(t, run.GoalVerified, "intermediate focus movement is not terminal success")
		require.Contains(t, run.Result.Chapters[len(run.Result.Chapters)-1].Message, "budget exhausted")
	})

	t.Run("stale focus stops queued path", func(t *testing.T) {
		svc, fixture := newService(t, true)
		policy := internalflows.DefaultAgentPolicy()
		policy.MaxIterations = 3
		run, err := svc.StartAgentWithPlanningMode(context.Background(), "Open Settings", "dpad-focus-tv", "operator", true, false, policy, false, AgentOutcomeAssertions{SelectedControl: "Settings"}, AgentPlanningDirect)
		require.NoError(t, err)
		require.Equal(t, []string{"KEYCODE_DPAD_RIGHT"}, fixture.keys, "stale focus must not issue the queued second key")
		require.Empty(t, fixture.selected)
		require.False(t, run.GoalVerified)
		require.Equal(t, "failed", run.Result.Disposition)
		require.Contains(t, run.Result.Chapters[len(run.Result.Chapters)-1].Message, "expected focus was not freshly observed")
	})
}

func TestAgentReplansDPadPathAfterFreshFocusWhenTVLayoutChanges(t *testing.T) {
	base := fakes.New("semantic-dpad-reflow", strategy.StatusAvailable, strategy.CapInput, strategy.CapSemanticTree, strategy.CapScreenshot)
	fixture := &semanticDPadAgentFixture{Strategy: base, reflowAfterFocus: true}
	svc := New(strategyregistry.New(fixture))
	svc.devices.Upsert(devicedomain.Record{ID: "dpad-reflow-tv", Name: "Hisense Google TV", StrategyID: fixture.ID(), Transport: "usb", Status: strategy.StatusAvailable, Health: strategy.StatusAvailable})
	policy := internalflows.DefaultAgentPolicy()
	policy.MaxIterations = 2
	run, err := svc.StartAgentWithPlanningMode(context.Background(), "Open Settings", "dpad-reflow-tv", "operator", true, false, policy, false, AgentOutcomeAssertions{}, AgentPlanningDirect)
	require.NoError(t, err)
	require.Equal(t, []string{"KEYCODE_DPAD_RIGHT", "KEYCODE_DPAD_DOWN"}, fixture.keys, "the second key must use the fresh post-focus geometry instead of the original queued prediction")
	require.False(t, run.GoalVerified, "focus movement alone is not terminal success")
}

func TestAgentTVTargetClassificationUsesExplicitTVIdentity(t *testing.T) {
	for _, tc := range []struct {
		name, model string
		want        bool
	}{
		{name: "Hisense Google TV", want: true},
		{name: "Living Room", model: "Hisense 55U8", want: false},
		{name: "Moto G7", model: "Motorola", want: false},
	} {
		if got := isAgentTVTarget(tc.name, tc.model); got != tc.want {
			t.Errorf("isAgentTVTarget(%q,%q)=%v want %v", tc.name, tc.model, got, tc.want)
		}
	}
}

func TestDirectAgentGoalPlanUsesExplicitExactPackageWithoutModel(t *testing.T) {
	allowed := map[string]bool{"launch": true}
	plan, ok := directAgentGoalPlan("Launch package:com.example.reader", allowed)
	require.True(t, ok)
	require.Equal(t, internalflows.AgentPlan{StepKind: "launch", Action: "com.example.reader"}, plan)
	_, ok = directAgentGoalPlan("open Settings", allowed)
	require.False(t, ok)
	_, ok = directAgentGoalPlan("open package:com.example.reader", map[string]bool{})
	require.False(t, ok)
}

func TestDirectAgentGoalPlanCoversHomeAndExpectedCameraPackage(t *testing.T) {
	allowed := map[string]bool{"key": true, "launch": true, "settings-open": true}
	plan, ok := directAgentGoalPlanForAssertion("return_home", "", allowed)
	require.True(t, ok)
	require.Equal(t, internalflows.AgentPlan{StepKind: "key", Value: "KEYCODE_HOME"}, plan)
	plan, ok = directAgentGoalPlanForAssertion("open_camera", "com.android.camera2", allowed)
	require.True(t, ok)
	require.Equal(t, internalflows.AgentPlan{StepKind: "launch", Action: "com.android.camera2"}, plan)
	_, ok = directAgentGoalPlanForAssertion("open_camera", "", allowed)
	require.False(t, ok, "camera launch needs an exact independently asserted package")
	plan, ok = directAgentGoalPlanForAssertion("open_wifi_settings", "com.android.settings", allowed)
	require.True(t, ok)
	require.Equal(t, internalflows.AgentPlan{StepKind: "settings-open", Action: "wifi"}, plan)
	_, ok = directAgentGoalPlanForAssertion("open_wifi_settings", "", allowed)
	require.False(t, ok, "settings route needs an exact foreground assertion")
	plan, ok = directAgentGoalPlanForAssertion("open_network_settings", "com.android.tv.settings", allowed)
	require.True(t, ok)
	require.Equal(t, internalflows.AgentPlan{StepKind: "settings-open", Action: "network"}, plan)
	plan, ok = directAgentGoalPlanForAssertion("open_display_settings", "com.android.settings", allowed)
	require.True(t, ok)
	require.Equal(t, internalflows.AgentPlan{StepKind: "settings-open", Action: "display"}, plan)
	_, ok = directAgentGoalPlanForAssertion("open_display_settings", "", allowed)
	require.False(t, ok, "settings route needs an exact foreground assertion")
	for goal, action := range map[string]string{
		"open_sound_settings": "sound", "open_battery_settings": "battery",
		"open_storage_settings": "storage", "open_app_settings": "apps",
		"open_security_settings": "security", "open_location_settings": "location",
		"open_about_settings": "about",
	} {
		plan, ok = directAgentGoalPlanForAssertion(goal, "com.android.settings", allowed)
		require.True(t, ok, goal)
		require.Equal(t, internalflows.AgentPlan{StepKind: "settings-open", Action: action}, plan, goal)
		_, ok = directAgentGoalPlanForAssertion(goal, "", allowed)
		require.False(t, ok, goal)
	}
}

func TestDirectAgentHomeBeforeSemanticTargetRunsOnceForTypedTargetGoal(t *testing.T) {
	world := internalflows.AgentWorld{Goal: "Return to the home screen, then choose the Gmail icon for mail."}
	allowed := map[string]bool{"key": true}
	plan, ok := directAgentHomeBeforeSemanticTarget(world, "com.google.android.gm", allowed)
	require.True(t, ok)
	require.Equal(t, internalflows.AgentPlan{StepKind: "key", Value: "KEYCODE_HOME"}, plan)

	world.History = []internalflows.AgentHistory{{StepKind: "key", Target: "KEYCODE_HOME", Outcome: "completed"}}
	_, ok = directAgentHomeBeforeSemanticTarget(world, "com.google.android.gm", allowed)
	require.False(t, ok, "the ordered Home step must not repeat after its completed action")
	_, ok = directAgentHomeBeforeSemanticTarget(world, "", allowed)
	require.False(t, ok, "the route requires a typed foreground target")
}

func TestDirectAgentSemanticLabelPlanNeedsOneUniqueVisibleActionableLabel(t *testing.T) {
	allowed := map[string]bool{"semantic-target": true}
	snapshot := strategy.SemanticSnapshot{Elements: []strategy.SemanticElement{{Text: "Apps", Clickable: true, Enabled: true}, {Text: "Settings", Clickable: true, Enabled: true}}}
	plan, ok := directAgentSemanticLabelPlan("Open the Apps drawer", snapshot, allowed)
	require.True(t, ok)
	require.Equal(t, internalflows.AgentPlan{StepKind: "semantic-target", Action: "Apps"}, plan)
	_, ok = directAgentSemanticLabelPlan("Open the Settings app", strategy.SemanticSnapshot{Elements: []strategy.SemanticElement{{Text: "Settings", Clickable: true, Enabled: true}, {Text: "Settings", Clickable: true, Enabled: true}}}, allowed)
	require.False(t, ok, "duplicate labels must not become a guessed target")
	_, ok = directAgentSemanticLabelPlan("Open Settings", strategy.SemanticSnapshot{Elements: []strategy.SemanticElement{{Text: "Settings", Clickable: false, Enabled: true}}}, allowed)
	require.False(t, ok, "non-actionable labels must not become a target")
	_, ok = directAgentSemanticLabelPlan("Look for Apps", snapshot, allowed)
	require.False(t, ok, "non-imperative goals must stay on the normal planning route")
	_, ok = directAgentSemanticLabelPlan("Open the Allow prompt", strategy.SemanticSnapshot{Elements: []strategy.SemanticElement{{Text: "Allow", Clickable: true, Enabled: true}}}, allowed)
	require.False(t, ok, "consent goals must not be resolved by a direct route")
	_, ok = directAgentSemanticLabelPlan("Click Gmail to uninstall it", snapshot, allowed)
	require.False(t, ok, "an explicit uninstall goal must not be reinterpreted as a safe app-navigation step")
	_, ok = directAgentSemanticLabelPlan("Select Gmail, then turn off account sync", snapshot, allowed)
	require.False(t, ok, "an account-change goal must not be reinterpreted as a safe app-navigation step")
	checked := true
	_, ok = directAgentSemanticLabelPlan("Open Wi-Fi", strategy.SemanticSnapshot{Elements: []strategy.SemanticElement{{Text: "Wi-Fi", Clickable: true, Enabled: true, Checked: &checked}}}, allowed)
	require.False(t, ok, "checked controls may be toggles and must not be clicked by label matching")
}

func TestDirectAgentSemanticLabelPlanResolvesHeldOutGmailNavigationVerbs(t *testing.T) {
	allowed := map[string]bool{"semantic-target": true}
	snapshot := strategy.SemanticSnapshot{Elements: []strategy.SemanticElement{
		{Text: "Camera", Clickable: true, Enabled: true},
		{Text: "Gmail", Clickable: true, Enabled: true},
	}}
	for _, goal := range []string{
		"Find the Gmail tile and choose it to access mail.",
		"Return to the home screen, then choose the Gmail icon for mail.",
		"Navigate from Camera to Gmail with the home screen icon.",
		"Open Gmail from Camera.",
		"Launch the Gmail tile from Camera.",
		"Choose Gmail from Camera.",
	} {
		plan, ok := directAgentSemanticLabelPlan(goal, snapshot, allowed)
		require.Truef(t, ok, "goal %q should resolve its unique visible app label", goal)
		require.Equal(t, internalflows.AgentPlan{StepKind: "semantic-target", Action: "Gmail"}, plan)
	}
}

func TestDirectAgentSemanticTargetClauseDropsNavigationSource(t *testing.T) {
	for _, tc := range []struct {
		goal string
		want string
	}{
		{goal: "Navigate from Camera to Gmail with the home screen icon.", want: "gmail"},
		{goal: "Open Gmail from Camera.", want: "gmail"},
		{goal: "Launch the Gmail tile from Camera.", want: "gmail tile"},
		{goal: "Choose Gmail from Camera.", want: "gmail"},
		{goal: "Open Gmail from Camera to place a video call.", want: "open gmail from camera to place a video call."},
		{goal: "Click Camera from the Gmail screen.", want: "camera"},
	} {
		require.Equal(t, tc.want, directAgentSemanticTargetClause(tc.goal), tc.goal)
	}
	_, ok := directAgentSemanticLabelPlan("Open Gmail from Camera to place a video call.", strategy.SemanticSnapshot{Elements: []strategy.SemanticElement{
		{Text: "Camera", Clickable: true, Enabled: true},
		{Text: "Gmail", Clickable: true, Enabled: true},
	}}, map[string]bool{"semantic-target": true})
	require.False(t, ok, "compound target/source wording must remain ambiguous rather than select one visible label")
}

func TestDirectAgentSemanticLabelIntentIsNarrow(t *testing.T) {
	allowed := map[string]bool{"semantic-target": true}
	require.True(t, directAgentSemanticLabelIntent("Open the Apps drawer", allowed))
	require.True(t, directAgentSemanticLabelIntent("Find the Gmail tile and choose it to access mail", allowed))
	require.False(t, directAgentSemanticLabelIntent("Look for Apps", allowed))
	require.False(t, directAgentSemanticLabelIntent("Launch package:com.android.settings", allowed))
	require.False(t, directAgentSemanticLabelIntent("Open Wi-Fi settings", allowed))
	require.False(t, directAgentSemanticLabelIntent("Click Gmail to uninstall it", allowed))
	require.False(t, directAgentSemanticLabelIntent("Open the Apps drawer", map[string]bool{}))
}

type semanticTerminalAgentFixture struct {
	*fakes.Strategy
	foreground string
}

func (f *semanticTerminalAgentFixture) ReadState(context.Context) (strategy.DeviceState, error) {
	return strategy.DeviceState{ScreenState: "on", LockState: "unlocked", ForegroundPackage: f.foreground}, nil
}

func (f *semanticTerminalAgentFixture) ObserveSemantics(context.Context) (strategy.SemanticSnapshot, error) {
	return strategy.SemanticSnapshot{Elements: []strategy.SemanticElement{{Text: "Gmail", Description: "Predicted app: Gmail", Enabled: true, Clickable: true, Focusable: true}}}, nil
}

func (f *semanticTerminalAgentFixture) ResolveSemantic(context.Context, string) (strategy.SemanticResult, error) {
	return strategy.SemanticResult{Bounds: []float64{0, 0, 1, 1}, Confidence: 1}, nil
}

func (f *semanticTerminalAgentFixture) Actuate(ctx context.Context, action strategy.Actuation) error {
	if err := f.Strategy.Actuate(ctx, action); err != nil {
		return err
	}
	if action.Pointer != nil && action.Pointer.Kind == "semantic-target" {
		f.foreground = "com.google.android.gm"
	}
	return nil
}

type semanticTerminalDecisionFixture struct{}

func (semanticTerminalDecisionFixture) Decide(_ context.Context, _ *connect.Request[inferencev1.DecideRequest]) (*connect.Response[inferencev1.DecideResponse], error) {
	confidence := 0.95
	return connect.NewResponse(&inferencev1.DecideResponse{Provider: "fixture", Model: "fixture-accurate", Answers: []*inferencev1.DecisionAnswer{{Type: inferencev1.DecisionQuestionType_DECISION_QUESTION_TYPE_CHOICE, Choice: "control_000", Confidence: &confidence}}}), nil
}

type semanticDeadlineDecisionFixture struct{}

func (semanticDeadlineDecisionFixture) Decide(context.Context, *connect.Request[inferencev1.DecideRequest]) (*connect.Response[inferencev1.DecideResponse], error) {
	return nil, context.DeadlineExceeded
}

type waitsForPlannerDeadline struct{ calls int }

func (p *waitsForPlannerDeadline) Plan(ctx context.Context, _ internalflows.AgentWorld) (internalflows.AgentPlan, error) {
	p.calls++
	<-ctx.Done()
	return internalflows.AgentPlan{}, ctx.Err()
}

type latePlanAfterDeadline struct{}

func (latePlanAfterDeadline) Plan(ctx context.Context, _ internalflows.AgentWorld) (internalflows.AgentPlan, error) {
	<-ctx.Done()
	return internalflows.AgentPlan{StepKind: "semantic-target", Action: "Timer"}, nil
}

func TestSemanticDecisionDeadlineBoundsGenerativeFallback(t *testing.T) {
	base := fakes.New("semantic-deadline-fallback", strategy.StatusAvailable, strategy.CapInput, strategy.CapSemanticTree, strategy.CapScreenshot)
	fixture := &semanticTerminalAgentFixture{Strategy: base, foreground: "com.google.android.apps.nexuslauncher"}
	svc := New(strategyregistry.New(fixture))
	svc.devices.Upsert(devicedomain.Record{ID: fixture.ID(), StrategyID: fixture.ID(), Transport: "usb", Status: strategy.StatusAvailable, Health: strategy.StatusAvailable})
	controller := internalflows.NewSemanticOptionController(semanticDeadlineDecisionFixture{})
	svc.SetSemanticOptionController(controller)
	planner := &waitsForPlannerDeadline{}
	svc.SetAgentPlanner(planner)

	run, err := svc.StartAgentWithPlanningMode(context.Background(), "Show the screen used to set a countdown.", fixture.ID(), "operator", true, false, internalflows.DefaultAgentPolicy(), false, AgentOutcomeAssertions{SelectedControl: "Timer"}, AgentPlanningDecision)
	require.NoError(t, err)
	require.Equal(t, 1, planner.calls)
	require.Equal(t, "failed", run.Result.Disposition)
	require.False(t, run.GoalVerified)
	require.Zero(t, run.ActionAttempts, "a timed-out decision and fallback must not actuate a guessed option")
	require.Len(t, run.InferenceCalls, 1)
	require.Equal(t, "deadline_exceeded", run.InferenceCalls[0].Outcome)
	require.Equal(t, "cold_start", run.InferenceCalls[0].DeadlineClass)
	require.Equal(t, int64(20_000), run.InferenceCalls[0].DeadlineMS)
	require.LessOrEqual(t, run.StageMetrics.FallbackPlannerMS, controller.Timeout.Milliseconds()+500)
	require.Greater(t, run.StageMetrics.FallbackPlannerMS, int64(0))
	require.Equal(t, controller.FallbackTimeout.Milliseconds(), run.StageMetrics.FallbackDeadlineMS)
	require.Equal(t, "deadline_exceeded", run.StageMetrics.FallbackOutcome)
}

func TestSemanticFallbackRejectsPlanReturnedAfterDeadline(t *testing.T) {
	base := fakes.New("semantic-late-fallback", strategy.StatusAvailable, strategy.CapInput, strategy.CapSemanticTree, strategy.CapScreenshot)
	fixture := &semanticTerminalAgentFixture{Strategy: base, foreground: "com.google.android.apps.nexuslauncher"}
	svc := New(strategyregistry.New(fixture))
	svc.devices.Upsert(devicedomain.Record{ID: fixture.ID(), StrategyID: fixture.ID(), Transport: "usb", Status: strategy.StatusAvailable, Health: strategy.StatusAvailable})
	controller := internalflows.NewSemanticOptionController(semanticDeadlineDecisionFixture{})
	controller.FallbackTimeout = time.Millisecond
	svc.SetSemanticOptionController(controller)
	svc.SetAgentPlanner(latePlanAfterDeadline{})

	run, err := svc.StartAgentWithPlanningMode(context.Background(), "Show the screen used to set a countdown.", fixture.ID(), "operator", true, false, internalflows.DefaultAgentPolicy(), false, AgentOutcomeAssertions{SelectedControl: "Timer"}, AgentPlanningDecision)
	require.NoError(t, err)
	require.Equal(t, "failed", run.Result.Disposition)
	require.False(t, run.GoalVerified)
	require.Zero(t, run.ActionAttempts, "late fallback plan must not actuate")
	require.Equal(t, int64(1), run.StageMetrics.FallbackDeadlineMS)
	require.Equal(t, "deadline_exceeded", run.StageMetrics.FallbackOutcome)
}

type semanticHomeThenGmailFixture struct {
	*fakes.Strategy
	foreground string
}

func (f *semanticHomeThenGmailFixture) ReadState(context.Context) (strategy.DeviceState, error) {
	return strategy.DeviceState{ScreenState: "on", LockState: "unlocked", ForegroundPackage: f.foreground}, nil
}

func (f *semanticHomeThenGmailFixture) ObserveSemantics(context.Context) (strategy.SemanticSnapshot, error) {
	return strategy.SemanticSnapshot{Elements: []strategy.SemanticElement{{Text: "Gmail", Enabled: true, Clickable: true}}}, nil
}

func (f *semanticHomeThenGmailFixture) ResolveSemantic(context.Context, string) (strategy.SemanticResult, error) {
	return strategy.SemanticResult{Bounds: []float64{0, 0, 1, 1}, Confidence: 1}, nil
}

func (f *semanticHomeThenGmailFixture) Actuate(ctx context.Context, action strategy.Actuation) error {
	if err := f.Strategy.Actuate(ctx, action); err != nil {
		return err
	}
	if action.Key != nil && action.Key.Key == "KEYCODE_HOME" {
		f.foreground = "com.google.android.apps.nexuslauncher"
	}
	if action.Pointer != nil && action.Pointer.Kind == "semantic-target" {
		f.foreground = "com.google.android.gm"
	}
	return nil
}

func TestAgentUsesTypedHomeThenVisibleSemanticTargetRoute(t *testing.T) {
	for _, tc := range []struct{ id, start, goal string }{
		{id: "launcher", start: "com.google.android.apps.nexuslauncher", goal: "Find the Gmail tile and choose it to access mail."},
		{id: "settings", start: "com.android.settings", goal: "Return to the home screen, then choose the Gmail icon for mail."},
		{id: "settings-source-target", start: "com.android.settings", goal: "Navigate from Settings to Gmail with the home screen icon."},
		{id: "camera", start: "com.android.camera2", goal: "Navigate from Camera to Gmail with the home screen icon."},
	} {
		t.Run(tc.id, func(t *testing.T) {
			base := fakes.New("semantic-home-gmail-"+tc.id, strategy.StatusAvailable, strategy.CapInput, strategy.CapSemanticTree, strategy.CapScreenshot)
			fixture := &semanticHomeThenGmailFixture{Strategy: base, foreground: tc.start}
			svc := New(strategyregistry.New(fixture))
			svc.devices.Upsert(devicedomain.Record{ID: fixture.ID(), StrategyID: fixture.ID(), Transport: "usb", Status: strategy.StatusAvailable, Health: strategy.StatusAvailable})
			svc.SetSemanticOptionController(internalflows.NewSemanticOptionController(semanticTerminalDecisionFixture{}))
			planner := &sequenceAgentPlanner{plans: []internalflows.AgentPlan{{GoalMet: false}}}
			svc.SetAgentPlanner(planner)

			run, err := svc.StartAgentWithPlanningMode(context.Background(), tc.goal, fixture.ID(), "operator", true, false, internalflows.DefaultAgentPolicy(), false, AgentOutcomeAssertions{ForegroundPackage: "com.google.android.gm"}, AgentPlanningDecision)
			require.NoError(t, err)
			require.Equal(t, "passed", run.Result.Disposition, "%+v", run.Result.Chapters)
			require.True(t, run.GoalVerified)
			expectedActions := 1
			if tc.id != "launcher" {
				expectedActions = 2
			}
			require.Equal(t, expectedActions, run.ActionAttempts)
			require.Zero(t, planner.calls)
			require.Empty(t, run.InferenceCalls, "unambiguous direct navigation should not need a model call")
			require.Equal(t, 1, run.StageMetrics.DirectSemanticLabelMatches)
			require.Zero(t, run.StageMetrics.DirectTypedRouteAttempts)
			require.Zero(t, run.StageMetrics.NavigationMemoryReplayAttempts)
			require.Zero(t, run.StageMetrics.DecisionCalls)
			if tc.id == "launcher" {
				require.Zero(t, run.StageMetrics.DirectHomeNavigationAttempts)
			} else {
				require.Equal(t, 1, run.StageMetrics.DirectHomeNavigationAttempts)
			}
			require.Equal(t, "com.google.android.gm", fixture.foreground)
		})
	}
}

func TestSemanticOptionActionStopsWhenTypedTerminalAssertionIsMet(t *testing.T) {
	base := fakes.New("semantic-terminal", strategy.StatusAvailable, strategy.CapInput, strategy.CapSemanticTree, strategy.CapScreenshot)
	fixture := &semanticTerminalAgentFixture{Strategy: base, foreground: "com.google.android.apps.nexuslauncher"}
	svc := New(strategyregistry.New(fixture))
	svc.devices.Upsert(devicedomain.Record{ID: fixture.ID(), StrategyID: fixture.ID(), Transport: "usb", Status: strategy.StatusAvailable, Health: strategy.StatusAvailable})
	svc.SetSemanticOptionController(internalflows.NewSemanticOptionController(semanticTerminalDecisionFixture{}))
	planner := &sequenceAgentPlanner{plans: []internalflows.AgentPlan{{GoalMet: false}}}
	svc.SetAgentPlanner(planner)

	run, err := svc.StartAgentWithPlanningMode(context.Background(), "Find Gmail", fixture.ID(), "operator", true, false, internalflows.DefaultAgentPolicy(), false, AgentOutcomeAssertions{ForegroundPackage: "com.google.android.gm"}, AgentPlanningDecision)
	require.NoError(t, err)
	require.Equal(t, "passed", run.Result.Disposition, "%+v", run.Result.Chapters)
	require.True(t, run.GoalVerified)
	require.Equal(t, 1, run.ActionAttempts)
	require.Equal(t, 1, run.ActionCompletions)
	require.Zero(t, planner.calls, "a verified terminal action must stop before another planner call")
	require.Len(t, run.InferenceCalls, 1)
	require.Equal(t, "selected", run.InferenceCalls[0].Outcome)
	require.Equal(t, 1, run.StageMetrics.DecisionCalls)
	require.Zero(t, run.StageMetrics.DirectTypedRouteAttempts)
	require.Zero(t, run.StageMetrics.DirectHomeNavigationAttempts)
	require.Zero(t, run.StageMetrics.DirectSemanticLabelMatches)
	require.Zero(t, run.StageMetrics.NavigationMemoryReplayAttempts)
}

func TestVerifyAgentWiFiSettingsSurfaceRequiresPageSpecificSemanticEvidence(t *testing.T) {
	state := strategy.DeviceState{ForegroundPackage: "com.android.settings"}
	require.NoError(t, verifyAgentWiFiSettingsSurface(&strategy.SemanticSnapshot{Elements: []strategy.SemanticElement{{Text: "Wi-Fi"}}}, state))
	require.ErrorContains(t, verifyAgentWiFiSettingsSurface(&strategy.SemanticSnapshot{Elements: []strategy.SemanticElement{{Text: "Internet"}}}, state), "page was not independently identified")
	require.Error(t, verifyAgentWiFiSettingsSurface(&strategy.SemanticSnapshot{Elements: []strategy.SemanticElement{{Text: "Wi-Fi"}}}, strategy.DeviceState{ForegroundPackage: "com.example.other"}))
}

func mustSettingsProof(t *testing.T, goal string) agentSettingsSurfaceProof {
	t.Helper()
	proof, ok := agentSettingsSurfaceProofForGoal(goal)
	require.True(t, ok)
	return proof
}

func TestVerifyAgentSettingsSurfaceRequiresPageTitleNotRootMenuRow(t *testing.T) {
	state := strategy.DeviceState{ForegroundPackage: "com.android.settings", DisplayHeight: 2270, DisplayWidth: 1080}
	title := func(text string) []strategy.SemanticElement {
		return []strategy.SemanticElement{{Text: text, Bounds: [4]int{216, 153, 352, 234}}}
	}
	rootRow := func(text string) []strategy.SemanticElement {
		return []strategy.SemanticElement{{Text: text, Bounds: [4]int{216, 923, 373, 988}}}
	}
	wifi, ok := agentSettingsSurfaceProofForGoal("open_wifi_settings")
	require.True(t, ok)
	// Android reports a non-breaking hyphen in "Wi‑Fi".
	require.NoError(t, verifyAgentSettingsSurface(&strategy.SemanticSnapshot{Elements: title("Wi\u2011Fi")}, state, wifi))
	require.NoError(t, verifyAgentSettingsSurface(&strategy.SemanticSnapshot{Truncated: true, Elements: title("Display")}, state, mustSettingsProof(t, "open_display_settings")), "a clipped unrelated label must not hide an intact top-bar title")
	require.ErrorContains(t, verifyAgentSettingsSurface(&strategy.SemanticSnapshot{Elements: rootRow("Wi‑Fi")}, state, wifi), "page was not independently identified")

	display, ok := agentSettingsSurfaceProofForGoal("open_display_settings")
	require.True(t, ok)
	require.NoError(t, verifyAgentSettingsSurface(&strategy.SemanticSnapshot{Elements: title("Display")}, state, display))
	require.ErrorContains(t, verifyAgentSettingsSurface(&strategy.SemanticSnapshot{Elements: rootRow("Display")}, state, display), "page was not independently identified")

	accessibility, ok := agentSettingsSurfaceProofForGoal("open_accessibility_settings")
	require.True(t, ok)
	require.NoError(t, verifyAgentSettingsSurface(&strategy.SemanticSnapshot{Elements: title("Accessibility")}, state, accessibility))
	require.ErrorContains(t, verifyAgentSettingsSurface(&strategy.SemanticSnapshot{Elements: rootRow("Accessibility")}, state, accessibility), "page was not independently identified")
	require.ErrorContains(t, verifyAgentSettingsSurface(&strategy.SemanticSnapshot{Elements: title("Accessibility")}, strategy.DeviceState{ForegroundPackage: "com.example.other", DisplayHeight: 2270}, accessibility), "foreground")

	for _, tc := range []struct {
		goal, title string
	}{
		{"open_sound_settings", "Sound"},
		{"open_battery_settings", "Battery Saver"},
		{"open_storage_settings", "Storage"},
		{"open_app_settings", "App info"},
		{"open_security_settings", "Security"},
		{"open_location_settings", "Location"},
		{"open_about_settings", "About phone"},
	} {
		proof := mustSettingsProof(t, tc.goal)
		require.NoError(t, verifyAgentSettingsSurface(&strategy.SemanticSnapshot{Elements: title(tc.title)}, state, proof), tc.goal)
		require.ErrorContains(t, verifyAgentSettingsSurface(&strategy.SemanticSnapshot{Elements: rootRow(tc.title)}, state, proof), "page was not independently identified", "%s root menu row must not satisfy page proof", tc.goal)
	}
}

func TestDirectAgentHomeRouteVerifiesForegroundWithoutPlanner(t *testing.T) {
	const launcher = "com.google.android.apps.nexuslauncher"
	fixture := &agentLifecycleStateFixture{Strategy: fakes.New("agent-direct-home", strategy.StatusAvailable, strategy.CapInput), foreground: launcher}
	svc := New(strategyregistry.New(fixture))
	svc.devices.Upsert(devicedomain.Record{ID: "agent-direct-home", StrategyID: fixture.ID(), Transport: "usb", Status: strategy.StatusAvailable, Health: strategy.StatusAvailable, Capabilities: []strategy.Capability{{Name: strategy.CapInput, Status: strategy.StatusAvailable}}})
	planner := &sequenceAgentPlanner{plans: []internalflows.AgentPlan{{GoalMet: true}}}
	svc.SetAgentPlanner(planner)
	run, err := svc.StartAgentWithPlanningMode(context.Background(), "return_home", "agent-direct-home", "operator", true, false, internalflows.DefaultAgentPolicy(), false, AgentOutcomeAssertions{ForegroundPackage: launcher}, AgentPlanningDirect)
	require.NoError(t, err)
	require.True(t, run.GoalVerified, "run: %+v", run)
	require.Equal(t, "passed", run.Result.Disposition)
	require.Equal(t, AgentPlanningDirect, run.PlanningMode)
	require.Zero(t, planner.calls)
	require.Equal(t, 1, run.ActionAttempts)
}

func TestAgentExecutesExactPackageRouteAndVerifiesWithoutInference(t *testing.T) {
	const packageName = "com.example.reader"
	fixture := &agentLifecycleStateFixture{Strategy: fakes.New("agent-direct-package", strategy.StatusAvailable, strategy.CapAppLifecycle), foregroundOnLaunch: packageName}
	svc := New(strategyregistry.New(fixture))
	svc.devices.Upsert(devicedomain.Record{ID: "agent-direct-package", StrategyID: fixture.ID(), Transport: "usb", Status: strategy.StatusAvailable, Health: strategy.StatusAvailable, Capabilities: []strategy.Capability{{Name: strategy.CapAppLifecycle, Status: strategy.StatusAvailable}}})
	planner := &sequenceAgentPlanner{plans: []internalflows.AgentPlan{{GoalMet: true}}}
	svc.SetAgentPlanner(planner)
	run, err := svc.StartAgentWithAssertions(context.Background(), "launch package:"+packageName, "agent-direct-package", "operator", true, false, internalflows.DefaultAgentPolicy(), false, AgentOutcomeAssertions{ForegroundPackage: packageName})
	require.NoError(t, err)
	require.Equal(t, "completed", run.State)
	require.True(t, run.GoalVerified)
	require.Equal(t, 0, planner.calls)
	require.Empty(t, run.InferenceCalls)
}

func TestAgentReplaysCachedTerminalGoalWithoutModelCall(t *testing.T) {
	selected := true
	base := fakes.New("agent-navigation-memory", strategy.StatusAvailable, strategy.CapInput, strategy.CapSemanticTree, strategy.CapScreenshot)
	fixture := &semanticAgentFixture{semanticSnapshotFixture: &semanticSnapshotFixture{Strategy: base, selected: &selected}}
	db, err := sql.Open("sqlite", "file:agent-navigation-memory?mode=memory&cache=shared")
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	svc, err := NewWithDB(strategyregistry.New(fixture), db)
	require.NoError(t, err)
	svc.devices.Upsert(devicedomain.Record{ID: "memory-target", StrategyID: fixture.ID(), Transport: "usb", Status: strategy.StatusAvailable, Health: strategy.StatusAvailable})
	snapshot, err := fixture.ObserveSemantics(context.Background())
	require.NoError(t, err)
	goalKey, err := internalflows.HashAgentPayload(map[string]string{"goal": "open settings", "selected": "Settings", "foreground_package": "", "screen_state": ""})
	require.NoError(t, err)
	require.NoError(t, svc.RememberVerifiedGoal(context.Background(), "memory-target", goalKey, snapshot, "prior-run", time.Now().UTC()))
	planner := &sequenceAgentPlanner{plans: []internalflows.AgentPlan{{GoalMet: true}}}
	svc.SetAgentPlanner(planner)
	run, err := svc.StartAgentWithAssertions(context.Background(), "open settings", "memory-target", "operator", true, false, internalflows.DefaultAgentPolicy(), false, AgentOutcomeAssertions{SelectedControl: "Settings"})
	require.NoError(t, err)
	require.Equal(t, "completed", run.State)
	require.True(t, run.GoalVerified)
	require.Zero(t, planner.calls, "known terminal screen should verify without calling generative planner")
	require.Empty(t, base.Actuations)
}

type semanticGraphReplayFixture struct {
	*fakes.Strategy
	snapshots  []strategy.SemanticSnapshot
	errors     map[int]error
	foreground string
	index      int
	agentReads int
	broadReads int
	freshReads int
	lifecycle  []strategy.AppLifecycleRequest
}

type navigationReadCounter struct {
	*sql.DB
	queries int
}

func (db *navigationReadCounter) QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error) {
	if strings.Contains(query, "device_navigation_goal_screens") || strings.Contains(query, "device_navigation_transitions") {
		db.queries++
	}
	return db.DB.QueryContext(ctx, query, args...)
}

type countingDecisionRunner struct{ calls int }

type countingLeaseDecisionRunner struct {
	countingDecisionRunner
	acquires, renewals, releases int
}

func (r *countingLeaseDecisionRunner) AcquireLease(context.Context, *connect.Request[inferencev1.AcquireLeaseRequest]) (*connect.Response[inferencev1.AcquireLeaseResponse], error) {
	r.acquires++
	return connect.NewResponse(&inferencev1.AcquireLeaseResponse{Status: inferencev1.ResidencyLeaseStatus_RESIDENCY_LEASE_STATUS_ACQUIRED, LeaseId: "opaque", ResourceRole: "decide.local.accurate", Model: "fixture", Digest: "sha256:fixture", ExpiresAtUnixMs: time.Now().Add(time.Minute).UnixMilli(), DeclaredVramBytes: 1, ResidencyMemoryObserved: true}), nil
}
func (r *countingLeaseDecisionRunner) RenewLease(context.Context, *connect.Request[inferencev1.RenewLeaseRequest]) (*connect.Response[inferencev1.RenewLeaseResponse], error) {
	r.renewals++
	return connect.NewResponse(&inferencev1.RenewLeaseResponse{Status: inferencev1.ResidencyLeaseStatus_RESIDENCY_LEASE_STATUS_ACQUIRED, LeaseId: "opaque", ResourceRole: "decide.local.accurate", ExpiresAtUnixMs: time.Now().Add(time.Minute).UnixMilli()}), nil
}
func (r *countingLeaseDecisionRunner) ReleaseLease(context.Context, *connect.Request[inferencev1.ReleaseLeaseRequest]) (*connect.Response[inferencev1.ReleaseLeaseResponse], error) {
	r.releases++
	return connect.NewResponse(&inferencev1.ReleaseLeaseResponse{Released: true}), nil
}

func (r *countingDecisionRunner) Decide(context.Context, *connect.Request[inferencev1.DecideRequest]) (*connect.Response[inferencev1.DecideResponse], error) {
	r.calls++
	return connect.NewResponse(&inferencev1.DecideResponse{}), nil
}

func (f *semanticGraphReplayFixture) ReadState(context.Context) (strategy.DeviceState, error) {
	f.broadReads++
	return strategy.DeviceState{ScreenState: "on", LockState: "unlocked", ForegroundPackage: f.foreground}, nil
}
func (f *semanticGraphReplayFixture) ReadAgentState(context.Context) (strategy.DeviceState, error) {
	f.agentReads++
	return strategy.DeviceState{ScreenState: "on", LockState: "unlocked", ForegroundPackage: f.foreground}, nil
}
func (f *semanticGraphReplayFixture) ResolveSemantic(context.Context, string) (strategy.SemanticResult, error) {
	return strategy.SemanticResult{Bounds: []float64{0, 0, 1, 1}, Confidence: 1}, nil
}
func (f *semanticGraphReplayFixture) ObserveSemantics(context.Context) (strategy.SemanticSnapshot, error) {
	i := f.index
	if i < len(f.snapshots) {
		f.index++
	} else {
		i = len(f.snapshots) - 1
	}
	if err := f.errors[i]; err != nil {
		return strategy.SemanticSnapshot{}, err
	}
	return f.snapshots[i], nil
}

func (f *semanticGraphReplayFixture) ObserveSemanticsFresh(ctx context.Context) (strategy.SemanticSnapshot, error) {
	f.freshReads++
	return f.ObserveSemantics(ctx)
}

func (f *semanticGraphReplayFixture) AppLifecycle(_ context.Context, request strategy.AppLifecycleRequest) (strategy.AppLifecycleResult, error) {
	f.lifecycle = append(f.lifecycle, request)
	if request.Operation == "launch" {
		f.foreground = request.Package
	}
	return strategy.AppLifecycleResult{Operation: request.Operation, Package: request.Package, Status: strategy.StatusAvailable}, nil
}

func TestAgentViableTypedAppRoutePrecedesCachedNavigation(t *testing.T) {
	selected, unselected := true, false
	from := strategy.SemanticSnapshot{Elements: []strategy.SemanticElement{{Text: "Home", Focusable: true, Enabled: true}, {Text: "Reader", Clickable: true, Enabled: true, Selected: &unselected}}}
	to := strategy.SemanticSnapshot{Elements: []strategy.SemanticElement{{Text: "Home", Focusable: true, Enabled: true}, {Text: "Reader", Clickable: true, Enabled: true, Focused: true, Selected: &selected}}}
	base := fakes.New("agent-direct-before-memory", strategy.StatusAvailable, strategy.CapInput, strategy.CapSemanticTree, strategy.CapScreenshot, strategy.CapAppLifecycle)
	const packageName = "com.example.reader"
	fixture := &semanticGraphReplayFixture{Strategy: base, snapshots: []strategy.SemanticSnapshot{from, to}}
	db, err := sql.Open("sqlite", "file:agent-direct-before-memory?mode=memory&cache=shared")
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	svc, err := NewWithDB(strategyregistry.New(fixture), db)
	require.NoError(t, err)
	const deviceID = "direct-before-memory"
	svc.devices.Upsert(devicedomain.Record{ID: deviceID, StrategyID: fixture.ID(), Transport: "usb", Status: strategy.StatusAvailable, Health: strategy.StatusAvailable})
	goalText := "launch package:" + packageName
	goalKey, err := internalflows.HashAgentPayload(map[string]string{"goal": goalText, "selected": "", "foreground_package": packageName, "screen_state": ""})
	require.NoError(t, err)
	require.NoError(t, svc.RememberVerifiedGoal(context.Background(), deviceID, goalKey, to, "prior-terminal", time.Now().UTC()))
	require.NoError(t, svc.RememberNavigationTransition(context.Background(), deviceID, navigationmemory.Transition{From: navigationmemory.Fingerprint(from), Action: "click", Target: "Reader", To: navigationmemory.Fingerprint(to), Evidence: "prior-edge", Confirmed: true}, time.Now().UTC()))
	planner := &sequenceAgentPlanner{plans: []internalflows.AgentPlan{{GoalMet: true}}}
	svc.SetAgentPlanner(planner)

	run, err := svc.StartAgentWithAssertions(context.Background(), goalText, deviceID, "operator", true, false, internalflows.DefaultAgentPolicy(), false, AgentOutcomeAssertions{ForegroundPackage: packageName})
	require.NoError(t, err)
	require.Equal(t, "passed", run.Result.Disposition, "%+v", run.Result.Chapters)
	require.True(t, run.GoalVerified)
	require.Equal(t, []string{"launch"}, lifecycleOperations(fixture.lifecycle))
	require.Equal(t, packageName, fixture.lifecycle[0].Package)
	require.False(t, run.StageMetrics.NavigationMemoryHit, "the viable typed app route takes precedence over a cached UI path")
	require.Equal(t, 1, run.StageMetrics.DirectRouteSteps)
	require.Zero(t, planner.calls)
	require.Empty(t, run.InferenceCalls)
}

func TestAgentReplaysKnownNavigationEdgeAndVerifiesTerminalWithoutModel(t *testing.T) {
	selected, unselected := true, false
	now := time.Now()
	from := strategy.SemanticSnapshot{Source: "fixture", ObservedAt: now, Elements: []strategy.SemanticElement{{Text: "Home", Bounds: [4]int{0, 0, 40, 40}, Focusable: true, Enabled: true, Focused: true}, {Text: "Settings", Bounds: [4]int{60, 0, 100, 40}, Focusable: true, Clickable: true, Enabled: true, Selected: &unselected}}}
	middle := strategy.SemanticSnapshot{Source: "fixture", ObservedAt: now, Elements: []strategy.SemanticElement{{Text: "Home", Bounds: [4]int{0, 0, 40, 40}, Focusable: true, Enabled: true}, {Text: "Settings", Bounds: [4]int{60, 0, 100, 40}, Focusable: true, Clickable: true, Enabled: true, Focused: true, Selected: &selected}, {Text: "System", Bounds: [4]int{100, 0, 140, 40}, Clickable: true, Enabled: true, Selected: &unselected}}}
	to := strategy.SemanticSnapshot{Source: "fixture", ObservedAt: now, Elements: []strategy.SemanticElement{{Text: "Home", Bounds: [4]int{0, 0, 40, 40}, Focusable: true, Enabled: true}, {Text: "Settings", Bounds: [4]int{60, 0, 100, 40}, Focusable: true, Clickable: true, Enabled: true, Selected: &selected}, {Text: "System", Bounds: [4]int{100, 0, 140, 40}, Clickable: true, Enabled: true, Focused: true, Selected: &selected}}}
	require.NotEqual(t, navigationmemory.Fingerprint(middle), navigationmemory.Fingerprint(to))
	base := fakes.New("agent-navigation-replay", strategy.StatusAvailable, strategy.CapInput, strategy.CapSemanticTree, strategy.CapScreenshot)
	const packageName = "com.example.reader"
	fixture := &semanticGraphReplayFixture{Strategy: base, snapshots: []strategy.SemanticSnapshot{from, middle, to}, foreground: packageName}
	db, err := sql.Open("sqlite", "file:agent-navigation-replay?mode=memory&cache=shared")
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	countedDB := &navigationReadCounter{DB: db}
	svc, err := NewWithDB(strategyregistry.New(fixture), countedDB)
	require.NoError(t, err)
	const deviceID = "navigation-tv"
	svc.devices.Upsert(devicedomain.Record{ID: deviceID, Name: "Hisense Google TV", StrategyID: fixture.ID(), Transport: "usb", Status: strategy.StatusAvailable, Health: strategy.StatusAvailable})
	goalKey, err := internalflows.HashAgentPayload(map[string]string{"goal": "launch package:" + packageName, "selected": "", "foreground_package": packageName, "screen_state": ""})
	require.NoError(t, err)
	require.NoError(t, svc.RememberVerifiedGoal(context.Background(), deviceID, goalKey, to, "previous-terminal-run", time.Now().UTC()))
	first := navigationmemory.Transition{From: navigationmemory.Fingerprint(from), Action: "click", Target: "Settings", To: navigationmemory.Fingerprint(middle), Evidence: "previous-transition-run", Confirmed: true}
	second := navigationmemory.Transition{From: navigationmemory.Fingerprint(middle), Action: "click", Target: "System", To: navigationmemory.Fingerprint(to), Evidence: "previous-transition-run", Confirmed: true}
	require.NoError(t, svc.RememberNavigationTransition(context.Background(), deviceID, first, time.Now().UTC()))
	require.NoError(t, svc.RememberNavigationTransition(context.Background(), deviceID, second, time.Now().UTC()))
	planner := &sequenceAgentPlanner{plans: []internalflows.AgentPlan{{GoalMet: true}}}
	svc.SetAgentPlanner(planner)
	decision := &countingLeaseDecisionRunner{}
	svc.SetSemanticOptionController(internalflows.NewSemanticOptionController(decision))
	countedDB.queries = 0
	run, err := svc.StartAgentWithPlanningMode(context.Background(), "launch package:"+packageName, deviceID, "operator", true, false, internalflows.DefaultAgentPolicy(), false, AgentOutcomeAssertions{ForegroundPackage: packageName}, AgentPlanningDecision)
	require.NoError(t, err)
	require.Equal(t, "completed", run.State)
	require.True(t, run.GoalVerified)
	require.Zero(t, planner.calls, "known edges should replay without generative planning")
	require.Zero(t, decision.calls, "the DC7 semantic-option controller should be bypassed for known graph edges")
	require.Zero(t, decision.acquires, "known graph replay must not acquire or load a model lease")
	require.Zero(t, run.PlannerCalls, "replayed edges should not increment planner-call accounting")
	require.Empty(t, run.InferenceCalls, "replayed edges should produce no provider/inference-call records")
	require.Equal(t, 2, fixture.broadReads, "the action executor keeps one route-specific verification read per edge without an added duplicate")
	require.True(t, run.StageMetrics.NavigationMemoryHit)
	require.Equal(t, 2, run.StageMetrics.NavigationMemoryReplayAttempts)
	require.Zero(t, run.StageMetrics.DirectTypedRouteAttempts)
	require.Zero(t, run.StageMetrics.DirectHomeNavigationAttempts)
	require.Zero(t, run.StageMetrics.DirectSemanticLabelMatches)
	require.Zero(t, run.StageMetrics.DecisionCalls)
	require.Equal(t, 2, run.StageMetrics.NavigationPathLength)
	require.Greater(t, run.StageMetrics.NavigationMemoryUS, int64(0), "known-route lookup time must be separately measurable")
	require.Equal(t, 2, fixture.freshReads, "each known replay edge must be verified by a post-request semantic sample")
	require.Equal(t, 2, countedDB.queries, "the graph and goal rows should be loaded once for the entire multi-edge run")
	require.Len(t, base.Actuations, 2)
	require.NotNil(t, base.Actuations[0].Pointer)
	require.Equal(t, "semantic-target", base.Actuations[0].Pointer.Kind)
	require.NotNil(t, base.Actuations[1].Pointer)
	require.Equal(t, "semantic-target", base.Actuations[1].Pointer.Kind)
}

func TestAgentDisablesStaleNavigationReplayAndReplansFromFreshSemantics(t *testing.T) {
	selected, unselected := true, false
	from := strategy.SemanticSnapshot{Elements: []strategy.SemanticElement{{Text: "Home", Focusable: true, Enabled: true}, {Text: "Settings", Clickable: true, Enabled: true, Selected: &unselected}}}
	goal := strategy.SemanticSnapshot{Elements: []strategy.SemanticElement{{Text: "Home", Focusable: true, Enabled: true}, {Text: "Settings", Clickable: true, Enabled: true, Focused: true, Selected: &selected}}}
	stale := strategy.SemanticSnapshot{Elements: []strategy.SemanticElement{{Text: "Home", Focusable: true, Enabled: true}, {Text: "Settings", Clickable: true, Enabled: true, Selected: &unselected}, {Text: "Unexpected screen"}}}
	base := fakes.New("agent-navigation-stale-replay", strategy.StatusAvailable, strategy.CapInput, strategy.CapSemanticTree, strategy.CapScreenshot)
	fixture := &semanticGraphReplayFixture{Strategy: base, snapshots: []strategy.SemanticSnapshot{from, stale, goal}}
	db, err := sql.Open("sqlite", "file:agent-navigation-stale-replay?mode=memory&cache=shared")
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	svc, err := NewWithDB(strategyregistry.New(fixture), db)
	require.NoError(t, err)
	const deviceID = "navigation-emulator"
	svc.devices.Upsert(devicedomain.Record{ID: deviceID, StrategyID: fixture.ID(), Transport: "usb", Status: strategy.StatusAvailable, Health: strategy.StatusAvailable})
	goalText := "select Settings"
	goalKey, err := internalflows.HashAgentPayload(map[string]string{"goal": "select settings", "selected": "Settings", "foreground_package": "", "screen_state": ""})
	require.NoError(t, err)
	require.NoError(t, svc.RememberVerifiedGoal(context.Background(), deviceID, goalKey, goal, "prior-terminal-run", time.Now().UTC()))
	edge := navigationmemory.Transition{From: navigationmemory.Fingerprint(from), Action: "click", Target: "Settings", To: navigationmemory.Fingerprint(goal), Evidence: "prior-transition-run", Confirmed: true}
	require.NoError(t, svc.RememberNavigationTransition(context.Background(), deviceID, edge, time.Now().UTC()))
	planner := &sequenceAgentPlanner{plans: []internalflows.AgentPlan{{GoalMet: true}}}
	svc.SetAgentPlanner(planner)
	run, err := svc.StartAgentWithAssertions(context.Background(), goalText, deviceID, "operator", true, false, internalflows.DefaultAgentPolicy(), false, AgentOutcomeAssertions{SelectedControl: "Settings"})
	require.NoError(t, err)
	require.Equal(t, "completed", run.State)
	require.True(t, run.GoalVerified)
	require.Zero(t, planner.calls, "fresh visible semantics should permit direct replanning after stale replay is disabled")
	require.False(t, run.StageMetrics.NavigationMemoryHit, "a stale cached edge must not remain reported as a successful memory hit")
	require.Len(t, base.Actuations, 2, "the stale cached edge is followed by one freshly planned action")
	require.Equal(t, 3, fixture.agentReads, "initial and post-action states should use the bounded hot-path reader")
	require.Equal(t, 2, fixture.broadReads, "each action's execution readback remains, without an extra agent-level broad read")
	require.Contains(t, run.Result.Chapters[len(run.Result.Chapters)-1].Message, "independently observed")
	var mismatchFound bool
	for _, chapter := range run.Result.Chapters {
		if strings.Contains(chapter.ID, "navigation-memory-verify") && chapter.Disposition == "failed" {
			mismatchFound = true
		}
	}
	require.True(t, mismatchFound, "the stale edge must be disclosed and disabled")
}

func TestAgentDisablesNavigationReplayWhenPostActionSemanticsAreMissing(t *testing.T) {
	selected, unselected := true, false
	from := strategy.SemanticSnapshot{Elements: []strategy.SemanticElement{{Text: "Home", Focusable: true, Enabled: true}, {Text: "Settings", Clickable: true, Enabled: true, Selected: &unselected}}}
	goal := strategy.SemanticSnapshot{Elements: []strategy.SemanticElement{{Text: "Home", Focusable: true, Enabled: true}, {Text: "Settings", Clickable: true, Enabled: true, Focused: true, Selected: &selected}}}
	base := fakes.New("agent-navigation-missing-post-semantics", strategy.StatusAvailable, strategy.CapInput, strategy.CapSemanticTree, strategy.CapScreenshot)
	fixture := &semanticGraphReplayFixture{Strategy: base, snapshots: []strategy.SemanticSnapshot{from, goal, goal}, errors: map[int]error{1: errors.New("fresh semantics unavailable")}}
	db, err := sql.Open("sqlite", "file:agent-navigation-missing-post-semantics?mode=memory&cache=shared")
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	svc, err := NewWithDB(strategyregistry.New(fixture), db)
	require.NoError(t, err)
	const deviceID = "navigation-emulator-missing-semantics"
	svc.devices.Upsert(devicedomain.Record{ID: deviceID, StrategyID: fixture.ID(), Transport: "usb", Status: strategy.StatusAvailable, Health: strategy.StatusAvailable})
	goalText := "select Settings"
	goalKey, err := internalflows.HashAgentPayload(map[string]string{"goal": "select settings", "selected": "Settings", "foreground_package": "", "screen_state": ""})
	require.NoError(t, err)
	require.NoError(t, svc.RememberVerifiedGoal(context.Background(), deviceID, goalKey, goal, "prior-terminal-run", time.Now().UTC()))
	edge := navigationmemory.Transition{From: navigationmemory.Fingerprint(from), Action: "click", Target: "Settings", To: navigationmemory.Fingerprint(goal), Evidence: "prior-transition-run", Confirmed: true}
	require.NoError(t, svc.RememberNavigationTransition(context.Background(), deviceID, edge, time.Now().UTC()))
	planner := &sequenceAgentPlanner{plans: []internalflows.AgentPlan{{GoalMet: true}}}
	svc.SetAgentPlanner(planner)
	run, err := svc.StartAgentWithAssertions(context.Background(), goalText, deviceID, "operator", true, false, internalflows.DefaultAgentPolicy(), false, AgentOutcomeAssertions{SelectedControl: "Settings"})
	require.NoError(t, err)
	require.Equal(t, "completed", run.State)
	require.True(t, run.GoalVerified)
	require.Zero(t, planner.calls)
	require.False(t, run.StageMetrics.NavigationMemoryHit, "missing fresh semantics must revoke the cached replay hit")
	require.Len(t, base.Actuations, 2, "the cached edge must be followed by a fresh-semantic direct action")
	require.Equal(t, 3, fixture.agentReads, "initial and post-action states should use the bounded hot-path reader")
	require.Equal(t, 2, fixture.broadReads, "each action's execution readback remains, without an extra agent-level broad read")
	var disabledFound bool
	for _, chapter := range run.Result.Chapters {
		if strings.Contains(chapter.ID, "navigation-memory-verify") && strings.Contains(chapter.Message, "disabled for this run") {
			disabledFound = true
		}
	}
	require.True(t, disabledFound, "the missing post-action semantics must be disclosed")
}

func TestAgentExcludesAmbiguousCachedTransitionAndReplansWithoutModelCall(t *testing.T) {
	selected, unselected := true, false
	from := strategy.SemanticSnapshot{Elements: []strategy.SemanticElement{{Text: "Home", Focusable: true, Enabled: true}, {Text: "Settings", Clickable: true, Enabled: true, Selected: &unselected}}}
	goal := strategy.SemanticSnapshot{Elements: []strategy.SemanticElement{{Text: "Home", Focusable: true, Enabled: true}, {Text: "Settings", Clickable: true, Enabled: true, Selected: &selected}}}
	other := strategy.SemanticSnapshot{Elements: []strategy.SemanticElement{{Text: "Home", Focusable: true, Enabled: true}, {Text: "Unexpected", Clickable: true, Enabled: true}}}
	base := fakes.New("agent-navigation-ambiguous-replay", strategy.StatusAvailable, strategy.CapInput, strategy.CapSemanticTree, strategy.CapScreenshot)
	fixture := &semanticGraphReplayFixture{Strategy: base, snapshots: []strategy.SemanticSnapshot{from, goal}}
	db, err := sql.Open("sqlite", "file:agent-navigation-ambiguous-replay?mode=memory&cache=shared")
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	svc, err := NewWithDB(strategyregistry.New(fixture), db)
	require.NoError(t, err)
	const deviceID = "navigation-emulator-ambiguous"
	svc.devices.Upsert(devicedomain.Record{ID: deviceID, StrategyID: fixture.ID(), Transport: "usb", Status: strategy.StatusAvailable, Health: strategy.StatusAvailable})
	goalText := "select Settings"
	goalKey, err := internalflows.HashAgentPayload(map[string]string{"goal": "select settings", "selected": "Settings", "foreground_package": "", "screen_state": ""})
	require.NoError(t, err)
	require.NoError(t, svc.RememberVerifiedGoal(context.Background(), deviceID, goalKey, goal, "prior-terminal-run", time.Now().UTC()))
	fromFingerprint := navigationmemory.Fingerprint(from)
	require.NoError(t, svc.RememberNavigationTransition(context.Background(), deviceID, navigationmemory.Transition{From: fromFingerprint, Action: "click", Target: "Settings", To: navigationmemory.Fingerprint(goal), Evidence: "prior-settings-run", Confirmed: true}, time.Now().UTC()))
	require.NoError(t, svc.RememberNavigationTransition(context.Background(), deviceID, navigationmemory.Transition{From: fromFingerprint, Action: " CLICK ", Target: "  settings  ", To: navigationmemory.Fingerprint(other), Evidence: "prior-other-run", Confirmed: true}, time.Now().UTC()))
	planner := &sequenceAgentPlanner{plans: []internalflows.AgentPlan{{GoalMet: true}}}
	svc.SetAgentPlanner(planner)

	run, err := svc.StartAgentWithAssertions(context.Background(), goalText, deviceID, "operator", true, false, internalflows.DefaultAgentPolicy(), false, AgentOutcomeAssertions{SelectedControl: "Settings"})
	require.NoError(t, err)
	require.Equal(t, "completed", run.State, "%+v", run.Result.Chapters)
	require.True(t, run.GoalVerified)
	require.False(t, run.StageMetrics.NavigationMemoryHit, "conflicting destinations must be excluded from the cached route")
	require.Zero(t, run.StageMetrics.NavigationPathLength)
	require.Zero(t, planner.calls, "fresh visible semantics can replan directly without generative planning")
	require.Empty(t, run.InferenceCalls, "excluded replay must not be counted as a model call")
	require.Len(t, base.Actuations, 1, "the current visible Settings control is selected through the direct route")
	require.NotNil(t, base.Actuations[0].Pointer)
	require.Equal(t, "semantic-target", base.Actuations[0].Pointer.Kind)
}

func TestExactVisibleLabel(t *testing.T) {
	e := strategy.SemanticElement{Text: "Library", Enabled: true, Clickable: true}
	other := e
	other.Text = "My Library"
	s := strategy.SemanticSnapshot{Elements: []strategy.SemanticElement{other, e}}
	label, ok := exactVisibleLabel(s, "library")
	require.True(t, ok)
	require.Equal(t, "Library", label)
	_, ok = exactVisibleLabel(s, "My")
	require.False(t, ok)
	s.Truncated = true
	_, ok = exactVisibleLabel(s, "Library")
	require.False(t, ok)
	s.Truncated = false
	s.Elements = append(s.Elements, e)
	_, ok = exactVisibleLabel(s, "Library")
	require.False(t, ok)
	e.Editable = true
	_, ok = exactVisibleLabel(strategy.SemanticSnapshot{Elements: []strategy.SemanticElement{e}}, "Library")
	require.False(t, ok)
}

type selectionFixture struct {
	*semanticAgentFixture
	already bool
}

func (f *selectionFixture) ObserveSemantics(ctx context.Context) (strategy.SemanticSnapshot, error) {
	selected := f.already || f.calls > 0
	f.selected = &selected
	return f.semanticSnapshotFixture.ObserveSemantics(ctx)
}

func TestExactVisibleSelectionUsesNoInference(t *testing.T) {
	for _, label := range []string{"Settings", "Quick Settings", "settings"} {
		already := label == "settings"
		fixture := &selectionFixture{already: already, semanticAgentFixture: &semanticAgentFixture{semanticSnapshotFixture: &semanticSnapshotFixture{Strategy: fakes.New("selected-agent", strategy.StatusAvailable, strategy.CapSemanticTree, strategy.CapInput)}}}
		svc := newCaptureService(t, fixture)
		svc.devices.Upsert(devicedomain.Record{ID: "target", StrategyID: fixture.ID(), Transport: "usb", Status: strategy.StatusAvailable, Health: strategy.StatusAvailable})
		planner := &capturingAgentPlanner{}
		svc.SetAgentPlanner(planner)
		policy := internalflows.DefaultAgentPolicy()
		policy.MaxIterations = 1
		policy.ObservationPreference = "semantic-only"
		run, err := svc.StartAgentWithPlanningMode(context.Background(), "select_visible_control", "target", "operator", true, false, policy, false, AgentOutcomeAssertions{SelectedControl: label}, AgentPlanningDirect)
		require.NoError(t, err)
		require.Empty(t, planner.worlds)
		require.Equal(t, label != "Quick Settings", run.GoalVerified, "%+v", run.Result.Chapters)
		if label != "Settings" {
			require.Zero(t, run.ActionAttempts)
		} else {
			require.Equal(t, 1, run.ActionAttempts)
		}
	}
}

func TestAgentRuntimeOptionsDisableNavigationMemoryReplay(t *testing.T) {
	selected, unselected := true, false
	from := strategy.SemanticSnapshot{Elements: []strategy.SemanticElement{{Text: "Home", Focusable: true, Enabled: true}, {Text: "Settings", Clickable: true, Enabled: true, Selected: &unselected}}}
	goal := strategy.SemanticSnapshot{Elements: []strategy.SemanticElement{{Text: "Home", Focusable: true, Enabled: true}, {Text: "Settings", Clickable: true, Enabled: true, Focused: true, Selected: &selected}}}
	base := fakes.New("agent-navigation-disabled", strategy.StatusAvailable, strategy.CapInput, strategy.CapSemanticTree, strategy.CapScreenshot)
	fixture := &semanticGraphReplayFixture{Strategy: base, snapshots: []strategy.SemanticSnapshot{from, goal}}
	db, err := sql.Open("sqlite", "file:agent-navigation-disabled?mode=memory&cache=shared")
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	countedDB := &navigationReadCounter{DB: db}
	svc, err := NewWithDB(strategyregistry.New(fixture), countedDB)
	require.NoError(t, err)
	const deviceID = "navigation-disabled"
	svc.devices.Upsert(devicedomain.Record{ID: deviceID, StrategyID: fixture.ID(), Transport: "usb", Status: strategy.StatusAvailable, Health: strategy.StatusAvailable})
	goalText := "activate Settings"
	goalKey, err := internalflows.HashAgentPayload(map[string]string{"goal": normalizeAgentMatchText(goalText), "selected": "Settings", "foreground_package": "", "screen_state": ""})
	require.NoError(t, err)
	require.NoError(t, svc.RememberVerifiedGoal(context.Background(), deviceID, goalKey, goal, "prior-terminal-run", time.Now().UTC()))
	edge := navigationmemory.Transition{From: navigationmemory.Fingerprint(from), Action: "click", Target: "Settings", To: navigationmemory.Fingerprint(goal), Evidence: "prior-transition-run", Confirmed: true}
	require.NoError(t, svc.RememberNavigationTransition(context.Background(), deviceID, edge, time.Now().UTC()))
	planner := &sequenceAgentPlanner{plans: []internalflows.AgentPlan{{StepKind: "semantic-target", Action: "Settings"}, {GoalMet: true}}}
	svc.SetAgentPlanner(planner)
	countedDB.queries = 0
	ctx, err := internalflows.WithAgentRuntimeOptions(context.Background(), internalflows.AgentRuntimeOptions{NavigationMemory: internalflows.AgentNavigationMemoryDisabled})
	require.NoError(t, err)
	run, err := svc.StartAgentWithAssertions(ctx, goalText, deviceID, "operator", true, false, internalflows.DefaultAgentPolicy(), false, AgentOutcomeAssertions{SelectedControl: "Settings"})
	require.NoError(t, err)
	require.Equal(t, "completed", run.State, "%+v", run.Result.Chapters)
	require.True(t, run.GoalVerified)
	require.False(t, run.StageMetrics.NavigationMemoryHit)
	require.Zero(t, run.StageMetrics.NavigationMemoryReplayAttempts)
	require.Zero(t, countedDB.queries, "disabled navigation memory must not query graph tables")
	require.NotZero(t, planner.calls, "a disabled graph must fall through to the configured planner")
}

type mediaAgentFixture struct {
	*framelessAgentStrategy
	calls int
}

func (f *mediaAgentFixture) ObserveSemantics(context.Context) (strategy.SemanticSnapshot, error) {
	f.calls++
	time.Sleep(5 * time.Millisecond)
	return strategy.SemanticSnapshot{ObservedAt: time.Now()}, nil
}

func TestAgentDeclaredCommandObservationCost(t *testing.T) {
	fixture := &mediaAgentFixture{framelessAgentStrategy: &framelessAgentStrategy{Strategy: fakes.New("media-agent", strategy.StatusAvailable, strategy.CapMedia, strategy.CapSemanticTree)}}
	svc := New(strategyregistry.New(fixture))
	svc.devices.Upsert(devicedomain.Record{ID: "target", StrategyID: fixture.ID(), Transport: "usb", Status: strategy.StatusAvailable, Health: strategy.StatusAvailable})
	planner := &sequenceAgentPlanner{}
	svc.SetAgentPlanner(planner)
	start := time.Now()
	for i := 0; i < 10; i++ {
		run, err := svc.StartAgent(context.Background(), "pause", "target", "test", true)
		require.NoError(t, err)
		require.Equal(t, "unverified", run.Result.Disposition, "%+v", run.Result.Chapters)
		require.Equal(t, 1, run.ActionCompletions)
		require.Equal(t, 1, run.StageMetrics.DirectDeclaredStepAttempts)
	}
	t.Logf("elapsed=%v semantic=%d commands=%d plans=%d", time.Since(start), fixture.calls, len(fixture.commands), planner.calls)
	require.Zero(t, fixture.calls)
	require.Len(t, fixture.commands, 10)
	require.Zero(t, planner.calls)

	// An explicit modality still requires a real observation, even in a dry run.
	run, err := svc.StartAgentWithPolicy(context.Background(), "pause", "target", "test", true, true, internalflows.AgentPolicy{ObservationPreference: internalflows.ObservationSemanticOnly}, false)
	require.NoError(t, err)
	require.Equal(t, "planned", run.Result.Disposition, "%+v", run.Result.Chapters)
	require.Equal(t, 1, fixture.calls)
	require.Len(t, fixture.commands, 10)
}
