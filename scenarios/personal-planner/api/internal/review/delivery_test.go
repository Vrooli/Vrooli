package review

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/schedule"
	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/notification-hub/v1/notifications"
	hub "github.com/vrooli/vrooli/packages/proto/gen/go/notification-hub/v1/notifications/notifications_v1connect"
	shared "github.com/vrooli/vrooli/packages/proto/gen/go/notification-hub/v1/shared"
	_ "modernc.org/sqlite"

	"personal-planner/internal/calendar"
	"personal-planner/internal/focus"
	"personal-planner/internal/forecasts"
	"personal-planner/internal/goals"
	"personal-planner/internal/integrations"
	"personal-planner/internal/portfolioread"
	"personal-planner/internal/work"
	"personal-planner/internal/workspace"
	"personal-planner/internal/workspaceaccess"
)

const fixtureOwner = "planner-fixture@invalid"

// privateNote is fixture text that lives only in notes and descriptions;
// notices name items by title and never carry it.
const privateNote = "private-fixture-secret"

type syntheticHub struct {
	hub.UnimplementedNotificationsServiceHandler
	mu       sync.Mutex
	calls    []string
	titles   []string
	received map[string]*shared.Notification
}

func (f *syntheticHub) SendScoped(_ context.Context, r *connect.Request[v1.SendScopedRequest]) (*connect.Response[v1.SendResponse], error) {
	if r.Header().Get("Authorization") != "Bearer disposable" || r.Msg.GetExpectedRecipient() != fixtureOwner {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("synthetic recipient mismatch"))
	}
	notice := r.Msg.GetNotice()
	key := notice.GetIdempotencyKey()
	if notice.GetSensitivityLabel() != "private" || !strings.HasPrefix(notice.GetContextUrl(), "http://planner.invalid/") ||
		strings.Contains(notice.GetTitle()+notice.GetBody()+notice.GetContextUrl(), privateNote) {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("notice copy carries private notes"))
	}
	if _, known := LookupCategory(r.Msg.GetCategory()); !known {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("undeclared category"))
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, key)
	f.titles = append(f.titles, notice.GetTitle())
	if existing := f.received[key]; existing != nil {
		return connect.NewResponse(&v1.SendResponse{Notification: existing}), nil
	}
	f.received[key] = &shared.Notification{Id: "local-acceptance", RequestedBy: fixtureOwner, IdempotencyKey: "personal-planner/scoped/" + key}
	return nil, connect.NewError(connect.CodeUnavailable, errors.New("simulated lost acceptance response"))
}

func (f *syntheticHub) history() ([]string, int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.calls...), len(f.received)
}

func openDeliveryDB(t *testing.T, path string) *database.RoutedDB {
	t.Helper()
	db, err := database.Open(t.Context(), database.Config{Driver: database.DriverSQLite, DSN: path, MaxOpenConns: 1, MaxIdleConns: 1})
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	for _, schema := range []string{Schema(), workspace.Schema(), calendar.Schema(), focus.Schema(), integrations.Schema(), work.Schema(), goals.Schema(), portfolioread.Schema(), forecasts.Schema()} {
		_, err := db.ExecContext(t.Context(), schema)
		require.NoError(t, err)
	}
	return db
}

// withPhone turns categories on and to the phone, with the given timing.
func withPhone(choices map[string]Choice) SettingsUpdate {
	for key, choice := range choices {
		choice.On, choice.Phone = true, true
		choices[key] = choice
	}
	return SettingsUpdate{Enabled: true, QuietStartMinutes: 22 * 60, QuietEndMinutes: 7 * 60, Choices: choices}
}

// optIn saves choices as the fixture's linked owner at the current revision.
func optIn(t *testing.T, db SQLExecutor, choices map[string]Choice) {
	t.Helper()
	current, err := ReadSettings(t.Context(), db)
	require.NoError(t, err)
	_, err = SaveSettings(t.Context(), db, withPhone(choices), current.Revision, fixtureOwner)
	require.NoError(t, err)
}

// only is a settings value where just the given categories remind.
func only(choices map[string]Choice) Settings {
	settings := Settings{Enabled: true, Choices: map[string]Choice{}}
	for _, c := range Categories {
		settings.Choices[c.Key] = Choice{}
	}
	for key, choice := range choices {
		choice.On = true
		settings.Choices[key] = choice
	}
	return settings
}

