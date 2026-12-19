package review

import (
	"cmp"
	"context"
	"database/sql"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/vrooli/api-core/schedule"

	"personal-planner/internal/estimates"
	"personal-planner/internal/goals"
	"personal-planner/internal/temporal"
)

type (
	SQLExecutor interface {
		QueryContext(context.Context, string, ...any) (*sql.Rows, error)
		QueryRowContext(context.Context, string, ...any) *sql.Row
		ExecContext(context.Context, string, ...any) (sql.Result, error)
	}
	DailySummary struct {
		LocalDate                                                                                    string
		PlannedMinutes, RecordedActiveMinutes, FocusSessionCount, ActiveGoalCount, UnrecordedMinutes int64
		CoverageNote                                                                                 string
		UnconfirmedSecondsOnDay, UnconfirmedSecondsFromSessionsStartedOnDay                          int64
		// FocusMinutes + LoggedMinutes = RecordedActiveMinutes.
		FocusMinutes, LoggedMinutes, OverPlanMinutes int64
		// ClosedAt is when the owner closed the day; DayState is past, today or future.
		ClosedAt, DayState string
	}
	WeeklySummary struct {
		WeekStartLocalDate                                                        string
		Days                                                                      []DailySummary
		PlannedMinutes, RecordedActiveMinutes, FocusSessionCount, ActiveGoalCount int64
		CoverageNote                                                              string
		FocusMinutes, LoggedMinutes                                               int64
		PlanDoneBasisPoints, AverageRecordedMinutesPerDay, OverPlanDayCount       int64
		GoalTime                                                                  []GoalTime
		UnlinkedTime                                                              []KindTime
		UnattributedMinutes                                                       int64
	}
	// GoalTime is a goal's recorded time in a week with its outlook.
	GoalTime struct {
		GoalID, Title, ColorToken, OutlookState               string
		Minutes, FinishedCount, PaceMinutesPerWeek, DaysEarly int64
	}
	// KindTime is recorded time on work without a goal, by task kind.
	KindTime struct {
		Kind    string
		Minutes int64
	}
	ReviewReflection struct{ LocalDate, Text, UpdatedAt string }
	Calibration      struct {
		Period          string             `json:"period"`
		AvgErrorPercent float64            `json:"avg_error_percent"`
		OverRatio       float64            `json:"over_ratio"`
		UnderRatio      float64            `json:"under_ratio"`
		ByCategory      map[string]float64 `json:"by_category"`
		AccuracyTrend   []float64          `json:"accuracy_trend"`
		SampleSize      int64              `json:"sample_size"`
		UpdatedAt       string             `json:"updated_at"`
	}
	AgentReadModel struct {
		EstimationBias Calibration `json:"estimation_bias"`
		GeneratedAt    string      `json:"generated_at"`
	}
	GoalVariance struct {
		GoalID        string `json:"goal_id"`
		TargetDate    string `json:"target_date"`
		CompletedDate string `json:"completed_date"`
		DeltaDays     int64  `json:"delta_days"`
		Label         string `json:"label"`
	}
	TodaySignals struct {
		OverdueCount   int64  `json:"overdue_count"`
		OverdueMinutes int64  `json:"overdue_minutes"`
		MomentumDays   int64  `json:"momentum_days"`
		Label          string `json:"label"`
	}
	GoalDrift struct {
		GoalID        string `json:"goal_id"`
		TargetDate    string `json:"target_date"`
		ExpectedBasis int64  `json:"expected_basis_points"`
		ActualBasis   int64  `json:"actual_basis_points"`
		DriftBasis    int64  `json:"drift_basis_points"`
		Label         string `json:"label"`
	}
	Reminder struct {
		ID        string `json:"id"`
		Kind      string `json:"kind"`
		Title     string `json:"title"`
		Body      string `json:"body"`
		StartDate string `json:"start_date"`
		StartMin  int64  `json:"start_minutes"`
	}
	ReminderPreferences struct {
		Enabled           bool   `json:"enabled"`
		QuietStartMinutes int64  `json:"quiet_start_minutes"`
		QuietEndMinutes   int64  `json:"quiet_end_minutes"`
		LeadMinutes       int64  `json:"lead_minutes"`
		UpdatedAt         string `json:"updated_at"`
	}
	Service interface {
		Daily(context.Context, string) (DailySummary, error)
		Weekly(context.Context, string) (WeeklySummary, error)
		Reflection(context.Context, string) (ReviewReflection, error)
		SaveReflection(context.Context, string, string) (ReviewReflection, error)
		CloseDay(context.Context, string, string) (DailySummary, ReviewReflection, error)
		Calibration(context.Context, string) (Calibration, error)
		AgentReadModel(context.Context, string) (AgentReadModel, error)
		GoalVariances(context.Context) ([]GoalVariance, error)
		TodaySignals(context.Context, string) (TodaySignals, error)
		GoalDrifts(context.Context, string) ([]GoalDrift, error)
		Reminders(context.Context, string) ([]Reminder, error)
		ReminderPreferences(context.Context) (ReminderPreferences, error)
		SaveReminderPreferences(context.Context, ReminderPreferences) (ReminderPreferences, error)
	}
	// GoalReader lists goals and their outlooks for the weekly review.
	GoalReader interface {
		List(context.Context) ([]goals.Goal, error)
	}
	OutlookReader interface {
		List(context.Context) ([]goals.Outlook, error)
	}
	service struct {
		db       SQLExecutor
		clock    schedule.Clock
		calendar goals.Calendar
		goals    GoalReader
		outlooks OutlookReader
	}
)

