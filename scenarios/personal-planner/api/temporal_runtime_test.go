package main

import (
	"database/sql"
	"encoding/json"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/schedule"
	calv1 "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/calendar"
	calconnect "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/calendar/calendar_v1connect"
	reviewv1 "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/review"
	reviewconnect "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/review/review_v1connect"
	wsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/workspace"
	wsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/workspace/workspace_v1connect"

	"personal-planner/internal/focus"
	"personal-planner/internal/workspaceaccess"
)

func TestTodayMomentumUsesWorkspaceDay(t *testing.T) {
	key, config := workspaceJWTConfiguration(t)
	const subject = "synthetic-travel-signals"
	token := workspaceJWT(t, key, subject, testAudience, time.Now().Add(time.Hour))
	root := t.TempDir()
	server, stop := openWorkspaceRuntime(t, root, config)
	t.Cleanup(stop)
	ctx := t.Context()
	profileClient := wsconnect.NewWorkspaceServiceClient(server.Client(), server.URL)
	profile, err := profileClient.GetProfile(ctx, workspaceRequest(&wsv1.GetProfileRequest{}, token))
	require.NoError(t, err)

	const layout = "2006-01-02"
	started := time.Date(2026, 11, 1, 18, 0, 0, 0, time.UTC)
	zone, err := time.LoadLocation("Pacific/Kiritimati")
	require.NoError(t, err)
	hostDay := started.In(time.Local).Format(layout)
	if started.In(zone).Format(layout) == hostDay {
		zone, err = time.LoadLocation("Pacific/Pago_Pago")
		require.NoError(t, err)
	}
	ownerDay := started.In(zone).Format(layout)
	require.NotEqual(t, hostDay, ownerDay)
	_, err = profileClient.UpdateProfile(ctx, workspaceRequest(&wsv1.UpdateProfileRequest{
		Timezone: zone.String(), WeekStart: "monday", DailyCapacityMinutes: 480,
		ReserveMinutes: 60, FocusSessionMinutes: 45, ExpectedRevision: profile.Msg.Profile.Revision,
	}, token))
	require.NoError(t, err)
	partition := workspaceaccess.PartitionKey("scenario_authenticator", "scenario-authenticator", subject)
	db, err := sql.Open("sqlite", filepath.Join(root, "workspaces", partition+".db"))
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, db.Close()) })
	clock := schedule.NewFake(started)
	service := focus.NewService(focus.NewSQLiteRepository(db, clock), clock)
	session, err := service.Start(ctx, focus.StartInput{Title: "Synthetic civil-day witness", Mode: focus.ModeOpen, IdempotencyKey: "travel-signals-start"})
	require.NoError(t, err)
	clock.Advance(5 * time.Minute)
	_, err = service.Transition(ctx, focus.TransitionInput{SessionID: session.ID, ExpectedRevision: session.Revision, Action: focus.ActionEnd, IdempotencyKey: "travel-signals-end"})
	require.NoError(t, err)

	momentum := func(day string) int {
		t.Helper()
		request, err := http.NewRequestWithContext(ctx, http.MethodGet, server.URL+"/api/v1/review/today-signals?date="+day, nil)
		require.NoError(t, err)
		request.Header.Set("Authorization", "Bearer "+token)
		response, err := server.Client().Do(request)
		require.NoError(t, err)
		defer response.Body.Close()
		require.Equal(t, http.StatusOK, response.StatusCode)
		var signal struct {
			MomentumDays int `json:"momentum_days"`
		}
		require.NoError(t, json.NewDecoder(response.Body).Decode(&signal))
		return signal.MomentumDays
	}
	require.Equal(t, 1, momentum(ownerDay))
	require.Zero(t, momentum(hostDay))
	t.Logf("the instant %s counts on workspace date %s in %s and is absent from host date %s", started, ownerDay, zone, hostDay)
}

