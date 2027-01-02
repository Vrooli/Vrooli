package flow

import (
	"testing"

	"git-control-tower/internal/reviewjobs/lifecycleflow/stagedispatch/flow/generated"
)

func TestStageDispatchFormalReplay(t *testing.T) {
	generated.RunReplay(t, func(status StageDispatchStatus, event StageDispatchEvent) (StageDispatchStatus, error) {
		return TransitionStageDispatch(status, event)
	})
}
