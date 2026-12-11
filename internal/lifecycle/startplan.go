package lifecycle

import (
	"strings"

	"github.com/vrooli/vrooli/internal/scenario"
)

// Plan → execute decomposition of startScenario (plan Phase 2). The runtime
// state is OBSERVED once (observeRuntime, all the IO), the start decision is
// PLANNED purely (planStart, table-tested without processes), and the steps
// are EXECUTED by executeStart. Restart shares the pipeline: it is a start
// whose options carry stopFirst.

// runtimeObservation is everything planStart needs to know about the world:
// the registry view of this instance plus the health and freshness verdicts
// (both only evaluated for an authoritative instance — freshness first, then
// the health probe, preserving the historical evaluation order and cost).
type runtimeObservation struct {
	View           registryRuntimeView
	Healthy        bool
	FreshnessStale bool
}

func (r *Runner) observeRuntime(item scenario.Scenario, forceSetup bool, session *startSession) (runtimeObservation, error) {
	view, err := r.lookupRegistryRuntime(session.context(), item)
	if err != nil {
		return runtimeObservation{}, err
	}
	obs := runtimeObservation{View: view}
	if !view.Authoritative {
		return obs, nil
	}
	// Reuse is gated on FRESHNESS only (not provisioning): a healthy running
	// instance is kept unless a binaries/ui-bundle check is stale.
	stale, _, err := r.setupNeededCached(item, forceSetup, session)
	if err != nil {
		return runtimeObservation{}, err
	}
	obs.FreshnessStale = stale
	obs.Healthy = r.isRegistryRuntimeHealthy(item, view)
	return obs, nil
}

func (o runtimeObservation) planInput() startPlanInput {
	return startPlanInput{
		RegistryPresent:       o.View.Present,
		RegistryAuthoritative: o.View.Authoritative,
		Healthy:               o.Healthy,
		FreshnessStale:        o.FreshnessStale,
	}
}

// startPlanInput is the pure decision input for planStart.
type startPlanInput struct {
	// RegistryPresent: some registry instance row exists for this instance
	// (authoritative or not).
	RegistryPresent bool
	// RegistryAuthoritative: the registry instance survived reconciliation
	// (lease fresh, evidence consistent) and speaks for a live runtime.
	RegistryAuthoritative bool
	// Healthy: the authoritative instance passed the strict data-plane probe
	// (isRegistryRuntimeHealthy). Meaningless unless RegistryAuthoritative.
	Healthy bool
	// FreshnessStale: the freshness engine reports a checked artifact stale.
	// Meaningless unless RegistryAuthoritative (only evaluated then).
	FreshnessStale bool
}

// startAction is the action the executor must take for one observed instance.
// Keeping the action separate from its causes prevents restart policy from
// being encoded as presentation text.
type startAction uint8

const (
	// actionStartFresh launches without stopping a prior runtime.
	actionStartFresh startAction = iota
	// actionReuse keeps the healthy, current runtime and returns AlreadyRunning.
	actionReuse
	// actionReplace retires the observed runtime before starting its replacement.
	actionReplace
)

// restartCauses captures policy facts that made replacement necessary. Causes
// stay typed through planning and become display text only at the logging
// boundary.
type restartCauses struct {
	unhealthy       bool
	stale           bool
	staleRegistry   bool
	explicitRestart bool
}

func (c restartCauses) String() string {
	reasons := make([]string, 0, 2)
	if c.unhealthy {
		reasons = append(reasons, "unhealthy")
	}
	if c.stale {
		reasons = append(reasons, "stale")
	}
	if c.staleRegistry {
		reasons = append(reasons, "stale registry instance")
	}
	if c.explicitRestart {
		reasons = append(reasons, "restart requested")
	}
	return strings.Join(reasons, "; ")
}

// startPlan is planStart's pure output: one action plus the facts that justify
// replacing an existing runtime. Fresh start and reuse have no restart causes.
type startPlan struct {
	Action startAction
	Causes restartCauses
}

// planStart is the pure reuse-vs-restart-vs-fresh decision, table-tested
// without processes. Policy:
//   - authoritative + healthy + fresh → reuse
//   - authoritative but unhealthy or stale → stop, settle, start
//   - present but non-authoritative → stop (cleanup leftover claims), settle, start
//   - absent → fresh start
func planStart(in startPlanInput) startPlan {
	if in.RegistryAuthoritative {
		if in.Healthy && !in.FreshnessStale {
			return startPlan{Action: actionReuse}
		}
		return startPlan{
			Action: actionReplace,
			Causes: restartCauses{unhealthy: !in.Healthy, stale: in.FreshnessStale},
		}
	}
	if in.RegistryPresent {
		return startPlan{Action: actionReplace, Causes: restartCauses{staleRegistry: true}}
	}
	return startPlan{Action: actionStartFresh}
}
