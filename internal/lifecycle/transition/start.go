// Package transition decides lifecycle actions from observations. It has no
// host, registry, build tool or scenario dependencies.
package transition

type Intent string

const (
	Stop              Intent = "stop"
	DemandStop        Intent = "demand_stop"
	Ensure            Intent = "ensure"
	Restart           Intent = "restart"
	ForceSetup        Intent = "force_setup"
	RefreshDependency Intent = "restart_when_stale"
)

type Presence string

const (
	Unverified    Presence = "unverified"
	Absent        Presence = "absent"
	Registered    Presence = "registered"
	Authoritative Presence = "authoritative"
)

type Readiness string

const (
	Serving     Readiness = "serving"
	Unavailable Readiness = "unavailable"
)

type Freshness string

const (
	Unknown Freshness = "unknown"
	Current Freshness = "current"
	Stale   Freshness = "stale"
)

// DemandClaimed is a durable, generation-specific teardown claim. An
// expired lease or an ordinary "stopping" row alone never grants it.
type Demand string

const (
	DemandClaimed   Demand = "claimed"
	DemandActive    Demand = "active"
	DemandUnclaimed Demand = "unclaimed"
)

type Facts struct {
	Intent    Intent
	Presence  Presence
	Readiness Readiness
	Freshness Freshness
	Demand    Demand
}

type Action string

const (
	Retire    Action = "retire"
	Block     Action = "block"
	Launch    Action = "launch"
	Reuse     Action = "reuse"
	Replace   Action = "replace"
	Reconcile Action = "reconcile"
)

// Decide returns the next action, never permission to signal a process.
// Reconcile requires the executor to resolve existing claims under the
// same ownership safeguards as an explicit stop.
func Decide(in Facts) Action {
	if in.Demand == DemandClaimed {
		if in.Intent == DemandStop && in.Presence == Authoritative {
			return Retire
		}
		return Block
	}
	switch in.Intent {
	case Stop:
		switch in.Presence {
		case Authoritative:
			return Retire
		case Absent, Registered:
			return Reconcile
		}
		return Block
	case Restart, Ensure, ForceSetup, RefreshDependency:
	default:
		return Block
	}
	switch in.Presence {
	case Absent:
		return Launch
	case Registered:
		return Reconcile
	case Authoritative:
		// An explicit restart needs ownership proof but does not require a health probe.
		if in.Intent == Restart {
			return Replace
		}
		switch in.Readiness {
		case Unavailable:
			return Replace
		case Serving:
			if in.Intent == ForceSetup || (in.Intent == RefreshDependency && in.Freshness == Stale) {
				return Replace
			}
			return Reuse
		}
	}
	return Block
}
