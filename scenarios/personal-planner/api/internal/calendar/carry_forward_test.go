package calendar

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// Carry-forward without a start takes the target day's first open slot, the
// one SuggestSlots ranks best, instead of keeping an hour that may be taken.
func TestCarryForwardWithoutAStartTakesTheFirstOpenSlot(t *testing.T) {
	_, svc, _ := setupScheduleTest(t) // Monday 2026-11-30 08:00 UTC, default week
	ctx := eventOwnerContext("owner")
	const tuesday, wednesday, saturday = "2026-12-01", "2026-12-02", "2026-12-05"
	slipped, err := svc.Create(ctx, CreateInput{WorkItemID: "work-1", LocalDate: tuesday, StartMinutes: 540, DurationMinutes: 60})
	require.NoError(t, err)
	_, err = svc.Create(ctx, CreateInput{WorkItemID: "work-2", LocalDate: wednesday, StartMinutes: 540, DurationMinutes: 40})
	require.NoError(t, err, "Wednesday 09:00 is taken")

	suggested, err := svc.SuggestSlots(ctx, SuggestSlotsInput{FromDate: wednesday, HorizonDays: 1, Items: []SlotRequest{{DurationMinutes: 60}}})
	require.NoError(t, err)
	require.NotEmpty(t, suggested.Suggestions[0].Slots)
	best := suggested.Suggestions[0].Slots[0]

	_, err = svc.CarryForward(ctx, CarryForwardInput{AllocationID: slipped.ID, TargetLocalDate: saturday})
	var conflict ErrAllocationConflict
	require.ErrorAs(t, err, &conflict, "a day off has no open slot")
	require.Contains(t, conflict.Reason, "no open 60-minute slot")

	carried, err := svc.CarryForward(ctx, CarryForwardInput{AllocationID: slipped.ID, TargetLocalDate: wednesday})
	require.NoError(t, err)
	require.Equal(t, best.StartMinutes, carried.StartMinutes, "the same slot SuggestSlots ranks best")
	require.Greater(t, carried.StartMinutes, 540, "the taken hour is skipped")
	require.Equal(t, 60, carried.DurationMinutes)
	require.False(t, carried.Dated)
}

func TestCarryForwardKeepsAChosenStartAndDateOnlyReservations(t *testing.T) {
	_, svc, _ := setupScheduleTest(t)
	ctx := eventOwnerContext("owner")
	timed, err := svc.Create(ctx, CreateInput{WorkItemID: "work-1", LocalDate: "2026-12-01", StartMinutes: 540, DurationMinutes: 30})
	require.NoError(t, err)
	chosen, err := svc.CarryForward(ctx, CarryForwardInput{AllocationID: timed.ID, TargetLocalDate: "2026-12-02", StartMinutes: new(420)})
	require.NoError(t, err)
	require.Equal(t, 420, chosen.StartMinutes, "the owner's start is kept, even before the day's hours")

	dated, err := svc.Create(ctx, CreateInput{WorkItemID: "work-2", LocalDate: "2026-12-01", Dated: true, DurationMinutes: 40})
	require.NoError(t, err)
	carried, err := svc.CarryForward(ctx, CarryForwardInput{AllocationID: dated.ID, TargetLocalDate: "2026-12-03"})
	require.NoError(t, err)
	require.True(t, carried.Dated, "a date-only reservation stays date-only")
	require.Zero(t, carried.StartMinutes)
}