// [REQ:PLAN-P0-002]
func TestF12TemporalReviewAndRoutinesOnProductionWorkspace(t *testing.T) {
	key, config := workspaceJWTConfiguration(t)
	token := workspaceJWT(t, key, "synthetic-temporal-owner", testAudience, time.Now().Add(time.Hour))
	root := t.TempDir()
	server, stop := openWorkspaceRuntime(t, root, config)
	t.Cleanup(stop)
	ctx := t.Context()

	workspaces := wsconnect.NewWorkspaceServiceClient(server.Client(), server.URL)
	profile, err := workspaces.GetProfile(ctx, workspaceRequest(&wsv1.GetProfileRequest{}, token))
	require.NoError(t, err)
	_, err = workspaces.UpdateProfile(ctx, workspaceRequest(&wsv1.UpdateProfileRequest{
		Timezone: "Asia/Tokyo", WeekStart: "monday", DailyCapacityMinutes: 480,
		ReserveMinutes: 60, FocusSessionMinutes: 45, ExpectedRevision: profile.Msg.Profile.Revision,
	}, token))
	require.NoError(t, err)

	// Record historical timer activity with the production focus service and
	// a controlled clock inside the disposable workspace created above.
	paths, err := filepath.Glob(filepath.Join(root, "workspaces", "*.db"))
	require.NoError(t, err)
	require.Len(t, paths, 2)
	for _, path := range paths {
		if filepath.Base(path) == "routing.db" {
			continue
		}
		db, err := sql.Open("sqlite", path)
		require.NoError(t, err)
		t.Cleanup(func() { require.NoError(t, db.Close()) })
		clock := schedule.NewFake(time.Date(2026, 11, 1, 14, 50, 0, 0, time.UTC))
		service := focus.NewService(focus.NewSQLiteRepository(db, clock), clock)
		active, err := service.Start(ctx, focus.StartInput{Title: "Synthetic evening notes", Mode: focus.ModeOpen, IdempotencyKey: "temporal-start"})
		require.NoError(t, err)
		clock.Advance(35 * time.Minute)
		_, err = service.Transition(ctx, focus.TransitionInput{SessionID: active.ID, ExpectedRevision: active.Revision, Action: focus.ActionEnd, IdempotencyKey: "temporal-end"})
		require.NoError(t, err)
	}

	reviews := reviewconnect.NewReviewServiceClient(server.Client(), server.URL)
	for _, want := range []struct {
		day             string
		minutes, starts int64
	}{{"2026-11-01", 10, 1}, {"2026-11-02", 25, 0}} {
		got, err := reviews.GetDailySummary(ctx, workspaceRequest(&reviewv1.GetDailySummaryRequest{LocalDate: want.day}, token))
		require.NoError(t, err)
		require.EqualValues(t, want.minutes, got.Msg.Summary.RecordedActiveMinutes)
		require.EqualValues(t, want.starts, got.Msg.Summary.FocusSessionCount)
		t.Logf("Review %s in Asia/Tokyo: %d confirmed minutes, %d session starts", want.day, want.minutes, want.starts)
	}

	calendar := calconnect.NewCalendarServiceClient(server.Client(), server.URL)
	_, err = calendar.CreateRoutine(ctx, workspaceRequest(&calv1.CreateRoutineRequest{
		Title: "Synthetic early lights", Kind: "fixed", Timezone: "America/New_York",
		StartDate: "2026-03-01", Weekdays: []int32{7}, StartMinute: 150, DurationMinutes: 30,
	}, token))
	require.NoError(t, err)
	occurrences, err := calendar.ListRoutineOccurrences(ctx, workspaceRequest(&calv1.ListRoutineOccurrencesRequest{
		StartLocalDate: "2026-03-08", EndLocalDate: "2026-03-08",
	}, token))
	require.NoError(t, err)
	require.Len(t, occurrences.Msg.Occurrences, 1)
	got := occurrences.Msg.Occurrences[0]
	require.Equal(t, "shifted_forward", got.TemporalAdjustment)
	require.EqualValues(t, 210, got.StartMinute)
	require.Equal(t, "2026-03-08T07:30:00Z", got.StartAt.AsTime().Format(time.RFC3339))
}

