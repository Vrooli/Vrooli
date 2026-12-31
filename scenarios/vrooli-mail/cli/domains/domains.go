package domains

import (
	"vrooli-mail/cli/domains/accounts"
	"vrooli-mail/cli/domains/delivery"
	"vrooli-mail/cli/domains/drafts"
	"vrooli-mail/cli/domains/messages"
	"vrooli-mail/cli/domains/notes" // EXAMPLE-DOMAIN:notes
	"vrooli-mail/cli/domains/phone"
	"vrooli-mail/cli/domains/review"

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
	groups := []cliapp.SubcommandGroup{}
	messageGroup, err := messages.Register(core, manifest)
	if err != nil {
		return nil, err
	}
	groups = append(groups, messageGroup)
	deliveryGroup, err := delivery.Register(core, manifest)
	if err != nil {
		return nil, err
	}
	groups = append(groups, deliveryGroup)
	draftsGroup, err := drafts.Register(core, manifest)
	if err != nil {
		return nil, err
	}
	groups = append(groups, draftsGroup)
	reviewGroup, err := review.Register(core, manifest)
	if err != nil {
		return nil, err
	}
	groups = append(groups, reviewGroup)
	accountsGroup, err := accounts.Register(core, manifest)
	if err != nil {
		return nil, err
	}
	groups = append(groups, accountsGroup)
	phoneGroup, err := phone.Register(core, manifest)
	if err != nil {
		return nil, err
	}
	groups = append(groups, phoneGroup)
	// EXAMPLE-DOMAIN:notes START
	notesGroup, err := notes.Register(core, manifest)
	if err != nil {
		return nil, err
	}
	groups = append(groups, notesGroup)
	// EXAMPLE-DOMAIN:notes END
	return groups, nil
}
