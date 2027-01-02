package flow

import (
 "testing"

 "git-control-tower/internal/reviewjobs/lifecycleflow/dispatch/flow/generated"
)

func TestReviewJobLifecycleFormalReplay(t *testing.T) {
 generated.RunReplay(t, TransitionReviewJob)
}
