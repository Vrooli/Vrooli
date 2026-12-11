package services

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/config"
	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/models"
	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/repository"
	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/repository/memory"
)

type canceledReportRangeRepository struct {
	*memory.MemoryRepository
}

func (r canceledReportRangeRepository) GetEarliestMetricTime(ctx context.Context) (time.Time, error) {
	return time.Time{}, ctx.Err()
}

// failingListsRepo wraps a memory repository but returns errors
// for ListInvestigations and ListAlerts.
type failingListsRepo struct {
	*memory.MemoryRepository
}

type rankingTrackingRepository struct {
	*memory.MemoryRepository
	ranks []string
}

func (r *rankingTrackingRepository) QueryProcessTimeline(ctx context.Context, query repository.ProcessTimelineQuery) ([]repository.ProcessTimelineEntry, error) {
	r.ranks = append(r.ranks, query.Rank)
	return r.MemoryRepository.QueryProcessTimeline(ctx, query)
}

func (r *rankingTrackingRepository) QueryProcessTimelineRanks(ctx context.Context, query repository.ProcessTimelineQuery, ranks []string) (map[string][]repository.ProcessTimelineEntry, error) {
	r.ranks = append(r.ranks, ranks...)
	return r.MemoryRepository.QueryProcessTimelineRanks(ctx, query, ranks)
}

func (r *failingListsRepo) ListInvestigations(_ context.Context, _ repository.InvestigationFilter) ([]*models.Investigation, error) {
	return nil, fmt.Errorf("investigations table locked")
}

func (r *failingListsRepo) ListAlerts(_ context.Context, _ repository.AlertFilter) ([]*models.Alert, error) {
	return nil, fmt.Errorf("alerts connection refused")
}

func TestGenerateReport_WarningsOnPartialFailure(t *testing.T) {
	clk := NewStubClock(time.Date(2026, 2, 1, 12, 0, 0, 0, time.UTC))
	repo := &failingListsRepo{MemoryRepository: memory.NewRepository()}
	cfg := &config.Config{}

	// Seed at least one metric so the report has data to work with.
	now := clk.Now()
	err := repo.SaveMetricCycle(context.Background(), "report-seed", now, []repository.MetricObservation{{CollectorName: "test", Values: map[string]interface{}{
		"cpu_usage":    50.0,
		"memory_usage": 40.0,
		"timestamp":    now.Format(time.RFC3339),
	}}})
	if err != nil {
		t.Fatalf("seed metrics: %v", err)
	}

	svc := NewReportService(cfg, repo, WithReportClock(clk))

	report, err := svc.GenerateReport(context.Background(), "daily")
	if err != nil {
		t.Fatalf("GenerateReport should succeed with warnings, got error: %v", err)
	}

	if len(report.Warnings) == 0 {
		t.Fatal("expected warnings to be populated when investigations and alerts fail")
	}

	foundInvWarning := false
	foundAlertWarning := false
	for _, w := range report.Warnings {
		if strings.Contains(w, "Investigation data unavailable") {
			foundInvWarning = true
		}
		if strings.Contains(w, "Alert data unavailable") {
			foundAlertWarning = true
		}
	}
	if !foundInvWarning {
		t.Error("expected warning about investigation data being unavailable")
	}
	if !foundAlertWarning {
		t.Error("expected warning about alert data being unavailable")
	}

	// Report should still have valid data despite partial failures.
	if report.ReportID == "" {
		t.Error("expected report to have a valid ID")
	}
	if report.AlertsCount != 0 {
		t.Errorf("expected 0 alerts count with failed fetch, got %d", report.AlertsCount)
	}
	if report.InvestigationsCount != 0 {
		t.Errorf("expected 0 investigations count with failed fetch, got %d", report.InvestigationsCount)
	}
}

func TestGenerateReportPropagatesCanceledRangeLookup(t *testing.T) {
	repo := canceledReportRangeRepository{MemoryRepository: memory.NewRepository()}
	svc := NewReportService(&config.Config{}, repo)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, err := svc.GenerateReport(ctx, "daily")
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("GenerateReport error = %v, want context.Canceled", err)
	}
}

func TestReportStartSelectsWeeklyWindowAndDefaultsToDaily(t *testing.T) {
	now := time.Date(2026, 2, 1, 12, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name     string
		typeName string
		days     int
	}{
		{name: "daily", typeName: "daily", days: 1},
		{name: "weekly", typeName: "weekly", days: 7},
		{name: "unknown", typeName: "custom", days: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got, want := reportStart(now, tc.typeName), now.AddDate(0, 0, -tc.days); !got.Equal(want) {
				t.Fatalf("reportStart(%q) = %s, want %s", tc.typeName, got, want)
			}
		})
	}
}

