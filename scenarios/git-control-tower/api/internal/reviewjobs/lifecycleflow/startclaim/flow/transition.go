package flow

import "git-control-tower/internal/reviewjobs/lifecycleflow/startclaim/flow/generated"

type (
	StartClaimStatus = generated.StartClaimStatus
	StartClaimEvent  = generated.StartClaimEvent
)

func TransitionStartClaim(status StartClaimStatus, event StartClaimEvent) (StartClaimStatus, error) {
	return generated.TransitionStartClaimStatus(status, event)
}
