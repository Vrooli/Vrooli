package memory

import (
	"context"
	"testing"
	"time"

	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/repository"
)

func TestGPUHistoryFiltersUnsupportedAndLegacyObservations(t *testing.T) {
	repo := NewRepository()
	ctx := context.Background()
	base := time.Now().UTC()
	rows := []map[string]interface{}{
		{"used_memory_mb": 0.0, "used_memory_mb_status": "measured"},
		{"used_memory_mb": 0.0, "used_memory_mb_status": "unsupported"},
		{"used_memory_mb": 99.0},
	}
	for i, values := range rows {
		if err := repo.SaveMetricCycle(ctx, string(rune('a'+i)), base.Add(time.Duration(i)*time.Second), []repository.MetricObservation{{CollectorName: "gpu", Values: values}}); err != nil {
			t.Fatal(err)
		}
	}
	points, err := repo.GetHistoricalMetrics(ctx, "used_memory_mb", repository.TimeRange{StartTime: base.Add(-time.Second), EndTime: base.Add(time.Minute)})
	if err != nil || len(points) != 1 || points[0].Value != 0 {
		t.Fatalf("GPU historical points=%+v err=%v; want measured zero only", points, err)
	}
}

func TestHistoricalMetricFieldsStayWithinRequestedCollector(t *testing.T) {
	repo := NewRepository()
	ctx := context.Background()
	at := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	observations := []repository.MetricObservation{
		{CollectorName: "memory", Values: map[string]interface{}{"total": int64(100), "available": int64(40)}},
		{CollectorName: "gpu", Values: map[string]interface{}{"total": int64(999), "available": int64(999)}},
	}
	if err := repo.SaveMetricCycle(ctx, "same-cycle", at, observations); err != nil {
		t.Fatal(err)
	}

	fields, err := repo.GetHistoricalMetricFields(ctx, "memory", []string{"total", "available"}, repository.TimeRange{StartTime: at.Add(-time.Second), EndTime: at.Add(time.Second)}, nil)
	if err != nil || len(fields["total"]) != 1 || len(fields["available"]) != 1 || fields["total"][0].Value != 100 {
		t.Fatalf("memory fields=%+v err=%v; want only memory collector values", fields, err)
	}
}

func TestHistoricalMetricFieldsReturnsLatestSamplePerBucket(t *testing.T) {
	repo := NewRepository()
	ctx := context.Background()
	base := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	for i, second := range []int{5, 10, 20} {
		at := base.Add(time.Duration(second) * time.Second)
		if err := repo.SaveMetricCycle(ctx, string(rune('a'+i)), at, []repository.MetricObservation{{
			CollectorName: "memory", Values: map[string]interface{}{"available": int64(second)},
		}}); err != nil {
			t.Fatal(err)
		}
	}
	if err := repo.SaveMetricCycle(ctx, "z", base.Add(20*time.Second), []repository.MetricObservation{{
		CollectorName: "memory", Values: map[string]interface{}{"available": int64(30)},
	}}); err != nil {
		t.Fatal(err)
	}
	buckets := []repository.TimeRange{
		{StartTime: base, EndTime: base.Add(15 * time.Second)},
		{StartTime: base.Add(15 * time.Second), EndTime: base.Add(25 * time.Second)},
	}
	fields, err := repo.GetHistoricalMetricFields(ctx, "memory", []string{"available"}, repository.TimeRange{StartTime: base, EndTime: base.Add(time.Minute)}, buckets)
	if err != nil || len(fields["available"]) != 2 || fields["available"][0].Value != 10 || fields["available"][1].Value != 30 {
		t.Fatalf("bucketed fields=%+v err=%v; want latest row from each bucket", fields, err)
	}
	latest, err := repo.GetHistoricalMetricFields(ctx, "memory", []string{"available"}, repository.TimeRange{StartTime: base, EndTime: base.Add(time.Minute)}, nil)
	if err != nil || len(latest["available"]) != 1 || latest["available"][0].Value != 30 {
		t.Fatalf("empty-bucket request=%+v err=%v; want one newest observation", latest, err)
	}
}
