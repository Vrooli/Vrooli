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
	"personal-planner/internal/goals"
	"personal-planner/internal/integrations"
	"personal-planner/internal/work"
	"personal-planner/internal/workspace"
	"personal-planner/internal/workspaceaccess"
)

const fixtureOwner = "planner-fixture@invalid"

type syntheticHub struct {
	hub.UnimplementedNotificationsServiceHandler
	mu       sync.Mutex
	calls    []string
	received map[string]*shared.Notification
}

func (f *syntheticHub) SendScoped(_ context.Context, r *connect.Request[v1.SendScopedRequest]) (*connect.Response[v1.SendResponse], error) {
	if r.Header().Get("Authorization") != "Bearer disposable" || r.Msg.GetExpectedRecipient() != fixtureOwner {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("synthetic recipient mismatch"))
	}
	notice := r.Msg.GetNotice()
	key := notice.GetIdempotencyKey()
	if notice.GetSensitivityLabel() != "private" || !strings.HasPrefix(notice.GetContextUrl(), "http://planner.invalid/") ||
		strings.Contains(notice.GetTitle()+notice.GetBody()+notice.GetContextUrl(), "private-fixture-secret") {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("notice copy is not minimal"))
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, key)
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
	for _, schema := range []string{Schema(), workspace.Schema(), calendar.Schema(), focus.Schema(), integrations.Schema()} {
		_, err := db.ExecContext(t.Context(), schema)
		require.NoError(t, err)
	}
	return db
}

