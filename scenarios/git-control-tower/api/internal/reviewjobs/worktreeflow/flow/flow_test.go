package flow

import (
	"testing"

	"git-control-tower/internal/reviewjobs/worktreeflow/flow/generated"
)

func TestWorktreeStageFormalReplay(t *testing.T) {
	generated.RunReplay(t, func(status WorktreeStageStatus, event WorktreeStageEvent) (WorktreeStageStatus, error) {
		return TransitionWorktreeStage(status, event)
	})
}
