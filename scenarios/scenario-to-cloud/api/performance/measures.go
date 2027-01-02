// Package performance serves the scenario-to-cloud deployment performance
// measures: total deployment time and total downtime, answerable as declared,
// typed, parameterized Measures (docs/concepts/MEASURES.md).
//
// One query path backs both surfaces: the Connect RPCs
// (DeploymentsService.SummarizeDeploymentDuration/Downtime/Performance) and the
// measures-go serve registry mounted at /measures call Summarize over the same
// durable row source, so a Measure answer and its equivalent RPC can never
// disagree.
package performance

import (
	"context"
	"fmt"
	"strconv"
	"time"

	measures "github.com/vrooli/measures-go"
	measuresv1 "github.com/vrooli/vrooli/packages/proto/gen/go/measures/v1"

	deploymentsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-to-cloud/v1/deployments"

	"scenario-to-cloud/deploymentmetrics"
)

// Measure ids. They must equal "<domain>.<command>" of the manifest measure
// blocks (domain `deployment`, group `performance`), which is also the name the
// measures-health behavioral probe executes by.
const (
	DurationMeasure = "deployment.duration"
	DowntimeMeasure = "deployment.downtime"
	SummaryMeasure  = "deployment.summary"
)

// UnknownValue is the honest answer when a window has no observations. It is a
// non-empty scalar (so a probe can distinguish a live endpoint from a hollow
// one) that says "not measured" rather than "zero".
const UnknownValue = "unknown"

// Summarize resolves the window/filters into a concrete query and folds the
// durable terminal operations into a Summary. It is the single compute path
// shared by the RPCs and the Measures.
func Summarize(ctx context.Context, src deploymentmetrics.RowSource, w deploymentmetrics.Window) (deploymentmetrics.Summary, error) {
	return deploymentmetrics.Query(ctx, src, w)
}

// WindowFromToken resolves a canonical time-window token (the measure param's
// wire form) to a concrete [from, to) range. The resolution is deterministic
// and timezone-explicit (UTC); an unknown token defaults to this_month, the
// measure's declared default.
func WindowFromToken(token string, environment, scenarioID string, now time.Time) (deploymentmetrics.Window, error) {
	tw := measures.TimeWindowToken(token)
	if tw == "" {
		tw = measures.TokenThisMonth
	}
	rng, err := measures.ResolveToken(tw, now.UTC(), time.UTC)
	if err != nil {
		return deploymentmetrics.Window{}, err
	}
	return deploymentmetrics.Window{From: rng.From, To: rng.To, Environment: environment, ScenarioID: scenarioID}, nil
}

// WindowFromProto resolves a proto TimeWindow (the RPC param) to a concrete
// range, defaulting to this_month when unset.
func WindowFromProto(tw *measuresv1.TimeWindow, environment, scenarioID string, now time.Time) (deploymentmetrics.Window, error) {
	if tw == nil || tw.GetWindow() == nil {
		return WindowFromToken("", environment, scenarioID, now)
	}
	rng, err := measures.ResolveTimeWindow(tw, now.UTC(), time.UTC)
	if err != nil {
		return deploymentmetrics.Window{}, err
	}
	return deploymentmetrics.Window{From: rng.From, To: rng.To, Environment: environment, ScenarioID: scenarioID}, nil
}

// ProtoSummary maps a computed Summary onto its proto wire shape.
func ProtoSummary(s deploymentmetrics.Summary) *deploymentsv1.DeploymentPerformanceSummary {
	return &deploymentsv1.DeploymentPerformanceSummary{
		SchemaVersion:        "1",
		WindowFrom:           s.WindowFrom.UTC().Format(time.RFC3339Nano),
		WindowTo:             s.WindowTo.UTC().Format(time.RFC3339Nano),
		RunCount:             int32(s.RunCount),
		Duration:             protoStats(s.Duration),
		Downtime:             protoStats(s.Downtime),
		DowntimeUnknownCount: int32(s.DowntimeUnknownCount),
	}
}

func protoStats(s deploymentmetrics.Stats) *deploymentsv1.DeploymentDurationStats {
	out := &deploymentsv1.DeploymentDurationStats{Count: int32(s.Count)}
	if s.AvgMs != nil {
		out.AvgMs = *s.AvgMs
	}
	if s.MinMs != nil {
		out.MinMs = *s.MinMs
	}
	if s.MaxMs != nil {
		out.MaxMs = *s.MaxMs
	}
	return out
}

// DurationAnswer formats the average total deployment time as the scalar answer
// of the deployment.duration measure.
func DurationAnswer(s deploymentmetrics.Summary) string {
	if s.Duration.Empty() || s.Duration.AvgMs == nil {
		return UnknownValue
	}
	return formatMs(*s.Duration.AvgMs)
}

// DowntimeAnswer formats the average measured downtime as the scalar answer of
// the deployment.downtime measure. An empty series is "unknown", never "0".
func DowntimeAnswer(s deploymentmetrics.Summary) string {
	if s.Downtime.Empty() || s.Downtime.AvgMs == nil {
		return UnknownValue
	}
	return formatMs(*s.Downtime.AvgMs)
}

// SummaryRows renders the deployment.summary table: one row per statistic, so
// average/min/max/count for both metrics are individually addressable.
func SummaryRows(s deploymentmetrics.Summary) []map[string]string {
	row := func(statistic, value string) map[string]string {
		return map[string]string{"statistic": statistic, "value": value}
	}
	return []map[string]string{
		row("run_count", strconv.Itoa(s.RunCount)),
		row("duration_count", strconv.Itoa(s.Duration.Count)),
		row("duration_avg_ms", statValue(s.Duration.AvgMs)),
		row("duration_min_ms", intValue(s.Duration.MinMs)),
		row("duration_max_ms", intValue(s.Duration.MaxMs)),
		row("downtime_count", strconv.Itoa(s.Downtime.Count)),
		row("downtime_avg_ms", statValue(s.Downtime.AvgMs)),
		row("downtime_min_ms", intValue(s.Downtime.MinMs)),
		row("downtime_max_ms", intValue(s.Downtime.MaxMs)),
		row("downtime_unknown_count", strconv.Itoa(s.DowntimeUnknownCount)),
	}
}

// Provenance renders the auditable query description every measure answer must
// carry.
func Provenance(s deploymentmetrics.Summary) string {
	return fmt.Sprintf(
		"terminal cloud_operations joined deployments; terminal_at in [%s,%s) environment=%q scenario_id=%q",
		s.WindowFrom.UTC().Format(time.RFC3339), s.WindowTo.UTC().Format(time.RFC3339), s.Environment, s.ScenarioID,
	)
}

func formatMs(v float64) string {
	if v == float64(int64(v)) {
		return strconv.FormatInt(int64(v), 10)
	}
	return strconv.FormatFloat(v, 'f', 1, 64)
}

func statValue(v *float64) string {
	if v == nil {
		return UnknownValue
	}
	return formatMs(*v)
}

func intValue(v *int64) string {
	if v == nil {
		return UnknownValue
	}
	return strconv.FormatInt(*v, 10)
}
