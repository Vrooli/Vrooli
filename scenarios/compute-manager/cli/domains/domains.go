package domains

import (
	"github.com/vrooli/cli-core/cliapp"

	accountsDomain "compute-manager/cli/domains/accounts"
	activityDomain "compute-manager/cli/domains/activity"
	computersDomain "compute-manager/cli/domains/computers"
	costsDomain "compute-manager/cli/domains/costs"
	instanceDomain "compute-manager/cli/domains/instance"
	limitDomain "compute-manager/cli/domains/limit"
	meterDomain "compute-manager/cli/domains/meter"
	rentalDomain "compute-manager/cli/domains/rental"
	setupDomain "compute-manager/cli/domains/setup"
	watcherDomain "compute-manager/cli/domains/watcher"
)

// CommandGroups aggregates flat command groups from domain packages.
//
// Keep app.go focused on CLI metadata and cli-core wiring. As the scenario
// grows, add domains like domains/tasks or domains/projects and append their
// registrations here. For greenfield scenarios, domain packages are the
// default architecture; do not treat flat command files as the long-term plan.
func CommandGroups(core *cliapp.ScenarioApp, manifest []byte) ([]cliapp.CommandGroup, error) {
	activity, err := activityDomain.Register(core, manifest)
	if err != nil {
		return nil, err
	}
	setup, err := setupDomain.Register(core, manifest)
	if err != nil {
		return nil, err
	}
	return []cliapp.CommandGroup{
		{Title: "Activity", Commands: activity.Subcommands},
		{Title: "Setup", Commands: setup.Subcommands},
	}, nil
}

// EvidenceGroups is every manifest-built command, flat ones included, as the
// primitive evidence reads them.
func EvidenceGroups(core *cliapp.ScenarioApp, manifest []byte) ([]cliapp.SubcommandGroup, error) {
	groups, err := SubcommandGroups(core, manifest)
	if err != nil {
		return nil, err
	}
	activity, err := activityDomain.Register(core, manifest)
	if err != nil {
		return nil, err
	}
	setup, err := setupDomain.Register(core, manifest)
	if err != nil {
		return nil, err
	}
	return append(groups, activity, setup), nil
}

// SubcommandGroups aggregates hierarchical command groups from domain packages.
//
// Each domain package owns a Register(core, manifest) function returning a
// SubcommandGroup built from the scenario's cli/manifest.json. The aggregator
// passes the embedded manifest bytes through unchanged; per-domain Register
// implementations call cliapp.LoadFromManifest with the relevant group name.
//
// This is the CLI side of the domain-module pattern; the API side uses
// the same one-liner-per-domain shape via server.New(deps, modules...).
// See docs/concepts/ARCHITECTURE.md "Domain modules" for the canonical
// pattern when swapping the example domain for your scenario's first
// domain.
//
// For API-backed commands the manifest carries the declarative surface
// (governance, flags, positionals, RPC binding). Handlers stay in
// handlers.go and are wired via the bindings map; refer to
// templates/scenarios/react-vite/docs/internal/SEAMS.md (manifest ↔
// handlers bindings seam) for the contract.
func SubcommandGroups(core *cliapp.ScenarioApp, manifest []byte) ([]cliapp.SubcommandGroup, error) {
	group, err := instanceDomain.Register(core, manifest)
	if err != nil {
		return nil, err
	}
	rentalGroup, err := rentalDomain.Register(core, manifest)
	if err != nil {
		return nil, err
	}
	meterGroup, err := meterDomain.Register(core, manifest)
	if err != nil {
		return nil, err
	}
	accountsGroup, err := accountsDomain.Register(core, manifest)
	if err != nil {
		return nil, err
	}
	limitGroup, err := limitDomain.Register(core, manifest)
	if err != nil {
		return nil, err
	}
	costsGroup, err := costsDomain.Register(core, manifest)
	if err != nil {
		return nil, err
	}
	computersGroup, err := computersDomain.Register(core, manifest)
	if err != nil {
		return nil, err
	}
	watcherGroup, err := watcherDomain.Register(core, manifest)
	if err != nil {
		return nil, err
	}
	groups := []cliapp.SubcommandGroup{computersGroup, rentalGroup, group, meterGroup, accountsGroup, limitGroup, costsGroup, watcherGroup}
	return groups, nil
}
