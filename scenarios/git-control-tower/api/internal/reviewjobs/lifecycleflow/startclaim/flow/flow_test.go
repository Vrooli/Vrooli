package flow

import (
	"testing"

	"git-control-tower/internal/reviewjobs/lifecycleflow/startclaim/flow/generated"
)

func TestStartClaimFormalReplay(t *testing.T) {
	generated.RunReplay(t, TransitionStartClaim)
}
