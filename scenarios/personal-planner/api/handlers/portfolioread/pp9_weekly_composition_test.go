package portfolioread

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/gorilla/mux"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/schedule"
	"github.com/vrooli/api-core/storage"
	calv1 "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/calendar"
	calconnect "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/calendar/calendar_v1connect"
	focusv1 "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/focus"
	focusconnect "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/focus/focus_v1connect"
	forecastv1 "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/forecasts"
	forecastconnect "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/forecasts/forecasts_v1connect"
	goalsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/goals"
	goalsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/goals/goals_v1connect"
	reviewv1 "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/review"
	reviewconnect "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/review/review_v1connect"
	workv1 "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/work"
	workconnect "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/work/work_v1connect"
	wsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/workspace"
	wsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/workspace/workspace_v1connect"

	calH "personal-planner/handlers/calendar"
	commitmentsH "personal-planner/handlers/commitments"
	focusH "personal-planner/handlers/focus"
	forecastsH "personal-planner/handlers/forecasts"
	goalsH "personal-planner/handlers/goals"
	reviewH "personal-planner/handlers/review"
	reviewdomain "personal-planner/internal/review"
	workH "personal-planner/handlers/work"
	workspaceH "personal-planner/handlers/workspace"
)

type pp9WeeklyReader struct {
	mu    chan struct{}
	items [][]byte
	next  int
}

func (r *pp9WeeklyReader) Read(context.Context, string) ([]byte, error) {
	r.mu <- struct{}{}
	defer func() { <-r.mu }()
	if r.next >= len(r.items) {
		return nil, io.EOF
	}
	value := r.items[r.next]
	r.next++
	return value, nil
}

