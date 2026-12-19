package review

import (
	"context"
	"database/sql"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/api-core/schedule"
	_ "modernc.org/sqlite"
)

func TestDailySeparatesRecordedActivityFromUnknownCoverage(t *testing.T) {
	db := openPlannerDB(t)
	for _, statement := range []string{
		`INSERT INTO focus_sessions(id,mode,state,active_seconds, started_at) VALUES ('session','open','ended',1500, 1789808400)`,
		activeGoalSQL,
		`INSERT INTO calendar_allocations(id, local_date, duration_minutes, state) VALUES ('c', '2026-09-19', 45, 'accepted')`,
		`INSERT INTO manual_actuals(id,title,certainty,created_at,reported_minutes, local_date) VALUES ('actual','Actual','user_reported_approximate',1,10, '2026-09-19')`,
	} {
		if _, err := db.Exec(statement); err != nil {
			t.Fatal(err)
		}
	}
	clock := schedule.NewFake(time.Unix(1789822800, 0).UTC())
	got, err := NewService(db, clock).Daily(context.Background(), "2026-09-19")
	if err != nil {
		t.Fatal(err)
	}
	if got.RecordedActiveMinutes != 35 || got.FocusSessionCount != 1 || got.ActiveGoalCount != 1 || got.PlannedMinutes != 45 || got.UnrecordedMinutes != 0 {
		t.Fatalf("unexpected summary: %#v", got)
	}
	if got.CoverageNote == "" {
		t.Fatal("expected coverage note")
	}
}

// [REQ:PLAN-P1-006]
func TestWeeklyAggregatesSevenDailySummariesWithoutCompletionClaim(t *testing.T) {
	db := openPlannerDB(t)
	for _, statement := range []string{
		`INSERT INTO focus_sessions(id,mode,state,active_seconds, started_at) VALUES ('session','open','ended',3600, 1789473600)`,
		`INSERT INTO manual_actuals(id,title,certainty,created_at,reported_minutes, local_date) VALUES ('actual','Actual','user_reported_approximate',1,15, '2026-09-17')`,
		`INSERT INTO calendar_allocations(id, local_date, duration_minutes, state) VALUES ('c1', '2026-09-15', 120, 'accepted')`,
		`INSERT INTO calendar_allocations(id, local_date, duration_minutes, state) VALUES ('c2', '2026-09-17', 30, 'accepted')`,
		activeGoalSQL,
	} {
		if _, err := db.Exec(statement); err != nil {
			t.Fatal(err)
		}
	}

	got, err := NewService(db, schedule.NewFake(time.Date(2026, 9, 19, 12, 0, 0, 0, time.UTC))).Weekly(context.Background(), "2026-09-14")
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Days) != 7 || got.PlannedMinutes != 150 || got.RecordedActiveMinutes != 75 || got.FocusSessionCount != 1 || got.ActiveGoalCount != 1 {
		t.Fatalf("unexpected weekly summary: %#v", got)
	}
	if got.Days[1].PlannedMinutes != 120 || got.Days[3].PlannedMinutes != 30 || got.CoverageNote == "" {
		t.Fatalf("unexpected daily breakdown: %#v", got.Days)
	}
	// Monday to Saturday have elapsed: 60 of 120 planned minutes on the 15th
	// and 15 of 30 on the 17th; Sunday is still ahead.
	if got.FocusMinutes != 60 || got.LoggedMinutes != 15 || got.PlanDoneBasisPoints != 5000 || got.OverPlanDayCount != 0 ||
		got.AverageRecordedMinutesPerDay != 12 || got.Days[6].DayState != "future" {
		t.Fatalf("unexpected weekly aggregates: %#v", got)
	}
}

