package setup

import (
	"fmt"
	"slices"
	"strings"

	"github.com/vrooli/vrooli/internal/credentialinventory"
	"github.com/vrooli/vrooli/internal/hostreqkit"
	"github.com/vrooli/vrooli/internal/resources"
	"github.com/vrooli/vrooli/internal/scenario"
)

const (
	ReadinessStatusReady       = "ready"
	ReadinessStatusDegraded    = "degraded"
	ReadinessStatusMissing     = "missing"
	ReadinessStatusUnsupported = "unsupported"

	ReadinessSourceInProcess   = "in_process"
	ReadinessSourceUnavailable = "unavailable"
)

// SetupReadiness is setup's own verdict on whether the host is configured.
//
// Setup computes it in process rather than asking the onboarding API, because
// the onboarding scenario may have been stopped by the operator and a local
// completion check that needs a network call is a weaker contract than the
// marker it replaces. Blockers are addresses and item names only; no credential
// value ever reaches this document.
type SetupReadiness struct {
	Status   string   `json:"status"`
	Blockers []string `json:"blockers,omitempty"`
	Source   string   `json:"source"`
	// Reason explains an unavailable source. A verdict from a source that could
	// not be read is never reported as ready.
	Reason string `json:"reason,omitempty"`
}

// verifySetupReadiness reads the same two populations onboarding reads: the
// declared credential inventory and the resolved host requirements. It is the
// IO half; the decision itself is setupReadinessVerdict, which is pure so its
// rules can be asserted without a host census.
func verifySetupReadiness(root string, report hostreqkit.Report, reportErr error) SetupReadiness {
	return verifySetupReadinessWithScope(root, report, reportErr, nil)
}

func verifySetupReadinessForOptions(root, home string, report hostreqkit.Report, reportErr error, opts Options) SetupReadiness {
	return verifySetupReadinessWithScope(root, report, reportErr, setupCredentialOwnerScope(root, home, opts.Resources, opts.Scenarios))
}

func verifySetupReadinessWithScope(root string, report hostreqkit.Report, reportErr error, ownerScope func(string) bool) SetupReadiness {
	inventory, inventoryErr := credentialinventory.CollectWithOptions(root, credentialinventory.CollectionOptions{OwnerScope: ownerScope})
	return setupReadinessVerdict(inventory, inventoryErr, report, reportErr)
}

// setupCredentialOwnerScope restricts required-credential blockers to the
// project plus the resource and scenario workloads this setup invocation
// selects. A profile that selects no workloads (notably minimal/presence) must
// not report configuration pending for credentials that no selected workload
// consumes. Nil means "include every owner" and is the fail-conservative result
// when discovery cannot be performed.
func setupCredentialOwnerScope(root, home, resourcesSelector, scenariosSelector string) func(string) bool {
	owners := map[string]struct{}{"project": {}}
	resourceSelector := strings.ToLower(strings.TrimSpace(resourcesSelector))
	switch resourceSelector {
	case setupNone:
	case "", "enabled":
		names, err := resources.NewController(root, home).EnabledResourceNames()
		if err != nil {
			return nil
		}
		for _, name := range names {
			owners[strings.ToLower(name)] = struct{}{}
		}
	default:
		for _, raw := range strings.Split(resourceSelector, ",") {
			if name := strings.ToLower(strings.TrimSpace(raw)); name != "" {
				owners[name] = struct{}{}
			}
		}
	}
	scenarioSelector := strings.ToLower(strings.TrimSpace(scenariosSelector))
	switch scenarioSelector {
	case "", setupNone:
	case "all":
		report, err := scenario.DiscoverReport(root, scenario.SandboxEnv{})
		if err != nil {
			return nil
		}
		for _, item := range report.Items {
			owners[strings.ToLower(item.Slug)] = struct{}{}
		}
	default:
		for _, raw := range strings.Split(scenarioSelector, ",") {
			if name := strings.ToLower(strings.TrimSpace(raw)); name != "" {
				owners[name] = struct{}{}
			}
		}
	}
	return func(owner string) bool {
		_, ok := owners[strings.ToLower(strings.TrimSpace(owner))]
		return ok
	}
}

func setupReadinessVerdict(inventory credentialinventory.Result, inventoryErr error, report hostreqkit.Report, reportErr error) SetupReadiness {
	verdict := SetupReadiness{Status: ReadinessStatusReady, Source: ReadinessSourceInProcess}
	blockers := map[string]struct{}{}

	if inventoryErr != nil {
		return SetupReadiness{
			Status: ReadinessStatusUnsupported,
			Source: ReadinessSourceUnavailable,
			Reason: fmt.Sprintf("credential inventory could not be read: %v", inventoryErr),
		}
	}
	for _, address := range inventory.RequiredAbsent {
		blockers[address] = struct{}{}
	}

	if reportErr != nil {
		return SetupReadiness{
			Status: ReadinessStatusUnsupported,
			Source: ReadinessSourceUnavailable,
			Reason: fmt.Sprintf("host requirements could not be inspected: %v", reportErr),
		}
	}
	for _, name := range report.MissingRequired {
		if strings.TrimSpace(name) != "" {
			blockers[name] = struct{}{}
		}
	}

	if len(blockers) > 0 {
		verdict.Status = ReadinessStatusMissing
		verdict.Blockers = make([]string, 0, len(blockers))
		for name := range blockers {
			verdict.Blockers = append(verdict.Blockers, name)
		}
		slices.Sort(verdict.Blockers)
		return verdict
	}
	if len(inventory.RequiredAbsent) == 0 && len(report.MissingOptional) > 0 {
		verdict.Status = ReadinessStatusDegraded
	}
	return verdict
}

// readinessRemediation names the single command that closes the verdict.
func readinessRemediation(verdict SetupReadiness) string {
	switch verdict.Status {
	case ReadinessStatusReady:
		return "Setup and onboarding configuration are complete and verified."
	case ReadinessStatusDegraded:
		return "Setup and onboarding configuration are complete. Optional items remain unresolved; they are listed in `vrooli setup status`."
	default:
		named := ""
		if len(verdict.Blockers) > 0 {
			named = " Unresolved: " + strings.Join(verdict.Blockers, ", ") + "."
		}
		return "Configuration is not verified." + named + " Run `vrooli setup --include-optional --maintenance-window --sudo-mode=ask --onboarding=auto` and answer every question inside Vrooli."
	}
}
