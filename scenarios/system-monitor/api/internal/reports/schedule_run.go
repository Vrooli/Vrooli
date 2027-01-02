package reports

import (
	"context"
	"time"
)

const WeeklyDetailedSchedule = "weekly_detailed"

type ScheduleRunStatus string

const (
	ScheduleRunScheduled   ScheduleRunStatus = "scheduled"
	ScheduleRunRunning     ScheduleRunStatus = "running"
	ScheduleRunSucceeded   ScheduleRunStatus = "succeeded"
	ScheduleRunFailed      ScheduleRunStatus = "failed"
	ScheduleRunInterrupted ScheduleRunStatus = "interrupted"
)

// ScheduleRun records one scheduled report occurrence, including the next
// due time. A row is written when armed, then updated at start and completion.
type ScheduleRun struct {
	RunID             string            `json:"run_id"`
	ScheduleName      string            `json:"schedule_name"`
	ScheduledAt       time.Time         `json:"scheduled_at"`
	SchedulerInstance string            `json:"scheduler_instance"`
	BuildIdentity     string            `json:"build_identity"`
	Status            ScheduleRunStatus `json:"status"`
	StartedAt         *time.Time        `json:"started_at,omitempty"`
	CompletedAt       *time.Time        `json:"completed_at,omitempty"`
	ReportID          string            `json:"report_id,omitempty"`
	ReportWindowStart *time.Time        `json:"report_window_start,omitempty"`
	ReportWindowEnd   *time.Time        `json:"report_window_end,omitempty"`
	Error             string            `json:"error,omitempty"`
	NextScheduledAt   time.Time         `json:"next_scheduled_at"`
	CreatedAt         time.Time         `json:"created_at"`
	UpdatedAt         time.Time         `json:"updated_at"`
}

// ScheduleRunRepository persists recurring-report schedule receipts.
type ScheduleRunRepository interface {
	ScheduleRun(context.Context, ScheduleRun) error
	StartScheduleRun(context.Context, string, time.Time) error
	FinishScheduleRun(context.Context, ScheduleRun) error
	InterruptUnfinishedScheduleRuns(context.Context, time.Time, string) error
	ListScheduleRuns(context.Context, string, int) ([]ScheduleRun, error)
}
