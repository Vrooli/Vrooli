package benchmarks

import (
	"context"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"
)

// RouteConstraints are hard eligibility gates applied to measured
// configurations before a router chooses the best remaining one. Safety and
// privacy constraints belong here too: they are never traded against score.
type RouteConstraints struct {
	MaxWallMS         *float64          `json:"max_wall_ms,omitempty"`
	MaxCostMicros     *float64          `json:"max_cost_micros,omitempty"`
	MaxInferenceCalls *float64          `json:"max_inference_calls,omitempty"`
	MinSuccessRate    *float64          `json:"min_success_rate,omitempty"`
	RequireTarget     bool              `json:"require_target,omitempty"`
	AllowedKinds      []string          `json:"allowed_kinds,omitempty"`
	ExcludedKinds     []string          `json:"excluded_kinds,omitempty"`
	Context           map[string]string `json:"context,omitempty"`
}

// RouteRejection records why a measured configuration was ineligible.
type RouteRejection struct {
	ConfigKey  string         `json:"config_key"`
	Controller ControllerSpec `json:"controller"`
	Reason     string         `json:"reason"`
}

// RouteDecision is the evidence-backed routing answer for one benchmark.
// Routed is false when no measured configuration satisfies the constraints;
// that is an honest answer, not an error.
type RouteDecision struct {
	BenchmarkID string                `json:"benchmark_id"`
	Metric      Metric                `json:"metric"`
	Constraints RouteConstraints      `json:"constraints"`
	Context     map[string]string     `json:"context,omitempty"`
	Routed      bool                  `json:"routed"`
	Selected    *ConfigRecommendation `json:"selected,omitempty"`
	BestKnown   *ConfigRecommendation `json:"best_known,omitempty"`
	Eligible    int                   `json:"eligible"`
	Rejected    []RouteRejection      `json:"rejected,omitempty"`
	MetricGap   *float64              `json:"metric_gap,omitempty"`
	RelativeGap *float64              `json:"relative_gap,omitempty"`
	Reason      string                `json:"reason"`
	EvaluatedAt time.Time             `json:"evaluated_at"`
}

// ValidateRouteConstraints rejects nonsensical gates before reading evidence.
func ValidateRouteConstraints(constraints RouteConstraints) error {
	if constraints.MaxWallMS != nil && *constraints.MaxWallMS < 0 {
		return fmt.Errorf("max_wall_ms must be non-negative")
	}
	if constraints.MaxCostMicros != nil && *constraints.MaxCostMicros < 0 {
		return fmt.Errorf("max_cost_micros must be non-negative")
	}
	if constraints.MaxInferenceCalls != nil && *constraints.MaxInferenceCalls < 0 {
		return fmt.Errorf("max_inference_calls must be non-negative")
	}
	if constraints.MinSuccessRate != nil && (*constraints.MinSuccessRate < 0 || *constraints.MinSuccessRate > 1) {
		return fmt.Errorf("min_success_rate must be between 0 and 1")
	}
	for _, kind := range append(append([]string(nil), constraints.AllowedKinds...), constraints.ExcludedKinds...) {
		kind = strings.TrimSpace(kind)
		if kind == "" {
			return fmt.Errorf("controller kind filter must not be empty")
		}
		if _, ok := Controller(kind); !ok {
			return fmt.Errorf("unknown controller kind %q in route constraints", kind)
		}
	}
	if _, err := normalizeContextMap(constraints.Context); err != nil {
		return fmt.Errorf("route context: %w", err)
	}
	return nil
}

