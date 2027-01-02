// Package estimates owns how long finished work really took against its
// estimate: the per-task ratio read model, the weekly "within tolerance"
// series, and history-based estimate padding by task kind. It is a leaf
// package so that Work capture and Review can both depend on it.
package estimates

import (
	"context"
	"fmt"
	"math"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/vrooli/api-core/database"
)

const (
	// ToleranceBasisPoints is the "close enough" band: ratios within ±20%.
	ToleranceBasisPoints = 2000
	// UnsetKind groups finished work whose owner never chose a kind.
	UnsetKind = "other"
	// MinPaddingTasks and MinPaddingDays gate a padding multiplier on enough evidence.
	MinPaddingTasks = 8
	MinPaddingDays  = 3
	// PaddingWindowDays is the history a padding multiplier is learned from.
	PaddingWindowDays = 91
	// MaxWeeks bounds the ratio read model.
	MaxWeeks = 26
)

// Ratio is one finished task: its original estimate against the effective
// actual minutes recorded for it (focus sessions plus logged time).
type Ratio struct {
	WorkItemID, Title, Kind, LocalDate string
	EstimateMinutes, ActualMinutes     int64
	Ratio                              float64
}

// Within reports whether the ratio is inside the tolerance band.
func (r Ratio) Within() bool {
	return math.Abs(r.Ratio-1) <= float64(ToleranceBasisPoints)/10000+1e-9
}

// EffectiveActualsCTE is a reusable common table expression named
// work_actuals(work_item_id, seconds): confirmed focus time plus logged time
// per work item, honouring replacement and duplicate attribution.
const EffectiveActualsCTE = `work_actuals(work_item_id, seconds) AS (
  SELECT work_item_id, SUM(seconds) FROM (
    SELECT work_item_id, active_seconds AS seconds FROM focus_effective_session_actuals WHERE work_item_id<>''
    UNION ALL
    SELECT work_item_id, reported_minutes*60 FROM focus_effective_manual_actuals WHERE work_item_id<>''
  ) GROUP BY work_item_id
)`

// FinishedWork matches work item w when it was finished, including finished
// work the owner archived later: archiving tidies lists and never discards
// learning evidence.
const FinishedWork = `(w.status='complete' OR (w.status='archived' AND EXISTS (
  SELECT 1 FROM work_item_archives r WHERE r.work_item_id=w.id AND r.previous_status='complete')))`

// Finished work whose scope changed is not comparable with its estimate.
const ratiosSQL = `WITH ` + EffectiveActualsCTE + `
SELECT w.id, w.title, w.kind, w.completed_at, w.original_estimate_minutes, a.seconds
FROM work_items w JOIN work_actuals a ON a.work_item_id=w.id
WHERE ` + FinishedWork + ` AND w.completed_at>=? AND w.completed_at<?
  AND w.original_estimate_minutes>0 AND a.seconds>=60
  AND NOT EXISTS (SELECT 1 FROM work_item_estimation_changes m WHERE m.work_item_id=w.id AND m.reason_code='scope_changed')
  AND NOT EXISTS (SELECT 1 FROM review_learning_evidence e WHERE e.work_item_id=w.id AND e.changed_scope=1)
ORDER BY w.completed_at, w.id`

// NormalizeKind maps an unset kind onto the shared "other" group.
func NormalizeKind(kind string) string {
	kind = strings.TrimSpace(kind)
	if kind == "" {
		return UnsetKind
	}
	return kind
}

// ReadRatios lists finished, comparable work completed on local dates
// [from, until] in zone, oldest first.
func ReadRatios(ctx context.Context, db database.SQLExecutor, zone *time.Location, from, until string) ([]Ratio, error) {
	start, err := time.ParseInLocation(time.DateOnly, from, zone)
	if err != nil {
		return nil, fmt.Errorf("ratio window start: %w", err)
	}
	end, err := time.ParseInLocation(time.DateOnly, until, zone)
	if err != nil {
		return nil, fmt.Errorf("ratio window end: %w", err)
	}
	// Stored completion stamps may carry any offset; widen the textual range
	// by two days each side and confirm the civil date below.
	rows, err := db.QueryContext(ctx, ratiosSQL, start.AddDate(0, 0, -2).UTC().Format(time.DateOnly), end.AddDate(0, 0, 3).UTC().Format(time.DateOnly))
	if err != nil {
		return nil, fmt.Errorf("read estimate ratios: %w", err)
	}
	defer rows.Close()
	out := []Ratio{}
	for rows.Next() {
		var r Ratio
		var completed string
		var seconds int64
		if err := rows.Scan(&r.WorkItemID, &r.Title, &r.Kind, &completed, &r.EstimateMinutes, &seconds); err != nil {
			return nil, err
		}
		at, err := time.Parse(time.RFC3339Nano, completed)
		if err != nil {
			continue
		}
		r.LocalDate = at.In(zone).Format(time.DateOnly)
		if r.LocalDate < from || r.LocalDate > until {
			continue
		}
		r.Kind = NormalizeKind(r.Kind)
		r.ActualMinutes = (seconds + 30) / 60
		r.Ratio = math.Round(float64(seconds)/60/float64(r.EstimateMinutes)*100) / 100
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].LocalDate < out[j].LocalDate })
	return out, nil
}

