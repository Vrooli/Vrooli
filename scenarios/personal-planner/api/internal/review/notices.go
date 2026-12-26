package review

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/vrooli/api-core/database"

	"personal-planner/internal/calendar"
	"personal-planner/internal/portfolioread"
)

// Notice is one reminder that is due now. Its copy is a pure function of its
// ID, so a retried send repeats the same terms (the Hub refuses a key that
// names different ones).
type Notice struct {
	ID, Category, Title, Body string
	// Page is the Planner path a tap opens.
	Page      string
	ExpiresAt time.Time
}

// Sources are the readers reminders need from domains review cannot import.
type Sources struct {
	// Setup reports the sender's state; nil when the deployment has no
	// Planner link for notices (the sender is off).
	Setup     func() DeliverySetup
	ReadFocus func(context.Context, database.SQLExecutor) (FocusPhase, error)
	// FinishedActivities lists watched machine activities that ended
	// recently as of now. Source intake supplies it.
	FinishedActivities func(context.Context, database.SQLExecutor, time.Time) ([]FinishedActivity, error)
	// Apps lists the registered apps that can ask for the owner's time.
	Apps func() []App
}

// App is a registered app, for per-app reminder choices and notice copy.
type App struct{ ID, Name string }

// FinishedActivity is a watched machine activity that ended. State is part
// of the notice fact so a retried job that ends again notifies again.
type FinishedActivity struct {
	ID, Title, State string
	EndedAt          time.Time
}

// FocusPhase contains the running timer fields needed to dispatch a reminder.
type FocusPhase struct {
	ID, Phase             string
	Cycle                 int64
	StartedAt, BoundaryAt time.Time
	Working               bool
}

// activityNoticeWindow is how long after an activity ends its notice is useful.
const activityNoticeWindow = 2 * time.Hour

// noticeRun gathers the notices due at one instant for one workspace.
type noticeRun struct {
	ctx          context.Context
	db           database.SQLTxExecutor
	sources      Sources
	workspaceKey string
	owner        string
	now          time.Time
	day          time.Time
	date         string
	settings     Settings
	quietStart   time.Time
	working      []calendar.MinuteRange
	workingRead  bool
	appNames     map[string]string
	notices      []Notice
}

// dueNotices lists every reminder due now for the active categories, in the
// table's order. Callers filter further (the phone sends ToPhone ones only).
func dueNotices(ctx context.Context, db database.SQLTxExecutor, sources Sources, workspaceKey, owner string, now time.Time, settings Settings) ([]Notice, error) {
	if !settings.Enabled || inQuietHours(localMinute(now), int64(settings.QuietStartMinutes), int64(settings.QuietEndMinutes)) {
		return []Notice{}, nil
	}
	day := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	run := &noticeRun{ctx: ctx, db: db, sources: sources, workspaceKey: workspaceKey, owner: owner, now: now, day: day,
		date: day.Format(time.DateOnly), settings: settings, quietStart: nextQuietStart(now, settings), appNames: map[string]string{}}
	if sources.Apps != nil {
		for _, app := range sources.Apps() {
			run.appNames[app.ID] = app.Name
		}
	}
	for _, collect := range []func(*noticeRun) error{
		collectCalendar, collectPlannedWork, collectPortfolio, collectOverdue, collectGoals,
		collectRisk, collectReviews, collectFocus, collectConnection, collectActivities,
	} {
		if err := collect(run); err != nil {
			return nil, err
		}
	}
	return run.notices, nil
}

func (r *noticeRun) active(category string) bool { return r.settings.Active(category) }

func (r *noticeRun) lead(category string) time.Duration {
	return time.Duration(r.settings.Choices[category].LeadMinutes) * time.Minute
}

// add records a notice about fact while it is useful (until expires). A
// working-hours category waits for the day's working hours and ends with
// them, so a notice that arrives outside them is held until they start.
func (r *noticeRun) add(category, fact, title, body, page string, expires time.Time) error {
	if !categoryByKey[category].WorkingHours {
		return r.record(category, fact, title, body, page, expires, expires)
	}
	end, err := r.workingWindowEnd()
	if err != nil || end.IsZero() {
		return err
	}
	return r.record(category, fact, title, body, page, expires, minTime(end, expires))
}

