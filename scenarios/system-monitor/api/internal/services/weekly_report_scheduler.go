package services

import (
	"context"
	"time"

	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/logx"
	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/models"
)

// WeeklyReportGenerator is the System Monitor owner's persisted report path.
type WeeklyReportGenerator interface {
	GenerateReport(context.Context, string) (*models.EnhancedSystemReport, error)
}

// WeeklyReportScheduler persists the owner-headroom report on the schedule
// declared by system-monitor's weekly_detailed report configuration: Mondays
// at 09:00 in the host's local timezone.
type WeeklyReportScheduler struct {
	reports WeeklyReportGenerator
	log     logx.Logger
	loc     *time.Location
	loop    serviceLoop
}

func NewWeeklyReportScheduler(reports WeeklyReportGenerator, logger logx.Logger) *WeeklyReportScheduler {
	if logger == nil {
		logger = logx.Default()
	}
	return &WeeklyReportScheduler{reports: reports, log: logger, loc: time.Local}
}

func (s *WeeklyReportScheduler) WithLocation(loc *time.Location) *WeeklyReportScheduler {
	if loc != nil {
		s.loc = loc
	}
	return s
}

func (s *WeeklyReportScheduler) Start() {
	s.loop.Start(func(ctx context.Context) {
		for {
			next := NextWeeklyReportTime(time.Now().In(s.loc), s.loc)
			s.log.Info("next weekly host-headroom report scheduled", "at", next.Format(time.RFC3339), "timezone", s.loc.String())
			timer := time.NewTimer(time.Until(next))
			select {
			case <-ctx.Done():
				timer.Stop()
				return
			case <-timer.C:
				s.runOnce(ctx)
			}
		}
	})
}

func (s *WeeklyReportScheduler) Stop() { _ = s.loop.Stop(context.Background()) }

func (s *WeeklyReportScheduler) runOnce(ctx context.Context) {
	report, err := s.reports.GenerateReport(ctx, "weekly")
	if err != nil {
		s.log.Error("scheduled weekly host-headroom report failed", "error", err)
		return
	}
	if report == nil {
		s.log.Error("scheduled weekly host-headroom report returned no report")
		return
	}
	s.log.Info("scheduled weekly host-headroom report saved",
		"report_id", report.ReportID,
		"window_start", report.OwnerResources.WindowStart,
		"window_end", report.OwnerResources.WindowEnd,
		"process_groups", report.OwnerResources.ReturnedProcessGroups,
		"owner_count", len(report.OwnerResources.Owners),
		"complete", report.OwnerResources.Complete,
		"attribution_complete", report.OwnerResources.AttributionComplete,
		"swap_coverage_complete", report.OwnerResources.SwapCoverageComplete,
	)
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