func loopbackSender(t *testing.T, f *syntheticHub) *HubSender {
	t.Helper()
	mux := http.NewServeMux()
	mux.Handle(hub.NewNotificationsServiceHandler(f))
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	return &HubSender{
		origin: "http://planner.invalid", authorization: func(context.Context) (string, error) { return "Bearer disposable", nil },
		resolve: func(context.Context) (string, error) { return server.URL, nil }, client: server.Client(),
	}
}

func setProfile(t *testing.T, db SQLExecutor, zone string) {
	t.Helper()
	_, err := db.ExecContext(t.Context(), `INSERT INTO actor_planning_profiles(owner_subject,id,timezone,week_start,daily_capacity_minutes,reserve_minutes,focus_session_minutes,revision,updated_at) VALUES(?,'default',?,'monday',480,60,45,1,0)`, fixtureOwner, zone)
	require.NoError(t, err)
}

func TestScopedRemindersRespectQuietHoursAndReplayAfterLostAcknowledgment(t *testing.T) {
	ctx := t.Context()
	key := workspaceaccess.PartitionKey("bound", "", fixtureOwner)
	path := filepath.Join(t.TempDir(), "planner.db")
	db := openDeliveryDB(t, path)
	setProfile(t, db, "America/New_York")
	_, err := db.ExecContext(ctx, `INSERT INTO calendar_events(id,title,notes,availability,timezone,all_day,start_at,end_at,range_start,range_end,revision,created_at,updated_at)
		VALUES ('fixed','Team sync',?,'busy','America/New_York',0,
		'2026-12-02T12:40:00Z','2026-12-02T13:00:00Z','2026-12-02','2026-12-03',1,'','')`, privateNote)
	require.NoError(t, err)
	_, err = db.ExecContext(ctx, `INSERT INTO calendar_event_owners VALUES ('fixed',?)`, fixtureOwner)
	require.NoError(t, err)
	optIn(t, db, map[string]Choice{CategoryCalendarEvents: {LeadMinutes: 60}})

	clock := schedule.NewFake(time.Date(2026, 12, 2, 11, 55, 0, 0, time.UTC))
	h := &syntheticHub{received: make(map[string]*shared.Notification)}
	dispatch := Dispatcher{Clock: clock, Hub: loopbackSender(t, h)}
	require.NoError(t, dispatch.Dispatch(ctx, db, key))
	calls, _ := h.history()
	require.Empty(t, calls, "06:55 workspace time is quiet")
	clock.Advance(5 * time.Minute)
	require.NoError(t, dispatch.Dispatch(ctx, db, workspaceaccess.PartitionKey("bound", "", "other-fixture@invalid")))
	calls, _ = h.history()
	require.Empty(t, calls, "a different workspace key cannot reuse the recipient")
	require.NoError(t, dispatch.Dispatch(ctx, db, key))
	calls, _ = h.history()
	require.Len(t, calls, 1)
	require.Equal(t, []string{"Team sync starts at 07:40"}, h.titles, "the reminder names the event")
	delivery, err := ReadDelivery(ctx, db, func() DeliverySetup { return DeliveryReady }, true)
	require.NoError(t, err)
	require.Equal(t, DeliveryStateFailing, delivery.State, "an unconfirmed acceptance is not shown as working")
	_, err = db.ExecContext(ctx, `UPDATE reminder_delivery_jobs SET lease_until=?,lease_token='lost-worker'`, clock.Now().Add(9*time.Minute).Unix())
	require.NoError(t, err)
	require.NoError(t, db.Close())

	db = openDeliveryDB(t, path)
	dispatch = Dispatcher{Clock: clock, Hub: loopbackSender(t, h)}
	clock.Advance(2 * time.Minute)
	require.NoError(t, dispatch.Dispatch(ctx, db, key))
	calls, _ = h.history()
	require.Len(t, calls, 1, "the earlier lease remains active after restart")
	clock.Advance(7 * time.Minute)
	require.NoError(t, dispatch.Dispatch(ctx, db, key))
	calls, _ = h.history()
	require.Len(t, calls, 2)
	require.Equal(t, calls[0], calls[1])
	_, accepted := h.history()
	require.Equal(t, 1, accepted, "a lost response never creates another Hub notification")
	delivery, err = ReadDelivery(ctx, db, func() DeliverySetup { return DeliveryReady }, true)
	require.NoError(t, err)
	require.Equal(t, DeliveryStateReady, delivery.State)
	require.Equal(t, clock.Now().Unix(), delivery.LastAcceptedAt.Unix())
	require.NoError(t, dispatch.Dispatch(ctx, db, key))
	calls, _ = h.history()
	require.Len(t, calls, 2)
}

