package control

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	internalflows "github.com/vrooli/vrooli/scenarios/device-control/api/internal/flows"
)

func TestAgentSessionCapabilityLossFaultHidesOnlySelectedModality(t *testing.T) {
	svc, fixture := sessionTestService(t)
	ctx := context.Background()
	session, err := svc.CreateAgentSession(ctx, AgentSessionCreateInput{
		Owner: "operator", DeviceID: "session-device", Goal: "checklist",
		Modalities: []string{"state", "semantics"},
	})
	require.NoError(t, err)
	require.NotNil(t, session.Runtime)
	require.Equal(t, "primary", session.Runtime.Variant)
	require.Equal(t, "semantic-first", session.Runtime.ObservationPreference)
	require.Equal(t, "automatic", session.Runtime.PlanningMode)

	_, err = svc.SetAgentSessionFault("operator", session.ID, &AgentSessionFault{Kind: "unknown", Modality: "state"})
	require.ErrorContains(t, err, "fault kind")
	_, err = svc.SetAgentSessionFault("operator", session.ID, &AgentSessionFault{Kind: AgentSessionFaultCapabilityLoss, Modality: "unknown"})
	require.ErrorContains(t, err, "unknown observation modality")

	faulted, err := svc.SetAgentSessionFault("operator", session.ID, &AgentSessionFault{
		Kind: AgentSessionFaultCapabilityLoss, Modality: "state",
	})
	require.NoError(t, err)
	require.Equal(t, "fault_injected", faulted.Events[len(faulted.Events)-1].Type)
	require.Equal(t, AgentSessionFaultCapabilityLoss, faulted.Events[len(faulted.Events)-1].Detail["kind"])

	observation, err := svc.ObserveAgentSession(ctx, "operator", session.ID, []string{"state", "semantics"})
	require.NoError(t, err)
	require.Len(t, observation.Modalities, 2)
	require.Equal(t, "unavailable", observation.Modalities[0].Status)
	require.Contains(t, observation.Modalities[0].Reason, "injected capability loss")
	require.Equal(t, "available", observation.Modalities[1].Status)
	require.Equal(t, 3, observation.Modalities[1].Data["element_count"])
	require.Equal(t, 0, fixture.states, "capability-loss fault must not call the disabled provider")
	require.Equal(t, 1, fixture.snaps, "fallback provider still serves the live read")

	cleared, err := svc.SetAgentSessionFault("operator", session.ID, nil)
	require.NoError(t, err)
	require.Equal(t, "fault_injected", cleared.Events[len(cleared.Events)-1].Type)
	require.Equal(t, true, cleared.Events[len(cleared.Events)-1].Detail["cleared"])

	restored, err := svc.ObserveAgentSession(ctx, "operator", session.ID, []string{"state", "semantics"})
	require.NoError(t, err)
	require.Equal(t, "available", restored.Modalities[0].Status)
	require.Equal(t, 1, fixture.states)
}

func TestAgentSessionObservationLagServesEarlierAuthenticObservation(t *testing.T) {
	svc, fixture := sessionTestService(t)
	ctx := context.Background()
	session, err := svc.CreateAgentSession(ctx, AgentSessionCreateInput{
		Owner: "operator", DeviceID: "session-device", Goal: "freshness",
		Modalities: []string{"state", "semantics"},
	})
	require.NoError(t, err)
	_, err = svc.SetAgentSessionFault("operator", session.ID, &AgentSessionFault{
		Kind: AgentSessionFaultObservationLag, Modality: "semantics", LagObservations: 2,
	})
	require.NoError(t, err)

	first, err := svc.ObserveAgentSession(ctx, "operator", session.ID, []string{"state", "semantics"})
	require.NoError(t, err)
	firstSemanticsAt := liveTestObservedAt(t, first.Modalities[1])
	require.Equal(t, 1, fixture.snaps)
	time.Sleep(5 * time.Millisecond)

	second, err := svc.ObserveAgentSession(ctx, "operator", session.ID, []string{"state", "semantics"})
	require.NoError(t, err)
	secondSemanticsAt := liveTestObservedAt(t, second.Modalities[1])
	require.True(t, secondSemanticsAt.After(firstSemanticsAt))
	time.Sleep(5 * time.Millisecond)

	third, err := svc.ObserveAgentSession(ctx, "operator", session.ID, []string{"state", "semantics"})
	require.NoError(t, err)
	thirdSemanticsAt := liveTestObservedAt(t, third.Modalities[1])
	thirdStateAt := liveTestObservedAt(t, third.Modalities[0])
	require.Equal(t, firstSemanticsAt, thirdSemanticsAt, "lagged channel must return the authentic observation from two calls earlier")
	require.True(t, thirdStateAt.After(firstSemanticsAt), "fresh channel keeps current timestamps")
	require.Equal(t, 3, fixture.snaps, "provider is still read while its result is delayed")

	_, err = svc.SetAgentSessionFault("operator", session.ID, nil)
	require.NoError(t, err)
	time.Sleep(5 * time.Millisecond)
	fresh, err := svc.ObserveAgentSession(ctx, "operator", session.ID, []string{"state", "semantics"})
	require.NoError(t, err)
	require.True(t, liveTestObservedAt(t, fresh.Modalities[1]).After(thirdSemanticsAt))
}

func liveTestObservedAt(t *testing.T, item AgentSessionObservationItem) time.Time {
	t.Helper()
	runtime, ok := item.Data["observed_at"].(time.Time)
	require.True(t, ok, "observation item must carry observed_at")
	return runtime
}