// record adds the notice. Its ID names the fact and its natural expiry, so
// cutting the window short (working hours, quiet hours) never makes a second
// notice about the same fact. Every notice ends at the next quiet boundary.
func (r *noticeRun) record(category, fact, title, body, page string, natural, expires time.Time) error {
	if !r.now.Before(expires) {
		return nil
	}
	sum := sha256.Sum256([]byte(fmt.Sprintf("%s\x00%s\x00%s\x00%d", r.workspaceKey, category, fact, natural.Unix())))
	if !r.quietStart.IsZero() && r.quietStart.Before(expires) {
		expires = r.quietStart
	}
	if page == "" {
		page = categoryByKey[category].Page
	}
	r.notices = append(r.notices, Notice{ID: hex.EncodeToString(sum[:]), Category: category, Title: title, Body: body, Page: page, ExpiresAt: expires})
	return nil
}

// workingWindowEnd is the end of the working window holding now, or zero
// outside working hours.
func (r *noticeRun) workingWindowEnd() (time.Time, error) {
	if !r.workingRead {
		windows, err := calendar.WorkingWindows(r.ctx, r.db, r.owner, r.date)
		if err != nil {
			return time.Time{}, err
		}
		r.working, r.workingRead = windows, true
	}
	minute := int(localMinute(r.now))
	for _, w := range r.working {
		if minute >= w.Start && minute < w.End {
			return r.at(w.End), nil
		}
	}
	return time.Time{}, nil
}

// at is the instant of a minute of today, in the workspace zone.
func (r *noticeRun) at(minute int) time.Time {
	return time.Date(r.day.Year(), r.day.Month(), r.day.Day(), minute/60, minute%60, 0, 0, r.now.Location())
}

func clock(t time.Time) string { return t.Format("15:04") }

// startsNotice adds a lead-timed notice for something starting at start.
func (r *noticeRun) startsNotice(category, fact, title, body string, start time.Time) error {
	if r.now.Before(start.Add(-r.lead(category))) {
		return nil
	}
	// The block itself keeps to working hours, so its start reminder follows it.
	expires := start.Add(time.Minute)
	return r.record(category, fmt.Sprintf("%s\x00%d", fact, r.settings.Choices[category].LeadMinutes),
		fmt.Sprintf("%s starts at %s", title, clock(start)), body, "", expires, expires)
}

func collectCalendar(r *noticeRun) error {
	events, wrap := r.active(CategoryCalendarEvents), r.active(CategoryWrapUp)
	if !events && !wrap {
		return nil
	}
	through := r.now.Add(max(r.lead(CategoryCalendarEvents), r.lead(CategoryWrapUp)))
	starts, err := calendar.FixedStarts(r.ctx, r.db, r.owner, r.now, through)
	if err != nil {
		return err
	}
	var session FocusPhase
	if wrap && r.sources.ReadFocus != nil {
		if session, err = r.sources.ReadFocus(r.ctx, r.db); err != nil {
			return err
		}
	}
	wrapped := false
	for _, event := range starts {
		start, title := event.At.In(r.now.Location()), event.Title
		if strings.TrimSpace(title) == "" {
			title = "Calendar event"
		}
		if events {
			if err := r.startsNotice(CategoryCalendarEvents, event.ID, title, fmt.Sprintf("%s–%s · needs you", clock(start), clock(event.End.In(r.now.Location()))), start); err != nil {
				return err
			}
		}
		// Wrap up once, before the first event that interrupts a focus
		// session begun before the wrap-up point.
		stopAt := start.Add(-r.lead(CategoryWrapUp))
		if wrap && !wrapped && session.Working && !session.StartedAt.IsZero() && session.StartedAt.Before(stopAt) && !r.now.Before(stopAt) {
			wrapped = true
			if err := r.add(CategoryWrapUp, fmt.Sprintf("%s\x00%d", event.ID, r.settings.Choices[CategoryWrapUp].LeadMinutes),
				"Wrap up: "+title+" at "+clock(start), "Leave room before your next event.", "", minTime(start, stopAt.Add(2*time.Minute))); err != nil {
				return err
			}
		}
	}
	return nil
}

// startingBlock is a timed block on today's plan with its origin.
type startingBlock struct {
	ID, Title, Origin string
	Start, Minutes    int
}