// saveDelivery opts the fixture owner into kinds, first save only.
func saveDelivery(t *testing.T, db SQLExecutor, kinds []string, reviewMinute int) {
	t.Helper()
	settings := DefaultDeliverySettings()
	settings.Kinds, settings.ReviewMinute = kinds, reviewMinute
	_, err := SaveDeliverySettings(t.Context(), db, fixtureOwner, settings, 0)
	require.NoError(t, err)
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

func TestScopedRemindersRespectQuietHoursAndReplayAfterLostAcknowledgment(t *testing.T) {
	ctx := t.Context()
	key := workspaceaccess.PartitionKey("bound", "", fixtureOwner)
	path := filepath.Join(t.TempDir(), "planner.db")
	db := openDeliveryDB(t, path)
	_, err := db.ExecContext(ctx, `INSERT INTO actor_planning_profiles(owner_subject,id,timezone,week_start,daily_capacity_minutes,reserve_minutes,focus_session_minutes,revision,updated_at) VALUES(?,'default','America/New_York','monday',480,60,45,1,0)`, fixtureOwner)
	require.NoError(t, err)
	_, err = db.ExecContext(ctx, `INSERT INTO calendar_events(id,title,notes,availability,timezone,all_day,start_at,end_at,range_start,range_end,revision,created_at,updated_at)
		VALUES ('fixed','private-fixture-secret','private-fixture-secret','busy','America/New_York',0,
		'2026-12-02T12:40:00Z','2026-12-02T13:00:00Z','2026-12-02','2026-12-03',1,'','')`)
	require.NoError(t, err)
	_, err = db.ExecContext(ctx, `INSERT INTO calendar_event_owners VALUES ('fixed',?)`, fixtureOwner)
	require.NoError(t, err)
	saveDelivery(t, db, []string{"fixed"}, 1080)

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
	status, err := ReadDeliveryStatus(ctx, db, true)
	require.NoError(t, err)
	require.Equal(t, "retrying", status.Status)
	require.Empty(t, status.HubID)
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
	status, err = ReadDeliveryStatus(ctx, db, true)
	require.NoError(t, err)
	require.Equal(t, "accepted", status.Status)
	require.Equal(t, "local-acceptance", status.HubID)
	require.NoError(t, dispatch.Dispatch(ctx, db, key))
	calls, _ = h.history()
	require.Len(t, calls, 2)
}

func TestScopedReminderWaitsForSenderSetupWithoutCreatingAnAttempt(t *testing.T) {
	ctx := t.Context()
	db := openDeliveryDB(t, filepath.Join(t.TempDir(), "planner.db"))
	key := workspaceaccess.PartitionKey("bound", "", fixtureOwner)
	saveDelivery(t, db, []string{"review"}, 1080)
	clock := schedule.NewFake(time.Date(2026, 12, 2, 19, 0, 0, 0, time.UTC))
	h := &syntheticHub{received: make(map[string]*shared.Notification)}
	setup := DeliverySetupRequired
	dispatch := Dispatcher{Clock: clock, Hub: loopbackSender(t, h), Setup: func() DeliverySetup { return setup }}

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
	saveDelivery(t, db, []string{"review"}, 1080)
	clock := schedule.NewFake(time.Date(2026, 12, 2, 19, 0, 0, 0, time.UTC))
	h := &syntheticHub{received: make(map[string]*shared.Notification)}
	dispatch := Dispatcher{Clock: clock, Hub: loopbackSender(t, h)}
	require.NoError(t, dispatch.Dispatch(ctx, db, key))
	calls, _ := h.history()
	require.Len(t, calls, 1)
	_, err := db.ExecContext(ctx, `INSERT INTO review_reflections VALUES ('2026-12-02','private-fixture-secret','')`)
	require.NoError(t, err)
	clock.Advance(2 * time.Minute)
	require.NoError(t, dispatch.Dispatch(ctx, db, key))
	calls, _ = h.history()
	require.Len(t, calls, 1, "a completed review invalidates the outstanding intent")
	clock.Advance(5 * time.Hour)
	require.NoError(t, dispatch.Dispatch(ctx, db, key))
	status, err := ReadDeliveryStatus(ctx, db, true)
	require.NoError(t, err)
	require.Equal(t, "unresolved", status.Status, "the earlier acceptance was lost and now expired")
	calls, _ = h.history()
	require.Len(t, calls, 1)
}

func TestScopedFocusAndCalendarStopUsePersistedBoundaries(t *testing.T) {
	ctx := t.Context()
	key := workspaceaccess.PartitionKey("bound", "", fixtureOwner)
	db := openDeliveryDB(t, filepath.Join(t.TempDir(), "planner.db"))
	clock := schedule.NewFake(time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC))
	focusService := focus.NewService(focus.NewSQLiteRepository(db, clock), clock)
	session, err := focusService.Start(ctx, focus.StartInput{
		Title: "private-fixture-secret", Mode: focus.ModeTimed, WorkSeconds: 30 * 60, IdempotencyKey: "focus-fixture",
	})
	require.NoError(t, err)
	_, err = db.ExecContext(ctx, `INSERT INTO calendar_events(id,title,availability,timezone,all_day,start_at,end_at,range_start,range_end,revision,created_at,updated_at)
		VALUES ('fixed','private-fixture-secret','busy','UTC',0,
		'2026-12-02T10:45:00Z','2026-12-02T11:00:00Z','2026-12-02','2026-12-03',1,'','')`)
	require.NoError(t, err)
	_, err = db.ExecContext(ctx, `INSERT INTO calendar_event_owners VALUES ('fixed',?)`, fixtureOwner)
	require.NoError(t, err)
	settings := DeliverySettings{Kinds: []string{"focus", "stop"}, TransitionMinutes: 15}
	prefs := ReminderPreferences{Enabled: true}
	dispatcher := Dispatcher{ReadFocus: func(ctx context.Context, db database.SQLExecutor) (FocusPhase, error) {
		running, boundary, err := focus.CurrentBoundary(ctx, db)
		projected := FocusPhase{ID: running.ID, Phase: running.Phase, Cycle: running.CycleIndex, BoundaryAt: boundary, Working: running.Phase == focus.PhaseWork}
		if running.PhaseStartedAt != nil {
			projected.StartedAt = *running.PhaseStartedAt
		}
		return projected, err
	}}
	notices, err := dispatcher.dueNotices(ctx, db, key, fixtureOwner, clock.Now(), prefs, settings)
	require.NoError(t, err)
	require.Empty(t, notices)
	clock.Advance(30 * time.Minute)
	notices, err = dispatcher.dueNotices(ctx, db, key, fixtureOwner, clock.Now(), prefs, settings)
	require.NoError(t, err)
	require.Len(t, notices, 2)
	require.Equal(t, "focus", notices[0].Kind)
	require.Equal(t, "stop", notices[1].Kind)
	require.Equal(t, clock.Now().Add(2*time.Minute), notices[1].ExpiresAt)
	_, err = focusService.Transition(ctx, focus.TransitionInput{
		SessionID: session.ID, Action: focus.ActionEnd, ExpectedRevision: session.Revision, IdempotencyKey: "end-fixture",
	})
	require.NoError(t, err)
	notices, err = dispatcher.dueNotices(ctx, db, key, fixtureOwner, clock.Now(), prefs, settings)
	require.NoError(t, err)
	require.Empty(t, notices)
}

