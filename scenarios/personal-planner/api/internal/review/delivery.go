package review

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/schedule"

	"personal-planner/internal/calendar"
	"personal-planner/internal/estimates"
	"personal-planner/internal/workspace"
	"personal-planner/internal/workspaceaccess"
)

const (
	noticeAttempts = 6
	noticeLease    = 45 * time.Second
	noticeTimeout  = 12 * time.Second
)

// DeliverySetup describes whether this deployment has the sender credential.
type DeliverySetup string

const (
	DeliveryReady                DeliverySetup = "ready"
	DeliverySetupRequired        DeliverySetup = "setup_required"
	DeliveryAuthorityUnavailable DeliverySetup = "authority_unavailable"
)

var noticeCopy = map[string]string{
	"upcoming":   "An accepted block is starting soon.",
	"fixed":      "A calendar commitment is starting soon.",
	"overdue":    "Open blocks on your plan may need attention.",
	"goal":       "A goal target date is approaching.",
	"risk":       "The latest Planner forecast needs your attention.",
	"focus":      "Your focus timer reached a work or break boundary.",
	"stop":       "It’s time to leave room for your next calendar commitment.",
	"review":     "It’s time for the Planner review you scheduled.",
	"portfolio":  "Open Today to review your Portfolio actions.",
	"connection": "A calendar connection needs your attention.",
	// weekly_review: the owner's weekly review time, while the coming week's top three are unchosen.
	"weekly_review": "Time for your weekly review. Look back and choose the week’s top three.",
	// activity_finished: a machine activity you asked about has finished.
	"activity_finished": "An activity you asked about has finished.",
}

// activityNoticeWindow is how long after an activity ends its notice is useful.
const activityNoticeWindow = 2 * time.Hour

type DeliverySettings struct {
	Kinds             []string `json:"kinds"`
	ReviewMinute      int      `json:"review_minute"`
	TransitionMinutes int      `json:"transition_minutes"`
	// WeeklyReviewWeekday is ISO (1 = Monday .. 7 = Sunday).
	WeeklyReviewWeekday int `json:"weekly_review_weekday"`
	WeeklyReviewMinute  int `json:"weekly_review_minute"`
	// Revision is 0 until the settings are first saved.
	Revision int64 `json:"revision"`
}

// DefaultDeliverySettings is what an owner who never chose has: nothing
// sent, the daily review at 18:00 and the weekly review Monday 09:00.
func DefaultDeliverySettings() DeliverySettings {
	return DeliverySettings{Kinds: []string{}, ReviewMinute: 18 * 60, TransitionMinutes: 15, WeeklyReviewWeekday: 1, WeeklyReviewMinute: 9 * 60}
}

// ErrDeliveryConflict reports that the settings changed since they were read.
type ErrDeliveryConflict struct{}

func (ErrDeliveryConflict) Error() string {
	return "notification settings changed; reload before saving"
}

type DeliveryStatus struct {
	DeliverySettings
	Available bool   `json:"available"`
	Status    string `json:"status"`
	HubID     string `json:"hub_id,omitempty"`
}

func deliverySettings(ctx context.Context, db SQLExecutor) (DeliverySettings, string, error) {
	in := DefaultDeliverySettings()
	var recipient, raw string
	err := db.QueryRowContext(ctx, `SELECT recipient,kinds_json,review_minute,transition_minutes,weekly_review_weekday,weekly_review_minute,revision
		FROM reminder_delivery_settings WHERE id='workspace'`).
		Scan(&recipient, &raw, &in.ReviewMinute, &in.TransitionMinutes, &in.WeeklyReviewWeekday, &in.WeeklyReviewMinute, &in.Revision)
	if errors.Is(err, sql.ErrNoRows) {
		return in, "", nil
	}
	if err != nil {
		return DeliverySettings{}, "", err
	}
	if err := json.Unmarshal([]byte(raw), &in.Kinds); err != nil {
		return DeliverySettings{}, "", err
	}
	return in, recipient, nil
}

