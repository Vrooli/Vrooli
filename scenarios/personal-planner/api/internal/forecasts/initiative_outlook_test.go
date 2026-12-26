package forecasts

import (
	"context"
	"database/sql"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/schedule"

	"personal-planner/internal/calendar"
	"personal-planner/internal/goals"
)

func linkForecastGoal(t *testing.T, ctx context.Context, db *sql.DB, title, target, work string) goals.Goal {
	t.Helper()
	goalService := goals.NewService(goals.NewSQLiteRepository(db, schedule.System()))
	goal, err := goalService.Create(ctx, goals.CreateInput{Title: title, ProgressMethod: goals.ProgressMilestones, TargetBasisPoints: 10000, TargetDate: target})
	require.NoError(t, err)
	_, err = goalService.CreateMilestone(ctx, goals.CreateMilestoneInput{
		GoalID: goal.ID, Title: "Verified output", DueDate: target, LinkedWorkItemID: work,
	})
	require.NoError(t, err)
	return goal
}

// [REQ:PLAN-P1-003]
func TestF06CompetingInitiativesSwapFourSharedHoursWithoutAcceptedOccupancy(t *testing.T) {
	ctx, db, svc, calendarService := setupForecast(t)
	const tuesday = "2026-12-08"
	const wednesday = "2026-12-09"
	seedForecastWork(t, db, "a-work", 240)
	seedForecastWork(t, db, "b-work", 240)
	alpha := linkForecastGoal(t, ctx, db, "Alpha launch", tuesday, "a-work")
	bravo := linkForecastGoal(t, ctx, db, "Bravo launch", tuesday, "b-work")
	_, err := db.Exec(`INSERT INTO actor_planning_profiles(owner_subject,id,timezone,week_start,daily_capacity_minutes,reserve_minutes,focus_session_minutes,revision,updated_at) VALUES('test-owner','default','UTC','monday',240,0,45,1,1);
		INSERT INTO actor_availability_rules VALUES('test-owner','tuesday',2,540,780,'UTC','','',0,1)`)
	require.NoError(t, err)

	forecast, err := svc.Get(ctx, tuesday, "UTC", 2)
	require.NoError(t, err)
	require.EqualValues(t, 480, forecast.KnownWorkMinutes)
	require.EqualValues(t, 240, forecast.AvailableMinutes)
	require.EqualValues(t, 240, forecast.UnplacedWorkMinutes)
	require.Contains(t, forecast.Explanation, "240 known minutes could not fit")
	require.Empty(t, forecast.CentralFinish)
	require.Zero(t, forecast.CoveredWorkMinutes)

	_, err = db.Exec(`PRAGMA query_only=ON`)
	require.NoError(t, err)
	comparison, err := svc.Preview(ctx, tuesday, "UTC", 2, WhatIf{PrioritizeInitiative: &bravo.ID})
	require.NoError(t, err)
	require.Equal(t, forecast.InitiativeOutlooks, comparison.Baseline.InitiativeOutlooks)
	require.Equal(t, forecast.InputFingerprint, comparison.Baseline.InputFingerprint)
	require.NotEqual(t, forecast.InputFingerprint, comparison.Scenario.InputFingerprint)
	require.EqualValues(t, 480, comparison.Scenario.KnownWorkMinutes)
	require.EqualValues(t, 240, comparison.Scenario.UnplacedWorkMinutes)
	require.EqualValues(t, 240, comparison.Scenario.AvailableMinutes)
	require.Zero(t, comparison.Scenario.CoveredWorkMinutes)
	require.Empty(t, comparison.Scenario.CentralFinish)
	require.ElementsMatch(t, []InitiativeOutlook{
		{ID: alpha.ID, Title: alpha.Title, ThroughDate: tuesday, KnownMinutes: 240, CoveredMinutes: 240},
		{ID: bravo.ID, Title: bravo.Title, ThroughDate: tuesday, KnownMinutes: 240, ShortfallMinutes: 240},
	}, comparison.Baseline.InitiativeOutlooks)
	require.ElementsMatch(t, []InitiativeOutlook{
		{ID: alpha.ID, Title: alpha.Title, ThroughDate: tuesday, KnownMinutes: 240, ShortfallMinutes: 240},
		{ID: bravo.ID, Title: bravo.Title, ThroughDate: tuesday, KnownMinutes: 240, CoveredMinutes: 240},
	}, comparison.Scenario.InitiativeOutlooks)
	require.Len(t, comparison.WorkImpacts, 2)

	bogus := "another-workspace-initiative"
	_, err = svc.Preview(ctx, tuesday, "UTC", 2, WhatIf{PrioritizeInitiative: &bogus})
	require.ErrorAs(t, err, new(ErrInvalidInput))
	accepted, err := calendarService.ListRange(ctx, tuesday, wednesday)
	require.NoError(t, err)
	require.Empty(t, accepted.Allocations)
	history, err := svc.List(ctx, 10)
	require.NoError(t, err)
	require.Len(t, history, 1)
}