// NewService serves reads that need only the clock's own zone (reminders).
func NewService(db SQLExecutor, clock schedule.Clock) Service { return &service{db: db, clock: clock} }

// NewWorkspaceService serves the owner's review in the workspace calendar.
func NewWorkspaceService(db SQLExecutor, clock schedule.Clock, calendar goals.Calendar, goalReader GoalReader, outlooks OutlookReader) Service {
	return &service{db: db, clock: clock, calendar: calendar, goals: goalReader, outlooks: outlooks}
}

func (s *service) reviewCalendar(ctx context.Context) (*time.Location, time.Weekday, error) {
	if s.calendar == nil {
		return s.clock.Now().Location(), time.Monday, nil
	}
	return s.calendar(ctx)
}

func (s *service) Daily(ctx context.Context, localDate string) (DailySummary, error) {
	zone, _, err := s.reviewCalendar(ctx)
	if err != nil {
		return DailySummary{}, err
	}
	return s.dailyIn(ctx, localDate, zone)
}

func (s *service) dailyIn(ctx context.Context, localDate string, zone *time.Location) (DailySummary, error) {
	if localDate == "" {
		localDate = s.clock.Now().In(zone).Format(time.DateOnly)
	}
	parsed, err := time.Parse(time.DateOnly, localDate)
	if err != nil {
		return DailySummary{}, fmt.Errorf("local_date must be YYYY-MM-DD: %w", err)
	}
	begin, finish := temporal.DayBounds(parsed, zone)
	var focusSeconds, loggedSeconds, sessions, unconfirmedSeconds, unconfirmedStartedHere int64
	if err := s.db.QueryRowContext(ctx, reviewActivityOnDay, begin.Unix(), finish.Unix(), localDate).Scan(&focusSeconds, &loggedSeconds, &sessions, &unconfirmedSeconds, &unconfirmedStartedHere); err != nil {
		return DailySummary{}, fmt.Errorf("read focus history: %w", err)
	}
	var activeGoals int64
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM goals WHERE status = 'active'`).Scan(&activeGoals); err != nil {
		return DailySummary{}, fmt.Errorf("read goals: %w", err)
	}
	var plannedMinutes int64
	if err := s.db.QueryRowContext(ctx, `SELECT COALESCE(SUM(duration_minutes),0) FROM calendar_allocations WHERE local_date = ? AND state = 'accepted'`, localDate).Scan(&plannedMinutes); err != nil {
		return DailySummary{}, fmt.Errorf("read calendar allocations: %w", err)
	}
	coverage := "Accepted planned time and recorded activity are measured separately. Unrecorded time remains unknown."
	if unconfirmedSeconds > 0 {
		coverage += fmt.Sprintf(" %d minutes of timer activity on this day await confirmation.", unconfirmedSeconds/60)
	}
	if unconfirmedStartedHere > 0 && unconfirmedStartedHere != unconfirmedSeconds {
		coverage += fmt.Sprintf(" Sessions started on this day have %d minutes awaiting confirmation in total.", unconfirmedStartedHere/60)
	}
	var closedAt string
	if err := s.db.QueryRowContext(ctx, `SELECT COALESCE((SELECT closed_at FROM review_day_closures WHERE local_date=?),'')`, localDate).Scan(&closedAt); err != nil {
		return DailySummary{}, fmt.Errorf("read day closure: %w", err)
	}
	today := s.clock.Now().In(zone).Format(time.DateOnly)
	dayState := "today"
	switch {
	case localDate < today:
		dayState = "past"
	case localDate > today:
		dayState = "future"
	}
	focus, logged := focusSeconds/60, loggedSeconds/60
	return DailySummary{
		LocalDate: localDate, PlannedMinutes: plannedMinutes, RecordedActiveMinutes: focus + logged,
		FocusMinutes: focus, LoggedMinutes: logged, OverPlanMinutes: max(0, focus+logged-plannedMinutes),
		FocusSessionCount: sessions, ActiveGoalCount: activeGoals, CoverageNote: coverage,
		UnconfirmedSecondsOnDay: unconfirmedSeconds, UnconfirmedSecondsFromSessionsStartedOnDay: unconfirmedStartedHere,
		ClosedAt: closedAt, DayState: dayState,
	}, nil
}

func (s *service) AgentReadModel(ctx context.Context, period string) (AgentReadModel, error) {
	calibration, err := s.Calibration(ctx, period)
	if err != nil {
		return AgentReadModel{}, err
	}
	return AgentReadModel{EstimationBias: calibration, GeneratedAt: s.clock.Now().UTC().Format(time.RFC3339Nano)}, nil
}

func (s *service) ReminderPreferences(ctx context.Context) (ReminderPreferences, error) {
	var p ReminderPreferences
	var enabled int64
	err := s.db.QueryRowContext(ctx, `SELECT enabled,quiet_start_minutes,quiet_end_minutes,lead_minutes,updated_at FROM reminder_preferences WHERE id='workspace'`).Scan(&enabled, &p.QuietStartMinutes, &p.QuietEndMinutes, &p.LeadMinutes, &p.UpdatedAt)
	if err != nil {
		return ReminderPreferences{}, fmt.Errorf("read reminder preferences: %w", err)
	}
	p.Enabled = enabled != 0
	return p, nil
}

func (s *service) SaveReminderPreferences(ctx context.Context, p ReminderPreferences) (ReminderPreferences, error) {
	if p.QuietStartMinutes < 0 || p.QuietStartMinutes >= 1440 || p.QuietEndMinutes < 0 || p.QuietEndMinutes >= 1440 {
		return ReminderPreferences{}, fmt.Errorf("quiet hours must be within a day")
	}
	if p.LeadMinutes < 0 || p.LeadMinutes > 240 {
		return ReminderPreferences{}, fmt.Errorf("lead minutes must be between 0 and 240")
	}
	p.UpdatedAt = s.clock.Now().UTC().Format(time.RFC3339Nano)
	if _, err := s.db.ExecContext(ctx, `INSERT INTO reminder_preferences(id,enabled,quiet_start_minutes,quiet_end_minutes,lead_minutes,updated_at) VALUES ('workspace',?,?,?,?,?) ON CONFLICT(id) DO UPDATE SET enabled=excluded.enabled,quiet_start_minutes=excluded.quiet_start_minutes,quiet_end_minutes=excluded.quiet_end_minutes,lead_minutes=excluded.lead_minutes,updated_at=excluded.updated_at`, boolInt(p.Enabled), p.QuietStartMinutes, p.QuietEndMinutes, p.LeadMinutes, p.UpdatedAt); err != nil {
		return ReminderPreferences{}, fmt.Errorf("save reminder preferences: %w", err)
	}
	return p, nil
}

func (s *service) Weekly(ctx context.Context, weekStartLocalDate string) (WeeklySummary, error) {
	zone, weekStart, err := s.reviewCalendar(ctx)
	if err != nil {
		return WeeklySummary{}, err
	}
	if weekStartLocalDate == "" {
		today := s.clock.Now().In(zone)
		daysSinceStart := (int(today.Weekday()) - int(weekStart) + 7) % 7
		weekStartLocalDate = today.AddDate(0, 0, -daysSinceStart).Format(time.DateOnly)
	}
	start, err := time.Parse(time.DateOnly, weekStartLocalDate)
	if err != nil {
		return WeeklySummary{}, fmt.Errorf("week_start_local_date must be YYYY-MM-DD: %w", err)
	}
	result := WeeklySummary{WeekStartLocalDate: weekStartLocalDate, CoverageNote: "Each day separates accepted planned time from recorded focus. Unrecorded time remains unknown; no weekly completion claim is inferred."}
	for day := 0; day < 7; day++ {
		summary, err := s.dailyIn(ctx, start.AddDate(0, 0, day).Format(time.DateOnly), zone)
		if err != nil {
			return WeeklySummary{}, err
		}
		result.Days = append(result.Days, summary)
		result.PlannedMinutes += summary.PlannedMinutes
		result.RecordedActiveMinutes += summary.RecordedActiveMinutes
		result.FocusMinutes += summary.FocusMinutes
		result.LoggedMinutes += summary.LoggedMinutes
		result.FocusSessionCount += summary.FocusSessionCount
		if day == 0 {
			result.ActiveGoalCount = summary.ActiveGoalCount
		}
	}
	summarizeElapsedDays(&result)
	if err := s.attributeWeek(ctx, &result, zone, start); err != nil {
		return WeeklySummary{}, err
	}
	return result, nil
}

// summarizeElapsedDays computes plan completion over the days up to today.
// Each day counts at most its planned time, so a long day cannot hide a
// short one.
func summarizeElapsedDays(week *WeeklySummary) {
	var planned, done, recorded, days int64
	for _, day := range week.Days {
		if day.DayState == "future" {
			continue
		}
		days++
		planned += day.PlannedMinutes
		done += min(day.RecordedActiveMinutes, day.PlannedMinutes)
		recorded += day.RecordedActiveMinutes
		if day.OverPlanMinutes > 0 {
			week.OverPlanDayCount++
		}
	}
	if planned > 0 {
		week.PlanDoneBasisPoints = done * 10000 / planned
	}
	if days > 0 {
		week.AverageRecordedMinutesPerDay = recorded / days
	}
}

// attributeWeek splits the week's recorded time by goal, by kind for work
// without a goal, and time with no work item at all.
func (s *service) attributeWeek(ctx context.Context, week *WeeklySummary, zone *time.Location, start time.Time) error {
	week.GoalTime, week.UnlinkedTime = []GoalTime{}, []KindTime{}
	if s.goals == nil {
		return nil
	}
	end := start.AddDate(0, 0, 6)
	activity, err := estimates.ReadActivity(ctx, s.db, zone, start.Format(time.DateOnly), end.Format(time.DateOnly))
	if err != nil {
		return err
	}
	byGoal, byKind := map[string]int64{}, map[string]int64{}
	var unattributed int64
	for _, a := range activity {
		switch {
		case a.WorkItemID == "":
			unattributed += a.Seconds
		case a.GoalID != "":
			byGoal[a.GoalID] += a.Seconds
		default:
			byKind[estimates.NormalizeKind(a.Kind)] += a.Seconds
		}
	}
	week.UnattributedMinutes = unattributed / 60
	for kind, seconds := range byKind {
		week.UnlinkedTime = append(week.UnlinkedTime, KindTime{Kind: kind, Minutes: seconds / 60})
	}
	slices.SortFunc(week.UnlinkedTime, func(a, b KindTime) int {
		return cmp.Or(cmp.Compare(b.Minutes, a.Minutes), strings.Compare(a.Kind, b.Kind))
	})
	finished, err := finishedByGoal(ctx, s.db, zone, start, end)
	if err != nil {
		return err
	}
	list, err := s.goals.List(ctx)
	if err != nil {
		return err
	}
	outlooks := map[string]goals.Outlook{}
	if s.outlooks != nil {
		xs, err := s.outlooks.List(ctx)
		if err != nil {
			return err
		}
		for _, x := range xs {
			outlooks[x.GoalID] = x
		}
	}
	for _, g := range list {
		minutes := byGoal[g.ID] / 60
		if g.Status != goals.StatusActive && minutes == 0 {
			continue
		}
		outlook := outlooks[g.ID]
		week.GoalTime = append(week.GoalTime, GoalTime{GoalID: g.ID, Title: g.Title, ColorToken: g.ColorToken, Minutes: minutes,
			FinishedCount: finished[g.ID], PaceMinutesPerWeek: g.PaceMinutesPerWeek, OutlookState: outlook.State, DaysEarly: outlook.DaysEarly})
	}
	slices.SortFunc(week.GoalTime, func(a, b GoalTime) int {
		return cmp.Or(cmp.Compare(b.Minutes, a.Minutes), strings.Compare(a.Title, b.Title))
	})
	return nil
}

func finishedByGoal(ctx context.Context, db SQLExecutor, zone *time.Location, start, end time.Time) (map[string]int64, error) {
	rows, err := db.QueryContext(ctx, `SELECT goal_id,completed_at FROM work_items WHERE goal_id<>'' AND status='complete' AND completed_at>=? AND completed_at<?`,
		start.AddDate(0, 0, -2).Format(time.DateOnly), end.AddDate(0, 0, 3).Format(time.DateOnly))
	if err != nil {
		return nil, fmt.Errorf("read finished goal work: %w", err)
	}
	defer rows.Close()
	from, until := start.Format(time.DateOnly), end.Format(time.DateOnly)
	out := map[string]int64{}
	for rows.Next() {
		var goalID, completed string
		if err := rows.Scan(&goalID, &completed); err != nil {
			return nil, err
		}
		at, err := time.Parse(time.RFC3339Nano, completed)
		if err != nil {
			continue
		}
		if day := at.In(zone).Format(time.DateOnly); day >= from && day <= until {
			out[goalID]++
		}
	}
	return out, rows.Err()
}

const (
	maxReflectionRunes = 4000
	saveReflectionSQL  = `INSERT INTO review_reflections(local_date, text, updated_at) VALUES (?, ?, ?) ON CONFLICT(local_date) DO UPDATE SET text = excluded.text, updated_at = excluded.updated_at`
)

func (s *service) Reflection(ctx context.Context, localDate string) (ReviewReflection, error) {
	localDate, err := s.noteDate(ctx, localDate)
	if err != nil {
		return ReviewReflection{}, err
	}
	var reflection ReviewReflection
	err = s.db.QueryRowContext(ctx, `SELECT local_date, text, updated_at FROM review_reflections WHERE local_date = ?`, localDate).Scan(&reflection.LocalDate, &reflection.Text, &reflection.UpdatedAt)
	if err == sql.ErrNoRows {
		return ReviewReflection{LocalDate: localDate}, nil
	}
	if err != nil {
		return ReviewReflection{}, fmt.Errorf("read reflection: %w", err)
	}
	return reflection, nil
}

func (s *service) SaveReflection(ctx context.Context, localDate, text string) (ReviewReflection, error) {
	localDate, err := s.noteDate(ctx, localDate)
	if err != nil {
		return ReviewReflection{}, err
	}
	text = strings.TrimSpace(text)
	if text == "" {
		return ReviewReflection{}, fmt.Errorf("reflection text must not be empty")
	}
	if len([]rune(text)) > maxReflectionRunes {
		return ReviewReflection{}, fmt.Errorf("reflection text must be %d characters or fewer", maxReflectionRunes)
	}
	updatedAt := s.clock.Now().UTC().Format(time.RFC3339)
	if _, err := s.db.ExecContext(ctx, saveReflectionSQL, localDate, text, updatedAt); err != nil {
		return ReviewReflection{}, fmt.Errorf("save reflection: %w", err)
	}
	return ReviewReflection{LocalDate: localDate, Text: text, UpdatedAt: updatedAt}, nil
}

// CloseDay records that the owner reviewed the day. A non-empty line is
// saved as the day's reflection in the same transaction.
func (s *service) CloseDay(ctx context.Context, localDate, text string) (DailySummary, ReviewReflection, error) {
	localDate, err := s.noteDate(ctx, localDate)
	if err != nil {
		return DailySummary{}, ReviewReflection{}, err
	}
	text = strings.TrimSpace(text)
	if len([]rune(text)) > maxReflectionRunes {
		return DailySummary{}, ReviewReflection{}, fmt.Errorf("reflection text must be %d characters or fewer", maxReflectionRunes)
	}
	tx, err := beginTx(ctx, s.db)
	if err != nil {
		return DailySummary{}, ReviewReflection{}, err
	}
	defer tx.Rollback()
	now := s.clock.Now().UTC().Format(time.RFC3339)
	if text != "" {
		if _, err := tx.ExecContext(ctx, saveReflectionSQL, localDate, text, now); err != nil {
			return DailySummary{}, ReviewReflection{}, fmt.Errorf("save reflection: %w", err)
		}
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO review_day_closures(local_date,closed_at) VALUES (?,?) ON CONFLICT(local_date) DO UPDATE SET closed_at=excluded.closed_at`, localDate, now); err != nil {
		return DailySummary{}, ReviewReflection{}, fmt.Errorf("close day: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return DailySummary{}, ReviewReflection{}, err
	}
	reflection, err := s.Reflection(ctx, localDate)
	if err != nil {
		return DailySummary{}, ReviewReflection{}, err
	}
	summary, err := s.Daily(ctx, localDate)
	return summary, reflection, err
}