// SaveDeliverySettings replaces the settings at expectedRevision (0 before
// the first save) and returns the new revision.
func SaveDeliverySettings(ctx context.Context, db SQLExecutor, canonicalRecipient string, settings DeliverySettings, expectedRevision int64) (int64, error) {
	if canonicalRecipient == "" || database.IsTestMode(ctx) {
		return 0, errors.New("delivery requires a linked workspace owner")
	}
	if err := validateDeliverySettings(settings); err != nil {
		return 0, err
	}
	if settings.Kinds == nil {
		settings.Kinds = []string{}
	}
	raw, err := json.Marshal(settings.Kinds)
	if err != nil {
		return 0, err
	}
	// The revision check and write are one statement, so no transaction is needed.
	result, err := db.ExecContext(ctx, `INSERT INTO reminder_delivery_settings(id,recipient,kinds_json,review_minute,transition_minutes,weekly_review_weekday,weekly_review_minute,revision)
		SELECT 'workspace',?,?,?,?,?,?,1 WHERE ?=0 OR EXISTS(SELECT 1 FROM reminder_delivery_settings WHERE id='workspace')
		ON CONFLICT(id) DO UPDATE SET recipient=excluded.recipient,kinds_json=excluded.kinds_json,
			review_minute=excluded.review_minute,transition_minutes=excluded.transition_minutes,
			weekly_review_weekday=excluded.weekly_review_weekday,weekly_review_minute=excluded.weekly_review_minute,
			revision=reminder_delivery_settings.revision+1
		WHERE reminder_delivery_settings.revision=?`,
		canonicalRecipient, string(raw), settings.ReviewMinute, settings.TransitionMinutes, settings.WeeklyReviewWeekday, settings.WeeklyReviewMinute,
		expectedRevision, expectedRevision)
	if err != nil {
		return 0, err
	}
	if n, err := result.RowsAffected(); err != nil {
		return 0, err
	} else if n != 1 {
		return 0, ErrDeliveryConflict{}
	}
	return expectedRevision + 1, nil
}

func validateDeliverySettings(settings DeliverySettings) error {
	if settings.ReviewMinute < 0 || settings.ReviewMinute >= 1440 || settings.WeeklyReviewMinute < 0 || settings.WeeklyReviewMinute >= 1440 {
		return errors.New("review time must be within the day")
	}
	if settings.WeeklyReviewWeekday < 1 || settings.WeeklyReviewWeekday > 7 {
		return errors.New("weekly review day must be an ISO weekday from 1 (Monday) to 7 (Sunday)")
	}
	seen := map[string]bool{}
	for _, kind := range settings.Kinds {
		if noticeCopy[kind] == "" || seen[kind] {
			return errors.New("unknown or repeated notice type")
		}
		seen[kind] = true
	}
	if settings.TransitionMinutes < 0 || settings.TransitionMinutes > 120 || seen["stop"] && settings.TransitionMinutes == 0 {
		return errors.New("transition time must be between 1 and 120 minutes for stop reminders")
	}
	return nil
}

func ReadDeliveryStatus(ctx context.Context, db SQLExecutor, available bool) (DeliveryStatus, error) {
	settings, _, err := deliverySettings(ctx, db)
	if err != nil {
		return DeliveryStatus{}, err
	}
	result := DeliveryStatus{DeliverySettings: settings, Available: available, Status: "in_app"}
	if available && len(settings.Kinds) > 0 {
		result.Status = "waiting"
		err := db.QueryRowContext(ctx, `SELECT CASE
			WHEN state='accepted' THEN 'accepted'
			WHEN state='unresolved' THEN 'unresolved'
			WHEN last_error<>'' THEN 'retrying'
			ELSE 'waiting' END, hub_id
			FROM reminder_delivery_jobs
			ORDER BY rowid DESC LIMIT 1`).Scan(&result.Status, &result.HubID)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return DeliveryStatus{}, err
		}
	}
	return result, nil
}

