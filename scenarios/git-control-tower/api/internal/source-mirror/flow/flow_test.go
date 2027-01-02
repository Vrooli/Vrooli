package flow

import (
	"testing"

	"git-control-tower/internal/source-mirror/flow/generated"
)

func TestSourceMirrorOperationFormalReplay(t *testing.T) {
	generated.RunReplay(t, func(status generated.Status, event generated.Event) (generated.Status, error) {
		return TransitionSourceMirrorOperation(status, event)
	})
}
