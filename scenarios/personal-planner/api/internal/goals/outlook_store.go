package goals

import (
	"context"
	"fmt"
	"time"

	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/schedule"

	"personal-planner/internal/estimates"
	"personal-planner/internal/workspace"
)

// outlookHistoryWeeks bounds the weekly evidence read for pace and moves.
const outlookHistoryWeeks = 26

// Calendar resolves the workspace's timezone and first day of the week.
type Calendar func(context.Context) (*time.Location, time.Weekday, error)

// PlanningCalendar reads the owner's planning profile.
func PlanningCalendar(db database.SQLExecutor) Calendar {
	return func(ctx context.Context) (*time.Location, time.Weekday, error) {
		profile, err := workspace.InspectPlanningProfile(ctx, db)
		if err != nil {
			return nil, time.Monday, err
		}
		zone, err := time.LoadLocation(profile.Timezone)
		if err != nil {
			return nil, time.Monday, fmt.Errorf("planning timezone: %w", err)
		}
		if profile.WeekStart == "sunday" {
			return zone, time.Sunday, nil
		}
		return zone, time.Monday, nil
	}
}

// Outlooks reads goal landing forecasts. Every read is side-effect free.
type Outlooks struct {
	db       database.SQLExecutor
	clock    schedule.Clock
	calendar Calendar
}

func NewOutlooks(db database.SQLExecutor, clock schedule.Clock, calendar Calendar) Outlooks {
	return Outlooks{db: db, clock: clock, calendar: calendar}
}

// List returns the outlook of every goal at its stored pace, without moves.
func (o Outlooks) List(ctx context.Context) ([]Outlook, error) {
	owner, err := goalOwner(ctx)
	if err != nil {
		return nil, err
	}
	goals, err := listGoals(ctx, o.db, owner)
	if err != nil {
		return nil, err
	}
	zone, weekStart, err := o.calendar(ctx)
	if err != nil {
		return nil, err
	}
	today := o.clock.Now().In(zone)
	weekly, err := o.weeklyMinutes(ctx, zone, weekStart, today)
	if err != nil {
		return nil, err
	}
	out := make([]Outlook, 0, len(goals))
	for _, g := range goals {
		input, err := o.input(ctx, g, zone, weekStart, today, weekly[g.ID])
		if err != nil {
			return nil, err
		}
		out = append(out, BuildOutlook(input))
	}
	return out, nil
}

// Get returns one goal's outlook with the moves that explain it. A pace
// override previews a different pace without saving it.
func (o Outlooks) Get(ctx context.Context, goalID string, paceOverride *int64) (Outlook, error) {
	if goalID == "" {
		return Outlook{}, ErrInvalidGoal{"goal_id", "required"}
	}
	if paceOverride != nil {
		if err := validatePace(*paceOverride); err != nil {
			return Outlook{}, err
		}
	}
	owner, err := goalOwner(ctx)
	if err != nil {
		return Outlook{}, err
	}
	g, err := getGoal(ctx, o.db, owner, goalID)
	if err != nil {
		return Outlook{}, err
	}
	zone, weekStart, err := o.calendar(ctx)
	if err != nil {
		return Outlook{}, err
	}
	today := o.clock.Now().In(zone)
	weekly, err := o.weeklyMinutes(ctx, zone, weekStart, today)
	if err != nil {
		return Outlook{}, err
	}
	input, err := o.input(ctx, g, zone, weekStart, today, weekly[g.ID])
	if err != nil {
		return Outlook{}, err
	}
	input.PaceOverride = paceOverride
	input.WithMoves = true
	if input.TargetChanges, err = listTargetHistory(ctx, o.db, goalID); err != nil {
		return Outlook{}, err
	}
	return BuildOutlook(input), nil
}

