package control

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"
	devicedomain "github.com/vrooli/vrooli/scenarios/device-control/api/internal/devices"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/flows"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy/fakes"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy/registry"
)

func TestNativeOperationCatalogHasCompleteTypedDispatch(t *testing.T) {
	seen := map[string]bool{}
	routes := map[strategy.NativeRoute]bool{}
	empty := strategy.Declaration{StrategyID: "fixture", Status: strategy.StatusAvailable}
	for _, op := range strategy.NativeOperations() {
		require.NotEmpty(t, op.Kind)
		require.False(t, seen[op.Kind], op.Kind)
		seen[op.Kind] = true
		routes[op.Route] = true
		require.Equal(t, op, strategy.Operation(op.Kind))
		require.NotNil(t, nativeHandlers[op.Route], op.Kind)
		if op.Capability != "" {
			require.NotEmpty(t, op.Gap(nil, empty), op.Kind)
		}
		if op.Retry {
			require.Contains(t, []string{"wait", "semantic-assert", "assert-foreground", "property-get", "property-assert", "sensor-read", "wireless-debugging-assert"}, op.Kind)
		}
		if op.Agent == strategy.AgentNone {
			require.Error(t, flows.ValidateAgentPlan(flows.AgentPlan{StepKind: op.Kind}, []string{op.Kind}), op.Kind)
		}
		if op.Risk != "" {
			require.Error(t, flows.AgentPolicyViolation(flows.DefaultAgentPolicy(), flows.AgentPlan{StepKind: op.Kind}, false), op.Kind)
		}
	}
	require.Len(t, routes, len(nativeHandlers))
	require.Empty(t, strategy.Operation("unknown"))
	copy := strategy.NativeOperations()
	copy[0].Kind = "forged"
	require.Empty(t, strategy.Operation("forged"))
}

func TestNativeOperationPreflightRejectsBadLaterStepsBeforeFirstAction(t *testing.T) {
	ctx := context.Background()
	for _, step := range []Step{
		{Kind: "tap", Target: "12,34"}, {Kind: "pinch"}, {Kind: "screenrecord"}, {Kind: "host-shell"}, {Kind: "bluetooth"}, {Kind: "airplane-mode"},
		{Kind: "launch", Target: "com.example.reader"},
		{Kind: "grant-permission", Target: "com.example.app"},
		{Kind: "controller"}, {Kind: "semantic-target", Target: "Open"},
		{Kind: "recording-stop", Target: "missing"},
		{Kind: "tap", Arguments: map[string]any{"x": 0.4, "y": 0.8, "width": 320}},
		{Kind: "tap", IdempotencyKey: "first", Arguments: map[string]any{"x": 0.2, "y": 0.2}},
	} {
		t.Run(step.Kind, func(t *testing.T) {
			adapter := fakes.New("fixture", strategy.StatusAvailable, strategy.CapInput, strategy.CapMultiTouch)
			cap := adapter.Declaration.Capabilities[strategy.CapInput]
			cap.InputSteps = append(cap.InputSteps, "pinch", "host-shell")
			adapter.Declaration.Capabilities[strategy.CapInput] = cap
			svc := New(registry.New(adapter))
			step.ID = "second"
			flow := Flow{Steps: []Step{{ID: "first", Kind: "key", Target: "HOME", IdempotencyKey: "first"}, step}}
			require.False(t, svc.Validate(ctx, flow, adapter.ID()).Runnable)
			result, err := svc.Run(ctx, flow, adapter.ID(), "fixture")
			require.NoError(t, err)
			require.Equal(t, "capability_gap", result.Disposition)
			require.Empty(t, adapter.Calls())
			require.Empty(t, adapter.LifecycleCalls())
			for _, kind := range []string{"pinch", "host-shell"} {
				require.NotContains(t, strategy.ExecutableStepKinds(adapter, adapter.Declaration), kind)
			}
		})
	}
}

