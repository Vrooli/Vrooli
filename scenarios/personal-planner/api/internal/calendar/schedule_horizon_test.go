package calendar

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
)

const thursday = "2026-12-03"

func TestScheduleHorizonUsesIndependentDurableDayConstraints(t *testing.T) {
	db, svc, _ := setupScheduleTest(t)
	ctx := eventOwnerContext("owner")
	_, err := db.Exec(`INSERT INTO actor_availability_rules VALUES
		('owner','tue',2,540,720,'UTC','','',0,1),('owner','wed',3,540,720,'UTC','','',0,1),
		('owner','thu',4,540,720,'UTC','','',0,1);`)
	require.NoError(t, err)
	request := SchedulePreviewInput{LocalDate: tuesday, StartMinutes: 660, HorizonDays: 3, WorkItemIDs: []string{"work-1", "work-2"}}
	p, err := svc.PreviewSchedule(ctx, request)
	require.NoError(t, err)
	require.Equal(t, thursday, p.HorizonEnd)
	require.Equal(t, "feasible", p.State)
	require.Equal(t, "work-1", p.Placements[0].WorkItemID)
	require.Equal(t, wednesday, p.Placements[0].LocalDate)
	require.Equal(t, 540, p.Placements[0].StartMinutes)
	require.Equal(t, tuesday, p.Placements[1].LocalDate)
	require.Equal(t, 660, p.Placements[1].StartMinutes)
	var guard string
	require.NoError(t, db.QueryRow(`SELECT constraint_digest FROM calendar_proposal_days WHERE proposal_id=?`, p.ID).Scan(&guard))
	require.Equal(t, rangeProposalLegacyDigest, guard)
	checkCount := func(want int) {
		t.Helper()
		rangeResult, err := svc.ListRange(ctx, tuesday, thursday)
		require.NoError(t, err)
		require.Len(t, rangeResult.Allocations, want)
	}
	checkCount(0)

	// A changed day invalidates this range even if its rows were not selected.
	_, err = db.Exec(`INSERT INTO actor_availability_exceptions VALUES
		('owner','life','2026-12-03',540,600,'protected','New fact',1);`)
	require.NoError(t, err)
	apply := ApplyScheduleProposalInput{ProposalID: p.ID, ExpectedRevision: p.BaseRevision, IdempotencyKey: "apply-range", SelectedWorkItemIDs: []string{"work-1"}}
	_, err = svc.ApplyScheduleProposal(ctx, apply)
	require.ErrorAs(t, err, new(ErrStaleProposalConstraints))
	require.ErrorContains(t, err, thursday)

	p, err = svc.PreviewSchedule(ctx, request)
	require.NoError(t, err)
	apply.ProposalID, apply.ExpectedRevision = p.ID, p.BaseRevision
	apply.SelectedWorkItemIDs = []string{"work-1", "work-2", "invalid"}
	_, err = svc.ApplyScheduleProposal(ctx, apply)
	require.ErrorAs(t, err, new(ErrInvalidAllocation))
	checkCount(0)

	apply.SelectedWorkItemIDs = []string{"work-1"}
	accepted, err := svc.ApplyScheduleProposal(ctx, apply)
	require.NoError(t, err)
	require.Len(t, accepted, 1)
	require.Equal(t, "work-1", accepted[0].WorkItemID)
	require.Equal(t, wednesday, accepted[0].LocalDate)
	replay, err := svc.ApplyScheduleProposal(ctx, apply)
	require.NoError(t, err)
	require.Equal(t, accepted, replay)
	checkCount(1)
	_, err = svc.UndoProposal(ctx, UndoProposalInput{ProposalID: p.ID, IdempotencyKey: "undo-range"})
	require.NoError(t, err)
	checkCount(0)
}

func TestInteractiveScheduleBoundsAndStableCandidateOrder(t *testing.T) {
	db, svc, _ := setupScheduleTest(t)
	ctx := eventOwnerContext("owner")
	tx, err := db.BeginTx(ctx, nil)
	require.NoError(t, err)
	defer tx.Rollback()
	ids := make([]string, 200)
	for i := range ids {
		ids[i] = fmt.Sprintf("horizon-%03d", i)
		_, err := tx.Exec(`INSERT INTO work_items(id,title,remaining_minutes,original_estimate_minutes,created_at,updated_at)
			VALUES(?,?,15,15,'2026-11-30T09:00:00Z','2026-11-30T09:00:00Z')`, ids[i], ids[i])
		require.NoError(t, err)
	}
	require.NoError(t, tx.Commit())
	request := SchedulePreviewInput{LocalDate: tuesday, StartMinutes: 540, HorizonDays: 28, WorkItemIDs: ids}
	p, err := svc.PreviewSchedule(ctx, request)
	require.NoError(t, err)
	require.Equal(t, "2026-12-28", p.HorizonEnd)
	require.Len(t, p.Placements, len(ids))
	for i, place := range p.Placements {
		require.Equal(t, ids[i], place.WorkItemID)
		require.Equal(t, "feasible", place.State)
	}
	require.Greater(t, p.Placements[len(ids)-1].LocalDate, p.LocalDate)
	request.HorizonDays = 29
	_, err = svc.PreviewSchedule(ctx, request)
	require.ErrorAs(t, err, new(ErrInvalidAllocation))
	request.HorizonDays, request.WorkItemIDs = 28, append(ids, "another")
	_, err = svc.PreviewSchedule(ctx, request)
	require.ErrorAs(t, err, new(ErrInvalidAllocation))
}