// KindSummary describes one kind's distribution of ratios.
type KindSummary struct {
	Kind                         string
	Count, DistinctDays          int
	Median, Q1, Q3               float64
	WithinBasisPoints            int64
	EnoughEvidence               bool
	PaddingMultiplierBasisPoints int64
}

// WeekAccuracy is the share of tasks finished in one week within tolerance.
type WeekAccuracy struct {
	WeekStart         string
	SampleCount       int
	WithinBasisPoints int64
}

// Report is the complete estimates read model for a window of whole weeks.
type Report struct {
	StartDate, EndDate string
	Ratios             []Ratio
	Kinds              []KindSummary
	Weeks              []WeekAccuracy
	SampleCount        int
	WithinBasisPoints  int64
}

// WeekStartOf returns the first civil day of the week containing day.
func WeekStartOf(day time.Time, weekStart time.Weekday) time.Time {
	back := (int(day.Weekday()) - int(weekStart) + 7) % 7
	return time.Date(day.Year(), day.Month(), day.Day()-back, 0, 0, 0, 0, day.Location())
}

// Window returns the civil dates spanning the last `weeks` whole weeks
// ending with the week that contains today.
func Window(today time.Time, weekStart time.Weekday, weeks int) (string, string, error) {
	if weeks == 0 {
		weeks = 6
	}
	if weeks < 1 || weeks > MaxWeeks {
		return "", "", fmt.Errorf("weeks must be between 1 and %d", MaxWeeks)
	}
	first := WeekStartOf(today, weekStart).AddDate(0, 0, -7*(weeks-1))
	return first.Format(time.DateOnly), today.Format(time.DateOnly), nil
}

// Build groups ratios into per-kind distributions and a weekly accuracy
// series. Weeks with no finished tasks are kept with a zero sample count.
func Build(ratios []Ratio, from, until string, weekStart time.Weekday) Report {
	report := Report{StartDate: from, EndDate: until, Ratios: ratios, SampleCount: len(ratios)}
	report.WithinBasisPoints = withinShare(ratios)
	start, _ := time.Parse(time.DateOnly, from)
	end, _ := time.Parse(time.DateOnly, until)
	for week := WeekStartOf(start, weekStart); !week.After(end); week = week.AddDate(0, 0, 7) {
		next := week.AddDate(0, 0, 7).Format(time.DateOnly)
		label := week.Format(time.DateOnly)
		var bucket []Ratio
		for _, r := range ratios {
			if r.LocalDate >= label && r.LocalDate < next {
				bucket = append(bucket, r)
			}
		}
		report.Weeks = append(report.Weeks, WeekAccuracy{WeekStart: label, SampleCount: len(bucket), WithinBasisPoints: withinShare(bucket)})
	}
	report.Kinds = Summaries(ratios)
	return report
}

// Summaries returns one distribution per kind, ordered by kind.
func Summaries(ratios []Ratio) []KindSummary {
	byKind := map[string][]Ratio{}
	for _, r := range ratios {
		byKind[r.Kind] = append(byKind[r.Kind], r)
	}
	out := make([]KindSummary, 0, len(byKind))
	for kind, group := range byKind {
		values := make([]float64, 0, len(group))
		days := map[string]bool{}
		for _, r := range group {
			values = append(values, r.Ratio)
			days[r.LocalDate] = true
		}
		sort.Float64s(values)
		s := KindSummary{Kind: kind, Count: len(group), DistinctDays: len(days),
			Median: quantile(values, .5), Q1: quantile(values, .25), Q3: quantile(values, .75),
			WithinBasisPoints: withinShare(group)}
		s.EnoughEvidence = s.Count >= MinPaddingTasks && s.DistinctDays >= MinPaddingDays
		s.PaddingMultiplierBasisPoints = paddingMultiplier(s)
		out = append(out, s)
	}
	slices.SortFunc(out, func(a, b KindSummary) int { return strings.Compare(a.Kind, b.Kind) })
	return out
}

// paddingMultiplier rounds the median to the nearest 0.05 and never
// shrinks estimates or more than doubles them. Without enough evidence the
// multiplier is neutral.
func paddingMultiplier(s KindSummary) int64 {
	if !s.EnoughEvidence {
		return 10000
	}
	bp := int64(math.Round(s.Median*20)) * 500
	return min(max(bp, 10000), 20000)
}

func withinShare(ratios []Ratio) int64 {
	if len(ratios) == 0 {
		return 0
	}
	within := 0
	for _, r := range ratios {
		if r.Within() {
			within++
		}
	}
	return int64(math.Round(float64(within) * 10000 / float64(len(ratios))))
}

// quantile uses linear interpolation between closest ranks on sorted values.
func quantile(sorted []float64, p float64) float64 {
	if len(sorted) == 0 {
		return 0
	}
	position := p * float64(len(sorted)-1)
	lower := int(math.Floor(position))
	upper := int(math.Ceil(position))
	value := sorted[lower] + (sorted[upper]-sorted[lower])*(position-float64(lower))
	return math.Round(value*100) / 100
}
