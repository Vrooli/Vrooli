package domains

import (
	"notification-hub/cli/domains/channels"
	"notification-hub/cli/domains/conversations"
	"notification-hub/cli/domains/delivery"
	"notification-hub/cli/domains/integrations"
	"notification-hub/cli/domains/notifications"
	"notification-hub/cli/domains/pages"
	"notification-hub/cli/domains/permissions"
	"notification-hub/cli/domains/recipients"

	"github.com/vrooli/cli-core/cliapp"
)

// CommandGroups aggregates flat command groups from domain packages.
//
// Keep app.go focused on CLI metadata and cli-core wiring. As the scenario
// grows, add domains like domains/tasks or domains/projects and append their
// registrations here. For greenfield scenarios, domain packages are the
// default architecture; do not treat flat command files as the long-term plan.
func CommandGroups(core *cliapp.ScenarioApp) []cliapp.CommandGroup {
	_ = core
	return nil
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
	group, err := notifications.Register(core, manifest)
	if err != nil {
		return nil, err
	}
	channelsGroup, err := channels.Register(core, manifest)
	if err != nil {
		return nil, err
	}
	deliveryGroup, err := delivery.Register(core, manifest)
	if err != nil {
		return nil, err
	}
	conversationsGroup, err := conversations.Register(core, manifest)
	if err != nil {
		return nil, err
	}
	recipientsGroup, err := recipients.Register(core, manifest)
	if err != nil {
		return nil, err
	}
	integrationsGroup, err := integrations.Register(core, manifest)
	if err != nil {
		return nil, err
	}
	pagesGroup, err := pages.Register(core, manifest)
	if err != nil {
		return nil, err
	}
	permissionsGroup, err := permissions.Register(core, manifest)
	if err != nil {
		return nil, err
	}
	return []cliapp.SubcommandGroup{group, channelsGroup, deliveryGroup, conversationsGroup, recipientsGroup, integrationsGroup, pagesGroup, permissionsGroup}, nil
}
