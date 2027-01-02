package flow

import (
	"testing"

	"git-control-tower/internal/baseline/collectiondiff/flow/generated"
)

func TestCollectionDiffChildLifecycleFormalReplay(t *testing.T) {
	generated.RunReplay(t, TransitionCollectionDiffChildLifecycle)
}