func TestOnlyPhoneCategoriesReachTheHub(t *testing.T) {
	ctx := t.Context()
	db := openDeliveryDB(t, filepath.Join(t.TempDir(), "planner.db"))
	key := workspaceaccess.PartitionKey("bound", "", fixtureOwner)
	update := withPhone(map[string]Choice{CategoryDailyReview: {Minute: 18 * 60}})
	in := update.Choices[CategoryDailyReview]
	in.Phone = false // in the app only
	update.Choices[CategoryDailyReview] = in
	_, err := SaveSettings(ctx, db, update, 1, fixtureOwner)
	require.NoError(t, err)
	clock := schedule.NewFake(time.Date(2026, 12, 2, 19, 0, 0, 0, time.UTC))
	h := &syntheticHub{received: make(map[string]*shared.Notification)}
	require.NoError(t, Dispatcher{Clock: clock, Hub: loopbackSender(t, h)}.Dispatch(ctx, db, key))
	calls, _ := h.history()
	require.Empty(t, calls, "an in-app-only category never reaches the Hub")
	due, err := DueReminders(ctx, db, Sources{}, clock, key, fixtureOwner)
	require.NoError(t, err)
	require.Len(t, due, 1, "the open app still shows it")
	require.Equal(t, CategoryDailyReview, due[0].Category)
	require.Equal(t, "/review", due[0].Page)
}

func TestScopedReminderWaitsForSenderSetupWithoutCreatingAnAttempt(t *testing.T) {
	ctx := t.Context()
	db := openDeliveryDB(t, filepath.Join(t.TempDir(), "planner.db"))
	key := workspaceaccess.PartitionKey("bound", "", fixtureOwner)
	optIn(t, db, map[string]Choice{CategoryDailyReview: {Minute: 18 * 60}})
	clock := schedule.NewFake(time.Date(2026, 12, 2, 19, 0, 0, 0, time.UTC))
	h := &syntheticHub{received: make(map[string]*shared.Notification)}
	setup := DeliverySetupRequired
	dispatch := Dispatcher{Clock: clock, Hub: loopbackSender(t, h), Sources: Sources{Setup: func() DeliverySetup { return setup }}}

	require.NoError(t, dispatch.Dispatch(ctx, db, key))
	setup = DeliveryAuthorityUnavailable
	require.NoError(t, dispatch.Dispatch(ctx, db, key))
	calls, _ := h.history()
	require.Empty(t, calls)
	var jobs int
	require.NoError(t, db.QueryRowContext(ctx, "SELECT count(*) FROM reminder_delivery_jobs").Scan(&jobs))
	require.Zero(t, jobs, "provider setup must not spend a delivery attempt")

	setup = DeliveryReady
	require.NoError(t, dispatch.Dispatch(ctx, db, key))
	calls, _ = h.history()
	require.Len(t, calls, 1)
	var attempts int
	require.NoError(t, db.QueryRowContext(ctx, "SELECT attempts FROM reminder_delivery_jobs").Scan(&attempts))
	require.Equal(t, 1, attempts)
}

func TestScopedReminderRechecksResolutionAndExpiresUnknownAcceptance(t *testing.T) {
	ctx := t.Context()
	key := workspaceaccess.PartitionKey("bound", "", fixtureOwner)
	db := openDeliveryDB(t, filepath.Join(t.TempDir(), "planner.db"))
	optIn(t, db, map[string]Choice{CategoryDailyReview: {Minute: 18 * 60}})
	clock := schedule.NewFake(time.Date(2026, 12, 2, 19, 0, 0, 0, time.UTC))
	h := &syntheticHub{received: make(map[string]*shared.Notification)}
	dispatch := Dispatcher{Clock: clock, Hub: loopbackSender(t, h)}
	require.NoError(t, dispatch.Dispatch(ctx, db, key))
	calls, _ := h.history()
	require.Len(t, calls, 1)
	_, err := db.ExecContext(ctx, `INSERT INTO review_reflections VALUES ('2026-12-02',?,'')`, privateNote)
	require.NoError(t, err)
	clock.Advance(2 * time.Minute)
	require.NoError(t, dispatch.Dispatch(ctx, db, key))
	calls, _ = h.history()
	require.Len(t, calls, 1, "a completed review invalidates the outstanding intent")
	clock.Advance(5 * time.Hour)
	require.NoError(t, dispatch.Dispatch(ctx, db, key))
	delivery, err := ReadDelivery(ctx, db, func() DeliverySetup { return DeliveryReady }, true)
	require.NoError(t, err)
	require.Equal(t, DeliveryStateFailing, delivery.State, "the earlier acceptance was lost and now expired")
	calls, _ = h.history()
	require.Len(t, calls, 1)
}

