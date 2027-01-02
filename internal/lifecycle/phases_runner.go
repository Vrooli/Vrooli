package lifecycle

import (
	"errors"
	"fmt"

	platform "github.com/vrooli/platform-go"
	"github.com/vrooli/vrooli/internal/scenarioruntime"
)

// placeServiceProcess moves a background step's daemon into its own scope
// under the services slice.
//
// A background step is a detached daemon: it outlives the phase, and until
// this call it also inherited the cgroup of whatever started the phase. When
// that was a coding-agent session, the daemon kept the agent's scope alive
// after the agent exited and its tasks and memory stayed charged to the agent
// slice for as long as it ran. On 2026-09-04 seven such scopes held 1,410
// tasks and 20 GB of the agent slice's ceilings, and the ceiling the
// containment safeguard exists to enforce had been consumed by the services
// it was never meant to contain.
//
// Placement is required wherever the platform supports adoption. Otherwise a
// bounded recovery caller's expiry kills an apparently recovered service.
// Off Linux the platform has no adoption primitive and this is a no-op.
func (r *Runner) placeServiceProcess(slug, step, generation string, pid int) error {
	scope := scenarioruntime.ServiceLaunchScopeName(slug, step, generation)
	ref, method, err := r.runtimeDeps().adoptIntoScope(platform.AdoptSpec{
		PID:         pid,
		Scope:       scope,
		Slice:       platform.ServicesSlice,
		Description: fmt.Sprintf("Vrooli service %s (%s)", slug, step),
		Containment: recoveryServiceContainment(slug),
	})
	if err != nil {
		if errors.Is(err, platform.ErrUnsupported) {
			return nil
		}
		return fmt.Errorf("place service %s (%s) in its own scope: %w", slug, step, err)
	}
	r.Logger.Debug("service placed", "scenario", slug, "step", step, "scope", ref.Path, "method", method)
	return nil
}