func formatContext(scope map[string]string) string {
	if len(scope) == 0 {
		return ""
	}
	keys := make([]string, 0, len(scope))
	for key := range scope {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, key := range keys {
		parts = append(parts, key+"="+scope[key])
	}
	return strings.Join(parts, ",")
}

func stringSet(values []string) map[string]bool {
	out := make(map[string]bool, len(values))
	for _, value := range values {
		if trimmed := strings.TrimSpace(value); trimmed != "" {
			out[trimmed] = true
		}
	}
	return out
}

func routeRejectionReasons(entry ConfigRecommendation, constraints RouteConstraints) []string {
	reasons := make([]string, 0, 4)
	kind := strings.TrimSpace(entry.Controller.Kind)
	if allowed := stringSet(constraints.AllowedKinds); len(allowed) > 0 && !allowed[kind] {
		reasons = append(reasons, "kind_not_allowed")
	}
	if excluded := stringSet(constraints.ExcludedKinds); excluded[kind] {
		reasons = append(reasons, "kind_excluded")
	}
	if constraints.RequireTarget && !entry.MeetsTarget {
		reasons = append(reasons, "does_not_meet_target")
	}
	if constraints.MinSuccessRate != nil {
		if entry.SuccessRate == nil {
			reasons = append(reasons, "success_rate_unmeasured")
		} else if *entry.SuccessRate < *constraints.MinSuccessRate {
			reasons = append(reasons, fmt.Sprintf("success_rate %.3f below %.3f", *entry.SuccessRate, *constraints.MinSuccessRate))
		}
	}
	if constraints.MaxWallMS != nil && entry.AvgWallMS > *constraints.MaxWallMS {
		reasons = append(reasons, fmt.Sprintf("avg_wall_ms %.1f above %.1f", entry.AvgWallMS, *constraints.MaxWallMS))
	}
	if constraints.MaxCostMicros != nil && entry.AvgCostMicros > *constraints.MaxCostMicros {
		reasons = append(reasons, fmt.Sprintf("avg_cost_micros %.1f above %.1f", entry.AvgCostMicros, *constraints.MaxCostMicros))
	}
	if constraints.MaxInferenceCalls != nil && entry.AvgInferenceCalls > *constraints.MaxInferenceCalls {
		reasons = append(reasons, fmt.Sprintf("avg_inference_calls %.2f above %.2f", entry.AvgInferenceCalls, *constraints.MaxInferenceCalls))
	}
	return reasons
}

// RouteRecommendation selects the best measured configuration that satisfies
// all hard constraints. It never invents a winner for an unmeasured or
// ineligible configuration, and reports the gap between the selected
// configuration and the best measured one.
func RouteRecommendation(recommendation Recommendation, constraints RouteConstraints, at time.Time) RouteDecision {
	decision := RouteDecision{
		BenchmarkID: recommendation.BenchmarkID,
		Metric:      recommendation.Metric,
		Constraints: constraints,
		Context:     copyStringMap(constraints.Context),
		EvaluatedAt: at,
	}
	if len(recommendation.Ranked) == 0 {
		decision.Reason = "no measured configuration for benchmark " + recommendation.BenchmarkID
		if scope := formatContext(constraints.Context); scope != "" {
			decision.Reason += " in context " + scope
		}
		return decision
	}
	best := recommendation.Ranked[0]
	decision.BestKnown = &best
	decision.Rejected = make([]RouteRejection, 0)
	for _, entry := range recommendation.Ranked {
		reasons := routeRejectionReasons(entry, constraints)
		if len(reasons) > 0 {
			decision.Rejected = append(decision.Rejected, RouteRejection{
				ConfigKey: entry.ConfigKey, Controller: entry.Controller,
				Reason: strings.Join(reasons, "; "),
			})
			continue
		}
		decision.Eligible++
		if decision.Selected == nil {
			selected := entry
			decision.Selected = &selected
		}
	}
	if decision.Selected == nil {
		decision.Reason = fmt.Sprintf("no measured configuration satisfies the constraints (%d measured, %d rejected)", len(recommendation.Ranked), len(decision.Rejected))
		return decision
	}
	decision.Routed = true
	if decision.Selected.MetricMedian != nil && best.MetricMedian != nil {
		var gap float64
		if recommendation.Metric.Direction == DirectionLower {
			gap = *decision.Selected.MetricMedian - *best.MetricMedian
		} else {
			gap = *best.MetricMedian - *decision.Selected.MetricMedian
		}
		if gap < 0 {
			gap = 0
		}
		relative := 0.0
		if math.Abs(*best.MetricMedian) > 1e-12 {
			relative = gap / math.Abs(*best.MetricMedian)
		}
		decision.MetricGap = &gap
		decision.RelativeGap = &relative
	}
	selectedID := decision.Selected.Controller.EffectiveID()
	if decision.Selected.MetricMedian != nil {
		decision.Reason = fmt.Sprintf("selected %s (median %.2f %s, %d measured trial(s))", selectedID, *decision.Selected.MetricMedian, recommendation.Metric.Unit, decision.Selected.Trials)
		if decision.MetricGap != nil && *decision.MetricGap > 1e-9 {
			decision.Reason += fmt.Sprintf("; %.2f %s behind best measured %s", *decision.MetricGap, recommendation.Metric.Unit, best.Controller.EffectiveID())
		} else {
			decision.Reason += "; matches best measured configuration"
		}
	} else {
		decision.Reason = "selected " + selectedID
	}
	return decision
}

// Route returns the evidence-backed route decision for one benchmark.
func (s *Service) Route(ctx context.Context, benchmarkID string, constraints RouteConstraints) (RouteDecision, error) {
	item, ok := s.Catalog.Benchmark(benchmarkID)
	if !ok {
		return RouteDecision{}, fmt.Errorf("unknown benchmark %q", benchmarkID)
	}
	if err := ValidateRouteConstraints(constraints); err != nil {
		return RouteDecision{}, err
	}
	if constraints.RequireTarget && item.Metric.Target == nil {
		return RouteDecision{}, fmt.Errorf("benchmark %q has no declared target; require_target cannot be satisfied", benchmarkID)
	}
	normalizedContext, err := normalizeContextMap(constraints.Context)
	if err != nil {
		return RouteDecision{}, fmt.Errorf("route context: %w", err)
	}
	constraints.Context = normalizedContext
	recommendations, err := s.RecommendationsForContext(ctx, constraints.Context)
	if err != nil {
		return RouteDecision{}, err
	}
	at := s.Now().UTC()
	recommendation, found := recommendations[benchmarkID]
	if !found {
		reason := "no measured configuration for benchmark " + benchmarkID
		if scope := formatContext(constraints.Context); scope != "" {
			reason += " in context " + scope
		}
		return RouteDecision{
			BenchmarkID: benchmarkID, Metric: item.Metric, Constraints: constraints,
			Context: copyStringMap(constraints.Context), EvaluatedAt: at, Reason: reason,
		}, nil
	}
	return RouteRecommendation(recommendation, constraints, at), nil
}
