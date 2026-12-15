package services

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"
	"runtime/debug"
	"time"

	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/logx"
	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/models"
	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/reports"
)

// WeeklyReportGenerator is the System Monitor owner's persisted report path.
type WeeklyReportGenerator interface {
	GenerateReport(context.Context, string) (*models.EnhancedSystemReport, error)
}

// WeeklyReportScheduler persists a receipt before the scheduled fire, then
// updates it with start, completion, failure, and report window information.
type WeeklyReportScheduler struct {
	reports       WeeklyReportGenerator
	receipts      reports.ScheduleRunRepository
	log           logx.Logger
	loc           *time.Location
	instanceID    string
	buildIdentity string
	loop          serviceLoop
}

func NewWeeklyReportScheduler(generator WeeklyReportGenerator, logger logx.Logger, receiptRepos ...reports.ScheduleRunRepository) *WeeklyReportScheduler {
	if logger == nil {
		logger = logx.Default()
	}
	var receiptRepo reports.ScheduleRunRepository
	if len(receiptRepos) > 0 {
		receiptRepo = receiptRepos[0]
	}
	return &WeeklyReportScheduler{
		reports:       generator,
		receipts:      receiptRepo,
		log:           logger,
		loc:           time.Local,
		instanceID:    newSchedulerInstanceID(),
		buildIdentity: currentBuildIdentity(),
	}
}

func (s *WeeklyReportScheduler) WithLocation(loc *time.Location) *WeeklyReportScheduler {
	if loc != nil {
		s.loc = loc
	}
	return s
}

func (s *WeeklyReportScheduler) Start() {
	s.loop.Start(func(ctx context.Context) {
		if s.receipts != nil {
			if err := s.receipts.InterruptUnfinishedScheduleRuns(ctx, time.Now().UTC(), s.instanceID); err != nil {
				s.log.Error("recover unfinished weekly report receipts failed", "error", err)
			}
		}
		for {
			now := time.Now().In(s.loc)
			run := newScheduledWeeklyRun(now, s.loc, s.instanceID, s.buildIdentity)
			receiptReady := false
			if s.receipts != nil {
				if err := s.receipts.ScheduleRun(ctx, run); err != nil {
					s.log.Error("persist next weekly report schedule failed", "run_id", run.RunID, "error", err)
				} else {
					receiptReady = true
				}
			}
			s.log.Info("next weekly host-headroom report scheduled",
				"run_id", run.RunID,
				"at", run.ScheduledAt.In(s.loc).Format(time.RFC3339),
				"timezone", s.loc.String(),
				"next_at", run.NextScheduledAt.In(s.loc).Format(time.RFC3339),
				"scheduler_instance", s.instanceID,
				"build_identity", s.buildIdentity,
			)
			timer := time.NewTimer(time.Until(run.ScheduledAt))
			select {
			case <-ctx.Done():
				timer.Stop()
				return
			case <-timer.C:
				if receiptReady {
					s.runScheduled(ctx, run)
				} else {
					s.log.Error("skipping weekly report because its schedule receipt was not persisted", "run_id", run.RunID)
				}
			}
		}
	})
}

func (s *WeeklyReportScheduler) Stop() { _ = s.loop.Stop(context.Background()) }

// runOnce remains the direct report path used by focused service tests.
func (s *WeeklyReportScheduler) runOnce(ctx context.Context) (*models.EnhancedSystemReport, error) {
	return s.reports.GenerateReport(ctx, "weekly")
}

