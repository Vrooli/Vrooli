package flow

import (
	"testing"

	"git-control-tower/internal/baseline/snapshotintent/flow/generated"
)

func TestSnapshotIntentLifecycleFormalReplay(t *testing.T) {
	generated.RunReplay(t, TransitionSnapshotIntentLifecycle)
}
