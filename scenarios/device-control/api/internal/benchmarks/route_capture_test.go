package benchmarks

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/routecapture"
)

func TestRouteCaptureSinkBindsPersistsAndIsIdempotent(t *testing.T) {
	service, db := routeFeedbackTestService(t, routePolicyTestExperiments())
	decision, err := service.RouteUsingPolicy(context.Background(), "sample", RoutePolicyRequest{
		Policy: RoutePolicySpec{Kind: RoutePolicyContextNearest}, Context: map[string]string{"platform": "linux", "app": "firefox"},
	})
	require.NoError(t, err)
	require.True(t, decision.Routed)

	binding, err := service.BindRouteDecision(context.Background(), decision.DecisionID)
	require.NoError(t, err)
	require.Equal(t, decision.DecisionID, binding.DecisionID)
	require.Equal(t, "sample", binding.BenchmarkID)
	require.Equal(t, decision.PolicyID, binding.PolicyID)
	require.Equal(t, decision.SelectedConfigKey, binding.SelectedConfigKey)
	require.Equal(t, decision.Metric.Name, binding.Metric.Name)
	require.Equal(t, decision.Metric.Direction, binding.Metric.Direction)

	_, err = service.BindRouteDecision(context.Background(), "missing")
	require.ErrorIs(t, err, routecapture.ErrDecisionNotFound)
	_, err = service.BindRouteDecision(context.Background(), "")
	require.ErrorIs(t, err, routecapture.ErrInvalidRequest)

	metric := 42.0
	outcome := routecapture.Outcome{
		DecisionID: decision.DecisionID, Source: "flow", SourceID: "run-1",
		Success: true, Metric: &metric, WallMS: 250, Actions: 4,
		InferenceCalls: 2, InputTokens: 100, OutputTokens: 20, Note: "automatic capture",
	}
	receipt, err := service.RecordRouteOutcome(context.Background(), outcome)
	require.NoError(t, err)
	require.NotEmpty(t, receipt.FeedbackID)
	require.Equal(t, decision.DecisionID, receipt.DecisionID)
	require.Equal(t, "flow", receipt.Source)
	require.Equal(t, "run-1", receipt.SourceID)
	require.GreaterOrEqual(t, receipt.Reward, 0.0)
	require.LessOrEqual(t, receipt.Reward, 1.0)
	require.InDelta(t, 1.0-receipt.Reward, receipt.Regret, 1e-9)

	stored, found, err := service.GetRouteFeedback(context.Background(), receipt.FeedbackID)
	require.NoError(t, err)
	require.True(t, found)
	require.Equal(t, "flow", stored.Source)
	require.Equal(t, "run-1", stored.SourceID)
	require.Equal(t, "automatic capture", stored.Note)
	require.Equal(t, 4, stored.Actions)
	require.Equal(t, 2, stored.InferenceCalls)
	require.Equal(t, 100, stored.InputTokens)
	require.Equal(t, 20, stored.OutputTokens)

	// A retried automatic report for the same execution is idempotent.
	again, err := service.RecordRouteOutcome(context.Background(), outcome)
	require.NoError(t, err)
	require.Equal(t, receipt.FeedbackID, again.FeedbackID)
	restarted := NewService(service.Catalog, NewPlaygroundOracle(), nil, db)
	listed, err := restarted.ListRouteFeedback(context.Background(), RouteFeedbackFilter{Limit: 10})
	require.NoError(t, err)
	require.Len(t, listed, 1)
}

func TestRouteCaptureSinkFailureOutcomeNeedsNoMetric(t *testing.T) {
	service, _ := routeFeedbackTestService(t, routePolicyTestExperiments())
	decision, err := service.RouteUsingPolicy(context.Background(), "sample", RoutePolicyRequest{
		Policy: RoutePolicySpec{Kind: RoutePolicyGlobal}, Context: map[string]string{"platform": "linux"},
	})
	require.NoError(t, err)
	receipt, err := service.RecordRouteOutcome(context.Background(), routecapture.Outcome{
		DecisionID: decision.DecisionID, Source: "agent-session", SourceID: "session-1/run-1",
		Success: false, WallMS: 500, Actions: 2, Note: "goal not verified",
	})
	require.NoError(t, err)
	require.Equal(t, 1.0, receipt.Regret)
	require.Equal(t, 0.0, receipt.Reward)
	require.False(t, receipt.Optimal)
	stored, found, err := service.GetRouteFeedback(context.Background(), receipt.FeedbackID)
	require.NoError(t, err)
	require.True(t, found)
	require.False(t, stored.Success)
	require.Nil(t, stored.ObservedMetric)
	require.Equal(t, "agent-session", stored.Source)
}
