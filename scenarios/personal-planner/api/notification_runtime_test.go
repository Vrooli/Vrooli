package main

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/hubsender"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/schedule"
	credentialauthority "github.com/vrooli/vrooli/packages/credential-authority-go"
	calv1 "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/calendar"
	calconnect "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/calendar/calendar_v1connect"
	wsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/workspace"
	wsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/workspace/workspace_v1connect"

	"personal-planner/internal/integrations"
	"personal-planner/internal/review"
	"personal-planner/internal/workspace"
	"personal-planner/internal/workspaceaccess"
)

type reminderAcceptanceFixture struct {
	owner string
	calls []review.Notice
}

func (f *reminderAcceptanceFixture) Send(_ context.Context, recipient string, notice review.Notice) (string, error) {
	if recipient != f.owner {
		return "", errors.New("unexpected recipient")
	}
	f.calls = append(f.calls, notice)
	if len(f.calls) == 1 {
		return "", errors.New("lost acceptance response")
	}
	if notice != f.calls[0] {
		return "", errors.New("changed notification after acceptance")
	}
	return "fixture-accepted", nil
}

type reminderCalendarFixture struct {
	outage  bool
	entered chan struct{}
	release chan struct{}
	event   integrations.ImportedEvent
}

func (f *reminderCalendarFixture) ListCalendars(ctx context.Context) ([]integrations.ProviderCalendar, error) {
	if f.outage {
		close(f.entered)
		select {
		case <-f.release:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		return nil, errors.New("disposable calendar provider is unreachable")
	}
	return []integrations.ProviderCalendar{{ID: "primary", Primary: true}}, nil
}

func (f *reminderCalendarFixture) ListEvents(_ context.Context, _, _ string, _ integrations.CalendarWindow) (integrations.CalendarBatch, error) {
	return integrations.CalendarBatch{Events: []integrations.ImportedEvent{f.event}, NextSyncToken: "fixture-cursor"}, nil
}

func TestPlannerNoticeSetupRecognizesIsolatedGrantWithoutRestart(t *testing.T) {
	authority, err := credentialauthority.OpenEncryptedFile(filepath.Join(t.TempDir(), "fixture.store"), "disposable test passphrase")
	require.NoError(t, err)
	var openErr error
	setup := plannerNoticeSetup(func() (*credentialauthority.Authority, error) {
		return authority, openErr
	})
	require.Equal(t, review.DeliverySetupRequired, setup())

	openErr = errors.New("fixture authority outage")
	require.Equal(t, review.DeliveryAuthorityUnavailable, setup())
	openErr = nil

	id, err := credentialauthority.ParseIdentity(hubsender.CredentialIdentity(workspaceaccess.Resource))
	require.NoError(t, err)
	require.NoError(t, authority.Put(id, hubsender.CredentialField, "fixture-only-sender"))
	require.Equal(t, review.DeliveryReady, setup())
}

// [REQ:PLAN-P1-009]
func TestBoundWorkspaceRemindersRecoverDuringProviderOutage(t *testing.T) {
	// The test drives both workers against private fixture storage and cannot
	// load an operator credential or call a deployed provider or sender.
	t.Setenv("PERSONAL_PLANNER_NOTIFICATION_URL", "")
	t.Setenv("PERSONAL_PLANNER_GOOGLE_CLIENT_ID", "")
	ctx := t.Context()
	const upstream, owner = "synthetic-reminder-subject", "synthetic-reminder-owner"
	const day, zone = "2036-12-02", "America/New_York"
	signingKey, config := workspaceJWTConfiguration(t)
	config.OwnerBindings = []authn.OwnerBinding{{
		Source: identity.SourceScenarioAuthenticator, Subject: upstream, CanonicalSubject: owner,
	}}
	token := workspaceJWT(t, signingKey, upstream, testAudience, time.Now().Add(time.Hour))
	root := t.TempDir()
	server, stop := openWorkspaceRuntime(t, root, config)
	defer func() { stop() }()
	profiles := wsconnect.NewWorkspaceServiceClient(server.Client(), server.URL)
	profile, err := profiles.GetProfile(ctx, workspaceRequest(&wsv1.GetProfileRequest{}, token))
	require.NoError(t, err)
	_, err = profiles.UpdateProfile(ctx, workspaceRequest(&wsv1.UpdateProfileRequest{
		Timezone: zone, WeekStart: "monday", DailyCapacityMinutes: 480, ReserveMinutes: 60,
		FocusSessionMinutes: 45, ExpectedRevision: profile.Msg.Profile.Revision,
	}, token))
	require.NoError(t, err)
	cal := calconnect.NewCalendarServiceClient(server.Client(), server.URL)
	native, err := cal.CreateEvent(ctx, workspaceRequest(&calv1.CreateEventRequest{
		IdempotencyKey: "reminder-owner-fixture",
		Event: &calv1.CalendarEvent{Title: "Native private calendar title", Availability: "busy", Timezone: zone,
			StartAt: day + "T12:40:00Z", EndAt: day + "T13:00:00Z"},
	}, token))
	require.NoError(t, err)

	key := workspaceaccess.PartitionKey("bound", "", owner)
	dbPath := filepath.Join(root, "workspaces", key+".db")
	open := func() *database.RoutedDB {
		t.Helper()
		db, err := database.Open(ctx, database.Config{Driver: database.DriverSQLite, DSN: dbPath, MaxOpenConns: 1, MaxIdleConns: 1})
		require.NoError(t, err)
		t.Cleanup(func() { _ = db.Close() })
		return db
	}
	db := open()
	settings := review.DefaultDeliverySettings()
	settings.Kinds = []string{"fixed"}
	_, err = review.SaveDeliverySettings(ctx, db, owner, settings, 0)
	require.NoError(t, err)

	clock := schedule.NewFake(time.Date(2036, 12, 2, 11, 35, 0, 0, time.UTC))
	importedStart := clock.Now().Add(3*time.Hour + 30*time.Minute)
	adapter := &reminderCalendarFixture{event: integrations.ImportedEvent{
		RemoteID: "fixture-event", Revision: "fixture-version", Status: "confirmed", Busy: true,
		StartAt: importedStart, EndAt: importedStart.Add(30 * time.Minute), Title: "Imported private calendar title",
	}}
	refresh := func(db *database.RoutedDB) integrations.Service {
		return integrations.NewProviderService(integrations.NewSQLiteRepository(db, clock), integrations.ProviderConfig{
			Enabled:  func(context.Context) bool { return true },
			Open:     func(context.Context) (integrations.CalendarProvider, error) { return adapter, nil },
			Location: func(ctx context.Context) (*time.Location, error) { return workspace.ReadPartitionTimezone(ctx, db) },
			Now:      clock.Now,
		})
	}
	today := func() *calv1.ListTodayAllocationsResponse {
		t.Helper()
		read, cancel := context.WithTimeout(ctx, 2*time.Second)
		defer cancel()
		response, err := cal.ListTodayAllocations(read, workspaceRequest(&calv1.ListTodayAllocationsRequest{LocalDate: day}, token))
		require.NoError(t, err)
		return response.Msg
	}

	require.NoError(t, refresh(db).RefreshIfDue(ctx))
	before := today()
	require.Equal(t, "fresh", before.ExternalFreshness)
	require.EqualValues(t, 30, before.ExternalBusyMinutes)
	require.Len(t, before.Holds, 2)
	require.Equal(t, "Native private calendar title", before.Holds[0].Title)
	require.Equal(t, "imported", before.Holds[1].Kind)
	// D1: the owner's own day view names their imported meetings. Notices are
	// a separate path (calendar.FixedStarts carries ids and times only) and are
	// checked below to carry no calendar titles.
	require.Equal(t, "Imported private calendar title", before.Holds[1].Title)
	adapter.outage = true
	adapter.entered, adapter.release = make(chan struct{}), make(chan struct{})
	clock.Advance(20 * time.Minute)
	refreshDone := make(chan error, 1)
	go func() { refreshDone <- refresh(db).RefreshIfDue(ctx) }()
	select {
	case <-adapter.entered:
	case err := <-refreshDone:
		t.Fatalf("calendar refresh did not reach the provider: %v", err)
	case <-time.After(2 * time.Second):
		t.Fatal("calendar refresh did not reach the provider")
	}
	during := today()
	require.Equal(t, before.Holds, during.Holds, "Today must complete while the provider call is still blocked")
	close(adapter.release)
	require.NoError(t, <-refreshDone)
	degraded := today()
	require.Equal(t, "stale", degraded.ExternalFreshness)
	require.Equal(t, before.ExternalBusyMinutes, degraded.ExternalBusyMinutes)
	require.Equal(t, before.Holds, degraded.Holds, "stale holds must remain visible while refresh retries")
	t.Log("signed Today retained 30 imported busy minutes and reported stale through the simulated outage")

	hub := &reminderAcceptanceFixture{owner: owner}
	worker := review.Dispatcher{Clock: clock, Hub: hub}
	require.NoError(t, worker.Dispatch(ctx, db, key))
	require.Empty(t, hub.calls, "the bound owner's timezone is still quiet at 06:55")
	clock.Advance(5 * time.Minute)
	require.NoError(t, worker.Dispatch(ctx, db, key))
	require.Len(t, hub.calls, 1, "the native owner event can notify despite the outage")
	require.Equal(t, "fixed", hub.calls[0].Kind)
	// Notices can reach a lock screen: no calendar title, native or imported,
	// appears in any notice the hub receives (D1 covers the owner's UI only).
	for _, call := range hub.calls {
		require.NotContains(t, call.Title+" "+call.Body, "private calendar title")
	}
	status, err := review.ReadDeliveryStatus(ctx, db, true)
	require.NoError(t, err)
	require.Equal(t, "retrying", status.Status)
	require.Empty(t, status.HubID)
	_, err = db.ExecContext(ctx, "UPDATE reminder_delivery_jobs SET lease_until=?, lease_token='fixture-lost-worker'", clock.Now().Add(5*time.Minute).Unix())
	require.NoError(t, err)

	require.NoError(t, db.Close())
	stop()
	server, stop = openWorkspaceRuntime(t, root, config)
	cal = calconnect.NewCalendarServiceClient(server.Client(), server.URL)
	db = open()
	clock.Advance(2 * time.Minute)
	require.NoError(t, worker.Dispatch(ctx, db, key))
	require.Len(t, hub.calls, 1, "the lease survived process reopen")

	clock.Advance(4 * time.Minute)
	adapter.outage = false
	require.NoError(t, refresh(db).RefreshIfDue(ctx))
	require.Equal(t, "fresh", today().ExternalFreshness)
	require.EqualValues(t, 30, today().ExternalBusyMinutes)
	require.NoError(t, worker.Dispatch(ctx, db, key))
	require.Len(t, hub.calls, 2)
	require.Equal(t, hub.calls[0], hub.calls[1], "recovery reuses the accepted notice and cutoff")
	status, err = review.ReadDeliveryStatus(ctx, db, true)
	require.NoError(t, err)
	require.Equal(t, "accepted", status.Status)
	require.Equal(t, "fixture-accepted", status.HubID)
	require.NoError(t, worker.Dispatch(ctx, db, key))
	require.Len(t, hub.calls, 2, "terminal replay does not dispatch again")
	t.Log("local quiet time held delivery until 07:00, the lost lease survived restart, and the worker replayed one unchanged acceptance")

	preserved, err := cal.GetEvent(ctx, workspaceRequest(&calv1.GetEventRequest{EventId: native.Msg.Event.Id}, token))
	require.NoError(t, err)
	require.Equal(t, native.Msg.Event.Revision, preserved.Msg.Event.Revision)
	require.Equal(t, native.Msg.Event.StartAt, preserved.Msg.Event.StartAt)
}
