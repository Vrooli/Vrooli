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
