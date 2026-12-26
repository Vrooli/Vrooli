package benchmarks

import (
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"
)

const (
	defaultRouteFeedbackDriftWindow = 5
	maxRouteFeedbackDriftWindow     = 50
	maxRouteFeedbackNoteLength      = 2000
	// routeFeedbackSourceBenchmarkExperiment identifies feedback derived from
	// an already-persisted benchmark experiment. The original experiment is the
	// measurement evidence, so converting this feedback into a synthetic
	// experiment would double-count it.
	routeFeedbackSourceBenchmarkExperiment = "benchmark-experiment"
)

var ErrRouteDecisionNotFound = errors.New("route decision not found")

// RouteFeedbackRequest reports the measured outcome of an earlier route
// decision. The decision owns the benchmark, policy, context, constraints and
// selected configuration; feedback adds only what happened after execution.
type RouteFeedbackRequest struct {
	DecisionID     string   `json:"decision_id"`
	Metric         *float64 `json:"metric,omitempty"`
	Success        *bool    `json:"success,omitempty"`
	WallMS         int64    `json:"wall_ms,omitempty"`
	Actions        int      `json:"actions,omitempty"`
	CostMicros     int64    `json:"cost_micros,omitempty"`
	InferenceCalls int      `json:"inference_calls,omitempty"`
	InputTokens    int      `json:"input_tokens,omitempty"`
	OutputTokens   int      `json:"output_tokens,omitempty"`
	Note           string   `json:"note,omitempty"`
	Source         string   `json:"source,omitempty"`
	SourceID       string   `json:"source_id,omitempty"`
}

// RouteFeedback is one durable live outcome attached to a persisted route
// decision. Reward is the chosen configuration's normalized selection reward
// in [0,1] and Regret is 1-Reward; gaps compare the chosen configuration with
// the best eligible configuration known for the same benchmark and context.
type RouteFeedback struct {
	ID                 string                `json:"id"`
	DecisionID         string                `json:"decision_id"`
	BenchmarkID        string                `json:"benchmark_id"`
	BenchmarkMetric    Metric                `json:"benchmark_metric"`
	Policy             RoutePolicySpec       `json:"policy"`
	PolicyID           string                `json:"policy_id"`
	TaskSetID          string                `json:"task_set_id,omitempty"`
	Context            map[string]string     `json:"context,omitempty"`
	Constraints        RouteConstraints      `json:"constraints,omitempty"`
	SelectedConfigKey  string                `json:"selected_config_key,omitempty"`
	Selected           *ControllerSpec       `json:"selected_controller,omitempty"`
	ObservedMetric     *float64              `json:"observed_metric,omitempty"`
	Success            bool                  `json:"success"`
	WallMS             int64                 `json:"wall_ms,omitempty"`
	Actions            int                   `json:"actions,omitempty"`
	CostMicros         int64                 `json:"cost_micros,omitempty"`
	InferenceCalls     int                   `json:"inference_calls,omitempty"`
	InputTokens        int                   `json:"input_tokens,omitempty"`
	OutputTokens       int                   `json:"output_tokens,omitempty"`
	MetricGap          *float64              `json:"metric_gap,omitempty"`
	RelativeGap        *float64              `json:"relative_gap,omitempty"`
	Optimal            bool                  `json:"optimal"`
	Reward             float64               `json:"reward"`
	Regret             float64               `json:"regret"`
	BestKnownConfigKey string                `json:"best_known_config_key,omitempty"`
	BestKnownMetric    *float64              `json:"best_known_metric,omitempty"`
	BestKnown          *ConfigRecommendation `json:"best_known,omitempty"`
	ModelVersion       int                   `json:"model_version"`
	Model              *RouterModel          `json:"model,omitempty"`
	RecordedAt         time.Time             `json:"recorded_at"`
	Note               string                `json:"note,omitempty"`
	Source             string                `json:"source,omitempty"`
	SourceID           string                `json:"source_id,omitempty"`
	// Summary is attached to the write response only; it is not persisted
	// inside each feedback row because it is derived from the whole stream.
	Summary *RouteFeedbackSummary `json:"summary,omitempty"`
}

