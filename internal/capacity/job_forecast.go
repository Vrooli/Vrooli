package capacity

import (
	"time"

	"github.com/vrooli/vrooli/internal/hostinventory"
	"github.com/vrooli/vrooli/packages/capacity/kernel"
)

// JobWindow estimates historical room for a fixed demand. Live admission,
// downtime and future contention must still be checked at execution time.
type JobWindow struct {
	Start, End                  time.Time
	Outlook                     string
	LimitingPools, MissingPools []string
}

// JobWindows considers complete UTC recording hours after the current one.
// Elapsed hours remain distinct across clock changes. Never substitute the
// scheduler's quiet-hours fallback for evidence of a fit.
//
// A host that cannot measure how busy its processor is, as every host but Linux,
// still has a forecast. What its load recorded counts, and MissingPools names the
// processor. That alone does not make a window unknown: short of processor, work
// is slower, and only short of memory does it fail.
func JobWindows(snapshot hostinventory.Snapshot, requests []CapacityRequest, hours []UsageHour, now time.Time, run time.Duration) []JobWindow {
	if run <= 0 || run > 24*time.Hour || len(requests) == 0 {
		return nil
	}
	profiles := Profiles(hours)
	host := kernel.Host{}
	unmeasured := map[kernel.Pool]bool{}
	for _, req := range requests {
		pool, state, warn, problem := sensePool(req.ResourceKind, req.GPUIndex, snapshot)
		if problem == "" && state.Total > 0 {
			host[pool] = state
			unmeasured[pool] = warn != "" && pool.Compressible()
		}
	}
	first := now.UTC().Truncate(time.Hour).Add(time.Hour)
	limit := first.Add(24 * time.Hour)
	var windows []JobWindow
	for at := first; !at.Add(run).After(limit); at = at.Add(time.Hour) {
		w := JobWindow{Start: at, End: at.Add(run), Outlook: "room"}
		gap := false
		slots := kernel.SlotsOf(at, run)
		for _, req := range requests {
			pool := poolOf(req.ResourceKind, req.GPUIndex)
			state, sensed := host[pool]
			expected, known := profiles[pool].Expect(slots)
			switch {
			case !sensed:
				gap = true
				w.MissingPools = append(w.MissingPools, string(pool))
			case req.PreferredBytes > state.Total-state.Reserve:
				w.LimitingPools = append(w.LimitingPools, string(pool))
			case !known:
				gap = gap || !unmeasured[pool]
				w.MissingPools = append(w.MissingPools, string(pool))
			case !kernel.Quiet(host, kernel.Outlook{Expected: map[kernel.Pool]int64{pool: expected}}, kernel.Job{Demand: kernel.Demand{pool: req.PreferredBytes}}):
				w.LimitingPools = append(w.LimitingPools, string(pool))
			case unmeasured[pool]:
				w.MissingPools = append(w.MissingPools, string(pool))
			}
		}
		if len(w.LimitingPools) > 0 {
			w.Outlook = "tight"
		} else if gap {
			w.Outlook = "unknown"
		}
		windows = append(windows, w)
	}
	return windows
}
