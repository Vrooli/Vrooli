package lifecycle

import (
	"fmt"

	"github.com/vrooli/vrooli/internal/lifecycle/transition"
	"github.com/vrooli/vrooli/internal/scenario"
	"github.com/vrooli/vrooli/internal/scenarioruntime"
)

type runtimeObservation struct {
	View     registryRuntimeView
	Snapshot scenarioruntime.HealthSnapshot
	Facts    transition.Facts
	Reasons  []string
	BuildEnv map[string]string
}

func startIntent(opts StartOptions, forceSetup bool) transition.Intent {
	switch {
	case opts.stopFirst:
		return transition.Restart
	case forceSetup:
		return transition.ForceSetup
	case opts.refreshDependency:
		return transition.RefreshDependency
	default:
		return transition.Ensure
	}
}

func (r *Runner) observeRuntime(item scenario.Scenario, opts StartOptions, forceSetup bool, session *startSession) (runtimeObservation, error) {
	obs := runtimeObservation{Facts: transition.Facts{Intent: startIntent(opts, forceSetup), Presence: transition.Absent, Freshness: transition.Unknown}}
	if opts.restartAfterStop {
		return obs, nil
	}
	ctx := session.context()
	view, err := r.lookupRegistryRuntime(ctx, item)
	if err != nil {
		return obs, err
	}
	obs.View = view
	obs.Facts.Presence = view.presence()
	if !view.Authoritative {
		return obs, nil
	}
	var serving bool
	obs.Snapshot, serving = r.probeRegistryRuntime(ctx, item, view, false)
	if err := ctx.Err(); err != nil {
		return obs, err
	}
	if !serving && obs.Snapshot.Status == scenarioruntime.HealthStatusUnknown {
		// Missing process or generation evidence is insufficient for replacement.
		return obs, fmt.Errorf("cannot verify serving owner of %q: %s", item.Slug, obs.Snapshot.Error)
	}
	obs.Facts.Readiness = transition.Unavailable
	if serving {
		obs.Facts.Readiness = transition.Serving
	}
	err = r.observeFreshness(&obs, item, forceSetup, session)
	if err != nil {
		if ctx.Err() != nil || !serving || obs.Facts.Intent != transition.Ensure {
			return obs, err
		}
		obs.Reasons = []string{err.Error()}
		return obs, nil
	}
	return obs, ctx.Err()
}

// observeFreshness never infers a serving failure from a source read.
// Only affirmative evidence of drift can activate a declared refresh.
func (r *Runner) observeFreshness(obs *runtimeObservation, item scenario.Scenario, forceSetup bool, session *startSession) error {
	ctx, view := session.context(), obs.View
	var err error
	obs.BuildEnv, err = r.compilerBuildEnvironmentForRuntime(ctx, item, view)
	if err != nil {
		return err
	}
	stale, reasons, err := r.setupNeededCachedWithBuildEnv(item, forceSetup, session, obs.BuildEnv)
	if err != nil {
		return err
	}
	obs.Reasons = reasons
	obs.Facts.Freshness = transition.Current
	if stale {
		obs.Facts.Freshness = transition.Stale
		return nil
	}
	if obs.Facts.Readiness == transition.Serving {
		switch {
		case view.Instance.RuntimeReleaseID != item.RetainedReleaseID:
			obs.Facts.Freshness = transition.Stale
			obs.Reasons = append(obs.Reasons, "serving release differs from selected release")
		case view.Instance.BuildIdentity == "":
			obs.Facts.Freshness = transition.Unknown
			obs.Reasons = append(obs.Reasons, "serving build identity unavailable")
		default:
			current, err := scenarioBuildIdentity(item)
			if err != nil {
				obs.Facts.Freshness = transition.Unknown
				obs.Reasons = append(obs.Reasons, err.Error())
			} else if !buildIdentityMatches(view.Instance.BuildIdentity, current) {
				obs.Facts.Freshness = transition.Stale
				obs.Reasons = append(obs.Reasons, "serving build identity differs from current sources")
			}
		}
	}
	return ctx.Err()
}

func (view registryRuntimeView) presence() transition.Presence {
	switch {
	case view.UnverifiedReason != "":
		return transition.Unverified
	case view.Authoritative:
		return transition.Authoritative
	case view.Present:
		return transition.Registered
	default:
		return transition.Absent
	}
}

func (view registryRuntimeView) blockedTransition(name string) error {
	return fmt.Errorf("cannot replace %q while runtime ownership is unverified: %s", name, view.UnverifiedReason)
}