func TestOwnerResourceReportAggregatesCPUAndMemoryByOwner(t *testing.T) {
	repo := &rankingTrackingRepository{MemoryRepository: memory.NewRepository()}
	start := time.Date(2026, 11, 15, 10, 0, 0, 0, time.UTC)
	if err := repo.SaveProcessSamples(context.Background(), []repository.ProcessSample{
		{Timestamp: start, Owner: "scenario-a", Comm: "worker", PID: 10, CPUSeconds: 900, RSSKB: 1024 * 1024, SwapKB: 512 * 1024, SwapStatus: "measured", GPUVRAMMB: 2048},
		{Timestamp: start.Add(time.Minute), Owner: "scenario-a", Comm: "worker", PID: 10, CPUSeconds: 900, RSSKB: 3 * 1024 * 1024, SwapKB: 1536 * 1024, SwapStatus: "measured", GPUVRAMMB: 1024},
		{Timestamp: start, Owner: "unknown", Comm: "mystery", PID: 11, CPUSeconds: 360, RSSKB: 1024, SwapKB: 2048, SwapStatus: "measured"},
	}); err != nil {
		t.Fatalf("save samples: %v", err)
	}

	service := NewReportService(&config.Config{}, repo)
	got, err := service.ownerResourceReport(context.Background(), repository.TimeRange{
		StartTime: start.Add(-time.Second),
		EndTime:   start.Add(2 * time.Minute),
	})
	if err != nil {
		t.Fatalf("ownerResourceReport: %v", err)
	}
	if !got.Complete || got.AttributionComplete || !got.SwapCoverageComplete || len(got.Owners) != 1 || got.OwnerCount != 1 {
		t.Fatalf("report completeness/owners = %+v", got)
	}
	owner := got.Owners[0]
	if owner.Owner != "scenario-a" || owner.ProcessGroups != 1 || owner.Samples != 2 {
		t.Fatalf("scenario-a grouping = %+v", owner)
	}
	if owner.CoreHours != .5 || owner.MeanRSSGiBProcessSum != 2 || owner.MeanSwapGiBProcessSum != 1 || owner.PeakSingleProcessVRAMGiB != 2 {
		t.Fatalf("scenario-a resource summary = %+v", owner)
	}
	if owner.SwapMeasuredSamples != 2 || owner.SwapUnknownSamples != 0 || got.SwapMeasuredSamples != 3 || got.SwapUnknownSamples != 0 {
		t.Fatalf("swap coverage = report:%+v owner:%+v", got, owner)
	}
}

func TestOwnerResourceReportMarksLegacySwapSamplesUnknown(t *testing.T) {
	repo := memory.NewRepository()
	start := time.Date(2026, 11, 15, 10, 0, 0, 0, time.UTC)
	if err := repo.SaveProcessSamples(context.Background(), []repository.ProcessSample{
		{Timestamp: start, Owner: "scenario-a", Comm: "worker", PID: 10, CPUSeconds: 10, RSSKB: 1024, SwapKB: 0},
		{Timestamp: start.Add(time.Minute), Owner: "scenario-a", Comm: "worker", PID: 10, CPUSeconds: 10, RSSKB: 1024, SwapKB: 512, SwapStatus: "measured"},
	}); err != nil {
		t.Fatalf("save samples: %v", err)
	}

	service := NewReportService(&config.Config{}, repo)
	got, err := service.ownerResourceReport(context.Background(), repository.TimeRange{
		StartTime: start.Add(-time.Second),
		EndTime:   start.Add(2 * time.Minute),
	})
	if err != nil {
		t.Fatalf("ownerResourceReport: %v", err)
	}
	if got.SwapCoverageComplete || got.SwapMeasuredSamples != 1 || got.SwapUnknownSamples != 1 || len(got.Owners) != 1 {
		t.Fatalf("legacy swap coverage should be explicit and partial: %+v", got)
	}
	if got.Owners[0].SwapMeasuredSamples != 1 || got.Owners[0].SwapUnknownSamples != 1 {
		t.Fatalf("owner swap coverage should preserve measured and unknown counts: %+v", got.Owners[0])
	}
}