type Notice struct {
	ID, Kind, Title, Body string
	// Subject is the one record the notice is about, when there is exactly
	// one (a goal id for a goal notice); it shapes only the tap target.
	Subject   string
	ExpiresAt time.Time
}

type NoticeSender interface {
	// Send may be repeated only with identical scope and notice ID. The owner
	// must commit and deduplicate the request before returning its acceptance ID.
	Send(context.Context, string, Notice) (string, error)
}

type Dispatcher struct {
	Clock     schedule.Clock
	Hub       NoticeSender
	Setup     func() DeliverySetup
	ReadFocus func(context.Context, database.SQLExecutor) (FocusPhase, error)
	// FinishedActivities lists watched machine activities that ended
	// recently as of now. Source intake supplies it.
	FinishedActivities func(context.Context, database.SQLExecutor, time.Time) ([]FinishedActivity, error)
}

// FinishedActivity is a watched machine activity that ended. State is part
// of the notice fact so a retried job that ends again notifies again.
type FinishedActivity struct {
	ID, State string
	EndedAt   time.Time
}

// FocusPhase contains the running timer fields needed to dispatch a reminder.
type FocusPhase struct {
	ID, Phase             string
	Cycle                 int64
	StartedAt, BoundaryAt time.Time
	Working               bool
}

func (d Dispatcher) Dispatch(ctx context.Context, db *database.RoutedDB, workspaceKey string) error {
	if database.IsTestMode(ctx) || d.Hub == nil {
		return nil
	}
	now := d.Clock.Now()
	if _, err := db.ExecContext(ctx, `UPDATE reminder_delivery_jobs
		SET state=CASE WHEN last_error<>'' OR lease_token<>'' THEN 'unresolved' ELSE 'expired' END,lease_until=0,lease_token=''
		WHERE state='pending' AND expires_at<=? AND lease_until<=?`, now.Unix(), now.Unix()); err != nil {
		return err
	}
	if _, err := db.ExecContext(ctx, `DELETE FROM reminder_delivery_jobs WHERE expires_at < ?`, now.Add(-7*24*time.Hour).Unix()); err != nil {
		return err
	}
	settings, recipient, err := deliverySettings(ctx, db)
	if err != nil || len(settings.Kinds) == 0 || workspaceaccess.PartitionKey("bound", "", recipient) != workspaceKey {
		return err
	}
	// Workspace routing uses the partition key. Saved profiles and native
	// events use the canonical owner subject from this verified binding.
	location, err := workspace.ReadTimezone(ctx, db, recipient)
	if err != nil {
		return err
	}
	prefs, err := (&service{db: db, clock: d.Clock}).ReminderPreferences(ctx)
	if err != nil || !prefs.Enabled {
		return err
	}
	now = now.In(location)
	if inQuietHours(localMinute(now), prefs.QuietStartMinutes, prefs.QuietEndMinutes) {
		return nil
	}
	if d.Setup != nil && d.Setup() != DeliveryReady {
		return nil
	}

	notices, err := d.dueNotices(ctx, db, workspaceKey, recipient, now, prefs, settings)
	if err != nil {
		return err
	}
	// A bounded pass avoids head-of-line blocking when the optional owner is down.
	// Grouped daily facts and stable ordering keep large workspaces predictable.
	attempted := 0
	for _, notice := range notices {
		if attempted == 4 {
			break
		}
		claimed, err := d.dispatchNotice(ctx, db, workspaceKey, recipient, notice)
		if err != nil {
			return err
		}
		if claimed {
			attempted++
		}
	}
	return nil
}

