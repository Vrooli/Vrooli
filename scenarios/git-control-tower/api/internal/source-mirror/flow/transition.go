package flow

import "git-control-tower/internal/source-mirror/flow/generated"

type (
	State = generated.Status
	Event = generated.Event
)

const (
	StatusPrepared = generated.SourceMirrorOperationPrepared
	StatusApplying = generated.SourceMirrorOperationApplying
	StatusUnknown  = generated.SourceMirrorOperationUnknown
	StatusApplied  = generated.SourceMirrorOperationApplied
)

// TransitionSourceMirrorOperation is the production transition guard for the
// durable source mirror operation store.
func TransitionSourceMirrorOperation(status State, event Event) (State, error) {
	return generated.TransitionSourceMirrorOperationStatus(status, event)
}

// CanTransitionTo asks the generated lifecycle relation whether any declared
// event takes status to target. The store's CAS API accepts statuses instead
// of domain events, so this keeps that API while deriving its guard from the
// same generated relation replayed by the formal test.
func CanTransitionTo(status, target string) bool {
	for _, event := range generated.AllSourceMirrorOperationEvents() {
		next, err := TransitionSourceMirrorOperation(State(status), event)
		if err == nil && string(next) == target {
			return true
		}
	}
	return false
}