func TestInitiativeCoverageHonorsTargetAndSharedWorkCreditsOnlyOneBlock(t *testing.T) {
	ctx, db, svc, calendars := setupForecast(t)
	const earlier = "2026-12-08"
	const later = "2026-12-15"
	seedForecastWork(t, db, "shared", 60)
	seedForecastWork(t, db, "unknown", 0)
	alpha := linkForecastGoal(t, ctx, db, "Earlier goal", earlier, "shared")
	bravo := linkForecastGoal(t, ctx, db, "Later goal", later, "shared")
	secondGoalLink := goals.NewService(goals.NewSQLiteRepository(db, schedule.System()))
	_, err := secondGoalLink.CreateMilestone(ctx, goals.CreateMilestoneInput{GoalID: bravo.ID, Title: "Also verify shared output", LinkedWorkItemID: "shared"})
	require.NoError(t, err)
	_, err = secondGoalLink.CreateMilestone(ctx, goals.CreateMilestoneInput{GoalID: bravo.ID, Title: "Open follow-up", LinkedWorkItemID: "unknown"})
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO actor_planning_profiles(owner_subject,id,timezone,week_start,daily_capacity_minutes,reserve_minutes,focus_session_minutes,revision,updated_at) VALUES('test-owner','default','UTC','monday',60,0,45,1,1);
		INSERT INTO actor_availability_rules VALUES('test-owner','tue',2,540,600,'UTC','','',0,1)`)
	require.NoError(t, err)
	_, err = calendars.Create(ctx, calendar.CreateInput{WorkItemID: "shared", LocalDate: later, StartMinutes: 540, DurationMinutes: 60, IdempotencyKey: "accepted"})
	require.NoError(t, err)
	forecast, err := svc.Get(ctx, earlier, "UTC", 8)
	require.NoError(t, err)
	require.EqualValues(t, 60, forecast.CoveredWorkMinutes)
	require.EqualValues(t, 60, forecast.KnownWorkMinutes)
	require.Zero(t, forecast.UnplacedWorkMinutes)
	require.ElementsMatch(t, []InitiativeOutlook{
		{ID: alpha.ID, Title: alpha.Title, ThroughDate: earlier, KnownMinutes: 60, ShortfallMinutes: 60},
		{ID: bravo.ID, Title: bravo.Title, ThroughDate: later, KnownMinutes: 60, CoveredMinutes: 60, UnknownWorkCount: 1},
	}, forecast.InitiativeOutlooks)
	comparison, err := svc.Preview(ctx, earlier, "UTC", 8, WhatIf{PrioritizeInitiative: &alpha.ID})
	require.NoError(t, err)
	require.Equal(t, forecast.InitiativeOutlooks, comparison.Scenario.InitiativeOutlooks)
	require.Empty(t, comparison.WorkImpacts)

	// The subject filter applies even when another caller has access to this
	// DB in a test or recipient path.
	links, err := goals.ReadForecastLinks(ctx, db, "different-owner")
	require.NoError(t, err)
	require.Empty(t, links)
}