func TestScopedQuietBoundaryHandlesForwardClockChange(t *testing.T) {
	ny, err := time.LoadLocation("America/New_York")
	require.NoError(t, err)
	before := time.Date(2026, time.March, 8, 1, 59, 0, 0, ny)
	prefs := ReminderPreferences{QuietStartMinutes: 150, QuietEndMinutes: 240}
	require.Equal(t, time.Date(2026, time.March, 8, 3, 0, 0, 0, ny), nextQuietStart(before, prefs))
}

func TestScopedFixedRemindersSkipStaleAndCancelledImportedCalendar(t *testing.T) {
	ctx := t.Context()
	key := workspaceaccess.PartitionKey("bound", "", fixtureOwner)
	db := openDeliveryDB(t, filepath.Join(t.TempDir(), "planner.db"))
	now := time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)
	_, err := db.ExecContext(ctx, `INSERT INTO provider_connections(id,provider,display_name,source_kind,status,last_sync_at)
		VALUES ('calendar','google','Synthetic imported calendar','provider','synced',?)`, now.Format(time.RFC3339))
	require.NoError(t, err)
	_, err = db.ExecContext(ctx, `INSERT INTO provider_calendar_events VALUES
		('calendar','cal','due','a','{"Busy":true,"StartAt":"2026-12-02T05:30:00-05:00","Status":"confirmed","Title":"private-fixture-secret"}'),
		('calendar','cal','cancelled','b','{"Busy":true,"StartAt":"2026-12-02T05:35:00-05:00","Status":"cancelled"}')`)
	require.NoError(t, err)

	prefs := ReminderPreferences{Enabled: true, LeadMinutes: 60}
	settings := DeliverySettings{Kinds: []string{"fixed"}}
	notices, err := (Dispatcher{}).dueNotices(ctx, db, key, fixtureOwner, now, prefs, settings)
	require.NoError(t, err)
	require.Len(t, notices, 1)
	require.Equal(t, "fixed", notices[0].Kind)
	require.Equal(t, now.Add(31*time.Minute), notices[0].ExpiresAt)
	require.NotContains(t, notices[0].Body, "private-fixture-secret")
	_, err = db.ExecContext(ctx, `UPDATE provider_connections SET last_sync_at=?`, now.Add(-31*time.Minute).Format(time.RFC3339))
	require.NoError(t, err)
	notices, err = (Dispatcher{}).dueNotices(ctx, db, key, fixtureOwner, now, prefs, settings)
	require.NoError(t, err)
	require.Empty(t, notices)
}

