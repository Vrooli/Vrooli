package goals

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/schedule"
)

// Wednesday 16 September 2026; weeks start on Monday.
var outlookToday = time.Date(2026, 9, 16, 10, 0, 0, 0, time.UTC)

func hoursInput() OutlookInput {
	return OutlookInput{
		Goal:        Goal{ID: "g", Status: StatusActive, ProgressMethod: ProgressHours, PaceMinutesPerWeek: 300, TargetDate: "2026-10-10"},
		CreatedDate: "2026-09-01", Today: outlookToday, WeekStart: time.Monday,
		Work: []LinkedWork{
			{ID: "a", Title: "Outline", Status: "open", CreatedDate: "2026-09-01", OriginalEstimate: 600, Estimate: 600},
			{ID: "b", Title: "Draft", Status: "open", CreatedDate: "2026-09-01", OriginalEstimate: 300, Estimate: 300, Actual: 60, ActualSinceEstimate: 60},
			{ID: "c", Title: "Research", Status: "complete", CreatedDate: "2026-09-01", CompletedDate: "2026-09-15", OriginalEstimate: 120, Actual: 120},
		},
		WeeklyMinutes: map[string]int64{"2026-09-07": 300, "2026-09-14": 180},
	}
}

func TestHoursOutlookLandsAtRemainingWorkOverPace(t *testing.T) {
	got := BuildOutlook(hoursInput())
	require.Equal(t, BasisHours, got.Basis)
	require.EqualValues(t, 840, got.RemainingMinutes)
	require.Equal(t, 2.8, got.WeeksRemaining)
	require.Equal(t, "2026-10-06", got.LikelyFinish) // ceil(19.6) days
	require.Equal(t, "2026-10-13", got.CautiousFinish)
	require.Equal(t, OutlookOnTrack, got.State)
	require.EqualValues(t, 4, got.DaysEarly)
	require.True(t, got.CautiousAfterTarget)
	require.EqualValues(t, 180, got.WeekMinutes)
	require.EqualValues(t, 1, got.WeekFinishedCount)
	require.Empty(t, got.Moves, "list reads carry no moves")
}

func TestReEstimateCountsOnlyLaterActualsAgainstTimeLeft(t *testing.T) {
	in := hoursInput()
	// Re-estimated to 300 left after 200 minutes of work; 60 more since.
	in.Work[1] = LinkedWork{ID: "b", Title: "Draft", Status: "open", OriginalEstimate: 300, Estimate: 300, Actual: 260, ActualSinceEstimate: 60}
	require.EqualValues(t, 600+240, BuildOutlook(in).RemainingMinutes)
}

func TestPacePreviewChangesTheLandingWithoutTheStoredPace(t *testing.T) {
	in := hoursInput()
	slower := int64(150)
	in.PaceOverride = &slower
	got := BuildOutlook(in)
	require.EqualValues(t, 150, got.PaceMinutesPerWeek)
	require.Equal(t, "2026-10-26", got.LikelyFinish)
	require.Equal(t, OutlookAtRisk, got.State)
	require.EqualValues(t, -16, got.DaysEarly)
	require.EqualValues(t, 300, in.Goal.PaceMinutesPerWeek)
}

func TestCautiousShareUsesLowerQuartileOfCompletedWeeks(t *testing.T) {
	in := hoursInput()
	in.CreatedDate = "2026-08-01"
	in.WeeklyMinutes = map[string]int64{"2026-08-03": 300, "2026-08-10": 150, "2026-08-17": 300, "2026-08-24": 300, "2026-08-31": 240, "2026-09-07": 300}
	got := BuildOutlook(in)
	require.EqualValues(t, 8000, got.CautiousPaceBasisPoints)
	require.Equal(t, "2026-10-11", got.CautiousFinish) // ceil(19.6 / 0.8) days
}

