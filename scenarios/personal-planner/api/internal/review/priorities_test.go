package review

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/schedule"
)

func TestWeeklyPrioritiesHoldThreeDistinctExistingItemsPerWeek(t *testing.T) {
	db := openPlannerDB(t)
	_, err := db.Exec(`INSERT INTO work_items(id,title,status,created_at,updated_at) VALUES ('w1','Draft chapter','open','x','x'),('w2','Call bank','open','x','x')`)
	require.NoError(t, err)
	_, err = db.Exec(activeGoalSQL)
	require.NoError(t, err)
	ctx := context.Background()
	calendar := func(context.Context) (*time.Location, time.Weekday, error) { return time.UTC, time.Sunday, nil }
	priorities := NewPriorities(db, schedule.NewFake(time.Date(2026, 9, 17, 9, 0, 0, 0, time.UTC)), calendar)

	empty, err := priorities.Get(ctx, "")
	require.NoError(t, err)
	require.Equal(t, WeeklyPriorities{WeekStart: "2026-09-13", Items: []WeeklyPriority{}}, empty)

	saved, err := priorities.Set(ctx, "2026-09-19", []WeeklyPriority{{Kind: PriorityWork, ID: "w1"}, {Kind: PriorityGoal, ID: "g"}}, 0)
	require.NoError(t, err)
	require.Equal(t, "2026-09-13", saved.WeekStart)
	require.EqualValues(t, 1, saved.Revision)
	require.Equal(t, []WeeklyPriority{{Kind: PriorityWork, ID: "w1", Title: "Draft chapter"}, {Kind: PriorityGoal, ID: "g", Title: "Goal"}}, saved.Items)

	_, err = priorities.Set(ctx, "", []WeeklyPriority{{Kind: PriorityWork, ID: "w2"}}, 0)
	require.ErrorAs(t, err, new(ErrPrioritiesConflict))
	for _, bad := range [][]WeeklyPriority{
		{{Kind: PriorityWork, ID: "w1"}, {Kind: PriorityWork, ID: "w1"}},
		{{Kind: "habit", ID: "w1"}},
		{{Kind: PriorityWork, ID: "missing"}},
		{{Kind: PriorityWork, ID: "w1"}, {Kind: PriorityWork, ID: "w2"}, {Kind: PriorityGoal, ID: "g"}, {Kind: PriorityWork, ID: "w3"}},
	} {
		_, err = priorities.Set(ctx, "", bad, 1)
		require.ErrorAs(t, err, new(ErrInvalidPriorities), "%v", bad)
	}

	// A chosen item deleted later still reads, untitled.
	_, err = db.Exec(`DELETE FROM work_items WHERE id='w1'`)
	require.NoError(t, err)
	loaded, err := priorities.Get(ctx, "2026-09-14")
	require.NoError(t, err)
	require.Equal(t, []WeeklyPriority{{Kind: PriorityWork, ID: "w1"}, {Kind: PriorityGoal, ID: "g", Title: "Goal"}}, loaded.Items)
	next, err := priorities.Get(ctx, "2026-09-20")
	require.NoError(t, err)
	require.Empty(t, next.Items)
}
