package flow

import (
	"testing"

	"git-control-tower/internal/reviewjobs/concurrencyflow/flow/generated"
)

func TestQueueConcurrencyFormalReplay(t *testing.T) {
	generated.RunReplay(t, TransitionQueueConcurrency)
}
