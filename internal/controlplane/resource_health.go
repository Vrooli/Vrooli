package controlplane

import (
	"context"
	"time"

	"github.com/vrooli/vrooli/internal/resources"
	resourcecontrol "github.com/vrooli/vrooli/internal/resources/control"
	"github.com/vrooli/vrooli/internal/scenarioruntime"
)

// ResourceHealth says how recently a resource answered. It carries no raw
// diagnostics, which can include addresses, paths, or credentials.
type ResourceHealth struct {
	State      State
	Degraded   bool
	ObservedAt time.Time
}

// ResourceHealth reads the supervisor's observations together. It does not
// run drivers, scan the app catalog, or change a registry on a setup visit.
func (d *Door) ResourceHealth(ctx context.Context) (map[string]ResourceHealth, error) {
	store, err := d.openReader(ctx)
	if err != nil || store == nil {
		return nil, err
	}
	defer store.Close()
	states, err := store.ListEngineStates(ctx)
	if err != nil {
		return nil, err
	}
	now := d.now()
	health := make(map[string]ResourceHealth, len(states))
	for _, seen := range states {
		health[seen.Engine] = resourceHealth(seen, now)
	}
	return health, nil
}

func resourceHealth(seen scenarioruntime.EngineState, now time.Time) ResourceHealth {
	out := ResourceHealth{State: StateUnknown, ObservedAt: seen.ObservedAt}
	if seen.ObservedAt.IsZero() || seen.ObservedAt.After(now) || now.Sub(seen.ObservedAt) > resources.StatusStaleAfter || seen.StatusCode == resourcecontrol.StatusCodeNotObserved {
		return out
	}
	switch {
	case seen.ProbeError != "" || failedHealthCheck(seen.StatusCode) || (seen.Running && seen.Serving != nil && !*seen.Serving):
		out.State = StateTrouble
	case !seen.Installed:
		out.State = StateNotInstalled
	case !seen.Running:
		out.State = StateStopped
	case seen.Serving != nil && *seen.Serving:
		out.State = StateRunning
		out.Degraded = seen.ModeDrift || (seen.Healthy != nil && !*seen.Healthy)
	case seen.Healthy != nil && !*seen.Healthy:
		out.State = StateTrouble
	case seen.Healthy != nil && *seen.Healthy:
		out.State = StateRunning
		out.Degraded = seen.ModeDrift
	}
	return out
}

func failedHealthCheck(code string) bool {
	switch code {
	case "", resourcecontrol.StatusCodeOK, resourcecontrol.StatusCodeModeDrift, resourcecontrol.StatusCodePlacementUndetermined:
		return false
	default:
		return true
	}
}
