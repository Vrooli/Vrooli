package shopper

import (
	"context"
	"deployment-manager/shared"
	"errors"
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
	ramp "github.com/vrooli/vrooli/packages/delivery-ramp-go"
)

func TestRepairLimitSurvivesRestartsAndNeedsFreshEvidence(t *testing.T) {
	ctx := t.Context()
	db := testDB(t)
	calls := 0
	create := func(_ context.Context, r *ramp.JourneyResult, step ramp.JourneyStep) (string, error) {
		calls++
		require.Equal(t, "opens", step.ID)
		return "task-" + r.Walk.ID, nil
	}
	walk := func(n int, fail bool) *ramp.JourneyResult {
		guest := fresh()
		guest.isolation.BootID = fmt.Sprint(n)
		if fail {
			guest.observe = func(step string, o *Observation) error { o.Warning = step == "opens"; return nil }
		}
		r, err := New(db, guest).Run(ctx, target)
		require.NoError(t, err)
		return r
	}
	var previous string
	for i := 1; i <= 3; i++ {
		r := walk(i, true)
		s := New(db, nil)
		if previous != "" {
			_, err := s.PrepareRepair(ctx, previous, "operator", create)
			require.ErrorIs(t, err, ErrRepairConflict)
		}
		for range 2 {
			status, err := s.PrepareRepair(ctx, r.Walk.ID, "operator", create)
			require.NoError(t, err)
			require.Equal(t, Repair{Attempt: i, TaskID: "task-" + r.Walk.ID, Step: "opens"}, *status)
		}
		check(t, s, target, false)
		previous = r.Walk.ID
	}
	s := New(db, nil)
	next := walk(4, true)
	status, err := s.RepairStatus(ctx, next)
	require.NoError(t, err)
	require.True(t, status.Exhausted)
	_, err = s.PrepareRepair(ctx, next.Walk.ID, "operator", create)
	require.ErrorIs(t, err, ErrRepairConflict)
	require.Equal(t, 3, calls)
	passed := walk(5, false)
	_, err = s.PrepareRepair(ctx, passed.Walk.ID, "operator", create)
	require.ErrorIs(t, err, ErrRepairConflict)
	status, err = s.PrepareRepair(ctx, walk(6, true).Walk.ID, "operator", create)
	require.NoError(t, err)
	require.Equal(t, 1, status.Attempt)
}

func TestRepairLostResponseAndConcurrentRequest(t *testing.T) {
	ctx := t.Context()
	guest := fresh()
	guest.observe = func(step string, o *Observation) error { o.Found = false; return nil }
	s := New(testDB(t), guest)
	r, err := s.Run(ctx, target)
	require.NoError(t, err)
	id := r.Walk.ID
	create := func(context.Context, *ramp.JourneyResult, ramp.JourneyStep) (string, error) { return "saved", nil }
	_, err = s.PrepareRepair(ctx, id, "operator", func(context.Context, *ramp.JourneyResult, ramp.JourneyStep) (string, error) {
		_, err := s.PrepareRepair(ctx, id, "operator", create)
		require.ErrorIs(t, err, ErrRepairConflict)
		return "", errors.New("lost reply")
	})
	require.ErrorIs(t, err, ErrRepairUnavailable)
	status, err := s.PrepareRepair(ctx, id, "operator", create)
	require.NoError(t, err)
	require.Equal(t, Repair{Step: "finds", Attempt: 1, TaskID: "saved"}, *status)
}

func TestRepairDecisionRetainsReservationAndRedactsDetail(t *testing.T) {
	ctx := t.Context()
	guest := fresh()
	guest.observe = func(step string, o *Observation) error { o.Found = false; return nil }
	s := New(testDB(t), guest)
	r, err := s.Run(ctx, target)
	require.NoError(t, err)
	for _, decision := range []error{shared.ErrRepairApproval, shared.ErrRepairRefused} {
		_, err = s.PrepareRepair(ctx, r.Walk.ID, "operator", func(context.Context, *ramp.JourneyResult, ramp.JourneyStep) (string, error) {
			return "", fmt.Errorf("private detail: %w", decision)
		})
		require.Equal(t, decision, err)
	}
	status, err := s.PrepareRepair(ctx, r.Walk.ID, "operator", func(context.Context, *ramp.JourneyResult, ramp.JourneyStep) (string, error) { return "saved", nil })
	require.NoError(t, err)
	require.Equal(t, Repair{Step: "finds", Attempt: 1, TaskID: "saved"}, *status)
}
