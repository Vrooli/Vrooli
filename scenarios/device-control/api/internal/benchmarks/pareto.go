package benchmarks

import (
	"math"
	"sort"
)

// ParetoPoint is one measured arm projected onto the experiment's
// multi-objective axes. Primary metric direction follows the benchmark; a
// resource totals remain available for budget accounting. Objective values
// use per-attempt means so early stopping cannot make an arm look cheaper.
type ParetoPoint struct {
	ArmKey           string             `json:"arm"`
	ControllerID     string             `json:"controller_id"`
	TrialsRun        int                `json:"trials_run"`
	Metric           *float64           `json:"metric,omitempty"`
	SuccessRate      *float64           `json:"success_rate,omitempty"`
	WallMS           int64              `json:"wall_ms"`
	Actions          int64              `json:"actions"`
	CostMicros       int64              `json:"cost_micros"`
	ActionsPerSecond *float64           `json:"actions_per_second,omitempty"`
	Objectives       map[string]float64 `json:"objectives"`
}

func computeFrontier(groups map[string][]*ArmState, benchmarks map[string]Benchmark) map[string][]ParetoPoint {
	frontier := map[string][]ParetoPoint{}
	for benchmarkID, group := range groups {
		item := benchmarks[benchmarkID]
		points := make([]ParetoPoint, 0, len(group))
		for _, arm := range group {
			if arm.TrialsRun <= 0 || arm.ValidTrials == 0 || arm.MetricMedian == nil {
				continue
			}
			attempts := float64(arm.TrialsRun)
			objectives := map[string]float64{
				"metric":      *arm.MetricMedian,
				"wall_ms":     float64(arm.WallMS) / attempts,
				"cost_micros": float64(arm.CostMicros) / attempts,
				"actions":     float64(arm.Actions) / attempts,
			}
			if arm.SuccessRate != nil {
				objectives["success_rate"] = *arm.SuccessRate
			} else {
				objectives["success_rate"] = 0
			}
			points = append(points, ParetoPoint{
				ArmKey: arm.Key(), ControllerID: arm.Controller.EffectiveID(),
				TrialsRun: arm.TrialsRun, Metric: arm.MetricMedian, SuccessRate: arm.SuccessRate,
				WallMS: arm.WallMS, Actions: arm.Actions, CostMicros: arm.CostMicros,
				ActionsPerSecond: arm.ActionsPerSecond, Objectives: objectives,
			})
		}
		dirs := map[string]string{
			"metric":       item.Metric.Direction,
			"success_rate": DirectionHigher,
			"wall_ms":      DirectionLower,
			"cost_micros":  DirectionLower,
			"actions":      DirectionLower,
		}
		front := make([]ParetoPoint, 0, len(points))
		for i, candidate := range points {
			dominated := false
			for j, other := range points {
				if i == j {
					continue
				}
				if paretoDominates(other, candidate, dirs) {
					dominated = true
					break
				}
			}
			if !dominated {
				front = append(front, candidate)
			}
		}
		sort.SliceStable(front, func(i, j int) bool {
			left, right := front[i], front[j]
			if left.Metric == nil || right.Metric == nil {
				return left.Metric != nil
			}
			if *left.Metric == *right.Metric {
				return left.ControllerID < right.ControllerID
			}
			return better(*left.Metric, *right.Metric, item.Metric.Direction)
		})
		if len(front) > 0 {
			frontier[benchmarkID] = front
		}
	}
	return frontier
}

func paretoDominates(a, b ParetoPoint, directions map[string]string) bool {
	strict := false
	for name, aVal := range a.Objectives {
		bVal, ok := b.Objectives[name]
		if !ok {
			continue
		}
		if aVal < bVal-1e-12 || aVal > bVal+1e-12 {
			if math.IsNaN(aVal) || math.IsNaN(bVal) {
				return false
			}
		}
		if directions[name] == DirectionLower {
			if aVal > bVal+1e-12 {
				return false
			}
			if aVal < bVal-1e-12 {
				strict = true
			}
		} else {
			if aVal < bVal-1e-12 {
				return false
			}
			if aVal > bVal+1e-12 {
				strict = true
			}
		}
	}
	return strict
}