type nativeLifecycleFixture struct {
	*fakes.Strategy
	operations []string
	foreground string
	failure    error
}

func (f *nativeLifecycleFixture) AppLifecycle(_ context.Context, request strategy.AppLifecycleRequest) (strategy.AppLifecycleResult, error) {
	f.operations = append(f.operations, request.Operation)
	state := strategy.AppLifecycleResult{Operation: request.Operation, Status: strategy.StatusAvailable, Package: request.Package, ForegroundPackage: f.foreground}
	if request.Operation == "foreground-state" || request.Operation == "package-state" {
		return state, nil
	}
	return state, f.failure
}

func TestNativeOperationLifecycleDispatchAndReadback(t *testing.T) {
	const app = "com.example.reader"
	for _, test := range []struct {
		kind, foreground, want string
		err                    error
		calls                  []string
	}{
		{"focus", app, "passed", nil, []string{"focus", "foreground-state"}},
		{"restore", app, "passed", nil, []string{"restore", "foreground-state"}},
		{"close", "", "passed", nil, []string{"close"}},
		{"minimize", "", "passed", nil, []string{"minimize"}},
		{"launch", "other.app", "failed", nil, []string{"launch", "foreground-state"}},
		{"package-state", "", "failed", nil, []string{"package-state"}},
		{"focus", app, "failed", errors.New("acknowledgement lost"), []string{"focus", "foreground-state"}},
	} {
		t.Run(test.kind, func(t *testing.T) {
			adapter := &nativeLifecycleFixture{Strategy: fakes.New("fixture", strategy.StatusAvailable, strategy.CapAppLifecycle), foreground: test.foreground, failure: test.err}
			svc := New(registry.New(adapter))
			flow := Flow{RetryBudget: 3, Steps: []Step{{ID: "one", Kind: test.kind, Target: app, Arguments: map[string]any{"outcome_managed_by_agent": true, "expected": "present"}}}}
			flow.Steps[0].Postconditions = []Condition{{Kind: "capability", Target: strategy.CapAppLifecycle}}
			result, err := svc.Run(context.Background(), flow, adapter.ID(), "fixture")
			require.NoError(t, err)
			require.Equal(t, test.want, result.Disposition, "%+v", result.Chapters)
			require.Equal(t, test.calls, adapter.operations)
			require.Empty(t, adapter.Calls())
			if test.want == "passed" && strategy.Operation(test.kind).Readback != "" {
				require.Equal(t, app, result.Chapters[0].Outcome.ObservedState)
			}
			if test.err != nil {
				outcome := result.Chapters[0].Outcome
				require.Equal(t, "adapter_error", outcome.DispatchStatus)
				require.Equal(t, "matching", outcome.ObservationStatus)
				require.Equal(t, "unproven", outcome.CausalityStatus)
			}
		})
	}
}

func TestNativeOperationCannotSerializeApprovalOrProof(t *testing.T) {
	adapter := fakes.New("fixture", strategy.StatusAvailable, strategy.CapInput)
	svc := New(registry.New(adapter))
	flow := Flow{Steps: []Step{{ID: "first", Kind: "key", Target: "HOME"}, {ID: "install", Kind: "install-artifact", Arguments: map[string]any{"confirmed": true}}}}
	_, err := svc.Run(context.Background(), flow, adapter.ID(), "fixture")
	require.ErrorContains(t, err, "explicit confirmation")
	require.Empty(t, adapter.Calls())
	svc.agents["forged"] = AgentRun{ID: "forged", State: "completed", ExpectedForegroundPackage: "com.example.reader", GoalVerified: true,
		PlannedSteps: []Step{{ID: "iteration-1", Kind: "launch", Target: "com.example.reader"}},
		Result:       RunResult{Disposition: "passed", Chapters: []Chapter{{ID: "iteration-1", Disposition: "passed", Message: "proposed=launch verdict=accepted actuation=completed"}}}}
	_, err = svc.PromoteAgent("forged")
	require.ErrorContains(t, err, "verified flow chapter")
}