func (d Dispatcher) dispatchNotice(ctx context.Context, db *database.RoutedDB, workspaceKey, recipient string, notice Notice) (bool, error) {
	now := d.Clock.Now()
	if _, err := db.ExecContext(ctx, `INSERT OR IGNORE INTO reminder_delivery_jobs(id,kind,expires_at,next_attempt_at) VALUES (?,?,?,?)`,
		notice.ID, notice.Kind, notice.ExpiresAt.Unix(), now.Unix()); err != nil {
		return false, err
	}

	lease := uuid.NewString()
	var attempts int
	var expiresUnix int64
	err := db.QueryRowContext(ctx, `UPDATE reminder_delivery_jobs
		SET lease_until=?,lease_token=?,attempts=attempts+1
		WHERE id=? AND state='pending' AND expires_at>? AND next_attempt_at<=? AND lease_until<=?
		RETURNING attempts,expires_at`, now.Add(noticeLease).Unix(), lease, notice.ID, now.Unix(), now.Unix(), now.Unix()).Scan(&attempts, &expiresUnix)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	state, fault, hubID := "pending", "", ""
	settings, currentRecipient, err := deliverySettings(ctx, db)
	if err != nil {
		return true, err
	}
	prefs, err := (&service{db: db, clock: d.Clock}).ReminderPreferences(ctx)
	if err != nil {
		return true, err
	}
	location, err := workspace.ReadTimezone(ctx, db, recipient)
	if err != nil {
		return true, err
	}
	now = d.Clock.Now().In(location)
	if prefs.Enabled && currentRecipient == recipient && !inQuietHours(localMinute(now), prefs.QuietStartMinutes, prefs.QuietEndMinutes) {
		facts, err := d.dueNotices(ctx, db, workspaceKey, recipient, now, prefs, settings)
		if err != nil {
			return true, err
		}
		for _, current := range facts {
			if current.ID != notice.ID {
				continue
			}
			if attempts > noticeAttempts {
				state, fault = "unresolved", "retry_budget"
				break
			}
			frozenExpiry := time.Unix(expiresUnix, 0)
			if current.ExpiresAt.Before(frozenExpiry) {
				state, fault = "unresolved", "window_shortened"
				break
			}
			current.ExpiresAt = frozenExpiry
			if !now.Before(current.ExpiresAt) {
				break
			}
			sendCtx, cancel := context.WithTimeout(ctx, noticeTimeout)
			hubID, err = d.Hub.Send(sendCtx, recipient, current)
			cancel()
			if err == nil && hubID != "" {
				state = "accepted"
			} else {
				hubID, fault = "", "hub_acceptance_unconfirmed"
				if attempts == noticeAttempts {
					state = "unresolved"
				}
			}
			break
		}
	}
	// An edit, opt-out or quiet window invalidated the lease before send.
	// Keep the stable identity available if the fact becomes relevant again.
	if state == "pending" && fault == "" {
		_, err := db.ExecContext(ctx, `UPDATE reminder_delivery_jobs
			SET attempts=attempts-1,lease_until=0,lease_token=''
			WHERE id=? AND lease_token=?`, notice.ID, lease)
		return false, err
	}
	next := now
	if fault != "" {
		next = next.Add(time.Duration(1<<min(attempts, 5)) * 15 * time.Second)
	}
	_, err = db.ExecContext(ctx, `UPDATE reminder_delivery_jobs
		SET state=?,last_error=?,hub_id=?,attempts=?,next_attempt_at=?,lease_until=0,lease_token=''
		WHERE id=? AND lease_token=?`, state, fault, hubID, attempts, next.Unix(), notice.ID, lease)
	return true, err
}