func TestScopedFocusAndWrapUpUsePersistedBoundaries(t *testing.T) {
	ctx := t.Context()
	key := workspaceaccess.PartitionKey("bound", "", fixtureOwner)
	db := openDeliveryDB(t, filepath.Join(t.TempDir(), "planner.db"))
	clock := schedule.NewFake(time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC))
	focusService := focus.NewService(focus.NewSQLiteRepository(db, clock), clock)
	session, err := focusService.Start(ctx, focus.StartInput{
		Title: "Draft", Mode: focus.ModeTimed, WorkSeconds: 30 * 60, IdempotencyKey: "focus-fixture",
	})
	require.NoError(t, err)
	_, err = db.ExecContext(ctx, `INSERT INTO calendar_events(id,title,notes,availability,timezone,all_day,start_at,end_at,range_start,range_end,revision,created_at,updated_at)
		VALUES ('fixed','Dentist',?,'busy','UTC',0,
		'2026-12-02T10:45:00Z','2026-12-02T11:00:00Z','2026-12-02','2026-12-03',1,'','')`, privateNote)
	require.NoError(t, err)
	_, err = db.ExecContext(ctx, `INSERT INTO calendar_event_owners VALUES ('fixed',?)`, fixtureOwner)
	require.NoError(t, err)
	settings := only(map[string]Choice{CategoryFocusBoundary: {}, CategoryWrapUp: {LeadMinutes: 15}})
	sources := Sources{ReadFocus: func(ctx context.Context, db database.SQLExecutor) (FocusPhase, error) {
		running, boundary, err := focus.CurrentBoundary(ctx, db)
		projected := FocusPhase{ID: running.ID, Phase: running.Phase, Cycle: running.CycleIndex, BoundaryAt: boundary, Working: running.Phase == focus.PhaseWork}
		if running.PhaseStartedAt != nil {
			projected.StartedAt = *running.PhaseStartedAt
		}
		return projected, err
	}}
	notices, err := dueNotices(ctx, db, sources, key, fixtureOwner, clock.Now(), settings)
	require.NoError(t, err)
	require.Empty(t, notices)
	clock.Advance(30 * time.Minute)
	notices, err = dueNotices(ctx, db, sources, key, fixtureOwner, clock.Now(), settings)
	require.NoError(t, err)
	require.Len(t, notices, 2)
	require.Equal(t, CategoryWrapUp, notices[0].Category)
	require.Equal(t, "Wrap up: Dentist at 10:45", notices[0].Title)
	require.Equal(t, clock.Now().Add(2*time.Minute), notices[0].ExpiresAt)
	require.Equal(t, CategoryFocusBoundary, notices[1].Category)
	require.Equal(t, "Time for a break", notices[1].Title)
	_, err = focusService.Transition(ctx, focus.TransitionInput{
		SessionID: session.ID, Action: focus.ActionEnd, ExpectedRevision: session.Revision, IdempotencyKey: "end-fixture",
	})
	require.NoError(t, err)
	notices, err = dueNotices(ctx, db, sources, key, fixtureOwner, clock.Now(), settings)
	require.NoError(t, err)
	require.Empty(t, notices)
}

func TestScopedQuietBoundaryHandlesForwardClockChange(t *testing.T) {
	ny, err := time.LoadLocation("America/New_York")
	require.NoError(t, err)
	before := time.Date(2026, time.March, 8, 1, 59, 0, 0, ny)
	require.Equal(t, time.Date(2026, time.March, 8, 3, 0, 0, 0, ny), nextQuietStart(before, Settings{QuietStartMinutes: 150, QuietEndMinutes: 240}))
}

