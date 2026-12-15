package services

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/collectors"
	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/config"
	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/infrastructure"
	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/models"
	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/repository"
	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/repository/memory"
	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/repository/sqlite"
)

type selfMetricsCollector struct {
	collectors.BaseCollector
}

type blockingLifecycleCollector struct {
	collectors.BaseCollector
	started chan struct{}
	release chan struct{}
}

func (c *blockingLifecycleCollector) Collect(context.Context) (*collectors.MetricData, error) {
	select {
	case <-c.started:
	default:
		close(c.started)
	}
	<-c.release
	return &collectors.MetricData{CollectorName: c.GetName(), Timestamp: time.Now(), Values: map[string]interface{}{"ok": true}}, nil
}

func newSelfMetricsCollector() *selfMetricsCollector {
	return &selfMetricsCollector{BaseCollector: collectors.NewBaseCollector("self-test", 10*time.Second)}
}

func (c *selfMetricsCollector) Collect(context.Context) (*collectors.MetricData, error) {
	return &collectors.MetricData{
		CollectorName: c.GetName(),
		Timestamp:     time.Now(),
		Type:          "test",
		Values:        map[string]interface{}{"ok": true},
	}, nil
}

func TestMonitorService_GetCurrentMetrics(t *testing.T) {
	// Setup
	cfg := &config.Config{
		Monitoring: config.MonitoringConfig{
			MetricsInterval: 10 * time.Second,
		},
	}
	repo := memory.NewRepository()

	svc := NewMonitorService(cfg, repo, infrastructure.NewStaticProvider()) // Pass nil for alert service in tests

	// Test
	ctx := context.Background()
	metrics, err := svc.GetCurrentMetrics(ctx)
	// Assertions
	if err != nil {
		t.Errorf("Expected no error, got %v", err)
	}

	if metrics == nil {
		t.Fatal("Expected metrics, got nil")
	}

	if metrics.CPUUsage < 0 || metrics.CPUUsage > 100 {
		t.Errorf("Invalid CPU usage: %f", metrics.CPUUsage)
	}

	if metrics.MemoryUsage < 0 || metrics.MemoryUsage > 100 {
		t.Errorf("Invalid memory usage: %f", metrics.MemoryUsage)
	}
}

func TestPersistMetricCycleCarriesCollectorSourceIntoHistory(t *testing.T) {
	now := time.Date(2026, 12, 7, 18, 0, 0, 0, time.UTC)
	repo := memory.NewRepository()
	svc := NewMonitorService(&config.Config{}, repo, infrastructure.NewStaticProvider(), WithMonitorClock(NewStubClock(now)))
	data := &collectors.MetricData{
		CollectorName: "network",
		Timestamp:     now,
		Tags:          map[string]string{"source": "linux /proc/net/dev aggregate"},
		Values: map[string]interface{}{
			"status": "measured", "tcp_connections": float64(12),
			"tcp_connections_provenance": "linux /proc/net/tcp + /proc/net/tcp6 established state",
			"bandwidth":                  map[string]interface{}{"in_mbps": float64(0), "out_mbps": float64(1.5)},
			"bandwidth_in_status":        "measured", "bandwidth_out_status": "measured",
		},
	}
	svc.persistMetricCycle(context.Background(), "network-source-cycle", now, []*collectors.MetricData{data})
	if _, exists := data.Values["source"]; exists {
		t.Fatal("persistence injected source into the live collector payload")
	}
	rows, err := repo.GetMetrics(context.Background(), repository.MetricsFilter{TimeRange: repository.TimeRange{StartTime: now.Add(-time.Second), EndTime: now.Add(time.Second)}})
	if err != nil {
		t.Fatalf("GetMetrics: %v", err)
	}
	if len(rows) != 1 {
		t.Fatalf("history rows = %d, want one", len(rows))
	}
	if rows[0].ConnectionsState.Provenance != "linux /proc/net/tcp + /proc/net/tcp6 established state" || rows[0].NetworkBandwidthIn.Provenance != "linux /proc/net/dev aggregate" {
		t.Fatalf("history lost collector source: connections=%+v bandwidth=%+v", rows[0].ConnectionsState, rows[0].NetworkBandwidthIn)
	}
}

