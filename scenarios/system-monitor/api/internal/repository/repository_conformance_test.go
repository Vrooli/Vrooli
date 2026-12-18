package repository_test

import (
	"context"
	"encoding/json"
	"reflect"
	"testing"
	"time"

	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/models"
	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/repository"
	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/repository/memory"
	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/repository/sqlite"
)

type metricCycleRepository interface {
	SaveMetricCycle(context.Context, string, time.Time, []repository.MetricObservation) error
	GetMetrics(context.Context, repository.MetricsFilter) ([]*models.MetricsResponse, error)
	GetLatestMetrics(context.Context) (*models.MetricsResponse, error)
}

func TestMetricProjectionMatchesAcrossStorageBackends(t *testing.T) {
	sqliteRepo, err := sqlite.NewInMemoryRepository()
	if err != nil {
		t.Fatal(err)
	}
	defer sqliteRepo.Close()

	backends := []struct {
		name string
		repo metricCycleRepository
	}{
		{name: "memory", repo: memory.NewRepository()},
		{name: "sqlite", repo: sqliteRepo},
	}
	observedAt := time.Date(2026, 11, 3, 12, 0, 0, 0, time.UTC)
	observations := []repository.MetricObservation{
		{CollectorName: "cpu", Values: map[string]interface{}{
			"status": "measured", "usage_percent": 35.0,
			"context_switches_per_second": 4.5,
			"mode_breakdown":              map[string]float64{"iowait": 2.0, "steal": 1.0},
		}},
		{CollectorName: "memory", Values: map[string]interface{}{
			"status": "measured", "usage_percent": 55.0,
			"swap": map[string]interface{}{"percent": 12.0},
		}},
		{CollectorName: "network", Values: map[string]interface{}{
			"status": "measured", "tcp_connections": 17,
			"established_rate_per_second": 3.0,
		}},
		{CollectorName: "gpu", Values: map[string]interface{}{"status": "measured", "total_usage_percent": 61.0}},
		{CollectorName: "disk", Values: map[string]interface{}{
			"status": "measured", "usage": map[string]interface{}{"percent": 72.0},
		}},
		{CollectorName: "disk_io", Values: map[string]interface{}{
			"read_rate_status": "measured", "read_rate": 0.0,
			"read_rate_units": "MB/s", "read_rate_provenance": "physical disk counters",
			"read_rate_observed_at": observedAt.Format(time.RFC3339Nano),
			"write_rate_status":     "failed", "write_rate_reason": "counter reset",
			"write_rate_units": "MB/s", "write_rate_observed_at": observedAt.Format(time.RFC3339Nano),
		}},
		{CollectorName: "pressure", Values: map[string]interface{}{
			"cpu_psi_some_avg10": 0.5, "cpu_psi_status": "measured",
			"fragmentation_max_free_order": 3.0, "fragmentation_status": "measured",
		}},
		{CollectorName: "process", Values: map[string]interface{}{
			"process_health":          map[string]interface{}{"total_count": 31, "zombie_count": 0, "zombie_count_status": "measured"},
			"high_thread_count_total": 2,
		}},
	}

	var expected []*models.MetricsResponse
	for _, backend := range backends {
		t.Run(backend.name, func(t *testing.T) {
			if err := backend.repo.SaveMetricCycle(context.Background(), "cycle-1", observedAt, observations); err != nil {
				t.Fatal(err)
			}
			actual, err := backend.repo.GetMetrics(context.Background(), repository.MetricsFilter{})
			if err != nil {
				t.Fatal(err)
			}
			if len(actual) != 1 {
				t.Fatalf("got %d samples, want one", len(actual))
			}
			if actual[0].DiskReadRateState.Status != "measured" || actual[0].DiskReadRateState.Value != 0 || !actual[0].DiskReadRateState.ObservedAt.Equal(observedAt) {
				t.Errorf("disk read measured zero lost: %+v", actual[0].DiskReadRateState)
			}
			if actual[0].DiskWriteRateState.Status != "failed" || actual[0].DiskWriteRateState.Reason != "counter reset" {
				t.Errorf("disk write failure lost: %+v", actual[0].DiskWriteRateState)
			}
			if got := actual[0].ProcessTotalCount; got.Status != "measured" || got.Value != 31 || got.Units != "processes" || got.Provenance == "" || !got.ObservedAt.Equal(observedAt) {
				t.Errorf("process total evidence lost: %+v", got)
			}
			if got := actual[0].ProcessZombieCount; got.Status != "measured" || got.Value != 0 || got.Units != "processes" || got.CycleID != "cycle-1" {
				t.Errorf("measured zero zombie evidence lost: %+v", got)
			}
			if got := actual[0].ProcessHighThreadCount; got.Status != "measured" || got.Value != 2 || got.Units != "processes" {
				t.Errorf("high-thread count evidence lost: %+v", got)
			}
			if got := actual[0].ProcessLeakCandidateCount; got.Status != "unsupported" || got.Value != 0 || got.Reason == "" {
				t.Errorf("unsupported leak analysis became a measured count: %+v", got)
			}
			latest, err := backend.repo.GetLatestMetrics(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(latest, actual[0]) {
				latestJSON, _ := json.MarshalIndent(latest, "", "  ")
				actualJSON, _ := json.MarshalIndent(actual[0], "", "  ")
				t.Fatalf("latest projection differs from cycle history\nlatest: %s\nhistory: %s", latestJSON, actualJSON)
			}
			if backend.name == "memory" {
				expected = actual
				return
			}
			if !reflect.DeepEqual(actual, expected) {
				actualJSON, _ := json.MarshalIndent(actual[0], "", "  ")
				expectedJSON, _ := json.MarshalIndent(expected[0], "", "  ")
				t.Fatalf("backend projection differs\nactual: %s\nexpected: %s", actualJSON, expectedJSON)
			}
		})
	}
}

func TestFailedMetricValuesAreNotProjectedAsMeasurements(t *testing.T) {
	sqliteRepo, err := sqlite.NewInMemoryRepository()
	if err != nil {
		t.Fatal(err)
	}
	defer sqliteRepo.Close()
	backends := []struct {
		name string
		repo metricCycleRepository
	}{
		{name: "memory", repo: memory.NewRepository()},
		{name: "sqlite", repo: sqliteRepo},
	}
	observations := []repository.MetricObservation{
		{CollectorName: "cpu", Values: map[string]interface{}{"status": "failed", "usage_percent": 99.0}},
		{CollectorName: "memory", Values: map[string]interface{}{
			"status": "failed", "usage_percent": 99.0, "swap": map[string]interface{}{"percent": 88.0},
		}},
		{CollectorName: "network", Values: map[string]interface{}{"status": "failed", "tcp_connections": 55}},
		{CollectorName: "gpu", Values: map[string]interface{}{"status": "failed", "total_usage_percent": 90.0}},
		{CollectorName: "disk", Values: map[string]interface{}{
			"status": "failed", "usage": map[string]interface{}{"percent": 99.0},
		}},
		{CollectorName: "disk_io", Values: map[string]interface{}{
			"read_rate_status": "failed", "read_rate_reason": "counter reset", "read_rate": 999.0,
			"write_rate_status": "unsupported", "write_rate_reason": "physical counters unavailable",
		}},
	}
	for _, backend := range backends {
		t.Run(backend.name, func(t *testing.T) {
			if err := backend.repo.SaveMetricCycle(context.Background(), "failed-cycle", time.Now(), observations); err != nil {
				t.Fatal(err)
			}
			rows, err := backend.repo.GetMetrics(context.Background(), repository.MetricsFilter{})
			if err != nil {
				t.Fatal(err)
			}
			if len(rows) != 1 {
				t.Fatalf("got %d rows, want one", len(rows))
			}
			row := rows[0]
			if row.CPUState.Status != "failed" || row.CPUUsage != 0 || row.MemoryState.Status != "failed" || row.MemoryUsage != 0 {
				t.Fatalf("failed cpu/memory values were projected: %+v", row)
			}
			if row.ConnectionsState.Status != "failed" || row.TCPConnections != 0 || row.GPUState.Status != "failed" || row.GPUUsage != nil {
				t.Fatalf("failed network/gpu values were projected: %+v", row)
			}
			if row.DiskState.Status != "failed" || row.DiskUsage != 0 || row.SwapUsage != nil {
				t.Fatalf("failed disk/swap values were projected: %+v", row)
			}
			if row.DiskReadRateState.Status != "failed" || row.DiskReadRateState.Reason != "counter reset" || row.DiskReadRateState.Value != 0 || !row.DiskReadRateState.ObservedAt.IsZero() || row.DiskWriteRateState.Status != "unsupported" || !row.DiskWriteRateState.ObservedAt.IsZero() {
				t.Fatalf("failed disk I/O states were projected: %+v", row)
			}
		})
	}
}

func TestMalformedMeasuredMetricPayloadsFailClosedAcrossRepositories(t *testing.T) {
	sqliteRepo, err := sqlite.NewInMemoryRepository()
	if err != nil {
		t.Fatal(err)
	}
	defer sqliteRepo.Close()
	backends := []struct {
		name string
		repo metricCycleRepository
	}{
		{name: "memory", repo: memory.NewRepository()},
		{name: "sqlite", repo: sqliteRepo},
	}
	observations := []repository.MetricObservation{
		{CollectorName: "cpu", Values: map[string]interface{}{"status": "measured"}},
		{CollectorName: "memory", Values: map[string]interface{}{"status": "measured", "usage_percent": 101.0}},
		{CollectorName: "network", Values: map[string]interface{}{"status": "measured", "tcp_connections": -1}},
		{CollectorName: "gpu", Values: map[string]interface{}{"status": "measured"}},
		{CollectorName: "disk", Values: map[string]interface{}{"status": "measured", "usage": map[string]interface{}{"percent": 101.0}}},
	}
	for _, backend := range backends {
		t.Run(backend.name, func(t *testing.T) {
			if err := backend.repo.SaveMetricCycle(context.Background(), "malformed-cycle", time.Now().UTC(), observations); err != nil {
				t.Fatal(err)
			}
			rows, err := backend.repo.GetMetrics(context.Background(), repository.MetricsFilter{})
			if err != nil {
				t.Fatal(err)
			}
			if len(rows) != 1 {
				t.Fatalf("got %d rows, want one", len(rows))
			}
			row := rows[0]
			if row.CPUState.Status != "failed" || row.MemoryState.Status != "failed" || row.ConnectionsState.Status != "failed" || row.GPUState.Status != "failed" || row.DiskState.Status != "failed" {
				t.Fatalf("malformed measured states became healthy: CPU=%+v Memory=%+v Network=%+v GPU=%+v Disk=%+v", row.CPUState, row.MemoryState, row.ConnectionsState, row.GPUState, row.DiskState)
			}
			if row.CPUUsage != 0 || row.MemoryUsage != 0 || row.TCPConnections != 0 || row.GPUUsage != nil || row.DiskUsage != 0 {
				t.Fatalf("malformed measurements were projected numerically: %+v", row)
			}
		})
	}
}

func TestAlertReportWindowIncludesResolvedAlertsAcrossRepositories(t *testing.T) {
	sqliteRepo, err := sqlite.NewInMemoryRepository()
	if err != nil {
		t.Fatal(err)
	}
	defer sqliteRepo.Close()
	backends := []struct {
		name string
		repo interface {
			CreateAlert(context.Context, *models.Alert) error
			ListAlerts(context.Context, repository.AlertFilter) ([]*models.Alert, error)
		}
	}{
		{name: "memory", repo: memory.NewRepository()},
		{name: "sqlite", repo: sqliteRepo},
	}
	start := time.Date(2026, 12, 7, 19, 0, 0, 0, time.UTC)
	end := start.Add(time.Hour)
	resolved := end.Add(-10 * time.Minute)
	for _, backend := range backends {
		t.Run(backend.name, func(t *testing.T) {
			for _, alert := range []*models.Alert{
				{ID: "before", Type: "condition", Timestamp: start.Add(-time.Second)},
				{ID: "active-in-window", Type: "condition", Timestamp: start.Add(time.Minute)},
				{ID: "resolved-in-window", Type: "condition", Timestamp: start.Add(2 * time.Minute), ResolvedAt: &resolved},
				{ID: "after", Type: "condition", Timestamp: end},
			} {
				if err := backend.repo.CreateAlert(context.Background(), alert); err != nil {
					t.Fatal(err)
				}
			}
			got, err := backend.repo.ListAlerts(context.Background(), repository.AlertFilter{TimeRange: repository.TimeRange{StartTime: start, EndTime: end}})
			if err != nil {
				t.Fatal(err)
			}
			if len(got) != 2 {
				t.Fatalf("report window returned %d alerts, want both active and resolved in-window alerts: %+v", len(got), got)
			}
			ids := map[string]bool{}
			for _, alert := range got {
				ids[alert.ID] = true
			}
			if !ids["active-in-window"] || !ids["resolved-in-window"] {
				t.Fatalf("report window omitted alert lifecycle evidence: %v", ids)
			}
		})
	}
}
