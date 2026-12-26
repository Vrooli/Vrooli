package flow

import "git-control-tower/internal/baseline/collectiondiff/flow/generated"

type (
	State = generated.Status
	Event = generated.Event
)

func TransitionCollectionDiffChildLifecycle(state State, event Event) (State, error) {
	return generated.TransitionCollectionDiffChildLifecycleStatus(state, event)
}
