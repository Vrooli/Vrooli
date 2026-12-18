package flow

import "git-control-tower/internal/reviewjobs/concurrencyflow/flow/generated"

type (
	QueueConcurrencyStatus = generated.QueueConcurrencyStatus
	QueueConcurrencyEvent  = generated.QueueConcurrencyEvent
)

func TransitionQueueConcurrency(status QueueConcurrencyStatus, event QueueConcurrencyEvent) (QueueConcurrencyStatus, error) {
	return generated.TransitionQueueConcurrencyStatus(status, event)
}
