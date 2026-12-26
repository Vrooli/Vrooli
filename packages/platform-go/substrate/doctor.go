package substrate

import "context"

// Finding is one catalogue kind's honest standing on this machine: whether the
// host offers it, which provider (if any) realizes it in this process, whether
// that provider is ready, and the exact next action to close the gap. It is the
// "improve" half of the operational surface — a gap is named with a remedy,
// never left silent.
type Finding struct {
	Kind       SubstrateKind `json:"kind"`
	Label      string        `json:"label"`
	Local      bool          `json:"local_available"`
	Provider   string        `json:"provider,omitempty"`
	Installed  bool          `json:"provider_installed"`
	NextAction string        `json:"next_action,omitempty"`
}

// DoctorReport is the whole picture: the machine profile plus one finding per
// catalogue kind.
type DoctorReport struct {
	Machine  Machine   `json:"machine"`
	Findings []Finding `json:"findings"`
	// Ready is true unless a provider linked into this process cannot realize a
	// substrate this host actually offers — the one actionable failure. A
	// substrate this host does not offer, or one with no linked provider, is an
	// honest "not here", not a failure.
	Ready bool `json:"ready"`
}

// Doctor explains, per catalogue kind, whether a provider realizes it and what
// would make it usable. It reads the same provider registry and probe the
// resolver uses, so the report cannot drift from the decision. The provider
// registry is populated by whichever packages are linked into the calling
// process, so a report with no providers means "this process links none" rather
// than "nothing exists"; the owning scenario is the authoritative surface.
func Doctor(ctx context.Context) DoctorReport {
	observed := map[SubstrateKind]bool{}
	for _, observation := range Detect() {
		if observation.Available {
			observed[SubstrateKind(observation.ID)] = true
		}
	}
	report := DoctorReport{Machine: CurrentMachine(), Ready: true}
	for _, sub := range Catalogue() {
		finding := Finding{Kind: sub.Kind, Label: sub.Label, Local: observed[sub.Kind]}
		registered := false
		reason := ""
		if providers := ProvidersFor(sub.Kind); len(providers) > 0 {
			declaration := providers[0].Describe(ctx)
			registered = true
			finding.Provider = declaration.Provider
			finding.Installed = declaration.Installed
			reason = declaration.Reason
		}
		switch {
		case registered && finding.Local && !finding.Installed:
			// A provider exists for a substrate this host offers, but cannot
			// realize it now. This is the actionable failure.
			report.Ready = false
			finding.NextAction = "the provider for " + sub.Label + " is not ready here"
			if reason != "" {
				finding.NextAction += ": " + reason
			}
		case finding.Local && !registered:
			finding.NextAction = "this host offers " + sub.Label + "; link a provider (the owning scenario) to realize it"
		case !finding.Local:
			finding.NextAction = "not offered by this host; placement routes it to a capable node if one is registered"
		}
		report.Findings = append(report.Findings, finding)
	}
	return report
}
