package browsertargets

import (
	"context"
	"encoding/json"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestBrowserTargetDriverHandoffRetainsOneRuntimeAndFencesPriorTurns(t *testing.T) {
	svc, browsers := newTestService(t, t.TempDir())
	ctx := t.Context()
	target, err := svc.OpenDefault(ctx, ownerA)
	require.NoError(t, err)
	human, err := svc.Claim(ctx, ownerA, target.ID, "")
	require.NoError(t, err)
	require.NotEqual(t, target.ControlID, human.ControlID)
	_, err = svc.Navigate(ctx, ownerA, target.ID, human.LeaseID, "https://example.test/working")
	require.NoError(t, err)
	first := testRunBinding(target.ID, svc.now().Add(time.Hour))
	second := testRunBinding(target.ID, svc.now().Add(time.Hour))
	firstTurn, err := svc.Share(ctx, first, human.LeaseID, human.ControlID)
	require.NoError(t, err)
	require.Equal(t, "agent", firstTurn.Driver)
	require.Equal(t, first.RunID.String(), firstTurn.AgentRunID)
	require.Empty(t, firstTurn.LeaseID)
	encoded, err := json.Marshal(firstTurn)
	require.NoError(t, err)
	require.NotContains(t, string(encoded), first.GrantReceipt)
	_, err = svc.Input(ctx, ownerA, target.ID, human.LeaseID, InputEvent{Type: "keyboard", Key: "Enter"})
	require.ErrorIs(t, err, ErrLease)
	_, err = svc.Input(ctx, ownerA, target.ID, firstTurn.ControlID, InputEvent{Type: "keyboard", Key: "Enter"})
	require.ErrorIs(t, err, ErrLease)
	_, err = svc.Claim(ctx, ownerA, target.ID, "")
	require.ErrorIs(t, err, ErrClaimed)
	wrong := first
	wrong.GrantReceipt = second.GrantReceipt
	require.ErrorIs(t, simulateAgentInput(ctx, svc, wrong, firstTurn.ControlID), ErrLease)
	wrong = first
	wrong.TargetID = uuid.New()
	require.ErrorIs(t, simulateAgentInput(ctx, svc, wrong, firstTurn.ControlID), ErrOffline)
	wrong = first
	wrong.Owner = ownerB
	require.ErrorIs(t, simulateAgentInput(ctx, svc, wrong, firstTurn.ControlID), ErrOffline)
	require.NoError(t, simulateAgentInput(ctx, svc, first, firstTurn.ControlID))
	superseding := first
	superseding.InvocationStartedAt = first.InvocationStartedAt.Add(time.Nanosecond)
	require.ErrorIs(t, simulateAgentInput(ctx, svc, superseding, firstTurn.ControlID), ErrLease)
	_, err = svc.AttachAgent(ctx, AgentPolicy{RunBinding: superseding}, nil)
	require.ErrorIs(t, err, ErrLease)
	require.ErrorIs(t, svc.RevokeAgent(ctx, superseding, firstTurn.ControlID), ErrLease)

	take, err := svc.TakeControl(ctx, ownerA, target.ID, firstTurn.ControlID)
	require.NoError(t, err)
	require.Equal(t, "human", take.Driver)
	require.Equal(t, first.RunID.String(), take.ReturnToRunID)
	require.NotEqual(t, human.LeaseID, take.LeaseID)
	require.ErrorIs(t, simulateAgentInput(ctx, svc, first, firstTurn.ControlID), ErrLease)
	_, err = svc.Input(ctx, ownerA, target.ID, take.LeaseID, InputEvent{Type: "keyboard", Key: "Enter"})
	require.NoError(t, err)
	_, err = svc.ReturnToAgent(ctx, second, take.LeaseID, take.ControlID)
	require.ErrorIs(t, err, ErrLease)
	_, err = svc.ReturnToAgent(ctx, superseding, take.LeaseID, take.ControlID)
	require.ErrorIs(t, err, ErrLease)
	require.ErrorIs(t, svc.RevokeAgent(ctx, superseding, take.ControlID), ErrLease)
	sameInvocation := first
	sameInvocation.InvocationStartedAt = first.InvocationStartedAt.In(time.FixedZone("UTC+1", 3600))
	returnTurn, err := svc.ReturnToAgent(ctx, sameInvocation, take.LeaseID, take.ControlID)
	require.NoError(t, err)
	require.NotEqual(t, firstTurn.ControlID, returnTurn.ControlID)
	require.Equal(t, first.RunID.String(), returnTurn.AgentRunID)
	require.ErrorIs(t, simulateAgentInput(ctx, svc, first, firstTurn.ControlID), ErrLease)
	require.ErrorIs(t, svc.RevokeAgent(ctx, first, firstTurn.ControlID), ErrLease)
	_, err = svc.TakeControl(ctx, ownerA, target.ID, firstTurn.ControlID)
	require.ErrorIs(t, err, ErrLease)
	require.NoError(t, simulateAgentInput(ctx, svc, first, returnTurn.ControlID))

	require.NoError(t, svc.RevokeAgent(ctx, first, returnTurn.ControlID))
	idle, err := svc.Open(ctx, ownerA, target.ID)
	require.NoError(t, err)
	require.Equal(t, "idle", idle.Driver)
	_, err = svc.Share(ctx, first, "", returnTurn.ControlID)
	require.ErrorIs(t, err, ErrLease)
	secondTurn, err := svc.Share(ctx, second, "", idle.ControlID)
	require.NoError(t, err)
	require.Equal(t, second.RunID.String(), secondTurn.AgentRunID)
	require.ErrorIs(t, simulateAgentInput(ctx, svc, first, secondTurn.ControlID), ErrLease)
	require.NoError(t, simulateAgentInput(ctx, svc, second, secondTurn.ControlID))
	require.Equal(t, target.ID, secondTurn.ID)
	require.Equal(t, "https://example.test/working", secondTurn.URL)
	require.Len(t, *browsers, 1)
	require.Equal(t, 4, (*browsers)[0].inputs)
	require.Equal(t, 4, (*browsers)[0].releases)
}

func TestBrowserTargetInterruptedTakeFencesBothDriversUntilCleanup(t *testing.T) {
	svc, browsers := newTestService(t, t.TempDir())
	ctx := t.Context()
	target, err := svc.OpenDefault(ctx, ownerA)
	require.NoError(t, err)
	binding := testRunBinding(target.ID, svc.now().Add(time.Hour))
	turn, err := svc.Share(ctx, binding, "", target.ControlID)
	require.NoError(t, err)
	(*browsers)[0].releaseErr = context.DeadlineExceeded
	_, err = svc.TakeControl(ctx, ownerA, target.ID, turn.ControlID)
	require.ErrorIs(t, err, ErrUnavailable)
	view, err := svc.Open(ctx, ownerA, target.ID)
	require.NoError(t, err)
	require.Equal(t, "releasing", view.Driver)
	require.Equal(t, binding.RunID.String(), view.AgentRunID)
	require.ErrorIs(t, simulateAgentInput(ctx, svc, binding, turn.ControlID), ErrLease)
	_, err = svc.Claim(ctx, ownerA, target.ID, "")
	require.ErrorIs(t, err, ErrUnavailable)
	(*browsers)[0].releaseErr = nil
	human, err := svc.TakeControl(ctx, ownerA, target.ID, turn.ControlID)
	require.NoError(t, err)
	require.Equal(t, binding.RunID.String(), human.ReturnToRunID)
	require.NoError(t, svc.RevokeAgent(ctx, binding, human.ControlID))
	_, err = svc.ReturnToAgent(ctx, binding, human.LeaseID, human.ControlID)
	require.ErrorIs(t, err, ErrLease)
	_, err = svc.Input(ctx, ownerA, target.ID, human.LeaseID, InputEvent{Type: "keyboard", Key: "Enter"})
	require.NoError(t, err)
}

func TestBrowserTargetAgentExpiryRejectsInputAndAllowsFreshHumanClaim(t *testing.T) {
	svc, browsers := newTestService(t, t.TempDir())
	now := time.Now()
	svc.now = func() time.Time { return now }
	ctx := t.Context()
	target, err := svc.OpenDefault(ctx, ownerA)
	require.NoError(t, err)
	binding := testRunBinding(target.ID, now.Add(time.Second))
	turn, err := svc.Share(ctx, binding, "", target.ControlID)
	require.NoError(t, err)
	now = now.Add(time.Second)
	revalidated := binding
	revalidated.ExpiresAt = now.Add(time.Hour)
	require.ErrorIs(t, simulateAgentInput(ctx, svc, revalidated, turn.ControlID), ErrLease)
	human, err := svc.Claim(ctx, ownerA, target.ID, "")
	require.NoError(t, err)
	require.Empty(t, human.ReturnToRunID)
	_, err = svc.Share(ctx, binding, human.LeaseID, human.ControlID)
	require.ErrorIs(t, err, ErrLease)
	require.Equal(t, 1, (*browsers)[0].releases)
}

func TestBrowserTargetConcurrentSharesHaveExactlyOneWinner(t *testing.T) {
	svc, browsers := newTestService(t, t.TempDir())
	ctx := t.Context()
	target, err := svc.OpenDefault(ctx, ownerA)
	require.NoError(t, err)
	human, err := svc.Claim(ctx, ownerA, target.ID, "")
	require.NoError(t, err)
	const contenders = 8
	results := make(chan error, contenders)
	var group sync.WaitGroup
	for range contenders {
		group.Go(func() {
			binding := testRunBinding(target.ID, svc.now().Add(time.Hour))
			_, err := svc.Share(ctx, binding, human.LeaseID, human.ControlID)
			results <- err
		})
	}
	group.Wait()
	var wins int
	for range contenders {
		if err := <-results; err == nil {
			wins++
		} else {
			require.ErrorIs(t, err, ErrLease)
		}
	}
	require.Equal(t, 1, wins)
	require.Equal(t, 1, (*browsers)[0].releases)
}

func TestNativeHandoffChecksLiveOriginBeforeReleasingHumanAndAttachingAgent(t *testing.T) {
	svc, browsers := newTestService(t, t.TempDir())
	ctx := t.Context()
	target, err := svc.OpenDefault(ctx, ownerA)
	require.NoError(t, err)
	human, err := svc.Claim(ctx, ownerA, target.ID, "")
	require.NoError(t, err)
	binding := testRunBinding(target.ID, svc.now().Add(time.Hour))
	binding.NativeOrigin = "https://example.test"
	_, err = svc.Navigate(ctx, ownerA, target.ID, human.LeaseID, "https://other.test/page")
	require.NoError(t, err)
	_, err = svc.Share(ctx, binding, human.LeaseID, human.ControlID)
	require.ErrorIs(t, err, ErrOriginChanged)
	require.Zero(t, (*browsers)[0].releases)
	_, err = svc.Navigate(ctx, ownerA, target.ID, human.LeaseID, binding.NativeOrigin+"/page?state=1")
	require.NoError(t, err)
	turn, err := svc.Share(ctx, binding, human.LeaseID, human.ControlID)
	require.NoError(t, err)

	// The provider can navigate independently of the human input lease.
	(*browsers)[0].url = "https://example.test:8443/changed"
	policy := AgentPolicy{RunBinding: binding, AllowedOrigins: []string{binding.NativeOrigin}, View: true}
	_, err = svc.AttachAgent(ctx, policy, nil)
	require.ErrorIs(t, err, ErrOriginChanged)
	changedMode := binding
	changedMode.NativeOrigin = ""
	require.ErrorIs(t, simulateAgentInput(ctx, svc, changedMode, turn.ControlID), ErrLease)

	human, err = svc.TakeControl(ctx, ownerA, target.ID, turn.ControlID)
	require.NoError(t, err)
	_, err = svc.ReturnToAgent(ctx, binding, human.LeaseID, human.ControlID)
	require.ErrorIs(t, err, ErrOriginChanged)
	_, err = svc.Navigate(ctx, ownerA, target.ID, human.LeaseID, binding.NativeOrigin+"/return")
	require.NoError(t, err)
	_, err = svc.ReturnToAgent(ctx, binding, human.LeaseID, human.ControlID)
	require.NoError(t, err)
}

func TestNativeHandoffMaintenanceReleasesConfirmedDeadAssignmentsBeforeAttach(t *testing.T) {
	svc, _ := newTestService(t, t.TempDir())
	ctx := t.Context()
	target, err := svc.OpenDefault(ctx, ownerA)
	require.NoError(t, err)
	human, err := svc.Claim(ctx, ownerA, target.ID, "")
	require.NoError(t, err)
	binding := testRunBinding(target.ID, svc.now().Add(time.Hour))
	binding.NativeOrigin = "https://example.test"
	_, err = svc.Navigate(ctx, ownerA, target.ID, human.LeaseID, binding.NativeOrigin+"/here")
	require.NoError(t, err)
	turn, err := svc.Share(ctx, binding, human.LeaseID, human.ControlID)
	require.NoError(t, err)
	var statusErr error = context.DeadlineExceeded
	var active bool
	svc.SetNativeAssignmentStatus(func(_ context.Context, requested RunBinding) (bool, error) {
		require.Equal(t, binding, requested)
		return active, statusErr
	})
	svc.maintain(ctx, false)
	view, err := svc.Open(ctx, ownerA, target.ID)
	require.NoError(t, err)
	require.Equal(t, "agent", view.Driver, "an uncertain response does not settle ownership")
	statusErr, active = nil, true
	human, err = svc.TakeControl(ctx, ownerA, target.ID, turn.ControlID)
	require.NoError(t, err)
	require.Equal(t, binding.RunID.String(), human.ReturnToRunID)
	active = false
	svc.maintain(ctx, false)
	view, err = svc.Open(ctx, ownerA, target.ID)
	require.NoError(t, err)
	require.Equal(t, "human", view.Driver)
	require.Empty(t, view.ReturnToRunID)
	_, err = svc.Share(ctx, binding, human.LeaseID, human.ControlID)
	require.NoError(t, err)
	svc.maintain(ctx, false)
	view, err = svc.Open(ctx, ownerA, target.ID)
	require.NoError(t, err)
	require.Equal(t, "idle", view.Driver)
}

func testRunBinding(id uuid.UUID, expires time.Time) RunBinding {
	return RunBinding{
		Owner: ownerA, TargetID: id, RunID: uuid.New(), GrantReceipt: uuid.NewString(),
		InvocationStartedAt: expires.Add(-time.Hour).UTC(), ExpiresAt: expires,
	}
}

func simulateAgentInput(ctx context.Context, svc *Service, binding RunBinding, controlID string) error {
	return svc.withAgentControl(ctx, binding, controlID, func(state *runtimeTarget) error {
		_, err := state.browser.ForwardInput(ctx, nil)
		return err
	})
}
