package control

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	inferencev1 "github.com/vrooli/vrooli/packages/proto/gen/go/ai-gateway/v1/inference"
	devicedomain "github.com/vrooli/vrooli/scenarios/device-control/api/internal/devices"
	internalflows "github.com/vrooli/vrooli/scenarios/device-control/api/internal/flows"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy/fakes"
	strategyregistry "github.com/vrooli/vrooli/scenarios/device-control/api/strategy/registry"
)

func TestChooseAgentStepDoesNotTreatCountdownAsDirectionalInput(t *testing.T) {
	allowed := map[string]bool{"key": true}
	kind, _, value := chooseAgentStep("Show the screen used to set a countdown.", allowed)
	require.NotEqual(t, "key", kind, "a countdown goal must not become an arbitrary DPAD_DOWN press")
	require.NotEqual(t, "DPAD_DOWN", value)

	kind, _, value = chooseAgentStep("move down", allowed)
	require.Equal(t, "key", kind)
	require.Equal(t, "DPAD_DOWN", value)
}

func TestChooseAgentStepDoesNotTreatDisplayAsMediaPlay(t *testing.T) {
	allowed := map[string]bool{"media-play": true}
	kind, _, _ := chooseAgentStep("open display settings", allowed)
	require.NotEqual(t, "media-play", kind)
}

type countdownChoiceFixture struct {
	*fakes.Strategy
	mu       sync.Mutex
	selected string
}

func (f *countdownChoiceFixture) ReadState(context.Context) (strategy.DeviceState, error) {
	return strategy.DeviceState{ScreenState: "on", LockState: "unlocked", ForegroundPackage: "com.google.android.deskclock"}, nil
}

func (f *countdownChoiceFixture) ObserveSemantics(context.Context) (strategy.SemanticSnapshot, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	timerSelected := f.selected == "Timer"
	clockSelected := f.selected == "Clock"
	return strategy.SemanticSnapshot{Source: "fixture_semantic_snapshot", ObservedAt: time.Now(), Elements: []strategy.SemanticElement{
		{Text: "Timer", Class: "tab", Enabled: true, Clickable: true, Focusable: true, Selected: &timerSelected, Bounds: [4]int{0, 0, 20, 20}},
		{Text: "Clock", Class: "tab", Enabled: true, Clickable: true, Focusable: true, Selected: &clockSelected, Bounds: [4]int{20, 0, 40, 20}},
	}}, nil
}

func (f *countdownChoiceFixture) ResolveSemantic(context.Context, string) (strategy.SemanticResult, error) {
	return strategy.SemanticResult{Bounds: []float64{0, 0, 20, 20}, Confidence: 1}, nil
}

func (f *countdownChoiceFixture) ResolveSemanticSnapshot(_ context.Context, target string, snapshot strategy.SemanticSnapshot) ([4]int, error) {
	for _, element := range snapshot.Elements {
		if element.Text == target {
			return element.Bounds, nil
		}
	}
	return [4]int{}, errors.New("target is absent from semantic fixture")
}

func (f *countdownChoiceFixture) Actuate(ctx context.Context, action strategy.Actuation) error {
	if err := f.Strategy.Actuate(ctx, action); err != nil {
		return err
	}
	if action.Pointer != nil {
		f.mu.Lock()
		f.selected = "Timer"
		f.mu.Unlock()
	}
	return nil
}

type capturedChoiceDecision struct {
	mu      sync.Mutex
	request *inferencev1.DecideRequest
}

func (d *capturedChoiceDecision) Decide(_ context.Context, req *connect.Request[inferencev1.DecideRequest]) (*connect.Response[inferencev1.DecideResponse], error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.request = req.Msg
	confidence := 0.99
	return connect.NewResponse(&inferencev1.DecideResponse{
		Provider: "local-fixture", Model: "fixture-accurate",
		Answers: []*inferencev1.DecisionAnswer{{Type: inferencev1.DecisionQuestionType_DECISION_QUESTION_TYPE_CHOICE, Choice: "control_000", Confidence: &confidence}},
	}), nil
}

func TestParaphrasedClockTaskRequiresSemanticDecisionAndTypedReadback(t *testing.T) {
	base := fakes.New("countdown-choice", strategy.StatusAvailable, strategy.CapInput, strategy.CapSemanticTree, strategy.CapScreenshot)
	fixture := &countdownChoiceFixture{Strategy: base, selected: "Clock"}
	svc := New(strategyregistry.New(fixture))
	svc.devices.Upsert(devicedomain.Record{ID: fixture.ID(), StrategyID: fixture.ID(), Transport: "usb", Status: strategy.StatusAvailable, Health: strategy.StatusAvailable})
	decision := &capturedChoiceDecision{}
	controller := internalflows.NewSemanticOptionController(decision)
	svc.SetSemanticOptionController(controller)
	planner := &sequenceAgentPlanner{plans: []internalflows.AgentPlan{{GoalMet: false}}}
	svc.SetAgentPlanner(planner)
	goal := "Open the place for setting how long it takes before an alert sounds."

	run, err := svc.StartAgentWithPlanningMode(context.Background(), goal, fixture.ID(), "operator", true, false, internalflows.DefaultAgentPolicy(), false, AgentOutcomeAssertions{SelectedControl: "Timer"}, AgentPlanningDecision)
	require.NoError(t, err)
	require.Equal(t, "passed", run.Result.Disposition, "%+v", run.Result.Chapters)
	require.True(t, run.GoalVerified)
	require.Equal(t, 1, run.ActionAttempts)
	require.Zero(t, planner.calls)
	require.EqualValues(t, 1, run.StageMetrics.DecisionCalls)
	require.Zero(t, run.StageMetrics.DirectRouteSteps)
	require.False(t, run.StageMetrics.NavigationMemoryHit)
	require.Len(t, run.InferenceCalls, 1)
	require.Equal(t, "local-fixture", run.InferenceCalls[0].Provider)
	require.Equal(t, "fixture-accurate", run.InferenceCalls[0].Model)
	require.Equal(t, "selected", run.InferenceCalls[0].Outcome)
	require.Equal(t, "control_000", run.InferenceCalls[0].CandidateOptionID)
	require.Equal(t, "control_000", run.InferenceCalls[0].SelectedOptionID)

	decision.mu.Lock()
	req := decision.request
	decision.mu.Unlock()
	require.NotNil(t, req)
	require.Equal(t, "The user wants to: "+goal, req.GetState())
	require.Empty(t, req.GetStateJson())
	require.Len(t, req.GetQuestions(), 1)
	options := req.GetQuestions()[0].GetOptions()
	require.GreaterOrEqual(t, len(options), 2)
	require.Equal(t, "control_000", options[0].GetLabel())
	require.Equal(t, "Timer (not currently selected)", options[0].GetDescription())
	require.Equal(t, "control_001", options[1].GetLabel())
	require.Equal(t, "Clock (currently selected)", options[1].GetDescription())
}
