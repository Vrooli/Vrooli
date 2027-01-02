package flow

import (
 "strings"

 "git-control-tower/internal/reviewjobs"
 "git-control-tower/internal/reviewjobs/lifecycleflow/outcomes/flow/generated"
)

// TransitionReviewJob replays a generated target-state event through the
// durable reviewjobs lifecycle owner.
func TransitionReviewJob(status generated.ReviewJobStatus, event generated.ReviewJobEvent) (generated.ReviewJobStatus, error) {
 job := reviewjobs.Job{State: reviewjobs.State(status)}
 target := reviewjobs.State(strings.TrimPrefix(string(event), "to_"))
 err := job.Transition(target)
 return generated.ReviewJobStatus(job.State), err
}