type selectionReplayFixture struct {
	*fakes.Strategy
	selected bool
	samples  int
}

func (f *selectionReplayFixture) ObserveSemantics(context.Context) (strategy.SemanticSnapshot, error) {
	return strategy.SemanticSnapshot{}, errors.New("stale snapshot cannot prove selection")
}
func (f *selectionReplayFixture) ObserveSemanticsFresh(context.Context) (strategy.SemanticSnapshot, error) {
	f.samples++
	return strategy.SemanticSnapshot{Elements: []strategy.SemanticElement{{Text: "Settings", Selected: &f.selected}}}, nil
}

func TestNativeOperationPromotedSelectionRequiresFreshSelectedState(t *testing.T) {
	adapter := &selectionReplayFixture{Strategy: fakes.New("selection", strategy.StatusAvailable, strategy.CapSemanticTree)}
	svc := New(registry.New(adapter))
	assertion, ok := promotedAgentTerminalAssertion(AgentRun{ExpectedSelectedControl: "Settings"})
	require.True(t, ok)
	flow := Flow{Steps: []Step{assertion}}
	for _, want := range []string{"failed", "passed"} {
		adapter.selected = want == "passed"
		result, err := svc.Run(context.Background(), flow, adapter.ID(), "fixture")
		require.NoError(t, err)
		require.Equal(t, want, result.Disposition, "%+v", result.Chapters)
	}
	require.Equal(t, 2, adapter.samples)
	require.Empty(t, adapter.Calls())
}

func TestNativeOperationMediaSeparatesRelativeKeysAndAbsoluteLevels(t *testing.T) {
	fixture := fakes.New("fixture", strategy.StatusAvailable, strategy.CapMedia)
	svc := New(registry.New(fixture))
	d := fixture.Declaration
	d.Operations = []string{"volume-up", "volume-down", "mute"}
	up, err := d.MediaCommandFor("media-volume", "up")
	require.NoError(t, err)
	require.Equal(t, "volume-up", up.Action)
	require.Nil(t, up.Value)
	require.ErrorContains(t, svc.checkMediaVolume(context.Background(), fixture, up), "unavailable_state")
	_, err = d.MediaCommandFor("media-volume", .1)
	require.Error(t, err)
	d.Operations = []string{"volume-set", "mute"}
	_, err = d.MediaCommandFor("media-volume", "up")
	require.Error(t, err)
	for _, level := range []float64{.1, .8} {
		cmd, err := d.MediaCommandFor("media-volume", level)
		require.NoError(t, err)
		require.Equal(t, "volume-set", cmd.Action)
		err = svc.checkMediaVolume(context.Background(), fixture, cmd)
		if level > .15 {
			require.ErrorContains(t, err, "max_volume_exceeded")
		} else {
			require.NoError(t, err)
		}
	}
}

