package services

import (
	"testing"
	"time"

	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/config"
	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/infrastructure"
	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/repository"
	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/repository/memory"
)

func TestForensicHistoryWindowIsBoundedAndReportsEffectiveStart(t *testing.T) {
	const interval = 2 * time.Second
	now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	svc := NewMonitorService(
		&config.Config{Monitoring: config.MonitoringConfig{MetricsInterval: interval}},
		memory.NewRepository(),
		infrastructure.NewStaticProvider(),
		WithMonitorClock(NewStubClock(now)),
	)
	t.Cleanup(svc.cancel)

	maxWindow := time.Duration(repository.DefaultMetricsLimit) * interval
	requestedLarge := maxWindow + time.Hour
	gpu, err := svc.GetGPUHistory(t.Context(), requestedLarge)
	if err != nil {
		t.Fatal(err)
	}
	pressure, err := svc.GetPressureHistory(t.Context(), requestedLarge)
	if err != nil {
		t.Fatal(err)
	}
	if !gpu.Start.Equal(now.Add(-maxWindow)) || !pressure.Start.Equal(now.Add(-maxWindow)) {
		t.Fatalf("effective history starts GPU=%s pressure=%s, want %s", gpu.Start, pressure.Start, now.Add(-maxWindow))
	}
	requested := 15 * time.Minute
	if got := svc.boundedHistoryStart(now, requested); !got.Equal(now.Add(-requested)) {
		t.Fatalf("in-budget history start = %s, want %s", got, now.Add(-requested))
	}
}
