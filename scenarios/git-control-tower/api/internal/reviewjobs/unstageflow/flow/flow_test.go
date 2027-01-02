package flow

import (
	"testing"

	"git-control-tower/internal/reviewjobs/unstageflow/flow/generated"
)

func TestUnstageHandoffFormalReplay(t *testing.T) {
	generated.RunReplay(t, func(status generated.Status, event generated.Event) (generated.Status, error) {
		return TransitionUnstageHandoff(status, event)
	})
}
