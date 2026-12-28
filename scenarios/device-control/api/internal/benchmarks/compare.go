package benchmarks

import (
	"context"
	"errors"
	"math"
	"sort"
	"time"
)

const (
	CompareImproved     = "improved"
	CompareRegressed    = "regressed"
	CompareMixed        = "mixed"
	CompareUnchanged    = "unchanged"
	CompareIncomparable = "incomparable"
	CompareAdded        = "added"
	CompareRemoved      = "removed"
	CompareChanged      = "changed"
)

var (
	ErrExperimentNotFound = errors.New("benchmark experiment not found")
	ErrBaselineNotFound   = errors.New("baseline benchmark experiment not found")
)

// ComparisonDelta is one candidate-minus-baseline numeric comparison. Delta is
// always candidate - baseline; Improvement applies the metric's declared
// direction and the caller's relative tolerance.
type ComparisonDelta struct {
	Baseline      *float64 `json:"baseline,omitempty"`
	Candidate     *float64 `json:"candidate,omitempty"`
	Delta         *float64 `json:"delta,omitempty"`
	RelativeDelta *float64 `json:"relative_delta,omitempty"`
	Improvement   *bool    `json:"improvement,omitempty"`
}

// MetricComparison is the primary benchmark metric comparison with its
// declared direction and unit.
type MetricComparison struct {
	Name      string `json:"name"`
	Unit      string `json:"unit,omitempty"`
	Direction string `json:"direction"`
	ComparisonDelta
}

// ArmSnapshot is a compact projection of one measured arm for comparison.
type ArmSnapshot struct {
	Status            string   `json:"status"`
	StopReason        string   `json:"stop_reason,omitempty"`
	ConfigKey         string   `json:"config_key"`
	TrialsRun         int      `json:"trials_run"`
	ValidTrials       int      `json:"valid_trials"`
	PassedTrials      int      `json:"passed_trials"`
	SuccessRate       *float64 `json:"success_rate,omitempty"`
	MetricMedian      *float64 `json:"metric_median,omitempty"`
	MetricP95         *float64 `json:"metric_p95,omitempty"`
	BestMetric        *float64 `json:"best_metric,omitempty"`
	AvgWallMS         float64  `json:"avg_wall_ms"`
	ActionsPerSecond  *float64 `json:"actions_per_second,omitempty"`
	AvgCostMicros     float64  `json:"avg_cost_micros"`
	AvgInferenceCalls float64  `json:"avg_inference_calls"`
}

// ArmComparison compares one benchmark/controller arm between baseline and
// candidate. A missing side is reported as added or removed rather than
// dropped, so arm matrix drift is visible.
type ArmComparison struct {
	BenchmarkID    string            `json:"benchmark_id"`
	ControllerID   string            `json:"controller_id"`
	Key            string            `json:"key"`
	ConfigChanged  bool              `json:"config_changed,omitempty"`
	Baseline       *ArmSnapshot      `json:"baseline,omitempty"`
	Candidate      *ArmSnapshot      `json:"candidate,omitempty"`
	Metric         *MetricComparison `json:"metric,omitempty"`
	SuccessRate    *ComparisonDelta  `json:"success_rate,omitempty"`
	AvgWallMS      *ComparisonDelta  `json:"avg_wall_ms,omitempty"`
	ActionsPerSec  *ComparisonDelta  `json:"actions_per_second,omitempty"`
	AvgCostMicros  *ComparisonDelta  `json:"avg_cost_micros,omitempty"`
	InferenceCalls *ComparisonDelta  `json:"avg_inference_calls,omitempty"`
	Classification string            `json:"classification"`
	Improvements   []string          `json:"improvements,omitempty"`
	Regressions    []string          `json:"regressions,omitempty"`
}