func TestWeeklyReviewNoticeFollowsTheChosenDayAndTimeUntilTheTopThreeAreSet(t *testing.T) {
	ctx := t.Context()
	db := openDeliveryDB(t, filepath.Join(t.TempDir(), "planner.db"))
	_, err := db.ExecContext(ctx, `INSERT INTO actor_planning_profiles(owner_subject,id,timezone,week_start,daily_capacity_minutes,reserve_minutes,focus_session_minutes,revision,updated_at) VALUES(?,'default','UTC','monday',480,60,45,1,0)`, fixtureOwner)
	require.NoError(t, err)
	settings := DefaultDeliverySettings() // Monday 09:00
	settings.Kinds = []string{"weekly_review"}
	due := func(now time.Time) []Notice {
		t.Helper()
		notices, err := Dispatcher{}.dueNotices(ctx, db, "key", fixtureOwner, now, ReminderPreferences{}, settings)
		require.NoError(t, err)
		return notices
	}
	monday := time.Date(2026, 12, 7, 9, 0, 0, 0, time.UTC)
	require.Empty(t, due(monday.Add(-time.Minute)), "nothing before the chosen time")
	require.Empty(t, due(monday.Add(24*time.Hour)), "nothing on another day")
	notices := due(monday)
	require.Len(t, notices, 1)
	require.Equal(t, "weekly_review", notices[0].Kind)
	require.Equal(t, monday.Add(15*time.Hour), notices[0].ExpiresAt, "the nudge lasts the day")

	// A Monday review plans the current week; choosing it ends the nudge.
	_, err = db.ExecContext(ctx, `INSERT INTO weekly_priorities(week_start,items_json,revision,updated_at) VALUES ('2026-12-07','[{"kind":"work","id":"w"}]',1,'x')`)
	require.NoError(t, err)
	require.Empty(t, due(monday))

	// A review on the week's last day plans the next week.
	settings.WeeklyReviewWeekday, settings.WeeklyReviewMinute = 7, 18*60
	sunday := time.Date(2026, 12, 13, 18, 0, 0, 0, time.UTC)
	require.Len(t, due(sunday), 1)
	_, err = db.ExecContext(ctx, `INSERT INTO weekly_priorities(week_start,items_json,revision,updated_at) VALUES ('2026-12-14','[{"kind":"goal","id":"g"}]',1,'x')`)
	require.NoError(t, err)
	require.Empty(t, due(sunday))
}

func TestDeliverySettingsSaveAtTheirRevisionAndValidateTheWeeklyReview(t *testing.T) {
	db := openDeliveryDB(t, filepath.Join(t.TempDir(), "planner.db"))
	ctx := t.Context()
	settings := DefaultDeliverySettings()
	settings.Kinds = []string{"weekly_review", "activity_finished"}
	settings.WeeklyReviewWeekday, settings.WeeklyReviewMinute = 5, 16*60+30
	revision, err := SaveDeliverySettings(ctx, db, fixtureOwner, settings, 0)
	require.NoError(t, err)
	require.EqualValues(t, 1, revision)
	_, err = SaveDeliverySettings(ctx, db, fixtureOwner, settings, 0)
	require.ErrorAs(t, err, new(ErrDeliveryConflict))
	status, err := ReadDeliveryStatus(ctx, db, false)
	require.NoError(t, err)
	require.Equal(t, 5, status.WeeklyReviewWeekday)
	require.Equal(t, 990, status.WeeklyReviewMinute)
	require.EqualValues(t, 1, status.Revision)
	for _, bad := range []func(*DeliverySettings){
		func(s *DeliverySettings) { s.WeeklyReviewWeekday = 0 },
		func(s *DeliverySettings) { s.WeeklyReviewWeekday = 8 },
		func(s *DeliverySettings) { s.WeeklyReviewMinute = 1440 },
	} {
		invalid := settings
		bad(&invalid)
		_, err = SaveDeliverySettings(ctx, db, fixtureOwner, invalid, 1)
		require.Error(t, err)
		require.NotErrorAs(t, err, new(ErrDeliveryConflict))
	}
	revision, err = SaveDeliverySettings(ctx, db, fixtureOwner, DefaultDeliverySettings(), 1)
	require.NoError(t, err)
	require.EqualValues(t, 2, revision)
}

