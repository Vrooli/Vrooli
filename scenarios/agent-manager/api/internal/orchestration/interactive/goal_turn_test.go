package interactive

import (
	"agent-manager/internal/adapters/webconsole"
	"context"
	"testing"
)

type turnProbe func(context.Context, string, string) (webconsole.NativeAgentObservation, error)

func (f turnProbe) ObserveNativeAgent(ctx context.Context, s, t string) (webconsole.NativeAgentObservation, error) {
	return f(ctx, s, t)
}
func TestGoalTurnHandoff(t *testing.T) {
	info := webconsole.SessionInfo{ID: "session", NativeOwner: "owner", NativeThreadID: "thread"}
	initial := webconsole.NativeAgentObservation{Generation: "owner", State: webconsole.NativeAgentIdle, GoalAvailable: true, HasGoal: true, GoalStatus: "active"}
	for _, mode := range []string{"active", "changed", "paused", "lost", "unavailable", "cancelled"} {
		t.Run(mode, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			if mode == "cancelled" {
				cancel()
			}
			reads := 0
			err := awaitGoalTurn(ctx, turnProbe(func(_ context.Context, s, id string) (webconsole.NativeAgentObservation, error) {
				if s != info.ID || id != info.NativeThreadID {
					t.Fatal(s, id)
				}
				reads++
				next := initial
				next.State = webconsole.NativeAgentBusy
				if reads == 1 {
					return next, nil
				}
				next.ActiveTurnID = "fresh"
				switch mode {
				case "changed":
					next.Generation = "other"
				case "paused":
					next.GoalStatus = "paused"
				case "lost":
					next = initial
				case "unavailable":
					next.State = webconsole.NativeAgentUnknown
				}
				return next, nil
			}), info, initial)
			if (err == nil) != (mode == "active") || mode == "cancelled" && reads != 0 || mode != "cancelled" && reads != 2 {
				t.Fatal(mode, reads, err)
			}
		})
	}
}
