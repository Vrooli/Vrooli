package forecasts

import (
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/schedule"
	"personal-planner/internal/calendar"
	"personal-planner/internal/commitments"
	"personal-planner/internal/focus"
	"personal-planner/internal/goals"
	"personal-planner/internal/integrations"
	"personal-planner/internal/work"
	"personal-planner/internal/workdeps"
	"personal-planner/internal/workspace"

	_ "modernc.org/sqlite"
)

func setupForecast(t *testing.T) (context.Context, *sql.DB, Service, calendar.Service) {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+filepath.Join(t.TempDir(), "forecast.sqlite"))
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, db.Close()) })
	db.SetMaxOpenConns(1)
	for _, schema := range []string{calendar.Schema(), commitments.Schema(), focus.Schema(), goals.Schema(), integrations.Schema(), work.Schema(), workspace.Schema(), Schema()} {
		_, err := db.Exec(schema)
		require.NoError(t, err)
	}
	clock := schedule.NewFake(time.Date(2026, 12, 3, 8, 0, 0, 0, time.UTC))
	ctx := identity.WithPrincipal(t.Context(), identity.Principal{Kind: identity.ActorHuman, Subject: "test-owner", Verified: true})
	return ctx, db, NewService(db, clock), calendar.NewService(calendar.NewSQLiteRepository(db, clock))
}

func seedForecastWork(t *testing.T, db *sql.DB, id string, minutes int) {
	t.Helper()
	_, err := db.Exec(`INSERT INTO work_items(id,title,remaining_minutes,original_estimate_minutes,status,created_at,updated_at)
		VALUES(?,?,?,?,'open','2026-12-03T08:00:00Z','2026-12-03T08:00:00Z')`, id, id, minutes, minutes)
	require.NoError(t, err)
}

func seedForecastCommitment(t *testing.T, db *sql.DB, id, boundary string) {
	t.Helper()
	_, err := db.Exec(`INSERT INTO commitments(id,result,promised_boundary,timezone,state,risk,acknowledgment_status,created_at,updated_at,revision)
		VALUES(?,?,?,'UTC','active','unknown','unconfirmed',1,1,1)`, id, id, boundary)
	require.NoError(t, err)
}

func TestForecastCountsAcceptedDatedAndTimedEffortOnce(t *testing.T) {
	ctx, db, forecaster, calendarService := setupForecast(t)
	const day = "2026-12-04"
	seedForecastWork(t, db, "draft", 420)
	// Capacity follows the day's hours (D2): eight hours, less the 90 planned
	// minutes and the default one-hour reserve, leave 330 free.
	_, err := db.Exec(`INSERT INTO actor_availability_rules VALUES('test-owner','friday',5,540,1020,'UTC','','',0,1)`)
	require.NoError(t, err)
	assigned, err := calendarService.Create(ctx, calendar.CreateInput{WorkItemID: "draft", LocalDate: day, Dated: true, DurationMinutes: 90, IdempotencyKey: "dated"})
	require.NoError(t, err)
	before, err := forecaster.Get(ctx, day, "UTC", 1)
	require.NoError(t, err)
	require.EqualValues(t, 420, before.KnownWorkMinutes)
	require.EqualValues(t, 90, before.CoveredWorkMinutes)
	require.EqualValues(t, 330, before.UnassignedWorkMinutes)
	require.EqualValues(t, 330, before.AvailableMinutes)
	require.Equal(t, day, before.CentralFinish)
	_, err = calendarService.ChangeAllocation(ctx, calendar.ChangeAllocationInput{AllocationID: assigned.ID, ExpectedRevision: assigned.Revision, IdempotencyKey: "split",
		Split: &calendar.AllocationSplit{LocalDate: day, StartMinutes: 600, DurationMinutes: 30, SetupMinutes: 5}})
	require.NoError(t, err)
	after, err := forecaster.Get(ctx, day, "UTC", 1)
	require.NoError(t, err)
	require.EqualValues(t, 420, after.KnownWorkMinutes)
	require.EqualValues(t, 90, after.CoveredWorkMinutes)
	require.EqualValues(t, 330, after.UnassignedWorkMinutes)
	require.EqualValues(t, 325, after.AvailableMinutes)
	require.Empty(t, after.CentralFinish)
	require.Equal(t, StateBeyondHorizon, after.ResultState)
	require.Contains(t, after.ChangeExplanation, "Free capacity changed from 330 to 325 minutes.")
	require.NotContains(t, after.ChangeExplanation, "Known remaining effort changed")
	replay, err := forecaster.Get(ctx, day, "UTC", 1)
	require.NoError(t, err)
	require.Equal(t, after.SnapshotID, replay.SnapshotID)
	require.Equal(t, before.SnapshotID, replay.PreviousSnapshotID)
	require.Equal(t, after.ChangeExplanation, replay.ChangeExplanation)
}

