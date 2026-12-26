package control

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy/fakes"
	strategyregistry "github.com/vrooli/vrooli/scenarios/device-control/api/strategy/registry"
)

type planFixture struct{ *fakes.Strategy }

func (f *planFixture) Enumerate(context.Context) ([]strategy.Device, error) {
	return []strategy.Device{{
		ID: "plan-device", Name: "Plan Device", StrategyID: f.ID(), Transport: "usb",
		Health: strategy.StatusAvailable, ObservedAt: time.Now().UTC(), IdentityKey: "plan-device-identity",
		Transports: []strategy.DeviceTransport{{
			StrategyID: f.ID(), Name: "usb", Health: strategy.StatusAvailable,
			Capabilities: map[string]strategy.Capability{
				strategy.CapScreenshot:   {Name: strategy.CapScreenshot, Status: strategy.StatusAvailable},
				strategy.CapInput:        {Name: strategy.CapInput, Status: strategy.StatusAvailable, InputSteps: append(strategy.TouchInputSteps(), "screen")},
				strategy.CapSemanticTree: {Name: strategy.CapSemanticTree, Status: strategy.StatusAvailable},
				strategy.CapAppLifecycle: {Name: strategy.CapAppLifecycle, Status: strategy.StatusAvailable},
				strategy.CapMedia:        {Name: strategy.CapMedia, Status: strategy.StatusAvailable},
			},
		}},
	}}, nil
}

func (f *planFixture) ObserveSemantics(context.Context) (strategy.SemanticSnapshot, error) {
	return strategy.SemanticSnapshot{Elements: []strategy.SemanticElement{{Text: "Gmail", Clickable: true, Enabled: true}}, ObservedAt: time.Now().UTC()}, nil
}

func (f *planFixture) ControlMedia(context.Context, strategy.MediaCommand) error { return nil }

func newPlanService(t *testing.T) *Service {
	t.Helper()
	fixture := &planFixture{Strategy: fakes.New("plan-fixture", strategy.StatusAvailable, strategy.CapScreenshot, strategy.CapInput, strategy.CapSemanticTree, strategy.CapAppLifecycle, strategy.CapMedia)}
	service := New(strategyregistry.New(fixture))
	require.NotEmpty(t, service.Devices(context.Background()))
	return service
}

// An explicitly named package launch resolves to a typed direct route with no
// inference.
func TestPlanGoalResolvesTypedDirectLaunch(t *testing.T) {
	service := newPlanService(t)
	plan, err := service.PlanGoal(context.Background(), "plan-device", "open package:com.example.app", "", false)
	require.NoError(t, err)
	require.True(t, plan.Deterministic)
	require.NotNil(t, plan.Route)
	require.Equal(t, "launch", plan.Route.StepKind)
	require.Equal(t, "com.example.app", plan.Route.Action)
	require.Equal(t, "typed-direct", plan.Route.Source)
	require.Equal(t, PlanCostFree, plan.Cost.Class)
	require.Zero(t, plan.Cost.InferenceCalls)
}

// A media/key style goal resolves to a declared step with no inference, reading
// the transport's declared operations (not only its capabilities).
func TestPlanGoalResolvesDeclaredStep(t *testing.T) {
	service := newPlanService(t)
	plan, err := service.PlanGoal(context.Background(), "plan-device", "press down", "", false)
	require.NoError(t, err)
	require.True(t, plan.Deterministic)
	require.Equal(t, "key", plan.Route.StepKind)
	require.Equal(t, "declared-step", plan.Route.Source)
}

func TestPlanGoalResolvesDeclaredMediaStep(t *testing.T) {
	service := newPlanService(t)
	plan, err := service.PlanGoal(context.Background(), "plan-device", "pause", "", false)
	require.NoError(t, err)
	require.True(t, plan.Deterministic)
	require.Equal(t, "media-pause", plan.Route.StepKind)
	require.Equal(t, "declared-step", plan.Route.Source)
}

// Without a permitted observation, a semantic goal reports the requirement
// instead of guessing.
func TestPlanGoalReportsNeededObservation(t *testing.T) {
	service := newPlanService(t)
	plan, err := service.PlanGoal(context.Background(), "plan-device", "open Gmail", "", false)
	require.NoError(t, err)
	require.False(t, plan.Deterministic)
	require.Nil(t, plan.Route)
	require.Contains(t, plan.NeedsObservation, strategy.ModalitySemantics)
	require.Equal(t, PlanCostTokens, plan.Fallback.Class)
}

// With a permitted probe, one bounded semantic read resolves a unique visible
// label to a semantic-target route.
func TestPlanGoalProbesSemanticsForLabelRoute(t *testing.T) {
	service := newPlanService(t)
	plan, err := service.PlanGoal(context.Background(), "plan-device", "open Gmail", "", true)
	require.NoError(t, err)
	require.True(t, plan.Deterministic)
	require.Equal(t, "semantic-target", plan.Route.StepKind)
	require.Equal(t, "Gmail", plan.Route.Action)
	require.Equal(t, "semantic-label", plan.Route.Source)
}

