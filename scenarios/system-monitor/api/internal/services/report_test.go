package services

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/config"
	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/models"
	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/repository"
	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/repository/memory"
	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/repository/sqlite"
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
	top   int
}

func (r *rankingTrackingRepository) QueryProcessTimeline(ctx context.Context, query repository.ProcessTimelineQuery) ([]repository.ProcessTimelineEntry, error) {
	r.ranks = append(r.ranks, query.Rank)
	return r.MemoryRepository.QueryProcessTimeline(ctx, query)
}

func (r *rankingTrackingRepository) QueryProcessTimelineRanks(ctx context.Context, query repository.ProcessTimelineQuery, ranks []string) (map[string][]repository.ProcessTimelineEntry, error) {
	r.ranks = append(r.ranks, ranks...)
	r.top = query.Top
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

func TestReportHealthCannotTreatMissingSignalsAsHealthyZeros(t *testing.T) {
	service := NewReportService(&config.Config{}, memory.NewRepository())
	now := time.Date(2026, 12, 7, 20, 0, 0, 0, time.UTC)
	unknown := service.generateExecutiveSummary([]*models.MetricsResponse{{
		Timestamp:        now,
		CPUState:         models.MetricState{Status: "failed", Reason: "permission denied"},
		MemoryState:      models.MetricState{Status: "unsupported", Reason: "no backend"},
		ConnectionsState: models.MetricState{Status: "not_yet_sampled", Reason: "first sample pending"},
	}}, nil, nil, "daily")
	if unknown.OverallHealth != "unknown" {
		t.Fatalf("health = %q, want unknown without valid signal evidence", unknown.OverallHealth)
	}
	for _, finding := range unknown.KeyFindings {
		if strings.Contains(finding, "Average CPU usage: 0") || strings.Contains(finding, "Average memory usage: 0") {
			t.Fatalf("report inferred a healthy zero from missing evidence: %q", finding)
		}
	}

	partial := service.generateExecutiveSummary([]*models.MetricsResponse{{
		Timestamp:        now,
		CPUState:         models.MetricState{Status: "measured", Value: 42, Units: "percent", Provenance: "procfs", ObservedAt: now},
		MemoryState:      models.MetricState{Status: "failed", Reason: "read failed"},
		ConnectionsState: models.MetricState{Status: "measured", Value: 0, Units: "count", Provenance: "procfs", ObservedAt: now},
	}}, nil, nil, "daily")
	if partial.OverallHealth != "partial" {
		t.Fatalf("health = %q, want partial when one required signal is unavailable", partial.OverallHealth)
	}
}

func TestReportHealthAndCoverageBothRejectMissingSignalProvenance(t *testing.T) {
	service := NewReportService(&config.Config{}, memory.NewRepository())
	at := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	metric := &models.MetricsResponse{Timestamp: at,
		CPUState:         models.MetricState{Status: "measured", Value: 20, Units: "percent", ObservedAt: at},
		MemoryState:      models.MetricState{Status: "measured", Value: 30, Units: "percent", ObservedAt: at},
		ConnectionsState: models.MetricState{Status: "measured", Value: 0, Units: "count", ObservedAt: at},
	}
	summary := service.generateExecutiveSummary([]*models.MetricsResponse{metric}, nil, nil, "daily")
	if summary.OverallHealth != "unknown" {
		t.Fatalf("health = %q, want unknown when every signal lacks provenance", summary.OverallHealth)
	}
	bySignal := map[string]models.ReportSignalCoverage{}
	for _, item := range reportSignalCoverage([]*models.MetricsResponse{metric}) {
		bySignal[item.Signal] = item
	}
	for _, name := range []string{"cpu_usage", "memory_usage", "tcp_connections"} {
		if got := bySignal[name]; got.MeasuredSamples != 0 || got.InvalidMeasuredSamples != 1 {
			t.Errorf("%s coverage = %+v; a source-free number must not contribute to report health", name, got)
		}
	}
}

func TestGatherHistoricalMetricsSamplesAcrossTheCompleteReportWindow(t *testing.T) {
	start := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	const cycleCount = 1500
	repo, err := sqlite.NewRepository(filepath.Join(t.TempDir(), "report-sampling.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = repo.Close() })
	for i := 0; i < cycleCount; i++ {
		at := start.Add(time.Duration(i) * time.Second)
		if err := repo.SaveMetricCycle(context.Background(), fmt.Sprintf("full-window-%04d", i), at, []repository.MetricObservation{{
			CollectorName: "cpu",
			Values:        map[string]interface{}{"status": "measured", "usage_percent": float64(i % 100), "source": "linux/proc-stat"},
		}}); err != nil {
			t.Fatal(err)
		}
	}
	end := start.Add(time.Duration(cycleCount-1) * time.Second)
	service := NewReportService(&config.Config{}, repo)
	rows, err := service.gatherHistoricalMetrics(context.Background(), repository.TimeRange{StartTime: start, EndTime: end})
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) <= 500 || len(rows) > repository.DefaultMetricsLimit {
		t.Fatalf("sample count = %d, want bounded samples distributed across all 1500 cycles", len(rows))
	}
	if rows[0].Timestamp.After(start.Add(5*time.Second)) || !rows[len(rows)-1].Timestamp.Equal(end) {
		t.Fatalf("report samples cover [%s, %s], want the full window starting at %s and ending %s", rows[0].Timestamp, rows[len(rows)-1].Timestamp, start, end)
	}
}

func TestReportSignalCoverageRetainsStateSourceAndTimeEvidence(t *testing.T) {
	t1 := time.Date(2026, 12, 7, 19, 0, 0, 0, time.UTC)
	t2 := t1.Add(time.Minute)
	coverage := reportSignalCoverage([]*models.MetricsResponse{
		{Timestamp: t1, CPUState: models.MetricState{Status: "measured", Value: 50, Units: "percent", Provenance: "linux/proc-stat", CycleID: "c1", ObservedAt: t1}},
		{Timestamp: t2, CPUState: models.MetricState{Status: "failed", Reason: "permission denied", Provenance: "linux/proc-stat", ObservedAt: t2}},
		{Timestamp: t2, CPUState: models.MetricState{Status: "measured", Value: 101, Units: "percent", Provenance: "linux/proc-stat", CycleID: "c3", ObservedAt: t2}},
	})
	var cpu *models.ReportSignalCoverage
	for i := range coverage {
		if coverage[i].Signal == "cpu_usage" {
			cpu = &coverage[i]
			break
		}
	}
	if cpu == nil || cpu.TotalSamples != 3 || cpu.MeasuredSamples != 1 || cpu.UnavailableSamples != 2 || cpu.InvalidMeasuredSamples != 1 || cpu.StateCounts["failed"] != 1 || cpu.StateCounts["invalid_measured"] != 1 || len(cpu.Sources) != 1 || cpu.Sources[0] != "linux/proc-stat" || cpu.FirstObservedAt == nil || !cpu.FirstObservedAt.Equal(t1) || cpu.LastObservedAt == nil || !cpu.LastObservedAt.Equal(t1) {
		t.Fatalf("CPU report coverage = %+v, want measured/source/time and gap evidence", cpu)
	}
}

func TestReportSignalCoverageIncludesProcessSnapshotStates(t *testing.T) {
	at := time.Date(2026, 12, 8, 15, 0, 0, 0, time.UTC)
	coverage := reportSignalCoverage([]*models.MetricsResponse{
		{Timestamp: at, ProcessTotalCount: models.MetricState{Status: "measured", Value: 32, Units: "processes", Provenance: "system-monitor/process", CycleID: "p1", ObservedAt: at}, ProcessZombieCount: models.MetricState{Status: "measured", Value: 0, Units: "processes", Provenance: "system-monitor/process", CycleID: "p1", ObservedAt: at}, ProcessHighThreadCount: models.MetricState{Status: "measured", Value: 2, Units: "processes", Provenance: "system-monitor/process", CycleID: "p1", ObservedAt: at}, ProcessLeakCandidateCount: models.MetricState{Status: "unsupported", Reason: "detector not implemented", Units: "processes", Provenance: "system-monitor/process", CycleID: "p1", ObservedAt: at}},
		{Timestamp: at.Add(time.Minute), ProcessTotalCount: models.MetricState{Status: "failed", Reason: "process table denied", Units: "processes", Provenance: "system-monitor/process", CycleID: "p2", ObservedAt: at.Add(time.Minute)}, ProcessZombieCount: models.MetricState{Status: "unsupported", Reason: "host API has no zombie state", Units: "processes", Provenance: "system-monitor/process", CycleID: "p2", ObservedAt: at.Add(time.Minute)}},
	})
	byName := map[string]models.ReportSignalCoverage{}
	for _, row := range coverage {
		byName[row.Signal] = row
	}
	if got := byName["process_total_count"]; got.MeasuredSamples != 1 || got.StateCounts["failed"] != 1 || got.Units != "processes" || len(got.Sources) != 1 {
		t.Fatalf("process total report coverage = %+v", got)
	}
	if got := byName["process_zombie_count"]; got.MeasuredSamples != 1 || got.StateCounts["unsupported"] != 1 {
		t.Fatalf("zombie report coverage = %+v", got)
	}
	if got := byName["process_high_thread_count"]; got.MeasuredSamples != 1 || got.StateCounts["not_yet_sampled"] != 1 {
		t.Fatalf("high-thread report coverage = %+v", got)
	}
	if got := byName["process_leak_candidate_count"]; got.MeasuredSamples != 0 || got.StateCounts["unsupported"] != 1 || got.StateCounts["not_yet_sampled"] != 1 {
		t.Fatalf("leak-detector report coverage = %+v", got)
	}
}

func TestReportSignalCoverageIncludesSignedNetworkRateEvidence(t *testing.T) {
	at := time.Date(2026, 12, 7, 19, 0, 0, 0, time.UTC)
	coverage := reportSignalCoverage([]*models.MetricsResponse{{
		Timestamp:              at,
		NetworkEstablishedRate: models.MetricState{Status: "measured", Value: -2, Units: "connections/second", Provenance: "linux procfs", CycleID: "net-1", ObservedAt: at},
		NetworkTimeWaitRate:    models.MetricState{Status: "not_yet_sampled", Reason: "first interval", Units: "connections/second", Provenance: "linux procfs", ObservedAt: at},
	}})
	byName := map[string]models.ReportSignalCoverage{}
	for _, item := range coverage {
		byName[item.Signal] = item
	}
	if got := byName["tcp_established_rate"]; got.MeasuredSamples != 1 || got.StateCounts["measured"] != 1 || len(got.Sources) != 1 || got.Sources[0] != "linux procfs" {
		t.Fatalf("signed TCP rate evidence = %+v", got)
	}
	if got := byName["tcp_time_wait_rate"]; got.MeasuredSamples != 0 || got.StateCounts["not_yet_sampled"] != 1 {
		t.Fatalf("pending TCP rate evidence = %+v", got)
	}
}

func TestReportSignalCoverageIncludesNetworkBandwidthStates(t *testing.T) {
	at := time.Date(2026, 12, 7, 19, 0, 0, 0, time.UTC)
	coverage := reportSignalCoverage([]*models.MetricsResponse{{
		Timestamp:           at,
		NetworkBandwidthIn:  models.MetricState{Status: "measured", Value: 0, Units: "Mbps", Provenance: "linux procfs", ObservedAt: at},
		NetworkBandwidthOut: models.MetricState{Status: "failed", Reason: "counter reset", Units: "Mbps", Provenance: "linux procfs", ObservedAt: at},
	}})
	byName := map[string]models.ReportSignalCoverage{}
	for _, item := range coverage {
		byName[item.Signal] = item
	}
	if got := byName["network_bandwidth_in"]; got.MeasuredSamples != 1 || got.StateCounts["measured"] != 1 || got.Units != "Mbps" || len(got.Sources) != 1 {
		t.Fatalf("ingress bandwidth coverage = %+v", got)
	}
	if got := byName["network_bandwidth_out"]; got.MeasuredSamples != 0 || got.StateCounts["failed"] != 1 || got.UnavailableSamples != 1 {
		t.Fatalf("egress failed bandwidth coverage = %+v", got)
	}
}

func TestReportSignalCoverageRetainsPerInterfacePacketEvidence(t *testing.T) {
	at := time.Date(2026, 12, 8, 2, 0, 0, 0, time.UTC)
	coverage := reportSignalCoverage([]*models.MetricsResponse{
		{Timestamp: at, NetworkInterfaces: []models.NetworkInterface{{Name: "eth0", ReceivePacketsPerSecond: models.MetricState{Status: "measured", Value: 4.5, Units: "packets/second", Provenance: "linux /proc/net/dev interface row", CycleID: "net-1", ObservedAt: at}}}},
		{Timestamp: at.Add(time.Second), NetworkInterfaces: []models.NetworkInterface{{Name: "eth0", ReceivePacketsPerSecond: models.MetricState{Status: "not_yet_sampled", Reason: "waiting for baseline", Units: "packets/second", Provenance: "linux /proc/net/dev interface row", CycleID: "net-2", ObservedAt: at.Add(time.Second)}}}},
	})
	for _, item := range coverage {
		if item.Signal != "network_interface.eth0.receive_packets_per_second" {
			continue
		}
		if item.Units != "packets/second" || item.TotalSamples != 2 || item.MeasuredSamples != 1 || item.UnavailableSamples != 1 || item.StateCounts["not_yet_sampled"] != 1 || len(item.Sources) != 1 || item.Sources[0] != "linux /proc/net/dev interface row" || item.FirstObservedAt == nil || !item.FirstObservedAt.Equal(at) {
			t.Fatalf("per-interface report evidence = %+v", item)
		}
		return
	}
	t.Fatal("per-interface packet signal was omitted from report coverage")
}

func TestReportSignalCoverageIncludesDiagnosticSignalsAndRejectsInvalidDomains(t *testing.T) {
	at := time.Date(2026, 12, 7, 19, 0, 0, 0, time.UTC)
	metric := &models.MetricsResponse{Timestamp: at,
		CPUContextSwitchesPerSecond: models.MetricState{Status: "measured", Value: 12, Units: "per second", Provenance: "linux/proc-stat", ObservedAt: at},
		CPUNormalizedLoad1:          models.MetricState{Status: "measured", Value: 0.4, Units: "load/core", Provenance: "linux/loadavg", ObservedAt: at},
		CPURunQueueDepth:            models.MetricState{Status: "measured", Value: 2, Units: "processes", Provenance: "linux/proc-stat", ObservedAt: at},
		CPUCoreImbalanceIndex:       models.MetricState{Status: "measured", Value: 18, Units: "percentage points", Provenance: "linux/per-core", ObservedAt: at},
		SwapTrafficState:            models.MetricState{Status: "measured", Value: 8, Units: "pages per second", Provenance: "linux/vmstat", ObservedAt: at},
		FragmentationIndexState:     models.MetricState{Status: "measured", Value: 4, Units: "order", Provenance: "linux/buddyinfo", ObservedAt: at},
		GPUProcessesState:           models.MetricState{Status: "measured", Value: 1, Units: "processes", Provenance: "hostinventory/nvidia", ObservedAt: at},
	}
	invalid := &models.MetricsResponse{Timestamp: at,
		CPURunQueueDepth:            models.MetricState{Status: "measured", Value: 1.5, Units: "processes", Provenance: "linux/proc-stat", ObservedAt: at},
		FragmentationIndexState:     models.MetricState{Status: "measured", Value: -1, Units: "order", Provenance: "linux/buddyinfo", ObservedAt: at},
		CPUContextSwitchesPerSecond: models.MetricState{Status: "measured", Value: 3, Units: "per second", ObservedAt: at},
	}
	byName := map[string]models.ReportSignalCoverage{}
	for _, item := range reportSignalCoverage([]*models.MetricsResponse{metric, invalid}) {
		byName[item.Signal] = item
	}
	for _, name := range []string{"cpu_context_switches", "cpu_normalized_load_1", "cpu_run_queue_depth", "cpu_core_imbalance", "swap_traffic", "fragmentation_index", "gpu_processes"} {
		if got := byName[name]; got.MeasuredSamples != 1 || got.UnavailableSamples != 1 {
			t.Errorf("%s coverage = %+v", name, got)
		}
	}
	if got := byName["cpu_run_queue_depth"]; got.InvalidMeasuredSamples != 1 {
		t.Errorf("fractional queue depth was not marked invalid: %+v", got)
	}
	if got := byName["fragmentation_index"]; got.InvalidMeasuredSamples != 1 {
		t.Errorf("negative fragmentation order was not marked invalid: %+v", got)
	}
	if got := byName["cpu_context_switches"]; got.InvalidMeasuredSamples != 1 {
		t.Errorf("missing source was treated as measured: %+v", got)
	}
}

func TestReportAlertEvidenceRetainsResolvedLifecycleAndObservationWitness(t *testing.T) {
	at := time.Date(2026, 12, 7, 19, 30, 0, 0, time.UTC)
	resolved := at.Add(2 * time.Minute)
	alerts := reportAlertEvidence([]*models.Alert{{
		ID: "cpu-incident", Type: ConditionAlertType, Severity: SeverityWarning, Message: "CPU high",
		MetricName: "cpu_usage_percent", MetricValue: 97, Timestamp: at, ResolvedAt: &resolved,
		Details: map[string]interface{}{
			"observation_provenance": "linux/proc-stat", "observation_units": "percent",
			"observation_cycle_id": "cpu-cycle", "observation_observed_at": at.Format(time.RFC3339Nano),
			"signal_evidence": map[string]interface{}{"psi": map[string]interface{}{"status": "measured", "value": 7.5, "provenance": "linux/psi", "units": "percent"}},
		},
	}})
	if len(alerts) != 1 || alerts[0].ResolvedAt == nil || !alerts[0].ResolvedAt.Equal(resolved) || alerts[0].ObservationSource != "linux/proc-stat" || alerts[0].ObservationUnits != "percent" || alerts[0].ObservationCycleID != "cpu-cycle" || alerts[0].ObservationAt == nil || !alerts[0].ObservationAt.Equal(at) {
		t.Fatalf("report alerts = %+v, want resolved alert and its signal witness", alerts)
	}
	if alerts[0].Details["signal_evidence"] == nil {
		t.Fatalf("report alert omitted native signal evidence: %+v", alerts[0])
	}
}

func TestGenerateReportIncludesResolvedInWindowAlertsWithTheirEvidence(t *testing.T) {
	now := time.Date(2026, 12, 7, 20, 0, 0, 0, time.UTC)
	clk := NewStubClock(now)
	repo := memory.NewRepository()
	for i, at := range []time.Time{now.Add(-26 * time.Hour), now.Add(-2 * time.Hour)} {
		if err := repo.SaveMetricCycle(context.Background(), fmt.Sprintf("report-cycle-%d", i), at, []repository.MetricObservation{{
			CollectorName: "cpu", Values: map[string]interface{}{"status": "measured", "usage_percent": 45.0, "source": "linux/proc-stat"},
		}}); err != nil {
			t.Fatal(err)
		}
	}
	resolvedAt := now.Add(-90 * time.Minute)
	alerts := []*models.Alert{
		{ID: "active-condition", Type: ConditionAlertType, Severity: SeverityWarning, Message: "CPU high", MetricName: "cpu_usage_percent", MetricValue: 95, Timestamp: now.Add(-time.Hour), Details: map[string]interface{}{"observation_provenance": "linux/proc-stat", "observation_units": "percent", "observation_cycle_id": "cpu-cycle-1", "observation_observed_at": now.Add(-time.Hour).Format(time.RFC3339Nano)}},
		{ID: "resolved-condition", Type: ConditionAlertType, Severity: SeverityWarning, Message: "Memory pressure", MetricName: "memory_usage_percent", MetricValue: 90, Timestamp: now.Add(-2 * time.Hour), ResolvedAt: &resolvedAt},
		{ID: "threshold-event", Type: "threshold", Severity: SeverityCritical, Message: "Legacy threshold event", MetricName: "disk_used_percent", MetricValue: 98, Timestamp: now.Add(-30 * time.Minute)},
		{ID: "outside-window", Type: ConditionAlertType, Severity: SeverityCritical, Message: "Old incident", MetricName: "cpu_usage_percent", MetricValue: 99, Timestamp: now.Add(-25 * time.Hour)},
	}
	for _, alert := range alerts {
		if err := repo.CreateAlert(context.Background(), alert); err != nil {
			t.Fatal(err)
		}
	}

	report, err := NewReportService(&config.Config{}, repo, WithReportClock(clk)).GenerateReport(context.Background(), "daily")
	if err != nil {
		t.Fatal(err)
	}
	if report.AlertsCount != 3 || report.ActiveAlertsCount != 1 || len(report.Alerts) != 3 {
		t.Fatalf("report alert counts active=%d all=%d rows=%d, want 1 active and 3 in-window events", report.ActiveAlertsCount, report.AlertsCount, len(report.Alerts))
	}
	byID := map[string]models.ReportAlertEvidence{}
	for _, alert := range report.Alerts {
		byID[alert.ID] = alert
	}
	if _, exists := byID["outside-window"]; exists {
		t.Fatal("report included an alert outside its requested time window")
	}
	resolved := byID["resolved-condition"]
	if resolved.ResolvedAt == nil {
		t.Fatalf("resolved incident lost its recovery timestamp: %+v", resolved)
	}
	active := byID["active-condition"]
	if active.ObservationSource != "linux/proc-stat" || active.ObservationUnits != "percent" || active.ObservationCycleID != "cpu-cycle-1" || active.ObservationAt == nil {
		t.Fatalf("active report alert lost its observation witness: %+v", active)
	}
	if report.ExecutiveSummary.OverallHealth != "warning" {
		t.Fatalf("overall health = %q, want warning for an active warning condition", report.ExecutiveSummary.OverallHealth)
	}
	if len(report.SignalCoverage) == 0 {
		t.Fatal("report omitted signal coverage evidence alongside its warning health")
	}
}

func TestGenerateReportCarriesPersistedDiagnosticSignalWitness(t *testing.T) {
	now := time.Date(2026, 12, 7, 20, 0, 0, 0, time.UTC)
	at := now.Add(-time.Hour)
	repo := memory.NewRepository()
	if err := repo.SaveMetricCycle(context.Background(), "pressure-report-cycle", at, []repository.MetricObservation{{
		CollectorName: "pressure",
		Values: map[string]interface{}{
			"swap_traffic_pages_per_second":            8.0,
			"swap_traffic_rate_status":                 "measured",
			"swap_traffic_pages_per_second_provenance": "linux/vmstat",
		},
	}}); err != nil {
		t.Fatal(err)
	}
	report, err := NewReportService(&config.Config{}, repo, WithReportClock(NewStubClock(now))).GenerateReport(context.Background(), "daily")
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range report.SignalCoverage {
		if item.Signal != "swap_traffic" {
			continue
		}
		if item.MeasuredSamples != 1 || item.Units != "pages per second" || len(item.Sources) != 1 || item.Sources[0] != "linux/vmstat" || item.FirstObservedAt == nil || !item.FirstObservedAt.Equal(at) || item.LastObservedAt == nil || !item.LastObservedAt.Equal(at) {
			t.Fatalf("persisted swap flow report witness = %+v", item)
		}
		return
	}
	t.Fatal("generated report omitted persisted swap traffic coverage")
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
	if strings.Join(repo.ranks, ",") != "cpu_seconds,rss,swap" || repo.top != repository.AllProcessTimelineGroups || got.Rankings.CoreHoursProcessGroups != 5 || got.Rankings.RSSProcessGroups != 5 || got.Rankings.SwapProcessGroups != 5 || got.Rankings.SelectedProcessGroups != 5 || got.Rankings.CoreHoursCapped || got.Rankings.RSSCapped || got.Rankings.SwapCapped || got.OwnerCount != 3 || got.OwnersTruncated {
		t.Fatalf("rank query coverage ranks=%v report=%+v", repo.ranks, got.Rankings)
	}
	if len(got.Owners) != 3 || got.Owners[0].Owner == "unknown" {
		t.Fatalf("full owner inventory must omit the separate unknown bucket: %+v", got.Owners)
	}
	if strings.Contains(fmt.Sprint(got.Rankings), "unknown") {
		t.Fatalf("unknown owner was ranked: %+v", got.Rankings)
	}
}

func TestOwnerResourceReportReturnsAllOwnersAndKeepsCompactRankings(t *testing.T) {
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
	if got.OwnerCount != 12 || got.OwnersTruncated || len(got.Owners) != 12 || len(got.Rankings.CoreHours) != 10 || got.ReturnedProcessGroups != 13 {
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

func TestLM16OwnerResourceReportRetainsAllTimelineGroups(t *testing.T) {
	repo := memory.NewRepository()
	end := time.Date(2026, 12, 21, 14, 0, 0, 0, time.UTC)
	start := end.Add(-7 * 24 * time.Hour)
	rows := make([]repository.ProcessSample, 0, 6270)
	for i := 0; i < 6270; i++ {
		owner := fmt.Sprintf("owner-%04d", i%1721)
		if i < 13 {
			owner = "unknown"
		}
		rows = append(rows, repository.ProcessSample{
			Timestamp: end.Add(-time.Minute), Owner: owner, Comm: fmt.Sprintf("worker-%04d", i), PID: 10000 + i,
			CPUSeconds: float64(i + 1), RSSKB: int64((i + 1) * 1024), SwapKB: int64(i * 512), SwapStatus: "measured",
		})
	}
	if err := repo.SaveProcessSamples(context.Background(), rows); err != nil {
		t.Fatal(err)
	}
	got, err := NewReportService(&config.Config{}, repo).ownerResourceReport(context.Background(), repository.TimeRange{StartTime: start, EndTime: end})
	if err != nil {
		t.Fatal(err)
	}
	if got.ReturnedProcessGroups != 6270 || got.OwnerCount != 1721 || len(got.Owners) != 1721 || got.OwnersTruncated {
		t.Fatalf("full retained inventory: groups=%d owner_count=%d returned_owners=%d truncated=%t", got.ReturnedProcessGroups, got.OwnerCount, len(got.Owners), got.OwnersTruncated)
	}
	if got.Rankings.CoreHoursProcessGroups != 6270 || got.Rankings.RSSProcessGroups != 6270 || got.Rankings.SwapProcessGroups != 6270 || got.Rankings.SelectedProcessGroups != 6270 || got.Rankings.CoreHoursCapped || got.Rankings.RSSCapped || got.Rankings.SwapCapped {
		t.Fatalf("rankings do not describe the full retained cohort: %+v", got.Rankings)
	}
	if got.UnknownOwnerBreakdown.RecentGroups != 13 || got.AttributionComplete || got.Complete {
		t.Fatalf("unknown attribution or edge gap was hidden: %+v", got)
	}
	encoded, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	if len(encoded) > 1<<20 {
		t.Fatalf("1,721-owner projection is too large: %d bytes", len(encoded))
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
	if got.Status != "measured" || !got.Sampled || !got.CompatibleWithReportWindow || got.SampleCount != 2 || got.MemoryStatus != "measured" || got.SwapStatus != "measured" {
		t.Fatalf("coverage/status: %+v", got)
	}
	if got.AvailableRAMStartGiB != 10 || got.AvailableRAMEndGiB != 8 || got.AvailableRAMChangeGiB != -2 || got.SwapUsedStartGiB != 2 || got.SwapUsedEndGiB != 3 || got.SwapUsedChangeGiB != 1 || got.SwapTrend != "increasing" || got.SwapTotalEndGiB != 32 {
		t.Fatalf("host values/trend: %+v", got)
	}
	recommendations := hostResourceRecommendations(got)
	if len(recommendations) == 0 || !strings.Contains(recommendations[0], "sampled min") || !strings.Contains(recommendations[0], "1,000 time-bucket samples") {
		t.Fatalf("host report does not disclose sampled extrema: %+v", recommendations)
	}
}

func TestHealthBasisExplainsAlertDrivenCriticalAndDatedWindow(t *testing.T) {
	end := time.Date(2026, 12, 4, 15, 0, 0, 0, time.UTC)
	r := repository.TimeRange{StartTime: end.Add(-7 * 24 * time.Hour), EndTime: end}
	metrics := []*models.MetricsResponse{{CPUUsage: 12, MemoryUsage: 35, Timestamp: end, CPUState: models.MetricState{Status: "measured", Value: 12, Units: "percent", Provenance: "test/cpu", ObservedAt: end}, MemoryState: models.MetricState{Status: "measured", Value: 35, Units: "percent", Provenance: "test/memory", ObservedAt: end}}}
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