// [REQ:PLAN-P1-003]
func TestForecastFridayEffortRevisionMovesSharedFinishToMondayAndPreservesPromise(t *testing.T) {
	ctx, db, svc, _ := setupForecast(t)
	const friday = "2026-12-04"
	const monday = "2026-12-07"
	seedForecastWork(t, db, "brief", 60)
	seedForecastCommitment(t, db, "promise", friday)
	_, err := db.Exec(`INSERT INTO actor_planning_profiles(owner_subject,id,timezone,week_start,daily_capacity_minutes,reserve_minutes,focus_session_minutes,revision,updated_at) VALUES('test-owner','default','UTC','monday',60,0,45,1,1);
		INSERT INTO actor_availability_rules VALUES('test-owner','friday',5,540,600,'UTC','','',0,1),
		('test-owner','monday',1,540,600,'UTC','','',0,1)`)
	require.NoError(t, err)
	before, err := svc.Get(ctx, friday, "UTC", 4)
	require.NoError(t, err)
	require.Equal(t, friday, before.CentralFinish)
	_, err = db.Exec(`UPDATE work_items SET remaining_minutes=120 WHERE id='brief'`)
	require.NoError(t, err)
	after, err := svc.Get(ctx, friday, "UTC", 4)
	require.NoError(t, err)
	require.Equal(t, monday, after.CentralFinish)
	require.Contains(t, after.ChangeExplanation, "Known remaining effort changed from 60 to 120 minutes.")
	require.NotContains(t, after.ChangeExplanation, "Free capacity changed")
	require.Equal(t, friday, after.CommitmentOutlooks[0].PromisedBoundary)
	require.Equal(t, "at_risk", after.CommitmentOutlooks[0].RiskState)
}

// [REQ:PLAN-P1-004]
func TestForecastWhatIfRunsFiveDraftsWithoutAuthoritativeWrites(t *testing.T) {
	ctx, db, svc, _ := setupForecast(t)
	const day = "2026-12-04"
	seedForecastWork(t, db, "first", 240)
	seedForecastWork(t, db, "second", 240)
	seedForecastCommitment(t, db, "promise", day)
	// Capacity follows the day's hours (D2): four hours with no reserve.
	_, err := db.Exec(`INSERT INTO actor_planning_profiles(owner_subject,id,timezone,week_start,daily_capacity_minutes,reserve_minutes,focus_session_minutes,revision,updated_at) VALUES('test-owner','default','UTC','monday',240,0,45,1,1);
		INSERT INTO actor_availability_rules VALUES('test-owner','friday',5,540,780,'UTC','','',0,1)`)
	require.NoError(t, err)
	base, err := svc.Get(ctx, day, "UTC", 1)
	require.NoError(t, err)
	require.EqualValues(t, 480, base.UnassignedWorkMinutes)
	require.EqualValues(t, 240, base.AvailableMinutes)
	require.Equal(t, StateBeyondHorizon, base.ResultState)
	// A read-only connection is an independent guard on every draft route.
	_, err = db.Exec(`PRAGMA query_only=ON`)
	require.NoError(t, err)

	task := int64(30)
	for _, check := range []struct {
		name    string
		input   WhatIf
		inspect func(*testing.T, Forecast)
	}{
		{"add work", WhatIf{AddWorkMinutes: &task}, func(t *testing.T, f Forecast) { require.EqualValues(t, 510, f.KnownWorkMinutes) }},
		{"reduce effort", WhatIf{RemainingEffort: &EffortDraft{WorkItemID: "second", RemainingMinutes: 0}}, func(t *testing.T, f Forecast) {
			require.Equal(t, day, f.CentralFinish)
			require.EqualValues(t, 240, f.KnownWorkMinutes)
		}},
		{"move target", WhatIf{Target: &TargetDraft{CommitmentID: "promise", Boundary: "2026-12-07"}}, func(t *testing.T, f Forecast) {
			require.Equal(t, day, f.CommitmentOutlooks[0].PromisedBoundary)
			require.Equal(t, "2026-12-07", f.CommitmentOutlooks[0].ScenarioBoundary)
		}},
		{"protect day", WhatIf{Availability: &AvailabilityDraft{Date: day, Protected: true}}, func(t *testing.T, f Forecast) { require.Zero(t, f.AvailableMinutes) }},
		{"change hours", WhatIf{Availability: &AvailabilityDraft{Date: day, StartMinute: 540, EndMinute: 1020}}, func(t *testing.T, f Forecast) {
			require.EqualValues(t, 480, f.AvailableMinutes)
			require.Equal(t, day, f.CentralFinish)
		}},
	} {
		t.Run(check.name, func(t *testing.T) {
			preview, err := svc.Preview(ctx, day, "UTC", 1, check.input)
			require.NoError(t, err)
			require.Equal(t, base.InputFingerprint, preview.Baseline.InputFingerprint)
			require.NotEqual(t, base.InputFingerprint, preview.Scenario.InputFingerprint)
			require.Empty(t, preview.Scenario.SnapshotID)
			check.inspect(t, preview.Scenario)
		})
	}
	shared, err := svc.Preview(ctx, day, "UTC", 1, WhatIf{RemainingEffort: &EffortDraft{WorkItemID: "first", RemainingMinutes: 0}})
	require.NoError(t, err)
	require.Len(t, shared.WorkImpacts, 2)
	affected := shared.WorkImpacts[1]
	require.Equal(t, "second", affected.Scenario.WorkItemID)
	require.Empty(t, affected.Baseline.Finish)
	require.EqualValues(t, 240, affected.Baseline.UnplacedMinutes)
	require.Equal(t, day, affected.Scenario.Finish)
	require.Zero(t, affected.Scenario.UnplacedMinutes)

	history, err := svc.List(ctx, 10)
	require.NoError(t, err)
	require.Len(t, history, 1)
	var remaining int
	err = db.QueryRow(`SELECT remaining_minutes FROM work_items WHERE id='second'`).Scan(&remaining)
	require.NoError(t, err)
	require.Equal(t, 240, remaining)
}

