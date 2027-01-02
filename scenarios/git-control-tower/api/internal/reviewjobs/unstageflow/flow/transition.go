package flow

import (
	"git-control-tower/internal/reviewjobs/unstageflow/flow/generated"
)

// TransitionUnstageHandoff is the hand-authored wrapper around the
// generated state machine for the git-control-tower.unstage-handoff.api flow.
func TransitionUnstageHandoff(status generated.Status, event generated.Event) (generated.Status, error) {
	return generated.TransitionUnstageHandoffStatus(status, event)
}
