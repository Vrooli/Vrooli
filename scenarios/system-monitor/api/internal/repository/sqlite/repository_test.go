package sqlite

import (
	"context"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/models"
	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/reports"
	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/repository"
)

func TestFileRepositoryUsesBoundedReadPoolForLongQueries(t *testing.T) {
	repo, err := NewRepository(filepath.Join(t.TempDir(), "system-monitor.db"))
	if err != nil {
		t.Fatalf("new repository: %v", err)
	}
	defer repo.Close()
	if !repo.db.HasReadPool() || repo.db.ReadStats().MaxOpenConnections != 3 {
		t.Fatalf("read pool = enabled:%t stats:%+v, want a separate three-connection reader", repo.db.HasReadPool(), repo.db.ReadStats())
	}
	start := time.Now().UTC().Truncate(time.Minute)
	if err := repo.SaveProcessSamples(context.Background(), []repository.ProcessSample{{Timestamp: start, Owner: "owner", Comm: "worker", PID: 11, CPUSeconds: 4, RSSKB: 1024}}); err != nil {
		t.Fatalf("save process sample: %v", err)
	}
	if _, err := repo.QueryProcessTimelineRanks(context.Background(), repository.ProcessTimelineQuery{Start: start.Add(-time.Minute), End: start.Add(time.Minute), Top: 10}, []string{"cpu_seconds", "rss", "swap"}); err != nil {
		t.Fatalf("query timeline ranks through read pool: %v", err)
	}
	if repo.db.ReadStats().OpenConnections == 0 {
		t.Fatal("timeline query did not use the isolated read pool")
	}
}

func TestAlertNotificationOutboxAtomicAndRetryState(t *testing.T) {
	ctx := context.Background()
	repo, err := NewRepository(filepath.Join(t.TempDir(), "system-monitor.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer repo.Close()
	now := time.Date(2026, 12, 21, 21, 0, 0, 0, time.UTC)
	alert := &models.Alert{ID: "alert-outbox", Type: "condition", Severity: "critical", Message: "pressure", MetricName: "cpu", Timestamp: now}
	intent := repository.AlertNotificationIntent{ID: "alert-outbox:opened", EventType: "system_monitor.alert.notification.v1", OccurredAt: now, PayloadJSON: `{"dedupe_key":"alert-outbox:opened"}`}
	if err := repo.CreateAlertWithNotification(ctx, alert, intent); err != nil {
		t.Fatalf("create with outbox: %v", err)
	}
	rows, err := repo.PendingAlertNotifications(ctx, now.Add(time.Second), 10)
	if err != nil || len(rows) != 1 {
		t.Fatalf("pending = %d, err=%v", len(rows), err)
	}
	if rows[0].PayloadJSON != intent.PayloadJSON || rows[0].OccurredAt != now {
		t.Fatalf("persisted event changed: %+v", rows[0])
	}
	updated := *alert
	updated.Severity = "warning"
	updated.Timestamp = now.Add(time.Minute)
	if err := repo.UpdateAlertWithNotification(ctx, &updated, intent); err != nil {
		t.Fatalf("idempotent update with duplicate intent: %v", err)
	}
	rows, err = repo.AlertNotificationOutbox(ctx, alert.ID)
	if err != nil || len(rows) != 1 {
		t.Fatalf("deduped outbox rows = %d, err=%v", len(rows), err)
	}
	next := now.Add(time.Minute)
	if err := repo.RecordAlertNotificationAttempt(ctx, intent.ID, now.Add(time.Second), false, false, "temporary", &next); err != nil {
		t.Fatal(err)
	}
	rows, err = repo.AlertNotificationOutbox(ctx, alert.ID)
	if err != nil || len(rows) != 1 || rows[0].State != "retryable_failure" || rows[0].Attempts != 1 || rows[0].LastError != "temporary" {
		t.Fatalf("retry state = %+v, err=%v", rows, err)
	}
	pending, err := repo.PendingAlertNotifications(ctx, now.Add(30*time.Second), 10)
	if err != nil || len(pending) != 0 {
		t.Fatalf("not-yet-due retries = %d, err=%v", len(pending), err)
	}
	if err := repo.RecordAlertNotificationAttempt(ctx, intent.ID, now.Add(time.Minute), true, false, "", nil); err != nil {
		t.Fatal(err)
	}
	rows, err = repo.AlertNotificationOutbox(ctx, alert.ID)
	if err != nil || len(rows) != 1 || rows[0].State != "accepted" || rows[0].Attempts != 2 {
		t.Fatalf("accepted state = %+v, err=%v", rows, err)
	}
}

func TestAlertNotificationOutboxPersistsAcrossRepositoryRestart(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "system-monitor.db")
	repo, err := NewRepository(path)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 21, 21, 0, 0, 0, time.UTC)
	alert := &models.Alert{ID: "outbox-restart", Type: "condition", Severity: "critical", Message: "pressure", MetricName: "cpu", Timestamp: now}
	intent := repository.AlertNotificationIntent{ID: alert.ID + ":opened", EventType: "system_monitor.alert.notification.v1", OccurredAt: now, PayloadJSON: `{"dedupe_key":"outbox-restart:opened"}`}
	if err := repo.CreateAlertWithNotification(ctx, alert, intent); err != nil {
		t.Fatal(err)
	}
	if err := repo.Close(); err != nil {
		t.Fatal(err)
	}
	repo, err = NewRepository(path)
	if err != nil {
		t.Fatal(err)
	}
	defer repo.Close()
	rows, err := repo.PendingAlertNotifications(ctx, now.Add(time.Second), 10)
	if err != nil || len(rows) != 1 || rows[0].ID != intent.ID || rows[0].PayloadJSON != intent.PayloadJSON {
		t.Fatalf("restart pending = %+v, err=%v", rows, err)
	}
}