// ExperimentReference identifies one side of a comparison without repeating
// every trial result.
type ExperimentReference struct {
	ID         string            `json:"id"`
	Status     string            `json:"status"`
	Context    map[string]string `json:"context,omitempty"`
	StartedAt  time.Time         `json:"started_at"`
	FinishedAt *time.Time        `json:"finished_at,omitempty"`
}

// ComparisonSummary counts arm classifications for quick gating.
type ComparisonSummary struct {
	Improved     int `json:"improved"`
	Regressed    int `json:"regressed"`
	Mixed        int `json:"mixed"`
	Unchanged    int `json:"unchanged"`
	Incomparable int `json:"incomparable"`
	Added        int `json:"added"`
	Removed      int `json:"removed"`
}

// ExperimentComparison is the regression report between a candidate experiment
// and a baseline experiment. Verdict is regressed when any arm regressed or is
// mixed, improved when all changes are improvements, and changed when only
// arms were added or removed.
type ExperimentComparison struct {
	Candidate    ExperimentReference `json:"candidate"`
	Baseline     ExperimentReference `json:"baseline"`
	BaselineAuto bool                `json:"baseline_auto,omitempty"`
	Tolerance    float64             `json:"tolerance"`
	Verdict      string              `json:"verdict"`
	Summary      ComparisonSummary   `json:"summary"`
	Arms         []ArmComparison     `json:"arms"`
}

// CompareExperiments compares a candidate experiment with an explicit baseline
// or, when baselineID is empty, with the most recent older experiment that has
// the same benchmark/controller/context signature. tolerance is a relative
// fraction in [0, 1]; changes within tolerance are reported as unchanged.
func (s *Service) CompareExperiments(ctx context.Context, candidateID, baselineID string, tolerance float64) (ExperimentComparison, error) {
	if tolerance < 0 || tolerance > 1 || math.IsNaN(tolerance) {
		return ExperimentComparison{}, errors.New("comparison tolerance must be between 0 and 1")
	}
	candidate, found, err := s.GetExperiment(ctx, candidateID)
	if err != nil {
		return ExperimentComparison{}, err
	}
	if !found {
		return ExperimentComparison{}, ErrExperimentNotFound
	}
	auto := false
	if baselineID == "" {
		baselineID, err = s.findAutoBaseline(ctx, candidate)
		if err != nil {
			return ExperimentComparison{}, err
		}
		auto = true
	}
	baseline, found, err := s.GetExperiment(ctx, baselineID)
	if err != nil {
		return ExperimentComparison{}, err
	}
	if !found {
		return ExperimentComparison{}, ErrBaselineNotFound
	}
	if baseline.Status == "running" {
		return ExperimentComparison{}, errors.New("baseline experiment is still running")
	}
	return compareExperiments(s.Catalog, baseline, candidate, baselineID, auto, tolerance), nil
}

func (s *Service) findAutoBaseline(ctx context.Context, candidate Experiment) (string, error) {
	experiments, err := s.listAllExperiments(ctx)
	if err != nil {
		return "", err
	}
	signature := experimentSignature(candidate)
	for _, item := range experiments {
		if item.ID == candidate.ID {
			continue
		}
		if item.Status == "running" {
			continue
		}
		// Only an experiment started before the candidate is a baseline; a
		// newer matching run must never be compared backwards as the baseline.
		if !candidate.StartedAt.IsZero() {
			if item.StartedAt.IsZero() || !item.StartedAt.Before(candidate.StartedAt) {
				continue
			}
		}
		if experimentSignature(item) != signature {
			continue
		}
		return item.ID, nil
	}
	return "", ErrBaselineNotFound
}

