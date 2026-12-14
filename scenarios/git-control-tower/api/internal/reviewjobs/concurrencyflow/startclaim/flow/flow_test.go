package flow

import (
	"testing"

	"git-control-tower/internal/reviewjobs/concurrencyflow/startclaim/flow/generated"
)

func TestQueueStartClaimFormalReplay(t *testing.T) {
	generated.RunReplay(t, TransitionQueueStartClaim)
}
