package deploymentmetrics

import (
	"context"
	"time"

	"scenario-to-cloud/domain"
)

// Stats is the average / min / max / count of one duration series (ms). AvgMs,
// MinMs and MaxMs are nil when the series is empty — an empty window has no
// average, which is different from an average of zero.
type Stats struct {
	Count int      `json:"count"`
	AvgMs *float64 `json:"avg_ms,omitempty"`
	MinMs *int64   `json:"min_ms,omitempty"`
	MaxMs *int64   `json:"max_ms,omitempty"`
}

// Empty reports whether the series had no observations.
func (s Stats) Empty() bool { return s.Count == 0 }

// Summary is the answer to "what are the deployment time and downtime
// statistics for this window". Downtime aggregates only measured windows;
// DowntimeUnknownCount records the runs whose downtime is genuinely unknown so
// an unknown is never folded into the average as a zero.
type Summary struct {
	WindowFrom  time.Time `json:"window_from"`
	WindowTo    time.Time `json:"window_to"`
	Environment string    `json:"environment,omitempty"`
	ScenarioID  string    `json:"scenario_id,omitempty"`
	// RunCount is the number of terminal deployment operations in the window.
	RunCount             int   `json:"run_count"`
	Duration             Stats `json:"duration"`
	Downtime             Stats `json:"downtime"`
	DowntimeUnknownCount int   `json:"downtime_unknown_count"`
}

// Window is the parameter set the measures resolve to a concrete query: an
// explicit [From, To) range plus optional identity filters.
type Window struct {
	From        time.Time
	To          time.Time
	Environment string
	ScenarioID  string
}

// RowSource lists the durable terminal operations whose completion falls in
// [from, to). The persistence repository satisfies it.
type RowSource interface {
	ListTerminalOperationRuns(ctx context.Context, from, to time.Time) ([]domain.OperationRunRow, error)
}

// Query folds every terminal operation in the window into a Summary. Identity
// filters (environment, scenario) are applied here, over the joined deployment
// facets, so one durable read serves every filter combination.
func Query(ctx context.Context, src RowSource, w Window) (Summary, error) {
	out := Summary{WindowFrom: w.From, WindowTo: w.To, Environment: w.Environment, ScenarioID: w.ScenarioID}
	if src == nil {
		return out, nil
	}
	rows, err := src.ListTerminalOperationRuns(ctx, w.From, w.To)
	if err != nil {
		return Summary{}, err
	}
	timings := make([]Timing, 0, len(rows))
	for _, row := range rows {
		if w.Environment != "" && row.Environment != w.Environment {
			continue
		}
		if w.ScenarioID != "" && row.ScenarioID != w.ScenarioID {
			continue
		}
		timings = append(timings, Derive(row.Operation))
	}
	out.RunCount = len(timings)
	out.Duration = SummarizeDuration(timings)
	out.Downtime = SummarizeDowntime(timings)
	for _, t := range timings {
		if !t.Downtime.Measured {
			out.DowntimeUnknownCount++
		}
	}
	return out, nil
}

// SummarizeDuration aggregates the total deployment time across runs.
func SummarizeDuration(timings []Timing) Stats {
	values := make([]int64, 0, len(timings))
	for _, t := range timings {
		if t.DurationMs != nil {
			values = append(values, *t.DurationMs)
		}
	}
	return stats(values)
}

// SummarizeDowntime aggregates only the *measured* downtime windows. Runs whose
// downtime is unknown contribute nothing (they are counted separately by the
// caller), so an unknown never pulls the average toward zero.
func SummarizeDowntime(timings []Timing) Stats {
	values := make([]int64, 0, len(timings))
	for _, t := range timings {
		if t.Downtime.Measured && t.Downtime.Ms != nil {
			values = append(values, *t.Downtime.Ms)
		}
	}
	return stats(values)
}

// stats computes count/avg/min/max over a series of millisecond values.
func stats(values []int64) Stats {
	s := Stats{Count: len(values)}
	if len(values) == 0 {
		return s
	}
	var sum int64
	min, max := values[0], values[0]
	for _, v := range values {
		sum += v
		if v < min {
			min = v
		}
		if v > max {
			max = v
		}
	}
	avg := float64(sum) / float64(len(values))
	s.AvgMs = &avg
	s.MinMs = &min
	s.MaxMs = &max
	return s
}