func TestCalendarRemindersSkipStaleCancelledAndJustSoIKnowCalendars(t *testing.T) {
	ctx := t.Context()
	key := workspaceaccess.PartitionKey("bound", "", fixtureOwner)
	db := openDeliveryDB(t, filepath.Join(t.TempDir(), "planner.db"))
	now := time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)
	_, err := db.ExecContext(ctx, `INSERT INTO provider_connections(id,provider,display_name,source_kind,status,last_sync_at)
		VALUES ('calendar','google','Synthetic imported calendar','provider','synced',?)`, now.Format(time.RFC3339))
	require.NoError(t, err)
	_, err = db.ExecContext(ctx, `INSERT INTO provider_calendar_events VALUES
		('calendar','cal','due','a','{"Busy":true,"StartAt":"2026-12-02T05:30:00-05:00","EndAt":"2026-12-02T06:00:00-05:00","Status":"confirmed","Title":"Call with Dana"}'),
		('calendar','cal','cancelled','b','{"Busy":true,"StartAt":"2026-12-02T05:35:00-05:00","Status":"cancelled"}'),
		('calendar','fyi','birthday','c','{"Busy":true,"StartAt":"2026-12-02T05:40:00-05:00","Status":"confirmed","Title":"Team birthday"}')`)
	require.NoError(t, err)
	_, err = db.ExecContext(ctx, `INSERT INTO calendar_source_settings(source_id,kind,revision,updated_at) VALUES (?,'fyi',1,'')`, calendar.ConnectedCalendarSourceID("calendar", "fyi"))
	require.NoError(t, err)

	settings := only(map[string]Choice{CategoryCalendarEvents: {LeadMinutes: 60}})
	notices, err := dueNotices(ctx, db, Sources{}, key, fixtureOwner, now, settings)
	require.NoError(t, err)
	require.Len(t, notices, 1, "cancelled and Just so I know events never remind")
	require.Equal(t, CategoryCalendarEvents, notices[0].Category)
	require.Equal(t, "Call with Dana starts at 10:30", notices[0].Title)
	require.Equal(t, "10:30–11:00 · needs you", notices[0].Body)
	require.Equal(t, now.Add(31*time.Minute), notices[0].ExpiresAt)
	_, err = db.ExecContext(ctx, `UPDATE provider_connections SET last_sync_at=?`, now.Add(-31*time.Minute).Format(time.RFC3339))
	require.NoError(t, err)
	notices, err = dueNotices(ctx, db, Sources{}, key, fixtureOwner, now, settings)
	require.NoError(t, err)
	require.Empty(t, notices)
}

func TestWeeklyReviewNoticeFollowsTheChosenDayAndTimeUntilTheTopThreeAreSet(t *testing.T) {
	ctx := t.Context()
	db := openDeliveryDB(t, filepath.Join(t.TempDir(), "planner.db"))
	setProfile(t, db, "UTC")
	settings := only(map[string]Choice{CategoryWeeklyReview: {Weekday: 1, Minute: 9 * 60}})
	due := func(now time.Time) []Notice {
		t.Helper()
		notices, err := dueNotices(ctx, db, Sources{}, "key", fixtureOwner, now, settings)
		require.NoError(t, err)
		return notices
	}
	monday := time.Date(2026, 12, 7, 9, 0, 0, 0, time.UTC)
	require.Empty(t, due(monday.Add(-time.Minute)), "nothing before the chosen time")
	require.Empty(t, due(monday.Add(24*time.Hour)), "nothing on another day")
	notices := due(monday)
	require.Len(t, notices, 1)
	require.Equal(t, CategoryWeeklyReview, notices[0].Category)
	require.Equal(t, monday.Add(15*time.Hour), notices[0].ExpiresAt, "the nudge lasts the day")

	// A Monday review plans the current week; choosing it ends the nudge.
	_, err := db.ExecContext(ctx, `INSERT INTO weekly_priorities(week_start,items_json,revision,updated_at) VALUES ('2026-12-07','[{"kind":"work","id":"w"}]',1,'x')`)
	require.NoError(t, err)
	require.Empty(t, due(monday))

	// A review on the week's last day plans the next week.
	settings.Choices[CategoryWeeklyReview] = Choice{On: true, Weekday: 7, Minute: 18 * 60}
	sunday := time.Date(2026, 12, 13, 18, 0, 0, 0, time.UTC)
	require.Len(t, due(sunday), 1)
	_, err = db.ExecContext(ctx, `INSERT INTO weekly_priorities(week_start,items_json,revision,updated_at) VALUES ('2026-12-14','[{"kind":"goal","id":"g"}]',1,'x')`)
	require.NoError(t, err)
	require.Empty(t, due(sunday))
}

