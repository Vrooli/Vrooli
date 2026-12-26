package flow

import "git-control-tower/internal/reviewjobs/concurrencyflow/stagedispatch/flow/generated"

type (
	StageDispatchStatus = generated.StageDispatchStatus
	StageDispatchEvent  = generated.StageDispatchEvent
)

func TransitionStageDispatch(status StageDispatchStatus, event StageDispatchEvent) (StageDispatchStatus, error) {
	return generated.TransitionStageDispatchStatus(status, event)
}
