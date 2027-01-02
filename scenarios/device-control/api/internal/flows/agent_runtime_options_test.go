package flows

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	inferencev1 "github.com/vrooli/vrooli/packages/proto/gen/go/ai-gateway/v1/inference"
	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/ai-gateway/v1/shared"
)

func TestAgentRuntimeOptionsNormalizeAndRoundTripThroughContext(t *testing.T) {
	normalized, err := NormalizeAgentRuntimeOptions(AgentRuntimeOptions{
		PlannerTimeoutMS: 4500, PlannerMaxOutputTokens: 128, NavigationMemory: " DISABLED ",
	})
	require.NoError(t, err)
	require.Equal(t, AgentRuntimeOptions{
		PlannerTimeoutMS: 4500, PlannerMaxOutputTokens: 128, NavigationMemory: AgentNavigationMemoryDisabled,
		InferenceProfile: InferenceProfileLocalOnly,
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
		"inference profile": {InferenceProfile: "remote-only"},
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

func TestGatewayPlannerForwardsInferenceProfileAndRecordsIt(t *testing.T) {
	for profile, expected := range map[string]sharedv1.Profile{
		"":              sharedv1.Profile_PROFILE_LOCAL_ONLY,
		"local-first":   sharedv1.Profile_PROFILE_LOCAL_FIRST,
		"cheap-first":   sharedv1.Profile_PROFILE_CHEAP_FIRST,
		"quality-first": sharedv1.Profile_PROFILE_QUALITY_FIRST,
	} {
		fake := &fakeGateway{response: &inferencev1.RunResponse{ValueJson: `{"goal_met":true}`}}
		ctx, err := WithAgentRuntimeOptions(context.Background(), AgentRuntimeOptions{InferenceProfile: profile})
		require.NoError(t, err)
		_, evidence, err := NewGatewayPlanner(fake).PlanWithEvidence(ctx, AgentWorld{Goal: "inspect"})
		require.NoError(t, err)
		require.Equal(t, expected, fake.request.GetProfile(), profile)
		require.NotNil(t, evidence)
		wantProfile := profile
		if wantProfile == "" {
			wantProfile = InferenceProfileLocalOnly
		}
		require.Equal(t, wantProfile, evidence.InferenceProfile)
	}
}

func TestGatewayPlannerCanonicalizesWorldPromptOrder(t *testing.T) {
	fake := &fakeGateway{response: &inferencev1.RunResponse{ValueJson: `{"goal_met":true}`}}
	_, _, err := NewGatewayPlanner(fake).PlanWithEvidence(context.Background(), AgentWorld{
		Goal: "inspect", StepKinds: []string{"wait"}, App: AgentAppContext{ApplicationID: "device-1"},
	})
	require.NoError(t, err)
	prompt := fake.request.GetTurns()[0].GetText()
	order := []string{`"app"`, `"capabilities"`, `"frame_available"`, `"goal"`, `"policy"`, `"state"`, `"step_kinds"`}
	last := -1
	for _, key := range order {
		index := strings.Index(prompt, key)
		require.Greater(t, index, last, "canonical key order at %s: %s", key, prompt)
		last = index
	}
	var decoded AgentWorld
	require.NoError(t, json.Unmarshal([]byte(prompt), &decoded))
	require.Equal(t, "inspect", decoded.Goal)
}
