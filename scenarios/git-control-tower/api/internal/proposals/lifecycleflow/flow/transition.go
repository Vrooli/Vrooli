package flow

import "git-control-tower/internal/proposals/lifecycleflow/flow/generated"

type (
	State = generated.State
	Event = generated.Event
)

// EventForTarget turns the persisted state requested by the caller into the
// formal transition event. Keeping the event distinct makes the contract
// explicit while leaving proposal state strings unchanged in SQLite.
func EventForTarget(target State) Event {
	return Event("request_" + string(target))
}

// TargetForEvent is the inverse mapping used by replay adapters that exercise
// the production transition owner.
func TargetForEvent(event Event) (State, bool) {
	switch event {
	case generated.ProposalLifecycleRequestOpen:
		return generated.ProposalLifecycleOpen, true
	case generated.ProposalLifecycleRequestCommitted:
		return generated.ProposalLifecycleCommitted, true
	case generated.ProposalLifecycleRequestWithdrawn:
		return generated.ProposalLifecycleWithdrawn, true
	case generated.ProposalLifecycleRequestSuperseded:
		return generated.ProposalLifecycleSuperseded, true
	default:
		return "", false
	}
}

func IsValidProposalLifecycleState(state State) bool {
	for _, known := range generated.AllProposalLifecycleStatuses() {
		if state == known {
			return true
		}
	}
	return false
}

// TransitionProposalLifecycle delegates to the generated transition table
// for the git-control-tower.proposal-lifecycle.api contract.
func TransitionProposalLifecycle(state State, event Event) (State, error) {
	return generated.TransitionProposalLifecycleStatus(state, event)
}
