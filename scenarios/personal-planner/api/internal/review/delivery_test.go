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
	"personal-planner/internal/integrations"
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
	_, err := db.ExecContext(ctx, `INSERT INTO actor_planning_profiles VALUES (?,'default','America/New_York','monday',480,60,45,1,0)`, fixtureOwner)
	require.NoError(t, err)
	_, err = db.ExecContext(ctx, `INSERT INTO calendar_events(id,title,notes,availability,timezone,all_day,start_at,end_at,range_start,range_end,revision,created_at,updated_at)
		VALUES ('fixed','private-fixture-secret','private-fixture-secret','busy','America/New_York',0,
		'2026-12-02T12:40:00Z','2026-12-02T13:00:00Z','2026-12-02','2026-12-03',1,'','')`)
	require.NoError(t, err)
	_, err = db.ExecContext(ctx, `INSERT INTO calendar_event_owners VALUES ('fixed',?)`, fixtureOwner)
	require.NoError(t, err)
	require.NoError(t, SaveDeliverySettings(ctx, db, fixtureOwner, DeliverySettings{Kinds: []string{"fixed"}, ReviewMinute: 1080}))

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
	require.NoError(t, SaveDeliverySettings(ctx, db, fixtureOwner, DeliverySettings{Kinds: []string{"review"}, ReviewMinute: 1080}))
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
	require.NoError(t, SaveDeliverySettings(ctx, db, fixtureOwner, DeliverySettings{Kinds: []string{"review"}, ReviewMinute: 1080}))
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
