package flow

import (
	"git-control-tower/internal/reviewjobs/commitflow/flow/generated"
)

// TransitionCommitReservation is the hand-authored wrapper around the
// generated state machine for the git-control-tower.commit-reservation.api flow.
func TransitionCommitReservation(status generated.Status, event generated.Event) (generated.Status, error) {
	return generated.TransitionCommitReservationStatus(status, event)
}