func TestAlertNotificationOutboxIntentFailureRollsBackAlertCreate(t *testing.T) {
	ctx := context.Background()
	repo, err := NewRepository(filepath.Join(t.TempDir(), "system-monitor.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer repo.Close()
	alert := &models.Alert{ID: "outbox-rollback", Type: "condition", Severity: "critical", Message: "pressure", MetricName: "cpu", Timestamp: time.Now().UTC()}
	if err := repo.CreateAlertWithNotification(ctx, alert, repository.AlertNotificationIntent{}); err == nil {
		t.Fatal("expected invalid intent error")
	}
	if _, err := repo.GetAlert(ctx, alert.ID); err == nil {
		t.Fatal("alert row survived failed atomic outbox transaction")
	}
}

func TestScheduleRunReceiptSurvivesRepositoryRestart(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "system-monitor.db")
	repo, err := NewRepository(path)
	if err != nil {
		t.Fatal(err)
	}
	due := time.Date(2026, 12, 7, 14, 0, 0, 0, time.UTC)
	run := reports.ScheduleRun{RunID: "weekly-restart-test", ScheduleName: reports.WeeklyDetailedSchedule,
		ScheduledAt: due, SchedulerInstance: "old-instance", BuildIdentity: "old-build", Status: reports.ScheduleRunScheduled,
		NextScheduledAt: due.AddDate(0, 0, 7), CreatedAt: due.Add(-time.Hour), UpdatedAt: due.Add(-time.Hour)}
	if err := repo.ScheduleRun(ctx, run); err != nil {
		t.Fatal(err)
	}
	if err := repo.StartScheduleRun(ctx, run.RunID, due); err != nil {
		t.Fatal(err)
	}
	if err := repo.Close(); err != nil {
		t.Fatal(err)
	}

	restarted, err := NewRepository(path)
	if err != nil {
		t.Fatal(err)
	}
	defer restarted.Close()
	if err := restarted.InterruptUnfinishedScheduleRuns(ctx, due.Add(time.Minute), "new-instance"); err != nil {
		t.Fatal(err)
	}
	got, err := restarted.ListScheduleRuns(ctx, reports.WeeklyDetailedSchedule, 10)
	if err != nil || len(got) != 1 {
		t.Fatalf("ListScheduleRuns = %d, %v", len(got), err)
	}
	if got[0].Status != reports.ScheduleRunInterrupted || got[0].SchedulerInstance != "old-instance" || got[0].BuildIdentity != "old-build" || got[0].StartedAt == nil || got[0].CompletedAt == nil {
		t.Fatalf("restarted receipt = %+v", got[0])
	}
}

func newTestRepo(t *testing.T) *Repository {
	t.Helper()
	repo, err := NewInMemoryRepository()
	if err != nil {
		t.Fatalf("NewInMemoryRepository: %v", err)
	}
	t.Cleanup(func() { repo.Close() })
	return repo
}

func saveTestMetric(t *testing.T, repo *Repository, collector string, values map[string]interface{}) {
	t.Helper()
	if err := repo.SaveMetricCycle(context.Background(), collector+"-"+time.Now().Format("150405.000000000"), time.Now().UTC(), []repository.MetricObservation{{CollectorName: collector, Values: values}}); err != nil {
		t.Fatal(err)
	}
}

// ---------------------------------------------------------------------------
// Metrics
// ---------------------------------------------------------------------------

func TestSaveAndGetMetrics(t *testing.T) {
	repo := newTestRepo(t)
	ctx := context.Background()

	saveTestMetric(t, repo, "cpu", map[string]interface{}{"usage_percent": 42.5})
	saveTestMetric(t, repo, "memory", map[string]interface{}{"usage_percent": 60.0})

	results, err := repo.GetMetrics(ctx, repository.MetricsFilter{})
	if err != nil {
		t.Fatalf("GetMetrics: %v", err)
	}
	if len(results) == 0 {
		t.Fatal("expected metrics, got none")
	}
}

func TestGetMetricsWithFilter(t *testing.T) {
	repo := newTestRepo(t)
	ctx := context.Background()

	saveTestMetric(t, repo, "cpu", map[string]interface{}{"usage_percent": 10.0})
	saveTestMetric(t, repo, "memory", map[string]interface{}{"usage_percent": 20.0})

	results, err := repo.GetMetrics(ctx, repository.MetricsFilter{CollectorName: "cpu"})
	if err != nil {
		t.Fatalf("GetMetrics: %v", err)
	}

	for _, r := range results {
		if r.CPUUsage == 0 {
			t.Error("expected non-zero CPU usage for cpu filter")
		}
	}
}

func TestGetMetricsWithTimeRange(t *testing.T) {
	repo := newTestRepo(t)
	ctx := context.Background()

	saveTestMetric(t, repo, "cpu", map[string]interface{}{"usage_percent": 50.0})
	time.Sleep(10 * time.Millisecond)

	now := time.Now()
	results, err := repo.GetMetrics(ctx, repository.MetricsFilter{
		TimeRange: repository.TimeRange{
			StartTime: now.Add(-1 * time.Second),
			EndTime:   now.Add(1 * time.Second),
		},
	})
	if err != nil {
		t.Fatalf("GetMetrics: %v", err)
	}
	if len(results) == 0 {
		t.Fatal("expected metrics within time range")
	}
}

func TestGetMetricsWithLimit(t *testing.T) {
	repo := newTestRepo(t)
	ctx := context.Background()

	for i := 0; i < 5; i++ {
		saveTestMetric(t, repo, "cpu", map[string]interface{}{"usage_percent": float64(i * 10)})
	}

	results, err := repo.GetMetrics(ctx, repository.MetricsFilter{Limit: 2})
	if err != nil {
		t.Fatalf("GetMetrics: %v", err)
	}
	if len(results) > 2 {
		t.Fatalf("expected at most 2 results, got %d", len(results))
	}
}

func TestGetLatestMetrics(t *testing.T) {
	repo := newTestRepo(t)
	ctx := context.Background()

	saveTestMetric(t, repo, "cpu", map[string]interface{}{"usage_percent": 75.0})
	saveTestMetric(t, repo, "memory", map[string]interface{}{"usage_percent": 80.0})

	latest, err := repo.GetLatestMetrics(ctx)
	if err != nil {
		t.Fatalf("GetLatestMetrics: %v", err)
	}
	if latest.CPUUsage != 75.0 {
		t.Errorf("expected CPU 75.0, got %f", latest.CPUUsage)
	}
	if latest.MemoryUsage != 80.0 {
		t.Errorf("expected Memory 80.0, got %f", latest.MemoryUsage)
	}
}

func TestGetLatestMetricsEmpty(t *testing.T) {
	repo := newTestRepo(t)
	ctx := context.Background()

	_, err := repo.GetLatestMetrics(ctx)
	if err == nil {
		t.Fatal("expected error for empty metrics")
	}
}

func TestGetHistoricalMetrics(t *testing.T) {
	repo := newTestRepo(t)
	ctx := context.Background()

	saveTestMetric(t, repo, "cpu", map[string]interface{}{"usage_percent": 50.0})

	points, err := repo.GetHistoricalMetrics(ctx, "usage_percent", repository.TimeRange{
		StartTime: time.Now().Add(-1 * time.Minute),
		EndTime:   time.Now().Add(1 * time.Minute),
	})
	if err != nil {
		t.Fatalf("GetHistoricalMetrics: %v", err)
	}
	if len(points) == 0 {
		t.Fatal("expected historical data points")
	}
	if points[0].Value != 50.0 {
		t.Errorf("expected value 50.0, got %f", points[0].Value)
	}
}

func TestGetHistoricalMetricsReadsNestedHostSwapFields(t *testing.T) {
	repo := newTestRepo(t)
	ctx := context.Background()
	now := time.Now().UTC()
	if err := repo.SaveMetricCycle(ctx, "memory-nested", now, []repository.MetricObservation{
		{CollectorName: "memory", Values: map[string]interface{}{"total": int64(1000), "available": int64(400), "swap": map[string]interface{}{"total": int64(800), "used": int64(300)}}},
		{CollectorName: "gpu", Values: map[string]interface{}{"total": int64(9999), "available": int64(9999)}},
	}); err != nil {
		t.Fatal(err)
	}
	points, err := repo.GetHistoricalMetrics(ctx, "swap.used", repository.TimeRange{StartTime: now.Add(-time.Second), EndTime: now.Add(time.Second)})
	if err != nil || len(points) != 1 || points[0].Value != 300 {
		t.Fatalf("swap.used points=%+v err=%v", points, err)
	}
	fields, err := repo.GetHistoricalMetricFields(ctx, "memory", []string{"total", "available", "swap.total", "swap.used"}, repository.TimeRange{StartTime: now.Add(-time.Second), EndTime: now.Add(time.Second)}, nil)
	if err != nil || len(fields["total"]) != 1 || len(fields["available"]) != 1 || len(fields["swap.total"]) != 1 || len(fields["swap.used"]) != 1 {
		t.Fatalf("batched host fields=%+v err=%v", fields, err)
	}
	if fields["total"][0].Timestamp != fields["swap.used"][0].Timestamp || fields["swap.total"][0].Value != 800 {
		t.Fatalf("batched host fields lost their common cycle or value: %+v", fields)
	}
}

func TestHistoricalMetricFieldsReturnsLatestCollectorSamplePerBucket(t *testing.T) {
	repo := newTestRepo(t)
	ctx := context.Background()
	base := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	for i, second := range []int{5, 10, 20} {
		at := base.Add(time.Duration(second) * time.Second)
		if err := repo.SaveMetricCycle(ctx, fmt.Sprintf("bucket-%d", i), at, []repository.MetricObservation{{
			CollectorName: "memory", Values: map[string]interface{}{"available": int64(second), "total": int64(100)},
		}}); err != nil {
			t.Fatal(err)
		}
	}
	if err := repo.SaveMetricCycle(ctx, "bucket-z", base.Add(20*time.Second), []repository.MetricObservation{{
		CollectorName: "memory", Values: map[string]interface{}{"available": int64(30), "total": int64(100)},
	}}); err != nil {
		t.Fatal(err)
	}
	if err := repo.SaveMetricCycle(ctx, "outside-range", base.Add(90*time.Second), []repository.MetricObservation{{
		CollectorName: "memory", Values: map[string]interface{}{"available": int64(90), "total": int64(100)},
	}}); err != nil {
		t.Fatal(err)
	}
	buckets := []repository.TimeRange{
		{StartTime: base, EndTime: base.Add(15 * time.Second)},
		{StartTime: base.Add(15 * time.Second), EndTime: base.Add(25 * time.Second)},
		{StartTime: base.Add(80 * time.Second), EndTime: base.Add(100 * time.Second)},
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

func TestGPUHistoryExcludesUnsupportedStaleAndLegacyNumbers(t *testing.T) {
	repo := newTestRepo(t)
	ctx := context.Background()
	base := time.Now().UTC()
	rows := []repository.MetricObservation{
		{CollectorName: "gpu", Values: map[string]interface{}{"total_usage_percent": 0.0, "total_usage_percent_status": "measured", "used_memory_mb": 0.0, "used_memory_mb_status": "measured"}},
		{CollectorName: "gpu", Values: map[string]interface{}{"total_usage_percent": 0.0, "total_usage_percent_status": "unsupported", "used_memory_mb": 0.0, "used_memory_mb_status": "stale"}},
		{CollectorName: "gpu", Values: map[string]interface{}{"total_usage_percent": 99.0, "total_memory_mb": 8192.0}},
	}
	for index, row := range rows {
		if err := repo.SaveMetricCycle(ctx, fmt.Sprintf("gpu-history-%d", index), base.Add(time.Duration(index)*time.Second), []repository.MetricObservation{row}); err != nil {
			t.Fatal(err)
		}
	}
	rangeFilter := repository.TimeRange{StartTime: base.Add(-time.Second), EndTime: base.Add(time.Minute)}
	for _, key := range []string{"total_usage_percent", "used_memory_mb"} {
		points, err := repo.GetHistoricalMetrics(ctx, key, rangeFilter)
		if err != nil || len(points) != 1 || points[0].Value != 0 {
			t.Fatalf("%s history=%+v err=%v; want only measured zero", key, points, err)
		}
	}
	points, err := repo.GetHistoricalMetrics(ctx, "total_memory_mb", rangeFilter)
	if err != nil || len(points) != 0 {
		t.Fatalf("legacy GPU memory became historical measurement: %+v err=%v", points, err)
	}
}

func TestGetEarliestMetricTime(t *testing.T) {
	repo := newTestRepo(t)
	ctx := context.Background()

	_, err := repo.GetEarliestMetricTime(ctx)
	if err == nil {
		t.Fatal("expected error for empty metrics")
	}

	saveTestMetric(t, repo, "cpu", map[string]interface{}{"usage_percent": 10.0})

	ts, err := repo.GetEarliestMetricTime(ctx)
	if err != nil {
		t.Fatalf("GetEarliestMetricTime: %v", err)
	}
	if ts.IsZero() {
		t.Fatal("expected non-zero timestamp")
	}
}

// ---------------------------------------------------------------------------
// Investigations
// ---------------------------------------------------------------------------

func TestInvestigationCRUD(t *testing.T) {
	repo := newTestRepo(t)
	ctx := context.Background()

	inv := &models.Investigation{
		ID:        "inv-1",
		Status:    "in_progress",
		AnomalyID: "anom-1",
		StartTime: time.Now(),
		Progress:  50,
		Findings:  "initial findings",
	}

	if err := repo.CreateInvestigation(ctx, inv); err != nil {
		t.Fatalf("CreateInvestigation: %v", err)
	}

	got, err := repo.GetInvestigation(ctx, "inv-1")
	if err != nil {
		t.Fatalf("GetInvestigation: %v", err)
	}
	if got.Status != "in_progress" {
		t.Errorf("expected in_progress, got %s", got.Status)
	}
	if got.Findings != "initial findings" {
		t.Errorf("expected 'initial findings', got %s", got.Findings)
	}

	// Update
	inv.Status = "completed"
	inv.Findings = "updated findings"
	if err := repo.UpdateInvestigation(ctx, inv); err != nil {
		t.Fatalf("UpdateInvestigation: %v", err)
	}

	got, err = repo.GetInvestigation(ctx, "inv-1")
	if err != nil {
		t.Fatalf("GetInvestigation after update: %v", err)
	}
	if got.Status != "completed" {
		t.Errorf("expected completed, got %s", got.Status)
	}
}

func TestListInvestigations(t *testing.T) {
	repo := newTestRepo(t)
	ctx := context.Background()

	if err := repo.CreateInvestigation(ctx, &models.Investigation{ID: "inv-1", Status: "completed", StartTime: time.Now()}); err != nil {
		t.Fatalf("CreateInvestigation(inv-1): %v", err)
	}
	if err := repo.CreateInvestigation(ctx, &models.Investigation{ID: "inv-2", Status: "in_progress", StartTime: time.Now()}); err != nil {
		t.Fatalf("CreateInvestigation(inv-2): %v", err)
	}

	all, err := repo.ListInvestigations(ctx, repository.InvestigationFilter{})
	if err != nil {
		t.Fatalf("ListInvestigations: %v", err)
	}
	if len(all) != 2 {
		t.Errorf("expected 2, got %d", len(all))
	}

	filtered, err := repo.ListInvestigations(ctx, repository.InvestigationFilter{Status: "completed"})
	if err != nil {
		t.Fatalf("ListInvestigations with filter: %v", err)
	}
	if len(filtered) != 1 {
		t.Errorf("expected 1, got %d", len(filtered))
	}
}

func TestGetLatestInvestigation(t *testing.T) {
	repo := newTestRepo(t)
	ctx := context.Background()

	if err := repo.CreateInvestigation(ctx, &models.Investigation{ID: "inv-old", Status: "completed", StartTime: time.Now().Add(-1 * time.Hour)}); err != nil {
		t.Fatalf("CreateInvestigation(inv-old): %v", err)
	}
	if err := repo.CreateInvestigation(ctx, &models.Investigation{ID: "inv-new", Status: "in_progress", StartTime: time.Now()}); err != nil {
		t.Fatalf("CreateInvestigation(inv-new): %v", err)
	}

	latest, err := repo.GetLatestInvestigation(ctx)
	if err != nil {
		t.Fatalf("GetLatestInvestigation: %v", err)
	}
	if latest.ID != "inv-new" {
		t.Errorf("expected inv-new, got %s", latest.ID)
	}
}

func TestSaveInvestigationStep(t *testing.T) {
	repo := newTestRepo(t)
	ctx := context.Background()

	if err := repo.CreateInvestigation(ctx, &models.Investigation{ID: "inv-1", Status: "in_progress", StartTime: time.Now()}); err != nil {
		t.Fatalf("CreateInvestigation: %v", err)
	}

	step := &models.InvestigationStep{
		Name:      "collect-metrics",
		Status:    "completed",
		StartTime: time.Now(),
		Findings:  "metrics collected",
	}
	if err := repo.SaveInvestigationStep(ctx, "inv-1", step); err != nil {
		t.Fatalf("SaveInvestigationStep: %v", err)
	}

	inv, _ := repo.GetInvestigation(ctx, "inv-1")
	if len(inv.Steps) != 1 {
		t.Fatalf("expected 1 step, got %d", len(inv.Steps))
	}
	if inv.Steps[0].Name != "collect-metrics" {
		t.Errorf("expected collect-metrics, got %s", inv.Steps[0].Name)
	}
}

func TestSaveInvestigationStepNotFound(t *testing.T) {
	repo := newTestRepo(t)
	ctx := context.Background()

	err := repo.SaveInvestigationStep(ctx, "nonexistent", &models.InvestigationStep{Name: "test"})
	if err == nil {
		t.Fatal("expected error for nonexistent investigation")
	}
}

// ---------------------------------------------------------------------------
// Reports
// ---------------------------------------------------------------------------

func TestReportCRUD(t *testing.T) {
	repo := newTestRepo(t)
	ctx := context.Background()

	report := &models.Report{
		ID:          "rpt-1",
		Type:        "daily",
		GeneratedAt: time.Now(),
		Data:        map[string]interface{}{"key": "value"},
		Format:      "json",
	}

	if err := repo.CreateReport(ctx, report); err != nil {
		t.Fatalf("CreateReport: %v", err)
	}

	got, err := repo.GetReport(ctx, "rpt-1")
	if err != nil {
		t.Fatalf("GetReport: %v", err)
	}
	if got.Type != "daily" {
		t.Errorf("expected daily, got %s", got.Type)
	}
}

func TestListReports(t *testing.T) {
	repo := newTestRepo(t)
	ctx := context.Background()

	if err := repo.CreateReport(ctx, &models.Report{ID: "rpt-1", Type: "daily", GeneratedAt: time.Now()}); err != nil {
		t.Fatalf("CreateReport(rpt-1): %v", err)
	}
	if err := repo.CreateReport(ctx, &models.Report{ID: "rpt-2", Type: "weekly", GeneratedAt: time.Now()}); err != nil {
		t.Fatalf("CreateReport(rpt-2): %v", err)
	}

	all, err := repo.ListReports(ctx, repository.ReportFilter{})
	if err != nil {
		t.Fatalf("ListReports: %v", err)
	}
	if len(all) != 2 {
		t.Errorf("expected 2, got %d", len(all))
	}

	filtered, err := repo.ListReports(ctx, repository.ReportFilter{Type: "daily"})
	if err != nil {
		t.Fatalf("ListReports with filter: %v", err)
	}
	if len(filtered) != 1 {
		t.Errorf("expected 1, got %d", len(filtered))
	}
}

func TestEnhancedReportCRUD(t *testing.T) {
	repo := newTestRepo(t)
	ctx := context.Background()

	report := &models.EnhancedSystemReport{
		ReportID:    "erpt-1",
		ReportType:  "comprehensive",
		GeneratedAt: time.Now(),
		SignalCoverage: []models.ReportSignalCoverage{{
			Signal: "cpu_usage", Units: "percent", TotalSamples: 4, MeasuredSamples: 3,
			UnavailableSamples: 1, StateCounts: map[string]int{"measured": 3, "failed": 1},
			Sources: []string{"linux/proc-stat"},
		}},
		Alerts: []models.ReportAlertEvidence{{
			ID: "alert-1", Severity: "warning", MetricName: "cpu_usage_percent", MetricValue: 97,
			ObservationSource: "linux/proc-stat", ObservationUnits: "percent", ObservationCycleID: "cycle-7",
			Details: map[string]interface{}{"signal_evidence": map[string]interface{}{"memory_psi_full_avg60": map[string]interface{}{"status": "measured", "value": 7.5, "provenance": "linux/psi", "units": "percent"}}},
		}},
		AlertsCount: 1, ActiveAlertsCount: 0,
	}

	if err := repo.SaveEnhancedReport(ctx, report); err != nil {
		t.Fatalf("SaveEnhancedReport: %v", err)
	}

	got, err := repo.GetEnhancedReport(ctx, "erpt-1")
	if err != nil {
		t.Fatalf("GetEnhancedReport: %v", err)
	}
	if got.ReportType != "comprehensive" {
		t.Errorf("expected comprehensive, got %s", got.ReportType)
	}
	if len(got.SignalCoverage) != 1 || got.SignalCoverage[0].MeasuredSamples != 3 || got.SignalCoverage[0].StateCounts["failed"] != 1 || len(got.Alerts) != 1 || got.Alerts[0].ObservationSource != "linux/proc-stat" || got.Alerts[0].ObservationCycleID != "cycle-7" || got.AlertsCount != 1 || got.ActiveAlertsCount != 0 {
		t.Fatalf("saved report lost coverage or alert evidence: %+v", got)
	}
	details := got.Alerts[0].Details["signal_evidence"].(map[string]interface{})["memory_psi_full_avg60"].(map[string]interface{})
	if details["status"] != "measured" || details["value"] != 7.5 || details["provenance"] != "linux/psi" {
		t.Fatalf("saved report lost nested alert signal evidence: %#v", got.Alerts[0].Details)
	}

	list, err := repo.ListEnhancedReports(ctx)
	if err != nil {
		t.Fatalf("ListEnhancedReports: %v", err)
	}
	if len(list) != 1 {
		t.Errorf("expected 1, got %d", len(list))
	}
}

// ---------------------------------------------------------------------------
// Thresholds (in-memory)
// ---------------------------------------------------------------------------

func TestThresholdDefaults(t *testing.T) {
	repo := newTestRepo(t)
	ctx := context.Background()

	thresholds, err := repo.GetActiveThresholds(ctx)
	if err != nil {
		t.Fatalf("GetActiveThresholds: %v", err)
	}
	if len(thresholds) < 2 {
		t.Fatalf("expected at least 2 default thresholds, got %d", len(thresholds))
	}
}

func TestThresholdCRUD(t *testing.T) {
	repo := newTestRepo(t)
	ctx := context.Background()

	th := &models.Threshold{
		MetricName:        "disk_usage",
		WarningThreshold:  80,
		CriticalThreshold: 90,
		Enabled:           true,
	}

	if err := repo.SaveThreshold(ctx, th); err != nil {
		t.Fatalf("SaveThreshold: %v", err)
	}

	got, err := repo.GetThreshold(ctx, "disk_usage")
	if err != nil {
		t.Fatalf("GetThreshold: %v", err)
	}
	if got.WarningThreshold != 80 {
		t.Errorf("expected 80, got %f", got.WarningThreshold)
	}

	if err := repo.DeleteThreshold(ctx, "disk_usage"); err != nil {
		t.Fatalf("DeleteThreshold: %v", err)
	}

	_, err = repo.GetThreshold(ctx, "disk_usage")
	if err == nil {
		t.Fatal("expected error after delete")
	}
}

func TestThresholdViolation(t *testing.T) {
	repo := newTestRepo(t)
	ctx := context.Background()

	violation := &models.ThresholdViolation{
		MetricName:     "cpu_usage",
		CurrentValue:   96.5,
		ThresholdValue: 95.0,
		Severity:       "critical",
		ViolationType:  "critical",
		Timestamp:      time.Now(),
	}

	if err := repo.SaveThresholdViolation(ctx, violation); err != nil {
		t.Fatalf("SaveThresholdViolation: %v", err)
	}

	violations, err := repo.GetThresholdViolations(ctx, repository.TimeRange{
		StartTime: time.Now().Add(-1 * time.Minute),
		EndTime:   time.Now().Add(1 * time.Minute),
	})
	if err != nil {
		t.Fatalf("GetThresholdViolations: %v", err)
	}
	if len(violations) != 1 {
		t.Fatalf("expected 1 violation, got %d", len(violations))
	}
	if violations[0].CurrentValue != 96.5 {
		t.Errorf("expected 96.5, got %f", violations[0].CurrentValue)
	}
}

// ---------------------------------------------------------------------------
// Alerts
// ---------------------------------------------------------------------------

func TestAlertCRUD(t *testing.T) {
	repo := newTestRepo(t)
	ctx := context.Background()

	alert := &models.Alert{
		ID:          "alert-1",
		Type:        "threshold",
		Severity:    "critical",
		Message:     "CPU usage exceeded threshold",
		MetricName:  "cpu_usage",
		MetricValue: 96.5,
		Details: map[string]interface{}{
			"observation_status": "measured", "observation_provenance": "native/proc-stat",
			"observation_units": "percent", "observation_cycle_id": "cycle-7",
			"observation_observed_at": "2026-12-07T20:00:00Z",
			"signal_evidence":         map[string]interface{}{"psi": map[string]interface{}{"status": "failed", "reason": "read denied", "provenance": "linux/psi", "units": "percent"}},
		},
		Timestamp: time.Now(),
	}

	if err := repo.CreateAlert(ctx, alert); err != nil {
		t.Fatalf("CreateAlert: %v", err)
	}

	got, err := repo.GetAlert(ctx, "alert-1")
	if err != nil {
		t.Fatalf("GetAlert: %v", err)
	}
	if got.Severity != "critical" {
		t.Errorf("expected critical, got %s", got.Severity)
	}
	if got.Details["observation_status"] != "measured" || got.Details["observation_provenance"] != "native/proc-stat" || got.Details["observation_units"] != "percent" || got.Details["observation_cycle_id"] != "cycle-7" || got.Details["observation_observed_at"] != "2026-12-07T20:00:00Z" {
		t.Fatalf("persisted alert evidence = %#v, want observation witness", got.Details)
	}
	psi := got.Details["signal_evidence"].(map[string]interface{})["psi"].(map[string]interface{})
	if psi["status"] != "failed" || psi["reason"] != "read denied" || psi["provenance"] != "linux/psi" {
		t.Fatalf("persisted alert lost unavailable pressure signal witness: %#v", psi)
	}

	// Update
	alert.Message = "updated message"
	if err := repo.UpdateAlert(ctx, alert); err != nil {
		t.Fatalf("UpdateAlert: %v", err)
	}

	got, _ = repo.GetAlert(ctx, "alert-1")
	if got.Message != "updated message" {
		t.Errorf("expected 'updated message', got %s", got.Message)
	}
}

func TestAlertAcknowledgeAndResolve(t *testing.T) {
	repo := newTestRepo(t)
	ctx := context.Background()

	if err := repo.CreateAlert(ctx, &models.Alert{
		ID:        "alert-1",
		Type:      "threshold",
		Severity:  "warning",
		Message:   "test",
		Timestamp: time.Now(),
	}); err != nil {
		t.Fatalf("CreateAlert: %v", err)
	}

	// Acknowledge
	expected, err := repo.GetAlert(ctx, "alert-1")
	if err != nil {
		t.Fatal(err)
	}
	if err := repo.AcknowledgeAlert(ctx, expected, "admin"); err != nil {
		t.Fatalf("AcknowledgeAlert: %v", err)
	}

	got, _ := repo.GetAlert(ctx, "alert-1")
	if got.AckedAt == nil {
		t.Fatal("expected AckedAt to be set")
	}
	if got.AckedBy != "admin" {
		t.Errorf("expected admin, got %s", got.AckedBy)
	}

	// Resolve
	if err := repo.ResolveAlert(ctx, "alert-1"); err != nil {
		t.Fatalf("ResolveAlert: %v", err)
	}

	got, _ = repo.GetAlert(ctx, "alert-1")
	if got.ResolvedAt == nil {
		t.Fatal("expected ResolvedAt to be set")
	}
}

func TestGetActiveAlerts(t *testing.T) {
	repo := newTestRepo(t)
	ctx := context.Background()

	if err := repo.CreateAlert(ctx, &models.Alert{ID: "alert-1", Type: "threshold", Severity: "warning", Message: "t1", Timestamp: time.Now()}); err != nil {
		t.Fatalf("CreateAlert(alert-1): %v", err)
	}
	if err := repo.CreateAlert(ctx, &models.Alert{ID: "alert-2", Type: "threshold", Severity: "critical", Message: "t2", Timestamp: time.Now()}); err != nil {
		t.Fatalf("CreateAlert(alert-2): %v", err)
	}

	if err := repo.ResolveAlert(ctx, "alert-1"); err != nil {
		t.Fatalf("ResolveAlert: %v", err)
	}

	active, err := repo.GetActiveAlerts(ctx)
	if err != nil {
		t.Fatalf("GetActiveAlerts: %v", err)
	}
	if len(active) != 1 {
		t.Fatalf("expected 1 active alert, got %d", len(active))
	}
	if active[0].ID != "alert-2" {
		t.Errorf("expected alert-2, got %s", active[0].ID)
	}
}

func TestListAlerts(t *testing.T) {
	repo := newTestRepo(t)
	ctx := context.Background()

	if err := repo.CreateAlert(ctx, &models.Alert{ID: "a1", Type: "threshold", Severity: "warning", Message: "t1", Timestamp: time.Now()}); err != nil {
		t.Fatalf("CreateAlert(a1): %v", err)
	}
	if err := repo.CreateAlert(ctx, &models.Alert{ID: "a2", Type: "anomaly", Severity: "critical", Message: "t2", Timestamp: time.Now()}); err != nil {
		t.Fatalf("CreateAlert(a2): %v", err)
	}

	byType, err := repo.ListAlerts(ctx, repository.AlertFilter{Type: "threshold"})
	if err != nil {
		t.Fatalf("ListAlerts by type: %v", err)
	}
	if len(byType) != 1 {
		t.Errorf("expected 1, got %d", len(byType))
	}

	bySev, err := repo.ListAlerts(ctx, repository.AlertFilter{Severity: "critical"})
	if err != nil {
		t.Fatalf("ListAlerts by severity: %v", err)
	}
	if len(bySev) != 1 {
		t.Errorf("expected 1, got %d", len(bySev))
	}
}

func TestAlertNotFound(t *testing.T) {
	repo := newTestRepo(t)
	ctx := context.Background()

	_, err := repo.GetAlert(ctx, "nonexistent")
	if err == nil {
		t.Fatal("expected error for nonexistent alert")
	}

	err = repo.AcknowledgeAlert(ctx, &models.Alert{ID: "nonexistent"}, "admin")
	if err == nil {
		t.Fatal("expected error for nonexistent alert acknowledge")
	}

	err = repo.ResolveAlert(ctx, "nonexistent")
	if err == nil {
		t.Fatal("expected error for nonexistent alert resolve")
	}
}

func TestRecentClearanceRetainsIndependentAcknowledgement(t *testing.T) {
	db, err := NewRepository(filepath.Join(t.TempDir(), "recovery.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()
	now := time.Now().UTC()
	for i, id := range []string{"long-running", "brief"} {
		alert := &models.Alert{ID: id, Type: "condition", Severity: "warning", Message: "CPU", Timestamp: now.Add(time.Duration(i-3) * time.Hour)}
		if err := db.CreateAlert(ctx, alert); err != nil {
			t.Fatal(err)
		}
		if err := db.AcknowledgeAlert(ctx, alert, "operator"); err != nil {
			t.Fatal(err)
		}
		end := now.Add(-time.Duration(i) * time.Minute)
		alert.ResolvedAt = &end
		if err := db.UpdateAlert(ctx, alert); err != nil {
			t.Fatal(err)
		}
	}
	recent, err := db.ListAlerts(ctx, repository.AlertFilter{Status: "resolved", Limit: 1})
	if err != nil || len(recent) != 1 || recent[0].ID != "long-running" || recent[0].AckedBy != "operator" || recent[0].AckedAt == nil {
		t.Fatalf("incorrect recovery history: %+v %v", recent, err)
	}
}