func beginTx(ctx context.Context, db SQLExecutor) (*sql.Tx, error) {
	txdb, ok := db.(interface {
		BeginTx(context.Context, *sql.TxOptions) (*sql.Tx, error)
	})
	if !ok {
		return nil, fmt.Errorf("review storage requires transactions")
	}
	return txdb.BeginTx(ctx, nil)
}

// Calibration compares each planned block with the actual time explicitly
// linked to it, grouped by the task kind of the block's work. It is derived
// on every read and never writes.
func (s *service) Calibration(ctx context.Context, period string) (Calibration, error) {
	if period == "" {
		period = "all_time"
	}
	days, ok := calibrationPeriods[period]
	if !ok {
		return Calibration{}, fmt.Errorf("period must be all_time, last_30d, or last_90d")
	}
	zone, _, err := s.reviewCalendar(ctx)
	if err != nil {
		return Calibration{}, err
	}
	now := s.clock.Now()
	cutoff := ""
	if days > 0 {
		cutoff = now.In(zone).AddDate(0, 0, -days).Format(time.DateOnly)
	}
	rows, err := s.db.QueryContext(ctx, calibrationSQL, cutoff, cutoff)
	if err != nil {
		return Calibration{}, fmt.Errorf("read calibration evidence: %w", err)
	}
	defer rows.Close()
	var blocks []plannedBlock
	for rows.Next() {
		var b plannedBlock
		if err := rows.Scan(&b.kind, &b.planned, &b.actual); err != nil {
			return Calibration{}, err
		}
		blocks = append(blocks, b)
	}
	if err := rows.Err(); err != nil {
		return Calibration{}, err
	}
	return calibrate(period, blocks, now), nil
}

