package flow

import "git-control-tower/internal/baseline/lifecycleflow/flow/generated"

type (
	State = generated.Status
	Event = generated.Event
)

const (
	StateAbsent    State = generated.BaselineIdentityLifecycleAbsent
	StateCapturing State = generated.BaselineIdentityLifecycleCapturing
	StateReady     State = generated.BaselineIdentityLifecycleReady
	StateFailed    State = generated.BaselineIdentityLifecycleFailed
	StateDeleted   State = generated.BaselineIdentityLifecycleDeleted

	EventBeginCapture Event = generated.BaselineIdentityLifecycleBeginCapture
	EventReplaceRun   Event = generated.BaselineIdentityLifecycleReplaceRun
	EventMarkReady    Event = generated.BaselineIdentityLifecycleMarkReady
	EventMarkFailed   Event = generated.BaselineIdentityLifecycleMarkFailed
	EventMarkDeleted  Event = generated.BaselineIdentityLifecycleMarkDeleted
)

func TransitionBaselineIdentityLifecycle(state State, event Event) (State, error) {
	return generated.TransitionBaselineIdentityLifecycleStatus(state, event)
}
