// Waits for native goal turn completion in an interactive session.
package interactive

import (
	"agent-manager/internal/adapters/webconsole"
	"context"
	"errors"
	"time"
)

// Installing an active goal can asynchronously start its own Codex turn.
// Observe only before the first submission. Delivery itself must never be
// retried on a transport error or redirected to a replacement owner.
func awaitGoalTurn(ctx context.Context, probe webconsole.NativeAgentProbe, info webconsole.SessionInfo, state webconsole.NativeAgentObservation) error {
	started := time.Now()
	sawBusy := false
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		if state.Generation != info.NativeOwner || !state.GoalAvailable || !state.HasGoal || state.GoalStatus != "active" {
			return errors.New("native owner or active goal changed before initial task delivery")
		}
		switch state.State {
		case webconsole.NativeAgentBusy:
			if state.ActiveTurnID != "" {
				return nil
			}
			sawBusy = true
		case webconsole.NativeAgentIdle:
			if sawBusy {
				return errors.New("goal turn ended before its identity could be verified")
			}
			// Some provider versions install goals without starting a turn.
			if time.Since(started) >= 500*time.Millisecond {
				return nil
			}
		default:
			return errors.New("unknown native state before initial task delivery")
		}
		if time.Since(started) >= 2*time.Second {
			return errors.New("active goal turn did not provide a verifiable turn ID")
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(40 * time.Millisecond):
		}
		next, err := probe.ObserveNativeAgent(ctx, info.ID, info.NativeThreadID)
		if err != nil {
			return err
		}
		state = next
	}
}
