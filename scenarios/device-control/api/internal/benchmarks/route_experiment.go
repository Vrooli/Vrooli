package benchmarks

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/routecapture"
)

const routeExperimentRecordTimeout = 15 * time.Second

// applyRouteDecisionToRequest resolves a route-bound benchmark run before the
// ordinary experiment validation. The decision owns benchmark, context and
// selected controller, so callers cannot silently measure a different arm or
// attribute it to a different task context.
func (s *Service) applyRouteDecisionToRequest(ctx context.Context, req *ExperimentRequest) error {
	decisionID := strings.TrimSpace(req.RouteDecisionID)
	note := strings.TrimSpace(req.RouteNote)
	if decisionID == "" {
		if note != "" {
			return fmt.Errorf("route_decision_id is required with route_note")
		}
		return nil
	}
	if len(note) > routecapture.MaxNoteLength {
		return fmt.Errorf("route_note exceeds %d bytes", routecapture.MaxNoteLength)
	}
	decision, found, err := s.GetRouteDecision(ctx, decisionID)
	if err != nil {
		return fmt.Errorf("read route decision: %w", err)
	}
	if !found {
		return fmt.Errorf("%w: %q", routecapture.ErrDecisionNotFound, decisionID)
	}
	if !decision.Routed || decision.Selected == nil || strings.TrimSpace(decision.SelectedConfigKey) == "" {
		return fmt.Errorf("%w: %q", routecapture.ErrDecisionNotRouted, decisionID)
	}
	if len(req.Benchmarks) == 0 {
		req.Benchmarks = []string{decision.BenchmarkID}
	} else if len(req.Benchmarks) != 1 || req.Benchmarks[0] != decision.BenchmarkID {
		return fmt.Errorf("route-bound experiment must target benchmark %q from decision %q", decision.BenchmarkID, decisionID)
	}
	if len(req.Controllers) > 0 {
		return fmt.Errorf("route-bound experiment uses selected controller %q from decision %q; omit controllers", decision.SelectedConfigKey, decisionID)
	}
	controller := *decision.Selected
	if controller.Name == "" {
		controller.Name = controller.EffectiveID()
	}
	req.Controllers = []ControllerSpec{controller}
	decisionContext, err := normalizeContextMap(decision.Context)
	if err != nil {
		return fmt.Errorf("route decision context: %w", err)
	}
	requestContext, err := normalizeContextMap(req.Context)
	if err != nil {
		return err
	}
	if len(requestContext) == 0 {
		req.Context = copyStringMap(decisionContext)
	} else if !sameContextMap(requestContext, decisionContext) {
		return fmt.Errorf("route-bound experiment context must match decision %q context", decisionID)
	}
	req.RouteDecisionID = decisionID
	req.RouteNote = note
	return nil
}

func sameContextMap(left, right map[string]string) bool {
	if len(left) != len(right) {
		return false
	}
	for key, value := range left {
		if right[key] != value {
			return false
		}
	}
	return true
}

// recordExperimentRouteOutcome turns a completed route-bound benchmark
// experiment into D-102 feedback. The original experiment remains the training
// evidence; feedback only scores the selected configuration against all known
// evidence, refits learned routers and feeds regret/drift state.
func (s *Service) recordExperimentRouteOutcome(ctx context.Context, experiment Experiment) *routecapture.Result {
	decisionID := strings.TrimSpace(experiment.Request.RouteDecisionID)
	result := &routecapture.Result{
		DecisionID: decisionID, Source: routeFeedbackSourceBenchmarkExperiment, SourceID: experiment.ID,
	}
	binding, err := s.BindRouteDecision(ctx, decisionID)
	if err != nil {
		result.Error = err.Error()
		return result
	}
	result.BenchmarkID = binding.BenchmarkID
	outcome := routecapture.Outcome{
		DecisionID: decisionID, Source: routeFeedbackSourceBenchmarkExperiment, SourceID: experiment.ID,
	}
	note := strings.TrimSpace(experiment.Request.RouteNote)
	if len(experiment.Arms) == 1 {
		arm := experiment.Arms[0]
		outcome.Success = arm.ValidTrials > 0 && arm.MetricMedian != nil
		if arm.MetricMedian != nil {
			metric := *arm.MetricMedian
			outcome.Metric = &metric
			result.Metric = &metric
		}
		outcome.WallMS = arm.WallMS
		outcome.Actions = int(arm.Actions)
		outcome.CostMicros = arm.CostMicros
		outcome.InferenceCalls = arm.InferenceCalls
		outcome.InputTokens = arm.InputTokens
		outcome.OutputTokens = arm.OutputTokens
		if note == "" {
			note = fmt.Sprintf("route-bound benchmark run: %d trial(s)", arm.TrialsRun)
		}
	} else if note == "" {
		note = "route-bound benchmark run produced no measured arm"
	}
	outcome.Note = note
	receipt, err := s.RecordRouteOutcome(ctx, outcome)
	if err != nil {
		result.Error = err.Error()
		return result
	}
	result.FeedbackID = receipt.FeedbackID
	result.Optimal = receipt.Optimal
	result.ModelVersion = receipt.ModelVersion
	reward, regret := receipt.Reward, receipt.Regret
	result.Reward, result.Regret = &reward, &regret
	return result
}
