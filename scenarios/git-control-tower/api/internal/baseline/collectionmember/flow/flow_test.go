package flow

import (
	"testing"

	"git-control-tower/internal/baseline/collectionmember/flow/generated"
)

func TestCollectionMemberCaptureFormalReplay(t *testing.T) {
	generated.RunReplay(t, TransitionCollectionMemberCapture)
}
