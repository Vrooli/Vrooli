package focus

import (
	"database/sql"
	"errors"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/schedule"
)

func openFocusFixture(t *testing.T, path string, clock schedule.Clock) (*sql.DB, Service) {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+path+"?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)")
	require.NoError(t, err)
	db.SetMaxOpenConns(4)
	_, err = db.Exec(Schema())
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	return db, NewService(NewSQLiteRepository(db, clock), clock)
}

func applyFocus(t *testing.T, svc Service, previous Session, action, key string) Session {
	t.Helper()
	next, err := svc.Transition(t.Context(), TransitionInput{
		SessionID: previous.ID, ExpectedRevision: previous.Revision, Action: action, IdempotencyKey: key,
	})
	require.NoError(t, err)
	return next
}

func TestFocusPomodoroRestartsThroughExplicitResume(t *testing.T) {
	path := filepath.Join(t.TempDir(), "focus.sqlite")
	clock := schedule.NewFake(time.Date(2026, 12, 2, 8, 0, 0, 0, time.UTC))
	db, svc := openFocusFixture(t, path, clock)
	ctx := t.Context()
	request := StartInput{Title: "Plan an afternoon", Mode: ModePomodoro, WorkSeconds: 25, BreakSeconds: 5, CycleCount: 2, IdempotencyKey: "start"}
	session, err := svc.Start(ctx, request)
	require.NoError(t, err)
	require.EqualValues(t, 1, session.CycleIndex)
	clock.Advance(8 * time.Second)
	pause := TransitionInput{SessionID: session.ID, ExpectedRevision: session.Revision, Action: ActionPause, PauseReason: PauseInterrupted, IdempotencyKey: "pause"}
	_, err = db.Exec(`CREATE TRIGGER plant_pause_failure BEFORE INSERT ON focus_pause_events BEGIN SELECT RAISE(ABORT,'planted reason failure'); END`)
	require.NoError(t, err)
	_, err = svc.Transition(ctx, pause)
	require.ErrorContains(t, err, "planted reason failure")
	stillRunning, ok, err := svc.Current(ctx)
	require.NoError(t, err)
	require.True(t, ok)
	require.Equal(t, StateRunning, stillRunning.State)
	require.Equal(t, session.Revision, stillRunning.Revision)
	_, err = db.Exec(`DROP TRIGGER plant_pause_failure`)
	require.NoError(t, err)
	paused, err := svc.Transition(ctx, pause)
	require.NoError(t, err)
	replay, err := svc.Transition(ctx, pause)
	require.NoError(t, err)
	require.Equal(t, paused.Revision, replay.Revision)
	reasons, err := svc.ListPauseEvents(ctx, "2026-12-02")
	require.NoError(t, err)
	require.Len(t, reasons, 1)
	require.Equal(t, PauseInterrupted, reasons[0].Reason)
	clock.Advance(10 * time.Second)
	resumed := applyFocus(t, svc, paused, ActionResume, "resume-before-break")
	require.EqualValues(t, 8, resumed.PhaseElapsedSeconds)
	clock.Advance(29 * time.Second)
	breaking := applyFocus(t, svc, resumed, ActionStartBreak, "first-break")
	require.Equal(t, PhaseBreak, breaking.Phase)
	require.Nil(t, breaking.ActiveStartedAt)
	require.EqualValues(t, 25, breaking.ActiveSeconds)
	_, err = svc.Transition(ctx, TransitionInput{SessionID: session.ID, ExpectedRevision: breaking.Revision, Action: ActionResume})
	require.ErrorAs(t, err, new(ErrInvalidTransition))

	require.NoError(t, db.Close())
	clock.Advance(2 * time.Hour)
	db, svc = openFocusFixture(t, path, clock)
	current, ok, err := svc.Current(ctx)
	require.NoError(t, err)
	require.True(t, ok)
	require.Equal(t, PhaseAwaitingResume, current.Phase)
	require.Equal(t, session.ID, current.ID)
	require.Equal(t, breaking.Revision, current.Revision)
	require.EqualValues(t, 25, current.WorkSeconds)
	require.EqualValues(t, 5, current.BreakSeconds)
	require.EqualValues(t, 2, current.CycleCount)
	require.EqualValues(t, 1, current.CycleIndex)
	require.EqualValues(t, 25, current.ActiveSeconds)
	require.Nil(t, current.ActiveStartedAt)

	second := applyFocus(t, svc, current, ActionResume, "cycle-two")
	require.EqualValues(t, 2, second.CycleIndex)
	require.Zero(t, second.PhaseElapsedSeconds)
	clock.Advance(12 * time.Second)
	finished := applyFocus(t, svc, second, ActionEnd, "finish")
	require.EqualValues(t, 37, finished.ActiveSeconds)
	rows, err := db.Query(`SELECT kind,ended_at-started_at FROM focus_session_segments WHERE session_id=? ORDER BY started_at`, session.ID)
	require.NoError(t, err)
	defer rows.Close()
	var kinds []string
	var durations []int
	for rows.Next() {
		var kind string
		var duration int
		require.NoError(t, rows.Scan(&kind, &duration))
		kinds = append(kinds, kind)
		durations = append(durations, duration)
	}
	require.NoError(t, rows.Err())
	require.Equal(t, []string{PhaseWork, PhaseWork, PhaseBreak, PhaseWork}, kinds)
	require.Equal(t, []int{8, 17, 5, 12}, durations)
}

