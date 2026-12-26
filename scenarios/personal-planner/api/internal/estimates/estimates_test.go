package estimates_test

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/schedule"
	_ "modernc.org/sqlite"

	"personal-planner/internal/estimates"
	"personal-planner/internal/focus"
	"personal-planner/internal/review"
	"personal-planner/internal/work"
)

func openDB(t *testing.T) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", fmt.Sprintf("file:%s?mode=memory&cache=shared", strings.ReplaceAll(t.Name(), "/", "_")))
	require.NoError(t, err)
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	_, err = db.Exec(focus.Schema() + work.Schema() + review.Schema() + estimates.Schema())
	require.NoError(t, err)
	return db
}

// finish records finished work with a logged actual on its completion day.
func finish(t *testing.T, db *sql.DB, id, kind, day string, estimate, actual int) {
	t.Helper()
	_, err := db.Exec(`INSERT INTO work_items(id,title,kind,status,original_estimate_minutes,completed_at,created_at,updated_at) VALUES (?,?,?,'complete',?,?,'x','x')`,
		id, id, kind, estimate, day+"T15:00:00Z")
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO manual_actuals(id,title,certainty,created_at,reported_minutes,local_date,work_item_id) VALUES (?,?,'user_reported_approximate',1,?,?,?)`,
		"a-"+id, id, actual, day, id)
	require.NoError(t, err)
}

func TestBuildKeepsEmptyWeeksAndMeasuresTheTwentyPercentBand(t *testing.T) {
	ratios := []estimates.Ratio{
		{WorkItemID: "a", Kind: "deep", LocalDate: "2026-09-07", EstimateMinutes: 60, ActualMinutes: 72, Ratio: 1.2},
		{WorkItemID: "b", Kind: "deep", LocalDate: "2026-09-08", EstimateMinutes: 60, ActualMinutes: 90, Ratio: 1.5},
		{WorkItemID: "c", Kind: "admin", LocalDate: "2026-09-20", EstimateMinutes: 60, ActualMinutes: 48, Ratio: 0.8},
	}
	report := estimates.Build(ratios, "2026-09-07", "2026-09-26", time.Monday)
	require.Equal(t, []estimates.WeekAccuracy{
		{WeekStart: "2026-09-07", SampleCount: 2, WithinBasisPoints: 5000},
		{WeekStart: "2026-09-14", SampleCount: 1, WithinBasisPoints: 10000},
		{WeekStart: "2026-09-21", SampleCount: 0, WithinBasisPoints: 0},
	}, report.Weeks)
	require.EqualValues(t, 6667, report.WithinBasisPoints)
	require.Len(t, report.Kinds, 2)
	deep := report.Kinds[1]
	require.Equal(t, "deep", deep.Kind)
	require.Equal(t, 1.35, deep.Median)
	require.False(t, deep.EnoughEvidence)
	require.EqualValues(t, 10000, deep.PaddingMultiplierBasisPoints, "padding stays neutral without enough evidence")
}

func TestWindowCoversWholeWeeksAndRejectsOutOfRange(t *testing.T) {
	today := time.Date(2026, 9, 17, 9, 0, 0, 0, time.UTC) // Thursday
	from, until, err := estimates.Window(today, time.Sunday, 2)
	require.NoError(t, err)
	require.Equal(t, "2026-09-06", from)
	require.Equal(t, "2026-09-17", until)
	_, _, err = estimates.Window(today, time.Monday, estimates.MaxWeeks+1)
	require.Error(t, err)
}

func TestApplyMultiplierRoundsToFiveAndNeverShrinks(t *testing.T) {
	require.EqualValues(t, 40, estimates.ApplyMultiplier(30, 13500))
	require.EqualValues(t, 30, estimates.ApplyMultiplier(30, 9000))
	require.EqualValues(t, 7, estimates.ApplyMultiplier(7, 10500), "rounding never drops below the owner's own estimate")
}

func TestPaddingIsOfferedFromHistoryAndAppliedOnlyWhenChosen(t *testing.T) {
	db := openDB(t)
	ctx := context.Background()
	clock := schedule.NewFake(time.Date(2026, 9, 19, 12, 0, 0, 0, time.UTC))
	for i := range 8 {
		finish(t, db, fmt.Sprintf("errand-%d", i), "errand", fmt.Sprintf("2026-09-%02d", 10+i%4), 30, 45)
	}
	finish(t, db, "deep-1", "deep", "2026-09-15", 60, 60)
	// Scope changes make a task incomparable with its estimate.
	finish(t, db, "errand-scope", "errand", "2026-09-15", 30, 300)
	_, err := db.Exec(`INSERT INTO review_learning_evidence(work_item_id,actual_id,actual_revision,cohort,changed_scope,revision) VALUES ('errand-scope','a-errand-scope',1,'x',1,1)`)
	require.NoError(t, err)

	padding, err := estimates.ReadPadding(ctx, db, clock, time.UTC)
	require.NoError(t, err)
	require.Len(t, padding.Kinds, 2)
	offer := padding.Offer()
	require.NotNil(t, offer)
	require.Equal(t, "errand", offer.Kind)
	require.EqualValues(t, 15000, offer.MultiplierBasisPoints)
	require.Equal(t, 8, offer.SampleCount)

	padded, bp, err := estimates.Pad(ctx, db, clock, time.UTC, "errand", 20)
	require.NoError(t, err)
	require.EqualValues(t, 20, padded, "padding applies only after the owner turns it on")
	require.EqualValues(t, 10000, bp)

	require.NoError(t, estimates.SavePadding(ctx, db, clock, time.UTC, []estimates.PaddingChoice{{Kind: "errand", Enabled: true}}, 0))
	require.ErrorAs(t, estimates.SavePadding(ctx, db, clock, time.UTC, []estimates.PaddingChoice{{Kind: "deep", Enabled: true}}, 0), new(estimates.ErrPaddingConflict))
	require.ErrorAs(t, estimates.SavePadding(ctx, db, clock, time.UTC, []estimates.PaddingChoice{{Kind: "Bad Kind", Enabled: true}}, 1), new(estimates.ErrInvalidPadding))

	padded, bp, err = estimates.Pad(ctx, db, clock, time.UTC, "errand", 20)
	require.NoError(t, err)
	require.EqualValues(t, 30, padded)
	require.EqualValues(t, 15000, bp)
	padding, err = estimates.ReadPadding(ctx, db, clock, time.UTC)
	require.NoError(t, err)
	require.EqualValues(t, 1, padding.Revision)
	require.Nil(t, padding.Offer(), "an enabled kind is no longer offered")
}

func TestReadActivityAttributesTimeToWorkGoalsAndKinds(t *testing.T) {
	db := openDB(t)
	_, err := db.Exec(`INSERT INTO work_items(id,title,kind,goal_id,status,created_at,updated_at) VALUES ('w','W','deep','g','open','x','x')`)
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO focus_sessions(id,mode,state,active_seconds,started_at,work_item_id) VALUES ('s','open','ended',1800,?, 'w')`,
		time.Date(2026, 9, 15, 23, 30, 0, 0, time.UTC).Unix())
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO manual_actuals(id,title,certainty,created_at,reported_minutes,local_date) VALUES ('m','Loose','user_reported_approximate',1,10,'2026-09-16')`)
	require.NoError(t, err)
	tokyo, err := time.LoadLocation("Asia/Tokyo")
	require.NoError(t, err)
	activity, err := estimates.ReadActivity(context.Background(), db, tokyo, "2026-09-16", "2026-09-16")
	require.NoError(t, err)
	require.Len(t, activity, 2)
	byWork := map[string]estimates.Activity{}
	for _, a := range activity {
		byWork[a.WorkItemID] = a
	}
	require.Equal(t, estimates.Activity{WorkItemID: "w", GoalID: "g", Kind: "deep", LocalDate: "2026-09-16", Seconds: 1800}, byWork["w"])
	require.True(t, byWork[""].Logged)
	require.EqualValues(t, 600, byWork[""].Seconds)
}

func TestArchivingFinishedWorkKeepsItsRatio(t *testing.T) {
	db := openDB(t)
	finish(t, db, "kept", "deep", "2026-09-15", 60, 90)
	finish(t, db, "tidied", "deep", "2026-09-16", 60, 60)
	_, err := db.Exec(`UPDATE work_items SET status='archived' WHERE id='tidied'`)
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO work_item_archives(work_item_id,previous_status,archived_at,revision) VALUES('tidied','complete','2026-09-17T00:00:00Z','r1')`)
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO work_items(id,title,kind,status,original_estimate_minutes,completed_at,created_at,updated_at) VALUES ('unfinished','u','deep','archived',60,'2026-09-16T15:00:00Z','x','x')`)
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO work_item_archives(work_item_id,previous_status,archived_at,revision) VALUES('unfinished','open','2026-09-17T00:00:00Z','r1')`)
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO manual_actuals(id,title,certainty,created_at,reported_minutes,local_date,work_item_id) VALUES ('a-unfinished','u','user_reported_approximate',1,30,'2026-09-16','unfinished')`)
	require.NoError(t, err)

	ratios, err := estimates.ReadRatios(context.Background(), db, time.UTC, "2026-09-01", "2026-09-30")
	require.NoError(t, err)
	ids := []string{}
	for _, r := range ratios {
		ids = append(ids, r.WorkItemID)
	}
	require.Equal(t, []string{"kept", "tidied"}, ids, "archived finished work keeps its ratio; unfinished work has none")
}

// "Not now" hides a kind's offer until a task of that kind finishes on a later
// day; switching padding on clears the dismissal.
func TestDismissedPaddingOfferReturnsOnlyWithNewerEvidence(t *testing.T) {
	db := openDB(t)
	ctx := context.Background()
	clock := schedule.NewFake(time.Date(2026, 9, 19, 12, 0, 0, 0, time.UTC))
	for i := range 8 {
		finish(t, db, fmt.Sprintf("errand-%d", i), "errand", fmt.Sprintf("2026-09-%02d", 10+i%4), 30, 45)
	}
	offer := func() *estimates.PaddingKind {
		t.Helper()
		padding, err := estimates.ReadPadding(ctx, db, clock, time.UTC)
		require.NoError(t, err)
		return padding.Offer()
	}
	require.NotNil(t, offer())

	require.ErrorAs(t, estimates.SavePadding(ctx, db, clock, time.UTC, []estimates.PaddingChoice{{Kind: "errand", Enabled: true, DismissOffer: true}}, 0),
		new(estimates.ErrInvalidPadding))
	require.NoError(t, estimates.SavePadding(ctx, db, clock, time.UTC, []estimates.PaddingChoice{{Kind: "errand", DismissOffer: true}}, 0))
	padding, err := estimates.ReadPadding(ctx, db, clock, time.UTC)
	require.NoError(t, err)
	require.Len(t, padding.Kinds, 1)
	require.True(t, padding.Kinds[0].OfferDismissed)
	require.False(t, padding.Kinds[0].Enabled)
	require.Nil(t, offer(), "a dismissed offer stays hidden")

	finish(t, db, "errand-same-day", "errand", "2026-09-13", 30, 45)
	require.Nil(t, offer(), "another task from a day already counted is not new evidence")

	finish(t, db, "errand-later", "errand", "2026-09-18", 30, 45)
	require.NotNil(t, offer(), "a task finished on a later day brings the offer back")

	require.NoError(t, estimates.SavePadding(ctx, db, clock, time.UTC, []estimates.PaddingChoice{{Kind: "errand", DismissOffer: true}}, 1))
	require.Nil(t, offer())
	require.NoError(t, estimates.SavePadding(ctx, db, clock, time.UTC, []estimates.PaddingChoice{{Kind: "errand", Enabled: true}}, 2))
	require.NoError(t, estimates.SavePadding(ctx, db, clock, time.UTC, []estimates.PaddingChoice{{Kind: "errand"}}, 3))
	require.NotNil(t, offer(), "switching padding on cleared the earlier Not now")
}