func TestOutlookMovesExplainTheLandingFromTheFirstForecast(t *testing.T) {
	in := hoursInput()
	in.WithMoves = true
	in.Work = append(in.Work, LinkedWork{ID: "d", Title: "Index", Status: "open", CreatedDate: "2026-09-10", OriginalEstimate: 150, Estimate: 150})
	in.TargetChanges = []TargetDateHistory{{PreviousTargetDate: "2026-10-01", TargetDate: "2026-10-10", ChangedAt: "2026-09-12T09:00:00Z"}}
	got := BuildOutlook(in)
	require.Equal(t, "2026-10-10", got.LikelyFinish) // ceil(990/300 weeks) = 24 days
	require.Len(t, got.Moves, 3)
	target, scope, started := got.Moves[0], got.Moves[1], got.Moves[2]
	require.Equal(t, "target_moved", target.Reason)
	require.Equal(t, "2026-10-10", target.TargetDate)
	require.Equal(t, OutlookMove{LocalDate: "2026-09-10", Reason: "scope_added", Subject: "Index", Minutes: 150, ShiftDays: 3.5,
		PreviousFinish: "2026-10-06", Finish: "2026-10-10"}, scope)
	require.Equal(t, OutlookMove{LocalDate: "2026-09-01", Reason: "started", Finish: "2026-10-06"}, started)
}

func TestFinishedAndUnplannedGoalsHaveNoLanding(t *testing.T) {
	in := hoursInput()
	in.Goal.Status, in.Goal.CompletedDate = StatusComplete, "2026-09-15"
	got := BuildOutlook(in)
	require.Equal(t, OutlookFinished, got.State)
	require.Equal(t, "2026-09-15", got.LikelyFinish)

	in = hoursInput()
	in.Goal.PaceMinutesPerWeek = 0
	require.Equal(t, OutlookUnknown, BuildOutlook(in).State, "no pace, no landing")
}

func TestHoursProgressCountsEffectiveTimeOnLinkedWork(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	db.SetMaxOpenConns(1)
	_, err = db.Exec(plannerSchema(t))
	require.NoError(t, err)
	for _, statement := range []string{
		`INSERT INTO goals (id,title,status,progress_method,created_at,updated_at,revision) VALUES ('g','Write the book','active','hours',1,1,1)`,
		`INSERT INTO goal_owners (goal_id,owner_subject) VALUES ('g','owner-a')`,
		`INSERT INTO goal_plans (goal_id,pace_minutes_per_week,color_token) VALUES ('g',300,'goal-teal')`,
		`INSERT INTO work_items (id,title,status,original_estimate_minutes,remaining_minutes,goal_id,created_at,updated_at) VALUES
		  ('a','Outline','complete',120,0,'g','x','x'),('b','Draft','open',480,480,'g','x','x'),
		  ('c','Dropped','cancelled',600,600,'g','x','x'),('d','Elsewhere','open',60,60,'','x','x')`,
		`INSERT INTO focus_sessions (id,mode,state,active_seconds,started_at,work_item_id) VALUES ('s','open','ended',5400,1,'a')`,
		`INSERT INTO manual_actuals (id,title,certainty,created_at,reported_minutes,local_date,work_item_id) VALUES
		  ('m1','Draft','user_reported_approximate',1,60,'2026-09-15','b'),('m2','Dropped','user_reported_approximate',1,45,'2026-09-15','c'),
		  ('m3','Elsewhere','user_reported_approximate',1,30,'2026-09-15','d')`,
	} {
		_, err := db.Exec(statement)
		require.NoError(t, err)
	}
	goals, err := NewSQLiteRepository(db, schedule.NewFake(outlookToday)).List(goalTestContext("owner-a"))
	require.NoError(t, err)
	require.Len(t, goals, 1)
	g := goals[0]
	require.EqualValues(t, 150, g.DoneMinutes)
	require.EqualValues(t, 600, g.TotalMinutes)
	require.EqualValues(t, 2500, g.ProgressBasisPoints)
	require.EqualValues(t, 300, g.PaceMinutesPerWeek)
	require.Equal(t, "goal-teal", g.ColorToken)
}

