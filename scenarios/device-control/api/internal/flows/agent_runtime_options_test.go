package flows

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	inferencev1 "github.com/vrooli/vrooli/packages/proto/gen/go/ai-gateway/v1/inference"
)

func TestAgentRuntimeOptionsNormalizeAndRoundTripThroughContext(t *testing.T) {
	normalized, err := NormalizeAgentRuntimeOptions(AgentRuntimeOptions{
		PlannerTimeoutMS: 4500, PlannerMaxOutputTokens: 128, NavigationMemory: " DISABLED ",
	})
	require.NoError(t, err)
	require.Equal(t, AgentRuntimeOptions{
		PlannerTimeoutMS: 4500, PlannerMaxOutputTokens: 128, NavigationMemory: AgentNavigationMemoryDisabled,
	}, normalized)

	ctx, err := WithAgentRuntimeOptions(context.Background(), normalized)
	require.NoError(t, err)
	require.Equal(t, normalized, AgentRuntimeOptionsFromContext(ctx))
	require.Equal(t, AgentRuntimeOptions{}, AgentRuntimeOptionsFromContext(context.Background()))

	for name, options := range map[string]AgentRuntimeOptions{
		"timeout low":       {PlannerTimeoutMS: 99},
		"timeout high":      {PlannerTimeoutMS: 120001},
		"tokens low":        {PlannerMaxOutputTokens: 7},
		"tokens high":       {PlannerMaxOutputTokens: 4097},
		"navigation memory": {NavigationMemory: "always"},
	} {
		_, err := NormalizeAgentRuntimeOptions(options)
		require.Error(t, err, name)
	}
	_, err = WithAgentRuntimeOptions(context.Background(), AgentRuntimeOptions{NavigationMemory: "always"})
	require.Error(t, err)
}

func TestGatewayPlannerAppliesPerRunTimeoutAndTokenOverrides(t *testing.T) {
	fake := &fakeGateway{response: &inferencev1.RunResponse{ValueJson: `{"goal_met":true}`}}
	planner := NewGatewayPlanner(fake)
	started := time.Now()
	ctx, err := WithAgentRuntimeOptions(context.Background(), AgentRuntimeOptions{
		PlannerTimeoutMS: 1500, PlannerMaxOutputTokens: 96,
	})
	require.NoError(t, err)
	_, err = planner.Plan(ctx, AgentWorld{Goal: "inspect"})
	require.NoError(t, err)
	require.EqualValues(t, 96, fake.request.GetMaxOutputTokens())
	require.WithinDuration(t, started.Add(1500*time.Millisecond), fake.deadline, 300*time.Millisecond)
}
