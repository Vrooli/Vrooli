package calendar

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// Hours drive what Planner proposes. They never veto a time the owner chose:
// only time that is already taken refuses an owner placement.
func TestHoursShapeProposalsButNeverVetoTheOwnersPlacement(t *testing.T) {
	_, svc, _ := setupScheduleTest(t)
	ctx := eventOwnerContext("owner")
	const thursday, sunday = "2026-12-03", "2026-12-06" // default week: Thursday 09:00-18:00, Sunday off

	early, err := svc.Create(ctx, CreateInput{WorkItemID: "work-1", LocalDate: thursday, StartMinutes: 435, DurationMinutes: 60})
	require.NoError(t, err, "07:15 is before the day's hours but the owner chose it")
	require.Equal(t, 435, early.StartMinutes)
	_, err = svc.Create(ctx, CreateInput{WorkItemID: "work-2", LocalDate: sunday, Dated: true, DurationMinutes: 40})
	require.NoError(t, err, "a day off still takes a reservation the owner chose")

	_, err = svc.Create(ctx, CreateInput{WorkItemID: "work-1", LocalDate: thursday, StartMinutes: 450, DurationMinutes: 30})
	var conflict ErrAllocationConflict
	require.ErrorAs(t, err, &conflict, "taken time still refuses")
	require.Empty(t, conflict.Reason, "a plain overlap")
	_, err = svc.Create(ctx, CreateInput{WorkItemID: "work-1", LocalDate: thursday, StartMinutes: 1430, DurationMinutes: 30})
	require.ErrorAs(t, err, new(ErrInvalidAllocation), "a session cannot run past its day")

	offDay, err := svc.Preview(ctx, PreviewInput{WorkItemID: "work-1", LocalDate: sunday, StartMinutes: 600, DurationMinutes: 30})
	require.NoError(t, err)
	require.Equal(t, "blocked", offDay.State, "Planner does not propose a day off")
	require.NotEmpty(t, offDay.Reason)
	workday, err := svc.Preview(ctx, PreviewInput{WorkItemID: "work-1", LocalDate: thursday, StartMinutes: 600, DurationMinutes: 30})
	require.NoError(t, err)
	require.Equal(t, "feasible", workday.State)
}

// A reservation in the past that was not done no longer holds its minutes:
// the work needs a place again, as the "To schedule" tray shows it.
func TestSuggestSlotsPlacesWorkWhoseOnlyReservationHasPassed(t *testing.T) {
	db, svc, _ := setupScheduleTest(t) // today is Monday 2026-11-30
	ctx := eventOwnerContext("owner")
	_, err := db.Exec(`INSERT INTO calendar_allocations(id,work_item_id,local_date,start_minutes,duration_minutes,state,created_at)
		VALUES('slipped','work-1','2026-11-27',600,90,'accepted','2026-11-26T12:00:00Z')`)
	require.NoError(t, err)

	result, err := svc.SuggestSlots(ctx, SuggestSlotsInput{Items: []SlotRequest{{WorkItemID: "work-1", DurationMinutes: 60}}})
	require.NoError(t, err)
	require.Empty(t, result.Suggestions[0].BlockedReason)
	require.NotEmpty(t, result.Suggestions[0].Slots)

	_, err = svc.Create(ctx, CreateInput{WorkItemID: "work-1", LocalDate: "2026-11-30", Dated: true, DurationMinutes: 90})
	require.NoError(t, err, "the slipped 90 minutes can be placed again")
	result, err = svc.SuggestSlots(ctx, SuggestSlotsInput{Items: []SlotRequest{{WorkItemID: "work-1", DurationMinutes: 60}}})
	require.NoError(t, err)
	require.Contains(t, result.Suggestions[0].BlockedReason, "0 minutes still to place", "today's reservation holds its minutes")
}