// [REQ:PLAN-P0-004] Incomplete effort or provider coverage cannot yield an unqualified fit claim.
func TestForecastStaleCalendarAndUnknownWorkPreventFalseConfidence(t *testing.T) {
	ctx, db, svc, _ := setupForecast(t)
	const day = "2026-12-04"
	seedForecastWork(t, db, "known", 60)
	seedForecastWork(t, db, "uncertain", 0)
	_, err := db.Exec(`INSERT INTO provider_connections(id,provider,source_kind,display_name,status,read_only,last_sync_at)
		VALUES('calendar','google','provider','Test','stale',1,'2026-12-01T10:00:00Z')`)
	require.NoError(t, err)
	outlook, err := svc.Get(ctx, day, "UTC", 1)
	require.NoError(t, err)
	require.Equal(t, FreshnessStale, outlook.Freshness)
	require.Equal(t, RiskUnknown, outlook.RiskState)
	require.EqualValues(t, 1, outlook.UnresolvedWorkCount)
	require.True(t, strings.Contains(outlook.Explanation, "stale"))
}

func TestForecastDoesNotInferActualProgressFromElapsedSlots(t *testing.T) {
	ctx, db, svc, calendarService := setupForecast(t)
	const day = "2026-12-03"
	seedForecastWork(t, db, "open", 90)
	_, err := calendarService.Create(ctx, calendar.CreateInput{WorkItemID: "open", LocalDate: day, StartMinutes: 435, DurationMinutes: 90})
	require.NoError(t, err)
	outlook, err := svc.Get(ctx, day, "UTC", 1)
	require.NoError(t, err)
	require.EqualValues(t, 90, outlook.KnownWorkMinutes)
	require.EqualValues(t, 45, outlook.CoveredWorkMinutes)
	require.EqualValues(t, 45, outlook.UnassignedWorkMinutes)
}

func TestForecastKeepsAcceptedWorkBeyondHorizon(t *testing.T) {
	ctx, db, svc, calendarService := setupForecast(t)
	seedForecastWork(t, db, "reserved", 60)
	_, err := calendarService.Create(ctx, calendar.CreateInput{WorkItemID: "reserved", LocalDate: "2026-12-06", Dated: true, DurationMinutes: 60})
	require.NoError(t, err)
	outlook, err := svc.Get(ctx, "2026-12-04", "UTC", 1)
	require.NoError(t, err)
	require.Equal(t, StateBeyondHorizon, outlook.ResultState)
	require.Empty(t, outlook.CentralFinish)
	require.Zero(t, outlook.UnassignedWorkMinutes)
	require.Contains(t, outlook.Explanation, "60 minutes of remaining work have accepted reservations after this horizon")
}