func TestOwnerResourceReportMarksMissingWindowEdgesIncomplete(t *testing.T) {
	repo := memory.NewRepository()
	start := time.Date(2026, 11, 15, 10, 0, 0, 0, time.UTC)
	if err := repo.SaveProcessSamples(context.Background(), []repository.ProcessSample{
		{Timestamp: start.Add(5 * time.Minute), Owner: "scenario-a", Comm: "worker", PID: 10, CPUSeconds: 100, RSSKB: 1024},
		{Timestamp: start.Add(55 * time.Minute), Owner: "scenario-a", Comm: "worker", PID: 10, CPUSeconds: 200, RSSKB: 2048},
	}); err != nil {
		t.Fatalf("save samples: %v", err)
	}

	service := NewReportService(&config.Config{}, repo)
	got, err := service.ownerResourceReport(context.Background(), repository.TimeRange{
		StartTime: start,
		EndTime:   start.Add(time.Hour),
	})
	if err != nil {
		t.Fatalf("ownerResourceReport: %v", err)
	}
	if got.Complete {
		t.Fatalf("report completeness = true, want incomplete when the query begins and ends outside the 2m sample coverage tolerance: %+v", got)
	}
	if !got.SampleCoverageStart.Equal(start.Add(5*time.Minute)) || !got.SampleCoverageEnd.Equal(start.Add(55*time.Minute)) {
		t.Fatalf("sample coverage = [%s, %s], want [%s, %s]", got.SampleCoverageStart, got.SampleCoverageEnd, start.Add(5*time.Minute), start.Add(55*time.Minute))
	}
}

func TestOwnerResourceFollowUpsMakeUnknownTailActionableWithoutClaimingHostTotals(t *testing.T) {
	actions := ownerResourceFollowUps(models.OwnerResourceReport{
		SwapMeasuredSamples: 108,
		SwapUnknownSamples:  2_855_367,
		Owners: []models.OwnerResourceSummary{
			{Owner: "web-console", ProcessGroups: 4},
		},
		UnknownOwnerBreakdown: models.UnattributedBreakdown{RecentGroups: 1, OlderGroups: 1678},
	})
	if len(actions) != 2 {
		t.Fatalf("follow-up count = %d, want swap and attribution actions: %v", len(actions), actions)
	}
	for _, want := range []string{
		"108 measured samples, 2855367 unknown",
		"--rank swap --top 100",
		"1679 unknown owner groups: 1 last seen in the final 15 minutes, 1678 older",
		"Historical samples keep the owner label captured at collection time",
		"repair the resolver only if current user, app, service, or agent processes still appear unknown",
		"do not assign their bytes to a scenario by inference",
	} {
		found := false
		for _, action := range actions {
			if strings.Contains(action, want) {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("follow-ups missing %q: %v", want, actions)
		}
	}
}

func TestOwnerResourceFollowUpsOmitFullyAccountedReport(t *testing.T) {
	if actions := ownerResourceFollowUps(models.OwnerResourceReport{SwapCoverageComplete: true, AttributionComplete: true}); len(actions) != 0 {
		t.Fatalf("complete report follow-ups = %v, want none", actions)
	}
}

func TestOwnerResourceReportBuildsIndependentRankingsAndUnknownAges(t *testing.T) {
	repo := &rankingTrackingRepository{MemoryRepository: memory.NewRepository()}
	end := time.Date(2026, 12, 4, 15, 0, 0, 0, time.UTC)
	start := end.Add(-time.Hour)
	rows := []repository.ProcessSample{
		{Timestamp: end.Add(-5 * time.Minute), Owner: "cpu-heavy", Comm: "cpu", PID: 1, CPUSeconds: 7200, RSSKB: 100, SwapKB: 100, SwapStatus: "measured"},
		{Timestamp: end.Add(-5 * time.Minute), Owner: "ram-heavy", Comm: "ram", PID: 2, CPUSeconds: 10, RSSKB: 8 * 1024 * 1024, SwapKB: 100, SwapStatus: "measured"},
		{Timestamp: end.Add(-5 * time.Minute), Owner: "swap-heavy", Comm: "swap", PID: 3, CPUSeconds: 10, RSSKB: 100, SwapKB: 9 * 1024 * 1024, SwapStatus: "measured"},
		{Timestamp: end.Add(-5 * time.Minute), Owner: "unknown", Comm: "new", PID: 4, CPUSeconds: 3600, RSSKB: 1024 * 1024, SwapKB: 2 * 1024 * 1024, SwapStatus: "measured"},
		{Timestamp: end.Add(-45 * time.Minute), Owner: "unknown", Comm: "old", PID: 5, CPUSeconds: 1800, RSSKB: 2 * 1024 * 1024, SwapKB: 3 * 1024 * 1024, SwapStatus: "measured"},
	}
	if err := repo.SaveProcessSamples(context.Background(), rows); err != nil {
		t.Fatal(err)
	}
	got, err := NewReportService(&config.Config{}, repo).ownerResourceReport(context.Background(), repository.TimeRange{StartTime: start, EndTime: end})
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Rankings.CoreHours) == 0 || got.Rankings.CoreHours[0].Owner != "cpu-heavy" || got.Rankings.RSSGiB[0].Owner != "ram-heavy" || got.Rankings.SwapGiB[0].Owner != "swap-heavy" {
		t.Fatalf("independent rankings: %+v", got.Rankings)
	}
	if got.UnknownOwnerBreakdown.RecentGroups != 1 || got.UnknownOwnerBreakdown.OlderGroups != 1 || got.UnknownOwnerBreakdown.RecentRSSGiB != 1 || got.UnknownOwnerBreakdown.OlderRSSGiB != 2 {
		t.Fatalf("unknown age split: %+v", got.UnknownOwnerBreakdown)
	}
	if strings.Join(repo.ranks, ",") != "cpu_seconds,rss,swap" || got.Rankings.CoreHoursProcessGroups != 5 || got.Rankings.RSSProcessGroups != 5 || got.Rankings.SwapProcessGroups != 5 || got.Rankings.SelectedProcessGroups != 3 || got.Rankings.CoreHoursCapped || got.Rankings.RSSCapped || got.Rankings.SwapCapped || got.OwnerCount != 3 || got.OwnersTruncated {
		t.Fatalf("rank query coverage ranks=%v report=%+v", repo.ranks, got.Rankings)
	}
	if len(got.Owners) != 3 || got.Owners[0].Owner == "unknown" {
		t.Fatalf("concise owner view must omit unknown inventory rows: %+v", got.Owners)
	}
	if strings.Contains(fmt.Sprint(got.Rankings), "unknown") {
		t.Fatalf("unknown owner was ranked: %+v", got.Rankings)
	}
}

