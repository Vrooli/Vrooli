package flow

import (
	"testing"

	"git-control-tower/internal/pushsafety/flow/generated"
)

func TestPushRecoveryPreparationLifecycleFormalReplay(t *testing.T) {
	generated.RunReplay(t, TransitionPushRecoveryPreparationLifecycle)
}
