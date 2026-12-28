package benchmarks

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"math"
	"sort"
	"strings"
)

// ConfigRecommendation is the aggregated evidence for one controller
// configuration on one benchmark across stored experiments. Trials and
// failures stay in the denominator; an unmeasured configuration is never
// recommended.
type ConfigRecommendation struct {
	ConfigKey         string         `json:"config_key"`
	Controller        ControllerSpec `json:"controller"`
	Experiments       int            `json:"experiments"`
	Trials            int            `json:"trials"`
	ValidTrials       int            `json:"valid_trials"`
	PassedTrials      int            `json:"passed_trials"`
	SuccessRate       *float64       `json:"success_rate,omitempty"`
	MetricMedian      *float64       `json:"metric_median,omitempty"`
	MetricP95         *float64       `json:"metric_p95,omitempty"`
	BestMetric        *float64       `json:"best_metric,omitempty"`
	Actions           int64          `json:"actions"`
	WallMS            int64          `json:"wall_ms"`
	ActionsPerSecond  *float64       `json:"actions_per_second,omitempty"`
	AvgWallMS         float64        `json:"avg_wall_ms,omitempty"`
	AvgCostMicros     float64        `json:"avg_cost_micros,omitempty"`
	AvgInferenceCalls float64        `json:"avg_inference_calls,omitempty"`
	InferenceCalls    int            `json:"inference_calls,omitempty"`
	InputTokens       int            `json:"input_tokens,omitempty"`
	OutputTokens      int            `json:"output_tokens,omitempty"`
	CostMicros        int64          `json:"cost_micros"`
	MeetsTarget       bool           `json:"meets_target"`
}

// Recommendation is the measured ranking for a benchmark. Ranked is ordered
// best-first by the benchmark's metric direction; Winner is the first entry
// that has a valid measurement.
type Recommendation struct {
	BenchmarkID string                 `json:"benchmark_id"`
	Metric      Metric                 `json:"metric"`
	Evidence    int                    `json:"evidence_experiments"`
	Ranked      []ConfigRecommendation `json:"ranked"`
	Winner      *ConfigRecommendation  `json:"winner,omitempty"`
}

func configKey(controller ControllerSpec) string {
	// Labels and display names do not change behavior; kind, version and
	// options do. encoding/json sorts map keys, so the digest is stable.
	canonical := struct {
		Kind    string         `json:"kind"`
		Version int            `json:"version,omitempty"`
		Options map[string]any `json:"options,omitempty"`
	}{Kind: controller.Kind, Version: controller.Version, Options: controller.Options}
	raw, _ := json.Marshal(canonical)
	sum := sha256.Sum256(raw)
	return controller.Kind + ":" + hex.EncodeToString(sum[:6])
}

type recommendationAccumulator struct {
	config       ConfigRecommendation
	metrics      []float64
	experiments  map[string]bool
	wallMS       int64
	costMicros   int64
	actions      int64
	inference    int
	inputTokens  int
	outputTokens int
	trials       int
	validTrials  int
	passedTrials int
}

func computeRecommendations(catalog Catalog, experiments []Experiment) map[string]Recommendation {
	return computeRecommendationsForContext(catalog, experiments, nil)
}

func experimentMatchesContext(exp Experiment, context map[string]string) bool {
	if len(context) == 0 {
		return true
	}
	scope := exp.Context
	if len(scope) == 0 {
		scope = exp.Request.Context
	}
	for key, want := range context {
		got, ok := scope[key]
		if !ok || got != want {
			return false
		}
	}
	return true
}

