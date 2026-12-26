package focus_test

import (
	"database/sql"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/schedule"
	"personal-planner/internal/focus"
	"personal-planner/internal/review"
)

func TestForgottenTimerRecoveryRetainsProvenanceAndEffectiveTotals(t *testing.T) {
	start := time.Date(2026, 12, 1, 22, 0, 0, 0, time.UTC)
	clock := schedule.NewFake(start)
	path := filepath.Join(t.TempDir(), "actual.sqlite")
	db, svc := openFocusFixture(t, path, clock)
	ctx := t.Context()
	_, err := db.Exec(`CREATE TABLE goals (status TEXT);
		CREATE TABLE calendar_allocations(id TEXT,work_item_id TEXT,local_date TEXT,start_minutes INTEGER,duration_minutes INTEGER,state TEXT);` + review.Schema())
	require.NoError(t, err)
	session, err := svc.Start(ctx, focus.StartInput{Title: "Overnight", Mode: focus.ModeOpen, ReviewAfterSeconds: 7200})
	require.NoError(t, err)
	clock.Advance(8 * time.Hour)
	current, ok, err := svc.Current(ctx)
	require.NoError(t, err)
	require.True(t, ok)
	require.True(t, current.NeedsActualReview)
	ended := applyFocus(t, svc, session, focus.ActionEnd, "end")
	require.True(t, ended.NeedsActualReview)
	require.EqualValues(t, 8*3600, ended.UnconfirmedSeconds)
	require.EqualValues(t, 7200, ended.ReviewAfterSeconds)
	require.NoError(t, db.Close())
	db, svc = openFocusFixture(t, path, clock)
	reviewSvc := review.NewService(db, clock)
	const date = "2026-12-01"
	unconfirmed, err := svc.ListUnconfirmedSessions(ctx, date)
	require.NoError(t, err)
	require.Len(t, unconfirmed, 1)
	require.Equal(t, ended.Revision, unconfirmed[0].Revision)
	daily, err := reviewSvc.Daily(ctx, date)
	require.NoError(t, err)
	require.Zero(t, daily.RecordedActiveMinutes)
	require.Contains(t, daily.CoverageNote, "120 minutes of timer activity on this day")
	require.Contains(t, daily.CoverageNote, "480 minutes")
	require.EqualValues(t, 2*3600, daily.UnconfirmedSecondsOnDay)
	require.EqualValues(t, 8*3600, daily.UnconfirmedSecondsFromSessionsStartedOnDay)
	nextDay, err := reviewSvc.Daily(ctx, "2026-12-02")
	require.NoError(t, err)
	require.Zero(t, nextDay.RecordedActiveMinutes)
	require.Contains(t, nextDay.CoverageNote, "360 minutes of timer activity on this day")
	require.EqualValues(t, 6*3600, nextDay.UnconfirmedSecondsOnDay)
	require.Zero(t, nextDay.UnconfirmedSecondsFromSessionsStartedOnDay)

	finish := start.Add(40 * time.Minute)
	in := focus.RecordActualInput{Title: "Unclear activity", LocalDate: date, ReportedMinutes: 35, IntervalStart: &start, IntervalEnd: &finish}
	_, err = svc.RecordActual(ctx, in)
	var conflict focus.ErrActualOverlap
	require.ErrorAs(t, err, &conflict)
	require.Equal(t, []focus.OverlapCandidate{{SessionID: session.ID, Revision: ended.Revision}}, conflict.Sessions)
	for _, kind := range []string{focus.ActualDuplicate, focus.ActualNonexclusive} {
		classified := in
		classified.Attribution, classified.SessionID, classified.IdempotencyKey = kind, session.ID, kind
		record, err := svc.RecordActual(ctx, classified)
		require.NoError(t, err)
		require.Equal(t, kind, record.Attribution)
		require.Equal(t, start, *record.IntervalStart)
	}
	daily, err = reviewSvc.Daily(ctx, date)
	require.NoError(t, err)
	require.Zero(t, daily.RecordedActiveMinutes)

	correction := focus.RecordActualInput{LocalDate: date, ReportedMinutes: 35, SessionID: session.ID, ExpectedSessionRevision: ended.Revision,
		Attribution: focus.ActualReplaceSession, Note: "Remaining interval was interruption", IdempotencyKey: "recover-night"}
	replacement, err := svc.RecordActual(ctx, correction)
	require.NoError(t, err)
	require.Equal(t, session.ID, replacement.SessionID)
	require.Equal(t, session.Title, replacement.Title)
	require.Nil(t, replacement.IntervalStart)
	require.Nil(t, replacement.IntervalEnd)
	replay, err := svc.RecordActual(ctx, correction)
	require.NoError(t, err)
	require.Equal(t, replacement.ID, replay.ID)
	history, err := svc.ListCorrections(ctx, replacement.ID, date, 10)
	require.NoError(t, err)
	require.Len(t, history, 1)
	require.EqualValues(t, 480, history[0].PreviousMinutes)
	require.Equal(t, "inferred_needs_confirmation", history[0].PreviousCertainty)
	require.EqualValues(t, 35, history[0].NewMinutes)
	var raw int64
	require.NoError(t, db.QueryRow(`SELECT active_seconds FROM focus_sessions WHERE id=?`, session.ID).Scan(&raw))
	require.EqualValues(t, 8*3600, raw)
	daily, err = reviewSvc.Daily(ctx, date)
	require.NoError(t, err)
	require.EqualValues(t, 35, daily.RecordedActiveMinutes)
	require.Zero(t, daily.UnconfirmedSecondsOnDay)
	require.Zero(t, daily.UnconfirmedSecondsFromSessionsStartedOnDay)
	unconfirmed, err = svc.ListUnconfirmedSessions(ctx, date)
	require.NoError(t, err)
	require.Empty(t, unconfirmed)
}