func TestReflectionIsOptionalAndDurable(t *testing.T) {
	db, err := sql.Open("sqlite", "file:review-reflection-test?mode=memory&cache=shared")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`CREATE TABLE review_reflections (local_date TEXT PRIMARY KEY, text TEXT NOT NULL, updated_at TEXT NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	clock := schedule.NewFake(time.Date(2026, 9, 19, 12, 0, 0, 0, time.UTC))
	service := NewService(db, clock)
	empty, err := service.Reflection(context.Background(), "2026-09-19")
	if err != nil || empty.Text != "" {
		t.Fatalf("expected empty optional reflection, got %#v, %v", empty, err)
	}
	saved, err := service.SaveReflection(context.Background(), "2026-09-19", "Protect the first hour.")
	if err != nil || saved.Text == "" {
		t.Fatalf("save reflection: %#v, %v", saved, err)
	}
	loaded, err := service.Reflection(context.Background(), "2026-09-19")
	if err != nil || loaded.Text != saved.Text {
		t.Fatalf("load reflection: %#v, %v", loaded, err)
	}
	if _, err := service.SaveReflection(context.Background(), "2026-09-19", "   "); err == nil {
		t.Fatal("expected blank reflection rejection")
	}
}

const activeGoalSQL = `INSERT INTO goals(id,title,status,progress_method,created_at,updated_at,revision) VALUES ('g','Goal','active','manual',1,1,1)`

func TestLegacyWinsFoldIntoReflectionsWithoutLosingText(t *testing.T) {
	db := openPlannerDB(t)
	for _, statement := range []string{
		`INSERT INTO review_reflections(local_date,text,updated_at) VALUES ('2026-09-18','Slow start.','a'),('2026-09-19','Protected the first hour.','a')`,
		`INSERT INTO review_wins(local_date,text,updated_at) VALUES ('2026-09-17','Shipped it.','w'),('2026-09-18','Closed the loop.','w'),('2026-09-19','Protected the first hour.','w'),('2026-09-20','   ','w')`,
		Schema(),
		Schema(),
	} {
		if _, err := db.Exec(statement); err != nil {
			t.Fatal(err)
		}
	}
	want := map[string]string{"2026-09-17": "Shipped it.", "2026-09-18": "Closed the loop.\n\nSlow start.", "2026-09-19": "Protected the first hour."}
	rows, err := db.Query(`SELECT local_date,text FROM review_reflections ORDER BY local_date`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	got := map[string]string{}
	for rows.Next() {
		var day, text string
		if err := rows.Scan(&day, &text); err != nil {
			t.Fatal(err)
		}
		got[day] = text
	}
	if len(got) != len(want) {
		t.Fatalf("reflections = %#v, want %#v", got, want)
	}
	for day, text := range want {
		if got[day] != text {
			t.Fatalf("reflection %s = %q, want %q", day, got[day], text)
		}
	}
	var wins int
	if err := db.QueryRow(`SELECT COUNT(*) FROM review_wins`).Scan(&wins); err != nil || wins != 0 {
		t.Fatalf("wins left behind: %d, %v", wins, err)
	}
	// A win restored from an older backup after the merge folds in at once.
	if _, err := db.Exec(`INSERT INTO review_wins(local_date,text,updated_at) VALUES ('2026-09-17','Called Mum.','w')`); err != nil {
		t.Fatal(err)
	}
	var restored string
	if err := db.QueryRow(`SELECT text FROM review_reflections WHERE local_date='2026-09-17'`).Scan(&restored); err != nil || restored != "Called Mum.\n\nShipped it." {
		t.Fatalf("restored win = %q, %v", restored, err)
	}
}

func TestCloseDayRecordsClosureWithOptionalReflection(t *testing.T) {
	db := openPlannerDB(t)
	service := NewService(db, schedule.NewFake(time.Date(2026, 9, 19, 21, 0, 0, 0, time.UTC)))
	summary, reflection, err := service.CloseDay(context.Background(), "2026-09-19", "  Good focus morning. ")
	if err != nil {
		t.Fatal(err)
	}
	if summary.ClosedAt == "" || summary.DayState != "today" || reflection.Text != "Good focus morning." {
		t.Fatalf("closed day = %#v, reflection = %#v", summary, reflection)
	}
	summary, reflection, err = service.CloseDay(context.Background(), "2026-09-18", "")
	if err != nil || summary.ClosedAt == "" || summary.DayState != "past" || reflection.Text != "" {
		t.Fatalf("closing without a line: %#v, %#v, %v", summary, reflection, err)
	}
	if _, _, err := service.CloseDay(context.Background(), "2026-09-18", strings.Repeat("x", maxReflectionRunes+1)); err == nil {
		t.Fatal("expected an over-long reflection to be rejected")
	}
}

func TestCalibrationComparesPlannedBlocksWithLinkedActualsAndNeverWrites(t *testing.T) {
	db := openPlannerDB(t)
	for _, statement := range []string{
		`INSERT INTO work_items(id,title,kind,status,created_at,updated_at) VALUES ('w1','Draft','deep','open','x','x')`,
		`INSERT INTO calendar_allocations(id,work_item_id,local_date,duration_minutes,state) VALUES ('allocation-1','w1','2026-09-18',60,'accepted'),('allocation-2','','2026-09-19',60,'accepted'),('allocation-3','','2026-06-01',60,'accepted')`,
		// allocation-1: two actuals totalling 60 of 60 planned; allocation-2: 90 of 60; allocation-3: outside 30 days.
		`INSERT INTO manual_actuals(id,title,certainty,created_at,reported_minutes,allocation_id,local_date) VALUES
		  ('a','Actual','user_reported_approximate',1,30,'allocation-1','2026-09-18'),('b','Actual','user_reported_approximate',1,30,'allocation-1','2026-09-20'),
		  ('c','Actual','user_reported_approximate',1,90,'allocation-2','2026-09-19'),('d','Actual','user_reported_approximate',1,30,'allocation-3','2026-06-01')`,
	} {
		if _, err := db.Exec(statement); err != nil {
			t.Fatal(err)
		}
	}
	service := NewService(db, schedule.NewFake(time.Date(2026, 9, 21, 12, 0, 0, 0, time.UTC)))
	before := tableFingerprint(t, db)
	got, err := service.Calibration(context.Background(), "last_30d")
	if err != nil {
		t.Fatal(err)
	}
	if got.SampleSize != 2 || got.AvgErrorPercent != 25 || got.OverRatio != .5 || got.UnderRatio != 0 {
		t.Fatalf("unexpected calibration: %#v", got)
	}
	if want := []float64{50, 0}; !slices.Equal(got.AccuracyTrend, want) {
		t.Fatalf("trend = %v, want %v (ordered by last worked day)", got.AccuracyTrend, want)
	}
	if got.ByCategory["deep"] != 0 || got.ByCategory["other"] != 50 {
		t.Fatalf("by kind = %v", got.ByCategory)
	}
	all, err := service.Calibration(context.Background(), "")
	if err != nil || all.SampleSize != 3 || all.Period != "all_time" {
		t.Fatalf("all time = %#v, %v", all, err)
	}
	if after := tableFingerprint(t, db); after != before {
		t.Fatalf("calibration reads changed %d rows", after-before)
	}
	if _, err := service.Calibration(context.Background(), "last_week"); err == nil {
		t.Fatal("expected an unknown period to be rejected")
	}
}

func TestDailySplitsFocusFromLoggedTimeAndCountsOverPlan(t *testing.T) {
	db := openPlannerDB(t)
	for _, statement := range []string{
		`INSERT INTO focus_sessions(id,mode,state,active_seconds,started_at) VALUES ('s','open','ended',3000,1789808400)`,
		`INSERT INTO manual_actuals(id,title,certainty,created_at,reported_minutes,local_date) VALUES ('m','Actual','user_reported_approximate',1,20,'2026-09-19')`,
		`INSERT INTO calendar_allocations(id,local_date,duration_minutes,state) VALUES ('c','2026-09-19',60,'accepted')`,
	} {
		if _, err := db.Exec(statement); err != nil {
			t.Fatal(err)
		}
	}
	got, err := NewService(db, schedule.NewFake(time.Date(2026, 9, 20, 9, 0, 0, 0, time.UTC))).Daily(context.Background(), "2026-09-19")
	if err != nil {
		t.Fatal(err)
	}
	if got.FocusMinutes != 50 || got.LoggedMinutes != 20 || got.RecordedActiveMinutes != 70 || got.OverPlanMinutes != 10 || got.DayState != "past" || got.ClosedAt != "" {
		t.Fatalf("unexpected day: %#v", got)
	}
}

func TestGoalVariancesReadStoredDatesAndLabelPositiveAndNegativeDelta(t *testing.T) {
	db, err := sql.Open("sqlite", "file:review-goal-variance-test?mode=memory&cache=shared")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, statement := range []string{
		`CREATE TABLE goals (id TEXT PRIMARY KEY, target_date TEXT, completed_date TEXT)`,
		`CREATE TABLE milestones (goal_id TEXT, original_due_date TEXT, due_date TEXT, completed_date TEXT)`,
		`INSERT INTO goals VALUES ('early','2026-09-20','2026-09-18'), ('over','2026-09-20','2026-09-23'), ('legacy','',''), ('unfinished','2026-11-30','')`,
		`INSERT INTO milestones VALUES ('legacy','2026-09-20','2026-09-20','2026-09-22'), ('unfinished','2026-11-30','2026-11-30','2026-10-03'), ('unfinished','2026-11-30','2026-11-30','')`,
	} {
		if _, err := db.Exec(statement); err != nil {
			t.Fatal(err)
		}
	}
	items, err := NewService(db, schedule.NewFake(time.Date(2026, 9, 23, 12, 0, 0, 0, time.UTC))).GoalVariances(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	byID := make(map[string]GoalVariance, len(items))
	for _, item := range items {
		byID[item.GoalID] = item
	}
	if len(items) != 3 || byID["early"].Label != "2 days early" || byID["early"].DeltaDays != -2 || byID["over"].Label != "3 days over" || byID["over"].DeltaDays != 3 {
		t.Fatalf("unexpected goal variance read model: %#v", items)
	}
	if legacy := byID["legacy"]; legacy.TargetDate != "2026-09-20" || legacy.CompletedDate != "2026-09-22" || legacy.Label != "2 days over" || legacy.DeltaDays != 2 {
		t.Fatalf("legacy milestone-date fallback was not preserved: %#v", legacy)
	}
	if _, ok := byID["unfinished"]; ok {
		t.Fatalf("unfinished goal received variance from one completed milestone: %#v", byID["unfinished"])
	}
}

func TestTodaySignalsReportsOverdueWorkAndMomentum(t *testing.T) {
	db, err := sql.Open("sqlite", "file:review-today-signals-test?mode=memory&cache=shared")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, statement := range []string{
		`CREATE TABLE calendar_allocations (work_item_id TEXT, local_date TEXT, duration_minutes INTEGER, state TEXT)`,
		`CREATE TABLE work_items (id TEXT, status TEXT)`,
		`CREATE TABLE focus_sessions (started_at INTEGER)`,
		`CREATE TABLE manual_actuals (local_date TEXT)`,
		`INSERT INTO work_items VALUES ('w-1','open'),('w-2','complete')`,
		`INSERT INTO calendar_allocations VALUES ('w-1','2026-09-18',45,'accepted'),('w-2','2026-09-17',30,'accepted')`,
		`INSERT INTO focus_sessions VALUES (1789819200)`,
		`INSERT INTO manual_actuals VALUES ('2026-09-18')`,
	} {
		if _, err := db.Exec(statement); err != nil {
			t.Fatal(err)
		}
	}
	got, err := NewService(db, schedule.NewFake(time.Date(2026, 9, 19, 12, 0, 0, 0, time.UTC))).TodaySignals(context.Background(), "2026-09-19")
	if err != nil {
		t.Fatal(err)
	}
	if got.OverdueCount != 1 || got.OverdueMinutes != 45 || got.MomentumDays != 2 || got.Label != "1 overdue" {
		t.Fatalf("unexpected today signals: %#v", got)
	}
}

func TestGoalDriftsCompareStoredProgressToElapsedPlan(t *testing.T) {
	db, err := sql.Open("sqlite", "file:review-goal-drift-test?mode=memory&cache=shared")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`CREATE TABLE goals (id TEXT, progress_basis_points INTEGER, target_date TEXT, created_at INTEGER, status TEXT)`); err != nil {
		t.Fatal(err)
	}
	created := time.Date(2026, 9, 1, 12, 0, 0, 0, time.UTC).Unix()
	if _, err := db.Exec(`INSERT INTO goals VALUES ('goal-1',1000,'2026-10-01',?,'active')`, created); err != nil {
		t.Fatal(err)
	}
	got, err := NewService(db, schedule.NewFake(time.Date(2026, 9, 16, 12, 0, 0, 0, time.UTC))).GoalDrifts(context.Background(), "2026-09-16")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].TargetDate != "2026-10-01" || got[0].Label != "Behind pace" || got[0].ActualBasis != 1000 || got[0].ExpectedBasis < 4800 {
		t.Fatalf("unexpected goal drift: %#v", got)
	}
}

func TestRemindersReadUpcomingOverdueAndGoalTargets(t *testing.T) {
	db, err := sql.Open("sqlite", "file:review-reminders-test?mode=memory&cache=shared")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, statement := range []string{
		`CREATE TABLE calendar_allocations (id TEXT, work_item_id TEXT, local_date TEXT, start_minutes INTEGER, duration_minutes INTEGER, state TEXT)`,
		`CREATE TABLE work_items (id TEXT, title TEXT, status TEXT)`,
		`CREATE TABLE goals (id TEXT, title TEXT, status TEXT, target_date TEXT)`,
		`CREATE TABLE reminder_preferences (id TEXT PRIMARY KEY, enabled INTEGER, quiet_start_minutes INTEGER, quiet_end_minutes INTEGER, lead_minutes INTEGER, updated_at TEXT)`,
		`INSERT INTO reminder_preferences VALUES ('workspace',1,1320,420,60,'2026-09-21T00:00:00Z')`,
		`INSERT INTO work_items VALUES ('w-overdue','Review notes','active')`,
		`INSERT INTO work_items VALUES ('w-upcoming','Write brief','active')`,
		`INSERT INTO calendar_allocations VALUES ('a-overdue','w-overdue','2026-09-21',480,30,'accepted')`,
		`INSERT INTO calendar_allocations VALUES ('a-upcoming','w-upcoming','2026-09-21',620,30,'accepted')`,
		`INSERT INTO goals VALUES ('g-1','Ship planner','active','2026-09-21')`,
	} {
		if _, err := db.Exec(statement); err != nil {
			t.Fatal(err)
		}
	}
	got, err := NewService(db, schedule.NewFake(time.Date(2026, 9, 21, 10, 0, 0, 0, time.UTC))).Reminders(context.Background(), "2026-09-21")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 || got[0].Kind != "overdue" || got[1].Kind != "upcoming" || got[2].Kind != "goal" {
		t.Fatalf("unexpected reminders: %#v", got)
	}
}

func TestReminderPreferencesPersistAndQuietHoursSuppressReminders(t *testing.T) {
	db, err := sql.Open("sqlite", "file:review-reminder-preferences-test?mode=memory&cache=shared")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, statement := range []string{
		`CREATE TABLE reminder_preferences (id TEXT PRIMARY KEY, enabled INTEGER, quiet_start_minutes INTEGER, quiet_end_minutes INTEGER, lead_minutes INTEGER, updated_at TEXT)`,
		`INSERT INTO reminder_preferences VALUES ('workspace',1,1320,420,60,'')`,
	} {
		if _, err := db.Exec(statement); err != nil {
			t.Fatal(err)
		}
	}
	clock := schedule.NewFake(time.Date(2026, 9, 21, 23, 0, 0, 0, time.UTC))
	service := NewService(db, clock)
	preferences, err := service.SaveReminderPreferences(context.Background(), ReminderPreferences{Enabled: true, QuietStartMinutes: 22 * 60, QuietEndMinutes: 7 * 60, LeadMinutes: 30})
	if err != nil || preferences.LeadMinutes != 30 || preferences.UpdatedAt == "" {
		t.Fatalf("save reminder preferences: %#v, %v", preferences, err)
	}
	reminders, err := service.Reminders(context.Background(), "2026-09-21")
	if err != nil {
		t.Fatal(err)
	}
	if len(reminders) != 0 {
		t.Fatalf("quiet hours should suppress reminders, got %#v", reminders)
	}
	if _, err := service.SaveReminderPreferences(context.Background(), ReminderPreferences{Enabled: true, QuietStartMinutes: 1440, QuietEndMinutes: 0, LeadMinutes: 30}); err == nil {
		t.Fatal("expected invalid quiet-hour rejection")
	}
}
