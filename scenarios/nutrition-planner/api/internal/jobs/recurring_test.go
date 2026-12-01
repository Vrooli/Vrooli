package jobs

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	_ "modernc.org/sqlite"
)

func TestWeeklyDraftWaitsForLocalTimeAndDeduplicatesAcrossDST(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	_, err = db.Exec(Schema())
	require.NoError(t, err)
	store := NewWeeklyStore(db)
	ctx := context.Background()
	cfg := WeeklySchedule{WorkspaceID: "w1", Enabled: true, Weekday: time.Sunday, LocalTime: "01:30", Timezone: "America/New_York"}
	enable := time.Date(2026, 10, 30, 17, 0, 0, 0, time.UTC)
	require.NoError(t, store.SaveSchedule(ctx, cfg, enable))
	calls := 0
	generate := func(_ context.Context, workspace string, dates []string) (string, int64, error) {
		require.Equal(t, "w1", workspace)
		require.Equal(t, "2026-11-02", dates[0])
		require.Equal(t, "2026-11-08", dates[6])
		calls++
		return `{"occurrences":[]}`, 13, nil
	}
	fold := time.Date(2026, 11, 1, 5, 30, 0, 0, time.UTC)
	require.NoError(t, store.RunDue(ctx, fold.Add(-time.Minute), generate))
	require.Zero(t, calls)
	for _, now := range []time.Time{fold, fold.Add(time.Hour), fold.Add(2 * time.Hour)} {
		require.NoError(t, store.RunDue(ctx, now, generate))
	}
	require.Equal(t, 1, calls)
	draft, err := NewWeeklyStore(db).LatestDraft(ctx, "w1")
	require.NoError(t, err)
	require.Equal(t, &WeeklyDraft{Period: "2026-10-26", FromDate: "2026-11-02", ToDate: "2026-11-08", BaseRevision: 13, DraftJSON: `{"occurrences":[]}`}, draft)
	require.NoError(t, store.Dismiss(ctx, "w1", draft.Period))
	require.NoError(t, store.RunDue(ctx, fold.Add(3*time.Hour), generate))
	draft, err = store.LatestDraft(ctx, "w1")
	require.NoError(t, err)
	require.Nil(t, draft)
	require.Equal(t, 1, calls, "dismissal must not make the same period runnable again")
}

func TestWeeklyDraftSpringGapAndScheduleChangedDuringGeneration(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	_, err = db.Exec(Schema())
	require.NoError(t, err)
	store := NewWeeklyStore(db)
	ctx := context.Background()
	cfg := WeeklySchedule{WorkspaceID: "w", Enabled: true, Weekday: time.Sunday, LocalTime: "02:30", Timezone: "America/New_York"}
	now := time.Date(2026, 3, 8, 7, 0, 0, 0, time.UTC)
	require.NoError(t, store.SaveSchedule(ctx, cfg, now.Add(-time.Hour)))
	calls := 0
	generate := func(ctx context.Context, _ string, _ []string) (string, int64, error) {
		calls++
		cfg.Enabled = false
		require.NoError(t, store.SaveSchedule(ctx, cfg, now))
		return `{"occurrences":[]}`, 4, nil
	}
	require.NoError(t, store.RunDue(ctx, now.Add(-time.Minute), generate))
	require.Zero(t, calls)
	require.NoError(t, store.RunDue(ctx, now, generate))
	require.Equal(t, 1, calls, "spring gap runs on the first available tick after the selected time")
	require.NoError(t, store.RunDue(ctx, now.Add(time.Minute), generate))
	require.Equal(t, 1, calls, "a disabled schedule must stay disabled")
	result, err := store.LatestDraft(ctx, "w")
	require.NoError(t, err)
	require.Nil(t, result, "a draft generated under old settings must not publish after disable")
}

func TestWeeklyDraftRetryBudgetSurvivesStoreReopening(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	_, err = db.Exec(Schema())
	require.NoError(t, err)
	ctx := context.Background()
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	cfg := WeeklySchedule{WorkspaceID: "w", Enabled: true, Weekday: time.Tuesday, LocalTime: "12:00", Timezone: "UTC"}
	require.NoError(t, NewWeeklyStore(db).SaveSchedule(ctx, cfg, now))
	failed := errors.New("planner unavailable")
	calls := 0
	generate := func(context.Context, string, []string) (string, int64, error) {
		calls++
		return "", 0, failed
	}
	for minute := range 30 {
		store := NewWeeklyStore(db)
		err := store.RunDue(ctx, now.Add(time.Duration(minute)*time.Minute), generate)
		if minute == 0 || minute == 1 || minute == 3 {
			require.ErrorIs(t, err, failed)
		} else {
			require.NoError(t, err)
		}
	}
	require.Equal(t, 3, calls)
	cfg.LocalTime = "12:01"
	require.NoError(t, NewWeeklyStore(db).SaveSchedule(ctx, cfg, now.Add(time.Hour)))
	require.ErrorIs(t, NewWeeklyStore(db).RunDue(ctx, now.Add(time.Hour), generate), failed)
	require.Equal(t, 4, calls, "editing the schedule explicitly starts a new attempt budget")
}