func TestForecastAndCalendarHonorWorkPrerequisiteRelease(t *testing.T) {
	ctx, db, forecaster, calendarService := setupForecast(t)
	const friday = "2026-12-04"
	const saturday = "2026-12-05"
	const sunday = "2026-12-06"
	// The owner works every day around the clock, so the weekend can carry the
	// released work. Saved hours replace the default Monday-Friday week.
	for weekday := 1; weekday <= 7; weekday++ {
		_, err := db.Exec(`INSERT INTO actor_availability_rules(owner_subject,id,weekday,start_minute,end_minute,timezone,effective_start_date,effective_end_date,priority,revision)
			VALUES('test-owner',?,?,0,1440,'UTC','','',0,1)`, fmt.Sprintf("day-%d", weekday), weekday)
		require.NoError(t, err)
	}
	_, err := db.Exec(`INSERT INTO actor_weekly_hours_state(owner_subject,id,set_at) VALUES('test-owner','default',1)`)
	require.NoError(t, err)
	seedForecastWork(t, db, "first", 60)
	seedForecastWork(t, db, "second", 30)
	preview, err := calendarService.Preview(ctx, calendar.PreviewInput{WorkItemID: "first", LocalDate: friday, StartMinutes: 540, DurationMinutes: 60})
	require.NoError(t, err)
	require.Equal(t, "feasible", preview.State)
	commands := work.NewDependencyCommands(db)
	first, err := commands.Set(ctx, workdeps.Edit{WorkItemID: "first", ExpectedRevision: 1, IdempotencyKey: "passive", Edges: []workdeps.Edge{{WaitLabel: "Vendor response"}}})
	require.NoError(t, err)
	_, err = commands.Set(ctx, workdeps.Edit{WorkItemID: "second", ExpectedRevision: 1, IdempotencyKey: "second", Edges: []workdeps.Edge{{PredecessorID: "first", LagMinutes: 30}}})
	require.NoError(t, err)
	_, err = calendarService.ApplyProposal(ctx, calendar.ApplyProposalInput{ProposalID: preview.ID, ExpectedRevision: preview.BaseRevision, IdempotencyKey: "stale"})
	require.ErrorAs(t, err, new(calendar.ErrScheduleRevisionConflict))
	preview, err = calendarService.Preview(ctx, calendar.PreviewInput{WorkItemID: "first", LocalDate: friday, StartMinutes: 540, DurationMinutes: 60})
	require.NoError(t, err)
	require.Equal(t, "blocked", preview.State)
	require.Contains(t, preview.Reason, "Vendor response")
	_, err = calendarService.Create(ctx, calendar.CreateInput{WorkItemID: "second", LocalDate: friday, StartMinutes: 600, DurationMinutes: 30})
	require.ErrorAs(t, err, new(calendar.ErrPlacementDependency))
	out, err := forecaster.Get(ctx, friday, "UTC", 4)
	require.NoError(t, err)
	require.Equal(t, StateBlockedRelease, out.ResultState)
	require.EqualValues(t, 2, out.BlockedWorkCount)
	require.EqualValues(t, 90, out.KnownWorkMinutes)
	require.Empty(t, out.CentralFinish)

	_, err = commands.Set(ctx, workdeps.Edit{WorkItemID: "first", ExpectedRevision: first.Revision, IdempotencyKey: "known", Edges: []workdeps.Edge{{
		WaitLabel: "Vendor response", Earliest: "2026-12-04T09:00:00Z", Latest: "2026-12-04T10:15:00Z",
	}}})
	require.NoError(t, err)
	preview, err = calendarService.Preview(ctx, calendar.PreviewInput{WorkItemID: "first", LocalDate: friday, StartMinutes: 540, DurationMinutes: 60})
	require.NoError(t, err)
	require.Equal(t, "feasible", preview.State)
	require.EqualValues(t, 615, preview.StartMinutes)
	after, err := forecaster.Get(ctx, friday, "UTC", 4)
	require.NoError(t, err)
	require.Zero(t, after.BlockedWorkCount)
	require.Equal(t, saturday, after.workOutlooks[0].Finish)
	// A simulated finish is at the day boundary. Thirty minutes' lag
	// makes the next full day Monday.
	require.Equal(t, "2026-12-07", after.CentralFinish)

	_, err = db.Exec(`UPDATE work_items SET status='complete',completed_at='2026-12-06T10:45:00Z',remaining_minutes=0 WHERE id='first'`)
	require.NoError(t, err)
	preview, err = calendarService.Preview(ctx, calendar.PreviewInput{WorkItemID: "second", LocalDate: sunday, StartMinutes: 660, DurationMinutes: 30})
	require.NoError(t, err)
	require.Equal(t, "feasible", preview.State)
	require.EqualValues(t, 675, preview.StartMinutes)
}