func TestWeeklyReviewHonorsWorkspaceWeekStart(t *testing.T) {
	key, config := workspaceJWTConfiguration(t)
	const subject = "synthetic-sunday-owner"
	token := workspaceJWT(t, key, subject, testAudience, time.Now().Add(time.Hour))
	root := t.TempDir()
	server, stop := openWorkspaceRuntime(t, root, config)
	t.Cleanup(stop)
	ctx := t.Context()
	reviews := reviewconnect.NewReviewServiceClient(server.Client(), server.URL)
	_, err := reviews.GetWeeklySummary(ctx, workspaceRequest(&reviewv1.GetWeeklySummaryRequest{}, token))
	require.NoError(t, err)
	partition := workspaceaccess.PartitionKey("scenario_authenticator", "scenario-authenticator", subject)
	db, err := sql.Open("sqlite", filepath.Join(root, "workspaces", partition+".db"))
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, db.Close()) })
	var profiles int
	require.NoError(t, db.QueryRowContext(ctx, "SELECT COUNT(*) FROM actor_planning_profiles").Scan(&profiles))
	require.Zero(t, profiles, "reading a default review must not create a planning profile")

	workspaces := wsconnect.NewWorkspaceServiceClient(server.Client(), server.URL)
	profile, err := workspaces.GetProfile(ctx, workspaceRequest(&wsv1.GetProfileRequest{}, token))
	require.NoError(t, err)
	_, err = workspaces.UpdateProfile(ctx, workspaceRequest(&wsv1.UpdateProfileRequest{
		Timezone: "Pacific/Kiritimati", WeekStart: "sunday", DailyCapacityMinutes: 480,
		ReserveMinutes: 60, FocusSessionMinutes: 45, ExpectedRevision: profile.Msg.Profile.Revision,
	}, token))
	require.NoError(t, err)
	got, err := reviews.GetWeeklySummary(ctx, workspaceRequest(&reviewv1.GetWeeklySummaryRequest{}, token))
	require.NoError(t, err)
	zone, err := time.LoadLocation("Pacific/Kiritimati")
	require.NoError(t, err)
	today := time.Now().In(zone)
	want := today.AddDate(0, 0, -int(today.Weekday())).Format(time.DateOnly)
	require.Equal(t, want, got.Msg.Summary.WeekStartLocalDate)
	require.Len(t, got.Msg.Summary.Days, 7)
	require.Equal(t, want, got.Msg.Summary.Days[0].LocalDate)
	const explicitStart = "2026-09-16"
	explicit, err := reviews.GetWeeklySummary(ctx, workspaceRequest(&reviewv1.GetWeeklySummaryRequest{WeekStartLocalDate: explicitStart}, token))
	require.NoError(t, err)
	require.Equal(t, explicitStart, explicit.Msg.Summary.Days[0].LocalDate)
}

func TestReviewNotesDefaultToWorkspaceDate(t *testing.T) {
	key, config := workspaceJWTConfiguration(t)
	now := time.Now()
	token := workspaceJWT(t, key, "synthetic-travel-review-notes", testAudience, now.Add(time.Hour))
	server, stop := openWorkspaceRuntime(t, t.TempDir(), config)
	t.Cleanup(stop)
	zone, err := time.LoadLocation("Pacific/Kiritimati")
	require.NoError(t, err)
	if now.In(zone).Format(time.DateOnly) == now.Format(time.DateOnly) {
		zone, err = time.LoadLocation("Pacific/Honolulu")
		require.NoError(t, err)
	}
	ctx := t.Context()
	workspaces := wsconnect.NewWorkspaceServiceClient(server.Client(), server.URL)
	profile, err := workspaces.GetProfile(ctx, workspaceRequest(&wsv1.GetProfileRequest{}, token))
	require.NoError(t, err)
	_, err = workspaces.UpdateProfile(ctx, workspaceRequest(&wsv1.UpdateProfileRequest{
		Timezone: zone.String(), WeekStart: "monday", DailyCapacityMinutes: 480,
		ReserveMinutes: 60, FocusSessionMinutes: 45, ExpectedRevision: profile.Msg.Profile.Revision,
	}, token))
	require.NoError(t, err)
	want := now.In(zone).Format(time.DateOnly)
	require.NotEqual(t, now.Format(time.DateOnly), want)
	reviews := reviewconnect.NewReviewServiceClient(server.Client(), server.URL)
	saved, err := reviews.SaveReflection(ctx, workspaceRequest(&reviewv1.SaveReflectionRequest{Text: "Keep a break before the next task."}, token))
	require.NoError(t, err)
	require.Equal(t, want, saved.Msg.Reflection.LocalDate)
	reflection, err := reviews.GetReflection(ctx, workspaceRequest(&reviewv1.GetReflectionRequest{LocalDate: want}, token))
	require.NoError(t, err)
	require.Equal(t, saved.Msg.Reflection.Text, reflection.Msg.Reflection.Text)

	type winRecord struct{ LocalDate, Text string }
	winCall := func(method, query string, body io.Reader) winRecord {
		t.Helper()
		request, err := http.NewRequestWithContext(ctx, method, server.URL+"/api/v1/review/win"+query, body)
		require.NoError(t, err)
		request.Header.Set("Authorization", "Bearer "+token)
		request.Header.Set("Content-Type", "application/json")
		response, err := server.Client().Do(request)
		require.NoError(t, err)
		defer response.Body.Close()
		require.Equal(t, http.StatusOK, response.StatusCode)
		var note winRecord
		require.NoError(t, json.NewDecoder(response.Body).Decode(&note))
		return note
	}
	win := winCall(http.MethodPut, "", strings.NewReader(`{"text":"Finished the hard part."}`))
	require.Equal(t, want, win.LocalDate)
	require.Equal(t, "Finished the hard part.", win.Text)
	require.Equal(t, win.Text, winCall(http.MethodGet, "?date="+want, nil).Text)
}