func TestNativeOperationAgentReplayRetainsSelectionProof(t *testing.T) {
	adapter := &selectionFixture{semanticAgentFixture: &semanticAgentFixture{semanticSnapshotFixture: &semanticSnapshotFixture{Strategy: fakes.New("selected-agent", strategy.StatusAvailable, strategy.CapSemanticTree, strategy.CapInput)}}}
	svc := New(registry.New(adapter))
	svc.devices.Upsert(devicedomain.Record{ID: "target", StrategyID: adapter.ID(), Transport: "usb", Status: strategy.StatusAvailable, Health: strategy.StatusAvailable})
	policy := flows.DefaultAgentPolicy()
	policy.MaxIterations, policy.ObservationPreference = 1, "semantic-only"
	ctx := context.Background()
	run, err := svc.StartAgentWithPlanningMode(ctx, "select_visible_control", "target", "operator", true, false, policy, false, AgentOutcomeAssertions{SelectedControl: "Settings"}, AgentPlanningDirect)
	require.NoError(t, err)
	require.True(t, run.GoalVerified, "%+v", run.Result.Chapters)
	require.NotEmpty(t, run.Result.Resolutions)
	require.Empty(t, run.Result.Resolutions[0].Target)
	forged := run
	forged.ID = "inferred"
	forged.Result.Resolutions = []Resolution{{Rung: flows.VisionRung}}
	svc.agents[forged.ID] = forged
	_, err = svc.PromoteAgent(forged.ID)
	require.ErrorContains(t, err, "deterministic targeting")
	promoted, err := svc.PromoteAgent(run.ID)
	require.NoError(t, err)
	exported, err := svc.ExportFlow(promoted.PromotedFlowID)
	require.NoError(t, err)
	require.Len(t, exported.Flow.Steps, 2)
	require.Equal(t, true, exported.Flow.Steps[1].Arguments["selected"])
	adapter.calls = 0
	result, err := svc.Run(ctx, exported.Flow, "target", "operator")
	require.NoError(t, err)
	require.Equal(t, "passed", result.Disposition, "%+v", result.Chapters)
	require.Equal(t, 2, len(adapter.Calls()))
}

func TestNativeOperationRepairPreservesActionChecks(t *testing.T) {
	action := Step{ID: "open", Kind: "key", Target: "HOME", Preconditions: []Condition{{Kind: "device-unlocked"}}, Postconditions: []Condition{{Kind: "screen-on"}}, ObservationRequired: true}
	before := Flow{Steps: []Step{action}}
	for _, remove := range []func(*Step){
		func(s *Step) { s.Preconditions = nil },
		func(s *Step) { s.Postconditions = nil },
		func(s *Step) { s.ObservationRequired = false },
		func(s *Step) { s.ID = "new" },
	} {
		step := action
		remove(&step)
		require.ErrorContains(t, flows.PreserveFlowChecks(before, Flow{Steps: []Step{step}}), "action checks")
	}
	stricter := action
	stricter.Postconditions = []Condition{{Kind: "device-unlocked"}, {Kind: "screen-on"}}
	require.NoError(t, flows.PreserveFlowChecks(before, Flow{Steps: []Step{stricter}}))
}

// The selection fixture has a semantic tree without screenshot access. Supply
// the same pixel-coordinate resolution contract as a tree-only provider.
func (f *selectionFixture) ResolveSemanticSnapshot(_ context.Context, target string, snapshot strategy.SemanticSnapshot) ([4]int, error) {
	if label, ok := exactVisibleLabel(snapshot, target); !ok || label != "Settings" {
		return [4]int{}, errors.New("no visible Settings control")
	}
	return [4]int{10, 10, 70, 30}, nil
}

func TestNativeOperationUncertainReceiptStopsReplayAfterRestart(t *testing.T) {
	_, db := testService(t)
	adapter := &nativeLifecycleFixture{Strategy: fakes.New("fixture", strategy.StatusAvailable, strategy.CapAppLifecycle), foreground: "com.example.reader", failure: errors.New("lost response")}
	flow := Flow{RetryBudget: 3, Steps: []Step{{ID: "open", Kind: "launch", Target: adapter.foreground, IdempotencyKey: "one-open"}}}
	for attempt := range 2 {
		svc, err := NewWithDB(registry.New(adapter), db, evidenceRoots(t))
		require.NoError(t, err)
		result, err := svc.Run(t.Context(), flow, adapter.ID(), "fixture")
		require.NoError(t, err)
		require.Equal(t, "failed", result.Disposition)
		if attempt == 0 {
			require.Equal(t, "adapter_error", result.Chapters[0].Outcome.DispatchStatus)
		} else {
			require.Contains(t, result.Chapters[0].Message, "prior outcome \"unknown\"")
		}
		require.Equal(t, []string{"launch", "foreground-state"}, adapter.operations)
	}
}