// [REQ:PLAN-P1-005]
func TestFocusExclusiveStartConcurrentAndExactReceipt(t *testing.T) {
	clock := schedule.NewFake(time.Now())
	db, svc := openFocusFixture(t, filepath.Join(t.TempDir(), "focus.sqlite"), clock)
	ctx := t.Context()
	type outcome struct {
		request StartInput
		session Session
		err     error
	}
	answers := make(chan outcome, 8)
	var workers sync.WaitGroup
	for _, key := range []string{"a", "b", "c", "d", "e", "f", "g", "h"} {
		workers.Go(func() {
			input := StartInput{Title: "Shared focus", Mode: ModeTimed, WorkSeconds: 80, IdempotencyKey: key}
			session, err := svc.Start(ctx, input)
			answers <- outcome{input, session, err}
		})
	}
	workers.Wait()
	close(answers)
	var winner outcome
	for result := range answers {
		if result.err == nil {
			require.Empty(t, winner.session.ID)
			winner = result
		} else {
			require.True(t, errors.As(result.err, new(ErrSessionConflict)), "%v", result.err)
		}
	}
	require.NotEmpty(t, winner.session.ID)
	paused := applyFocus(t, svc, winner.session, ActionPause, "pause")
	replayed, err := svc.Start(ctx, winner.request)
	require.NoError(t, err)
	require.Equal(t, winner.session.ID, replayed.ID)
	require.Equal(t, winner.session.Revision, replayed.Revision)
	stale := TransitionInput{SessionID: winner.session.ID, ExpectedRevision: winner.session.Revision, Action: ActionEnd}
	_, err = svc.Transition(ctx, stale)
	require.ErrorAs(t, err, new(ErrRevisionConflict))
	_, err = svc.Start(ctx, StartInput{Title: "Another", IdempotencyKey: "new"})
	require.ErrorAs(t, err, new(ErrSessionConflict))
	_, err = db.Exec(`INSERT INTO focus_sessions(id,mode,state,started_at) VALUES('foreign-insert','open','running',1)`)
	require.ErrorContains(t, err, "focus session already current")
	applyFocus(t, svc, paused, ActionEnd, "end")
}