func computeRecommendationsForContext(catalog Catalog, experiments []Experiment, context map[string]string) map[string]Recommendation {
	byBenchmark := map[string]map[string]*recommendationAccumulator{}
	for _, exp := range experiments {
		if !experimentMatchesContext(exp, context) {
			continue
		}
		if exp.Status == "failed" && len(exp.Arms) == 0 {
			continue
		}
		for _, arm := range exp.Arms {
			if arm.ValidTrials == 0 || arm.MetricMedian == nil {
				continue
			}
			if _, ok := catalog.Benchmark(arm.BenchmarkID); !ok {
				continue
			}
			key := configKey(arm.Controller)
			if byBenchmark[arm.BenchmarkID] == nil {
				byBenchmark[arm.BenchmarkID] = map[string]*recommendationAccumulator{}
			}
			acc := byBenchmark[arm.BenchmarkID][key]
			if acc == nil {
				controller := arm.Controller
				acc = &recommendationAccumulator{
					config:      ConfigRecommendation{ConfigKey: key, Controller: controller},
					experiments: map[string]bool{},
				}
				byBenchmark[arm.BenchmarkID][key] = acc
			}
			acc.experiments[exp.ID] = true
			for _, trial := range arm.Trials {
				acc.trials++
				acc.actions += int64(trial.Actions)
				acc.wallMS += trial.WallMS
				acc.costMicros += trial.CostMicros
				acc.inference += trial.InferenceCalls
				acc.inputTokens += trial.InputTokens
				acc.outputTokens += trial.OutputTokens
				acc.validTrials += trialMetricValid(trial)
				if trial.Outcome == OutcomePassed {
					acc.passedTrials++
				}
				if trial.Metric != nil && trialMetricValid(trial) == 1 {
					acc.metrics = append(acc.metrics, *trial.Metric)
				}
			}
		}
	}
	out := map[string]Recommendation{}
	for benchmarkID, configs := range byBenchmark {
		item, _ := catalog.Benchmark(benchmarkID)
		ranked := make([]ConfigRecommendation, 0, len(configs))
		for _, acc := range configs {
			entry := acc.config
			entry.Experiments = len(acc.experiments)
			entry.Trials = acc.trials
			entry.ValidTrials = acc.validTrials
			entry.PassedTrials = acc.passedTrials
			entry.Actions = acc.actions
			entry.WallMS = acc.wallMS
			entry.CostMicros = acc.costMicros
			entry.InferenceCalls = acc.inference
			entry.InputTokens = acc.inputTokens
			entry.OutputTokens = acc.outputTokens
			if acc.trials > 0 {
				rate := float64(acc.passedTrials) / float64(acc.trials)
				entry.SuccessRate = &rate
			}
			if len(acc.metrics) > 0 {
				sorted := append([]float64(nil), acc.metrics...)
				sort.Float64s(sorted)
				median := sorted[len(sorted)/2]
				if len(sorted)%2 == 0 {
					median = (sorted[len(sorted)/2-1] + sorted[len(sorted)/2]) / 2
				}
				p95Index := int(math.Ceil(0.95*float64(len(sorted)))) - 1
				if p95Index < 0 {
					p95Index = 0
				}
				p95 := sorted[p95Index]
				best := sorted[0]
				if item.Metric.Direction == DirectionHigher {
					best = sorted[len(sorted)-1]
				}
				entry.MetricMedian = &median
				entry.MetricP95 = &p95
				entry.BestMetric = &best
				if item.Metric.Target != nil {
					entry.MeetsTarget = targetMet(median, *item.Metric.Target, item.Metric.Direction)
				}
			}
			if acc.wallMS > 0 {
				rate := float64(acc.actions) / (float64(acc.wallMS) / 1000.0)
				entry.ActionsPerSecond = &rate
			}
			if acc.trials > 0 {
				denominator := float64(acc.trials)
				entry.AvgWallMS = float64(acc.wallMS) / denominator
				entry.AvgCostMicros = float64(acc.costMicros) / denominator
				entry.AvgInferenceCalls = float64(acc.inference) / denominator
			}
			ranked = append(ranked, entry)
		}
		sort.SliceStable(ranked, func(i, j int) bool {
			left, right := ranked[i], ranked[j]
			if left.MetricMedian == nil {
				return false
			}
			if right.MetricMedian == nil {
				return true
			}
			if *left.MetricMedian == *right.MetricMedian {
				if left.SuccessRate != nil && right.SuccessRate != nil && *left.SuccessRate != *right.SuccessRate {
					return *left.SuccessRate > *right.SuccessRate
				}
				if left.AvgWallMS != right.AvgWallMS {
					return left.AvgWallMS < right.AvgWallMS
				}
				if left.AvgCostMicros != right.AvgCostMicros {
					return left.AvgCostMicros < right.AvgCostMicros
				}
				if left.Trials != right.Trials {
					return left.Trials > right.Trials
				}
				return left.ConfigKey < right.ConfigKey
			}
			return better(*left.MetricMedian, *right.MetricMedian, item.Metric.Direction)
		})
		if len(ranked) == 0 {
			continue
		}
		experimentCount := map[string]bool{}
		for _, acc := range configs {
			for id := range acc.experiments {
				experimentCount[id] = true
			}
		}
		rec := Recommendation{
			BenchmarkID: benchmarkID, Metric: item.Metric,
			Evidence: len(experimentCount), Ranked: ranked,
		}
		winner := ranked[0]
		rec.Winner = &winner
		out[benchmarkID] = rec
	}
	return out
}

func trialMetricValid(trial TrialResult) int {
	if trial.Metric == nil || trial.Outcome != OutcomePassed {
		return 0
	}
	return 1
}

// Recommendations aggregates stored completed experiments into a measured
// ranking per benchmark. It reads only persisted experiment snapshots; a
// caller can refresh by creating a new experiment.
func (s *Service) Recommendations(ctx context.Context) (map[string]Recommendation, error) {
	return s.RecommendationsForContext(ctx, nil)
}

// RecommendationsForContext scopes recommendation evidence to experiments whose
// declared context contains every requested key/value pair. An empty context
// keeps the global ranking.
func (s *Service) RecommendationsForContext(ctx context.Context, scope map[string]string) (map[string]Recommendation, error) {
	normalized, err := normalizeContextMap(scope)
	if err != nil {
		return nil, err
	}
	experiments, err := s.listAllExperiments(ctx)
	if err != nil {
		return nil, err
	}
	return computeRecommendationsForContext(s.Catalog, experiments, normalized), nil
}

// DescribeRecommendation returns a compact text summary used in tests and
// CLI output without duplicating ranking logic.
func (r Recommendation) Describe() string {
	if r.Winner == nil {
		return r.BenchmarkID + ": no measured configuration"
	}
	parts := []string{
		r.BenchmarkID + ": " + strings.TrimSpace(r.Winner.Controller.EffectiveID()),
	}
	if r.Winner.MetricMedian != nil {
		parts = append(parts, "median="+formatFloat(*r.Winner.MetricMedian))
	}
	if r.Winner.SuccessRate != nil {
		parts = append(parts, "success="+formatFloat(*r.Winner.SuccessRate))
	}
	return strings.Join(parts, " ")
}

func formatFloat(value float64) string {
	raw, _ := json.Marshal(value)
	return string(raw)
}
