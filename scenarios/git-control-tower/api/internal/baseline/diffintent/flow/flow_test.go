package flow

import (
	"testing"

	"git-control-tower/internal/baseline/diffintent/flow/generated"
)

func TestDiffIntentLifecycleFormalReplay(t *testing.T) {
	generated.RunReplay(t, TransitionDiffIntentLifecycle)
}
