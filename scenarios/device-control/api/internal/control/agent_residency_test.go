package control

import (
	"context"
	"testing"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	inferencev1 "github.com/vrooli/vrooli/packages/proto/gen/go/ai-gateway/v1/inference"
	devicedomain "github.com/vrooli/vrooli/scenarios/device-control/api/internal/devices"
	internalflows "github.com/vrooli/vrooli/scenarios/device-control/api/internal/flows"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy/fakes"
	strategyregistry "github.com/vrooli/vrooli/scenarios/device-control/api/strategy/registry"
)

type refusedResidencyDecision struct {
	acquireCalls int
	decideCalls  int
	releaseCalls int
}

func (r *refusedResidencyDecision) AcquireLease(context.Context, *connect.Request[inferencev1.AcquireLeaseRequest]) (*connect.Response[inferencev1.AcquireLeaseResponse], error) {
	r.acquireCalls++
	return connect.NewResponse(&inferencev1.AcquireLeaseResponse{
		Status: inferencev1.ResidencyLeaseStatus_RESIDENCY_LEASE_STATUS_REFUSED,
		Reason: "capacity_denied",
	}), nil
}

func (r *refusedResidencyDecision) RenewLease(context.Context, *connect.Request[inferencev1.RenewLeaseRequest]) (*connect.Response[inferencev1.RenewLeaseResponse], error) {
	return connect.NewResponse(&inferencev1.RenewLeaseResponse{Status: inferencev1.ResidencyLeaseStatus_RESIDENCY_LEASE_STATUS_REFUSED}), nil
}

func (r *refusedResidencyDecision) ReleaseLease(context.Context, *connect.Request[inferencev1.ReleaseLeaseRequest]) (*connect.Response[inferencev1.ReleaseLeaseResponse], error) {
	r.releaseCalls++
	return connect.NewResponse(&inferencev1.ReleaseLeaseResponse{Released: true}), nil
}

func (r *refusedResidencyDecision) Decide(context.Context, *connect.Request[inferencev1.DecideRequest]) (*connect.Response[inferencev1.DecideResponse], error) {
	r.decideCalls++
	return connect.NewResponse(&inferencev1.DecideResponse{}), nil
}

func TestAgentResidencyCapacityRefusalRecordsNoGatewayChoiceOrActuation(t *testing.T) {
	base := fakes.New("agent-residency-refused", strategy.StatusAvailable, strategy.CapInput, strategy.CapSemanticTree, strategy.CapScreenshot)
	fixture := &countdownChoiceFixture{Strategy: base, selected: "Clock"}
	svc := New(strategyregistry.New(fixture))
	svc.devices.Upsert(devicedomainRecord(fixture.ID(), fixture.ID()))
	decision := &refusedResidencyDecision{}
	svc.SetSemanticOptionController(internalflows.NewSemanticOptionController(decision))
	// The deterministic planner reports no independently verified terminal;
	// it exists only to let AgentRun close the refused decision without an action.
	planner := &sequenceAgentPlanner{plans: []internalflows.AgentPlan{{GoalMet: true}}}
	svc.SetAgentPlanner(planner)

	run, err := svc.StartAgentWithPlanningMode(context.Background(), "Show the screen used to set a countdown.", fixture.ID(), "operator", true, false, internalflows.DefaultAgentPolicy(), false, AgentOutcomeAssertions{SelectedControl: "Timer"}, AgentPlanningDecision)
	require.NoError(t, err)
	require.Equal(t, "failed", run.Result.Disposition)
	require.False(t, run.GoalVerified)
	require.Zero(t, run.ActionAttempts, "capacity refusal must not dispatch an unleased semantic action")
	require.Equal(t, 1, decision.acquireCalls)
	require.Zero(t, decision.decideCalls, "a refused lease must stop before Gateway.Decide")
	require.Zero(t, decision.releaseCalls, "a refused lease does not create a releasable lease")
	require.Len(t, run.InferenceCalls, 1)
	evidence := run.InferenceCalls[0]
	require.Equal(t, "residency_capacity_denied", evidence.Outcome)
	require.Equal(t, "refused", evidence.ResidencyLeaseEvent)
	require.Equal(t, "not_run", evidence.ResidencyDecisionClass)
	require.False(t, evidence.GatewayCallAttempted)
	require.Zero(t, evidence.ProviderCallsMade)
	require.Zero(t, evidence.GatewayDecideMS)
	require.Equal(t, 1, planner.calls, "the deterministic safe fallback is accounted separately from the refused local decision")
	require.Empty(t, base.Actuations)
}

func devicedomainRecord(id, strategyID string) devicedomain.Record {
	return devicedomain.Record{ID: id, StrategyID: strategyID, Transport: "usb", Status: strategy.StatusAvailable, Health: strategy.StatusAvailable}
}

type semanticTargetPlanner struct {
	calls  int
	worlds []internalflows.AgentWorld
}