// blockCategory sorts a planned block into its reminder category and app:
// Portfolio actions, time another app asked for, or the owner's own work.
func blockCategory(origin string) (category, app string) {
	prefix, _, found := strings.Cut(origin, ":")
	switch {
	case !found || prefix == "":
		return CategoryWorkBlocks, ""
	case prefix == "portfolio":
		return CategoryPortfolioActions, ""
	default:
		return CategoryAppTime, prefix
	}
}

func todaysBlocks(ctx context.Context, db database.SQLExecutor, date string) ([]startingBlock, error) {
	rows, err := db.QueryContext(ctx, `
		SELECT a.id,w.title,COALESCE(w.origin_ref,''),a.start_minutes,a.duration_minutes
		FROM calendar_allocations a JOIN work_items w ON w.id=a.work_item_id
		WHERE a.local_date=? AND a.start_minutes>=0 AND a.state='accepted' AND w.status NOT IN ('complete','cancelled','archived')
		ORDER BY a.start_minutes,a.id`, date)
	if err != nil {
		return nil, fmt.Errorf("read planned blocks: %w", err)
	}
	defer rows.Close()
	var out []startingBlock
	for rows.Next() {
		var b startingBlock
		if err := rows.Scan(&b.ID, &b.Title, &b.Origin, &b.Start, &b.Minutes); err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, rows.Err()
}

func collectPlannedWork(r *noticeRun) error {
	if !r.active(CategoryWorkBlocks) && !r.active(CategoryPortfolioActions) && !r.active(CategoryAppTime) {
		return nil
	}
	blocks, err := todaysBlocks(r.ctx, r.db, r.date)
	if err != nil {
		return err
	}
	for _, b := range blocks {
		category, app := blockCategory(b.Origin)
		if !r.active(category) || app != "" && r.settings.AppMuted(app) {
			continue
		}
		start := r.at(b.Start)
		if localMinute(start) != int64(b.Start) {
			continue // the minute does not exist today (clock change)
		}
		body := "Planned · " + durationText(b.Minutes)
		switch {
		case category == CategoryPortfolioActions:
			body = "Portfolio · " + durationText(b.Minutes)
		case app != "":
			body = r.appName(app) + " · " + durationText(b.Minutes)
		}
		if err := r.startsNotice(category, b.ID, b.Title, body, start); err != nil {
			return err
		}
	}
	return nil
}

func (r *noticeRun) appName(app string) string {
	if name := r.appNames[app]; name != "" {
		return name
	}
	return app
}

func durationText(minutes int) string {
	if minutes >= 60 && minutes%60 == 0 {
		return fmt.Sprintf("%d h", minutes/60)
	}
	if minutes > 60 {
		return fmt.Sprintf("%d h %d min", minutes/60, minutes%60)
	}
	return fmt.Sprintf("%d min", minutes)
}

// collectPortfolio names each Portfolio action due today that is not yet on
// the plan, each open milestone due today and each line review due today.
// Placed actions remind through their block (collectPlannedWork).
func collectPortfolio(r *noticeRun) error {
	actions, milestones, reviews := r.active(CategoryPortfolioActions), r.active(CategoryGoalDates), r.active(CategoryLineReviews)
	if !actions && !milestones && !reviews {
		return nil
	}
	plan, ok := savedPortfolioPlan(r.ctx, r.db, r.now)
	if !ok {
		return nil
	}
	if actions {
		for _, event := range plan.Actions {
			if !event.DateOnly || event.DueDate != r.date {
				continue
			}
			planned, err := portfolioActionPlanned(r.ctx, r.db, event.ID)
			if err != nil {
				return err
			}
			if planned {
				continue
			}
			body := "Due today"
			if event.Line != "" {
				body += " · " + event.Line
			}
			if err := r.add(CategoryPortfolioActions, event.ID, "Portfolio: "+event.Action, body, "/inbox", r.day.AddDate(0, 0, 1)); err != nil {
				return err
			}
		}
	}
	for _, m := range plan.Milestones {
		if milestones && m.Date == r.date && lineActive(m.LineRef) {
			if err := r.add(CategoryGoalDates, "portfolio/"+m.Ref, "Due today: "+m.Title, lineLabel(m.LineRef)+" milestone", "/goals", r.day.AddDate(0, 0, 1)); err != nil {
				return err
			}
		}
	}
	for _, review := range plan.Reviews {
		if reviews && review.Date == r.date && lineActive(review.LineRef) {
			if err := r.add(CategoryLineReviews, review.Line, "Review due: "+lineLabel(review.LineRef), "Portfolio line review today.", "", r.day.AddDate(0, 0, 1)); err != nil {
				return err
			}
		}
	}
	return nil
}

func lineActive(line portfolioread.LineRef) bool {
	return line.LineStatus == "" || line.LineStatus == "active"
}

func lineLabel(line portfolioread.LineRef) string {
	if line.LineTitle != "" {
		return line.LineTitle
	}
	return line.Line
}

// portfolioActionPlanned reports whether the owner turned the action into
// Planner work, which then reminds through its own block.
func portfolioActionPlanned(ctx context.Context, db database.SQLExecutor, eventID string) (bool, error) {
	var planned bool
	err := db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM work_items WHERE origin_ref=?)`, "portfolio:"+eventID).Scan(&planned)
	return planned, err
}

func collectOverdue(r *noticeRun) error {
	if !r.active(CategoryWorkOverdue) {
		return nil
	}
	var overdue bool
	err := r.db.QueryRowContext(r.ctx, `SELECT EXISTS(SELECT 1 FROM calendar_allocations a JOIN work_items w ON w.id=a.work_item_id
		WHERE a.local_date=? AND a.start_minutes>=0 AND a.state='accepted' AND w.status NOT IN ('complete','cancelled','archived')
		  AND a.start_minutes+a.duration_minutes<?)`, r.date, localMinute(r.now)).Scan(&overdue)
	if err != nil || !overdue {
		return err
	}
	return r.add(CategoryWorkOverdue, r.date, "Unfinished blocks today", "Some planned blocks ended without being finished. Move or finish them.", "", r.day.AddDate(0, 0, 1))
}

func collectGoals(r *noticeRun) error {
	if !r.active(CategoryGoalDates) {
		return nil
	}
	rows, err := r.db.QueryContext(r.ctx, `
		SELECT 'goal',id,title,id FROM goals WHERE status='active' AND target_date=?
		UNION ALL
		SELECT 'milestone',m.id,m.title,m.goal_id FROM milestones m JOIN goals g ON g.id=m.goal_id
		WHERE g.status='active' AND m.status<>'complete' AND m.due_date=?
		ORDER BY 1,2`, r.date, r.date)
	if err != nil {
		return fmt.Errorf("read goal reminders: %w", err)
	}
	type due struct{ kind, id, title, goal string }
	var dues []due
	for rows.Next() {
		var d due
		if err := rows.Scan(&d.kind, &d.id, &d.title, &d.goal); err != nil {
			_ = rows.Close()
			return err
		}
		dues = append(dues, d)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return err
	}
	for _, d := range dues {
		body := "Goal target date."
		if d.kind == "milestone" {
			body = "Milestone due."
		}
		if err := r.add(CategoryGoalDates, d.kind+"/"+d.id, "Due today: "+d.title, body, "/goals/"+d.goal, r.day.AddDate(0, 0, 1)); err != nil {
			return err
		}
	}
	return nil
}

func collectRisk(r *noticeRun) error {
	if !r.active(CategoryPlanRisk) {
		return nil
	}
	var id, generated string
	err := r.db.QueryRowContext(r.ctx, `SELECT s.id,s.generated_at
		FROM forecast_snapshots s
		JOIN forecast_change_records c ON c.snapshot_id=s.id
		JOIN forecast_snapshots p ON p.id=c.previous_snapshot_id
		JOIN forecast_snapshot_accounting a ON a.snapshot_id=s.id
		WHERE s.id=(SELECT id FROM forecast_snapshots WHERE subject='workspace' ORDER BY created_at DESC,rowid DESC LIMIT 1)
		  AND p.risk_state='on_track' AND s.risk_state='elevated' AND a.provider_freshness='current'
		  AND s.horizon_end>=?`, r.date).Scan(&id, &generated)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	at, err := time.Parse(time.RFC3339Nano, generated)
	if err != nil {
		return err
	}
	return r.add(CategoryPlanRisk, id, "Your plan is at risk", "The latest forecast moved from on track to at risk.", "", at.Add(6*time.Hour))
}

func collectReviews(r *noticeRun) error {
	if choice := r.settings.Choices[CategoryDailyReview]; r.active(CategoryDailyReview) && localMinute(r.now) >= int64(choice.Minute) {
		var reviewed bool
		if err := r.db.QueryRowContext(r.ctx, `SELECT EXISTS(SELECT 1 FROM review_day_closures WHERE local_date=?) OR EXISTS(SELECT 1 FROM review_reflections WHERE local_date=? AND trim(text)<>'')`, r.date, r.date).Scan(&reviewed); err != nil {
			return err
		}
		if !reviewed {
			if err := r.add(CategoryDailyReview, r.date, "Time to close the day", "Look back at today and set up tomorrow.", "", r.day.AddDate(0, 0, 1)); err != nil {
				return err
			}
		}
	}
	choice := r.settings.Choices[CategoryWeeklyReview]
	if !r.active(CategoryWeeklyReview) || isoWeekday(r.day) != choice.Weekday || localMinute(r.now) < int64(choice.Minute) {
		return nil
	}
	week, err := reviewedWeek(r.ctx, r.db, r.owner, r.day)
	if err != nil {
		return err
	}
	chosen, err := readPriorities(r.ctx, r.db, week)
	if err != nil || len(chosen.Items) > 0 {
		return err
	}
	return r.add(CategoryWeeklyReview, week, "Weekly review", "Look back and choose the week’s top three.", "", r.day.AddDate(0, 0, 1))
}

func collectFocus(r *noticeRun) error {
	if !r.active(CategoryFocusBoundary) || r.sources.ReadFocus == nil {
		return nil
	}
	session, err := r.sources.ReadFocus(r.ctx, r.db)
	if err != nil || session.BoundaryAt.IsZero() || r.now.Before(session.BoundaryAt) {
		return err
	}
	title, body := "Break’s over", "Back to focus when you’re ready."
	if session.Working {
		title, body = "Time for a break", "Your focus period is done."
	}
	return r.add(CategoryFocusBoundary, fmt.Sprintf("%s/%s/%d", session.ID, session.Phase, session.Cycle), title, body, "", session.BoundaryAt.Add(2*time.Minute))
}

func collectConnection(r *noticeRun) error {
	if !r.active(CategoryCalendarConnection) {
		return nil
	}
	var pending bool
	if err := r.db.QueryRowContext(r.ctx, `SELECT EXISTS(SELECT 1 FROM provider_connections WHERE status='reauth_required')`).Scan(&pending); err != nil || !pending {
		return err
	}
	// Coalesce multiple broken calendars into one reminder a day.
	return r.add(CategoryCalendarConnection, r.date, "Calendar needs reconnecting", "Sign in again so Planner sees your events.", "", r.day.AddDate(0, 0, 1))
}

var activityOutcomes = map[string]string{"done": "finished", "failed": "failed", "canceled": "was cancelled"}

func collectActivities(r *noticeRun) error {
	if !r.active(CategoryActivityFinished) || r.sources.FinishedActivities == nil {
		return nil
	}
	finished, err := r.sources.FinishedActivities(r.ctx, r.db, r.now)
	if err != nil {
		return err
	}
	for _, a := range finished {
		outcome := activityOutcomes[a.State]
		if outcome == "" {
			outcome = "ended"
		}
		title := strings.TrimSpace(a.Title)
		if title == "" {
			title = "A machine job"
		}
		fact := a.ID + ":" + a.State + ":" + a.EndedAt.UTC().Format(time.RFC3339)
		if err := r.add(CategoryActivityFinished, fact, title+" "+outcome, "Ended at "+clock(a.EndedAt.In(r.now.Location()))+".", "", a.EndedAt.Add(activityNoticeWindow)); err != nil {
			return err
		}
	}
	return nil
}

func minTime(left, right time.Time) time.Time {
	if left.Before(right) {
		return left
	}
	return right
}

// Cut the owner's routing window at the next Planner quiet boundary. Scanning
// wall minutes through absolute time handles IANA clock skips and repeats.
func nextQuietStart(now time.Time, s Settings) time.Time {
	if s.QuietStartMinutes == s.QuietEndMinutes {
		return time.Time{}
	}
	last := now.Add(25 * time.Hour)
	for minute := now.Truncate(time.Minute).Add(time.Minute); !minute.After(last); minute = minute.Add(time.Minute) {
		if inQuietHours(localMinute(minute), int64(s.QuietStartMinutes), int64(s.QuietEndMinutes)) {
			return minute
		}
	}
	return time.Time{}
}