func TestActivityFinishedNoticeNamesTheJobAndFollowsItsEnding(t *testing.T) {
	ctx := t.Context()
	db := openDeliveryDB(t, filepath.Join(t.TempDir(), "planner.db"))
	now := time.Date(2026, 12, 2, 15, 0, 0, 0, time.UTC)
	ended := []FinishedActivity{{ID: "job-1", Title: "Nightly backup", State: "done", EndedAt: now.Add(-30 * time.Minute)}}
	var asked []time.Time
	sources := Sources{FinishedActivities: func(_ context.Context, _ database.SQLExecutor, at time.Time) ([]FinishedActivity, error) {
		asked = append(asked, at)
		return ended, nil
	}}
	settings := only(map[string]Choice{CategoryActivityFinished: {}})
	first, err := dueNotices(ctx, db, sources, "key", fixtureOwner, now, settings)
	require.NoError(t, err)
	require.Len(t, first, 1)
	require.Equal(t, "Nightly backup finished", first[0].Title)
	require.Equal(t, now.Add(90*time.Minute), first[0].ExpiresAt)
	again, err := dueNotices(ctx, db, sources, "key", fixtureOwner, now.Add(time.Minute), settings)
	require.NoError(t, err)
	require.Equal(t, first[0].ID, again[0].ID, "the same ending is one notice across ticks")
	ended[0].State, ended[0].EndedAt = "failed", now.Add(-time.Minute)
	retried, err := dueNotices(ctx, db, sources, "key", fixtureOwner, now, settings)
	require.NoError(t, err)
	require.NotEqual(t, first[0].ID, retried[0].ID, "a later ending notifies again")
	require.Equal(t, "Nightly backup failed", retried[0].Title)
	require.Equal(t, []time.Time{now, now.Add(time.Minute), now}, asked, "the hook is asked as of each tick")
}

func TestEveryCategoryOpensAPlannerPage(t *testing.T) {
	for _, c := range Categories {
		require.True(t, strings.HasPrefix(c.Page, "/"), "category %q needs a tap target", c.Key)
	}
}

func TestDayRemindersWaitForWorkingHoursAndNameEachGoalAndMilestone(t *testing.T) {
	ctx := t.Context()
	db := openDeliveryDB(t, filepath.Join(t.TempDir(), "planner.db"))
	setProfile(t, db, "UTC") // default week: Monday to Friday 09:00-18:00
	_, err := db.ExecContext(ctx, `INSERT INTO goals (id,title,purpose,status,progress_method,target_date,created_at,updated_at,revision) VALUES
		('g1','Launch',?,'active','manual','2026-12-02',1,1,1),('g2','Ship','','complete','manual','2026-12-02',1,1,1)`, privateNote)
	require.NoError(t, err)
	_, err = db.ExecContext(ctx, `INSERT INTO milestones (id,goal_id,title,criteria,due_date,status,created_at,updated_at,revision) VALUES
		('m1','g1','Beta out',?,'2026-12-02','open',1,1,1)`, privateNote)
	require.NoError(t, err)
	settings := only(map[string]Choice{CategoryGoalDates: {}})
	due := func(now time.Time) []Notice {
		t.Helper()
		notices, err := dueNotices(ctx, db, Sources{}, "key", fixtureOwner, now, settings)
		require.NoError(t, err)
		return notices
	}
	wednesday := time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC)
	require.Empty(t, due(wednesday.Add(8*time.Hour+59*time.Minute)), "held until working hours start")
	morning := due(wednesday.Add(9 * time.Hour))
	require.Len(t, morning, 2)
	require.Equal(t, "Due today: Launch", morning[0].Title)
	require.Equal(t, "/goals/g1", morning[0].Page)
	require.Equal(t, "Due today: Beta out", morning[1].Title)
	require.Equal(t, "Milestone due.", morning[1].Body)
	require.Equal(t, wednesday.Add(18*time.Hour), morning[0].ExpiresAt, "it ends with the working day")
	require.Empty(t, due(wednesday.Add(18*time.Hour)), "nothing after working hours")
	_, err = db.ExecContext(ctx, `UPDATE goals SET target_date='2026-12-05' WHERE id='g1'; UPDATE milestones SET due_date='2026-12-05'`)
	require.NoError(t, err)
	require.Empty(t, due(time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)), "a Saturday off holds work reminders")
}

