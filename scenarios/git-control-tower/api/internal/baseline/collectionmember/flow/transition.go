package flow

import "git-control-tower/internal/baseline/collectionmember/flow/generated"

type (
	State = generated.Status
	Event = generated.Event
)

func TransitionCollectionMemberCapture(state State, event Event) (State, error) {
	return generated.TransitionCollectionMemberCaptureStatus(state, event)
}