func TestFocusCountdownOpenAndUntimedAccounting(t *testing.T) {
	clock := schedule.NewFake(time.Now())
	db, svc := openFocusFixture(t, filepath.Join(t.TempDir(), "focus.sqlite"), clock)
	for _, test := range []struct {
		mode, kind       string
		target, expected int64
	}{
		{ModeTimed, PhaseWork, 60, 60}, {ModeOpen, PhaseWork, 0, 90}, {ModeUntimed, PhaseUnclassified, 0, 0},
	} {
		t.Run(test.mode, func(t *testing.T) {
			session, err := svc.Start(t.Context(), StartInput{Title: test.mode, Mode: test.mode, WorkSeconds: test.target})
			require.NoError(t, err)
			if test.mode == ModeUntimed {
				require.Nil(t, session.ActiveStartedAt)
			}
			clock.Advance(90 * time.Second)
			finished := applyFocus(t, svc, session, ActionEnd, "end")
			require.EqualValues(t, 90, finished.WallSeconds)
			require.EqualValues(t, test.expected, finished.ActiveSeconds)
			var kind string
			require.NoError(t, db.QueryRow(`SELECT kind FROM focus_session_segments WHERE session_id=?`, session.ID).Scan(&kind))
			require.Equal(t, test.kind, kind)
		})
	}
}

func TestFocusOpenClockCorrectionDoesNotOverlapSegments(t *testing.T) {
	clock := schedule.NewFake(time.Now())
	db, svc := openFocusFixture(t, filepath.Join(t.TempDir(), "focus.sqlite"), clock)
	session, err := svc.Start(t.Context(), StartInput{Title: "Clock adjustment", Mode: ModeOpen})
	require.NoError(t, err)
	clock.Advance(15 * time.Second)
	paused := applyFocus(t, svc, session, ActionPause, "pause")
	clock.Advance(-10 * time.Second)
	resumed := applyFocus(t, svc, paused, ActionResume, "resume")
	require.EqualValues(t, 15, resumed.WallSeconds)
	require.NotNil(t, resumed.ActiveStartedAt)
	require.Equal(t, session.StartedAt.Add(15*time.Second), *resumed.ActiveStartedAt)
	clock.Advance(12 * time.Second)
	ended := applyFocus(t, svc, resumed, ActionEnd, "end")
	require.EqualValues(t, 17, ended.ActiveSeconds)
	var overlapping int
	err = db.QueryRow(`SELECT COUNT(1) FROM focus_session_segments a JOIN focus_session_segments b
		ON a.session_id=b.session_id AND a.id<>b.id AND a.started_at<b.ended_at AND a.ended_at>b.started_at`).Scan(&overlapping)
	require.NoError(t, err)
	require.Zero(t, overlapping)
}

func TestFocusLegacyCurrentRowsRetainHistoryWithoutNewDuplicates(t *testing.T) {
	clock := schedule.NewFake(time.Date(2026, 12, 2, 8, 0, 0, 0, time.UTC))
	db, svc := openFocusFixture(t, filepath.Join(t.TempDir(), "focus.sqlite"), clock)
	_, err := db.Exec(`DROP TRIGGER focus_exclusive_insert;
		DROP TRIGGER focus_exclusive_update;
		INSERT INTO focus_sessions(id,mode,state,started_at,active_started_at) VALUES
		('legacy-open','open','running',1,1),('legacy-timed','timed','paused',2,NULL);`)
	require.NoError(t, err)
	_, err = db.Exec(Schema())
	require.NoError(t, err)
	current, ok, err := svc.Current(t.Context())
	require.NoError(t, err)
	require.True(t, ok)
	require.Equal(t, "legacy-timed", current.ID)
	require.Zero(t, current.WorkSeconds)
	_, err = svc.Start(t.Context(), StartInput{Title: "Third timer"})
	require.ErrorAs(t, err, new(ErrSessionConflict))
	var count int
	require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM focus_sessions`).Scan(&count))
	require.Equal(t, 2, count)
	applyFocus(t, svc, current, ActionEnd, "end-legacy")
	current, ok, err = svc.Current(t.Context())
	require.NoError(t, err)
	require.True(t, ok)
	require.Equal(t, "legacy-open", current.ID)
}