func TestOutlookStoreSubtractsOnlyActualsAfterTheLastReEstimate(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	db.SetMaxOpenConns(1)
	_, err = db.Exec(plannerSchema(t))
	require.NoError(t, err)
	reestimated := time.Unix(2000, 0).UTC().Format(time.RFC3339Nano)
	for _, statement := range []string{
		`INSERT INTO goals (id,title,status,progress_method,created_at,updated_at,revision) VALUES ('g','Write','active','hours',1,1,1)`,
		`INSERT INTO goal_owners (goal_id,owner_subject) VALUES ('g','owner-a')`,
		`INSERT INTO goal_plans (goal_id,pace_minutes_per_week) VALUES ('g',300)`,
		`INSERT INTO work_items (id,title,status,original_estimate_minutes,remaining_minutes,goal_id,created_at,updated_at) VALUES ('a','Draft','open',600,300,'g','x','x')`,
		`INSERT INTO work_item_estimation_changes (id,work_item_id,previous_minutes,new_minutes,reason_code,changed_at) VALUES ('e','a',600,300,'','` + reestimated + `')`,
		`INSERT INTO manual_actuals (id,title,certainty,created_at,reported_minutes,local_date,work_item_id) VALUES
		  ('before','Draft','user_reported_approximate',1000,120,'2026-09-14','a'),('after','Draft','user_reported_approximate',3000,30,'2026-09-15','a')`,
	} {
		_, err := db.Exec(statement)
		require.NoError(t, err)
	}
	calendar := func(context.Context) (*time.Location, time.Weekday, error) { return time.UTC, time.Monday, nil }
	got, err := NewOutlooks(db, schedule.NewFake(outlookToday), calendar).Get(goalTestContext("owner-a"), "g", nil)
	require.NoError(t, err)
	require.EqualValues(t, 270, got.RemainingMinutes)
}

// List and the pace preview read "today" from the one clock in the planning
// zone, so on either side of local midnight they agree on the as-of day.
func TestOutlookListAndPacePreviewShareTheWorkspaceToday(t *testing.T) {
	for _, tc := range []struct {
		zone string
		now  time.Time
		want string
	}{
		{"America/Los_Angeles", time.Date(2026, 9, 17, 6, 59, 0, 0, time.UTC), "2026-09-16"},
		{"America/Los_Angeles", time.Date(2026, 9, 17, 7, 0, 0, 0, time.UTC), "2026-09-17"},
		{"Pacific/Auckland", time.Date(2026, 9, 16, 11, 59, 0, 0, time.UTC), "2026-09-16"},
		{"Pacific/Auckland", time.Date(2026, 9, 16, 12, 0, 0, 0, time.UTC), "2026-09-17"},
	} {
		db, err := sql.Open("sqlite", ":memory:")
		require.NoError(t, err)
		t.Cleanup(func() { _ = db.Close() })
		db.SetMaxOpenConns(1)
		_, err = db.Exec(plannerSchema(t))
		require.NoError(t, err)
		for _, statement := range []string{
			`INSERT INTO goals (id,title,status,progress_method,created_at,updated_at,revision) VALUES ('g','Write','active','hours',1,1,1)`,
			`INSERT INTO goal_owners (goal_id,owner_subject) VALUES ('g','owner-a')`,
			`INSERT INTO goal_plans (goal_id,pace_minutes_per_week) VALUES ('g',300)`,
			`INSERT INTO work_items (id,title,status,original_estimate_minutes,remaining_minutes,goal_id,created_at,updated_at) VALUES ('a','Draft','open',600,600,'g','x','x')`,
			`INSERT INTO actor_planning_profiles (owner_subject,id,timezone,week_start,daily_capacity_minutes,reserve_minutes,focus_session_minutes,revision,updated_at)
			  VALUES ('owner-a','default','` + tc.zone + `','monday',480,0,50,1,1)`,
		} {
			_, err := db.Exec(statement)
			require.NoError(t, err)
		}
		outlooks := NewOutlooks(db, schedule.NewFake(tc.now), PlanningCalendar(db))
		list, err := outlooks.List(goalTestContext("owner-a"))
		require.NoError(t, err)
		pace := int64(600)
		preview, err := outlooks.Get(goalTestContext("owner-a"), "g", &pace)
		require.NoError(t, err)
		require.Equal(t, tc.want, list[0].AsOfLocalDate, "%s at %s", tc.zone, tc.now)
		require.Equal(t, tc.want, preview.AsOfLocalDate, "%s at %s", tc.zone, tc.now)
	}
}