// experimentSignature identifies repeated runs of the same benchmark,
// controller ids and context. Controller options may differ (that is exactly
// what a regression run often changes), so configKey is intentionally absent.
func experimentSignature(exp Experiment) string {
	benchmarks := append([]string(nil), exp.Request.Benchmarks...)
	controllers := make([]string, 0, len(exp.Request.Controllers))
	for _, controller := range exp.Request.Controllers {
		controllers = append(controllers, controller.EffectiveID())
	}
	if len(benchmarks) == 0 || len(controllers) == 0 {
		benchmarkSet := map[string]bool{}
		controllerSet := map[string]bool{}
		for _, arm := range exp.Arms {
			benchmarkSet[arm.BenchmarkID] = true
			controllerSet[arm.Controller.EffectiveID()] = true
		}
		if len(benchmarks) == 0 {
			for id := range benchmarkSet {
				benchmarks = append(benchmarks, id)
			}
		}
		if len(controllers) == 0 {
			for id := range controllerSet {
				controllers = append(controllers, id)
			}
		}
	}
	sort.Strings(benchmarks)
	sort.Strings(controllers)
	scope := exp.Context
	if len(scope) == 0 {
		scope = exp.Request.Context
	}
	keys := make([]string, 0, len(scope))
	for key := range scope {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	var out string
	for _, benchmark := range benchmarks {
		out += "b:" + benchmark + ";"
	}
	for _, controller := range controllers {
		out += "c:" + controller + ";"
	}
	for _, key := range keys {
		out += "k:" + key + "=" + scope[key] + ";"
	}
	return out
}

func compareExperiments(catalog Catalog, baseline, candidate Experiment, baselineID string, auto bool, tolerance float64) ExperimentComparison {
	comparison := ExperimentComparison{
		Candidate:    experimentReference(candidate),
		Baseline:     experimentReference(baseline),
		BaselineAuto: auto,
		Tolerance:    tolerance,
	}
	if baseline.ID == "" {
		comparison.Baseline.ID = baselineID
	}
	type pair struct {
		baseline  *ArmState
		candidate *ArmState
	}
	arms := map[string]*pair{}
	add := func(arm *ArmState, candidateSide bool) {
		key := arm.BenchmarkID + "/" + arm.Controller.EffectiveID()
		entry := arms[key]
		if entry == nil {
			entry = &pair{}
			arms[key] = entry
		}
		if candidateSide {
			entry.candidate = arm
		} else {
			entry.baseline = arm
		}
	}
	for i := range baseline.Arms {
		add(&baseline.Arms[i], false)
	}
	for i := range candidate.Arms {
		add(&candidate.Arms[i], true)
	}
	keys := make([]string, 0, len(arms))
	for key := range arms {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		entry := arms[key]
		arm := compareArm(catalog, entry.baseline, entry.candidate, tolerance)
		comparison.Arms = append(comparison.Arms, arm)
		switch arm.Classification {
		case CompareImproved:
			comparison.Summary.Improved++
		case CompareRegressed:
			comparison.Summary.Regressed++
		case CompareMixed:
			comparison.Summary.Mixed++
		case CompareUnchanged:
			comparison.Summary.Unchanged++
		case CompareIncomparable:
			comparison.Summary.Incomparable++
		case CompareAdded:
			comparison.Summary.Added++
		case CompareRemoved:
			comparison.Summary.Removed++
		}
	}
	switch {
	case comparison.Summary.Regressed > 0 || comparison.Summary.Mixed > 0:
		if comparison.Summary.Improved > 0 || (comparison.Summary.Regressed > 0 && comparison.Summary.Mixed > 0) {
			comparison.Verdict = CompareMixed
		} else {
			comparison.Verdict = CompareRegressed
		}
	case comparison.Summary.Improved > 0:
		comparison.Verdict = CompareImproved
	case comparison.Summary.Added > 0 || comparison.Summary.Removed > 0:
		comparison.Verdict = CompareChanged
	case len(comparison.Arms) == 0:
		comparison.Verdict = CompareIncomparable
	default:
		comparison.Verdict = CompareUnchanged
	}
	return comparison
}

func experimentReference(exp Experiment) ExperimentReference {
	ref := ExperimentReference{ID: exp.ID, Status: exp.Status, StartedAt: exp.StartedAt, FinishedAt: exp.FinishedAt}
	scope := exp.Context
	if len(scope) == 0 {
		scope = exp.Request.Context
	}
	ref.Context = copyStringMap(scope)
	return ref
}

func snapshotArm(arm *ArmState) *ArmSnapshot {
	if arm == nil {
		return nil
	}
	attempts := arm.TrialsRun
	if attempts < 1 {
		attempts = 1
	}
	return &ArmSnapshot{
		Status: arm.Status, StopReason: arm.StopReason, ConfigKey: configKey(arm.Controller),
		TrialsRun: arm.TrialsRun, ValidTrials: arm.ValidTrials, PassedTrials: arm.PassedTrials,
		SuccessRate: arm.SuccessRate, MetricMedian: arm.MetricMedian, MetricP95: arm.MetricP95,
		BestMetric: arm.BestMetric, ActionsPerSecond: arm.ActionsPerSecond,
		AvgWallMS:         float64(arm.WallMS) / float64(attempts),
		AvgCostMicros:     float64(arm.CostMicros) / float64(attempts),
		AvgInferenceCalls: float64(arm.InferenceCalls) / float64(attempts),
	}
}

func compareArm(catalog Catalog, baseline, candidate *ArmState, tolerance float64) ArmComparison {
	var controller ControllerSpec
	var benchmarkID string
	switch {
	case candidate != nil:
		controller, benchmarkID = candidate.Controller, candidate.BenchmarkID
	case baseline != nil:
		controller, benchmarkID = baseline.Controller, baseline.BenchmarkID
	}
	comparison := ArmComparison{
		BenchmarkID: benchmarkID, ControllerID: controller.EffectiveID(),
		Key:      benchmarkID + "/" + controller.EffectiveID(),
		Baseline: snapshotArm(baseline), Candidate: snapshotArm(candidate),
	}
	if baseline != nil && candidate != nil && comparison.Baseline.ConfigKey != comparison.Candidate.ConfigKey {
		comparison.ConfigChanged = true
	}
	if baseline == nil {
		comparison.Classification = CompareAdded
		return comparison
	}
	if candidate == nil {
		comparison.Classification = CompareRemoved
		return comparison
	}
	item, _ := catalog.Benchmark(benchmarkID)
	if baseline.MetricMedian != nil || candidate.MetricMedian != nil {
		metric := compareDirection(baseline.MetricMedian, candidate.MetricMedian, item.Metric.Direction, tolerance)
		comparison.Metric = &MetricComparison{
			Name: item.Metric.Name, Unit: item.Metric.Unit, Direction: item.Metric.Direction,
			ComparisonDelta: metric,
		}
		comparison.recordMetricChange("metric", baseline.MetricMedian != nil, candidate.MetricMedian != nil, metric.Improvement)
	}
	if baseline.SuccessRate != nil || candidate.SuccessRate != nil {
		delta := compareDirection(baseline.SuccessRate, candidate.SuccessRate, DirectionHigher, tolerance)
		comparison.SuccessRate = &delta
		comparison.recordMetricChange("success_rate", baseline.SuccessRate != nil, candidate.SuccessRate != nil, delta.Improvement)
	}
	baseWall, candWall := 0.0, 0.0
	if baseline.TrialsRun > 0 {
		baseWall = float64(baseline.WallMS) / float64(baseline.TrialsRun)
	}
	if candidate.TrialsRun > 0 {
		candWall = float64(candidate.WallMS) / float64(candidate.TrialsRun)
	}
	if baseline.TrialsRun > 0 && candidate.TrialsRun > 0 {
		delta := compareNumeric(baseWall, candWall, DirectionLower, tolerance)
		comparison.AvgWallMS = &delta
		comparison.recordEfficiency("wall_ms", delta.Improvement)
		baseCost := float64(baseline.CostMicros) / float64(baseline.TrialsRun)
		candCost := float64(candidate.CostMicros) / float64(candidate.TrialsRun)
		cost := compareNumeric(baseCost, candCost, DirectionLower, tolerance)
		comparison.AvgCostMicros = &cost
		comparison.recordEfficiency("cost_micros", cost.Improvement)
		baseInference := float64(baseline.InferenceCalls) / float64(baseline.TrialsRun)
		candInference := float64(candidate.InferenceCalls) / float64(candidate.TrialsRun)
		inference := compareNumeric(baseInference, candInference, DirectionLower, tolerance)
		comparison.InferenceCalls = &inference
		comparison.recordEfficiency("inference_calls", inference.Improvement)
	}
	if baseline.ActionsPerSecond != nil || candidate.ActionsPerSecond != nil {
		delta := compareDirection(baseline.ActionsPerSecond, candidate.ActionsPerSecond, DirectionHigher, tolerance)
		comparison.ActionsPerSec = &delta
		comparison.recordEfficiency("actions_per_second", delta.Improvement)
	}
	switch {
	case len(comparison.Regressions) > 0 && len(comparison.Improvements) > 0:
		comparison.Classification = CompareMixed
	case len(comparison.Regressions) > 0:
		comparison.Classification = CompareRegressed
	case len(comparison.Improvements) > 0:
		comparison.Classification = CompareImproved
	case comparison.Metric == nil && comparison.SuccessRate == nil:
		comparison.Classification = CompareIncomparable
	default:
		comparison.Classification = CompareUnchanged
	}
	return comparison
}

func (a *ArmComparison) recordMetricChange(name string, baselinePresent, candidatePresent bool, improvement *bool) {
	if !baselinePresent && candidatePresent {
		a.Improvements = append(a.Improvements, name)
		return
	}
	if baselinePresent && !candidatePresent {
		a.Regressions = append(a.Regressions, name+"_missing")
		return
	}
	if improvement == nil {
		return
	}
	if *improvement {
		a.Improvements = append(a.Improvements, name)
	} else if a.changed(name) {
		a.Regressions = append(a.Regressions, name)
	}
}

func (a *ArmComparison) recordEfficiency(name string, improvement *bool) {
	if improvement == nil {
		return
	}
	if *improvement {
		a.Improvements = append(a.Improvements, name)
	} else if a.changed(name) {
		a.Regressions = append(a.Regressions, name)
	}
}

// changed reports whether a metric was numerically different (Improvement is
// nil only when the delta was within tolerance or missing).
func (a *ArmComparison) changed(name string) bool {
	var delta *ComparisonDelta
	switch name {
	case "metric":
		if a.Metric != nil {
			delta = &a.Metric.ComparisonDelta
		}
	case "success_rate":
		delta = a.SuccessRate
	case "wall_ms":
		delta = a.AvgWallMS
	case "actions_per_second":
		delta = a.ActionsPerSec
	case "cost_micros":
		delta = a.AvgCostMicros
	case "inference_calls":
		delta = a.InferenceCalls
	}
	return delta != nil && delta.Improvement != nil
}

func compareDirection(baseline, candidate *float64, direction string, tolerance float64) ComparisonDelta {
	if baseline == nil || candidate == nil {
		return ComparisonDelta{Baseline: baseline, Candidate: candidate}
	}
	return compareNumeric(*baseline, *candidate, direction, tolerance)
}

func compareNumeric(baseline, candidate float64, direction string, tolerance float64) ComparisonDelta {
	delta := candidate - baseline
	out := ComparisonDelta{Baseline: &baseline, Candidate: &candidate, Delta: &delta}
	if baseline != 0 {
		relative := delta / math.Abs(baseline)
		out.RelativeDelta = &relative
	}
	threshold := tolerance * math.Abs(baseline)
	if baseline == 0 {
		threshold = tolerance
	}
	if math.Abs(delta) <= threshold {
		return out
	}
	improved := delta > 0
	if direction == DirectionLower {
		improved = delta < 0
	}
	out.Improvement = &improved
	return out
}