var calibrationPeriods = map[string]int{"all_time": 0, "last_30d": 30, "last_90d": 90}

// calibrationSQL lists planned blocks with linked actual minutes, oldest
// last-worked first. Blocks without a work item count as kind "other".
const calibrationSQL = `SELECT COALESCE(NULLIF(w.kind,''),'` + estimates.UnsetKind + `'), a.duration_minutes, SUM(m.reported_minutes)
FROM focus_effective_manual_actuals m
JOIN calendar_allocations a ON a.id=m.allocation_id
LEFT JOIN work_items w ON w.id=a.work_item_id
WHERE m.allocation_id<>'' AND m.reported_minutes>0 AND a.duration_minutes>0 AND (?='' OR m.local_date>=?)
GROUP BY a.id, a.duration_minutes
ORDER BY MAX(m.local_date), a.id`

type plannedBlock struct {
	kind            string
	planned, actual int64
}

// calibrate reports percent error (actual against plan) per block.
func calibrate(period string, blocks []plannedBlock, now time.Time) Calibration {
	out := Calibration{Period: period, ByCategory: map[string]float64{}, AccuracyTrend: []float64{}, SampleSize: int64(len(blocks)), UpdatedAt: now.UTC().Format(time.RFC3339Nano)}
	if len(blocks) == 0 {
		return out
	}
	var total float64
	var over, under int64
	sums, counts := map[string]float64{}, map[string]float64{}
	for _, b := range blocks {
		percent := float64(b.actual-b.planned) / float64(b.planned) * 100
		out.AccuracyTrend = append(out.AccuracyTrend, percent)
		total += percent
		sums[b.kind] += percent
		counts[b.kind]++
		switch {
		case b.actual > b.planned:
			over++
		case b.actual < b.planned:
			under++
		}
	}
	n := float64(len(blocks))
	out.AvgErrorPercent, out.OverRatio, out.UnderRatio = total/n, float64(over)/n, float64(under)/n
	for kind, sum := range sums {
		out.ByCategory[kind] = sum / counts[kind]
	}
	return out
}

