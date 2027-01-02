package flow

import "git-control-tower/internal/baseline/snapshotintent/flow/generated"

type (
	State = generated.Status
	Event = generated.Event
)

func TransitionSnapshotIntentLifecycle(state State, event Event) (State, error) {
	return generated.TransitionSnapshotIntentLifecycleStatus(state, event)
}