func (s *WeeklyReportScheduler) runScheduled(ctx context.Context, run reports.ScheduleRun) {
	started := time.Now().UTC()
	if s.receipts != nil {
		if err := s.receipts.StartScheduleRun(ctx, run.RunID, started); err != nil {
			s.log.Error("persist weekly report start failed", "run_id", run.RunID, "error", err)
			return
		}
	} else {
		s.log.Error("skipping weekly report because durable receipts are not configured", "run_id", run.RunID)
		return
	}

	report, generationErr := s.runOnce(ctx)
	completed := time.Now().UTC()
	run.CompletedAt = &completed
	run.UpdatedAt = completed
	if generationErr != nil {
		run.Status = reports.ScheduleRunFailed
		run.Error = generationErr.Error()
		s.log.Error("scheduled weekly host-headroom report failed", "run_id", run.RunID, "error", generationErr)
	} else if report == nil {
		run.Status = reports.ScheduleRunFailed
		run.Error = "report generator returned no report"
		s.log.Error("scheduled weekly host-headroom report returned no report", "run_id", run.RunID)
	} else {
		run.Status = reports.ScheduleRunSucceeded
		run.ReportID = report.ReportID
		start, end := report.TimeRange.StartTime.UTC(), report.TimeRange.EndTime.UTC()
		run.ReportWindowStart = &start
		run.ReportWindowEnd = &end
		s.log.Info("scheduled weekly host-headroom report saved",
			"run_id", run.RunID,
			"report_id", report.ReportID,
			"window_start", start,
			"window_end", end,
			"process_groups", report.OwnerResources.ReturnedProcessGroups,
			"owner_count", len(report.OwnerResources.Owners),
			"complete", report.OwnerResources.Complete,
			"attribution_complete", report.OwnerResources.AttributionComplete,
			"swap_coverage_complete", report.OwnerResources.SwapCoverageComplete,
		)
	}
	if s.receipts != nil {
		if err := s.receipts.FinishScheduleRun(ctx, run); err != nil {
			s.log.Error("persist weekly report outcome failed", "run_id", run.RunID, "status", run.Status, "error", err)
		}
	}
}

func newScheduledWeeklyRun(now time.Time, loc *time.Location, instanceID, buildIdentity string) reports.ScheduleRun {
	if loc == nil {
		loc = time.Local
	}
	due := NextWeeklyReportTime(now, loc)
	next := NextWeeklyReportTime(due.Add(time.Second), loc)
	created := now.UTC()
	return reports.ScheduleRun{
		RunID:             "weekly-owner-headroom-" + due.UTC().Format("20060102T150405Z"),
		ScheduleName:      reports.WeeklyDetailedSchedule,
		ScheduledAt:       due.UTC(),
		SchedulerInstance: instanceID,
		BuildIdentity:     buildIdentity,
		Status:            reports.ScheduleRunScheduled,
		NextScheduledAt:   next.UTC(),
		CreatedAt:         created,
		UpdatedAt:         created,
	}
}

func newSchedulerInstanceID() string {
	var raw [12]byte
	if _, err := rand.Read(raw[:]); err == nil {
		return hex.EncodeToString(raw[:])
	}
	host, _ := os.Hostname()
	return fmt.Sprintf("%s-%d-%d", host, os.Getpid(), time.Now().UnixNano())
}

func currentBuildIdentity() string {
	if value := os.Getenv("VROOLI_BUILD_ID"); value != "" {
		return value
	}
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return "unknown"
	}
	identity := info.GoVersion + " " + info.Main.Path + "@" + info.Main.Version
	for _, setting := range info.Settings {
		if setting.Key == "vcs.revision" {
			identity += " revision=" + setting.Value
		}
		if setting.Key == "vcs.modified" {
			identity += " modified=" + setting.Value
		}
	}
	return identity
}

// NextWeeklyReportTime returns the next Monday at 09:00 in loc. An exact
// schedule instant rolls to the following week so startup never races the
// same report twice.
func NextWeeklyReportTime(now time.Time, loc *time.Location) time.Time {
	if loc == nil {
		loc = time.Local
	}
	now = now.In(loc)
	days := (int(time.Monday) - int(now.Weekday()) + 7) % 7
	next := time.Date(now.Year(), now.Month(), now.Day()+days, 9, 0, 0, 0, loc)
	if !next.After(now) {
		next = next.AddDate(0, 0, 7)
	}
	return next
}
