package flow

import "git-control-tower/internal/reviewjobs/concurrencyflow/startclaim/flow/generated"

type (
	QueueStartClaimStatus = generated.QueueStartClaimStatus
	QueueStartClaimEvent  = generated.QueueStartClaimEvent
)

func TransitionQueueStartClaim(status QueueStartClaimStatus, event QueueStartClaimEvent) (QueueStartClaimStatus, error) {
	return generated.TransitionQueueStartClaimStatus(status, event)
}