func (d Dispatcher) dueNotices(ctx context.Context, db database.SQLTxExecutor, workspaceKey, ownerSubject string, now time.Time, prefs ReminderPreferences, settings DeliverySettings) ([]Notice, error) {
	enabled := map[string]bool{}
	for _, kind := range settings.Kinds {
		enabled[kind] = true
	}
	day := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	nextDay := day.AddDate(0, 0, 1)
	date := day.Format(time.DateOnly)
	quietStart := nextQuietStart(now, prefs)
	var notices []Notice
	add := func(kind, fact string, expires time.Time) {
		if enabled[kind] && now.Before(expires) {
			sum := sha256.Sum256([]byte(fmt.Sprintf("%s\x00%s\x00%s\x00%d", workspaceKey, kind, fact, expires.Unix())))
			if !quietStart.IsZero() && quietStart.Before(expires) {
				expires = quietStart
			}
			notices = append(notices, Notice{ID: hex.EncodeToString(sum[:]), Kind: kind, Title: "Personal Planner", Body: noticeCopy[kind], ExpiresAt: expires})
		}
	}
	if enabled["upcoming"] || enabled["overdue"] || enabled["goal"] {
		facts, err := remindersAt(ctx, db, date, now, prefs.LeadMinutes)
		if err != nil {
			return nil, err
		}
		var goalIDs []string
		for _, fact := range facts {
			if fact.Kind == "goal" {
				goalIDs = append(goalIDs, strings.TrimPrefix(fact.ID, "goal-"))
			}
		}
		if slices.ContainsFunc(facts, func(f Reminder) bool { return f.Kind == "overdue" }) {
			add("overdue", date, nextDay)
		}
		if len(goalIDs) > 0 {
			add("goal", date, nextDay)
			if len(goalIDs) == 1 && len(notices) > 0 && notices[len(notices)-1].Kind == "goal" {
				notices[len(notices)-1].Subject = goalIDs[0]
			}
		}
		for _, fact := range facts {
			if fact.Kind == "upcoming" {
				start := time.Date(now.Year(), now.Month(), now.Day(), int(fact.StartMin/60), int(fact.StartMin%60), 0, 0, now.Location())
				if localMinute(start) == fact.StartMin {
					add(fact.Kind, fact.ID, start.Add(time.Minute))
				}
			}
		}
	}
	if enabled["portfolio"] && portfolioActionsToday(ctx, db, now) {
		add("portfolio", date, nextDay)
	}
	var session FocusPhase
	if d.ReadFocus != nil && (enabled["focus"] || enabled["stop"]) {
		var err error
		session, err = d.ReadFocus(ctx, db)
		if err != nil {
			return nil, err
		}
		if !session.BoundaryAt.IsZero() && !now.Before(session.BoundaryAt) {
			add("focus", fmt.Sprintf("%s/%s/%d", session.ID, session.Phase, session.Cycle), session.BoundaryAt.Add(2*time.Minute))
		}
	}
	if enabled["fixed"] || enabled["stop"] {
		fixedLead := now.Add(time.Duration(prefs.LeadMinutes) * time.Minute)
		transition := time.Duration(settings.TransitionMinutes) * time.Minute
		leadEnd := fixedLead
		if enabled["stop"] && now.Add(transition).After(leadEnd) {
			leadEnd = now.Add(transition)
		}
		events, err := calendar.FixedStarts(ctx, db, ownerSubject, now, leadEnd)
		if err != nil {
			return nil, err
		}
		var stopped bool
		for _, event := range events {
			if !event.At.After(fixedLead) {
				add("fixed", event.ID, event.At.Add(time.Minute))
			}
			stopAt := event.At.Add(-transition)
			stopExpiry := minTime(event.At, stopAt.Add(2*time.Minute))
			if !stopped && session.Working && !session.StartedAt.IsZero() &&
				session.StartedAt.Before(stopAt) && !now.Before(stopAt) && now.Before(stopExpiry) {
				add("stop", event.ID, stopExpiry)
				stopped = true
			}
		}
	}
	if enabled["risk"] {
		var id, generated string
		err := db.QueryRowContext(ctx, `SELECT s.id,s.generated_at
			FROM forecast_snapshots s
			JOIN forecast_change_records c ON c.snapshot_id=s.id
			JOIN forecast_snapshots p ON p.id=c.previous_snapshot_id
			JOIN forecast_snapshot_accounting a ON a.snapshot_id=s.id
			WHERE s.id=(SELECT id FROM forecast_snapshots WHERE subject='workspace' ORDER BY created_at DESC,rowid DESC LIMIT 1)
			  AND p.risk_state='on_track' AND s.risk_state='elevated' AND a.provider_freshness='current'
			  AND s.horizon_end>=?`, date).Scan(&id, &generated)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return nil, err
		}
		if err == nil {
			at, err := time.Parse(time.RFC3339Nano, generated)
			if err != nil {
				return nil, err
			}
			add("risk", id, at.Add(6*time.Hour))
		}
	}
	if enabled["review"] && localMinute(now) >= int64(settings.ReviewMinute) {
		var reviewed bool
		if err := db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM review_day_closures WHERE local_date=?) OR EXISTS(SELECT 1 FROM review_reflections WHERE local_date=? AND trim(text)<>'')`, date, date).Scan(&reviewed); err != nil {
			return nil, err
		}
		if !reviewed {
			add("review", date, nextDay)
		}
	}
	if enabled["weekly_review"] && isoWeekday(day) == settings.WeeklyReviewWeekday && localMinute(now) >= int64(settings.WeeklyReviewMinute) {
		week, err := reviewedWeek(ctx, db, ownerSubject, day)
		if err != nil {
			return nil, err
		}
		chosen, err := readPriorities(ctx, db, week)
		if err != nil {
			return nil, err
		}
		if len(chosen.Items) == 0 {
			add("weekly_review", week, nextDay)
		}
	}
	if enabled["activity_finished"] && d.FinishedActivities != nil {
		finished, err := d.FinishedActivities(ctx, db, now)
		if err != nil {
			return nil, err
		}
		for _, activity := range finished {
			add("activity_finished", activity.ID+":"+activity.State+":"+activity.EndedAt.UTC().Format(time.RFC3339), activity.EndedAt.Add(activityNoticeWindow))
		}
	}
	if enabled["connection"] {
		var pending bool
		if err := db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM provider_connections WHERE status='reauth_required')`).Scan(&pending); err != nil {
			return nil, err
		}
		if pending {
			// Coalesce multiple broken calendars into one workspace reminder.
			add("connection", date, nextDay)
		}
	}
	return notices, nil
}

