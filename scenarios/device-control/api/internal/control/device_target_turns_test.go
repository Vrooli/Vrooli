package control

import (
	"context"
	"errors"
	"testing"
	"time"

	strategyregistry "github.com/vrooli/vrooli/scenarios/device-control/api/strategy/registry"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func targetRun(owner string) DeviceTargetRunBinding {
	return DeviceTargetRunBinding{
		Owner: owner, TargetID: deviceTargetTestID, RunID: uuid.New(), GrantReceipt: "verified-grant",
		ExpiresAt: time.Now().Add(time.Minute),
	}
}

func TestDeviceTargetHandoffUsesExactTurnAndRun(t *testing.T) {
	ctx := t.Context()
	svc, fake := newNativeWorkspaceFixture(t)
	first := targetRun("owner-a")
	initial := svc.ListDeviceTargets(ctx, first.Owner)[0]
	other := svc.ListDeviceTargets(ctx, "owner-b")[0]
	require.NotEqual(t, initial.ControlID, other.ControlID)
	_, err := svc.ShareDeviceTarget(ctx, first, "", other.ControlID)
	require.ErrorIs(t, err, ErrDeviceTargetLease)
	held, err := svc.ClaimDeviceTarget(ctx, initial.ID, first.Owner, "")
	require.NoError(t, err)
	_, err = svc.ShareDeviceTarget(ctx, first, held.LeaseToken, initial.ControlID)
	require.ErrorIs(t, err, ErrDeviceTargetLease)
	agent, err := svc.ShareDeviceTarget(ctx, first, held.LeaseToken, held.ControlID)
	require.NoError(t, err)
	require.Equal(t, "agent", agent.Driver)
	require.Equal(t, first.RunID.String(), agent.AgentRunID)
	require.NotEqual(t, held.ControlID, agent.ControlID)
	require.Nil(t, agent.LeaseExpires)
	attached, _, err := svc.DeviceTargetAgentTurn(ctx, initial.ID)
	require.NoError(t, err)
	require.Equal(t, first, attached)

	hidden, err := svc.GetDeviceTarget(ctx, initial.ID, "owner-b")
	require.NoError(t, err)
	require.Equal(t, "agent", hidden.Driver)
	require.Empty(t, hidden.ControlID)
	require.Empty(t, hidden.AgentRunID)
	_, err = svc.TakeDeviceTarget(ctx, initial.ID, "owner-b", agent.ControlID)
	require.ErrorIs(t, err, ErrDeviceTargetLease)
	require.ErrorIs(t, svc.ReleaseDeviceTarget(ctx, initial.ID, first.Owner, held.LeaseToken), ErrDeviceTargetLease)
	tap := workspaceTap(0, 1, 2, 2)
	require.NoError(t, svc.InputDeviceTargetAgent(ctx, first, agent.ControlID, tap))
	require.Len(t, fake.Calls(), 1)

	human, err := svc.TakeDeviceTarget(ctx, initial.ID, first.Owner, agent.ControlID)
	require.NoError(t, err)
	require.Equal(t, "human", human.Driver)
	require.Equal(t, first.RunID.String(), human.ReturnToRunID)
	require.NotEmpty(t, human.LeaseToken)
	require.Empty(t, human.AgentRunID)
	_, _, err = svc.DeviceTargetAgentTurn(ctx, initial.ID)
	require.ErrorIs(t, err, ErrDeviceTargetLease)
	require.ErrorIs(t, svc.InputDeviceTargetAgent(ctx, first, agent.ControlID, tap), ErrDeviceTargetLease)
	wrongGrant := first
	wrongGrant.GrantReceipt = "another-receipt"
	_, err = svc.ReturnDeviceTarget(ctx, wrongGrant, human.LeaseToken, human.ControlID)
	require.ErrorIs(t, err, ErrDeviceTargetLease)
	second := targetRun(first.Owner)
	_, err = svc.ReturnDeviceTarget(ctx, second, human.LeaseToken, human.ControlID)
	require.ErrorIs(t, err, ErrDeviceTargetLease)
	require.NoError(t, svc.InputDeviceTarget(ctx, initial.ID, first.Owner, human.LeaseToken, tap))

	returned, err := svc.ReturnDeviceTarget(ctx, first, human.LeaseToken, human.ControlID)
	require.NoError(t, err)
	require.NotEqual(t, agent.ControlID, returned.ControlID)
	require.Equal(t, agent.AgentRunID, returned.AgentRunID)
	require.ErrorIs(t, svc.ReleaseDeviceTargetAgent(ctx, wrongGrant, returned.ControlID), ErrDeviceTargetLease)
	require.ErrorIs(t, svc.ReleaseDeviceTargetAgent(ctx, first, agent.ControlID), ErrDeviceTargetLease)
	require.NoError(t, svc.ReleaseDeviceTargetAgent(ctx, first, returned.ControlID))

	idle := svc.ListDeviceTargets(ctx, second.Owner)[0]
	require.Equal(t, "idle", idle.Driver)
	require.NotEqual(t, initial.ControlID, idle.ControlID)
	_, err = svc.ShareDeviceTarget(ctx, second, "", initial.ControlID)
	require.ErrorIs(t, err, ErrDeviceTargetLease)
	next, err := svc.ShareDeviceTarget(ctx, second, "", idle.ControlID)
	require.NoError(t, err)
	require.Equal(t, second.RunID.String(), next.AgentRunID)
	require.ErrorIs(t, svc.RevokeDeviceTargetAgent(ctx, first, next.ControlID), ErrDeviceTargetLease)
	require.NoError(t, svc.RevokeDeviceTargetAgent(ctx, second, next.ControlID))
	require.ErrorIs(t, svc.InputDeviceTargetAgent(ctx, second, next.ControlID, tap), ErrDeviceTargetLease)
	require.Len(t, fake.Calls(), 2)
}

func TestDeviceTargetRevocationFencesSuspendedGrantButPreservesHuman(t *testing.T) {
	ctx := t.Context()
	svc, _ := newNativeWorkspaceFixture(t)
	binding := targetRun("owner-a")
	initial := svc.ListDeviceTargets(ctx, binding.Owner)[0]
	agent, err := svc.ShareDeviceTarget(ctx, binding, "", initial.ControlID)
	require.NoError(t, err)
	human, err := svc.TakeDeviceTarget(ctx, initial.ID, binding.Owner, agent.ControlID)
	require.NoError(t, err)
	require.ErrorIs(t, svc.RevokeDeviceTargetAgent(ctx, binding, agent.ControlID), ErrDeviceTargetLease)
	require.NoError(t, svc.RevokeDeviceTargetAgent(ctx, binding, human.ControlID))
	state, err := svc.GetDeviceTarget(ctx, initial.ID, binding.Owner)
	require.NoError(t, err)
	require.Equal(t, human.ControlID, state.ControlID)
	require.Empty(t, state.ReturnToRunID)
	_, err = svc.ReturnDeviceTarget(ctx, binding, human.LeaseToken, human.ControlID)
	require.ErrorIs(t, err, ErrDeviceTargetLease)
	require.NoError(t, svc.InputDeviceTarget(ctx, initial.ID, binding.Owner, human.LeaseToken, workspaceTap(0, 0, 2, 2)))
}

func TestDeviceTargetTakeWaitsForDrainAndReservesTheNextDriver(t *testing.T) {
	for _, interrupt := range []bool{false, true} {
		name := "complete"
		if interrupt {
			name = "interrupted"
		}
		t.Run(name, func(t *testing.T) {
			ctx := t.Context()
			svc, _ := newNativeWorkspaceFixture(t)
			binding := targetRun("owner-a")
			initial := svc.ListDeviceTargets(ctx, binding.Owner)[0]
			agent, err := svc.ShareDeviceTarget(ctx, binding, "", initial.ControlID)
			require.NoError(t, err)
			entered, fenced, drain := make(chan struct{}), make(chan struct{}), make(chan struct{})
			opResult := make(chan error, 1)
			defer func() {
				select {
				case <-drain:
				default:
					close(drain)
				}
			}()
			go func() {
				opResult <- svc.WithDeviceTargetAgent(ctx, binding, agent.ControlID, func(opCtx context.Context) error {
					close(entered)
					<-opCtx.Done()
					close(fenced)
					<-drain
					return opCtx.Err()
				})
			}()
			waitSignal(t, entered)

			takeCtx, cancel := context.WithCancel(ctx)
			defer cancel()
			result := make(chan error, 1)
			go func() {
				_, err := svc.TakeDeviceTarget(takeCtx, initial.ID, binding.Owner, agent.ControlID)
				result <- err
			}()
			waitSignal(t, fenced)
			state, err := svc.GetDeviceTarget(ctx, initial.ID, binding.Owner)
			require.NoError(t, err)
			require.Equal(t, "releasing", state.Driver)
			require.Empty(t, state.ControlID)
			_, err = svc.AcquireContext(ctx, initial.ID, "legacy-flow", time.Minute)
			require.ErrorIs(t, err, ErrDeviceTargetBusy)
			_, err = svc.ClaimDeviceTarget(ctx, initial.ID, binding.Owner, "")
			require.ErrorIs(t, err, ErrDeviceTargetBusy)
			_, err = svc.TakeDeviceTarget(ctx, initial.ID, binding.Owner, agent.ControlID)
			require.ErrorIs(t, err, ErrDeviceTargetBusy)
			select {
			case err := <-result:
				t.Fatalf("takeover returned before the old operation drained: %v", err)
			default:
			}
			if interrupt {
				cancel()
				require.ErrorIs(t, <-result, context.Canceled)
				_, err = svc.AcquireContext(ctx, initial.ID, "legacy-flow", time.Minute)
				require.ErrorIs(t, err, ErrDeviceTargetBusy)
				close(drain)
				require.ErrorIs(t, <-opResult, context.Canceled)
				state, err = svc.GetDeviceTarget(ctx, initial.ID, binding.Owner)
				require.NoError(t, err)
				require.Equal(t, "idle", state.Driver)
				require.NotEqual(t, initial.ControlID, state.ControlID)
				_, err = svc.TakeDeviceTarget(ctx, initial.ID, binding.Owner, agent.ControlID)
				require.ErrorIs(t, err, ErrDeviceTargetLease)
				return
			}
			close(drain)
			require.ErrorIs(t, <-opResult, context.Canceled)
			require.NoError(t, <-result)
			state, err = svc.GetDeviceTarget(ctx, initial.ID, binding.Owner)
			require.NoError(t, err)
			require.Equal(t, "human", state.Driver)
			require.Equal(t, binding.RunID.String(), state.ReturnToRunID)
		})
	}
}

func TestDeviceTargetCompetingAgentAssignmentsAndGrantExpiry(t *testing.T) {
	ctx := t.Context()
	svc, _ := newNativeWorkspaceFixture(t)
	first, second := targetRun("owner"), targetRun("owner")
	initial := svc.ListDeviceTargets(ctx, first.Owner)[0]
	results := make(chan error, 2)
	for _, binding := range []DeviceTargetRunBinding{first, second} {
		go func() {
			_, err := svc.ShareDeviceTarget(ctx, binding, "", initial.ControlID)
			results <- err
		}()
	}
	a, b := <-results, <-results
	require.True(t, (a == nil && errors.Is(b, ErrDeviceTargetLease)) || (b == nil && errors.Is(a, ErrDeviceTargetLease)), "%v and %v", a, b)
	state, err := svc.GetDeviceTarget(ctx, initial.ID, first.Owner)
	require.NoError(t, err)
	binding, _, err := svc.DeviceTargetAgentTurn(ctx, initial.ID)
	require.NoError(t, err)
	freshDecision := binding
	freshDecision.ExpiresAt = time.Now().Add(-time.Second)
	require.ErrorIs(t, svc.InputDeviceTargetAgent(ctx, freshDecision, state.ControlID, workspaceTap(0, 0, 2, 2)), ErrDeviceTargetLease)
	require.NoError(t, svc.RevokeDeviceTargetAgent(ctx, freshDecision, state.ControlID))
}

func TestDeviceTargetRestartClearsAgentAuthorityAndAllowsNewClaim(t *testing.T) {
	ctx := t.Context()
	_, db := testService(t)
	_, fake := newNativeWorkspaceFixture(t)
	registry := strategyregistry.New(fake)
	service, err := NewWithDB(registry, db)
	require.NoError(t, err)
	t.Cleanup(func() { _ = service.QuiesceObservers(context.Background()) })
	binding := targetRun("owner")
	binding.ExpiresAt = time.Now().Add(10 * time.Minute)
	initial := service.ListDeviceTargets(ctx, binding.Owner)[0]
	agent, err := service.ShareDeviceTarget(ctx, binding, "", initial.ControlID)
	require.NoError(t, err)
	require.Equal(t, binding.ExpiresAt.UTC(), service.ListLiveSessions()[0].ExpiresAt)
	require.NoError(t, service.QuiesceObservers(ctx))

	restarted, err := NewWithDB(registry, db)
	require.NoError(t, err)
	t.Cleanup(func() { _ = restarted.QuiesceObservers(context.Background()) })
	require.Empty(t, restarted.ListLiveSessionsContext(ctx))
	target := restarted.ListDeviceTargets(ctx, binding.Owner)[0]
	require.Equal(t, initial.ID, target.ID)
	require.NotEqual(t, initial.ControlID, target.ControlID)
	require.ErrorIs(t, restarted.InputDeviceTargetAgent(ctx, binding, agent.ControlID, workspaceTap(0, 0, 2, 2)), ErrDeviceTargetLease)
	_, err = restarted.ClaimDeviceTarget(ctx, target.ID, binding.Owner, "")
	require.NoError(t, err)
}

func TestDeviceTargetLateRunCheckCannotRevokeNewerTurn(t *testing.T) {
	ctx := t.Context()
	svc, _ := newNativeWorkspaceFixture(t)
	first, second := targetRun("owner"), targetRun("owner")
	initial := svc.ListDeviceTargets(ctx, first.Owner)[0]
	assigned, err := svc.ShareDeviceTarget(ctx, first, "", initial.ControlID)
	require.NoError(t, err)
	err = svc.ReconcileDeviceTargetAgent(ctx, initial.ID, first.Owner, func(ctx context.Context, observed DeviceTargetRunBinding) (bool, error) {
		require.Equal(t, first, observed)
		require.NoError(t, svc.ReleaseDeviceTargetAgent(ctx, first, assigned.ControlID))
		idle := svc.ListDeviceTargets(ctx, first.Owner)[0]
		next, err := svc.ShareDeviceTarget(ctx, second, "", idle.ControlID)
		require.NoError(t, err)
		require.Equal(t, second.RunID.String(), next.AgentRunID)
		return false, nil
	})
	require.NoError(t, err)
	observed, _, err := svc.DeviceTargetAgentTurn(ctx, initial.ID)
	require.NoError(t, err)
	require.Equal(t, second, observed)
}

func waitSignal(t *testing.T, signal <-chan struct{}) {
	t.Helper()
	select {
	case <-signal:
	case <-time.After(time.Second):
		t.Fatal("operation did not reach its expected state")
	}
}
