package calendar

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/schedule"
)

// [REQ:PLAN-P0-004] T03 keeps earlier accepted occupancy against the remaining-day cap.
func TestF01RemainingTodayDebitsEarlierAcceptedOccupancy(t *testing.T) {
	db, _, _ := setupScheduleTest(t)
	ctx := eventOwnerContext("owner")
	const date = "2026-11-30"
	_, err := db.Exec(`
		INSERT INTO actor_planning_profiles VALUES('owner','default','America/New_York','monday',240,60,25,1,0);
		INSERT INTO actor_availability_rules VALUES('owner','monday',1,540,900,'America/New_York','','',0,1);
		INSERT INTO calendar_allocations VALUES ('earlier','work-1','2026-11-30',540,120,'accepted','2026-11-30T12:00:00Z');
		INSERT INTO calendar_allocations VALUES ('later','work-2','2026-11-30',780,60,'accepted','2026-11-30T12:00:00Z');
	`)
	require.NoError(t, err)
	clock := schedule.NewFake(time.Date(2026, 11, 30, 17, 0, 0, 0, time.UTC))
	repo := NewSQLiteRepository(db, clock)
	day, err := repo.ListToday(ctx, "")
	require.NoError(t, err)
	require.Equal(t, CapacityTotals{
		AvailabilityMinutes: 360, PotentialCapacityMinutes: 240, ReserveMinutes: 60,
		AllocatableBudgetMinutes: 180, PlannedOccupancyMinutes: 180, UnallocatedRoomMinutes: 60,
		TimedOccupancyMinutes: 180, DailyCapMinutes: 240,
	}, day.WholeDay)
	require.NotNil(t, day.RemainingToday)
	require.Equal(t, CapacityTotals{
		AvailabilityMinutes: 180, PotentialCapacityMinutes: 120, ReserveMinutes: 60,
		AllocatableBudgetMinutes: 60, PlannedOccupancyMinutes: 60, UnallocatedRoomMinutes: 60,
		TimedOccupancyMinutes: 60, ElapsedOccupancyMinutes: 120, DailyCapMinutes: 240,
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
		dailyCap: 240, configuredReserve: 60, windows: []capacityInterval{{540, 900}},
		allocations: []Allocation{{StartMinutes: 600, SetupMinutes: 10, DurationMinutes: 30}},
	}
	remaining := day.remaining(605)
	require.Equal(t, 5, remaining.elapsedOccupied)
	require.Equal(t, 35, remaining.timed)
	require.Equal(t, 175, remaining.available)
	require.Equal(t, 605, remaining.allocations[0].StartMinutes)
	require.Equal(t, 5, remaining.allocations[0].SetupMinutes)
	require.Equal(t, 30, remaining.allocations[0].DurationMinutes)
}