func TestGPUObservationStateSurvivesStorageHistoryAlertsAndReports(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 8, 18, 0, 0, 0, time.UTC)
	repo := memory.NewRepository()
	svc := NewMonitorService(&config.Config{}, repo, infrastructure.NewStaticProvider(), WithMonitorClock(NewStubClock(now)))
	measuredAt := now.Add(-time.Minute)
	svc.persistMetricCycle(ctx, "gpu-measured-zero", measuredAt, []*collectors.MetricData{{
		CollectorName: "gpu", Timestamp: measuredAt, Tags: map[string]string{"source": "fixture/nvidia-smi"}, Values: map[string]interface{}{
			"total_usage_percent": float64(0), "total_usage_percent_status": "measured", "total_usage_percent_observed_at": measuredAt,
			"used_memory_mb": float64(0), "used_memory_mb_status": "measured", "used_memory_mb_observed_at": measuredAt,
			"total_memory_mb": float64(8192), "total_memory_mb_status": "measured", "total_memory_mb_observed_at": measuredAt,
		},
	}})
	failedAt := now.Add(-30 * time.Second)
	svc.persistMetricCycle(ctx, "gpu-telemetry-lost", failedAt, []*collectors.MetricData{{
		CollectorName: "gpu", Timestamp: failedAt, Tags: map[string]string{"source": "fixture/nvidia-smi"}, Values: map[string]interface{}{
			"total_usage_percent": float64(0), "total_usage_percent_status": "unsupported", "total_usage_percent_reason": "vendor did not report utilization",
			"used_memory_mb": float64(0), "used_memory_mb_status": "stale", "used_memory_mb_reason": "cached inventory expired",
			"total_memory_mb": float64(0), "total_memory_mb_status": "unsupported", "total_memory_mb_reason": "vendor did not report capacity",
		},
	}})

	current, err := repo.GetLatestMetrics(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if current.GPUState.Status != "unsupported" || current.GPUUsage != nil {
		t.Fatalf("latest unsupported GPU sample projected healthy: state=%+v value=%v", current.GPUState, current.GPUUsage)
	}
	history, err := svc.GetGPUHistory(ctx, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if len(history.Utilization) != 1 || history.Utilization[0].Value != 0 || len(history.VRAMUsedMB) != 1 || history.VRAMUsedMB[0].Value != 0 {
		t.Fatalf("GPU history did not preserve measured zero while excluding gaps: %+v", history)
	}
	timeline, err := svc.GetMetricsTimeline(ctx, 120, 1)
	if err != nil || len(timeline.Samples) != 2 || timeline.Samples[1].GPUState.Status != "unsupported" || timeline.Samples[1].GPUUsage != nil {
		t.Fatalf("GPU timeline lost unsupported state: samples=%+v err=%v", timeline.Samples, err)
	}
	alert := gpuUsageRule{}.Evaluate(ctx, AlertSnapshot{Now: now, Settings: defaultSettings, Metrics: current})
	if alert.Status != RuleUnsupported || len(alert.Conditions) != 0 {
		t.Fatalf("unsupported GPU observation produced a healthy/active alert verdict: %+v", alert)
	}
	report, err := NewReportService(&config.Config{}, repo, WithReportClock(NewStubClock(now))).GenerateReport(ctx, "daily")
	if err != nil {
		t.Fatal(err)
	}
	for _, coverage := range report.SignalCoverage {
		if coverage.Signal == "gpu_usage" {
			if coverage.StateCounts["measured"] != 1 || coverage.StateCounts["unsupported"] != 1 || coverage.MeasuredSamples != 1 {
				t.Fatalf("report lost GPU gap/zero distinction: %+v", coverage)
			}
			return
		}
	}
	t.Fatal("report omitted GPU usage coverage")
}

func TestSwapStockObservationSurvivesStorageHistoryAndReports(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 8, 18, 30, 0, 0, time.UTC)
	repo := memory.NewRepository()
	svc := NewMonitorService(&config.Config{}, repo, infrastructure.NewStaticProvider(), WithMonitorClock(NewStubClock(now)))
	measuredAt := now.Add(-time.Minute)
	svc.persistMetricCycle(ctx, "swap-measured", measuredAt, []*collectors.MetricData{{
		CollectorName: "memory", Timestamp: measuredAt, Tags: map[string]string{"source": "fixture/proc-meminfo"}, Values: map[string]interface{}{
			"status": "measured", "usage_percent": float64(42),
			"swap":              map[string]interface{}{"percent": float64(82), "total": int64(1000), "used": int64(820)},
			"swap_used_percent": float64(82), "swap_used_percent_status": "measured",
			"swap_used_percent_provenance": "fixture/proc-meminfo", "swap_used_percent_observed_at": measuredAt,
		},
	}})
	missingAt := now.Add(-30 * time.Second)
	svc.persistMetricCycle(ctx, "swap-capacity-unavailable", missingAt, []*collectors.MetricData{{
		CollectorName: "memory", Timestamp: missingAt, Tags: map[string]string{"source": "fixture/proc-meminfo"}, Values: map[string]interface{}{
			"status": "measured", "usage_percent": float64(42),
			"swap_used_percent": float64(0), "swap_used_percent_status": "unsupported",
			"swap_used_percent_reason":     "native swap capacity is unavailable",
			"swap_used_percent_provenance": "fixture/proc-meminfo",
		},
	}})

	current, err := repo.GetLatestMetrics(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if current.SwapState.Status != "unsupported" || current.SwapUsage != nil || !current.SwapState.ObservedAt.IsZero() {
		t.Fatalf("latest unsupported swap was projected as a real zero: state=%+v value=%v", current.SwapState, current.SwapUsage)
	}
	timeline, err := svc.GetMetricsTimeline(ctx, 120, 1)
	if err != nil || len(timeline.Samples) != 2 {
		t.Fatalf("swap timeline = %+v, err=%v; want both source cycles", timeline, err)
	}
	if timeline.Samples[0].SwapState.Status != "measured" || timeline.Samples[0].SwapState.Value != 82 || timeline.Samples[0].SwapState.Provenance != "fixture/proc-meminfo" || !timeline.Samples[0].SwapState.ObservedAt.Equal(measuredAt) {
		t.Fatalf("measured swap evidence was lost from history: %+v", timeline.Samples[0].SwapState)
	}
	if timeline.Samples[1].SwapState.Status != "unsupported" || !timeline.Samples[1].SwapState.ObservedAt.IsZero() {
		t.Fatalf("unsupported swap history lost its gap: %+v", timeline.Samples[1].SwapState)
	}
	report, err := NewReportService(&config.Config{}, repo, WithReportClock(NewStubClock(now))).GenerateReport(ctx, "daily")
	if err != nil {
		t.Fatal(err)
	}
	for _, coverage := range report.SignalCoverage {
		if coverage.Signal == "swap_usage" {
			if coverage.StateCounts["measured"] != 1 || coverage.StateCounts["unsupported"] != 1 || coverage.MeasuredSamples != 1 || coverage.UnavailableSamples != 1 {
				t.Fatalf("report merged measured swap and missing capacity: %+v", coverage)
			}
			return
		}
	}
	t.Fatal("report omitted swap-usage coverage")
}

func TestOnDemandMetricsDoNotResampleStatefulCollectors(t *testing.T) {
	cfg := &config.Config{Monitoring: config.MonitoringConfig{MetricsInterval: time.Second}}
	repo := memory.NewRepository()
	var calls atomic.Int32
	collector := &countingMetricCollector{BaseCollector: collectors.NewBaseCollector("cpu", time.Second), calls: &calls}
	svc := NewMonitorService(cfg, repo, infrastructure.NewStaticProvider(), WithCollectors(collector))

	before, err := svc.GetCurrentMetricsFresh(context.Background())
	if err != nil {
		t.Fatalf("initial current metrics: %v", err)
	}
	if before.CPUState.Status != "not_yet_sampled" {
		t.Fatalf("initial CPU state = %q, want not_yet_sampled", before.CPUState.Status)
	}
	if calls.Load() != 0 {
		t.Fatalf("on-demand read invoked collector %d times", calls.Load())
	}

	svc.collectMetrics()
	after, err := svc.GetCurrentMetricsFresh(context.Background())
	if err != nil {
		t.Fatalf("current metrics after cycle: %v", err)
	}
	if after.CPUState.Status != "measured" || after.CPUUsage != 42 {
		t.Fatalf("after cycle CPU = %#v, want measured 42", after.CPUState)
	}
	if calls.Load() != 1 {
		t.Fatalf("scheduler invoked collector %d times, want 1", calls.Load())
	}
	if _, err := svc.GetDetailedMetrics(context.Background()); err != nil {
		t.Fatalf("detailed metrics: %v", err)
	}
	if calls.Load() != 1 {
		t.Fatalf("detailed read resampled collector %d times, want scheduler-only sampling", calls.Load())
	}
}

type fixedProcessSnapshotCollector struct {
	collectors.BaseCollector
	data *collectors.MetricData
}

func (c *fixedProcessSnapshotCollector) Collect(context.Context) (*collectors.MetricData, error) {
	return c.data, nil
}

func TestProcessHealthReportsTypedCountsAndUnsupportedLeakDetection(t *testing.T) {
	ctx := context.Background()
	at := time.Date(2026, 12, 8, 15, 30, 0, 0, time.UTC)
	collector := &fixedProcessSnapshotCollector{
		BaseCollector: collectors.NewBaseCollector("process", time.Minute),
		data: &collectors.MetricData{
			CollectorName: "process", Timestamp: at, Values: map[string]interface{}{
				"process_health":          map[string]interface{}{"total_count": 0, "zombie_count": 0},
				"zombie_processes":        []map[string]interface{}{},
				"high_thread_count":       []map[string]interface{}{},
				"high_thread_count_total": 0,
			},
		},
	}
	svc := NewMonitorService(&config.Config{}, memory.NewRepository(), infrastructure.NewStaticProvider(), WithCollectors(collector), WithMonitorClock(NewStubClock(at)))
	got, err := svc.GetProcessMonitorData(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !got.Timestamp.Equal(at) {
		t.Fatalf("process snapshot timestamp = %s, want source time %s", got.Timestamp, at)
	}
	if got.ProcessHealth.TotalProcessCount.FreshnessBudgetSeconds != 120 {
		t.Fatalf("process freshness budget = %v, want two 60-second collection intervals", got.ProcessHealth.TotalProcessCount.FreshnessBudgetSeconds)
	}
	if got.ProcessHealth.TotalProcessCount.Status != "measured" || got.ProcessHealth.TotalProcessCount.Value != 0 || got.ProcessHealth.TotalProcessCount.Units != "processes" || got.ProcessHealth.TotalProcessCount.Provenance != collectors.ProcessSignalSource || !got.ProcessHealth.TotalProcessCount.ObservedAt.Equal(at) {
		t.Fatalf("typed total process count lost measured zero/source time: %+v", got.ProcessHealth.TotalProcessCount)
	}
	if got.ProcessHealth.ZombieCount.Status != "measured" || got.ProcessHealth.ZombieCount.Value != 0 || got.ProcessHealth.ZombieCount.Units != "processes" || got.ProcessHealth.ZombieCount.Provenance != collectors.ProcessSignalSource {
		t.Fatalf("typed zombie count lost measured zero: %+v", got.ProcessHealth.ZombieCount)
	}
	if got.ProcessHealth.HighThreadProcessCount.Status != "measured" || got.ProcessHealth.HighThreadProcessCount.Value != 0 || got.ProcessHealth.HighThreadProcessCount.Units != "processes" || got.ProcessHealth.HighThreadProcessCount.Provenance != collectors.ProcessSignalSource {
		t.Fatalf("typed high-thread count lost measured zero: %+v", got.ProcessHealth.HighThreadProcessCount)
	}
	if got.ProcessHealth.LeakCandidateCount.Status != "unsupported" || got.ProcessHealth.LeakCandidateCount.Value != 0 || got.ProcessHealth.LeakCandidateCount.Units != "processes" || got.ProcessHealth.LeakCandidateCount.Provenance != collectors.ProcessSignalSource {
		t.Fatalf("unimplemented leak detector was represented as an empty healthy list: %+v", got.ProcessHealth.LeakCandidateCount)
	}
	health := collector.data.Values["process_health"].(map[string]interface{})
	health["zombie_count_status"] = "unsupported"
	health["zombie_count_reason"] = "Windows process snapshots do not expose the Unix zombie state"
	got, err = svc.GetProcessMonitorData(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if got.ProcessHealth.ZombieCount.Status != "unsupported" || got.ProcessHealth.ZombieCount.Value != 0 {
		t.Fatalf("unsupported Windows zombie state became a measured zero: %+v", got.ProcessHealth.ZombieCount)
	}
}

func TestProcessMonitorAndHistoryShareFailClosedCountProjection(t *testing.T) {
	at := time.Date(2026, 12, 8, 15, 45, 0, 0, time.UTC)
	cases := []struct {
		name   string
		values map[string]interface{}
	}{
		{"failed status with zero", map[string]interface{}{"process_health": map[string]interface{}{"total_count": 8, "zombie_count": 0, "zombie_count_status": "failed"}, "high_thread_count_total": 1}},
		{"negative zombie count", map[string]interface{}{"process_health": map[string]interface{}{"total_count": 8, "zombie_count": -1, "zombie_count_status": "measured"}, "high_thread_count_total": 1}},
		{"fractional high thread count", map[string]interface{}{"process_health": map[string]interface{}{"total_count": 8}, "high_thread_count_total": 1.5}},
		{"missing measured zombie count", map[string]interface{}{"process_health": map[string]interface{}{"total_count": 8, "zombie_count_status": "measured"}}},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			collector := &fixedProcessSnapshotCollector{BaseCollector: collectors.NewBaseCollector("process", time.Minute), data: &collectors.MetricData{CollectorName: "process", Timestamp: at, Values: test.values}}
			svc := NewMonitorService(&config.Config{}, memory.NewRepository(), infrastructure.NewStaticProvider(), WithCollectors(collector), WithMonitorClock(NewStubClock(at)))
			current, err := svc.GetProcessMonitorData(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			history := &models.MetricsResponse{}
			repository.HydrateMetricObservation(history, "process-cycle", at, "process", test.values)
			pairs := [][2]models.MetricState{
				{current.ProcessHealth.TotalProcessCount, history.ProcessTotalCount},
				{current.ProcessHealth.ZombieCount, history.ProcessZombieCount},
				{current.ProcessHealth.HighThreadProcessCount, history.ProcessHighThreadCount},
			}
			for i, pair := range pairs {
				if pair[0].Status != pair[1].Status || pair[0].Value != pair[1].Value {
					t.Errorf("count[%d] differs between current and history: current=%+v history=%+v", i, pair[0], pair[1])
				}
			}
			if current.ProcessHealth.ZombieCount.Status == "measured" && (test.name == "failed status with zero" || test.name == "negative zombie count" || test.name == "missing measured zombie count") {
				t.Errorf("invalid zombie observation appeared measured: %+v", current.ProcessHealth.ZombieCount)
			}
			if current.ProcessHealth.HighThreadProcessCount.Status == "measured" && test.name == "fractional high thread count" {
				t.Errorf("fractional count appeared measured: %+v", current.ProcessHealth.HighThreadProcessCount)
			}
		})
	}
}

func TestProcessSnapshotTimeSurvivesMetricsTimelineRead(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 8, 15, 50, 0, 0, time.UTC)
	cycleAt, snapshotAt := now.Add(-10*time.Second), now.Add(-7*time.Second)
	repo := memory.NewRepository()
	err := repo.SaveMetricCycle(ctx, "timeline-process", cycleAt, []repository.MetricObservation{{
		CollectorName: "process",
		Values: map[string]interface{}{
			"status": "measured", "source": collectors.ProcessSignalSource,
			"process_snapshot_observed_at": snapshotAt.Format(time.RFC3339Nano),
			"process_health":               map[string]interface{}{"total_count": 9, "zombie_count": 0, "zombie_count_status": "unsupported", "zombie_count_reason": "state unavailable"},
			"high_thread_count_total":      1,
		},
	}})
	if err != nil {
		t.Fatal(err)
	}
	svc := NewMonitorService(&config.Config{}, repo, infrastructure.NewStaticProvider(), WithMonitorClock(NewStubClock(now)))
	timeline, err := svc.GetMetricsTimeline(ctx, 60, 5)
	if err != nil || len(timeline.Samples) == 0 {
		t.Fatalf("timeline samples=%d error=%v", len(timeline.Samples), err)
	}
	var sample *models.MetricTimelineSample
	for i := range timeline.Samples {
		if timeline.Samples[i].CycleID == "timeline-process" {
			sample = &timeline.Samples[i]
			break
		}
	}
	if sample == nil {
		t.Fatalf("process cycle absent from timeline: %+v", timeline.Samples)
	}
	if !sample.Timestamp.Equal(cycleAt) || !sample.ProcessTotalCount.ObservedAt.Equal(snapshotAt) || sample.ProcessTotalCount.Status != "measured" {
		t.Fatalf("cycle and native snapshot times were merged or lost: %+v", sample.ProcessTotalCount)
	}
	if sample.ProcessZombieCount.Status != "unsupported" || sample.ProcessZombieCount.Value != 0 {
		t.Fatalf("timeline promoted unsupported zero: %+v", sample.ProcessZombieCount)
	}
}

func TestMissingProcessSnapshotHasNoFabricatedTimeOrMeasuredCounts(t *testing.T) {
	collector := &fixedProcessSnapshotCollector{BaseCollector: collectors.NewBaseCollector("process", time.Minute)}
	svc := NewMonitorService(&config.Config{}, memory.NewRepository(), infrastructure.NewStaticProvider(), WithCollectors(collector))
	got, err := svc.GetProcessMonitorData(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !got.Timestamp.IsZero() {
		t.Fatalf("missing process snapshot received fabricated time %s", got.Timestamp)
	}
	for name, state := range map[string]models.MetricState{
		"total":  got.ProcessHealth.TotalProcessCount,
		"zombie": got.ProcessHealth.ZombieCount,
		"leak":   got.ProcessHealth.LeakCandidateCount,
	} {
		if state.Status != "not_yet_sampled" || state.Units != "processes" || !state.ObservedAt.IsZero() {
			t.Errorf("missing %s state = %+v, want not_yet_sampled without time", name, state)
		}
	}
}

func TestUpdateLatestSnapshotPreservesCollectorsSkippedByCadence(t *testing.T) {
	cfg := &config.Config{Monitoring: config.MonitoringConfig{MetricsInterval: time.Second}}
	svc := NewMonitorService(cfg, memory.NewRepository(), infrastructure.NewStaticProvider())
	firstObserved := time.Date(2026, time.August, 21, 12, 0, 0, 0, time.UTC)
	secondObserved := firstObserved.Add(10 * time.Second)
	svc.clock = NewStubClock(secondObserved)

	disk := &collectors.MetricData{
		CollectorName: "disk",
		Timestamp:     firstObserved,
		Values: map[string]interface{}{"usage": map[string]interface{}{
			"used": int64(70), "total": int64(100), "available": int64(30), "percent": float64(70),
		}},
		Tags: map[string]string{"source": "test disk"},
	}
	svc.updateLatestSnapshot("cycle-disk", firstObserved, []*collectors.MetricData{disk})

	// The next scheduler tick only collects CPU. Disk must remain the last
	// measured value instead of falling back to the response type's zero value.
	cpu := &collectors.MetricData{
		CollectorName: "cpu",
		Timestamp:     secondObserved,
		Values:        map[string]interface{}{"status": "measured", "usage_percent": float64(23)},
		Tags:          map[string]string{"source": "test cpu"},
	}
	svc.updateLatestSnapshot("cycle-cpu", secondObserved, []*collectors.MetricData{cpu})

	got, err := svc.GetCurrentMetricsFresh(context.Background())
	if err != nil {
		t.Fatalf("read merged snapshot: %v", err)
	}
	if got.CPUState.Status != "measured" || got.CPUUsage != 23 {
		t.Fatalf("CPU snapshot = %#v, want measured 23", got.CPUState)
	}
	if got.DiskState.Status != "measured" || got.DiskUsage != 70 {
		t.Fatalf("disk snapshot = %#v, want preserved measured 70 within disk cadence", got.DiskState)
	}
	if got.DiskState.CycleID != "cycle-disk" || !got.DiskState.ObservedAt.Equal(firstObserved) {
		t.Fatalf("disk provenance = %#v, want original observation", got.DiskState)
	}
}

func TestCurrentSnapshotMarksNetworkRatesStaleAndMissingTimestampFailed(t *testing.T) {
	now := time.Date(2026, 12, 7, 20, 0, 0, 0, time.UTC)
	svc := NewMonitorService(&config.Config{Monitoring: config.MonitoringConfig{MetricsInterval: 10 * time.Second}}, memory.NewRepository(), infrastructure.NewStaticProvider())
	svc.clock = NewStubClock(now)
	svc.latestSnapshot = &models.MetricsResponse{
		Timestamp:              now,
		NetworkEstablishedRate: models.MetricState{Status: "measured", Value: 1, Units: "connections/second", ObservedAt: now.Add(-21 * time.Second)},
		NetworkTimeWaitRate:    models.MetricState{Status: "measured", Value: 0, Units: "connections/second"},
		NetworkCloseWaitRate:   models.MetricState{Status: "measured", Value: 5, Units: "connections/second", ObservedAt: now.Add(time.Second)},
		CPUState:               models.MetricState{Status: "measured", Value: 20, Units: "percent", ObservedAt: now.Add(-time.Second)},
	}
	got, err := svc.GetCurrentMetricsFresh(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if got.NetworkEstablishedRate.Status != "stale" || got.NetworkEstablishedRate.Reason == "" {
		t.Errorf("old network rate remains healthy: %+v", got.NetworkEstablishedRate)
	}
	if got.NetworkTimeWaitRate.Status != "failed" || got.NetworkTimeWaitRate.Reason == "" {
		t.Errorf("timestamp-free measured rate remains healthy: %+v", got.NetworkTimeWaitRate)
	}
	if got.NetworkCloseWaitRate.Status != "failed" || got.NetworkCloseWaitRate.Value != 0 || got.NetworkCloseWaitRate.Reason == "" {
		t.Errorf("future network rate remains healthy: %+v", got.NetworkCloseWaitRate)
	}
	if got.CPUState.Status != "measured" || got.CPUState.FreshnessSeconds != 1 || got.CPUState.FreshnessBudgetSeconds != 20 {
		t.Errorf("fresh reading lost state or age: %+v", got.CPUState)
	}
}

func TestDetailedNetworkEvidenceCannotRemainHealthyPastCollectorCadence(t *testing.T) {
	now := time.Date(2026, 12, 7, 20, 0, 0, 0, time.UTC)
	svc := NewMonitorService(&config.Config{Monitoring: config.MonitoringConfig{MetricsInterval: 10 * time.Second}}, memory.NewRepository(), infrastructure.NewStaticProvider())
	svc.clock = NewStubClock(now)
	observedAt := now.Add(-21 * time.Second)
	network := &models.NetworkMetrics{
		BandwidthIn:     models.MetricState{Status: "measured", Value: 0, Units: "Mbps", ObservedAt: observedAt},
		EstablishedRate: models.MetricState{Status: "measured", Value: 1, Units: "connections/second", ObservedAt: observedAt},
		Capabilities:    models.NetworkCapabilities{TCPStates: models.MetricState{Status: "measured", Value: 1, ObservedAt: observedAt}},
		Interfaces: []models.NetworkInterface{{
			ReceivedBytes:           models.MetricState{Status: "measured", Value: 1, Units: "bytes", ObservedAt: now.Add(time.Second)},
			ReceivePacketsPerSecond: models.MetricState{Status: "measured", Value: 2, Units: "packets/second", ObservedAt: observedAt},
		}},
	}
	svc.markNetworkDetailsStale(network, &collectors.MetricData{Timestamp: observedAt})
	if network.BandwidthIn.Status != "stale" || network.EstablishedRate.Status != "stale" || network.Capabilities.TCPStates.Status != "stale" {
		t.Fatalf("old detailed network evidence remains healthy: bandwidth=%+v rate=%+v capability=%+v", network.BandwidthIn, network.EstablishedRate, network.Capabilities.TCPStates)
	}
	if got := network.Interfaces[0].ReceivedBytes; got.Status != "failed" || got.Value != 0 || got.Reason == "" {
		t.Fatalf("future interface counter remains healthy: %+v", got)
	}
	if got := network.Interfaces[0].ReceivePacketsPerSecond; got.Status != "stale" || got.Value != 2 || got.FreshnessSeconds != 21 {
		t.Fatalf("old interface packet rate lacks stale evidence: %+v", got)
	}
}

func TestCurrentInterfaceRateHistoryCannotRemainHealthyPastCollectorCadence(t *testing.T) {
	now := time.Date(2026, 12, 8, 2, 0, 0, 0, time.UTC)
	svc := NewMonitorService(&config.Config{Monitoring: config.MonitoringConfig{MetricsInterval: 10 * time.Second}}, memory.NewRepository(), infrastructure.NewStaticProvider())
	svc.clock = NewStubClock(now)
	metrics := &models.MetricsResponse{NetworkInterfaces: []models.NetworkInterface{{Name: "eth0", ReceivePacketsPerSecond: models.MetricState{Status: "measured", Value: 3, Units: "packets/second", ObservedAt: now.Add(-21 * time.Second)}}}}
	svc.markStale(metrics)
	if got := metrics.NetworkInterfaces[0].ReceivePacketsPerSecond; got.Status != "stale" || got.FreshnessSeconds != 21 {
		t.Fatalf("stale interface rate remained healthy or lost its age: %+v", got)
	}
}

func TestUpdateLatestSnapshotCarriesFreshGPUProcessInventoryIntoAlerts(t *testing.T) {
	cycleAt := time.Date(2026, 12, 4, 18, 0, 0, 0, time.UTC)
	processAt := cycleAt.Add(400 * time.Millisecond)
	svc := NewMonitorService(&config.Config{Monitoring: config.MonitoringConfig{MetricsInterval: time.Second}}, memory.NewRepository(), infrastructure.NewStaticProvider(), WithMonitorClock(NewStubClock(processAt)))
	gpu := &collectors.MetricData{
		CollectorName: "gpu",
		Timestamp:     cycleAt,
		Values: map[string]interface{}{
			"total_usage_percent":   64.0,
			"processes_status":      "ok",
			"processes_count":       3,
			"processes_provenance":  "hostinventory/nvidia_gpu_processes",
			"processes_observed_at": processAt.Format(time.RFC3339Nano),
		},
	}
	svc.updateLatestSnapshot("gpu-cycle", cycleAt, []*collectors.MetricData{gpu})
	got, err := svc.GetCurrentMetricsFresh(context.Background())
	if err != nil {
		t.Fatalf("read current metrics: %v", err)
	}
	if got.GPUProcessesState.Status != "measured" || got.GPUProcessesState.Value != 3 || !got.GPUProcessesState.ObservedAt.Equal(processAt) || got.GPUProcessesState.Provenance != "hostinventory/nvidia_gpu_processes" {
		t.Fatalf("GPU process witness = %#v, want three observed rows and complete fresh inventory from its query completion", got.GPUProcessesState)
	}
}

type countingMetricCollector struct {
	collectors.BaseCollector
	calls *atomic.Int32
}

type scriptedIncidentCollector struct {
	collectors.BaseCollector
	values     []map[string]interface{}
	index      int
	observedAt time.Time
	source     string
}

func (c *scriptedIncidentCollector) Collect(context.Context) (*collectors.MetricData, error) {
	if c.index >= len(c.values) || c.values[c.index] == nil {
		c.index++
		return nil, errors.New("collector lost its host source")
	}
	values := c.values[c.index]
	c.index++
	source := c.source
	if source == "" {
		source = "host/proc-stat"
	}
	return &collectors.MetricData{CollectorName: c.GetName(), Timestamp: c.observedAt, Tags: map[string]string{"source": source}, Values: values}, nil
}

func TestIncidentReplayPersistsRecoveryAndKeepsCollectorLossUnknown(t *testing.T) {
	fixtureBytes, err := os.ReadFile("../../../bas/presentation/combined-machine-replay.json")
	if err != nil {
		t.Fatalf("read shared combined replay fixture: %v", err)
	}
	var replay struct {
		Origin string `json:"origin"`
		Events []struct {
			At         string  `json:"at"`
			Type       string  `json:"type"`
			Host       string  `json:"host"`
			Cycle      string  `json:"cycle"`
			Value      float64 `json:"value"`
			Source     string  `json:"source"`
			Unit       string  `json:"unit"`
			Reason     string  `json:"reason"`
			Capability string  `json:"capability"`
		} `json:"events"`
	}
	if err := json.Unmarshal(fixtureBytes, &replay); err != nil {
		t.Fatalf("decode shared combined replay fixture: %v", err)
	}
	start, err := time.Parse(time.RFC3339Nano, replay.Origin)
	if err != nil {
		t.Fatalf("parse replay origin: %v", err)
	}
	var incident, recovery *struct {
		At         string  `json:"at"`
		Type       string  `json:"type"`
		Host       string  `json:"host"`
		Cycle      string  `json:"cycle"`
		Value      float64 `json:"value"`
		Source     string  `json:"source"`
		Unit       string  `json:"unit"`
		Reason     string  `json:"reason"`
		Capability string  `json:"capability"`
	}
	for i := range replay.Events {
		event := &replay.Events[i]
		if event.Host == "machine-a" && event.Cycle == "a-1" && event.Type == "sample" {
			incident = event
		}
		if event.Host == "machine-a" && event.Cycle == "a-5" && event.Type == "sample" {
			recovery = event
		}
	}
	if incident == nil || recovery == nil || recovery.At != "2026-12-01T12:00:37.000Z" || incident.Capability != "cpu.counters" || recovery.Capability != incident.Capability {
		t.Fatalf("shared replay lacks its incident/recovery witnesses: incident=%+v recovery=%+v", incident, recovery)
	}
	clock := NewStubClock(start)
	dbPath := filepath.Join(t.TempDir(), "incident-replay.db")
	repo, err := sqlite.NewRepository(dbPath)
	if err != nil {
		t.Fatalf("open incident repository: %v", err)
	}
	t.Cleanup(func() {
		if repo != nil {
			_ = repo.Close()
		}
	})
	collector := &scriptedIncidentCollector{
		BaseCollector: collectors.NewBaseCollector("cpu", time.Second),
		source:        incident.Source,
		values: []map[string]interface{}{
			{"usage_percent": incident.Value, "status": "measured", "source": incident.Source, "unit": incident.Unit},
			nil,
			{"usage_percent": recovery.Value, "status": "measured", "source": recovery.Source, "unit": recovery.Unit},
			{"usage_percent": recovery.Value, "status": "measured", "source": recovery.Source, "unit": recovery.Unit},
		},
	}
	svc := NewMonitorService(&config.Config{Monitoring: config.MonitoringConfig{MetricsInterval: time.Second}}, repo,
		infrastructure.NewStaticProvider(), WithMonitorClock(clock), WithCollectors(collector))
	t.Cleanup(svc.cancel)
	settings := NewSettingsManager(WithSettingsConfigStore(NewMemoryConfigStore()), WithSettingsClock(clock))
	activeSettings := settings.GetSettings()
	activeSettings.Active = true
	activeSettings.MetricCollectionInterval = 1
	activeSettings.AlertSustainSeconds = 1
	if err := settings.UpdateSettings(activeSettings); err != nil {
		t.Fatalf("activate alert evaluation: %v", err)
	}
	alertService := NewAlertService(&config.Config{}, repo, WithAlertClock(clock))
	evaluator := NewAlertEvaluator(settings, svc, repo, alertService, nil,
		WithAlertEvaluatorClock(clock), WithAlertRules(cpuUsageRule{}))

	// Start an alert from the high observation, then lose the collector. The
	// evaluator must retain the open condition through unknown evidence and
	// resolve only after a full fresh recovery sustain interval.
	collector.observedAt = clock.Now()
	svc.collectMetrics()
	evaluator.RunOnce(context.Background())
	clock.Set(start.Add(time.Second))
	evaluator.RunOnce(context.Background())
	clock.Set(start.Add(4 * time.Second))
	collector.observedAt = clock.Now()
	svc.collectMetrics()
	evaluator.RunOnce(context.Background())
	open, err := repo.ListAlerts(context.Background(), repository.AlertFilter{Type: ConditionAlertType, Status: "active"})
	if err != nil || len(open) != 1 || open[0].Details["rule_id"] != RuleCPUUsage {
		t.Fatalf("alert after collector loss = %+v, err=%v; want original CPU alert still open", open, err)
	}
	clock.Set(start.Add(37 * time.Second))
	collector.observedAt = clock.Now()
	svc.collectMetrics()
	evaluator.RunOnce(context.Background())
	clock.Set(start.Add(38 * time.Second))
	collector.observedAt = clock.Now()
	svc.collectMetrics()
	evaluator.RunOnce(context.Background())
	open, err = repo.ListAlerts(context.Background(), repository.AlertFilter{Type: ConditionAlertType, Status: "active"})
	if err != nil || len(open) != 0 {
		t.Fatalf("alert after sustained recovery = %+v, err=%v; want resolved", open, err)
	}
	if err := repo.Close(); err != nil {
		t.Fatalf("close incident repository before restart: %v", err)
	}
	repo = nil
	reopenedRepo, err := sqlite.NewRepository(dbPath)
	if err != nil {
		t.Fatalf("reopen incident repository: %v", err)
	}
	t.Cleanup(func() { _ = reopenedRepo.Close() })
	// Continue all historical and report reads from a fresh connection so this
	// replay proves the evidence crossed the durable storage boundary.
	svc.repo = reopenedRepo

	timeline, err := svc.GetMetricsTimeline(context.Background(), 60, 1)
	if err != nil {
		t.Fatalf("timeline: %v", err)
	}
	if len(timeline.Samples) != 4 {
		t.Fatalf("timeline samples = %d, want 4", len(timeline.Samples))
	}
	if timeline.Samples[0].CPUState.Status != "measured" || timeline.Samples[0].CPUUsage != incident.Value {
		t.Fatalf("incident evidence = %#v", timeline.Samples[0].CPUState)
	}
	if timeline.Samples[1].CPUState.Status != "failed" || timeline.Samples[1].CPUState.Reason == "" {
		t.Fatalf("lost collector projected as healthy: %#v", timeline.Samples[1].CPUState)
	}
	if timeline.Samples[2].CPUState.Status != "measured" || timeline.Samples[2].CPUUsage != recovery.Value || timeline.Samples[3].CPUState.Status != "measured" || timeline.Samples[3].CPUUsage != recovery.Value {
		t.Fatalf("recovery evidence = %#v, %#v", timeline.Samples[2].CPUState, timeline.Samples[3].CPUState)
	}
	for i, sample := range timeline.Samples {
		if sample.CPUState.Provenance != incident.Source && i != 1 {
			t.Fatalf("sample %d lost CPU source: %#v", i, sample.CPUState)
		}
	}

	report, err := NewReportService(&config.Config{}, reopenedRepo, WithReportClock(NewStubClock(start.Add(48*time.Second)))).GenerateReport(context.Background(), "daily")
	if err != nil {
		t.Fatalf("report: %v", err)
	}
	if report.ExecutiveSummary.OverallHealth == "healthy" {
		t.Fatalf("report called incident and collector loss healthy: %#v", report.ExecutiveSummary)
	}
	if len(report.Alerts) != 1 {
		t.Fatalf("report alerts = %d, want the persisted CPU condition", len(report.Alerts))
	}
	alertEvidence := report.Alerts[0]
	if alertEvidence.ObservationSource != incident.Source || alertEvidence.ObservationUnits != incident.Unit || alertEvidence.ObservationCycleID == "" || alertEvidence.ObservationAt == nil {
		t.Fatalf("report lost alert observation witness: %+v", alertEvidence)
	}
}

func TestPerMachineIncidentIsolationAndRecoveryWithHealthyControl(t *testing.T) {
	ctx := context.Background()
	start := time.Date(2026, 12, 8, 14, 0, 0, 0, time.UTC)
	makeMachine := func(name string, values []map[string]interface{}) (*MonitorService, *sqlite.Repository, *StubClock, *AlertEvaluator, *scriptedIncidentCollector) {
		t.Helper()
		clock := NewStubClock(start)
		repo, err := sqlite.NewRepository(filepath.Join(t.TempDir(), name+".db"))
		if err != nil {
			t.Fatalf("open %s repository: %v", name, err)
		}
		collector := &scriptedIncidentCollector{
			BaseCollector: collectors.NewBaseCollector("cpu", time.Second),
			values:        values, observedAt: start, source: name + "/proc-stat",
		}
		svc := NewMonitorService(&config.Config{Monitoring: config.MonitoringConfig{MetricsInterval: time.Second}}, repo,
			infrastructure.NewStaticProvider(), WithMonitorClock(clock), WithCollectors(collector))
		settings := NewSettingsManager(WithSettingsConfigStore(NewMemoryConfigStore()), WithSettingsClock(clock))
		active := settings.GetSettings()
		active.Active = true
		active.MetricCollectionInterval = 1
		active.AlertSustainSeconds = 1
		if err := settings.UpdateSettings(active); err != nil {
			t.Fatalf("activate %s alert evaluation: %v", name, err)
		}
		alerts := NewAlertService(&config.Config{}, repo, WithAlertClock(clock))
		evaluator := NewAlertEvaluator(settings, svc, repo, alerts, nil,
			WithAlertEvaluatorClock(clock), WithAlertRules(cpuUsageRule{}))
		t.Cleanup(func() {
			svc.cancel()
			if repo != nil {
				_ = repo.Close()
			}
		})
		return svc, repo, clock, evaluator, collector
	}
	incidentValues := []map[string]interface{}{
		{"usage_percent": float64(96), "status": "measured", "source": "machine-a/proc-stat", "unit": "percent"},
		nil,
		{"usage_percent": float64(24), "status": "measured", "source": "machine-a/proc-stat", "unit": "percent"},
		{"usage_percent": float64(24), "status": "measured", "source": "machine-a/proc-stat", "unit": "percent"},
	}
	controlValues := []map[string]interface{}{
		{"usage_percent": float64(22), "status": "measured", "source": "machine-b/proc-stat", "unit": "percent"},
		{"usage_percent": float64(22), "status": "measured", "source": "machine-b/proc-stat", "unit": "percent"},
		{"usage_percent": float64(22), "status": "measured", "source": "machine-b/proc-stat", "unit": "percent"},
		{"usage_percent": float64(22), "status": "measured", "source": "machine-b/proc-stat", "unit": "percent"},
		{"usage_percent": float64(22), "status": "measured", "source": "machine-b/proc-stat", "unit": "percent"},
	}
	serviceA, repoA, clockA, evaluatorA, collectorA := makeMachine("machine-a", incidentValues)
	serviceB, repoB, clockB, evaluatorB, collectorB := makeMachine("machine-b", controlValues)

	for second := 0; second <= 4; second++ {
		at := start.Add(time.Duration(second) * time.Second)
		clockA.Set(at)
		clockB.Set(at)
		if second == 0 || second >= 2 {
			collectorA.observedAt = at
			serviceA.collectMetrics()
		}
		collectorB.observedAt = at
		serviceB.collectMetrics()
		evaluatorA.RunOnce(ctx)
		evaluatorB.RunOnce(ctx)
	}

	activeA, err := repoA.ListAlerts(ctx, repository.AlertFilter{Type: ConditionAlertType, Status: "active"})
	if err != nil || len(activeA) != 0 {
		t.Fatalf("machine A alert did not resolve after sustained recovery: alerts=%+v err=%v", activeA, err)
	}
	alertsB, err := repoB.ListAlerts(ctx, repository.AlertFilter{Type: ConditionAlertType})
	if err != nil || len(alertsB) != 0 {
		t.Fatalf("machine A incident contaminated machine B alert history: alerts=%+v err=%v", alertsB, err)
	}
	reportA, err := NewReportService(&config.Config{}, repoA, WithReportClock(NewStubClock(start.Add(10*time.Second)))).GenerateReport(ctx, "daily")
	if err != nil {
		t.Fatalf("machine A report: %v", err)
	}
	reportB, err := NewReportService(&config.Config{}, repoB, WithReportClock(NewStubClock(start.Add(10*time.Second)))).GenerateReport(ctx, "daily")
	if err != nil {
		t.Fatalf("machine B report: %v", err)
	}
	if len(reportA.Alerts) != 1 || len(reportB.Alerts) != 0 {
		t.Fatalf("machine-scoped reports crossed incident evidence: machine-a=%d alerts, machine-b=%d alerts", len(reportA.Alerts), len(reportB.Alerts))
	}
	if reportA.ExecutiveSummary.OverallHealth == "healthy" {
		t.Fatalf("machine A report concealed its incident: %+v", reportA.ExecutiveSummary)
	}
	if reportA.Alerts[0].ResolvedAt == nil || reportA.Alerts[0].ObservationSource != "machine-a/proc-stat" || reportA.Alerts[0].ObservationUnits != "percent" {
		t.Fatalf("machine A report lost resolved incident lifecycle or witness: %+v", reportA.Alerts[0])
	}

	for _, sample := range []struct {
		name string
		svc  *MonitorService
		want string
	}{
		{name: "machine A", svc: serviceA, want: "machine-a/proc-stat"},
		{name: "machine B", svc: serviceB, want: "machine-b/proc-stat"},
	} {
		timeline, err := sample.svc.GetMetricsTimeline(ctx, 30, 1)
		if err != nil {
			t.Fatalf("%s timeline: %v", sample.name, err)
		}
		if len(timeline.Samples) == 0 {
			t.Fatalf("%s timeline is empty", sample.name)
		}
		wantSamples := 4
		if sample.name == "machine B" {
			wantSamples = 5
		}
		if len(timeline.Samples) != wantSamples {
			t.Fatalf("%s timeline samples = %d, want %d", sample.name, len(timeline.Samples), wantSamples)
		}
		for _, row := range timeline.Samples {
			if row.CPUState.Status == "measured" && row.CPUState.Provenance != sample.want {
				t.Fatalf("%s timeline contains another host's source: %+v", sample.name, row.CPUState)
			}
		}
		if sample.name == "machine A" {
			if timeline.Samples[0].CPUState.Status != "measured" || timeline.Samples[0].CPUUsage != 96 {
				t.Fatalf("machine A lost its incident sample: %+v", timeline.Samples[0])
			}
			if timeline.Samples[1].CPUState.Status != "failed" || timeline.Samples[1].CPUState.Value != 0 {
				t.Fatalf("machine A collector loss appeared healthy: %+v", timeline.Samples[1])
			}
			for i := 2; i < 4; i++ {
				row := timeline.Samples[i]
				if row.CPUState.Status != "measured" || row.CPUUsage != 24 || row.CPUState.Provenance != sample.want || !row.Timestamp.After(timeline.Samples[1].Timestamp) {
					t.Fatalf("machine A recovery sample %d is not fresh measured evidence: %+v", i, row.CPUState)
				}
			}
		} else {
			for _, row := range timeline.Samples {
				if row.CPUState.Status != "measured" || row.CPUUsage != 22 {
					t.Fatalf("machine B control was affected by machine A: %+v", row.CPUState)
				}
			}
		}
	}
}

func (c *countingMetricCollector) Collect(context.Context) (*collectors.MetricData, error) {
	c.calls.Add(1)
	return &collectors.MetricData{
		CollectorName: c.GetName(),
		Timestamp:     time.Now(),
		Values:        map[string]interface{}{"usage_percent": float64(42)},
	}, nil
}

func TestMonitorService_CollectorRegistration(t *testing.T) {
	// Setup
	cfg := &config.Config{
		Monitoring: config.MonitoringConfig{
			MetricsInterval: 10 * time.Second,
		},
	}
	repo := memory.NewRepository()

	svc := NewMonitorService(cfg, repo, infrastructure.NewStaticProvider())

	// Test that collectors are registered
	if svc.collectors == nil {
		t.Error("Collectors not initialized")
	}

	// Check for expected collectors
	expectedCollectors := []string{"cpu", "memory", "network", "disk", "process"}
	for _, name := range expectedCollectors {
		collector, exists := svc.collectors.Get(name)
		if !exists {
			t.Errorf("Expected collector %s not registered", name)
		}
		if collector == nil {
			t.Errorf("Collector %s is nil", name)
		}
	}
}

func TestCollectorCostBudgetsCoverDefaultCollectorsWithHeadroom(t *testing.T) {
	names := []string{"cpu", "memory", "network", "disk", "process", "pressure", "gpu"}
	if err := ValidateCollectorCostBudgets(names, 10*time.Second); err != nil {
		t.Fatalf("default collector cost policy is not headroom-safe: %v", err)
	}
	if _, ok := collectorBudget("disk"); !ok {
		t.Fatal("disk collector has no declared cost budget")
	}
}

func TestCollectorCostBudgetsRejectUndeclaredCollector(t *testing.T) {
	if err := ValidateCollectorCostBudgets([]string{"cpu", "new-probe"}, 10*time.Second); err == nil {
		t.Fatal("expected undeclared collector to fail cost policy")
	}
}

func TestMonitorSelfMetricsFlagCycleWithoutHeadroom(t *testing.T) {
	cfg := &config.Config{Monitoring: config.MonitoringConfig{MetricsInterval: 10 * time.Second}}
	svc := NewMonitorService(cfg, memory.NewRepository(), infrastructure.NewStaticProvider())
	svc.recordCycleSelfMetrics(6*time.Second, 0, time.Now())
	metrics := svc.SelfMetrics()
	if metrics["headroom_ok"] != false {
		t.Fatalf("headroom_ok = %#v, want false", metrics["headroom_ok"])
	}
	if metrics["headroom_reason"] == "" {
		t.Fatal("headroom breach did not include a reason")
	}
}

func TestMonitorService_GetMetricsTimeline_Empty(t *testing.T) {
	cfg := &config.Config{
		Monitoring: config.MonitoringConfig{
			MetricsInterval: 10 * time.Second,
		},
	}
	repo := memory.NewRepository()
	svc := NewMonitorService(cfg, repo, infrastructure.NewStaticProvider())

	ctx := context.Background()
	timeline, err := svc.GetMetricsTimeline(ctx, 120, 5)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if timeline == nil {
		t.Fatal("expected non-nil timeline")
	}
	if timeline.WindowSeconds != 120 {
		t.Errorf("expected WindowSeconds=120, got %d", timeline.WindowSeconds)
	}
	if timeline.WindowStart.IsZero() || timeline.WindowEnd.Sub(timeline.WindowStart) != 120*time.Second {
		t.Errorf("invalid exact timeline bounds: %v to %v", timeline.WindowStart, timeline.WindowEnd)
	}
	if timeline.SampleIntervalSeconds != 5 {
		t.Errorf("expected SampleIntervalSeconds=5, got %d", timeline.SampleIntervalSeconds)
	}
	if len(timeline.Samples) != 0 {
		t.Errorf("expected 0 samples for empty repo, got %d", len(timeline.Samples))
	}
}

func TestMonitorService_GetMetricsTimeline_WithData(t *testing.T) {
	cfg := &config.Config{
		Monitoring: config.MonitoringConfig{
			MetricsInterval: 10 * time.Second,
		},
	}
	repo := memory.NewRepository()
	svc := NewMonitorService(cfg, repo, infrastructure.NewStaticProvider())

	ctx := context.Background()

	// Seed metrics
	_ = repo.SaveMetricCycle(ctx, "timeline-cpu", time.Now(), []repository.MetricObservation{{CollectorName: "cpu", Values: map[string]interface{}{"usage_percent": 42.5}}})
	_ = repo.SaveMetricCycle(ctx, "timeline-memory", time.Now(), []repository.MetricObservation{{CollectorName: "memory", Values: map[string]interface{}{"usage_percent": 65.3}}})
	_ = repo.SaveMetricCycle(ctx, "timeline-network", time.Now(), []repository.MetricObservation{{CollectorName: "network", Values: map[string]interface{}{"tcp_connections": 120}}})
	_ = repo.SaveMetricCycle(ctx, "timeline-disk", time.Now(), []repository.MetricObservation{{CollectorName: "disk", Values: map[string]interface{}{"usage": map[string]interface{}{"percent": 73.2}}}})

	timeline, err := svc.GetMetricsTimeline(ctx, 120, 5)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if timeline == nil {
		t.Fatal("expected non-nil timeline")
	}
	if len(timeline.Samples) == 0 {
		t.Error("expected at least 1 sample after seeding metrics")
	}
	var foundDisk bool
	for _, sample := range timeline.Samples {
		if sample.DiskUsageState.Status == "measured" {
			foundDisk = true
			if sample.DiskUsage != 73.2 {
				t.Errorf("disk usage = %v, want 73.2", sample.DiskUsage)
			}
		}
	}
	if !foundDisk {
		t.Fatal("disk usage observation was omitted from timeline")
	}
}

func TestMonitorService_GetMetricsTimelineIncludesPerInterfaceEvidence(t *testing.T) {
	ctx := context.Background()
	at := time.Now().UTC().Truncate(time.Second)
	repo := memory.NewRepository()
	err := repo.SaveMetricCycle(ctx, "interface-timeline-cycle", at, []repository.MetricObservation{{
		CollectorName: "network",
		Values: map[string]interface{}{
			"source": "linux /proc/net/dev all interfaces",
			"interfaces": []map[string]interface{}{{
				"name": "eth0", "up": true, "provenance": "linux /proc/net/dev interface row", "observed_at": at,
				"received_packets_per_second": float64(6.5), "received_packets_rate_status": "measured",
				"transmitted_packets_rate_status": "not_yet_sampled", "transmitted_packets_rate_reason": "waiting for baseline",
			}},
		},
	}})
	if err != nil {
		t.Fatal(err)
	}
	svc := NewMonitorService(&config.Config{Monitoring: config.MonitoringConfig{MetricsInterval: 10 * time.Second}}, repo, infrastructure.NewStaticProvider())
	timeline, err := svc.GetMetricsTimeline(ctx, 60, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(timeline.Samples) != 1 || len(timeline.Samples[0].NetworkInterfaces) != 1 {
		t.Fatalf("timeline lost interface identity: %+v", timeline.Samples)
	}
	iface := timeline.Samples[0].NetworkInterfaces[0]
	if iface.Name != "eth0" || iface.ReceivePacketsPerSecond.Status != "measured" || iface.ReceivePacketsPerSecond.Value != 6.5 || iface.ReceivePacketsPerSecond.Provenance != "linux /proc/net/dev interface row" || !iface.ReceivePacketsPerSecond.ObservedAt.Equal(at) {
		t.Errorf("measured packet rate witness lost in service timeline: %+v", iface.ReceivePacketsPerSecond)
	}
	if iface.TransmitPacketsPerSecond.Status != "not_yet_sampled" || iface.TransmitPacketsPerSecond.Reason != "waiting for baseline" {
		t.Errorf("pending packet rate state lost in service timeline: %+v", iface.TransmitPacketsPerSecond)
	}
}

func TestMetricsTimelineIncludesPersistedDiskIORatesAndFailureGaps(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 10, 30, 12, 0, 0, 0, time.UTC)
	repo := memory.NewRepository()
	measuredAt := now.Add(-20 * time.Second)
	failedAt := now.Add(-10 * time.Second)
	if err := repo.SaveMetricCycle(ctx, "disk-io-measured", measuredAt, []repository.MetricObservation{{
		CollectorName: "disk_io",
		Values: map[string]interface{}{
			"read_rate_status":      "measured",
			"read_rate":             0.0,
			"read_rate_units":       "MB/s",
			"read_rate_observed_at": measuredAt.Format(time.RFC3339Nano),
			"read_rate_provenance":  "physical disk counters",
			"write_rate_status":     "not_yet_sampled",
			"write_rate_reason":     "second counter sample is required",
			"write_rate_units":      "MB/s",
		},
	}}); err != nil {
		t.Fatal(err)
	}
	if err := repo.SaveMetricCycle(ctx, "disk-io-failed", failedAt, []repository.MetricObservation{{
		CollectorName: "disk_io",
		Values: map[string]interface{}{
			"read_rate_status":  "failed",
			"read_rate_reason":  "counter reset",
			"read_rate_units":   "MB/s",
			"write_rate_status": "unsupported",
			"write_rate_reason": "physical counters unavailable",
			"write_rate_units":  "MB/s",
		},
	}}); err != nil {
		t.Fatal(err)
	}

	svc := NewMonitorService(&config.Config{}, repo, infrastructure.NewStaticProvider(), WithMonitorClock(NewStubClock(now)))
	timeline, err := svc.GetMetricsTimeline(ctx, 60, 5)
	if err != nil {
		t.Fatalf("GetMetricsTimeline: %v", err)
	}
	var measured, failed bool
	for _, sample := range timeline.Samples {
		if sample.DiskReadRateState.Status == "measured" {
			measured = true
			if sample.DiskReadRateState.Value != 0 || sample.DiskReadRateState.Units != "MB/s" || !sample.DiskReadRateState.ObservedAt.Equal(measuredAt) {
				t.Errorf("measured zero lost its value or provenance: %+v", sample.DiskReadRateState)
			}
		}
		if sample.DiskReadRateState.Status == "failed" {
			failed = true
			if sample.DiskReadRateState.Reason != "counter reset" {
				t.Errorf("failure gap lost its reason: %+v", sample.DiskReadRateState)
			}
		}
		if sample.DiskWriteRateState.Status == "unsupported" && sample.DiskWriteRateState.Reason != "physical counters unavailable" {
			t.Errorf("unsupported rate lost its reason: %+v", sample.DiskWriteRateState)
		}
	}
	if !measured || !failed {
		t.Fatalf("disk I/O history states missing: measured=%v failed=%v", measured, failed)
	}
}

func TestMetricsTimelineUsesRequestedSamplingAcrossWindow(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 10, 30, 12, 0, 0, 0, time.UTC)
	repo := memory.NewRepository()
	for i := 0; i < 30; i++ {
		if err := repo.SaveMetricCycle(ctx, fmt.Sprintf("cycle-%d", i), now.Add(-time.Duration(i)*time.Minute), []repository.MetricObservation{{CollectorName: "memory", Values: map[string]interface{}{"usage_percent": float64(i)}}}); err != nil {
			t.Fatal(err)
		}
	}
	svc := NewMonitorService(&config.Config{}, repo, infrastructure.NewStaticProvider(), WithMonitorClock(NewStubClock(now)))
	timeline, err := svc.GetMetricsTimeline(ctx, 30*60, 10*60)
	if err != nil {
		t.Fatal(err)
	}
	if len(timeline.Samples) != 3 {
		t.Fatalf("got %d samples, want three ten-minute buckets", len(timeline.Samples))
	}
	if !timeline.Samples[0].Timestamp.Equal(now.Add(-20*time.Minute)) || !timeline.Samples[2].Timestamp.Equal(now) {
		t.Fatalf("timeline doesn't cover the requested window: %+v", timeline.Samples)
	}
}

func TestMetricsTimelineReportsEffectiveBoundedWindow(t *testing.T) {
	now := time.Date(2026, 10, 30, 12, 0, 0, 0, time.UTC)
	svc := NewMonitorService(&config.Config{}, memory.NewRepository(), infrastructure.NewStaticProvider(), WithMonitorClock(NewStubClock(now)))
	timeline, err := svc.GetMetricsTimeline(context.Background(), 86400, 5)
	if err != nil {
		t.Fatal(err)
	}
	if timeline.WindowSeconds != 5000 || !timeline.WindowStart.Equal(now.Add(-5000*time.Second)) {
		t.Fatalf("bounded window was not reported: %+v", timeline)
	}
}

func TestMetricsTimelineChoosesResolutionForLongPresetWindows(t *testing.T) {
	now := time.Date(2026, 10, 30, 12, 0, 0, 0, time.UTC)
	svc := NewMonitorService(&config.Config{}, memory.NewRepository(), infrastructure.NewStaticProvider(), WithMonitorClock(NewStubClock(now)))
	for _, tc := range []struct {
		name          string
		windowSeconds int
		wantInterval  int
	}{
		{name: "six hours", windowSeconds: 6 * 60 * 60, wantInterval: 22},
		{name: "one day", windowSeconds: 24 * 60 * 60, wantInterval: 87},
	} {
		t.Run(tc.name, func(t *testing.T) {
			timeline, err := svc.GetMetricsTimeline(context.Background(), tc.windowSeconds, 0)
			if err != nil {
				t.Fatal(err)
			}
			if timeline.WindowSeconds != tc.windowSeconds || timeline.SampleIntervalSeconds != tc.wantInterval {
				t.Fatalf("timeline returned window=%d interval=%d, want window=%d interval=%d", timeline.WindowSeconds, timeline.SampleIntervalSeconds, tc.windowSeconds, tc.wantInterval)
			}
			if !timeline.WindowStart.Equal(now.Add(-time.Duration(tc.windowSeconds)*time.Second)) || !timeline.WindowEnd.Equal(now) {
				t.Fatalf("timeline bounds do not match selected range: start=%s end=%s", timeline.WindowStart, timeline.WindowEnd)
			}
		})
	}
}

func TestMonitorService_GetMetricsTimeline_DefaultsForZeroParams(t *testing.T) {
	cfg := &config.Config{
		Monitoring: config.MonitoringConfig{
			MetricsInterval: 10 * time.Second,
		},
	}
	repo := memory.NewRepository()
	svc := NewMonitorService(cfg, repo, infrastructure.NewStaticProvider())

	ctx := context.Background()
	timeline, err := svc.GetMetricsTimeline(ctx, 0, 0)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if timeline.WindowSeconds != 120 {
		t.Errorf("expected default WindowSeconds=120, got %d", timeline.WindowSeconds)
	}
	if timeline.SampleIntervalSeconds != 5 {
		t.Errorf("expected default SampleIntervalSeconds=5, got %d", timeline.SampleIntervalSeconds)
	}
}

func TestMonitorService_StartStop(t *testing.T) {
	// Setup
	cfg := &config.Config{
		Monitoring: config.MonitoringConfig{
			MetricsInterval: 100 * time.Millisecond, // Short interval for testing
		},
	}
	repo := memory.NewRepository()

	svc := NewMonitorService(cfg, repo, infrastructure.NewStaticProvider())

	// Start service
	err := svc.Start()
	if err != nil {
		t.Fatalf("Failed to start service: %v", err)
	}

	// Stop service
	svc.Stop()

	// Service should be stopped (context canceled)
	if svc.ctx == nil {
		t.Fatal("Service context not initialized after Start()")
	}

	select {
	case <-svc.ctx.Done():
		// Expected - context canceled synchronously by Stop.
	case <-time.After(500 * time.Millisecond):
		t.Error("service context not canceled after Stop()")
	}
}

func TestMonitorService_ActivationWakesIdleCollector(t *testing.T) {
	collector := &blockingLifecycleCollector{
		BaseCollector: collectors.NewBaseCollector("lifecycle-test", 30*time.Second),
		started:       make(chan struct{}),
		release:       make(chan struct{}),
	}
	svc := NewMonitorService(
		&config.Config{Monitoring: config.MonitoringConfig{MetricsInterval: 30 * time.Second}},
		memory.NewRepository(), infrastructure.NewStaticProvider(), WithCollectors(collector),
	)
	svc.SetActive(false)
	defer svc.Stop()
	defer close(collector.release)
	if err := svc.Start(); err != nil {
		t.Fatalf("start monitor: %v", err)
	}
	select {
	case <-collector.started:
		t.Fatal("collected before opt-in")
	case <-time.After(50 * time.Millisecond):
	}
	svc.SetActive(true)
	select {
	case <-collector.started:
	case <-time.After(2 * time.Second):
		t.Fatal("collector cycle did not start")
	}

}

func TestMonitorService_StopContextWaitsForCycleAndAllowsRestart(t *testing.T) {
	collector := &blockingLifecycleCollector{
		BaseCollector: collectors.NewBaseCollector("lifecycle-test", 30*time.Second),
		started:       make(chan struct{}),
		release:       make(chan struct{}),
	}
	svc := NewMonitorService(
		&config.Config{Monitoring: config.MonitoringConfig{MetricsInterval: 30 * time.Second}},
		memory.NewRepository(), infrastructure.NewStaticProvider(), WithCollectors(collector),
	)
	if err := svc.Start(); err != nil {
		t.Fatalf("start monitor: %v", err)
	}
	select {
	case <-collector.started:
	case <-time.After(2 * time.Second):
		t.Fatal("collector cycle did not start")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if err := svc.StopContext(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("StopContext error = %v, want deadline while collector is still active", err)
	}
	if err := svc.Start(); err == nil {
		t.Fatal("Start succeeded while the previous collector loop lacked a completion receipt")
	}

	close(collector.release)
	if err := svc.StopContext(context.Background()); err != nil {
		t.Fatalf("wait for collector completion: %v", err)
	}
	if err := svc.Start(); err != nil {
		t.Fatalf("restart monitor after joined stop: %v", err)
	}
	if err := svc.StopContext(context.Background()); err != nil {
		t.Fatalf("stop restarted monitor: %v", err)
	}
}

func TestMonitorServiceSelfMetricsRecordedAfterCollection(t *testing.T) {
	cfg := &config.Config{Monitoring: config.MonitoringConfig{MetricsInterval: 10 * time.Second}}
	svc := NewMonitorService(
		cfg,
		memory.NewRepository(),
		infrastructure.NewStaticProvider(),
		WithCollectors(newSelfMetricsCollector()),
		WithProcessSampling(nil, nil, nil),
	)

	svc.collectMetrics()
	self := svc.SelfMetrics()

	durations, ok := self["collector_duration_ms"].(map[string]float64)
	if !ok {
		t.Fatalf("collector_duration_ms type = %T", self["collector_duration_ms"])
	}
	if _, ok := durations["self-test"]; !ok {
		t.Fatalf("self-test duration missing from %+v", durations)
	}

	forks, ok := self["collector_forks"].(map[string]uint64)
	if !ok {
		t.Fatalf("collector_forks type = %T", self["collector_forks"])
	}
	if got := forks["self-test"]; got != 0 {
		t.Fatalf("self-test forks = %d, want 0", got)
	}

	if self["recorded_at"] == "0001-01-01T00:00:00Z" {
		t.Fatal("recorded_at was not updated")
	}
}

func TestDiskPressureIsScopedToSelectedMount(t *testing.T) {
	partitions := []models.DiskPartitionInfo{
		{MountPoint: "/", UsePercent: 72.5},
		{MountPoint: "/var", UsePercent: 91.25},
		{MountPoint: "/tmp", UsePercent: 12},
	}
	selected := diskPartitionForMount(partitions, "/")
	if selected == nil || selected.UsePercent != 72.5 {
		t.Fatalf("unexpected root volume: %+v", selected)
	}
	if diskPartitionForMount(partitions, "/missing") != nil {
		t.Fatal("missing mount pressure was treated as a measurement")
	}
}

func TestDiskPartitionsFromMapsPreservesFailedStateAndTimestamp(t *testing.T) {
	at := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	rows := diskPartitionsFromMaps([]map[string]interface{}{{
		"device": "volume-guid", "mount_point": "E:\\", "filesystem_type": "NTFS", "status": "failed",
		"reason": "capacity API timed out", "provenance": "Windows GetDiskFreeSpaceExW", "observed_at": at,
	}})
	if len(rows) != 1 {
		t.Fatalf("partitions = %+v", rows)
	}
	row := rows[0]
	if row.Status != "failed" || row.Reason != "capacity API timed out" || row.Provenance != "Windows GetDiskFreeSpaceExW" || row.FilesystemType != "NTFS" || !row.ObservedAt.Equal(at) {
		t.Fatalf("failed mount evidence was lost: %+v", row)
	}
	if row.UsePercent != 0 || row.SizeBytes != 0 || row.AvailableBytes != 0 {
		t.Fatalf("failed mount gained healthy numeric values: %+v", row)
	}
}

type recordingTimelineRepository struct {
	repository.MetricsRepository
	buckets []repository.TimeRange
}

func (r *recordingTimelineRepository) GetMetrics(_ context.Context, filter repository.MetricsFilter) ([]*models.MetricsResponse, error) {
	r.buckets = filter.SampleBuckets
	return nil, nil
}

func TestChartRefreshKeepsCompletedBucketsAndBothPartialEdges(t *testing.T) {
	clock := NewStubClock(time.Date(2026, 12, 14, 5, 47, 2, 3, time.UTC))
	repo := &recordingTimelineRepository{MetricsRepository: memory.NewRepository()}
	svc := NewMonitorService(&config.Config{}, repo, infrastructure.NewStaticProvider(), WithMonitorClock(clock))
	read := func(seconds int) []repository.TimeRange {
		t.Helper()
		res, err := svc.GetMetricsTimelineView(context.Background(), seconds, 0, models.TimelineChart)
		if err != nil {
			t.Fatal(err)
		}
		buckets := repo.buckets
		if len(buckets) == 0 || len(buckets) > repository.DefaultMetricsLimit || !buckets[0].StartTime.Equal(clock.Now().Add(-time.Duration(seconds)*time.Second)) || !buckets[len(buckets)-1].EndTime.Equal(clock.Now()) {
			t.Fatalf("window %d returned invalid bounds or %d buckets", seconds, len(buckets))
		}
		for i, bucket := range buckets {
			if !bucket.EndTime.After(bucket.StartTime) || bucket.EndTime.Sub(bucket.StartTime) > time.Duration(res.SampleIntervalSeconds)*time.Second || (i > 0 && !buckets[i-1].EndTime.Equal(bucket.StartTime)) {
				t.Fatalf("window %d invalid bucket %d", seconds, i)
			}
		}
		return buckets
	}
	for _, seconds := range []int{3600, 5000, 21600, 86400} {
		first := read(seconds)
		target := first[len(first)/2]
		clock.Advance(3 * time.Second)
		found := false
		for _, bucket := range read(seconds) {
			if bucket == target {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("completed bucket moved on refresh of %ds history", seconds)
		}
	}
}