func (p *semanticTargetPlanner) Plan(_ context.Context, world internalflows.AgentWorld) (internalflows.AgentPlan, error) {
	p.calls++
	p.worlds = append(p.worlds, world)
	return internalflows.AgentPlan{StepKind: "semantic-target", Action: "Timer"}, nil
}

func TestAgentResidencyRefusalFallsThroughToSemanticPlannerWithoutImageEscalation(t *testing.T) {
	base := fakes.New("agent-residency-fallback", strategy.StatusAvailable, strategy.CapInput, strategy.CapSemanticTree, strategy.CapScreenshot)
	fixture := &countdownChoiceFixture{Strategy: base, selected: "Clock"}
	svc := New(strategyregistry.New(fixture))
	svc.devices.Upsert(devicedomainRecord(fixture.ID(), fixture.ID()))
	decision := &refusedResidencyDecision{}
	svc.SetSemanticOptionController(internalflows.NewSemanticOptionController(decision))
	planner := &semanticTargetPlanner{}
	svc.SetAgentPlanner(planner)

	run, err := svc.StartAgentWithPlanningMode(context.Background(), "Show the screen used to set a countdown.", fixture.ID(), "operator", true, true, internalflows.DefaultAgentPolicy(), false, AgentOutcomeAssertions{SelectedControl: "Timer"}, AgentPlanningDecision)
	require.NoError(t, err)
	require.Equal(t, 1, decision.acquireCalls)
	require.Zero(t, decision.decideCalls)
	require.Equal(t, 1, planner.calls, "the refused semantic option falls through to the semantic planner")
	require.Len(t, planner.worlds, 1)
	require.NotNil(t, planner.worlds[0].Semantics)
	require.False(t, planner.worlds[0].FrameAvailable, "a residency refusal is not an abstention and must not switch the planner to the visual role")
	require.NotContains(t, run.StageMetrics.SelectedObservationModalities, "image")
	require.Empty(t, run.StageMetrics.ObservationFallbackReasons)
	require.Len(t, run.InferenceCalls, 1)
	require.Equal(t, "residency_capacity_denied", run.InferenceCalls[0].Outcome)
	require.Zero(t, run.InferenceCalls[0].ProviderCallsMade)
	require.Contains(t, run.Result.Chapters[0].Message, "bounded world model")
}

type abstainingDecision struct {
	decideCalls int
}

func (d *abstainingDecision) Decide(context.Context, *connect.Request[inferencev1.DecideRequest]) (*connect.Response[inferencev1.DecideResponse], error) {
	d.decideCalls++
	confidence := 0.99
	return connect.NewResponse(&inferencev1.DecideResponse{
		Provider: "fixture", Model: "fixture-decision",
		Answers: []*inferencev1.DecisionAnswer{{
			Type:   inferencev1.DecisionQuestionType_DECISION_QUESTION_TYPE_CHOICE,
			Choice: "no_suitable_control", Confidence: &confidence,
		}},
	}), nil
}

func TestAgentEvaluatedSemanticAbstentionStillCapturesFallbackFrame(t *testing.T) {
	base := fakes.New("agent-semantic-abstain", strategy.StatusAvailable, strategy.CapInput, strategy.CapSemanticTree, strategy.CapScreenshot)
	fixture := &countdownChoiceFixture{Strategy: base, selected: "Clock"}
	svc := New(strategyregistry.New(fixture))
	svc.devices.Upsert(devicedomainRecord(fixture.ID(), fixture.ID()))
	decision := &abstainingDecision{}
	svc.SetSemanticOptionController(internalflows.NewSemanticOptionController(decision))
	planner := &semanticTargetPlanner{}
	svc.SetAgentPlanner(planner)

	run, err := svc.StartAgentWithPlanningMode(context.Background(), "Show the screen used to set a countdown.", fixture.ID(), "operator", true, true, internalflows.DefaultAgentPolicy(), false, AgentOutcomeAssertions{SelectedControl: "Timer"}, AgentPlanningDecision)
	require.NoError(t, err)
	require.Equal(t, 1, decision.decideCalls)
	require.Equal(t, 1, planner.calls)
	require.Len(t, planner.worlds, 1)
	require.True(t, planner.worlds[0].FrameAvailable, "a model-evaluated abstention may use a fresh visual fallback")
	require.NotEmpty(t, planner.worlds[0].FrameBytes)
	require.Contains(t, run.StageMetrics.SelectedObservationModalities, "image")
	require.Contains(t, run.StageMetrics.ObservationFallbackReasons, "semantic decision did not select an executable action: abstained_no_suitable_control")
	require.Len(t, run.InferenceCalls, 1)
	require.Equal(t, "abstained_no_suitable_control", run.InferenceCalls[0].Outcome)
	require.EqualValues(t, 1, run.InferenceCalls[0].ProviderCallsMade)
}