func TestPP9SyntheticWeekComposesPortfolioForecastCalendarFocusAndReview(t *testing.T) {
	require := require.New(t)
	dbPath := filepath.Join(t.TempDir(), "pp9-week.sqlite")
	openDB := func() *database.RoutedDB {
		dsn, err := storage.SQLiteDSNAt(dbPath, storage.SQLiteTuning{TxLock: "immediate"})
		require.NoError(err)
		opened, err := database.Open(t.Context(), database.Config{Driver: database.DriverSQLite, DSN: dsn, MaxOpenConns: 1, MaxIdleConns: 1})
		require.NoError(err)
		return opened
	}
	clock := schedule.NewFake(time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC))
	reader := &pp9WeeklyReader{mu: make(chan struct{}, 1), items: [][]byte{
		[]byte(`{"contract":"portfolio.schedule-projection","producer":"portfolio","version":1,"dateSemantics":"date-only","revision":"r1","observedAt":"2026-12-08T11:00:00Z","freshUntil":"2026-12-09T11:00:00Z","completeness":"complete","items":[{"ref":"step:O10:M1","revision":"m1","title":"Foundation","status":"active","targetDate":"2026-12-09","uncertainty":"unknown"},{"ref":"step:O10:M2","revision":"m2","title":"Release","status":"active","targetDate":"2026-12-10","uncertainty":"unknown","dependsOn":["step:O10:M1"]},{"ref":"step:O10:M3","revision":"m1","title":"Second priority","status":"active","targetDate":"2026-12-12","uncertainty":"unknown"},{"ref":"step:O10:M4","revision":"m1","title":"Optional work","status":"active","targetDate":"2026-12-12","uncertainty":"unknown"}]}`),
		[]byte(`{"contract":"portfolio.schedule-projection","producer":"portfolio","version":1,"dateSemantics":"date-only","revision":"r2","observedAt":"2026-12-08T11:30:00Z","freshUntil":"2026-12-09T11:30:00Z","completeness":"complete","items":[{"ref":"step:O10:M1","revision":"m1","title":"Foundation","status":"active","targetDate":"2026-12-09","uncertainty":"unknown"},{"ref":"step:O10:M2","revision":"m3","title":"Release","status":"active","targetDate":"2026-12-12","targetHistory":{"first":"2026-12-10","current":"2026-12-12","moves":1,"reason":"Upstream dependency delayed"},"uncertainty":"unknown","dependsOn":["step:O10:M1"]},{"ref":"step:O10:M3","revision":"m1","title":"Second priority","status":"active","targetDate":"2026-12-12","uncertainty":"unknown"},{"ref":"step:O10:M4","revision":"m2","change":"withdrawn"}]}`),
	}}
	principal := identity.Principal{Kind: identity.ActorHuman, Source: identity.SourceScenarioAuthenticator, Subject: "personal-planner:pp9-weekly-composition", Verified: true}
	var db *database.RoutedDB
	var router *mux.Router
	var httpServer *httptest.Server
	var logOutput bytes.Buffer
	mount := func() {
		router = mux.NewRouter()
		logger := log.New(&logOutput, "", 0)
		Module(db, clock, reader).Mount(router)
		calH.Module(db, clock, logger, nil, nil).Mount(router)
		commitmentsH.Module(db, clock, logger).Mount(router)
		focusH.Module(db, clock, logger).Mount(router)
		forecastsH.Module(db, clock, logger).Mount(router)
		goalsH.Module(db, clock, logger).Mount(router)
		reviewH.Module(db, clock, logger, reviewdomain.Sources{}).Mount(router)
		workH.Module(db, clock, logger).Mount(router)
		workspaceH.Module(db, clock, logger).Mount(router)
		httpServer = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			router.ServeHTTP(w, req.WithContext(identity.WithPrincipal(req.Context(), principal)))
		}))
	}
	close := func() {
		if httpServer != nil {
			httpServer.Close()
			httpServer = nil
		}
		if db != nil {
			require.NoError(db.Close())
			db = nil
		}
	}
	newDatabase := func() {
		db = openDB()
		require.NoError(database.EnsureSchemas(t.Context(), db.Primary(),
			database.SchemaProviderFunc(Schema),
			database.SchemaProviderFunc(calH.Schema),
			database.SchemaProviderFunc(commitmentsH.Schema),
			database.SchemaProviderFunc(focusH.Schema),
			database.SchemaProviderFunc(forecastsH.Schema),
			database.SchemaProviderFunc(goalsH.Schema),
			database.SchemaProviderFunc(reviewH.Schema),
			database.SchemaProviderFunc(workH.Schema),
			database.SchemaProviderFunc(workspaceH.Schema),
		))
		mount()
	}
	newDatabase()
	t.Cleanup(close)
	ctx := t.Context()
	client := func() *http.Client { return httpServer.Client() }
	profile := wsconnect.NewWorkspaceServiceClient(client(), httpServer.URL)
	work := workconnect.NewWorkServiceClient(client(), httpServer.URL)
	goals := goalsconnect.NewGoalsServiceClient(client(), httpServer.URL)
	forecasts := forecastconnect.NewForecastsServiceClient(client(), httpServer.URL)
	calendar := calconnect.NewCalendarServiceClient(client(), httpServer.URL)
	focus := focusconnect.NewFocusServiceClient(client(), httpServer.URL)
	review := reviewconnect.NewReviewServiceClient(client(), httpServer.URL)
	call := func(method, path, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		if body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		resp := httptest.NewRecorder()
		router.ServeHTTP(resp, req.WithContext(identity.WithPrincipal(req.Context(), principal)))
		return resp
	}

	profileBefore, err := profile.GetProfile(ctx, connect.NewRequest(&wsv1.GetProfileRequest{}))
	require.NoError(err)
	_, err = profile.UpdateProfile(ctx, connect.NewRequest(&wsv1.UpdateProfileRequest{Timezone: "America/New_York", WeekStart: "monday", DailyCapacityMinutes: 240, FocusSessionMinutes: 45, ExpectedRevision: profileBefore.Msg.Profile.Revision}))
	require.NoError(err)
	availability, err := profile.ListAvailability(ctx, connect.NewRequest(&wsv1.ListAvailabilityRequest{}))
	require.NoError(err)
	_, err = profile.ReplaceAvailability(ctx, connect.NewRequest(&wsv1.ReplaceAvailabilityRequest{ExpectedRevision: availability.Msg.Revision, Windows: []*wsv1.AvailabilityWindow{{Weekday: 2, StartMinute: 540, EndMinute: 780, Timezone: "America/New_York"}}}))
	require.NoError(err)

	createWork := func(title string, minutes int32) string {
		t.Helper()
		created, err := work.CreateWorkItem(ctx, connect.NewRequest(&workv1.CreateWorkItemRequest{Title: title, RemainingMinutes: minutes}))
		require.NoError(err)
		return created.Msg.WorkItem.Id
	}
	alphaWork := createWork("Alpha launch work", 240)
	clock.Advance(time.Minute) // Make the F06 default oldest-first priority deterministic.
	bravoWork := createWork("Bravo launch work", 240)
	createInitiative := func(title, workID string) string {
		t.Helper()
		created, err := goals.CreateGoal(ctx, connect.NewRequest(&goalsv1.CreateGoalRequest{Title: title, ProgressMethod: "milestones", TargetBasisPoints: 10000, TargetDate: "2026-12-09"}))
		require.NoError(err)
		milestone, err := goals.CreateMilestone(ctx, connect.NewRequest(&goalsv1.CreateMilestoneRequest{GoalId: created.Msg.Goal.Id, Title: "Verified deliverable", DueDate: "2026-12-09", LinkedWorkItemId: workID}))
		require.NoError(err)
		require.Equal(workID, milestone.Msg.Milestone.LinkedWorkItemId)
		return created.Msg.Goal.Id
	}
	alpha := createInitiative("Alpha launch", alphaWork)
	bravo := createInitiative("Bravo launch", bravoWork)

	baselineScope := &forecastv1.GetForecastRequest{LocalDate: "2026-12-08", Timezone: "America/New_York", HorizonDays: 7}
	baseline, err := forecasts.GetForecast(ctx, connect.NewRequest(baselineScope))
	require.NoError(err, logOutput.String())
	require.EqualValues(240, baseline.Msg.Forecast.AvailableMinutes)
	require.EqualValues(480, baseline.Msg.Forecast.KnownWorkMinutes)
	require.EqualValues(240, baseline.Msg.Forecast.UnplacedWorkMinutes)
	initialOutlooks := map[string]int64{}
	for _, row := range baseline.Msg.Forecast.InitiativeOutlooks {
		initialOutlooks[row.Id] = row.ShortfallMinutes
	}
	require.EqualValues(0, initialOutlooks[alpha])
	require.EqualValues(240, initialOutlooks[bravo])
	prioritizeID, deprioritizeID := bravo, alpha
	historyBefore, err := forecasts.ListForecastSnapshots(ctx, connect.NewRequest(&forecastv1.ListForecastSnapshotsRequest{}))
	require.NoError(err)
	priority, err := forecasts.PreviewWhatIf(ctx, connect.NewRequest(&forecastv1.PreviewWhatIfRequest{LocalDate: "2026-12-08", Timezone: "America/New_York", HorizonDays: 7, Change: &forecastv1.PreviewWhatIfRequest_PrioritizeInitiative{PrioritizeInitiative: &forecastv1.WhatIfPrioritizeInitiative{InitiativeId: prioritizeID}}}))
	require.NoError(err)
	require.Empty(priority.Msg.Scenario.SnapshotId)
	priorityOutlooks := map[string]int64{}
	for _, row := range priority.Msg.Scenario.InitiativeOutlooks {
		priorityOutlooks[row.Id] = row.ShortfallMinutes
	}
	require.EqualValues(0, priorityOutlooks[prioritizeID])
	require.EqualValues(240, priorityOutlooks[deprioritizeID])
	historyAfter, err := forecasts.ListForecastSnapshots(ctx, connect.NewRequest(&forecastv1.ListForecastSnapshotsRequest{}))
	require.NoError(err)
	require.Equal(historyBefore.Msg.Snapshots, historyAfter.Msg.Snapshots, "what-if comparison must remain preview-only")
	initiativeName := map[string]string{alpha: "Alpha", bravo: "Bravo"}
	t.Logf("F06 week comparison: Tue 2026-12-08, 240 available / 480 known / 240 unplaced; baseline covers %s for 240 min, what-if prioritizing %s transfers the same 240 min and leaves %s 240 min short; forecast history unchanged (%d snapshots)", initiativeName[deprioritizeID], initiativeName[prioritizeID], initiativeName[deprioritizeID], len(historyAfter.Msg.Snapshots))

	initialSource := call(http.MethodPost, RefreshRoot+"O10", "")
	require.Equal(http.StatusOK, initialSource.Code, initialSource.Body.String())
	accepted := call(http.MethodPost, Root+"/step:O10:M2/acceptance", `{"accepted":true}`)
	require.Equal(http.StatusOK, accepted.Code, accepted.Body.String())
	accepted = call(http.MethodPost, Root+"/step:O10:M4/acceptance", `{"accepted":true}`)
	require.Equal(http.StatusOK, accepted.Code, accepted.Body.String())
	beforeAllocations, err := calendar.ListAllocations(ctx, connect.NewRequest(&calv1.ListAllocationsRequest{StartLocalDate: "2026-12-08", EndLocalDate: "2026-12-08"}))
	require.NoError(err)
	t.Logf("pre-existing allocations before calendar rehearsal: %+v", beforeAllocations.Msg.Allocations)
	alphaAllocation, err := calendar.CreateAllocation(ctx, connect.NewRequest(&calv1.CreateAllocationRequest{WorkItemId: alphaWork, LocalDate: "2026-12-08", StartMinutes: 660, DurationMinutes: 45, IdempotencyKey: "pp9-alpha"}))
	require.NoError(err)
	locked, err := calendar.ChangeAllocation(ctx, connect.NewRequest(&calv1.ChangeAllocationRequest{AllocationId: alphaAllocation.Msg.Allocation.Id, ExpectedRevision: alphaAllocation.Msg.Allocation.Revision, IdempotencyKey: "pp9-alpha-lock", Change: &calv1.ChangeAllocationRequest_SetLock{SetLock: &calv1.SetAllocationLock{Locked: true}}}))
	require.NoError(err)
	require.Len(locked.Msg.Allocations, 1)
	require.True(locked.Msg.Allocations[0].Locked)
	bravoAllocation, err := calendar.CreateAllocation(ctx, connect.NewRequest(&calv1.CreateAllocationRequest{WorkItemId: bravoWork, LocalDate: "2026-12-08", StartMinutes: 720, DurationMinutes: 30, IdempotencyKey: "pp9-bravo"}))
	require.NoError(err)
	busy := call(http.MethodPost, "/api/v1/calendar/events", `{"title":"Synthetic busy interval","subject":"weekly fixture","availability":"busy","timezone":"America/New_York","all_day":false,"start_at":"2026-12-08T09:00:00-05:00","end_at":"2026-12-08T10:00:00-05:00","idempotency_key":"pp9-weekly-busy"}`)
	require.Equal(http.StatusCreated, busy.Code, busy.Body.String())

	changedSource := call(http.MethodPost, RefreshRoot+"O10", "")
	require.Equal(http.StatusOK, changedSource.Code, changedSource.Body.String())
	var projection struct {
		Changes []struct {
			Ref            string `json:"ref"`
			Kind           string `json:"kind"`
			ScheduleImpact string `json:"scheduleImpact"`
		} `json:"changes"`
	}
	require.NoError(json.Unmarshal(changedSource.Body.Bytes(), &projection))
	require.Contains(projection.Changes, struct {
		Ref            string `json:"ref"`
		Kind           string `json:"kind"`
		ScheduleImpact string `json:"scheduleImpact"`
	}{"step:O10:M2", "changed", "review_required"})
	require.Contains(projection.Changes, struct {
		Ref            string `json:"ref"`
		Kind           string `json:"kind"`
		ScheduleImpact string `json:"scheduleImpact"`
	}{"step:O10:M4", "withdrawn", "review_required"})
	var move struct {
		ProposalID string `json:"id"`
		State      string `json:"state"`
		Base       int64  `json:"baseRevision"`
		After      struct {
			LocalDate string `json:"localDate"`
			Start     int    `json:"startMinutes"`
		} `json:"after"`
	}
	previewBody, _ := json.Marshal(map[string]any{"allocation_id": bravoAllocation.Msg.Allocation.Id, "expected_revision": bravoAllocation.Msg.Allocation.Revision, "target_local_date": "2026-12-08", "start_minutes": 600})
	previewMove := call(http.MethodPost, "/api/v1/calendar/move-proposals", string(previewBody))
	require.Equal(http.StatusOK, previewMove.Code, previewMove.Body.String())
	require.NoError(json.Unmarshal(previewMove.Body.Bytes(), &move))
	require.Equal("feasible", move.State)
	require.Equal("2026-12-08", move.After.LocalDate)
	require.Equal(600, move.After.Start)
	dayBefore, err := calendar.ListAllocations(ctx, connect.NewRequest(&calv1.ListAllocationsRequest{StartLocalDate: "2026-12-08", EndLocalDate: "2026-12-08"}))
	require.NoError(err)
	require.Len(dayBefore.Msg.Allocations, 2, "preview must not move accepted work")
	for _, allocation := range dayBefore.Msg.Allocations {
		if allocation.Id == bravoAllocation.Msg.Allocation.Id {
			require.Equal(int32(720), allocation.StartMinutes)
		}
		if allocation.Id == alphaAllocation.Msg.Allocation.Id {
			require.Equal(int32(660), allocation.StartMinutes)
			require.True(allocation.Locked)
		}
	}
	applyBody, _ := json.Marshal(map[string]any{"expected_schedule_revision": move.Base, "idempotency_key": "pp9-composed-apply"})
	applyMove := call(http.MethodPost, "/api/v1/calendar/move-proposals/"+move.ProposalID+"/apply", string(applyBody))
	require.Equal(http.StatusOK, applyMove.Code, applyMove.Body.String())
	afterApply, err := calendar.ListAllocations(ctx, connect.NewRequest(&calv1.ListAllocationsRequest{StartLocalDate: "2026-12-08", EndLocalDate: "2026-12-08"}))
	require.NoError(err)
	var movedBravo, preservedAlpha bool
	for _, allocation := range afterApply.Msg.Allocations {
		if allocation.Id == bravoAllocation.Msg.Allocation.Id {
			movedBravo = allocation.LocalDate == "2026-12-08" && allocation.StartMinutes == 600
		}
		if allocation.Id == alphaAllocation.Msg.Allocation.Id {
			preservedAlpha = allocation.LocalDate == "2026-12-08" && allocation.StartMinutes == 660 && allocation.Locked
		}
	}
	require.True(movedBravo, "deliberate apply must move the selected allocation after busy time")
	require.True(preservedAlpha, "deliberate apply must preserve the separate locked allocation")
	undoMove := call(http.MethodPost, "/api/v1/calendar/move-proposals/"+move.ProposalID+"/undo", `{"idempotency_key":"pp9-composed-undo"}`)
	require.Equal(http.StatusOK, undoMove.Code, undoMove.Body.String())
	var undone struct {
		Restored bool `json:"restored"`
	}
	require.NoError(json.Unmarshal(undoMove.Body.Bytes(), &undone))
	require.True(undone.Restored)
	close()
	newDatabase()

	calendar = calconnect.NewCalendarServiceClient(httpServer.Client(), httpServer.URL)
	work = workconnect.NewWorkServiceClient(httpServer.Client(), httpServer.URL)
	focus = focusconnect.NewFocusServiceClient(httpServer.Client(), httpServer.URL)
	review = reviewconnect.NewReviewServiceClient(httpServer.Client(), httpServer.URL)
	dayAfter, err := calendar.ListAllocations(ctx, connect.NewRequest(&calv1.ListAllocationsRequest{StartLocalDate: "2026-12-08", EndLocalDate: "2026-12-08"}))
	require.NoError(err)
	require.Len(dayAfter.Msg.Allocations, 2)
	var lockedFound, bravoRestored bool
	for _, allocation := range dayAfter.Msg.Allocations {
		if allocation.Id == alphaAllocation.Msg.Allocation.Id {
			lockedFound = allocation.Locked && allocation.LocalDate == "2026-12-08"
		}
		if allocation.Id == bravoAllocation.Msg.Allocation.Id {
			bravoRestored = !allocation.Locked && allocation.LocalDate == "2026-12-08"
		}
	}
	require.True(lockedFound, "reopen must preserve the allocation and lock after conditional undo")
	require.True(bravoRestored, "reopen must show the explicitly undone move in its original slot")
	currentSource := call(http.MethodGet, Root, "")
	require.Equal(http.StatusOK, currentSource.Code, currentSource.Body.String())
	var reopenedSource struct {
		Snapshot struct {
			Revision string `json:"revision"`
			Items    []struct {
				Item struct {
					Ref         string    `json:"ref"`
					TargetDate  string    `json:"targetDate"`
					Forecast    *struct{} `json:"forecast"`
					Uncertainty string    `json:"uncertainty"`
				} `json:"item"`
				Accepted     bool `json:"accepted"`
				AcceptedItem *struct {
					TargetDate string `json:"targetDate"`
				} `json:"acceptedItem"`
			} `json:"items"`
		} `json:"snapshot"`
		Changes []struct {
			Ref            string `json:"ref"`
			Kind           string `json:"kind"`
			ScheduleImpact string `json:"scheduleImpact"`
		} `json:"changes"`
	}
	require.NoError(json.Unmarshal(currentSource.Body.Bytes(), &reopenedSource))
	require.Equal("r2", reopenedSource.Snapshot.Revision)
	unknownRetained, withdrawalRetained := false, false
	for _, item := range reopenedSource.Snapshot.Items {
		if item.Item.Ref == "step:O10:M3" {
			unknownRetained = item.Item.Uncertainty == "unknown" && item.Item.Forecast == nil
		}
		if item.Item.Ref == "step:O10:M4" {
			withdrawalRetained = item.Accepted && item.AcceptedItem != nil && item.AcceptedItem.TargetDate == "2026-12-12"
		}
	}
	require.True(unknownRetained, "reopen must retain explicit unknown forecast status")
	require.True(withdrawalRetained, "reopen must retain the accepted baseline for an explicitly withdrawn fact")
	withdrawalReviewRetained := false
	for _, change := range reopenedSource.Changes {
		if change.Ref == "step:O10:M4" && change.Kind == "withdrawn" && change.ScheduleImpact == "review_required" {
			withdrawalReviewRetained = true
		}
	}
	require.True(withdrawalReviewRetained, "reopen must retain explicit withdrawal review")

	started, err := focus.StartFocus(ctx, connect.NewRequest(&focusv1.StartFocusRequest{Title: "Alpha launch work", WorkItemId: alphaWork, Mode: "open", IdempotencyKey: "pp9-focus-start"}))
	require.NoError(err)
	clock.Advance(25 * time.Minute)
	ended, err := focus.EndFocus(ctx, connect.NewRequest(&focusv1.EndFocusRequest{SessionId: started.Msg.Session.Id, ExpectedRevision: started.Msg.Session.Revision, IdempotencyKey: "pp9-focus-end"}))
	require.NoError(err)
	require.Equal("ended", ended.Msg.Session.State)
	week, err := review.GetWeeklySummary(ctx, connect.NewRequest(&reviewv1.GetWeeklySummaryRequest{WeekStartLocalDate: "2026-12-07"}))
	require.NoError(err)
	require.Len(week.Msg.Summary.Days, 7)
	require.EqualValues(75, week.Msg.Summary.PlannedMinutes)
	require.EqualValues(25, week.Msg.Summary.RecordedActiveMinutes)
	require.EqualValues(1, week.Msg.Summary.FocusSessionCount)
	require.NotContains(strings.ToLower(week.Msg.Summary.CoverageNote), "complete")
	t.Logf("reopen and follow-through: 2 allocation identities remain; Bravo returned to its 12:00 slot and Alpha remains locked at 11:00; 25 synthetic focus minutes on Alpha work appear in the 7-day review with 75 planned minutes and no completion claim")
}
