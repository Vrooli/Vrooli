package benchmarks

import (
	"context"
	"fmt"
	"strings"

	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/routecapture"
)

func (s *Service) routedDecision(ctx context.Context, decisionID string) (RoutePolicyDecision, error) {
	decisionID = strings.TrimSpace(decisionID)
	if decisionID == "" {
		return RoutePolicyDecision{}, fmt.Errorf("%w: decision_id is required", routecapture.ErrInvalidRequest)
	}
	decision, found, err := s.GetRouteDecision(ctx, decisionID)
	if err != nil {
		return RoutePolicyDecision{}, fmt.Errorf("read route decision: %w", err)
	}
	if !found {
		return RoutePolicyDecision{}, fmt.Errorf("%w: %q", routecapture.ErrDecisionNotFound, decisionID)
	}
	if !decision.Routed || decision.Selected == nil || strings.TrimSpace(decision.SelectedConfigKey) == "" {
		return RoutePolicyDecision{}, fmt.Errorf("%w: %q", routecapture.ErrDecisionNotRouted, decisionID)
	}
	return decision, nil
}

// BindRouteDecision resolves a persisted deployable route decision before a
// live flow or agent-session run starts. Unknown or unrouted decisions fail
// closed so the execution cannot silently detach from routing evidence.
func (s *Service) BindRouteDecision(ctx context.Context, decisionID string) (routecapture.Binding, error) {
	decision, err := s.routedDecision(ctx, decisionID)
	if err != nil {
		return routecapture.Binding{}, err
	}
	return routeBinding(decision), nil
}

func routeBinding(decision RoutePolicyDecision) routecapture.Binding {
	return routecapture.Binding{
		DecisionID:        decision.DecisionID,
		BenchmarkID:       decision.BenchmarkID,
		PolicyID:          decision.PolicyID,
		SelectedConfigKey: decision.SelectedConfigKey,
		Metric: routecapture.Metric{
			Name: decision.Metric.Name, Unit: decision.Metric.Unit, Direction: decision.Metric.Direction,
			Source: decision.Metric.Source,
		},
	}
}

// ResolveRouteRuntime resolves a deployable route decision and maps its
// selected controller into the typed agent-session runtime vocabulary. A
// decision whose controller cannot be applied to a live session fails closed
// with ErrRuntimeNotApplicable instead of running an unrelated default.
func (s *Service) ResolveRouteRuntime(ctx context.Context, decisionID string) (routecapture.Binding, routecapture.Runtime, error) {
	decision, err := s.routedDecision(ctx, decisionID)
	if err != nil {
		return routecapture.Binding{}, routecapture.Runtime{}, err
	}
	runtime, err := RuntimeFromController(*decision.Selected)
	if err != nil {
		return routecapture.Binding{}, routecapture.Runtime{}, err
	}
	return routeBinding(decision), runtime, nil
}

// RecordRouteOutcome converts one automatic live-execution outcome into D-102
// route feedback. Source/SourceID make retries idempotent inside
// RecordRouteFeedback and preserve execution lineage.
func (s *Service) RecordRouteOutcome(ctx context.Context, outcome routecapture.Outcome) (routecapture.Receipt, error) {
	success := outcome.Success
	feedback, err := s.RecordRouteFeedback(ctx, RouteFeedbackRequest{
		DecisionID: outcome.DecisionID, Metric: outcome.Metric, Success: &success,
		WallMS: outcome.WallMS, Actions: outcome.Actions, CostMicros: outcome.CostMicros,
		InferenceCalls: outcome.InferenceCalls, InputTokens: outcome.InputTokens,
		OutputTokens: outcome.OutputTokens, Note: outcome.Note,
		Source: outcome.Source, SourceID: outcome.SourceID,
	})
	if err != nil {
		return routecapture.Receipt{}, err
	}
	return routecapture.Receipt{
		FeedbackID: feedback.ID, DecisionID: feedback.DecisionID,
		Source: feedback.Source, SourceID: feedback.SourceID,
		Reward: feedback.Reward, Regret: feedback.Regret,
		Optimal: feedback.Optimal, ModelVersion: feedback.ModelVersion,
	}, nil
}
