package flow

import "git-control-tower/internal/baseline/diffintent/flow/generated"

type (
	State = generated.Status
	Event = generated.Event
)

func TransitionDiffIntentLifecycle(state State, event Event) (State, error) {
	return generated.TransitionDiffIntentLifecycleStatus(state, event)
}
