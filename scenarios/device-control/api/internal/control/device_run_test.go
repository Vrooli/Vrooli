package control

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	devicedomain "github.com/vrooli/vrooli/scenarios/device-control/api/internal/devices"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy/fakes"
	strategyregistry "github.com/vrooli/vrooli/scenarios/device-control/api/strategy/registry"
)

func newRunService(t *testing.T) (*Service, *goalRunFixture) {
	t.Helper()
	fixture := &goalRunFixture{Strategy: fakes.New("goal-flow", strategy.StatusAvailable, strategy.CapScreenshot, strategy.CapInput, strategy.CapSemanticTree, strategy.CapAppLifecycle, strategy.CapMedia)}
	svc := New(strategyregistry.New(fixture))
	svc.devices.Upsert(devicedomain.Record{
		ID: "goal-device", StrategyID: fixture.ID(), Transport: "usb", Status: strategy.StatusAvailable, Health: strategy.StatusAvailable,
		ObservedAt: time.Now().UTC(),
		Capabilities: []strategy.Capability{
			{Name: strategy.CapScreenshot, Status: strategy.StatusAvailable},
			{Name: strategy.CapInput, Status: strategy.StatusAvailable, InputSteps: append(strategy.TouchInputSteps(), "screen")},
			{Name: strategy.CapSemanticTree, Status: strategy.StatusAvailable},
			{Name: strategy.CapAppLifecycle, Status: strategy.StatusAvailable},
			{Name: strategy.CapMedia, Status: strategy.StatusAvailable},
		},
	})
	return svc, fixture
}

// goalRunFixture satisfies every declared capability's executor contract, so the
// route selection exercises the same executable-step path a real adapter uses.
type goalRunFixture struct{ *fakes.Strategy }

func (f *goalRunFixture) ObserveSemantics(context.Context) (strategy.SemanticSnapshot, error) {
	return strategy.SemanticSnapshot{}, nil
}

func (f *goalRunFixture) ControlMedia(context.Context, strategy.MediaCommand) error { return nil }

// flowFromPlan moves a resolved route onto the step field the declared operation
// reads, without a per-kind transport branch.
func TestFlowFromPlanEncodesEachRoute(t *testing.T) {
	cases := []struct {
		name   string
		route  PlanRoute
		kind   string
		target string
		value  any
	}{
		{"typed-direct launch", PlanRoute{StepKind: "launch", Action: "com.example.app", Source: "typed-direct"}, "launch", "com.example.app", nil},
		{"settings-open", PlanRoute{StepKind: "settings-open", Action: "wifi", Source: "typed-direct"}, "settings-open", "wifi", nil},
		{"key", PlanRoute{StepKind: "key", Value: "DPAD_DOWN", Source: "declared-step"}, "key", "DPAD_DOWN", nil},
		{"media pause", PlanRoute{StepKind: "media-pause", Action: "pause", Source: "declared-step"}, "media-pause", "pause", nil},
		{"media volume direction", PlanRoute{StepKind: "media-volume", Action: "volume", Value: "down", Source: "declared-step"}, "media-volume", "down", nil},
		{"media volume level", PlanRoute{StepKind: "media-volume", Action: "volume", Value: float64(0.4), Source: "declared-step"}, "media-volume", "", float64(0.4)},
		{"semantic label", PlanRoute{StepKind: "semantic-target", Action: "Sign in", Source: "semantic-label"}, "semantic-target", "Sign in", nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			route := tc.route
			flow, ok := flowFromPlan(DevicePlan{Route: &route})
			require.True(t, ok)
			require.Len(t, flow.Steps, 1)
			step := flow.Steps[0]
			require.Equal(t, tc.kind, step.Kind)
			require.Equal(t, tc.target, step.Target)
			if tc.value == nil {
				require.Nil(t, step.Arguments)
			} else {
				require.Equal(t, tc.value, step.Arguments["value"])
			}
		})
	}
}

func TestFlowFromPlanRejectsAnEmptyRoute(t *testing.T) {
	_, ok := flowFromPlan(DevicePlan{})
	require.False(t, ok)
}

// A deterministic route is executed through the flow owner. A dry run proves the
// cheap path without actuating: the route is dispatched as a suppressed step.
func TestRunGoalExecutesTheDeterministicRoute(t *testing.T) {
	svc, adapter := newRunService(t)
	result, err := svc.RunGoal(context.Background(), GoalRunRequest{Device: "goal-device", Actor: "test", Goal: "press down", DryRun: true})
	require.NoError(t, err)
	require.True(t, result.Plan.Deterministic)
	require.NotNil(t, result.Plan.Route)
	require.Equal(t, "key", result.Plan.Route.StepKind)
	require.Equal(t, "DPAD_DOWN", result.Plan.Route.Value)
	require.True(t, result.Executed)
	require.NotNil(t, result.Run)
	require.Equal(t, "passed", result.Run.Disposition)
	// A dry run resolves and validates the route but never reaches the adapter.
	require.Empty(t, adapter.Calls())
}

// A goal with no deterministic route is reported, not guessed: nothing runs.
func TestRunGoalReportsTheObservationItNeeds(t *testing.T) {
	svc, adapter := newRunService(t)
	result, err := svc.RunGoal(context.Background(), GoalRunRequest{Device: "goal-device", Actor: "test", Goal: "open Settings"})
	require.NoError(t, err)
	require.False(t, result.Executed)
	require.Nil(t, result.Run)
	require.Contains(t, result.Plan.NeedsObservation, strategy.ModalitySemantics)
	require.Contains(t, result.Reason, "semantics")
	require.Empty(t, adapter.Calls())
}

func TestRunGoalRequiresAGoal(t *testing.T) {
	svc, _ := newRunService(t)
	_, err := svc.RunGoal(context.Background(), GoalRunRequest{Device: "goal-device", Goal: "   "})
	require.Error(t, err)
}

func TestRunGoalRequiresOneKnownDevice(t *testing.T) {
	svc, _ := newRunService(t)
	_, err := svc.RunGoal(context.Background(), GoalRunRequest{Device: "missing", Goal: "press down"})
	require.Error(t, err)
}
