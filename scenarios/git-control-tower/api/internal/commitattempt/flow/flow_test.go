package flow

import (
	"testing"

	"git-control-tower/internal/commitattempt/flow/generated"
)

func TestCommitAttemptLifecycleFormalReplay(t *testing.T) {
	generated.RunReplay(t, TransitionCommitAttemptLifecycle)
}