type multiTransportPlanFixture struct{ *fakes.Strategy }

func (f *multiTransportPlanFixture) Enumerate(context.Context) ([]strategy.Device, error) {
	return []strategy.Device{{
		ID: "multi-plan", Name: "Multi Plan", StrategyID: f.ID(), Transport: "wireless",
		Health: strategy.StatusAvailable, ObservedAt: time.Now().UTC(), IdentityKey: "multi-plan-identity",
		Transports: []strategy.DeviceTransport{
			{StrategyID: f.ID(), Name: "usb", Health: strategy.StatusUnavailable},
			{StrategyID: f.ID(), Name: "wireless", Health: strategy.StatusAvailable, Capabilities: map[string]strategy.Capability{
				strategy.CapAppLifecycle: {Name: strategy.CapAppLifecycle, Status: strategy.StatusAvailable},
			}},
		},
	}}, nil
}

// A retained inventory can list an unreachable USB row before the live
// wireless route. The plan must resolve the same selected/available transport
// the agent and flow owner use instead of reading the first row.
func TestPlanGoalSelectsTheAvailableTransportNotAStaleFirstRow(t *testing.T) {
	fixture := &multiTransportPlanFixture{Strategy: fakes.New("multi-plan-fixture", strategy.StatusAvailable, strategy.CapAppLifecycle)}
	service := New(strategyregistry.New(fixture))
	require.NotEmpty(t, service.Devices(context.Background()))
	service.transportStrategies["multi-plan"] = fixture
	plan, err := service.PlanGoal(context.Background(), "multi-plan", "open package:com.example.app", "", false)
	require.NoError(t, err)
	require.True(t, plan.Deterministic)
	require.Equal(t, "wireless", plan.Transport)
	require.NotNil(t, plan.Route)
	require.Equal(t, "launch", plan.Route.StepKind)
}

func TestPlanGoalRequiresAGoal(t *testing.T) {
	service := newPlanService(t)
	_, err := service.PlanGoal(context.Background(), "plan-device", "   ", "", false)
	require.Error(t, err)
}

// staleInventoryFixture keeps a capability in the retained transport profile but
// drops the transport's declared operations, the way a stale inventory looks
// right after a restart.
type staleInventoryFixture struct{ *fakes.Strategy }

func (f *staleInventoryFixture) Enumerate(context.Context) ([]strategy.Device, error) {
	return []strategy.Device{{
		ID: "stale-device", Name: "Stale Device", StrategyID: f.ID(), Transport: "cast",
		Health: strategy.StatusAvailable, ObservedAt: time.Now().UTC(), IdentityKey: "stale-identity",
		Transports: []strategy.DeviceTransport{{
			StrategyID: f.ID(), Name: "cast", Health: strategy.StatusAvailable,
			Capabilities: map[string]strategy.Capability{
				strategy.CapMedia: {Name: strategy.CapMedia, Status: strategy.StatusAvailable},
			},
		}},
	}}, nil
}

func (f *staleInventoryFixture) ControlMedia(context.Context, strategy.MediaCommand) error {
	return nil
}

// The plan must route against the adapter's live declaration, not only the
// retained transport profile, so it cannot report a goal as needing inference
// while the bounded agent executes the same goal's free route.
func TestPlanGoalUsesTheAdapterDeclarationWhenInventoryIsStale(t *testing.T) {
	fixture := &staleInventoryFixture{Strategy: fakes.New("stale-fixture", strategy.StatusAvailable, strategy.CapMedia)}
	service := New(strategyregistry.New(fixture))
	require.NotEmpty(t, service.Devices(context.Background()))
	plan, err := service.PlanGoal(context.Background(), "stale-device", "pause", "", false)
	require.NoError(t, err)
	require.True(t, plan.Deterministic, "the plan must read the adapter's declared operations, not only the stale retained profile")
	require.Equal(t, "media-pause", plan.Route.StepKind)
	require.Equal(t, "declared-step", plan.Route.Source)
}

// A declared media step is only a route when the transport advertises the exact
// command the goal resolves to, so the plan never reports a deterministic route
// the run cannot dispatch (for example a relative "volume up" where only
// "volume-set" is offered).
func TestDeclaredStepPlanRejectsAnUndispatchableMediaCommand(t *testing.T) {
	allowed := map[string]bool{"media-volume": true}
	declaration := strategy.Declaration{
		Status:     strategy.StatusAvailable,
		Operations: []string{"volume-set"},
		Capabilities: map[string]strategy.Capability{
			strategy.CapMedia: {Name: strategy.CapMedia, Status: strategy.StatusAvailable},
		},
	}
	if _, ok := declaredStepPlan("volume up", allowed, declaration); ok {
		t.Fatal("volume up must not resolve when only volume-set is advertised")
	}
	route, ok := declaredStepPlan("set volume to 0.4", allowed, declaration)
	require.True(t, ok)
	require.Equal(t, "media-volume", route.StepKind)
	require.Equal(t, float64(0.4), route.Value)
}
