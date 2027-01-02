package jobs

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/vrooli/api-core/database"
)

type WeeklySchedule struct {
	WorkspaceID, Timezone, LocalTime string
	Enabled                          bool
	Weekday                          time.Weekday
	StartsOn                         string
	Revision                         int64
}

type WeeklyDraft struct {
	Period, FromDate, ToDate string
	BaseRevision             int64
	DraftJSON                string
}

type WeeklyDraftGenerator func(context.Context, string, []string) (draftJSON string, baseRevision int64, err error)

type WeeklyStore struct{ db database.SQLExecutor }

func NewWeeklyStore(db database.SQLExecutor) *WeeklyStore { return &WeeklyStore{db: db} }

const (
	weeklyDraftAttemptLimit = 3
	weeklyDraftAttemptTime  = time.Minute
)

func (s *WeeklyStore) GetSchedule(ctx context.Context, workspaceID string) (WeeklySchedule, error) {
	cfg, err := scanWeekly(s.db.QueryRowContext(ctx, `SELECT workspace_id,enabled,weekday,local_time,timezone,starts_on,revision FROM recurring_plan_settings WHERE workspace_id=?`, workspaceID))
	if errors.Is(err, sql.ErrNoRows) {
		return WeeklySchedule{WorkspaceID: workspaceID, Weekday: time.Sunday, LocalTime: "09:00"}, nil
	}
	return cfg, err
}

func ValidateWeeklySchedule(cfg WeeklySchedule) error {
	if cfg.Weekday < time.Sunday || cfg.Weekday > time.Saturday {
		return errors.New("weekday is invalid")
	}
	if _, err := time.Parse("15:04", cfg.LocalTime); err != nil || len(cfg.LocalTime) != 5 {
		return errors.New("local time must use HH:MM")
	}
	if cfg.Timezone == "" || cfg.Timezone == "Local" {
		return errors.New("an explicit IANA timezone is required")
	}
	if _, err := time.LoadLocation(cfg.Timezone); err != nil {
		return errors.New("timezone must be an IANA name")
	}
	return nil
}

func (s *WeeklyStore) SaveSchedule(ctx context.Context, cfg WeeklySchedule, now time.Time) error {
	if err := ValidateWeeklySchedule(cfg); err != nil {
		return err
	}
	zone, _ := time.LoadLocation(cfg.Timezone)
	_, err := s.db.ExecContext(ctx, `INSERT INTO recurring_plan_settings(workspace_id,enabled,weekday,local_time,timezone,starts_on,revision)
		VALUES(?,?,?,?,?,?,1) ON CONFLICT(workspace_id) DO UPDATE SET enabled=excluded.enabled,weekday=excluded.weekday,
		local_time=excluded.local_time,timezone=excluded.timezone,starts_on=excluded.starts_on,revision=recurring_plan_settings.revision+1
		WHERE recurring_plan_settings.enabled<>excluded.enabled OR recurring_plan_settings.weekday<>excluded.weekday
		   OR recurring_plan_settings.local_time<>excluded.local_time OR recurring_plan_settings.timezone<>excluded.timezone`,
		cfg.WorkspaceID, cfg.Enabled, cfg.Weekday, cfg.LocalTime, cfg.Timezone, now.In(zone).Format(time.DateOnly))
	return err
}

func (s *WeeklyStore) LatestDraft(ctx context.Context, workspaceID string) (*WeeklyDraft, error) {
	var draft WeeklyDraft
	err := s.db.QueryRowContext(ctx, `SELECT period,from_date,to_date,base_revision,draft_json FROM recurring_plan_drafts
		WHERE workspace_id=? AND dismissed=0 ORDER BY period DESC LIMIT 1`, workspaceID).
		Scan(&draft.Period, &draft.FromDate, &draft.ToDate, &draft.BaseRevision, &draft.DraftJSON)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return &draft, err
}

func (s *WeeklyStore) Dismiss(ctx context.Context, workspaceID, period string) error {
	if _, err := time.Parse(time.DateOnly, period); err != nil {
		return errors.New("invalid weekly period")
	}
	// A newer proposal supersedes earlier badges. Checking existence keeps a
	// malformed or future request from acknowledging proposals it never saw.
	_, err := s.db.ExecContext(ctx, `UPDATE recurring_plan_drafts SET dismissed=1
		WHERE workspace_id=? AND period<=? AND EXISTS(
			SELECT 1 FROM recurring_plan_drafts WHERE workspace_id=? AND period=?
		)`, workspaceID, period, workspaceID, period)
	return err
}

func (s *WeeklyStore) RunDue(ctx context.Context, now time.Time, generate WeeklyDraftGenerator) error {
	configs, err := s.enabledSchedules(ctx)
	if err != nil {
		return err
	}
	for _, cfg := range configs {
		if e := s.runSchedule(ctx, cfg, now, generate); e != nil {
			err = errors.Join(err, fmt.Errorf("weekly draft for workspace %s: %w", cfg.WorkspaceID, e))
		}
	}
	return err
}