// GoalVariances is the durable goal-level learning read model. Dates are read
// from goals first, with milestone due dates as a fallback for older goals.
func (s *service) GoalVariances(ctx context.Context) ([]GoalVariance, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT g.id,
		       COALESCE(NULLIF(g.target_date,''), NULLIF(MIN(NULLIF(m.original_due_date,'')),''), NULLIF(MIN(NULLIF(m.due_date,'')),''), ''),
		       COALESCE(NULLIF(g.completed_date,''), NULLIF(MAX(NULLIF(m.completed_date,'')),''), '')
		FROM goals g LEFT JOIN milestones m ON m.goal_id=g.id
		GROUP BY g.id, g.target_date, g.completed_date
		HAVING COALESCE(NULLIF(g.target_date,''), NULLIF(MIN(NULLIF(m.original_due_date,'')),''), NULLIF(MIN(NULLIF(m.due_date,'')),''), '') <> ''
		   AND COALESCE(NULLIF(g.completed_date,''), NULLIF(MAX(NULLIF(m.completed_date,'')),''), '') <> ''
		   AND (NULLIF(g.completed_date,'') <> '' OR (COUNT(m.goal_id) > 0 AND COUNT(CASE WHEN NULLIF(m.completed_date,'') IS NULL THEN 1 END) = 0))`)
	if err != nil {
		return nil, fmt.Errorf("read goal variances: %w", err)
	}
	defer rows.Close()
	out := []GoalVariance{}
	for rows.Next() {
		var item GoalVariance
		if err := rows.Scan(&item.GoalID, &item.TargetDate, &item.CompletedDate); err != nil {
			return nil, fmt.Errorf("scan goal variance: %w", err)
		}
		target, err := time.Parse("2006-01-02", item.TargetDate)
		if err != nil {
			return nil, fmt.Errorf("parse goal target date: %w", err)
		}
		completed, err := time.Parse("2006-01-02", item.CompletedDate)
		if err != nil {
			return nil, fmt.Errorf("parse goal completed date: %w", err)
		}
		item.DeltaDays = int64(completed.Sub(target).Hours() / 24)
		switch {
		case item.DeltaDays < 0:
			item.Label = fmt.Sprintf("%d days early", -item.DeltaDays)
		case item.DeltaDays > 0:
			item.Label = fmt.Sprintf("%d days over", item.DeltaDays)
		default:
			item.Label = "on time"
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func (s *service) TodaySignals(ctx context.Context, localDate string) (TodaySignals, error) {
	zone, _, err := s.reviewCalendar(ctx)
	if err != nil {
		return TodaySignals{}, err
	}
	if localDate == "" {
		localDate = s.clock.Now().In(zone).Format(time.DateOnly)
	}
	day, err := time.Parse(time.DateOnly, localDate)
	if err != nil {
		return TodaySignals{}, fmt.Errorf("local_date must be YYYY-MM-DD: %w", err)
	}
	var signals TodaySignals
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*),COALESCE(SUM(a.duration_minutes),0) FROM calendar_allocations a JOIN work_items w ON w.id=a.work_item_id WHERE a.local_date<? AND a.state='accepted' AND w.status NOT IN ('complete','archived')`, localDate).Scan(&signals.OverdueCount, &signals.OverdueMinutes); err != nil {
		return TodaySignals{}, fmt.Errorf("read overdue work: %w", err)
	}
	for offset := 0; offset < 30; offset++ {
		candidate := day.AddDate(0, 0, -offset)
		start, end := temporal.DayBounds(candidate, zone)
		var activity int64
		if err := s.db.QueryRowContext(ctx, `SELECT (SELECT COUNT(*) FROM focus_sessions WHERE started_at>=? AND started_at<?)+(SELECT COUNT(*) FROM manual_actuals WHERE local_date=?)`, start.Unix(), end.Unix(), candidate.Format(time.DateOnly)).Scan(&activity); err != nil {
			return TodaySignals{}, fmt.Errorf("read momentum: %w", err)
		}
		if activity == 0 {
			break
		}
		signals.MomentumDays++
	}
	switch {
	case signals.OverdueCount > 0:
		signals.Label = fmt.Sprintf("%d overdue", signals.OverdueCount)
	case signals.MomentumDays > 0:
		signals.Label = fmt.Sprintf("%d-day momentum", signals.MomentumDays)
	default:
		signals.Label = "A clear start"
	}
	return signals, nil
}