func minTime(left, right time.Time) time.Time {
	if left.Before(right) {
		return left
	}
	return right
}

// Cut the owner's routing window at the next Planner quiet boundary. Scanning
// wall minutes through absolute time handles IANA clock skips and repeats.
func nextQuietStart(now time.Time, prefs ReminderPreferences) time.Time {
	if prefs.QuietStartMinutes == prefs.QuietEndMinutes {
		return time.Time{}
	}
	last := now.Add(25 * time.Hour)
	for minute := now.Truncate(time.Minute).Add(time.Minute); !minute.After(last); minute = minute.Add(time.Minute) {
		if inQuietHours(localMinute(minute), prefs.QuietStartMinutes, prefs.QuietEndMinutes) {
			return minute
		}
	}
	return time.Time{}
}

// reviewedWeek is the week whose top three the weekly review chooses: the
// week the day after the review belongs to. A review on the last day of the
// week plans the next week; one on any other day plans the current week.
func reviewedWeek(ctx context.Context, db database.SQLExecutor, ownerSubject string, day time.Time) (string, error) {
	var weekStart string
	err := db.QueryRowContext(ctx, `SELECT COALESCE((SELECT week_start FROM actor_planning_profiles WHERE owner_subject=? LIMIT 1),'monday')`, ownerSubject).Scan(&weekStart)
	if err != nil {
		return "", fmt.Errorf("read week start: %w", err)
	}
	first := time.Monday
	if weekStart == "sunday" {
		first = time.Sunday
	}
	return estimates.WeekStartOf(day.AddDate(0, 0, 1), first).Format(time.DateOnly), nil
}

// isoWeekday is 1 (Monday) .. 7 (Sunday).
func isoWeekday(day time.Time) int {
	if day.Weekday() == time.Sunday {
		return 7
	}
	return int(day.Weekday())
}