func TestPlannedBlocksRemindByNameInTheirCategoryAndRespectMutedApps(t *testing.T) {
	ctx := t.Context()
	db := openDeliveryDB(t, filepath.Join(t.TempDir(), "planner.db"))
	setProfile(t, db, "UTC")
	_, err := db.ExecContext(ctx, `INSERT INTO work_items(id,title,description,origin_ref,created_at,updated_at) VALUES
		('w1','Write the guide',?,'','',''),('w2','Meal prep','','nutrition-planner:prep-1','',''),
		('w3','Record the intro','','portfolio:evt-1','',''),('w4','Stretch','','other-app:s','','')`, privateNote)
	require.NoError(t, err)
	_, err = db.ExecContext(ctx, `INSERT INTO calendar_allocations(id,work_item_id,local_date,start_minutes,duration_minutes,state,created_at) VALUES
		('a1','w1','2026-12-02',870,45,'accepted',''),('a2','w2','2026-12-02',870,45,'accepted',''),
		('a3','w3','2026-12-02',870,60,'accepted',''),('a4','w4','2026-12-02',870,30,'accepted','')`)
	require.NoError(t, err)
	settings := only(map[string]Choice{CategoryWorkBlocks: {LeadMinutes: 10}, CategoryAppTime: {LeadMinutes: 10}, CategoryPortfolioActions: {LeadMinutes: 10}})
	settings.MutedApps = []string{"other-app"}
	sources := Sources{Apps: func() []App { return []App{{ID: "nutrition-planner", Name: "Nutrition Planner"}} }}
	at := func(hour, minute int) []Notice {
		t.Helper()
		notices, err := dueNotices(ctx, db, sources, "key", fixtureOwner, time.Date(2026, 12, 2, hour, minute, 0, 0, time.UTC), settings)
		require.NoError(t, err)
		return notices
	}
	require.Empty(t, at(14, 19), "nothing before the lead time")
	notices := at(14, 20)
	require.Len(t, notices, 3, "the muted app's block does not remind")
	byCategory := map[string]Notice{}
	for _, n := range notices {
		byCategory[n.Category] = n
	}
	require.Equal(t, "Write the guide starts at 14:30", byCategory[CategoryWorkBlocks].Title)
	require.Equal(t, "Planned · 45 min", byCategory[CategoryWorkBlocks].Body)
	require.Equal(t, "Meal prep starts at 14:30", byCategory[CategoryAppTime].Title)
	require.Equal(t, "Nutrition Planner · 45 min", byCategory[CategoryAppTime].Body)
	require.Equal(t, "Record the intro starts at 14:30", byCategory[CategoryPortfolioActions].Title)
	require.Equal(t, "Portfolio · 1 h", byCategory[CategoryPortfolioActions].Body)
	require.Len(t, at(14, 30), 3, "still useful at the start minute")
	require.Empty(t, at(14, 31))

	settings.Choices[CategoryAppTime] = Choice{On: true, LeadMinutes: 30}
	changed := at(14, 20)
	for _, n := range changed {
		if n.Category == CategoryAppTime {
			require.NotEqual(t, byCategory[CategoryAppTime].ID, n.ID, "a new lead time is a new notice")
		}
	}
}