func TestOwnerResourceReportKeepsOneUnionCohortAndCompactOwnerView(t *testing.T) {
	repo := memory.NewRepository()
	end := time.Date(2026, 12, 4, 15, 0, 0, 0, time.UTC)
	start := end.Add(-time.Hour)
	rows := make([]repository.ProcessSample, 0, 13)
	for i := 0; i < 12; i++ {
		rows = append(rows, repository.ProcessSample{Timestamp: end.Add(-time.Minute), Owner: fmt.Sprintf("owner-%02d", i), Comm: "worker", PID: 100 + i, CPUSeconds: float64(12-i) * 3600, RSSKB: int64((12 - i) * 1024), SwapKB: int64(i * 1024), SwapStatus: "measured"})
	}
	rows = append(rows, repository.ProcessSample{Timestamp: end.Add(-time.Minute), Owner: "unknown", Comm: "mystery", PID: 999, CPUSeconds: 99999, RSSKB: 99999, SwapKB: 99999, SwapStatus: "measured"})
	if err := repo.SaveProcessSamples(context.Background(), rows); err != nil {
		t.Fatal(err)
	}
	got, err := NewReportService(&config.Config{}, repo).ownerResourceReport(context.Background(), repository.TimeRange{StartTime: start, EndTime: end})
	if err != nil {
		t.Fatal(err)
	}
	if got.OwnerCount != 12 || !got.OwnersTruncated || len(got.Owners) != 10 || len(got.Rankings.CoreHours) != 10 || got.ReturnedProcessGroups != 13 {
		t.Fatalf("owner view/cohort: %+v", got)
	}
	if got.Rankings.CoreHours[0].Owner != "owner-00" {
		t.Fatalf("unknown owner was included in CPU ranking: %+v", got.Rankings.CoreHours[0])
	}
	for _, owners := range [][]models.OwnerResourceSummary{got.Owners, got.Rankings.CoreHours, got.Rankings.RSSGiB, got.Rankings.SwapGiB} {
		for _, owner := range owners {
			if owner.Owner == "unknown" {
				t.Fatalf("unknown owner leaked into concise ranking: %+v", owners)
			}
		}
	}
}

