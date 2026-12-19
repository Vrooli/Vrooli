package workspace

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/schedule"
)

// A workspace that never set hours works Monday to Friday 09:00-18:00. An
// owner who saves every day off keeps every day off: the two never merge.
func TestWeeklyHoursDefaultWeekStaysDistinctFromEveryDayOff(t *testing.T) {
	db := workspaceTestDB(t)
	repo := NewSQLiteRepository(db, schedule.System())
	svc := NewService(repo)
	ctx := workspaceTestContext("owner-a")

	fresh, err := svc.ListAvailability(ctx)
	require.NoError(t, err)
	require.True(t, fresh.DefaultHours)
	require.Len(t, fresh.Windows, 5)
	for i, window := range fresh.Windows {
		require.Equal(t, i+1, window.Weekday, "Monday to Friday, weekends off")
		require.Equal(t, [2]int{540, 1080}, [2]int{window.StartMinute, window.EndMinute})
	}
	profile, err := svc.Get(ctx)
	require.NoError(t, err)
	require.Equal(t, 540, profile.DailyCapacityMinutes, "capacity follows the default day")

	cleared, err := svc.ReplaceAvailability(ctx, AvailabilityInput{ExpectedRevision: profile.Revision})
	require.NoError(t, err, "saving every day off is a valid week")
	require.False(t, cleared.DefaultHours)
	require.Empty(t, cleared.Windows)
	hours, err := ReadWeeklyHours(ctx, db, "owner-a")
	require.NoError(t, err)
	require.Equal(t, WeeklyHours{}, hours, "cleared hours never fall back to the default week")
	profile, err = svc.Get(ctx)
	require.NoError(t, err)
	require.Equal(t, 0, profile.DailyCapacityMinutes)
	require.Equal(t, 60, profile.ReserveMinutes, "the reserve is kept for when hours return")

	other, err := svc.ListAvailability(workspaceTestContext("owner-b"))
	require.NoError(t, err)
	require.True(t, other.DefaultHours, "another owner's choice does not end this owner's default week")

	saved, err := svc.ReplaceAvailability(ctx, AvailabilityInput{ExpectedRevision: profile.Revision,
		Windows: []AvailabilityWindow{{ID: "sat", Weekday: 6, StartMinute: 600, EndMinute: 720, Timezone: "UTC"}}})
	require.NoError(t, err)
	require.False(t, saved.DefaultHours)
	require.Len(t, saved.Windows, 1)
	_, err = svc.ReplaceAvailability(ctx, AvailabilityInput{ExpectedRevision: saved.Revision,
		Windows: []AvailabilityWindow{{ID: "short", Weekday: 1, StartMinute: 600, EndMinute: 630, Timezone: "UTC"}}})
	require.ErrorAs(t, err, new(ErrInvalidAvailability), "hours shorter than the reserve are still rejected")
}
