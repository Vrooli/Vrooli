package services

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/models"
	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/reports"
	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/repository/memory"
)

type recordingWeeklyReportGenerator struct {
	types []string
	err   error
}

type failingStartReceiptRepository struct {
	reports.ScheduleRunRepository
	err error
}

func (r failingStartReceiptRepository) StartScheduleRun(context.Context, string, time.Time) error {
	return r.err
}

func (g *recordingWeeklyReportGenerator) GenerateReport(_ context.Context, reportType string) (*models.EnhancedSystemReport, error) {
	g.types = append(g.types, reportType)
	if g.err != nil {
		return nil, g.err
	}
	return &models.EnhancedSystemReport{ReportID: "weekly-test", TimeRange: models.TimeRange{StartTime: time.Date(2026, 11, 30, 14, 0, 0, 0, time.UTC), EndTime: time.Date(2026, 12, 7, 14, 0, 0, 0, time.UTC)}, OwnerResources: models.OwnerResourceReport{}}, nil
}

func TestNextWeeklyReportTimeFollowsConfiguredMondayNineSchedule(t *testing.T) {
	loc, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name string
		now  string
		want string
	}{
		{"before monday", "2026-12-04T09:00:00-05:00", "2026-12-07T09:00:00-05:00"},
		{"after monday schedule", "2026-12-07T09:00:01-05:00", "2026-12-14T09:00:00-05:00"},
		{"exact schedule instant", "2026-12-07T09:00:00-05:00", "2026-12-14T09:00:00-05:00"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			now, err := time.Parse(time.RFC3339, tc.now)
			if err != nil {
				t.Fatal(err)
			}
			want, err := time.Parse(time.RFC3339, tc.want)
			if err != nil {
				t.Fatal(err)
			}
			if got := NextWeeklyReportTime(now, loc); !got.Equal(want) {
				t.Fatalf("NextWeeklyReportTime(%s) = %s, want %s", now, got, want)
			}
		})
	}
}

func TestWeeklyReportSchedulerUsesSystemMonitorWeeklyReportPath(t *testing.T) {
	generator := &recordingWeeklyReportGenerator{}
	scheduler := NewWeeklyReportScheduler(generator, nil)
	if _, err := scheduler.runOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(generator.types) != 1 || generator.types[0] != "weekly" {
		t.Fatalf("GenerateReport calls = %v, want [weekly]", generator.types)
	}
}

func TestWeeklyReportScheduleReceiptSuccessAndFailure(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct {
		name       string
		generation error
		wantStatus reports.ScheduleRunStatus
	}{
		{name: "success", wantStatus: reports.ScheduleRunSucceeded},
		{name: "failure", generation: errors.New("fixture report failure"), wantStatus: reports.ScheduleRunFailed},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repo := memory.NewRepository()
			generator := &recordingWeeklyReportGenerator{err: tc.generation}
			scheduler := NewWeeklyReportScheduler(generator, nil, repo)
			scheduledAt := time.Date(2026, 12, 7, 14, 0, 0, 0, time.UTC)
			run := reports.ScheduleRun{RunID: "weekly-test", ScheduleName: reports.WeeklyDetailedSchedule, ScheduledAt: scheduledAt,
				SchedulerInstance: "instance-a", BuildIdentity: "build-a", Status: reports.ScheduleRunScheduled,
				NextScheduledAt: scheduledAt.AddDate(0, 0, 7), CreatedAt: scheduledAt.Add(-time.Hour), UpdatedAt: scheduledAt.Add(-time.Hour)}
			if err := repo.ScheduleRun(ctx, run); err != nil {
				t.Fatal(err)
			}
			scheduler.runScheduled(ctx, run)
			got, err := repo.ListScheduleRuns(ctx, reports.WeeklyDetailedSchedule, 10)
			if err != nil || len(got) != 1 {
				t.Fatalf("ListScheduleRuns = %d, %v", len(got), err)
			}
			if got[0].Status != tc.wantStatus || got[0].StartedAt == nil || got[0].CompletedAt == nil {
				t.Fatalf("receipt = %+v, want terminal status %q with start/completion", got[0], tc.wantStatus)
			}
			if tc.generation == nil {
				if got[0].ReportID != "weekly-test" || got[0].ReportWindowStart == nil || got[0].ReportWindowEnd == nil {
					t.Fatalf("successful receipt missing report identity/window: %+v", got[0])
				}
			} else if got[0].Error != tc.generation.Error() {
				t.Fatalf("failure receipt error = %q, want %q", got[0].Error, tc.generation)
			}
		})
	}
}

func TestWeeklyReportScheduleReceiptRecoversAfterRestart(t *testing.T) {
	ctx := context.Background()
	repo := memory.NewRepository()
	due := time.Date(2026, 12, 7, 14, 0, 0, 0, time.UTC)
	run := reports.ScheduleRun{RunID: "weekly-old-instance", ScheduleName: reports.WeeklyDetailedSchedule,
		ScheduledAt: due, SchedulerInstance: "old-instance", BuildIdentity: "old-build", Status: reports.ScheduleRunScheduled,
		NextScheduledAt: due.AddDate(0, 0, 7), CreatedAt: due.Add(-time.Hour), UpdatedAt: due.Add(-time.Hour)}
	if err := repo.ScheduleRun(ctx, run); err != nil {
		t.Fatal(err)
	}
	if err := repo.StartScheduleRun(ctx, run.RunID, due); err != nil {
		t.Fatal(err)
	}
	if err := repo.InterruptUnfinishedScheduleRuns(ctx, due.Add(time.Minute), "new-instance"); err != nil {
		t.Fatal(err)
	}
	got, err := repo.ListScheduleRuns(ctx, reports.WeeklyDetailedSchedule, 10)
	if err != nil || len(got) != 1 {
		t.Fatalf("ListScheduleRuns = %d, %v", len(got), err)
	}
	if got[0].Status != reports.ScheduleRunInterrupted || got[0].CompletedAt == nil || got[0].Error == "" {
		t.Fatalf("recovered receipt = %+v, want interrupted with completion and reason", got[0])
	}
	newRun := newScheduledWeeklyRun(due.Add(time.Minute), time.UTC, "new-instance", "new-build")
	if newRun.ScheduledAt.Equal(due) || newRun.SchedulerInstance != "new-instance" || newRun.BuildIdentity != "new-build" || newRun.NextScheduledAt.IsZero() {
		t.Fatalf("restart schedule = %+v", newRun)
	}
}

func TestWeeklyReportSchedulerSkipsGenerationWhenRunningReceiptCannotBePersisted(t *testing.T) {
	ctx := context.Background()
	base := memory.NewRepository()
	due := time.Date(2026, 12, 7, 14, 0, 0, 0, time.UTC)
	run := reports.ScheduleRun{RunID: "weekly-start-failure", ScheduleName: reports.WeeklyDetailedSchedule,
		ScheduledAt: due, SchedulerInstance: "instance-a", BuildIdentity: "build-a", Status: reports.ScheduleRunScheduled,
		NextScheduledAt: due.AddDate(0, 0, 7), CreatedAt: due, UpdatedAt: due}
	if err := base.ScheduleRun(ctx, run); err != nil {
		t.Fatal(err)
	}
	generator := &recordingWeeklyReportGenerator{}
	scheduler := NewWeeklyReportScheduler(generator, nil, failingStartReceiptRepository{
		ScheduleRunRepository: base,
		err:                   errors.New("receipt store unavailable"),
	})
	scheduler.runScheduled(ctx, run)
	if len(generator.types) != 0 {
		t.Fatalf("report generation calls = %v, want none without a running receipt", generator.types)
	}
}
