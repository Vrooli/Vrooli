package flow

import (
	"testing"

	"git-control-tower/internal/proposals/lifecycleflow/flow/generated"
)

func TestProposalLifecycleFlowReplay(t *testing.T) {
	generated.RunReplay(t, func(state generated.State, event generated.Event) (generated.State, error) {
		return TransitionProposalLifecycle(state, event)
	})
}