func TestActivityFinishedNoticeFollowsSourceIntakeWatchedJobs(t *testing.T) {
	ctx := t.Context()
	db := openDeliveryDB(t, filepath.Join(t.TempDir(), "planner.db"))
	now := time.Date(2026, 12, 2, 15, 0, 0, 0, time.UTC)
	ended := []FinishedActivity{{ID: "job-1", State: "done", EndedAt: now.Add(-30 * time.Minute)}}
	var asked []time.Time
	d := Dispatcher{FinishedActivities: func(_ context.Context, _ database.SQLExecutor, at time.Time) ([]FinishedActivity, error) {
		asked = append(asked, at)
		return ended, nil
	}}
	settings := DeliverySettings{Kinds: []string{"activity_finished"}, ReviewMinute: 18 * 60}
	first, err := d.dueNotices(ctx, db, "key", fixtureOwner, now, ReminderPreferences{}, settings)
	require.NoError(t, err)
	require.Len(t, first, 1)
	require.Equal(t, "activity_finished", first[0].Kind)
	require.Equal(t, now.Add(90*time.Minute), first[0].ExpiresAt)
	again, err := d.dueNotices(ctx, db, "key", fixtureOwner, now.Add(time.Minute), ReminderPreferences{}, settings)
	require.NoError(t, err)
	require.Equal(t, first[0].ID, again[0].ID, "the same ending is one notice across ticks")
	ended[0].State, ended[0].EndedAt = "failed", now.Add(-time.Minute)
	retried, err := d.dueNotices(ctx, db, "key", fixtureOwner, now, ReminderPreferences{}, settings)
	require.NoError(t, err)
	require.NotEqual(t, first[0].ID, retried[0].ID, "a later ending notifies again")
	require.Equal(t, []time.Time{now, now.Add(time.Minute), now}, asked, "the hook is asked as of each tick")
}

func TestNoticeTapTargetsOpenTheV4Destinations(t *testing.T) {
	for kind := range noticeCopy {
		_, mapped := noticePages[kind]
		require.True(t, mapped, "notice kind %q needs a tap target", kind)
	}
	for _, tc := range []struct {
		notice Notice
		page   string
	}{
		{Notice{Kind: "fixed"}, "/"}, {Notice{Kind: "upcoming"}, "/"}, {Notice{Kind: "risk"}, "/"},
		{Notice{Kind: "goal"}, "/goals"}, {Notice{Kind: "goal", Subject: "goal 7"}, "/goals/goal%207"},
		{Notice{Kind: "review"}, "/review"}, {Notice{Kind: "weekly_review"}, "/review"},
		{Notice{Kind: "connection"}, "/settings/calendars"},
		{Notice{Kind: "activity_finished"}, "/calendar"},
		{Notice{Kind: "focus"}, "/?focus=1"}, {Notice{Kind: "stop"}, "/?focus=1"},
		{Notice{Kind: "unknown"}, "/"},
	} {
		require.Equal(t, tc.page, noticePage(tc.notice), "%+v", tc.notice)
	}
}

func TestGoalNoticeNamesItsGoalOnlyWhenThereIsOne(t *testing.T) {
	ctx := t.Context()
	db := openDeliveryDB(t, filepath.Join(t.TempDir(), "planner.db"))
	_, err := db.ExecContext(ctx, goals.Schema()+work.Schema())
	require.NoError(t, err)
	_, err = db.ExecContext(ctx, `INSERT INTO goals (id,title,status,progress_method,target_date,created_at,updated_at,revision) VALUES ('g1','Launch','active','manual','2026-12-02',1,1,1)`)
	require.NoError(t, err)
	settings := DefaultDeliverySettings()
	settings.Kinds = []string{"goal"}
	now := time.Date(2026, 12, 2, 15, 0, 0, 0, time.UTC)
	due := func() []Notice {
		t.Helper()
		notices, err := Dispatcher{}.dueNotices(ctx, db, "key", fixtureOwner, now, ReminderPreferences{}, settings)
		require.NoError(t, err)
		return notices
	}
	one := due()
	require.Len(t, one, 1)
	require.Equal(t, "g1", one[0].Subject)
	_, err = db.ExecContext(ctx, `INSERT INTO goals (id,title,status,progress_method,target_date,created_at,updated_at,revision) VALUES ('g2','Ship','active','manual','2026-12-02',1,1,1)`)
	require.NoError(t, err)
	two := due()
	require.Len(t, two, 1)
	require.Empty(t, two[0].Subject, "several goals open the goals list")
	require.Equal(t, one[0].ID, two[0].ID, "the tap target never changes the notice identity")
}
