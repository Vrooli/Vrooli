package browsertargets

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	actions "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/actions"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/contracts"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/driver"
)

// Simulate an action that has already reached Chrome but whose receipt is
// withheld. Clearing scope stops the provider before its old reply arrives.
type pendingEdit struct {
	*delayedScreenshotBrowser
	started, resume chan struct{}
	stopped         chan struct{}
}

func (b *pendingEdit) Run(ctx context.Context, _ contracts.CompiledInstruction) (contracts.StepOutcome, error) {
	select {
	case b.started <- struct{}{}:
	default:
	}
	select {
	case <-b.resume:
		return contracts.StepOutcome{Success: true}, nil
	case <-ctx.Done():
		return contracts.StepOutcome{}, ctx.Err()
	}
}
func (b *pendingEdit) SetWorkspaceScope(_ context.Context, _ uint64, scope *driver.WorkspaceScope) error {
	if scope == nil {
		close(b.stopped)
	}
	return nil
}

func TestViewerAndTakeoverDoNotQueueBehindAgentInput(t *testing.T) {
	svc, policy, turn := sharedBrowser(t)
	state := svc.lookup(ownerA, policy.TargetID)
	edit := &pendingEdit{state.browser.(*delayedScreenshotBrowser), make(chan struct{}, 2), make(chan struct{}), make(chan struct{})}
	state.browser = edit
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	epoch, err := svc.AttachAgent(ctx, policy, nil)
	require.NoError(t, err)
	require.Equal(t, turn.ControlID, epoch)
	request := contracts.CompiledInstruction{Action: &actions.ActionDefinition{Type: actions.ActionType_ACTION_TYPE_INPUT, Params: &actions.ActionDefinition_Input{Input: &actions.InputParams{Selector: "input", Value: "Example"}}}}
	results := make(chan error, 2)
	act := func() { _, err := svc.RunAgent(ctx, policy, epoch, request); results <- err }
	go act()
	select {
	case <-edit.started:
	case <-ctx.Done():
		t.Fatal("no edit")
	}
	// A waiting command can time out without trying the provider or
	// spending action budget. An already dispatched command remains live.
	waiter, stop := context.WithTimeout(ctx, 50*time.Millisecond)
	defer stop()
	_, err = svc.RunAgent(waiter, policy, epoch, request)
	require.ErrorIs(t, err, context.DeadlineExceeded)
	go act()

	frame, err := svc.Frame(ctx, ownerA, policy.TargetID)
	require.NoError(t, err)
	require.NotNil(t, frame)
	_, err = svc.TakeControl(ctx, ownerA, policy.TargetID, "stale")
	require.ErrorIs(t, err, ErrLease)
	select {
	case <-edit.stopped:
		t.Fatal("stale takeover interrupted the current turn")
	default:
	}

	human, err := svc.TakeControl(ctx, ownerA, policy.TargetID, epoch)
	require.NoError(t, err)
	require.NotEmpty(t, human.LeaseID)
	require.Empty(t, edit.started, "a second action entered the driver before the first receipt")
	select {
	case <-edit.stopped:
	default:
		t.Fatal("handed control to the person before clearing provider scope")
	}
	close(edit.resume)
	for range 2 {
		require.ErrorIs(t, <-results, ErrLease)
	}
	_, err = svc.Input(ctx, ownerA, policy.TargetID, human.LeaseID, InputEvent{Type: "keyboard", Key: "Enter"})
	require.NoError(t, err, "the old reply must not affect the new operator")
}
