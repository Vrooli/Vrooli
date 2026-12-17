package workflow

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	actions "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/actions"
	execution "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/execution"
	workflows "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/workflows"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/engine"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/executor"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/database"
)

func reservedRun(s *WorkflowService, ctx context.Context, id uuid.UUID, wait bool) error {
	req := &execution.ExecuteAdhocRequest{
		WaitForCompletion: wait,
		FlowDefinition: &workflows.WorkflowDefinitionV2{Nodes: []*workflows.WorkflowNodeV2{{
			Id: "open", Action: &actions.ActionDefinition{Type: actions.ActionType_ACTION_TYPE_NAVIGATE,
				Params: &actions.ActionDefinition_Navigate{Navigate: &actions.NavigateParams{Url: "http://localhost:3123/"}}},
		}}},
	}
	_, err := s.ExecuteAdhocWorkflowAPIWithOptions(ctx, req, &ExecuteOptions{ExecutionID: &id})
	return err
}

func TestExecutionReservationIsBoundAndHeldUntilBothOwnersFinish(t *testing.T) {
	var calls atomic.Int32
	s, _, ordinary := newCompletionFixture(t, "adhoc", func(ctx context.Context, req executor.Request) error {
		if calls.Add(1) == 1 {
			if req.ReuseMode != engine.ReuseModeFresh || !req.DisableCheckpoints {
				t.Error("reserved execution must be isolated and non-resumable")
			}
		} else if req.DisableCheckpoints {
			t.Error("ordinary execution lost its recovery path")
		}
		return nil
	})
	s.maxConcurrentExecutions = 1
	id := uuid.New()
	ctx, release, err := s.ReserveAdhocExecution(t.Context(), id)
	require.NoError(t, err)
	defer release()
	require.ErrorIs(t, ordinary(t.Context(), false).err, ErrWorkflowExecutionCapacity)
	require.ErrorIs(t, reservedRun(s, t.Context(), id, true), errInactiveReservation)
	require.ErrorIs(t, reservedRun(s, ctx, uuid.New(), true), errInactiveReservation)
	other, _, _ := newCompletionFixture(t, "adhoc", func(context.Context, executor.Request) error {
		t.Error("another workflow owner cannot borrow the lease")
		return nil
	})
	require.ErrorIs(t, reservedRun(other, ctx, id, true), errInactiveReservation)
	require.Zero(t, calls.Load())
	require.NoError(t, reservedRun(s, ctx, id, true))
	require.ErrorIs(t, reservedRun(s, ctx, id, true), errInactiveReservation)
	require.ErrorIs(t, ordinary(t.Context(), false).err, ErrWorkflowExecutionCapacity)
	require.EqualValues(t, 1, calls.Load())
	release()
	release()
	require.ErrorIs(t, reservedRun(s, context.WithoutCancel(ctx), id, true), errInactiveReservation)
	require.NoError(t, ordinary(t.Context(), true).err)
	require.EqualValues(t, 2, calls.Load())
}

func TestExecutionReservationAbortExpiryAndShutdown(t *testing.T) {
	for _, end := range []string{"abort", "expire", "shutdown"} {
		t.Run(end, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				started := make(chan struct{})
				s, repo, _ := newCompletionFixture(t, "adhoc", func(ctx context.Context, _ executor.Request) error {
					close(started)
					<-ctx.Done()
					return ctx.Err()
				})
				id := uuid.New()
				owner, abort := context.WithCancel(t.Context())
				defer abort()
				ctx, release, err := s.ReserveAdhocExecution(owner, id)
				require.NoError(t, err)
				defer release()
				require.NoError(t, reservedRun(s, ctx, id, false))
				<-started
				switch end {
				case "abort":
					abort()
				case "expire":
					time.Sleep(MaxExecutionReservation)
				case "shutdown":
					require.NoError(t, s.Shutdown(t.Context()))
				}
				synctest.Wait()
				require.Error(t, ctx.Err())
				require.Equal(t, database.ExecutionStatusCancelled, repo.index.Status)
				require.Empty(t, s.reservations)
				require.Zero(t, s.executionSlotsInUse)
				require.Zero(t, s.executionAdmissions)
			})
		})
	}
}

func TestExecutionReservationUnusedExpiryAndConcurrentReuse(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := &WorkflowService{maxConcurrentExecutions: 1}
		ctx, release, err := s.ReserveAdhocExecution(t.Context(), uuid.New())
		require.NoError(t, err)
		defer release()
		time.Sleep(MaxExecutionReservation)
		synctest.Wait()
		require.ErrorIs(t, ctx.Err(), context.DeadlineExceeded)
		require.Zero(t, s.executionSlotsInUse)
		id := uuid.New()
		renewed, end, err := s.ReserveAdhocExecution(t.Context(), id)
		require.NoError(t, err)
		lease := reservationFrom(renewed)
		status, _ := executionOutcome(renewed, context.DeadlineExceeded)
		require.Equal(t, database.ExecutionStatusFailed, status)
		var admitted atomic.Int32
		var running func()
		var group sync.WaitGroup
		for range 24 {
			group.Go(func() {
				closeAdmission, closeSlot, e := s.admitExecution(id, lease)
				if e == nil {
					if admitted.Add(1) == 1 {
						running = closeSlot
					}
					closeAdmission()
				} else if e != errInactiveReservation {
					t.Errorf("unexpected capacity error %v", e)
				}
			})
		}
		group.Wait()
		require.EqualValues(t, 1, admitted.Load())
		end()
		// Releasing the caller cannot double-book an exiting browser runner.
		_, _, err = s.beginExecutionAdmission()
		require.ErrorIs(t, err, ErrWorkflowExecutionCapacity)
		running()
		running()
		require.Zero(t, s.executionSlotsInUse)
		require.Empty(t, s.reservations)
	})
}