// RouteFeedbackSummary aggregates the adaptive state for one
// (benchmark, policy id, task set) stream. Drift compares mean normalized
// regret over the most recent DriftWindow observations with the preceding
// DriftWindow: positive RegretDrift means recent regret increased.
type RouteFeedbackSummary struct {
	BenchmarkID        string          `json:"benchmark_id"`
	PolicyID           string          `json:"policy_id"`
	Policy             RoutePolicySpec `json:"policy"`
	TaskSetID          string          `json:"task_set_id,omitempty"`
	Observations       int             `json:"observations"`
	Successes          int             `json:"successes"`
	Failures           int             `json:"failures"`
	OptimalSelections  int             `json:"optimal_selections"`
	OptimalRate        *float64        `json:"optimal_rate,omitempty"`
	MeanReward         *float64        `json:"mean_reward,omitempty"`
	CumulativeRegret   float64         `json:"cumulative_regret"`
	MeanRegret         *float64        `json:"mean_regret,omitempty"`
	MeanMetricGap      *float64        `json:"mean_metric_gap,omitempty"`
	MeanRelativeGap    *float64        `json:"mean_relative_gap,omitempty"`
	DriftWindow        int             `json:"drift_window"`
	RecentMeanReward   *float64        `json:"recent_mean_reward,omitempty"`
	PreviousMeanReward *float64        `json:"previous_mean_reward,omitempty"`
	RecentMeanRegret   *float64        `json:"recent_mean_regret,omitempty"`
	PreviousMeanRegret *float64        `json:"previous_mean_regret,omitempty"`
	RegretDrift        *float64        `json:"regret_drift,omitempty"`
	Drift              string          `json:"drift"`
	ModelVersion       int             `json:"model_version"`
	Model              *RouterModel    `json:"model,omitempty"`
	FirstObservedAt    *time.Time      `json:"first_observed_at,omitempty"`
	LastObservedAt     *time.Time      `json:"last_observed_at,omitempty"`
}

// RouteFeedbackFilter scopes feedback list reads.
type RouteFeedbackFilter struct {
	BenchmarkID string
	PolicyID    string
	TaskSetID   string
	Limit       int
}

// RouteFeedbackStateQuery scopes adaptive state summaries and drift windows.
type RouteFeedbackStateQuery struct {
	BenchmarkID string
	PolicyID    string
	TaskSetID   string
	DriftWindow int
}

func signalDrift(recent, previous float64) string {
	const epsilon = 1e-9
	delta := recent - previous
	switch {
	case delta > epsilon:
		return "degrading"
	case delta < -epsilon:
		return "improving"
	default:
		return "stable"
	}
}

func normalizeRouteFeedbackDriftWindow(window int) (int, error) {
	if window == 0 {
		return defaultRouteFeedbackDriftWindow, nil
	}
	if window < 1 || window > maxRouteFeedbackDriftWindow {
		return 0, fmt.Errorf("drift_window must be between 1 and %d", maxRouteFeedbackDriftWindow)
	}
	return window, nil
}

// routeFeedbackExperiment converts one successful measured outcome into the
// same experiment evidence shape the benchmark engine already understands.
// Failures remain in feedback/regret tracking but do not fabricate a metric.
func routeFeedbackExperiment(feedback RouteFeedback, extraContext map[string]string) (Experiment, bool) {
	if !feedback.Success || feedback.ObservedMetric == nil || feedback.Selected == nil {
		return Experiment{}, false
	}
	metric := *feedback.ObservedMetric
	context := copyStringMap(feedback.Context)
	if context == nil {
		context = map[string]string{}
	}
	for key, value := range extraContext {
		if _, exists := context[key]; !exists {
			context[key] = value
		}
	}
	controller := *feedback.Selected
	metricCopy := metric
	arm := ArmState{
		BenchmarkID: feedback.BenchmarkID, Controller: controller, Status: "stopped",
		TrialsRun: 1, ValidTrials: 1, PassedTrials: 1,
		MetricMedian: &metricCopy, SuccessRate: floatPointer(1.0),
		Trials: []TrialResult{{
			Outcome: OutcomePassed, Metric: &metricCopy, Success: true,
			WallMS: feedback.WallMS, Actions: feedback.Actions,
			CostMicros: feedback.CostMicros, InferenceCalls: feedback.InferenceCalls,
			InputTokens: feedback.InputTokens, OutputTokens: feedback.OutputTokens,
		}},
	}
	return Experiment{
		ID: "route-feedback:" + feedback.ID, Status: "completed",
		Context: context, Request: ExperimentRequest{Context: copyStringMap(context)},
		Arms: []ArmState{arm},
	}, true
}

