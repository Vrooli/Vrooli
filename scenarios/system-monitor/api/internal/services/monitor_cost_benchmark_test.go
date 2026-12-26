package services

import (
	"context"
	"fmt"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/collectors"
	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/config"
	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/infrastructure"
	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/repository/sqlite"
)

type costBenchmarkCollector struct {
	collectors.BaseCollector
	clock Clock
}

type costBenchmarkMemoryCollector struct {
	collectors.BaseCollector
	clock Clock
}

type costBenchmarkReadRequest struct {
	done chan error
}

func (c costBenchmarkCollector) Collect(context.Context) (*collectors.MetricData, error) {
	return &collectors.MetricData{
		CollectorName: c.GetName(),
		Timestamp:     c.clock.Now(),
		Values: map[string]interface{}{
			"usage_percent": 42.0,
			"status":        "measured",
			"source":        "benchmark fixture",
			"unit":          "percent",
		},
	}, nil
}

func (c costBenchmarkMemoryCollector) Collect(context.Context) (*collectors.MetricData, error) {
	return &collectors.MetricData{
		CollectorName: c.GetName(),
		Timestamp:     c.clock.Now(),
		Values: map[string]interface{}{
			"total":     int64(32 << 30),
			"available": int64(12 << 30),
			"swap":      map[string]interface{}{"total": int64(8 << 30), "used": int64(1 << 30)},
		},
	}, nil
}

// BenchmarkMonitorSQLiteWithReaders measures a bounded synthetic CPU+memory
// collection cycle while viewers query retained history and a diagnosis report
// reads host-resource history concurrently. It performs no native host
// collection and is DTI9 screening, not host-profile qualification or a budget.
func BenchmarkMonitorSQLiteWithReaders(b *testing.B) {
	const collectionInterval = 20 * time.Second
	const retainedDailyCycles = int(24 * time.Hour / collectionInterval)
	for _, viewers := range []int{0, 2, 4} {
		b.Run(fmt.Sprintf("viewers=%d", viewers), func(b *testing.B) {
			ctx := context.Background()
			start := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
			clock := NewStubClock(start)
			repo, err := sqlite.NewRepository(filepath.Join(b.TempDir(), "monitor-cost.db"))
			if err != nil {
				b.Fatal(err)
			}
			defer repo.Close()

			collector := &costBenchmarkCollector{
				BaseCollector: collectors.NewBaseCollector("cpu", collectionInterval),
				clock:         clock,
			}
			memoryCollector := &costBenchmarkMemoryCollector{
				BaseCollector: collectors.NewBaseCollector("memory", collectionInterval),
				clock:         clock,
			}
			svc := NewMonitorService(
				&config.Config{Monitoring: config.MonitoringConfig{MetricsInterval: collectionInterval, ProcSampleInterval: time.Hour}},
				repo,
				infrastructure.NewStaticProvider(),
				WithMonitorClock(clock),
				WithCollectors(collector, memoryCollector),
				WithProcessSampling(nil, nil, nil),
			)
			defer svc.cancel()
			report := NewReportService(&config.Config{}, repo, WithReportClock(clock))

			// Seed a full daily report window at the configured 20-second cadence,
			// then measure against retained history rather than a short warmup tail.
			for i := 0; i < retainedDailyCycles; i++ {
				clock.Advance(collectionInterval)
				svc.collectMetrics()
			}
			if _, err := svc.GetMetricsTimeline(ctx, 600, 1); err != nil {
				b.Fatalf("warm history query: %v", err)
			}

			var workers sync.WaitGroup
			readRequests := make([]chan costBenchmarkReadRequest, viewers)
			for i := 0; i < viewers; i++ {
				readRequests[i] = make(chan costBenchmarkReadRequest)
				workers.Add(1)
				go func(requests <-chan costBenchmarkReadRequest) {
					defer workers.Done()
					for request := range requests {
						_, err := svc.GetMetricsTimeline(ctx, 600, 1)
						request.done <- err
					}
				}(readRequests[i])
			}
			reportRequests := make(chan chan error)
			workers.Add(1)
			go func() {
				defer workers.Done()
				for result := range reportRequests {
					_, err := report.GenerateReport(ctx, "daily")
					result <- err
				}
			}()
			runCycle := func(index int) error {
				var readResults []chan error
				if viewers > 0 && index > 0 && index%5 == 0 {
					readResults = make([]chan error, viewers)
					for reader := range viewers {
						readResults[reader] = make(chan error, 1)
						readRequests[reader] <- costBenchmarkReadRequest{done: readResults[reader]}
					}
				}
				var reportResult chan error
				if index > 0 && index%10 == 0 {
					reportResult = make(chan error, 1)
					reportRequests <- reportResult
				}
				clock.Advance(collectionInterval)
				svc.collectMetrics()
				for _, result := range readResults {
					if err := <-result; err != nil {
						return fmt.Errorf("concurrent history reader failed: %w", err)
					}
				}
				if reportResult != nil {
					if err := <-reportResult; err != nil {
						return fmt.Errorf("concurrent report reader failed: %w", err)
					}
				}
				return nil
			}
			// Warm both the concurrent history path and report path before timing.
			warmErr := runCycle(10)

			b.ReportAllocs()
			b.ReportMetric(float64(viewers), "history_viewers")
			b.ReportMetric(1, "report_reader")
			b.ResetTimer()
			var runErr error
			if warmErr != nil {
				runErr = warmErr
			}
			for i := 1; i <= b.N && runErr == nil; i++ {
				runErr = runCycle(i)
			}
			b.StopTimer()

			for _, requests := range readRequests {
				close(requests)
			}
			close(reportRequests)
			workers.Wait()
			if runErr != nil {
				b.Fatal(runErr)
			}
		})
	}
}