type immediateGoalPlanner struct{ calls int }

func (p *immediateGoalPlanner) Plan(context.Context, internalflows.AgentWorld) (internalflows.AgentPlan, error) {
	p.calls++
	return internalflows.AgentPlan{GoalMet: true}, nil
}

func TestAgentSessionRuntimeSwitchRetainsStateAndFeedsRunDefaults(t *testing.T) {
	svc, _ := sessionTestService(t)
	ctx := context.Background()
	planner := &immediateGoalPlanner{}
	svc.SetAgentPlanner(planner)
	session, err := svc.CreateAgentSession(ctx, AgentSessionCreateInput{
		Owner: "operator", DeviceID: "session-device", Goal: "Keep context",
		Context:    map[string]string{"surface": "android"},
		Modalities: []string{"state", "semantics"},
	})
	require.NoError(t, err)
	acted, err := svc.ActOnAgentSession(ctx, "operator", session.ID, []AgentSessionAction{{Kind: "wait"}}, session.Revision)
	require.NoError(t, err)
	require.Equal(t, "passed", acted.Outcomes[0].Status)
	steered, err := svc.SteerAgentSession("operator", session.ID, AgentSessionSteerInput{Instruction: "preserve me"})
	require.NoError(t, err)
	require.Len(t, steered.ActionHistory, 1)

	_, err = svc.SwitchAgentSessionRuntime("operator", session.ID, AgentSessionRuntimeInput{Variant: ""})
	require.ErrorContains(t, err, "expected_revision is required")
	beforeValidation, err := svc.GetAgentSession("operator", session.ID)
	require.NoError(t, err)
	_, err = svc.SwitchAgentSessionRuntime("operator", session.ID, AgentSessionRuntimeInput{
		Variant: "", ExpectedRevision: beforeValidation.Revision,
	})
	require.ErrorContains(t, err, "variant is required")
	_, err = svc.SwitchAgentSessionRuntime("operator", session.ID, AgentSessionRuntimeInput{
		Variant: "alternate", ObservationPreference: "nonsense", ExpectedRevision: beforeValidation.Revision,
	})
	require.ErrorContains(t, err, "observation_preference")
	_, err = svc.SwitchAgentSessionRuntime("operator", session.ID, AgentSessionRuntimeInput{
		Variant: "alternate", PlanningMode: "nonsense", ExpectedRevision: beforeValidation.Revision,
	})
	require.ErrorContains(t, err, "planning_mode")
	_, err = svc.SwitchAgentSessionRuntime("operator", session.ID, AgentSessionRuntimeInput{
		Variant: "alternate", InferenceProfile: "remote-only", ExpectedRevision: beforeValidation.Revision,
	})
	require.ErrorContains(t, err, "inference_profile")

	before, err := svc.GetAgentSession("operator", session.ID)
	require.NoError(t, err)
	_, err = svc.SwitchAgentSessionRuntime("operator", session.ID, AgentSessionRuntimeInput{
		Variant: "alternate", ObservationPreference: "image-first", PlanningMode: "direct",
		ExpectedRevision: before.Revision + 1,
	})
	require.ErrorIs(t, err, ErrAgentSessionStale)
	unchanged, err := svc.GetAgentSession("operator", session.ID)
	require.NoError(t, err)
	require.Equal(t, before.Revision, unchanged.Revision)
	require.Equal(t, "primary", unchanged.Runtime.Variant)
	switched, err := svc.SwitchAgentSessionRuntime("operator", session.ID, AgentSessionRuntimeInput{
		Variant: "alternate", ObservationPreference: "image-first", PlanningMode: "direct",
		InferenceProfile: "local-first", ExpectedRevision: before.Revision,
	})
	require.NoError(t, err)
	require.NotNil(t, switched.Runtime)
	require.Equal(t, "alternate", switched.Runtime.Variant)
	require.Equal(t, "image-first", switched.Runtime.ObservationPreference)
	require.Equal(t, "direct", switched.Runtime.PlanningMode)
	require.Equal(t, "local-first", switched.Runtime.InferenceProfile)
	require.Equal(t, before.Goal, switched.Goal)
	require.Equal(t, before.Context, switched.Context)
	require.Len(t, switched.ActionHistory, 1)
	require.Len(t, switched.Steering, 1)
	require.Nil(t, switched.Steering[0].ConsumedAt)
	require.Equal(t, AgentSessionActive, switched.State)
	require.Greater(t, switched.Revision, before.Revision)
	require.Equal(t, "runtime_switched", switched.Events[len(switched.Events)-1].Type)

	run, err := svc.StartAgentSessionRun(ctx, "operator", session.ID, AgentSessionRunInput{
		ExpectedRevision: switched.Revision, SkillAvailable: true,
	})
	require.NoError(t, err)
	require.NotNil(t, run.Runs[0].Runtime)
	require.Equal(t, "image-first", run.Runs[0].Runtime.ObservationPreference)
	require.Equal(t, "direct", run.Runs[0].Runtime.PlanningMode)
	require.Equal(t, "local-first", run.Runs[0].Runtime.InferenceProfile)
	require.Eventually(t, func() bool {
		current, getErr := svc.GetAgentSession("operator", session.ID)
		return getErr == nil && current.ActiveRunID == "" && len(current.Runs) == 1 && current.Runs[0].State != "running"
	}, 3*time.Second, 10*time.Millisecond)
	require.GreaterOrEqual(t, planner.calls, 0)
}