// routeFeedbackExperiments turns successful measured feedback into training
// evidence. When a task set supplies a train selector, live feedback tied to
// that task set is labeled with the missing train selector keys so it joins
// the training split; feedback matching the holdout selector is always
// excluded before this helper is called.
func routeFeedbackExperiments(feedback []RouteFeedback, benchmarkID, taskSetID string, scope routeTrainingScope) []Experiment {
	out := []Experiment{}
	for _, item := range feedback {
		if item.Source == routeFeedbackSourceBenchmarkExperiment {
			continue
		}
		if benchmarkID != "" && item.BenchmarkID != benchmarkID {
			continue
		}
		if taskSetID != "" && item.TaskSetID != "" && item.TaskSetID != taskSetID {
			continue
		}
		if len(scope.holdout) > 0 && contextMatches(item.Context, scope.holdout) {
			continue
		}
		extra := map[string]string{}
		if len(scope.train) > 0 {
			for key, value := range scope.train {
				if _, exists := item.Context[key]; !exists {
					extra[key] = value
				}
			}
		}
		if experiment, ok := routeFeedbackExperiment(item, extra); ok {
			out = append(out, experiment)
		}
	}
	return out
}

// evaluateRouteFeedbackOutcome scores one feedback observation against all
// known benchmark evidence for the decision's context and constraints.
func evaluateRouteFeedbackOutcome(catalog Catalog, experiments []Experiment, existing []RouteFeedback, feedback *RouteFeedback) error {
	if feedback == nil {
		return fmt.Errorf("feedback is required")
	}
	combined := append([]Experiment{}, experiments...)
	combined = append(combined, routeFeedbackExperiments(existing, "", "", routeTrainingScope{})...)
	if feedback.Success && feedback.ObservedMetric != nil {
		if experiment, ok := routeFeedbackExperiment(*feedback, nil); ok {
			combined = append(combined, experiment)
		}
	}
	recs := computeRecommendationsForContext(catalog, combined, feedback.Context)
	rec, ok := recs[feedback.BenchmarkID]
	if !ok {
		// A successful observation is now the only known measurement.
		feedback.Reward = 0
		if feedback.Success {
			feedback.Reward = 1
			feedback.Optimal = true
		}
		feedback.Regret = 1 - feedback.Reward
		return nil
	}
	if best, found := bestEligibleRecommendation(rec, feedback.Constraints); found {
		bestCopy := best
		feedback.BestKnown = &bestCopy
		feedback.BestKnownConfigKey = best.ConfigKey
		if best.MetricMedian != nil {
			metricCopy := *best.MetricMedian
			feedback.BestKnownMetric = &metricCopy
		}
		if !feedback.Success || feedback.ObservedMetric == nil {
			feedback.Reward = 0
			feedback.Regret = 1
			return nil
		}
		if best.ConfigKey == feedback.SelectedConfigKey {
			feedback.Optimal = true
			feedback.Reward = 1
			feedback.Regret = 0
			return nil
		}
		if best.MetricMedian != nil {
			gap, relative := routeMetricGap(*feedback.ObservedMetric, *best.MetricMedian, feedback.BenchmarkMetric.Direction)
			feedback.MetricGap = &gap
			feedback.RelativeGap = relative
			if gap <= 1e-9 {
				feedback.Optimal = true
				feedback.Reward = 1
			} else if relative != nil {
				reward := 1 - *relative
				if reward < 0 {
					reward = 0
				}
				if reward > 1 {
					reward = 1
				}
				feedback.Reward = reward
			}
		}
		feedback.Regret = 1 - feedback.Reward
		return nil
	}
	if !feedback.Success {
		feedback.Reward = 0
	} else {
		feedback.Reward = 1
		feedback.Optimal = true
	}
	feedback.Regret = 1 - feedback.Reward
	return nil
}

func meanPointer(values []float64) *float64 {
	if len(values) == 0 {
		return nil
	}
	var total float64
	for _, value := range values {
		total += value
	}
	mean := total / float64(len(values))
	return &mean
}

func sumPointer(values []float64) float64 {
	var total float64
	for _, value := range values {
		total += value
	}
	return total
}

