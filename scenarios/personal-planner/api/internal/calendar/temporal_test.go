package calendar

import (
	"personal-planner/internal/placement"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/databasetest"
	"github.com/vrooli/api-core/schedule"
)

func TestNativeEventsReserveElapsedTimeOnCivilGrid(t *testing.T) {
	db := databasetest.NewSQLite(t)
	_, err := db.Exec(Schema())
	require.NoError(t, err)
	owner := eventOwnerContext("f12-owner")
	repository := NewSQLiteRepository(db, schedule.System()).(EventRepository)
	ny, err := time.LoadLocation("America/New_York")
	require.NoError(t, err)
	for _, event := range []Event{
		{Title: "Fold", Timezone: ny.String(), Availability: "busy", StartAt: "2026-11-01T01:30:00-04:00", EndAt: "2026-11-01T01:30:00-05:00"},
		{Title: "Gap", Timezone: ny.String(), Availability: "busy", StartAt: "2026-03-08T01:45:00-05:00", EndAt: "2026-03-08T03:15:00-04:00"},
		{Title: "Adjacent", Timezone: ny.String(), Availability: "busy", StartAt: "2026-03-08T03:15:00-04:00", EndAt: "2026-03-08T03:45:00-04:00"},
		{Title: "All-day travel", Timezone: ny.String(), Availability: "busy", AllDay: true, StartDate: "2026-11-08", EndDateExclusive: "2026-11-09"},
		{Title: "Timed date-line travel", Timezone: "Pacific/Kiritimati", Availability: "busy", StartAt: "2026-11-12T00:15:00+14:00", EndAt: "2026-11-12T00:30:00+14:00"},
	} {
		_, err := repository.CreateEvent(owner, CreateEventInput{Event: event, IdempotencyKey: event.Title})
		require.NoError(t, err)
	}
	check := func(day string, zone *time.Location, spans []capacityInterval) {
		t.Helper()
		result, err := nativeBusy(owner, db, "f12-owner", day, zone)
		require.NoError(t, err)
		holds := make([]DayHold, 0, len(result))
		for _, hold := range result {
			require.Equal(t, SourcePlannerTasks, hold.source)
			holds = append(holds, hold.DayHold)
		}
		require.Equal(t, spans, placement.Merge(dayHoldIntervals(holds)))
	}
	check("2026-11-01", ny, []capacityInterval{{Start: 60, End: 120}})
	check("2026-03-08", ny, []capacityInterval{{Start: 105, End: 120}, {Start: 180, End: 225}})
	require.False(t, placement.Overlaps([]capacityInterval{{Start: 180, End: 195}}, 195, 225))
	for _, zone := range []string{"Pacific/Honolulu", "Pacific/Kiritimati"} {
		location, err := time.LoadLocation(zone)
		require.NoError(t, err)
		check("2026-11-08", location, []capacityInterval{{Start: 0, End: 1440}})
		busy, err := nativeBusy(owner, db, "f12-owner", "2026-11-09", location)
		require.NoError(t, err)
		require.Empty(t, busy)
	}
	farWest, err := time.LoadLocation("Etc/GMT+12")
	require.NoError(t, err)
	check("2026-11-10", farWest, []capacityInterval{{Start: 1335, End: 1350}})
}

func TestNativeRoutineResolvesDSTAndKeepsOccurrenceIdentity(t *testing.T) {
	db := databasetest.NewSQLite(t)
	_, err := db.Exec(Schema())
	require.NoError(t, err)
	repository := NewSQLiteRepository(db, schedule.System()).(*sqliteRepository)
	service := NewService(repository)
	ctx := t.Context()
	routine, err := service.CreateRoutine(ctx, CreateRoutineInput{
		Title: "Early lights", Kind: "fixed", Timezone: "America/New_York", StartDate: "2026-03-01", Weekdays: []int{7}, StartMinute: 150, DurationMinutes: 30,
	})
	require.NoError(t, err)
	occurrences := func(day string) []RoutineOccurrence {
		t.Helper()
		got, err := service.ListRoutineOccurrences(ctx, day, day)
		require.NoError(t, err)
		return got
	}
	spring := occurrences("2026-03-08")
	require.Len(t, spring, 1)
	require.Equal(t, "shifted_forward", spring[0].TemporalAdjustment)
	require.Equal(t, "2026-03-08T03:30:00-04:00", spring[0].StartAt.Format(time.RFC3339))
	require.Equal(t, 210, spring[0].StartMinute)
	require.NoError(t, service.RescheduleRoutineOccurrence(ctx, routine.ID, "2026-11-01", 90, routine.Revision))
	fold := occurrences("2026-11-01")
	require.Len(t, fold, 1)
	require.Equal(t, routine.ID, fold[0].RoutineID)
	require.Equal(t, "2026-11-01", fold[0].LocalDate)
	require.Equal(t, "earlier_fold", fold[0].TemporalAdjustment)
	require.Equal(t, "2026-11-01T01:30:00-04:00", fold[0].StartAt.Format(time.RFC3339))
	definitions, err := service.ListRoutines(ctx)
	require.NoError(t, err)
	require.Len(t, definitions, 1)
	require.NoError(t, service.SkipRoutineOccurrence(ctx, routine.ID, "2026-11-08", definitions[0].Revision))
	require.Empty(t, occurrences("2026-11-08"))
	require.Len(t, occurrences("2026-11-15"), 1)

	// A Tokyo routine projects into the previous day for a UTC schedule.
	_, err = service.CreateRoutine(ctx, CreateRoutineInput{
		Title: "Tokyo evening", Kind: "fixed", Timezone: "Asia/Tokyo", StartDate: "2026-11-02", Weekdays: []int{1}, StartMinute: 30, DurationMinutes: 20,
	})
	require.NoError(t, err)
	utc, err := repository.routineBusyOn(ctx, db, "2026-11-01", time.UTC)
	require.NoError(t, err)
	require.Contains(t, dayHoldIntervals(utc), capacityInterval{Start: 930, End: 950})
	titled := map[string]capacityInterval{}
	for _, hold := range utc {
		titled[hold.Title] = capacityInterval{Start: hold.Start, End: hold.End}
	}
	require.Equal(t, capacityInterval{Start: 930, End: 950}, titled["Tokyo evening"])
}
