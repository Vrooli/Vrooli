package flow

import (
	"testing"

	"git-control-tower/internal/reviewjobs/commitflow/flow/generated"
)

func TestCommitReservationFormalReplay(t *testing.T) {
	generated.RunReplay(t, func(status generated.Status, event generated.Event) (generated.Status, error) {
		return TransitionCommitReservation(status, event)
	})
}
