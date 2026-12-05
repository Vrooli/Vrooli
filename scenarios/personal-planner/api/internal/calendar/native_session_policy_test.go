package calendar

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// [REQ:PLAN-P0-004] Native session rules govern ordinary previews and accepted occupancy.
func TestSavedSessionPolicyControlsPreviewAndStalesAffectedApply(t *testing.T) {
	db, svc, _ := setupScheduleTest(t)
	ctx := eventOwnerContext("owner")
	request := SchedulePreviewInput{LocalDate: tuesday, StartMinutes: 540, WorkItemIDs: []string{"work-1"}}
	legacy, err := svc.PreviewSchedule(ctx, request)
	require.NoError(t, err)
	require.Len(t, legacy.Placements, 1)
	require.Equal(t, 90, legacy.Placements[0].DurationMinutes)
	_, err = db.Exec(`INSERT INTO work_session_policies VALUES('work-1',1,1,1,25,25,35,5,1)`)
	require.NoError(t, err)
	_, err = svc.ApplyScheduleProposal(ctx, ApplyScheduleProposalInput{ProposalID: legacy.ID, ExpectedRevision: legacy.BaseRevision, IdempotencyKey: "legacy"})
	require.ErrorAs(t, err, new(ErrStaleSessionPolicy))

	manual, err := svc.Preview(ctx, PreviewInput{WorkItemID: "work-1", LocalDate: tuesday, StartMinutes: 540, DurationMinutes: 36})
	require.NoError(t, err)
	require.Equal(t, "blocked", manual.State)
	require.Contains(t, manual.Reason, "35-minute maximum")
	manual, err = svc.Preview(ctx, PreviewInput{WorkItemID: "work-1", LocalDate: tuesday, StartMinutes: 540, DurationMinutes: 25})
	require.NoError(t, err)
	require.Equal(t, "feasible", manual.State)
	require.Equal(t, 5, manual.SetupMinutes)

	preview, err := svc.PreviewSchedule(ctx, request)
	require.NoError(t, err)
	require.Equal(t, "feasible", preview.State)
	require.Len(t, preview.Placements, 4)
	for i, placement := range preview.Placements {
		require.Equal(t, 540+30*i, placement.StartMinutes)
		require.Equal(t, 5, placement.SetupMinutes)
		require.Equal(t, []int{25, 25, 25, 15}[i], placement.DurationMinutes)
	}
	request.WorkPolicies = []ScheduleWorkPolicy{{WorkItemID: "work-1", MinimumChunkMinutes: 15, SetupMinutes: 5}}
	_, err = svc.PreviewSchedule(ctx, request)
	require.ErrorAs(t, err, new(ErrSessionPolicy))
	request.WorkPolicies = []ScheduleWorkPolicy{{WorkItemID: "work-1", MinimumChunkMinutes: 30, SetupMinutes: 7}}
	stricter, err := svc.PreviewSchedule(ctx, request)
	require.NoError(t, err)
	for _, placement := range stricter.Placements {
		if placement.State == "feasible" {
			require.GreaterOrEqual(t, placement.DurationMinutes, 30)
			require.LessOrEqual(t, placement.DurationMinutes, 35)
			require.Equal(t, 7, placement.SetupMinutes)
		}
	}
	request.WorkPolicies = nil

	_, err = db.Exec(`UPDATE work_session_policies SET allow_short_final=0,revision=2 WHERE work_item_id='work-1'`)
	require.NoError(t, err)
	_, err = svc.ApplyProposal(ctx, ApplyProposalInput{ProposalID: manual.ID, ExpectedRevision: manual.BaseRevision, IdempotencyKey: "single-stale"})
	require.ErrorAs(t, err, new(ErrStaleSessionPolicy))
	apply := ApplyScheduleProposalInput{ProposalID: preview.ID, ExpectedRevision: preview.BaseRevision, IdempotencyKey: "batch-stale", SelectedWorkItemIDs: []string{"work-1"}}
	_, err = svc.ApplyScheduleProposal(ctx, apply)
	require.ErrorAs(t, err, new(ErrStaleSessionPolicy))
	assertDaySchedule(t, svc, ctx, tuesday, 0, 0, 0, 420)

	updated, err := svc.PreviewSchedule(ctx, request)
	require.NoError(t, err)
	require.Equal(t, "feasible", updated.State)
	require.Len(t, updated.Placements, 3)
	apply.ProposalID, apply.ExpectedRevision, apply.IdempotencyKey = updated.ID, updated.BaseRevision, "current"
	allocations, err := svc.ApplyScheduleProposal(ctx, apply)
	require.NoError(t, err)
	require.Len(t, allocations, 3)
	assertDaySchedule(t, svc, ctx, tuesday, 90, 0, 105, 315)
	for _, a := range allocations {
		require.GreaterOrEqual(t, a.DurationMinutes, 25)
		require.LessOrEqual(t, a.DurationMinutes, 35)
		require.Equal(t, 5, a.SetupMinutes)
	}
	t.Log("saved 25/25/35+5 rules produced preferred chunks and a 15-minute final session; changing short-final permission staled both previews and produced three legal larger sessions")
}