// weeklyMinutes maps goal id to week start to recorded minutes on
// linked work, for the last outlookHistoryWeeks weeks.
func (o Outlooks) weeklyMinutes(ctx context.Context, zone *time.Location, weekStart time.Weekday, today time.Time) (map[string]map[string]int64, error) {
	first := estimates.WeekStartOf(today, weekStart).AddDate(0, 0, -7*outlookHistoryWeeks)
	activity, err := estimates.ReadActivity(ctx, o.db, zone, date(first), date(today))
	if err != nil {
		return nil, err
	}
	out := map[string]map[string]int64{}
	seconds := map[string]map[string]int64{}
	for _, a := range activity {
		if a.GoalID == "" {
			continue
		}
		day, err := time.Parse(time.DateOnly, a.LocalDate)
		if err != nil {
			continue
		}
		week := date(estimates.WeekStartOf(day, weekStart))
		if seconds[a.GoalID] == nil {
			seconds[a.GoalID] = map[string]int64{}
		}
		seconds[a.GoalID][week] += a.Seconds
	}
	for goal, weeks := range seconds {
		out[goal] = map[string]int64{}
		for week, s := range weeks {
			out[goal][week] = s / 60
		}
	}
	return out, nil
}

func (o Outlooks) input(ctx context.Context, g Goal, zone *time.Location, weekStart time.Weekday, today time.Time, weekly map[string]int64) (OutlookInput, error) {
	in := OutlookInput{Goal: g, CreatedDate: time.Unix(g.CreatedAt, 0).In(zone).Format(time.DateOnly),
		Today: today, WeekStart: weekStart, WeeklyMinutes: weekly}
	var err error
	if in.Work, err = readLinkedWork(ctx, o.db, g.ID, zone); err != nil {
		return in, err
	}
	if in.EstimateChanges, err = readEstimateChanges(ctx, o.db, g.ID, zone); err != nil {
		return in, err
	}
	if in.PaceChanges, err = readPaceChanges(ctx, o.db, g.ID, zone); err != nil {
		return in, err
	}
	in.Milestones, err = readOutlookMilestones(ctx, o.db, g.ID)
	return in, err
}