func (s *WeeklyStore) runSchedule(ctx context.Context, cfg WeeklySchedule, now time.Time, generate WeeklyDraftGenerator) error {
	period, dates := dueWeek(cfg, now)
	if period == "" {
		return nil
	}
	attempt, err := s.claimAttempt(ctx, cfg, period, now)
	if err != nil || attempt == 0 {
		return err
	}
	generation, cancel := context.WithTimeout(ctx, weeklyDraftAttemptTime)
	defer cancel()
	draft, base, err := generate(generation, cfg.WorkspaceID, dates)
	if err != nil {
		return err
	}
	if err := generation.Err(); err != nil {
		return err
	}
	// Publish only while the configuration and the generation claim are current.
	_, err = s.db.ExecContext(ctx, `INSERT OR IGNORE INTO recurring_plan_drafts(workspace_id,period,from_date,to_date,base_revision,draft_json)
		SELECT cfg.workspace_id,?,?,?,?,? FROM recurring_plan_settings cfg JOIN recurring_plan_attempts run USING(workspace_id)
		WHERE cfg.workspace_id=? AND cfg.enabled=1 AND cfg.revision=? AND run.period=? AND run.schedule_revision=cfg.revision AND run.attempts=?`,
		period, dates[0], dates[len(dates)-1], base, draft, cfg.WorkspaceID, cfg.Revision, period, attempt)
	return err
}

func (s *WeeklyStore) claimAttempt(ctx context.Context, cfg WeeklySchedule, period string, now time.Time) (int, error) {
	// Claim before generation so a restarted or competing worker honors the
	// same budget and delay. An edit to the schedule can start a fresh attempt.
	var attempt int
	err := s.db.QueryRowContext(ctx, `INSERT INTO recurring_plan_attempts(workspace_id,period,schedule_revision,attempts,retry_after_ms)
		SELECT workspace_id,?,revision,1,? FROM recurring_plan_settings cfg
		WHERE workspace_id=? AND enabled=1 AND revision=? AND NOT EXISTS(
			SELECT 1 FROM recurring_plan_drafts WHERE workspace_id=cfg.workspace_id AND period=?
		) ON CONFLICT(workspace_id,period) DO UPDATE SET
			attempts=CASE WHEN schedule_revision=excluded.schedule_revision THEN attempts+1 ELSE 1 END,
			retry_after_ms=excluded.retry_after_ms + CASE WHEN schedule_revision=excluded.schedule_revision THEN ?*attempts ELSE 0 END,
			schedule_revision=excluded.schedule_revision
		WHERE schedule_revision<>excluded.schedule_revision OR (attempts<? AND retry_after_ms<=?)
		RETURNING attempts`, period, now.Add(weeklyDraftAttemptTime).UnixMilli(), cfg.WorkspaceID, cfg.Revision, period,
		weeklyDraftAttemptTime.Milliseconds(), weeklyDraftAttemptLimit, now.UnixMilli()).Scan(&attempt)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	return attempt, err
}

func (s *WeeklyStore) enabledSchedules(ctx context.Context) ([]WeeklySchedule, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT workspace_id,enabled,weekday,local_time,timezone,starts_on,revision FROM recurring_plan_settings WHERE enabled=1 ORDER BY workspace_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []WeeklySchedule
	for rows.Next() {
		cfg, err := scanWeekly(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, cfg)
	}
	return out, rows.Err()
}

func scanWeekly(row interface{ Scan(...any) error }) (WeeklySchedule, error) {
	var cfg WeeklySchedule
	err := row.Scan(&cfg.WorkspaceID, &cfg.Enabled, &cfg.Weekday, &cfg.LocalTime, &cfg.Timezone, &cfg.StartsOn, &cfg.Revision)
	return cfg, err
}

func dueWeek(cfg WeeklySchedule, now time.Time) (string, []string) {
	location, err := time.LoadLocation(cfg.Timezone)
	if err != nil || !cfg.Enabled {
		return "", nil
	}
	local := now.In(location)
	year, month, day := local.Date()
	// Use UTC as a civil-date arithmetic carrier, independent of transitions
	// at midnight in the selected zone.
	civil := time.Date(year, month, day, 12, 0, 0, 0, time.UTC)
	monday := civil.AddDate(0, 0, -((int(civil.Weekday()) + 6) % 7))
	due := monday.AddDate(0, 0, (int(cfg.Weekday)+6)%7)
	if due.Format(time.DateOnly) < cfg.StartsOn || civil.Before(due) ||
		(civil.Equal(due) && local.Format("15:04") < cfg.LocalTime) {
		return "", nil
	}
	dates := make([]string, 7)
	for i := range dates {
		dates[i] = due.AddDate(0, 0, i+1).Format(time.DateOnly)
	}
	return monday.Format(time.DateOnly), dates
}
