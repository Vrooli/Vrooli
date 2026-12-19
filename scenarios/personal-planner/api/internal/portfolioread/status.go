package portfolioread

import "time"

// SyncState is how current the Portfolio rows a workspace shows are.
type SyncState string

const (
	// SyncNone: this workspace has no Portfolio (it belongs to the
	// installation owner) and shows no Portfolio rows.
	SyncNone SyncState = ""
	// SyncCurrent: the rows come from a read still inside Portfolio's
	// freshness window.
	SyncCurrent SyncState = "current"
	// SyncStale: the rows are older than Portfolio promised, or the latest
	// read failed and the rows are the last ones Planner saw.
	SyncStale SyncState = "stale"
	// SyncUnavailable: Portfolio could not be read and no rows were ever
	// saved.
	SyncUnavailable SyncState = "unavailable"
)

// SyncStatus is the owner-facing state of the Portfolio rows, with when
// Portfolio produced them (zero when there are none).
type SyncStatus struct {
	State      SyncState
	ObservedAt time.Time
}

// Shown is the Portfolio schedule the Inbox and Today show: the latest valid
// observation, else the last complete one.
func (v ScheduleView) Shown() *ScheduleEnvelope {
	if v.Current != nil {
		return v.Current
	}
	return v.LastGood
}

// Status derives the owner-facing state at now. owned is whether the
// workspace is the one Portfolio belongs to; another workspace with no rows
// has no Portfolio at all.
func (v ScheduleView) Status(now time.Time, owned bool) SyncStatus {
	shown := v.Shown()
	if shown == nil {
		if !owned {
			return SyncStatus{State: SyncNone}
		}
		return SyncStatus{State: SyncUnavailable}
	}
	status := SyncStatus{State: SyncCurrent, ObservedAt: shown.ObservedAt}
	switch {
	case v.Observation.State == "unavailable" || v.Observation.State == "incompatible":
		// The latest read failed; the rows are what Planner saw before.
		status.State = SyncStale
	case shown.Version != 2 || shown.FreshUntil.IsZero() || !now.Before(shown.FreshUntil):
		// Legacy rows carry no freshness and are never presented as current.
		status.State = SyncStale
	}
	return status
}