func (s *service) GoalDrifts(ctx context.Context, localDate string) ([]GoalDrift, error) {
	localDate, err := s.validDate(localDate)
	if err != nil {
		return nil, err
	}
	zone := s.clock.Now().Location()
	today, _ := time.ParseInLocation("2006-01-02", localDate, zone)
	rows, err := s.db.QueryContext(ctx, `SELECT id,progress_basis_points,target_date,created_at FROM goals WHERE status='active'`)
	if err != nil {
		return nil, fmt.Errorf("read goal drift: %w", err)
	}
	defer rows.Close()
	out := []GoalDrift{}
	for rows.Next() {
		var item GoalDrift
		var created int64
		if err := rows.Scan(&item.GoalID, &item.ActualBasis, &item.TargetDate, &created); err != nil {
			return nil, err
		}
		if item.TargetDate == "" {
			out = append(out, item)
			continue
		}
		targetDate, err := time.ParseInLocation("2006-01-02", item.TargetDate, zone)
		if err != nil {
			return nil, fmt.Errorf("parse goal drift target: %w", err)
		}
		createdDate := time.Unix(created, 0).In(zone)
		totalDays := targetDate.Sub(createdDate).Hours() / 24
		elapsedDays := today.Sub(createdDate).Hours() / 24
		if totalDays <= 0 {
			continue
		}
		progress := elapsedDays / totalDays
		if progress < 0 {
			progress = 0
		}
		if progress > 1 {
			progress = 1
		}
		item.ExpectedBasis = int64(progress * 10000)
		item.DriftBasis = item.ActualBasis - item.ExpectedBasis
		switch {
		case item.DriftBasis < -500:
			item.Label = "Behind pace"
		case item.DriftBasis > 500:
			item.Label = "Ahead of pace"
		default:
			item.Label = "On pace"
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func (s *service) Reminders(ctx context.Context, localDate string) ([]Reminder, error) {
	now := s.clock.Now()
	localDate, err := s.validDate(localDate)
	if err != nil {
		return nil, err
	}
	prefs, err := s.ReminderPreferences(ctx)
	if err != nil {
		return nil, err
	}
	if !prefs.Enabled || inQuietHours(localMinute(now), prefs.QuietStartMinutes, prefs.QuietEndMinutes) {
		return []Reminder{}, nil
	}
	rows, err := remindersAt(ctx, s.db, localDate, now, prefs.LeadMinutes)
	if err == nil && localDate == now.Format(time.DateOnly) {
		rows = append(rows, savedPortfolioReminders(ctx, s.db, now)...)
	}
	return rows, err
}

func remindersAt(ctx context.Context, db SQLExecutor, localDate string, now time.Time, lead int64) ([]Reminder, error) {
	nowMinutes := localMinute(now)
	out := []Reminder{}
	rows, err := db.QueryContext(ctx, `
		SELECT a.id,a.start_minutes,a.duration_minutes,w.title
		FROM calendar_allocations a JOIN work_items w ON w.id=a.work_item_id
		WHERE a.local_date=? AND a.start_minutes>=0 AND a.state='accepted' AND w.status NOT IN ('complete','cancelled','archived')
		ORDER BY a.start_minutes`, localDate)
	if err != nil {
		return nil, fmt.Errorf("read work reminders: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var id, title string
		var start, duration int64
		if err := rows.Scan(&id, &start, &duration, &title); err != nil {
			return nil, err
		}
		if start >= nowMinutes && start-nowMinutes <= lead {
			out = append(out, Reminder{ID: "upcoming-" + id, Kind: "upcoming", Title: title, Body: fmt.Sprintf("Starts in %d minutes", start-nowMinutes), StartDate: localDate, StartMin: start})
		}
		if start+duration < nowMinutes {
			out = append(out, Reminder{ID: "overdue-" + id, Kind: "overdue", Title: title, Body: "This accepted block is still open", StartDate: localDate, StartMin: start})
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	goalRows, err := db.QueryContext(ctx, `SELECT id,title FROM goals WHERE status='active' AND target_date=?`, localDate)
	if err != nil {
		return nil, fmt.Errorf("read goal reminders: %w", err)
	}
	defer goalRows.Close()
	for goalRows.Next() {
		var id, title string
		if err := goalRows.Scan(&id, &title); err != nil {
			return nil, err
		}
		out = append(out, Reminder{ID: "goal-" + id, Kind: "goal", Title: title, Body: "Target date is today", StartDate: localDate})
	}
	return out, goalRows.Err()
}

func localMinute(t time.Time) int64 { return int64(t.Hour()*60 + t.Minute()) }

func boolInt(value bool) int64 {
	if value {
		return 1
	}
	return 0
}

func inQuietHours(now, start, end int64) bool {
	if start == end {
		return false
	}
	if start < end {
		return now >= start && now < end
	}
	return now >= start || now < end
}

func (s *service) noteDate(ctx context.Context, localDate string) (string, error) {
	if localDate != "" {
		return s.validDate(localDate)
	}
	zone, _, err := s.reviewCalendar(ctx)
	if err != nil {
		return "", err
	}
	return s.clock.Now().In(zone).Format(time.DateOnly), nil
}

func (s *service) validDate(localDate string) (string, error) {
	zone := s.clock.Now().Location()
	if localDate == "" {
		localDate = s.clock.Now().In(zone).Format("2006-01-02")
	}
	if _, err := time.ParseInLocation("2006-01-02", localDate, zone); err != nil {
		return "", fmt.Errorf("local_date must be YYYY-MM-DD: %w", err)
	}
	return localDate, nil
}