func TestHostResourceWindowUsesSameWholeHostSamplesAndReportsCoverage(t *testing.T) {
	repo := memory.NewRepository()
	start := time.Date(2026, 12, 4, 14, 0, 0, 0, time.UTC)
	end := start.Add(time.Hour)
	for i, values := range []map[string]interface{}{
		{"total": int64(32 << 30), "available": int64(10 << 30), "swap": map[string]interface{}{"total": int64(32 << 30), "used": int64(2 << 30)}},
		{"total": int64(32 << 30), "available": int64(8 << 30), "swap": map[string]interface{}{"total": int64(32 << 30), "used": int64(3 << 30)}},
	} {
		ts := start.Add(10 * time.Second)
		if i == 1 {
			ts = end.Add(-10 * time.Second)
		}
		if err := repo.SaveMetricCycle(context.Background(), fmt.Sprintf("host-%d", i), ts, []repository.MetricObservation{{CollectorName: "memory", Values: values}}); err != nil {
			t.Fatal(err)
		}
	}
	got, err := NewReportService(&config.Config{}, repo).hostResourceWindow(context.Background(), repository.TimeRange{StartTime: start, EndTime: end})
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != "measured" || !got.CompatibleWithReportWindow || got.SampleCount != 2 || got.MemoryStatus != "measured" || got.SwapStatus != "measured" {
		t.Fatalf("coverage/status: %+v", got)
	}
	if got.AvailableRAMStartGiB != 10 || got.AvailableRAMEndGiB != 8 || got.AvailableRAMChangeGiB != -2 || got.SwapUsedStartGiB != 2 || got.SwapUsedEndGiB != 3 || got.SwapUsedChangeGiB != 1 || got.SwapTrend != "increasing" || got.SwapTotalEndGiB != 32 {
		t.Fatalf("host values/trend: %+v", got)
	}
}

func TestHealthBasisExplainsAlertDrivenCriticalAndDatedWindow(t *testing.T) {
	end := time.Date(2026, 12, 4, 15, 0, 0, 0, time.UTC)
	r := repository.TimeRange{StartTime: end.Add(-7 * 24 * time.Hour), EndTime: end}
	metrics := []*models.MetricsResponse{{CPUUsage: 12, MemoryUsage: 35, CPUState: models.MetricState{Status: "measured"}, MemoryState: models.MetricState{Status: "measured"}}}
	basis := healthBasis("critical", metrics, 11, r)
	for _, want := range []string{"2026-12-04T15:00:00Z", "more than 10 active alerts", "CPU 12.0%", "memory 35.0%", "does not set individual alert severity"} {
		if !strings.Contains(basis, want) {
			t.Errorf("health basis missing %q: %s", want, basis)
		}
	}
}

func TestInvestigationsInRangeDropsStaleNarrative(t *testing.T) {
	start := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	end := start.AddDate(0, 0, 7)
	feb := time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC)
	febEnd := feb.Add(time.Hour)
	rows, stale := investigationsInRange([]*models.Investigation{{ID: "old", StartTime: feb, EndTime: &febEnd}, {ID: "current", StartTime: end.Add(-time.Hour)}}, repository.TimeRange{StartTime: start, EndTime: end})
	if stale != 1 || len(rows) != 1 || rows[0].ID != "current" {
		t.Fatalf("filtered investigations rows=%+v stale=%d", rows, stale)
	}
}

func TestOwnerRankRecommendationsNameOwnerAndObservedMetric(t *testing.T) {
	got := ownerRankRecommendations(models.OwnerResourceRankings{
		CoreHours: []models.OwnerResourceSummary{{Owner: "owner-cpu", CoreHours: 7.5}},
		RSSGiB:    []models.OwnerResourceSummary{{Owner: "owner-ram", MeanRSSGiBProcessSum: 3.25}},
		SwapGiB:   []models.OwnerResourceSummary{{Owner: "owner-swap", MeanSwapGiBProcessSum: 1.75}},
	})
	joined := strings.Join(got, "\n")
	for _, want := range []string{"owner-cpu: 7.50 core-hours", "owner-ram: 3.25 GiB", "owner-swap: 1.75 GiB", "--owner owner-ram --rank rss", "--owner owner-swap --rank swap"} {
		if !strings.Contains(joined, want) {
			t.Errorf("recommendations missing %q: %s", want, joined)
		}
	}
}