func TestActualCorrectionRollsBackEvidenceFailureAndReplaysExactly(t *testing.T) {
	clock := schedule.NewFake(time.Now())
	db, svc := openFocusFixture(t, filepath.Join(t.TempDir(), "actual.sqlite"), clock)
	_, err := db.Exec(`CREATE TABLE calendar_allocations (id TEXT,work_item_id TEXT,local_date TEXT,start_minutes INTEGER,state TEXT)`)
	require.NoError(t, err)
	in := focus.RecordActualInput{Title: "Review", LocalDate: "2026-12-01", ReportedMinutes: 45, IdempotencyKey: "actual"}
	actual, err := svc.RecordActual(t.Context(), in)
	require.NoError(t, err)
	_, err = db.Exec(`CREATE TRIGGER reject_correction BEFORE INSERT ON actual_corrections BEGIN SELECT RAISE(ABORT,'planted correction failure'); END`)
	require.NoError(t, err)
	input := focus.CorrectActualInput{ID: actual.ID, ExpectedRevision: actual.Revision, ReportedMinutes: 30, Note: "Corrected estimate", IdempotencyKey: "correction"}
	_, err = svc.CorrectActual(t.Context(), input)
	require.ErrorContains(t, err, "planted correction failure")
	unchanged, err := svc.ListActuals(t.Context(), in.LocalDate)
	require.NoError(t, err)
	require.Len(t, unchanged, 1)
	require.EqualValues(t, 45, unchanged[0].ReportedMinutes)
	require.EqualValues(t, 1, unchanged[0].Revision)
	_, err = db.Exec(`DROP TRIGGER reject_correction`)
	require.NoError(t, err)
	fixed, err := svc.CorrectActual(t.Context(), input)
	require.NoError(t, err)
	replay, err := svc.CorrectActual(t.Context(), input)
	require.NoError(t, err)
	require.Equal(t, fixed, replay)
	history, err := svc.ListCorrections(t.Context(), actual.ID, in.LocalDate, 10)
	require.NoError(t, err)
	require.Len(t, history, 1)
}

func openFocusFixture(t *testing.T, path string, clock schedule.Clock) (*sql.DB, focus.Service) {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+path+"?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)")
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	_, err = db.Exec(focus.Schema())
	require.NoError(t, err)
	return db, focus.NewService(focus.NewSQLiteRepository(db, clock), clock)
}

func applyFocus(t *testing.T, svc focus.Service, previous focus.Session, action, key string) focus.Session {
	t.Helper()
	out, err := svc.Transition(t.Context(), focus.TransitionInput{SessionID: previous.ID, ExpectedRevision: previous.Revision, Action: action, IdempotencyKey: key})
	require.NoError(t, err)
	return out
}
