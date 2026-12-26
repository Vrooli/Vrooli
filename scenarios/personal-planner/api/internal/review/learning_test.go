package review

import (
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/schedule"
	"personal-planner/internal/calendar"
	"personal-planner/internal/focus"
	"personal-planner/internal/work"
	"personal-planner/internal/workspace"
)

func learningFixture(t *testing.T) (context.Context, *sql.DB, Learning) {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+filepath.Join(t.TempDir(), "review-learning.db")+"?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)")
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	db.SetMaxOpenConns(1)
	_, err = db.Exec(work.Schema() + workspace.Schema() + calendar.Schema() + focus.Schema() + Schema())
	require.NoError(t, err)
	ctx := identity.WithPrincipal(t.Context(), identity.Principal{Kind: identity.ActorHuman, Subject: "learning-owner", Verified: true})
	clock := schedule.NewFake(time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC))
	return ctx, db, NewLearning(db, clock)
}

func insertLearningWork(t *testing.T, db *sql.DB, id, date string, minutes int) {
	t.Helper()
	_, err := db.Exec(`INSERT INTO work_items(id,title,original_estimate_minutes,status,completed_at,created_at,updated_at)
		VALUES(?,?,?,'complete',?,?,?)`, id, id, minutes, date+"T12:00:00Z", date+"T08:00:00Z", date+"T12:00:00Z")
	require.NoError(t, err)
}

func insertLearningActual(t *testing.T, db *sql.DB, id, date string, minutes int) {
	t.Helper()
	_, err := db.Exec(`INSERT INTO manual_actuals(id,work_item_id,title,local_date,reported_minutes,certainty,created_at)
		VALUES(?,?,?,?,?,'user_reported_approximate',1)`, "actual-"+id, id, id, date, minutes)
	require.NoError(t, err)
}

