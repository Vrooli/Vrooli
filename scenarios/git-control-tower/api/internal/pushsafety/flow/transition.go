package flow

import "git-control-tower/internal/pushsafety/flow/generated"

// State and Event expose only persisted preparation lifecycle values. Read-time
// integrity/currentness projections intentionally remain outside this type.
type (
	State = generated.State
	Event = generated.Event
)

const (
	Preparing = generated.PushRecoveryPreparationLifecyclePreparing
	Prepared  = generated.PushRecoveryPreparationLifecyclePrepared
	Failed    = generated.PushRecoveryPreparationLifecycleFailed
	Succeeded = generated.PushRecoveryPreparationLifecyclePreparationSucceeded
	Failure   = generated.PushRecoveryPreparationLifecyclePreparationFailed
)

// TransitionPushRecoveryPreparationLifecycle is the pure production guard for
// retained preparation state changes.
func TransitionPushRecoveryPreparationLifecycle(state State, event Event) (State, error) {
	return generated.TransitionPushRecoveryPreparationLifecycleStatus(state, event)
}
