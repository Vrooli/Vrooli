package world

import (
	"context"
	"sort"
	"time"

	"prompt-manager/internal/heartbeat"
)

// ScheduleLister is the scheduler surface the feed needs.
type ScheduleLister interface {
	ListScheduled() []heartbeat.ScheduledRun
}

// RunLister is the registry surface the snapshot needs.
type RunLister interface {
	ListActive() []heartbeat.ActiveRun
}

// LiveSource adapts the heartbeat registry and scheduler into a SnapshotSource.
type LiveSource struct {
	Runs     RunLister
	Schedule ScheduleLister
	Horizon  time.Duration
}

// ActiveRuns implements SnapshotSource.
func (s LiveSource) ActiveRuns() []ActiveRun {
	if s.Runs == nil {
		return nil
	}
	active := s.Runs.ListActive()
	out := make([]ActiveRun, 0, len(active))
	for _, run := range active {
		out = append(out, registryRow(run))
	}
	sort.Slice(out, func(i, j int) bool { return out[i].AgentID < out[j].AgentID })
	return out
}

// UpcomingHeartbeats implements SnapshotSource.
func (s LiveSource) UpcomingHeartbeats() []Upcoming {
	if s.Schedule == nil {
		return nil
	}
	return upcomingFrom(s.Schedule.ListScheduled(), time.Now(), s.Horizon)
}

func upcomingFrom(runs []heartbeat.ScheduledRun, now time.Time, horizon time.Duration) []Upcoming {
	out := make([]Upcoming, 0, len(runs))
	for _, run := range runs {
		if run.NextRun.IsZero() || (horizon > 0 && run.NextRun.Sub(now) > horizon) {
			continue
		}
		out = append(out, Upcoming{TeamID: run.TeamID, AgentID: run.AgentID, ScheduledAt: run.NextRun})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].ScheduledAt.Equal(out[j].ScheduledAt) {
			return out[i].AgentID < out[j].AgentID
		}
		return out[i].ScheduledAt.Before(out[j].ScheduledAt)
	})
	return out
}

type scheduleKey struct{ team, agent string }

// ScheduleWatcher publishes HEARTBEAT_UPCOMING when a heartbeat's next run
// enters the horizon or changes, and HEARTBEAT_CANCELLED when a scheduled
// heartbeat disappears. It polls the scheduler because the scheduler has no
// change hook; the interval is a lever of the caller.
type ScheduleWatcher struct {
	hub      *Hub
	schedule ScheduleLister
	horizon  time.Duration
	known    map[scheduleKey]time.Time
	now      func() time.Time
}

// NewScheduleWatcher creates a watcher announcing runs within horizon.
func NewScheduleWatcher(hub *Hub, schedule ScheduleLister, horizon time.Duration) *ScheduleWatcher {
	return &ScheduleWatcher{hub: hub, schedule: schedule, horizon: horizon, known: map[scheduleKey]time.Time{}, now: func() time.Time { return time.Now().UTC() }}
}

// Tick compares the scheduler with what was announced and publishes the differences.
func (w *ScheduleWatcher) Tick() {
	now := w.now()
	current := make(map[scheduleKey]time.Time)
	for _, up := range upcomingFrom(w.schedule.ListScheduled(), now, w.horizon) {
		key := scheduleKey{up.TeamID, up.AgentID}
		current[key] = up.ScheduledAt
		if !w.known[key].Equal(up.ScheduledAt) {
			w.hub.Publish(Event{Kind: KindHeartbeatUpcoming, TeamID: key.team, AgentID: key.agent, At: now, ScheduledAt: up.ScheduledAt})
		}
	}
	for key, previous := range w.known {
		if _, still := current[key]; !still {
			w.hub.Publish(Event{Kind: KindHeartbeatCancelled, TeamID: key.team, AgentID: key.agent, At: now, ScheduledAt: previous})
		}
	}
	w.known = current
}

// Run ticks until ctx ends.
func (w *ScheduleWatcher) Run(ctx context.Context, interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	w.Tick()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			w.Tick()
		}
	}
}