func TestF13LearningExcludesMissingChangedAndUnconfirmedEffort(t *testing.T) {
	ctx, db, svc := learningFixture(t)
	for i := 0; i < 10; i++ {
		id := fmt.Sprintf("task-%d", i)
		date := fmt.Sprintf("2026-11-%02d", 26+i%4)
		insertLearningWork(t, db, id, date, 60)
		if i <= 4 {
			insertLearningActual(t, db, id, date, 70+i)
		}
		if i < 4 {
			_, err := svc.RecordEvidence(ctx, LearningEvidenceInput{WorkItemID: id, ActualID: "actual-" + id, Cohort: "Weekly errands", ExpectedActualRevision: 1})
			require.NoError(t, err)
		}
	}
	_, err := db.Exec(`INSERT INTO work_item_estimation_changes(id,work_item_id,previous_minutes,new_minutes,reason_code,changed_at)
		VALUES('scope','task-4',60,120,'scope_changed','2026-11-28T09:00:00Z');`)
	require.NoError(t, err)
	for i := 0; i < 3; i++ {
		_, err := db.Exec(`INSERT INTO work_items(id,title,remaining_minutes,created_at,updated_at) VALUES(?,?,145,'2026-11-29T09:00:00Z','2026-11-29T09:00:00Z')`,
			fmt.Sprintf("unfinished-%d", i), "Unfinished")
		require.NoError(t, err)
	}

	// A review read also runs on a connection where writes are disabled.
	_, err = db.Exec("PRAGMA query_only=ON")
	require.NoError(t, err)
	report, err := svc.Get(ctx, 30)
	require.NoError(t, err)
	require.EqualValues(t, 10, report.Completed)
	require.EqualValues(t, 5, report.MissingCoverage)
	require.EqualValues(t, 1, report.ChangedScope)
	require.EqualValues(t, 3, report.Unfinished)
	require.Len(t, report.Groups, 1)
	require.Len(t, report.Groups[0].Evidence, 4)
	require.Equal(t, 4, report.Groups[0].DistinctDays)
	require.False(t, report.Groups[0].EnoughEvidence)
	require.InDelta(t, 71.5/60, report.Groups[0].MedianRatio, .001)
	require.Nil(t, report.Offer)
	require.Len(t, report.Candidates, 4)
	require.NotEmpty(t, report.Candidates[0].Actuals[0].ID)
	var profileCount int
	require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM actor_planning_profiles`).Scan(&profileCount))
	require.Zero(t, profileCount)
	_, err = db.Exec("PRAGMA query_only=OFF")
	require.NoError(t, err)
	_, err = db.Exec(`UPDATE manual_actuals SET revision=2,reported_minutes=81 WHERE id='actual-task-0'`)
	require.NoError(t, err)
	stale, err := svc.Get(ctx, 30)
	require.NoError(t, err)
	require.Len(t, stale.Groups[0].Evidence, 3)
	_, err = svc.RecordEvidence(ctx, LearningEvidenceInput{WorkItemID: "task-0", ActualID: "actual-task-0", Cohort: "Weekly errands", ExpectedActualRevision: 1, ExpectedEvidenceRevision: 1})
	require.ErrorAs(t, err, new(ErrLearningConflict))
}

func TestLearningReserveNeedsExplicitCurrentDecisionAndReplaysAtomically(t *testing.T) {
	ctx, db, svc := learningFixture(t)
	_, err := db.Exec(`INSERT INTO actor_planning_profiles(owner_subject,id,timezone,week_start,daily_capacity_minutes,reserve_minutes,focus_session_minutes,revision,updated_at) VALUES('learning-owner','default','UTC','monday',180,60,45,1,1)`)
	require.NoError(t, err)
	// Capacity follows the day's hours (D2): three working hours every day.
	for weekday := 1; weekday <= 7; weekday++ {
		_, err = db.Exec(`INSERT INTO actor_availability_rules VALUES('learning-owner',?,?,540,720,'UTC','','',0,1)`, fmt.Sprintf("day-%d", weekday), weekday)
		require.NoError(t, err)
	}
	for i := 0; i < 8; i++ {
		id := fmt.Sprintf("task-%d", i)
		date := fmt.Sprintf("2026-11-%02d", 26+i/2)
		insertLearningWork(t, db, id, date, 60)
		insertLearningActual(t, db, id, date, 70)
		_, err = svc.RecordEvidence(ctx, LearningEvidenceInput{WorkItemID: id, ActualID: "actual-" + id, Cohort: "Recurring errands", ExpectedActualRevision: 1})
		require.NoError(t, err)
		_, err = db.Exec(`INSERT INTO calendar_allocations(id,work_item_id,local_date,start_minutes,duration_minutes,state,created_at)
			VALUES(?,?,?,?,60,'accepted',?)`, "alloc-"+id, id, date, 540+60*(i%2), date+"T08:00:00Z")
		require.NoError(t, err)
	}
	_, err = db.Exec(`INSERT INTO calendar_allocations(id,work_item_id,local_date,start_minutes,duration_minutes,state,created_at)
		VALUES('uncovered-1','unfinished','2026-11-26',660,15,'accepted','2026-11-26T08:00:00Z'),
		  ('uncovered-2','unfinished','2026-11-27',660,15,'accepted','2026-11-27T08:00:00Z')`)
	require.NoError(t, err)
	incomplete, err := svc.Get(ctx, 30)
	require.NoError(t, err)
	require.Nil(t, incomplete.Offer)
	_, err = db.Exec(`DELETE FROM calendar_allocations WHERE id IN ('uncovered-1','uncovered-2')`)
	require.NoError(t, err)
	report, err := svc.Get(ctx, 30)
	require.NoError(t, err)
	require.True(t, report.Groups[0].EnoughEvidence)
	require.NotNil(t, report.Offer)
	require.EqualValues(t, 60, report.Offer.PreviousReserve)
	require.EqualValues(t, 75, report.Offer.OfferedReserve)
	require.Len(t, report.Offer.CoveredDates, 4)
	readReserve := func() int {
		t.Helper()
		profile, err := workspace.InspectPlanningProfile(ctx, db)
		require.NoError(t, err)
		return profile.ReserveMinutes
	}
	require.Equal(t, 60, readReserve())

	// A normal settings change invalidates the old offer even when the
	// reserve itself still has the same value.
	_, err = db.Exec(`UPDATE actor_planning_profiles SET focus_session_minutes=50,revision=2 WHERE owner_subject='learning-owner'`)
	require.NoError(t, err)
	in := LearningDecisionInput{OfferID: report.Offer.ID, ExpectedProfileRevision: 1, Choice: "accept", IdempotencyKey: "decision"}
	_, err = svc.Decide(ctx, in)
	require.ErrorAs(t, err, new(ErrLearningConflict))
	report, err = svc.Get(ctx, 30)
	require.NoError(t, err)
	in.OfferID, in.ExpectedProfileRevision = report.Offer.ID, report.Offer.ProfileRevision
	_, err = db.Exec(`CREATE TRIGGER plant_learning_failure BEFORE INSERT ON review_learning_decision_receipts BEGIN SELECT RAISE(ABORT,'planted receipt failure'); END`)
	require.NoError(t, err)
	_, err = svc.Decide(ctx, in)
	require.ErrorContains(t, err, "planted receipt failure")
	require.Equal(t, 60, readReserve())
	_, err = db.Exec(`DROP TRIGGER plant_learning_failure`)
	require.NoError(t, err)
	accepted, err := svc.Decide(ctx, in)
	require.NoError(t, err)
	require.Equal(t, 75, readReserve())
	require.EqualValues(t, 3, accepted.ProfileRevision)
	calendarService := calendar.NewService(calendar.NewSQLiteRepository(db, svc.clock))
	future, err := calendarService.ListToday(ctx, "2026-12-03")
	require.NoError(t, err)
	require.Equal(t, 105, future.AvailableMinutes)
	prior, err := calendarService.ListToday(ctx, "2026-11-26")
	require.NoError(t, err)
	require.Equal(t, 120, prior.AvailableMinutes)
	today, err := calendarService.ListToday(ctx, "2026-12-02")
	require.NoError(t, err)
	require.Equal(t, 120, today.AvailableMinutes)
	replay, err := svc.Decide(ctx, in)
	require.NoError(t, err)
	require.Equal(t, accepted, replay)
	in.IdempotencyKey = "repeat-with-another-key"
	_, err = svc.Decide(ctx, in)
	require.ErrorAs(t, err, new(ErrLearningConflict))
	after, err := svc.Get(ctx, 30)
	require.NoError(t, err)
	require.Nil(t, after.Offer)
	require.NotNil(t, after.LastDecision)
	require.Equal(t, "accept", after.LastDecision.Choice)
	var estimates, allocations int
	require.NoError(t, db.QueryRow(`SELECT COALESCE(SUM(original_estimate_minutes),0) FROM work_items`).Scan(&estimates))
	require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM calendar_allocations WHERE state='accepted'`).Scan(&allocations))
	require.Equal(t, 480, estimates)
	require.Equal(t, 8, allocations)
}

