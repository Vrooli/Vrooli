package flow

import (
	"testing"

	"git-control-tower/internal/reviewjobs/concurrencyflow/stagedispatch/flow/generated"
)

func TestStageDispatchFormalReplay(t *testing.T) {
	generated.RunReplay(t, TransitionStageDispatch)
}
