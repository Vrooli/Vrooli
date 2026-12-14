package flow

import "git-control-tower/internal/commitattempt/flow/generated"

// State and Event expose the generated lifecycle topology to the production
// store and the generated replay harness.
type (
	State = generated.Status
	Event = generated.Event
)

// TransitionCommitAttemptLifecycle is the production transition guard used
// before SQLite settles a durable commit attempt.
func TransitionCommitAttemptLifecycle(status State, event Event) (State, error) {
	return generated.TransitionCommitAttemptLifecycleStatus(status, event)
}