func TestLearningRejectsImpossibleStoredDecision(t *testing.T) {
	ctx, db, learning := learningFixture(t)
	_, err := db.Exec(`INSERT INTO review_learning_decisions
		(offer_id,evidence_key,cohort,choice,previous_reserve,offered_reserve,profile_revision,sample_count,covered_days,decided_at)
		VALUES ('old-offer','old-proof','Errands','accept',1440,1455,2,8,3,1000)`)
	require.NoError(t, err)
	_, err = learning.Get(ctx, 30)
	require.ErrorContains(t, err, "stored learning decision has invalid reserve minutes")
}

func TestLearningWindowKeepsStoredOffsetsAtWorkspaceDayEdges(t *testing.T) {
	ctx, db, svc := learningFixture(t)
	_, err := db.Exec(`INSERT INTO actor_planning_profiles(owner_subject,id,timezone,week_start,daily_capacity_minutes,reserve_minutes,focus_session_minutes,revision,updated_at) VALUES('learning-owner','default','Pacific/Kiritimati','monday',180,60,45,1,1)`)
	require.NoError(t, err)
	for _, task := range []struct{ id, completedAt, actualDay string }{
		{"before-window", "2026-11-02T10:00:59-23:59", "2026-11-04"},
		{"first-in-window", "2026-11-02T10:01:00-23:59", "2026-11-04"},
		{"last-in-window", "2026-12-04T09:58:59+23:59", "2026-12-03"},
		{"after-window", "2026-12-04T09:59:00+23:59", "2026-12-03"},
	} {
		insertLearningWork(t, db, task.id, task.actualDay, 60)
		_, err := db.Exec(`UPDATE work_items SET completed_at=? WHERE id=?`, task.completedAt, task.id)
		require.NoError(t, err)
		insertLearningActual(t, db, task.id, task.actualDay, 70)
	}
	report, err := svc.Get(ctx, 30)
	require.NoError(t, err)
	require.Equal(t, "2026-11-04", report.StartDate)
	require.Equal(t, "2026-12-03", report.EndDate)
	require.EqualValues(t, 2, report.Completed)
	require.EqualValues(t, 2, report.MissingCoverage)
	require.Len(t, report.Candidates, 2)
	require.Equal(t, "last-in-window", report.Candidates[0].WorkItemID)
	require.Equal(t, "first-in-window", report.Candidates[1].WorkItemID)
}
