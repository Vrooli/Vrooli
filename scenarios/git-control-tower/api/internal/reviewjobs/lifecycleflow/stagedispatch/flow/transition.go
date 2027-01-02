package flow

import "git-control-tower/internal/reviewjobs/lifecycleflow/stagedispatch/flow/generated"

type (
	StageDispatchStatus = generated.StageDispatchStatus
	StageDispatchEvent  = generated.StageDispatchEvent
)

func TransitionStageDispatch(status StageDispatchStatus, event StageDispatchEvent) (StageDispatchStatus, error) {
	return generated.TransitionStageDispatchStatus(status, event)
}
