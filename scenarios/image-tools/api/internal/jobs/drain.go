package jobs

import (
	"context"
	"errors"
	"sort"
	"time"
)

// Draining for a restart.
//
// The process is replaced while the job table survives. Work that has computed
// nothing yet (queued, or waiting inside admission for capacity or model
// weights) is not worth holding the replacement for: it goes back on the queue,
// persisted, and the next process runs it. Only jobs actually computing are
// given drain time, and Active reports them with their progress.

// errPausedForDrain ends an admission that began just as a drain started.
var errPausedForDrain = errors.New("job paused for a restart before it started computing")

// ActiveJob is a job that holds the drain: it is computing, or being canceled.
type ActiveJob struct {
	ID        string
	Operation string
	State     State
	Progress  int
	Message   string
	StartedAt time.Time
}

// entryResumable reports whether the entry can be started again by a later
// process. The caller holds entry.mu.
func (m *Manager) entryResumable(entry *jobEntry) bool {
	return entry.runner == nil && !entry.job.TestMode && m.canResume(entry.job.Operation)
}

// canPauseActive matches the restart contract. Inline closures only
// exist in this process and cannot return to the queue.
func (m *Manager) canPauseActive(entry *jobEntry) bool {
	return entry.runner == nil && entry.job.State.CanTransition(StateQueued) && m.recoverable(entry.job)
}

// Quiesce stops the scheduler from starting work and puts every resumable job
// that is inside admission, and every restartable job that is running, back on
// the queue. Other jobs that are computing keep running; they are reported by
// Active until they finish. It is safe to call repeatedly and is undone by
// Resume.
func (m *Manager) Quiesce(context.Context) error {
	// The flag is set before the scan, so a job that begins admission later
	// sees it and stays queued, and one that began earlier is found below.
	m.draining.Store(true)
	m.mu.Lock()
	var cancels []context.CancelFunc
	for _, entry := range m.entries {
		entry.mu.Lock()
		if m.canPauseActive(entry) && entry.cancel != nil && entry.move == nil && !entry.pause {
			entry.pause = true
			cancels = append(cancels, entry.cancel)
		}
		entry.mu.Unlock()
	}
	m.mu.Unlock()
	for _, cancel := range cancels {
		cancel()
	}
	return nil
}

// Resume undoes Quiesce when a prepared replacement is abandoned.
func (m *Manager) Resume(context.Context) error {
	m.draining.Store(false)
	m.signal()
	return nil
}

// Active lists the jobs that hold the drain, longest running first. A job that
// is still inside admission counts until it has been returned to the queue,
// because it holds capacity leases until then; one that cannot be resumed also
// counts, since it would be lost.
func (m *Manager) Active() []ActiveJob {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []ActiveJob
	for _, entry := range m.entries {
		entry.mu.Lock()
		j := entry.job
		holds := j.State == StateRunning || j.State == StateCanceling ||
			(j.State == StateAdmitting && (entry.pause || !m.entryResumable(entry)))
		entry.mu.Unlock()
		if !holds {
			continue
		}
		a := ActiveJob{ID: j.ID, Operation: j.Operation, State: j.State, Progress: j.Progress, Message: j.Message}
		if j.StartedAt != nil {
			a.StartedAt = *j.StartedAt
		}
		out = append(out, a)
	}
	sort.Slice(out, func(i, k int) bool { return out[i].StartedAt.Before(out[k].StartedAt) })
	return out
}

// releaseResumable closes the in-memory wait of queued jobs a later process
// will run, once the scheduler has stopped. Their stored state stays queued.
func (m *Manager) releaseResumable() {
	m.mu.Lock()
	left := m.pending
	m.pending = nil
	m.mu.Unlock()
	for _, entry := range left {
		entry.mu.Lock()
		job := entry.job
		entry.mu.Unlock()
		if !job.State.Terminal() {
			m.finalizeEntry(entry, job)
		}
	}
}
