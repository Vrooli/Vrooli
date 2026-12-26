package flow

import (
	"git-control-tower/internal/reviewjobs/worktreeflow/flow/generated"
)

type (
	WorktreeStageStatus = generated.WorktreeStageStatus
	WorktreeStageEvent  = generated.WorktreeStageEvent
)

func TransitionWorktreeStage(status WorktreeStageStatus, event WorktreeStageEvent) (WorktreeStageStatus, error) {
	return generated.TransitionWorktreeStageStatus(status, event)
}
