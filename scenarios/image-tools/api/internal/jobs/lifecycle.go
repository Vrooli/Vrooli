package jobs

import (
	"fmt"
	"slices"
	"time"
)

// Admission can return a job to the queue before work starts. A running
// job can return only under its retry, route refusal or restart contract.
// Canceling holds the job until its claims have been released.
var transitions = map[State][]State{
	StateQueued:    {StateAdmitting, StateCanceled, StateFailed},
	StateAdmitting: {StateQueued, StateRunning, StateCanceling, StateFailed, StateCanceled},
	StateRunning:   {StateSucceeded, StateFailed, StateCanceling, StateCanceled, StateQueued},
	StateCanceling: {StateCanceled, StateFailed},
}

func (s State) CanTransition(next State) bool { return slices.Contains(transitions[s], next) }

func (j *Job) transition(next State, at time.Time, message string) error {
	if !j.State.CanTransition(next) {
		return fmt.Errorf("jobs: invalid lifecycle transition %q -> %q", j.State, next)
	}
	if next != StateAdmitting && next != StateQueued {
		j.clearCapacityWait()
	}
	j.State = next
	j.Message = message
	if next == StateRunning && j.StartedAt == nil {
		j.StartedAt = &at
	}
	if next.Terminal() {
		j.FinishedAt = &at
	}
	return nil
}

// Tier is the capacity tier this priority admits under. An empty or unknown
// priority is "service".
func (p Priority) Tier() string { return string(normalizePriority(p)) }

func normalizePriority(priority Priority) Priority {
	switch priority {
	case PriorityInteractive, PriorityService, PriorityBatch:
		return priority
	default:
		return PriorityService
	}
}

func priorityRank(priority Priority) int {
	switch normalizePriority(priority) {
	case PriorityInteractive:
		return 2
	case PriorityService:
		return 1
	default:
		return 0
	}
}
