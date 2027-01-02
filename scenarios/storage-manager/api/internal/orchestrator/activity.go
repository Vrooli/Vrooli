package orchestrator

import (
	"fmt"
	"sync"
	"time"

	"github.com/vrooli/api-core/machineactivity"
)

// Recovery runs are mirrored as machine activity (api-core machineactivity)
// so a person's planner can show when the machine is cleaning up disk space.
// Publishing is best effort and never affects a run.

const (
	activitySource     = "storage-manager"
	activityObjectType = "storage_job"
	activityOwnerRoute = "/"
	// routineActivityMinimum hides routine housekeeping (scheduled temporary
	// retention, every 15 minutes) unless a run takes noticeable time.
	routineActivityMinimum = 2 * time.Minute
)

// ActivityPublisher is the machineactivity publisher surface.
type ActivityPublisher interface {
	Publish(machineactivity.Activity)
}

type recoveryActivity struct {
	publisher ActivityPublisher
	mu        sync.Mutex
	reported  map[string]int64 // run id -> last sequence, while running
}

// SetActivityPublisher mirrors recovery runs to p. Nil turns it off.
func (s *Service) SetActivityPublisher(p ActivityPublisher) {
	if p == nil {
		s.activity = nil
		return
	}
	s.activity = &recoveryActivity{publisher: p, reported: map[string]int64{}}
}

// reportRecoveryActivity runs after every durable save of a recovery run.
func (s *Service) reportRecoveryActivity(run RecoveryRun) {
	a := s.activity
	if a == nil || run.ID == "" {
		return
	}
	now := s.now().UTC()
	routine := run.Trigger == temporaryRetentionTrigger
	finished := run.Status != RecoveryRunning
	a.mu.Lock()
	last, reported := a.reported[run.ID]
	switch {
	case !finished && reported:
		a.mu.Unlock()
		return
	case !finished && routine:
		a.mu.Unlock()
		return
	case finished && !reported && routine && recoveryDuration(run, now) < routineActivityMinimum:
		a.mu.Unlock()
		return
	}
	sequence := max(machineactivity.SequenceAt(now), last+1)
	if finished {
		delete(a.reported, run.ID)
	} else {
		a.reported[run.ID] = sequence
	}
	a.mu.Unlock()
	a.publisher.Publish(recoveryObservation(run, sequence, now))
}

func recoveryDuration(run RecoveryRun, now time.Time) time.Duration {
	end := run.CompletedAt
	if end.IsZero() {
		end = now
	}
	return end.Sub(run.StartedAt)
}

// recoveryObservation maps one recovery run.
func recoveryObservation(run RecoveryRun, sequence int64, now time.Time) machineactivity.Activity {
	started := run.StartedAt.UTC()
	if started.IsZero() {
		started = now
	}
	facts := machineactivity.Facts{Category: machineactivity.CategoryCleanup, State: machineactivity.StateRunning,
		PlannedStart: &started, ActualStart: &started}
	title := "Disk cleanup"
	if run.Trigger == temporaryRetentionTrigger {
		title = "Temporary file cleanup"
	}
	if run.Status != RecoveryRunning {
		ended := run.CompletedAt.UTC()
		if ended.IsZero() || ended.Before(started) {
			ended = now
		}
		facts.ActualEnd = &ended
		facts.State = machineactivity.StateDone
		facts.Detail = "Freed " + humanBytes(run.ReclaimedBytes)
		if run.Status == RecoveryFailed {
			facts.State = machineactivity.StateFailed
			facts.Detail = ""
		}
	}
	return machineactivity.Activity{SchemaVersion: machineactivity.SchemaVersion, JobID: run.ID, ObjectType: activityObjectType,
		Title: title, Facts: facts, OwnerRoute: activityOwnerRoute, Sequence: sequence, ObservedAt: now}
}

func humanBytes(n int64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", max(n, 0))
	}
	value, suffix := float64(n), "KMGTPE"
	i := -1
	for value >= unit && i < len(suffix)-1 {
		value /= unit
		i++
	}
	return fmt.Sprintf("%.1f %cB", value, suffix[i])
}
