package calendar

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// [REQ:PLAN-P0-004] F03 / T05: a day of six separate 15-minute gaps (90
// minutes in total) distinguishes an indivisible task, useful 15-minute
// chunks and a blocked 25-minute minimum. Setup occupies the calendar
// independently of work effort, and every refusal names the longest usable
// interval and the chunk rule rather than total hours alone.
func TestScheduleF03SixGapsHonorChunkAndSetupPolicies(t *testing.T) {
	db, svc, _ := setupScheduleTest(t)
	ctx := eventOwnerContext("owner")
	_, err := db.Exec(`INSERT INTO actor_planning_profiles(owner_subject,id,timezone,week_start,daily_capacity_minutes,reserve_minutes,focus_session_minutes,revision,updated_at) VALUES('owner','default','UTC','monday',480,0,45,1,0)`)
	require.NoError(t, err)
	for i, start := range []int{540, 570, 600, 630, 660, 690} {
		_, err := db.Exec(`INSERT INTO actor_availability_rules VALUES('owner',?,2,?,?,'UTC','','',0,1)`, "gap-"+string(rune('a'+i)), start, start+15)
		require.NoError(t, err)
	}
	assertDaySchedule(t, svc, ctx, tuesday, 0, 0, 0, 90)

	preview := func(minimum, setup int) ScheduleProposal {
		t.Helper()
		proposal, err := svc.PreviewSchedule(ctx, SchedulePreviewInput{LocalDate: tuesday, StartMinutes: 0, HorizonDays: 1,
			WorkItemIDs: []string{"work-1"}, WorkPolicies: []ScheduleWorkPolicy{{WorkItemID: "work-1", MinimumChunkMinutes: minimum, SetupMinutes: setup}}})
		require.NoError(t, err)
		return proposal
	}
	feasible := func(p ScheduleProposal) (placed []ProposedPlacement, refused []ProposedPlacement) {
		for _, placement := range p.Placements {
			if placement.State == "feasible" {
				placed = append(placed, placement)
			} else {
				refused = append(refused, placement)
			}
		}
		return placed, refused
	}

	// 90 indivisible minutes cannot fit any 15-minute gap.
	placed, refused := feasible(preview(0, 0))
	require.Empty(t, placed)
	require.Len(t, refused, 1)
	require.Contains(t, refused[0].Reason, "must stay in one session")
	require.Contains(t, refused[0].Reason, "longest usable interval is 15 minutes")

	// A 25-minute minimum chunk cannot fit either.
	placed, refused = feasible(preview(25, 0))
	require.Empty(t, placed)
	require.Contains(t, refused[0].Reason, "Minimum chunk: 25 minutes")
	require.Contains(t, refused[0].Reason, "longest usable interval is 15 minutes")

	// Useful 15-minute chunks fill all six gaps.
	placed, refused = feasible(preview(15, 0))
	require.Empty(t, refused)
	require.Len(t, placed, 6)
	for i, placement := range placed {
		require.Equal(t, [3]int{540 + 30*i, 15, 0}, [3]int{placement.StartMinutes, placement.DurationMinutes, placement.SetupMinutes})
	}

	// 15 active minutes plus five of setup need 20 and fit nowhere.
	placed, refused = feasible(preview(15, 5))
	require.Empty(t, placed)
	require.Contains(t, refused[0].Reason, "with 5 minutes of setup")

	// Ten active minutes plus five of setup fill every gap: 90 minutes of
	// occupancy carry only 60 minutes of work, and 30 stay unplaced.
	withSetup := preview(10, 5)
	placed, refused = feasible(withSetup)
	require.Len(t, placed, 6)
	for _, placement := range placed {
		require.Equal(t, [2]int{10, 5}, [2]int{placement.DurationMinutes, placement.SetupMinutes})
	}
	require.Len(t, refused, 1)
	require.Contains(t, refused[0].Reason, "30 work minutes remain unplaced")
	require.NotEqual(t, "feasible", withSetup.State, "no unqualified everything-fits claim")
	allocations, err := svc.ApplyScheduleProposal(ctx, ApplyScheduleProposalInput{ProposalID: withSetup.ID, ExpectedRevision: withSetup.BaseRevision, IdempotencyKey: "f03-setup"})
	require.NoError(t, err)
	require.Len(t, allocations, 6)
	assertDaySchedule(t, svc, ctx, tuesday, 60, 0, 90, 0)
}