// summarizeRouteFeedback computes adaptive state across one feedback stream,
// ordered oldest-to-newest for window/drift calculations.
func summarizeRouteFeedback(feedback []RouteFeedback, window int) RouteFeedbackSummary {
	if window <= 0 {
		window = defaultRouteFeedbackDriftWindow
	}
	if window > maxRouteFeedbackDriftWindow {
		window = maxRouteFeedbackDriftWindow
	}
	summary := RouteFeedbackSummary{DriftWindow: window, Drift: "insufficient"}
	if len(feedback) == 0 {
		return summary
	}
	ordered := append([]RouteFeedback(nil), feedback...)
	sort.SliceStable(ordered, func(i, j int) bool {
		if ordered[i].RecordedAt.Equal(ordered[j].RecordedAt) {
			return ordered[i].ID < ordered[j].ID
		}
		return ordered[i].RecordedAt.Before(ordered[j].RecordedAt)
	})
	last := ordered[len(ordered)-1]
	summary.BenchmarkID = last.BenchmarkID
	summary.PolicyID = last.PolicyID
	summary.Policy = last.Policy
	summary.TaskSetID = last.TaskSetID
	summary.Observations = len(ordered)
	summary.Successes = 0
	summary.Failures = 0
	summary.OptimalSelections = 0
	rewards := make([]float64, 0, len(ordered))
	gaps := make([]float64, 0, len(ordered))
	relativeGaps := make([]float64, 0, len(ordered))
	cumulativeRegret := 0.0
	first := ordered[0].RecordedAt
	summary.FirstObservedAt = &first
	lastAt := last.RecordedAt
	summary.LastObservedAt = &lastAt
	for _, item := range ordered {
		if item.Success {
			summary.Successes++
		} else {
			summary.Failures++
		}
		if item.Optimal {
			summary.OptimalSelections++
		}
		rewards = append(rewards, item.Reward)
		cumulativeRegret += item.Regret
		if item.MetricGap != nil {
			gaps = append(gaps, *item.MetricGap)
		}
		if item.RelativeGap != nil {
			relativeGaps = append(relativeGaps, *item.RelativeGap)
		}
		if item.ModelVersion > summary.ModelVersion {
			summary.ModelVersion = item.ModelVersion
		}
		if item.Model != nil {
			summary.Model = item.Model
		}
	}
	summary.CumulativeRegret = cumulativeRegret
	summary.OptimalRate = floatPointer(float64(summary.OptimalSelections) / float64(summary.Observations))
	summary.MeanReward = meanPointer(rewards)
	summary.MeanRegret = floatPointer(cumulativeRegret / float64(summary.Observations))
	summary.MeanMetricGap = meanPointer(gaps)
	summary.MeanRelativeGap = meanPointer(relativeGaps)
	if len(ordered) >= 2*window {
		recent := ordered[len(ordered)-window:]
		previous := ordered[len(ordered)-2*window : len(ordered)-window]
		recentRewards := make([]float64, 0, window)
		previousRewards := make([]float64, 0, window)
		recentRegrets := make([]float64, 0, window)
		previousRegrets := make([]float64, 0, window)
		for _, item := range recent {
			recentRewards = append(recentRewards, item.Reward)
			recentRegrets = append(recentRegrets, item.Regret)
		}
		for _, item := range previous {
			previousRewards = append(previousRewards, item.Reward)
			previousRegrets = append(previousRegrets, item.Regret)
		}
		summary.RecentMeanReward = meanPointer(recentRewards)
		summary.PreviousMeanReward = meanPointer(previousRewards)
		summary.RecentMeanRegret = meanPointer(recentRegrets)
		summary.PreviousMeanRegret = meanPointer(previousRegrets)
		if summary.RecentMeanRegret != nil && summary.PreviousMeanRegret != nil {
			delta := *summary.RecentMeanRegret - *summary.PreviousMeanRegret
			summary.RegretDrift = &delta
			summary.Drift = signalDrift(*summary.RecentMeanRegret, *summary.PreviousMeanRegret)
		}
	}
	return summary
}

func validateRouteFeedbackRequest(request RouteFeedbackRequest) (success bool, metric *float64, err error) {
	if strings.TrimSpace(request.DecisionID) == "" {
		return false, nil, fmt.Errorf("decision_id is required")
	}
	if request.WallMS < 0 || request.CostMicros < 0 {
		return false, nil, fmt.Errorf("wall_ms and cost_micros must be non-negative")
	}
	if request.Actions < 0 || request.InferenceCalls < 0 || request.InputTokens < 0 || request.OutputTokens < 0 {
		return false, nil, fmt.Errorf("outcome counters must be non-negative")
	}
	if len(request.Note) > maxRouteFeedbackNoteLength {
		return false, nil, fmt.Errorf("note exceeds %d bytes", maxRouteFeedbackNoteLength)
	}
	if len(strings.TrimSpace(request.Source)) > 64 || len(strings.TrimSpace(request.SourceID)) > 256 {
		return false, nil, fmt.Errorf("source must be at most 64 bytes and source_id at most 256 bytes")
	}
	if request.Metric != nil {
		if math.IsNaN(*request.Metric) || math.IsInf(*request.Metric, 0) {
			return false, nil, fmt.Errorf("metric must be a finite number")
		}
	}
	success = request.Metric != nil
	if request.Success != nil {
		success = *request.Success
	}
	if success && request.Metric == nil {
		return false, nil, fmt.Errorf("metric is required when success is true")
	}
	if !success && request.Metric == nil && request.Success == nil {
		return false, nil, fmt.Errorf("metric or success is required")
	}
	if request.Metric != nil {
		copy := *request.Metric
		metric = &copy
	}
	return success, metric, nil
}

func floatPointer(value float64) *float64 { return &value }
