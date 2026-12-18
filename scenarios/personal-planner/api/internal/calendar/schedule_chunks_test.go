package calendar

import (
	"database/sql"
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
)

func seedF03Gaps(t *testing.T, db *sql.DB) {
	t.Helper()
	_, err := db.Exec(`INSERT INTO actor_planning_profiles VALUES('owner','default','UTC','monday',90,0,25,1,0)`)
	require.NoError(t, err)
	for i := range 6 {
		start := 547 + i*30
		_, err := db.Exec(`INSERT INTO actor_availability_rules VALUES('owner',?,2,?,?,'UTC','','',0,1)`, fmt.Sprintf("gap-%d", i), start, start+15)
		require.NoError(t, err)
	}
}

// [REQ:PLAN-P0-004] F03/T05 proves hard chunk and setup constraints through preview and apply.
func TestScheduleF03SixGapsHonorChunkAndSetupPolicies(t *testing.T) {
	db, svc, _ := setupScheduleTest(t)
	ctx := eventOwnerContext("owner")
	seedF03Gaps(t, db)

	preview := func(work string, minimum, setup int) ScheduleProposal {
		t.Helper()
		p, err := svc.PreviewSchedule(ctx, SchedulePreviewInput{LocalDate: tuesday, StartMinutes: 540,
			WorkItemIDs: []string{work}, WorkPolicies: []ScheduleWorkPolicy{{WorkItemID: work, MinimumChunkMinutes: minimum, SetupMinutes: setup}}})
		require.NoError(t, err)
		return p
	}
	blocked := preview("work-1", 0, 0)
	require.Equal(t, "blocked", blocked.State)
	require.Len(t, blocked.Placements, 1)
	require.Contains(t, blocked.Placements[0].Reason, "90 work minutes must stay in one session")
	require.Contains(t, blocked.Placements[0].Reason, "longest usable interval is 15 minutes")
	blocked = preview("work-1", 25, 0)
	require.Equal(t, "blocked", blocked.State)
	require.Contains(t, blocked.Placements[0].Reason, "Minimum chunk: 25 minutes")
	require.Contains(t, blocked.Placements[0].Reason, "longest usable interval is 15 minutes")
	blocked = preview("work-1", 15, 5)
	require.Equal(t, "blocked", blocked.State)
	require.Contains(t, blocked.Placements[0].Reason, "5 minutes of setup per session")

	p := preview("work-1", 15, 0)
	require.Equal(t, "feasible", p.State)
	require.Len(t, p.Placements, 6)
	for index, placement := range p.Placements {
		require.Equal(t, "work-1", placement.WorkItemID)
		require.Equal(t, 547+index*30, placement.StartMinutes)
		require.Equal(t, 15, placement.DurationMinutes)
	}
	assertDaySchedule(t, svc, ctx, tuesday, 0, 0, 0, 90)
	apply := ApplyScheduleProposalInput{ProposalID: p.ID, ExpectedRevision: p.BaseRevision, IdempotencyKey: "accept-chunks", SelectedWorkItemIDs: []string{"work-1"}}
	accepted, err := svc.ApplyScheduleProposal(ctx, apply)
	require.NoError(t, err)
	require.Len(t, accepted, 6)
	assertDaySchedule(t, svc, ctx, tuesday, 90, 0, 90, 0)
	replay, err := svc.ApplyScheduleProposal(ctx, apply)
	require.NoError(t, err)
	require.Equal(t, accepted, replay)
	undone, err := svc.UndoProposal(ctx, UndoProposalInput{ProposalID: p.ID, IdempotencyKey: "undo-chunks"})
	require.NoError(t, err)
	require.Len(t, undone.Allocations, 6)
	assertDaySchedule(t, svc, ctx, tuesday, 0, 0, 0, 90)

	// Setup consumes the same six gaps but never inflates active effort. The
	// partial preview reports 30 unscheduled minutes from the original demand.
	p = preview("work-1", 10, 5)
	require.Equal(t, "partial", p.State)
	require.Len(t, p.Placements, 7)
	require.Contains(t, p.Placements[6].Reason, "30 work minutes remain unplaced")
	apply.ProposalID, apply.ExpectedRevision, apply.IdempotencyKey = p.ID, p.BaseRevision, "accept-with-setup"
	accepted, err = svc.ApplyScheduleProposal(ctx, apply)
	require.NoError(t, err)
	require.Len(t, accepted, 6)
	for _, block := range accepted {
		require.Equal(t, 10, block.DurationMinutes)
		require.Equal(t, 5, block.SetupMinutes)
	}
	assertDaySchedule(t, svc, ctx, tuesday, 60, 0, 90, 0)
	t.Log("Six 15-minute gaps: indivisible blocked, 15-minute chunks fit, 25-minute minimum blocked, 15+5 setup blocked, 10+5 setup accepts 60 work minutes and reports 30 unplaced")
}

func TestScheduleChunksDistributesMinimumBeforeTopUp(t *testing.T) {
	chunks, effort := chooseDayChunks([]capacityInterval{{540, 560}, {580, 600}}, 40, 32, 15, 0, false)
	require.Equal(t, 32, effort)
	require.Equal(t, []capacityInterval{{540, 557}, {580, 595}}, chunks)
	chunks, effort = chooseDayChunks([]capacityInterval{{540, 1025}}, 485, 480, 480, 5, false)
	require.Equal(t, 480, effort)
	require.Equal(t, []capacityInterval{{540, 1020}}, chunks)
}