// readLinkedWork reads the goal's work with its total actual minutes and the
// minutes recorded since its last re-estimate. remaining_minutes is the
// owner's last statement of time left, so only later actuals reduce it.
func readLinkedWork(ctx context.Context, db database.SQLExecutor, goalID string, zone *time.Location) ([]LinkedWork, error) {
	rows, err := db.QueryContext(ctx, `SELECT w.id,w.title,w.status,w.created_at,w.completed_at,w.original_estimate_minutes,w.remaining_minutes,
		COALESCE((SELECT MAX(e.changed_at) FROM work_item_estimation_changes e WHERE e.work_item_id=w.id),'')
		FROM work_items w WHERE w.goal_id=? ORDER BY w.created_at,w.id`, goalID)
	if err != nil {
		return nil, fmt.Errorf("read goal work: %w", err)
	}
	var out []LinkedWork
	reestimated := map[string]time.Time{}
	for rows.Next() {
		var w LinkedWork
		var created, completed, changed string
		if err := rows.Scan(&w.ID, &w.Title, &w.Status, &created, &completed, &w.OriginalEstimate, &w.Estimate, &changed); err != nil {
			rows.Close()
			return nil, err
		}
		w.CreatedDate, w.CompletedDate = localDate(created, zone), localDate(completed, zone)
		if at, err := time.Parse(time.RFC3339Nano, changed); err == nil {
			reestimated[w.ID] = at
		}
		out = append(out, w)
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	seconds, since, err := readWorkActuals(ctx, db, goalID, reestimated)
	if err != nil {
		return nil, err
	}
	for i := range out {
		out[i].Actual = seconds[out[i].ID] / 60
		out[i].ActualSinceEstimate = since[out[i].ID] / 60
	}
	return out, nil
}

// readWorkActuals totals effective actual seconds per linked item, overall
// and after each item's last re-estimate (by when the time was recorded).
func readWorkActuals(ctx context.Context, db database.SQLExecutor, goalID string, reestimated map[string]time.Time) (map[string]int64, map[string]int64, error) {
	rows, err := db.QueryContext(ctx, `SELECT s.work_item_id,s.started_at,s.active_seconds FROM focus_effective_session_actuals s
		JOIN work_items w ON w.id=s.work_item_id WHERE w.goal_id=?
		UNION ALL SELECT m.work_item_id,m.created_at,m.reported_minutes*60 FROM focus_effective_manual_actuals m
		JOIN work_items w ON w.id=m.work_item_id WHERE w.goal_id=?`, goalID, goalID)
	if err != nil {
		return nil, nil, fmt.Errorf("read goal actuals: %w", err)
	}
	defer rows.Close()
	total, since := map[string]int64{}, map[string]int64{}
	for rows.Next() {
		var id string
		var at, seconds int64
		if err := rows.Scan(&id, &at, &seconds); err != nil {
			return nil, nil, err
		}
		total[id] += seconds
		if changed, ok := reestimated[id]; !ok || time.Unix(at, 0).After(changed) {
			since[id] += seconds
		}
	}
	return total, since, rows.Err()
}

// Completion may reset an estimate to zero; that is not a re-estimate.
func readEstimateChanges(ctx context.Context, db database.SQLExecutor, goalID string, zone *time.Location) ([]EstimateChange, error) {
	rows, err := db.QueryContext(ctx, `SELECT e.work_item_id,e.previous_minutes,e.new_minutes,e.changed_at
		FROM work_item_estimation_changes e JOIN work_items w ON w.id=e.work_item_id
		WHERE w.goal_id=? AND e.new_minutes>0 ORDER BY e.changed_at,e.id`, goalID)
	if err != nil {
		return nil, fmt.Errorf("read goal estimate changes: %w", err)
	}
	defer rows.Close()
	var out []EstimateChange
	for rows.Next() {
		var c EstimateChange
		var at string
		if err := rows.Scan(&c.WorkItemID, &c.Previous, &c.New, &at); err != nil {
			return nil, err
		}
		c.LocalDate = localDate(at, zone)
		out = append(out, c)
	}
	return out, rows.Err()
}

func readPaceChanges(ctx context.Context, db database.SQLExecutor, goalID string, zone *time.Location) ([]PaceChange, error) {
	rows, err := db.QueryContext(ctx, `SELECT previous_minutes,minutes,changed_at FROM goal_pace_history WHERE goal_id=? ORDER BY history_id`, goalID)
	if err != nil {
		return nil, fmt.Errorf("read goal pace history: %w", err)
	}
	defer rows.Close()
	var out []PaceChange
	for rows.Next() {
		var c PaceChange
		var at string
		if err := rows.Scan(&c.Previous, &c.Minutes, &at); err != nil {
			return nil, err
		}
		c.LocalDate = localDate(at, zone)
		out = append(out, c)
	}
	return out, rows.Err()
}

func readOutlookMilestones(ctx context.Context, db database.SQLExecutor, goalID string) ([]OutlookMilestone, error) {
	rows, err := db.QueryContext(ctx, `SELECT title,COALESCE(NULLIF(original_due_date,''),due_date),completed_date,status FROM milestones WHERE goal_id=? ORDER BY due_date,id`, goalID)
	if err != nil {
		return nil, fmt.Errorf("read goal milestones: %w", err)
	}
	defer rows.Close()
	var out []OutlookMilestone
	for rows.Next() {
		var m OutlookMilestone
		if err := rows.Scan(&m.Title, &m.DueDate, &m.CompletedDate, &m.Status); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

func listTargetHistory(ctx context.Context, db database.SQLExecutor, goalID string) ([]TargetDateHistory, error) {
	rows, err := db.QueryContext(ctx, `SELECT goal_id,previous_target_date,target_date,reason,resulting_revision,changed_at FROM goal_target_date_history WHERE goal_id=? ORDER BY history_id ASC`, goalID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	history := []TargetDateHistory{}
	for rows.Next() {
		var item TargetDateHistory
		if err := rows.Scan(&item.GoalID, &item.PreviousTargetDate, &item.TargetDate, &item.Reason, &item.Revision, &item.ChangedAt); err != nil {
			return nil, err
		}
		history = append(history, item)
	}
	return history, rows.Err()
}

// localDate converts a stored RFC 3339 instant to the workspace civil date.
func localDate(stamp string, zone *time.Location) string {
	if stamp == "" {
		return ""
	}
	at, err := time.Parse(time.RFC3339Nano, stamp)
	if err != nil {
		return ""
	}
	return at.In(zone).Format(time.DateOnly)
}
