package deploymentmetrics

import (
	"context"
	"testing"
	"time"

	"scenario-to-cloud/domain"
)

func durTiming(durationMs int64, downtime *int64) Timing {
	t := Timing{DurationMs: &durationMs}
	if downtime != nil {
		t.Downtime = Downtime{Measured: true, Ms: downtime}
	} else {
		t.Downtime = Downtime{Measured: false, Reason: ReasonFirstDeploy}
	}
	return t
}

func TestSummarizeDuration_AvgMinMaxCount(t *testing.T) {
	got := SummarizeDuration([]Timing{
		durTiming(1000, nil),
		durTiming(3000, nil),
		durTiming(2000, nil),
	})
	if got.Count != 3 {
		t.Fatalf("count = %d, want 3", got.Count)
	}
	if got.AvgMs == nil || *got.AvgMs != 2000 {
		t.Fatalf("avg = %v, want 2000", got.AvgMs)
	}
	if got.MinMs == nil || *got.MinMs != 1000 {
		t.Fatalf("min = %v, want 1000", got.MinMs)
	}
	if got.MaxMs == nil || *got.MaxMs != 3000 {
		t.Fatalf("max = %v, want 3000", got.MaxMs)
	}
}

func TestSummarizeDowntime_ExcludesUnknowns(t *testing.T) {
	// Two measured windows (0 and 40000) plus one unknown. The unknown must not
	// pull the average down.
	got := SummarizeDowntime([]Timing{
		durTiming(1000, ptr(int64(0))),
		durTiming(1000, ptr(int64(40000))),
		durTiming(1000, nil),
	})
	if got.Count != 2 {
		t.Fatalf("count = %d, want 2 (unknown excluded)", got.Count)
	}
	if got.AvgMs == nil || *got.AvgMs != 20000 {
		t.Fatalf("avg = %v, want 20000", got.AvgMs)
	}
	if got.MinMs == nil || *got.MinMs != 0 {
		t.Fatalf("min = %v, want 0", got.MinMs)
	}
	if got.MaxMs == nil || *got.MaxMs != 40000 {
		t.Fatalf("max = %v, want 40000", got.MaxMs)
	}
}

func TestStats_EmptySeriesHasNoAverage(t *testing.T) {
	got := SummarizeDuration(nil)
	if !got.Empty() {
		t.Fatalf("empty series reported count %d", got.Count)
	}
	if got.AvgMs != nil || got.MinMs != nil || got.MaxMs != nil {
		t.Fatalf("empty series reported stats: %+v", got)
	}
}

// fakeRows is a RowSource fixture.
type fakeRows struct {
	rows []domain.OperationRunRow
	err  error
}

func (f fakeRows) ListTerminalOperationRuns(context.Context, time.Time, time.Time) ([]domain.OperationRunRow, error) {
	return f.rows, f.err
}

func TestQuery_FiltersAndAggregates(t *testing.T) {
	from := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	to := time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC)

	prod := op(t, domain.OperationSucceeded, "2026-01-05T10:00:00Z", "2026-01-05T10:10:00Z",
		succeeded(StepWorkloadStop, "2026-01-05T10:03:00Z", "2026-01-05T10:03:20Z"),
		succeeded(StepWorkloadStart, "2026-01-05T10:03:20Z", "2026-01-05T10:04:00Z"),
	)
	staging := op(t, domain.OperationSucceeded, "2026-01-06T10:00:00Z", "2026-01-06T10:05:00Z")

	src := fakeRows{rows: []domain.OperationRunRow{
		{Operation: prod, ScenarioID: "landing-page-business-suite", Environment: "production"},
		{Operation: staging, ScenarioID: "landing-page-business-suite", Environment: "staging"},
	}}

	all, err := Query(context.Background(), src, Window{From: from, To: to})
	if err != nil {
		t.Fatalf("query: %v", err)
	}
	if all.RunCount != 2 {
		t.Fatalf("run count = %d, want 2", all.RunCount)
	}
	if all.Duration.Count != 2 {
		t.Fatalf("duration count = %d, want 2", all.Duration.Count)
	}
	// 600000 and 300000 -> avg 450000, min 300000, max 600000.
	if all.Duration.AvgMs == nil || *all.Duration.AvgMs != 450000 {
		t.Fatalf("duration avg = %v, want 450000", all.Duration.AvgMs)
	}
	if all.Duration.MinMs == nil || *all.Duration.MinMs != 300000 {
		t.Fatalf("duration min = %v, want 300000", all.Duration.MinMs)
	}
	if all.Duration.MaxMs == nil || *all.Duration.MaxMs != 600000 {
		t.Fatalf("duration max = %v, want 600000", all.Duration.MaxMs)
	}
	// Only the production run measured downtime (40000); staging is unknown.
	if all.Downtime.Count != 1 {
		t.Fatalf("downtime count = %d, want 1", all.Downtime.Count)
	}
	if all.DowntimeUnknownCount != 1 {
		t.Fatalf("downtime unknown count = %d, want 1", all.DowntimeUnknownCount)
	}
	if all.Downtime.AvgMs == nil || *all.Downtime.AvgMs != 40000 {
		t.Fatalf("downtime avg = %v, want 40000", all.Downtime.AvgMs)
	}

	prodOnly, err := Query(context.Background(), src, Window{From: from, To: to, Environment: "production"})
	if err != nil {
		t.Fatalf("query: %v", err)
	}
	if prodOnly.RunCount != 1 || prodOnly.DowntimeUnknownCount != 0 {
		t.Fatalf("production filter: runs=%d unknown=%d, want 1/0", prodOnly.RunCount, prodOnly.DowntimeUnknownCount)
	}

	other, err := Query(context.Background(), src, Window{From: from, To: to, ScenarioID: "nope"})
	if err != nil {
		t.Fatalf("query: %v", err)
	}
	if other.RunCount != 0 || !other.Duration.Empty() {
		t.Fatalf("unknown scenario filter returned runs=%d", other.RunCount)
	}
}

func TestQuery_NilSourceIsHonestEmpty(t *testing.T) {
	from := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	got, err := Query(context.Background(), nil, Window{From: from, To: from.Add(time.Hour)})
	if err != nil {
		t.Fatalf("query: %v", err)
	}
	if got.RunCount != 0 || got.Duration.AvgMs != nil {
		t.Fatalf("nil source returned %+v", got)
	}
}
