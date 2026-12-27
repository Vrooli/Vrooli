package jobs

import (
	"context"
	"errors"
	"maps"
	"time"
)

const scheduleKey = "start_after"

func scheduledLater(j Job, now time.Time) bool {
	raw := j.Meta[scheduleKey]
	if raw == "" {
		return false
	}
	at, err := time.Parse(time.RFC3339, raw)
	// A pause (or an unreadable stored time) must be resumed explicitly.
	return err != nil || now.Before(at)
}

func queueMessage(j Job, now time.Time, fallback string) string {
	if !scheduledLater(j, now) {
		return fallback
	}
	if j.Meta[scheduleKey] == "paused" {
		return "Paused"
	}
	return "Scheduled for " + j.Meta[scheduleKey]
}

// CanPause is a hint for controls. Schedule rechecks inside the lock.
func (m *Manager) CanPause(ctx context.Context, id string) (bool, error) {
	entry, ok := m.ownedEntry(ctx, id)
	if !ok {
		return false, nil
	}
	entry.mu.Lock()
	defer entry.mu.Unlock()
	if entry.job.State.Terminal() {
		return false, entry.persistErr
	}
	return !entry.pause && entry.move == nil && (entry.job.State == StateQueued || m.canPauseActive(entry)), nil
}

// Schedule holds work in its own queue, reusing admission cleanup and the
// restart contract. Stopping mid-run is safe only for restartable work.
func (m *Manager) Schedule(ctx context.Context, id, action string) error {
	entry, ok := m.ownedEntry(ctx, id)
	if !ok {
		return ErrNotFound
	}
	entry.mu.Lock()
	defer entry.mu.Unlock()
	now := m.clock.Now().Local()
	prior := entry.job
	if entry.move != nil || entry.pause {
		return errors.New("wait for the current change to finish")
	}
	if prior.State != StateQueued && !m.canPauseActive(entry) {
		return errors.New("this job cannot be paused after work starts")
	}
	next, err := prior.scheduled(action, now)
	if err != nil {
		return err
	}
	if prior.State != StateQueued {
		next.Message = "pausing"
	}
	if err := m.replaceLocked(entry, next); err != nil {
		return err
	}
	if prior.State != StateQueued && entry.cancel != nil {
		entry.pause = true
		entry.cancel()
	}
	m.signal()
	return nil
}

func (prior Job) scheduled(action string, now time.Time) (Job, error) {
	meta := maps.Clone(prior.Meta)
	if meta == nil {
		meta = map[string]string{}
	}
	switch action {
	case "pause":
		meta[scheduleKey] = "paused"
	case "tonight":
		at := time.Date(now.Year(), now.Month(), now.Day(), 23, 0, 0, 0, now.Location())
		if !at.After(now) {
			at = at.AddDate(0, 0, 1)
		}
		meta[scheduleKey] = at.Format(time.RFC3339)
	case "resume":
		if prior.State != StateQueued || meta[scheduleKey] == "" {
			return Job{}, errors.New("this job is not paused")
		}
		delete(meta, scheduleKey)
	default:
		return Job{}, errors.New("choose pause, tonight, or resume")
	}

	prior.Meta = meta
	prior.Message = queueMessage(prior, now, "Waiting its turn")
	return prior, nil
}