// portfolioPlanSchedule is one saved Portfolio read (schedule v2.1) with an
// unplaced and a planned owner action today, a milestone and a line review.
var portfolioPlanSchedule = []byte(`{"contract":"portfolio.schedule","version":2,"minorVersion":1,"producer":"portfolio","revision":"r1","availability":"available","completeness":"partial","timezone":"UTC","observedAt":"2026-12-02T13:55:00Z","freshUntil":"2026-12-03T14:00:00Z",
"sources":[{"id":"portfolio.operator-schedule","revision":"r1","availability":"available","completeness":"partial","observedAt":"2026-12-02T13:55:00Z"},{"id":"portfolio.plans","revision":"r1","availability":"available","completeness":"partial","observedAt":"2026-12-02T13:55:00Z"}],
"roadmap":[],
"events":[{"id":"a","source":{"id":"portfolio.operator-schedule"},"at":"2026-12-02T12:00:00Z","operator_action":"Approve the launch post","timeMeaning":"due-by-day"},
{"id":"b","source":{"id":"portfolio.operator-schedule"},"at":"2026-12-02T12:00:00Z","operator_action":"Record the intro","timeMeaning":"due-by-day"},
{"id":"c","source":{"id":"portfolio.operator-schedule"},"at":"2026-12-02T12:00:00Z","operator_action":"No operator action for this slot.","timeMeaning":"due-by-day"}],
"milestones":[{"id":"O15:M3","line":"O15","lineTitle":"Planner launch","lineStatus":"active","milestone":"M3","title":"Public beta","status":"open","date":"2026-12-02","dateSource":"wanted"},
{"id":"O9:M1","line":"O9","lineTitle":"Parked line","lineStatus":"parked","milestone":"M1","title":"Parked step","status":"open","date":"2026-12-02","dateSource":"forecast"}],
"reviews":[{"line":"O15","lineTitle":"Planner launch","lineStatus":"active","date":"2026-12-02"}]}`)

func TestPortfolioRemindersNameEachActionMilestoneAndLineReview(t *testing.T) {
	ctx := t.Context()
	db := openDeliveryDB(t, filepath.Join(t.TempDir(), "planner.db"))
	setProfile(t, db, "UTC")
	now := time.Date(2026, 12, 2, 14, 0, 0, 0, time.UTC)
	_, err := portfolioread.NewScheduleStore(db).Observe(ctx, portfolioPlanSchedule, now.Add(-5*time.Minute))
	require.NoError(t, err)
	_, err = db.ExecContext(ctx, `INSERT INTO work_items(id,title,origin_ref,created_at,updated_at) VALUES ('w','Record the intro','portfolio:b','','')`)
	require.NoError(t, err)
	settings := only(map[string]Choice{CategoryPortfolioActions: {LeadMinutes: 10}, CategoryGoalDates: {}, CategoryLineReviews: {}})
	notices, err := dueNotices(ctx, db, Sources{}, "key", fixtureOwner, now, settings)
	require.NoError(t, err)
	var titles []string
	for _, n := range notices {
		titles = append(titles, n.Category+": "+n.Title)
	}
	require.Equal(t, []string{
		"portfolio-actions: Portfolio: Approve the launch post",
		"goal-dates: Due today: Public beta",
		"line-reviews: Review due: Planner launch",
	}, titles, "the planned action reminds through its block; agent slots and parked lines never remind")
	stale, err := dueNotices(ctx, db, Sources{}, "key", fixtureOwner, now.Add(20*time.Minute), settings)
	require.NoError(t, err)
	require.Empty(t, stale, "a stale Portfolio read reminds about nothing")
}

func TestPausedRemindersAndQuietHoursSuppressEverything(t *testing.T) {
	ctx := t.Context()
	db := openDeliveryDB(t, filepath.Join(t.TempDir(), "planner.db"))
	settings := only(map[string]Choice{CategoryDailyReview: {Minute: 18 * 60}})
	settings.QuietStartMinutes, settings.QuietEndMinutes = 20*60, 7*60
	evening := time.Date(2026, 12, 2, 19, 0, 0, 0, time.UTC)
	notices, err := dueNotices(ctx, db, Sources{}, "key", fixtureOwner, evening, settings)
	require.NoError(t, err)
	require.Len(t, notices, 1)
	require.Equal(t, evening.Add(time.Hour), notices[0].ExpiresAt, "it ends where quiet hours begin")
	notices, err = dueNotices(ctx, db, Sources{}, "key", fixtureOwner, evening.Add(90*time.Minute), settings)
	require.NoError(t, err)
	require.Empty(t, notices, "nothing during quiet hours")
	settings.Enabled = false
	notices, err = dueNotices(ctx, db, Sources{}, "key", fixtureOwner, evening, settings)
	require.NoError(t, err)
	require.Empty(t, notices, "paused reminders send nothing")
}
