package control

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	internalflows "github.com/vrooli/vrooli/scenarios/device-control/api/internal/flows"
)

type probeCapturingPlanner struct {
	options  internalflows.AgentRuntimeOptions
	world    internalflows.AgentWorld
	evidence *internalflows.AgentInferenceEvidence
}

func (p *probeCapturingPlanner) Plan(ctx context.Context, world internalflows.AgentWorld) (internalflows.AgentPlan, error) {
	plan, _, err := p.PlanWithEvidence(ctx, world)
	return plan, err
}

func (p *probeCapturingPlanner) PlanWithEvidence(ctx context.Context, world internalflows.AgentWorld) (internalflows.AgentPlan, *internalflows.AgentInferenceEvidence, error) {
	p.options = internalflows.AgentRuntimeOptionsFromContext(ctx)
	p.world = world
	p.evidence = &internalflows.AgentInferenceEvidence{
		Role: internalflows.AgentPlanRole, InferenceProfile: p.options.InferenceProfile,
		Provider: "fixture", Model: "fixture-model", ProviderCallsMade: 1,
		GatewayCallAttempted: true, PrivacyClass: "PRIVACY_CLASS_CONFIDENTIAL",
	}
	return internalflows.AgentPlan{GoalMet: true}, p.evidence, nil
}

func TestProbeAgentSessionPlannerUsesSessionRuntimeWithoutActing(t *testing.T) {
	svc, fixture := sessionTestService(t)
	planner := &probeCapturingPlanner{}
	svc.SetAgentPlanner(planner)
	ctx := context.Background()
	session, err := svc.CreateAgentSession(ctx, AgentSessionCreateInput{
		Owner: "operator", DeviceID: "session-device", Goal: "Inspect", Modalities: []string{"state"},
	})
	require.NoError(t, err)
	switched, err := svc.SwitchAgentSessionRuntime("operator", session.ID, AgentSessionRuntimeInput{
		Variant: "alternate", ObservationPreference: "image-first", PlanningMode: "direct",
		InferenceProfile: "local-first", ExpectedRevision: session.Revision,
	})
	require.NoError(t, err)
	require.Greater(t, switched.Revision, session.Revision)
	steered, err := svc.SteerAgentSession("operator", session.ID, AgentSessionSteerInput{Instruction: "Plan against the live form"})
	require.NoError(t, err)

	probe, err := svc.ProbeAgentSessionPlanner(ctx, "operator", session.ID)
	require.NoError(t, err)
	require.Equal(t, session.ID, probe.SessionID)
	require.Equal(t, internalflows.InferenceProfileLocalFirst, planner.options.InferenceProfile)
	require.Equal(t, "local-first", probe.Runtime.InferenceProfile)
	require.Equal(t, "image-first", probe.Runtime.ObservationPreference)
	require.Equal(t, "direct", probe.Runtime.PlanningMode)
	require.Contains(t, planner.world.Goal, "Inspect")
	require.Contains(t, planner.world.Goal, "without acting")
	require.Contains(t, planner.world.StepKinds, "wait")
	require.Contains(t, planner.world.StepKinds, "key")
	require.Equal(t, planner.world.StepKinds, probe.StepKinds)
	require.NotContains(t, planner.world.StepKinds, "observe")
	require.NotNil(t, planner.world.Semantics)
	require.Equal(t, 3, len(planner.world.Semantics.Elements))
	require.Equal(t, "com.example.app", planner.world.State.ForegroundPackage)
	require.Equal(t, []string{"Plan against the live form"}, planner.world.Steering)
	require.True(t, probe.StateObserved)
	require.True(t, probe.SemanticsObserved)
	require.Equal(t, 3, probe.SemanticsElements)
	require.Equal(t, 1, probe.SteeringCount)
	require.False(t, planner.world.FrameAvailable)
	require.NotNil(t, probe.Plan)
	require.True(t, probe.Plan.GoalMet)
	require.NotNil(t, probe.Evidence)
	require.Equal(t, internalflows.AgentPlanRole, probe.Role)
	require.Equal(t, "fixture-model", probe.Evidence.Model)
	require.Equal(t, true, probe.Evidence.GatewayCallAttempted)

	got, err := svc.GetAgentSession("operator", session.ID)
	require.NoError(t, err)
	require.Equal(t, steered.Revision, got.Revision, "planner probe must not mutate the session")
	require.Equal(t, 1, fixture.states, "probe reads declared state once without acting")
	require.Equal(t, 1, fixture.snaps, "semantics observation is read-only")
	require.Empty(t, got.ActionHistory, "planner probe must not dispatch an action")

	overridden, err := svc.ProbeAgentSessionPlannerInput(ctx, "operator", session.ID, AgentSessionPlannerProbeInput{Goal: "Wait for the screen to settle"})
	require.NoError(t, err)
	require.Equal(t, "Wait for the screen to settle", planner.world.Goal)
	require.Equal(t, "Inspect", overridden.Goal)
	require.True(t, overridden.StateObserved)
	_, err = svc.ProbeAgentSessionPlanner(ctx, "other-owner", session.ID)
	require.ErrorIs(t, err, ErrAgentSessionNotFound)
}
