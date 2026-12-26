package calendar

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/schedule"
)

// [REQ:PLAN-P0-004] T03 remaining capacity follows the hours left in the day
// (D2: no separate daily cap) and reports earlier accepted occupancy.
func TestF01RemainingTodayFollowsRemainingHours(t *testing.T) {
	db, _, _ := setupScheduleTest(t)
	ctx := eventOwnerContext("owner")
	const date = "2026-11-30"
	_, err := db.Exec(`
		INSERT INTO actor_planning_profiles(owner_subject,id,timezone,week_start,daily_capacity_minutes,reserve_minutes,focus_session_minutes,revision,updated_at) VALUES('owner','default','America/New_York','monday',240,60,25,1,0);
		INSERT INTO actor_availability_rules VALUES('owner','monday',1,540,900,'America/New_York','','',0,1);
		INSERT INTO calendar_allocations VALUES ('earlier','work-1','2026-11-30',540,120,'accepted','2026-11-30T12:00:00Z');
		INSERT INTO calendar_allocations VALUES ('later','work-2','2026-11-30',780,60,'accepted','2026-11-30T12:00:00Z');
	`)
	require.NoError(t, err)
	clock := schedule.NewFake(time.Date(2026, 11, 30, 17, 0, 0, 0, time.UTC))
	repo := NewSQLiteRepository(db, clock)
	day, err := repo.ListToday(ctx, "")
	require.NoError(t, err)
	// The stored profile still says 240; capacity ignores it.
	require.Equal(t, CapacityTotals{
		AvailabilityMinutes: 360, PotentialCapacityMinutes: 360, ReserveMinutes: 60,
		AllocatableBudgetMinutes: 300, PlannedOccupancyMinutes: 180, SafeSpareMinutes: 120, UnallocatedRoomMinutes: 180,
		TimedOccupancyMinutes: 180,
	}, day.WholeDay)
	require.NotNil(t, day.RemainingToday)
	require.Equal(t, CapacityTotals{
		AvailabilityMinutes: 180, PotentialCapacityMinutes: 180, ReserveMinutes: 60,
		AllocatableBudgetMinutes: 120, PlannedOccupancyMinutes: 60, SafeSpareMinutes: 60, UnallocatedRoomMinutes: 120,
		TimedOccupancyMinutes: 60, ElapsedOccupancyMinutes: 120,
	}, *day.RemainingToday)
	t.Logf("remaining today at noon in America/New_York %+v", *day.RemainingToday)

	forecast, err := ReadForecastDay(ctx, db, clock, date, nil)
	require.NoError(t, err)
	require.Equal(t, day.RemainingToday.AllocatableBudgetMinutes, forecast.AvailableMinutes)
	require.Equal(t, day.RemainingToday.SafeSpareMinutes, forecast.FreeMinutes)
	require.Len(t, forecast.Reservations, 1)
	require.Equal(t, "later", forecast.Reservations[0].ID)

	// Dated demand remains until the user explicitly completes it.
	_, err = db.Exec(`INSERT INTO calendar_allocations VALUES ('dated','work-2','2026-11-30',-1,20,'accepted','2026-11-30T12:00:00Z');`)
	require.NoError(t, err)
	day, err = repo.ListToday(ctx, date)
	require.NoError(t, err)
	require.Equal(t, 20, day.RemainingToday.DatedDemandMinutes)
	require.Equal(t, 80, day.RemainingToday.PlannedOccupancyMinutes)
	_, err = db.Exec(`UPDATE work_items SET status='complete' WHERE id='work-2';`)
	require.NoError(t, err)
	day, err = repo.ListToday(ctx, date)
	require.NoError(t, err)
	require.Equal(t, 20, day.WholeDay.DatedDemandMinutes)
	require.Zero(t, day.RemainingToday.DatedDemandMinutes)
	require.Equal(t, 60, day.RemainingToday.PlannedOccupancyMinutes)

	// The empty date follows the planner's local day across UTC midnight.
	clock = schedule.NewFake(time.Date(2026, 12, 1, 0, 30, 0, 0, time.UTC))
	day, err = NewSQLiteRepository(db, clock).ListToday(ctx, "")
	require.NoError(t, err)
	require.Len(t, day.Allocations, 3)
	require.NotNil(t, day.RemainingToday)
	require.Zero(t, day.RemainingToday.PotentialCapacityMinutes)
}

func TestRemainingOccupancyClipsInProgressSetup(t *testing.T) {
	day := daySchedule{
		configuredReserve: 60, windows: []capacityInterval{{Start: 540, End: 900}},
		allocations: []Allocation{{StartMinutes: 600, SetupMinutes: 10, DurationMinutes: 30}},
	}
	remaining := day.remaining(605)
	require.Equal(t, 5, remaining.elapsedOccupied)
	require.Equal(t, 35, remaining.timed)
	// The hours left after 10:05 (295 min) less the buffer.
	require.Equal(t, 235, remaining.available)
	require.Equal(t, 605, remaining.allocations[0].StartMinutes)
	require.Equal(t, 5, remaining.allocations[0].SetupMinutes)
	require.Equal(t, 30, remaining.allocations[0].DurationMinutes)
}

// Calendar days follow the workspace week: the default week until the owner
// saves hours, then exactly what they saved, even every day off.
func TestDayHoursFollowTheDefaultWeekUntilTheOwnerSavesHours(t *testing.T) {
	db, _, _ := setupScheduleTest(t)
	ctx := eventOwnerContext("owner")
	_, err := db.Exec(`INSERT INTO actor_planning_profiles(owner_subject,id,timezone,week_start,daily_capacity_minutes,reserve_minutes,focus_session_minutes,revision,updated_at) VALUES('owner','default','UTC','monday',0,60,25,1,0)`)
	require.NoError(t, err)
	hours := func(date string) []capacityInterval {
		day, err := readAvailability(ctx, db, "owner", date, nil)
		require.NoError(t, err)
		return day.availability
	}
	require.Equal(t, []capacityInterval{{Start: 540, End: 1080}}, hours("2026-11-30"), "Monday: default 09:00-18:00")
	require.Empty(t, hours("2026-12-05"), "Saturday: off by default")

	_, err = db.Exec(`INSERT INTO actor_weekly_hours_state(owner_subject,id,set_at) VALUES('owner','default',1)`)
	require.NoError(t, err)
	require.Empty(t, hours("2026-11-30"), "every day off stays off")
}
