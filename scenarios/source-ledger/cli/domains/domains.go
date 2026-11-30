package domains

import (
	"source-ledger/cli/domains/facets"
	"source-ledger/cli/domains/files"
	"source-ledger/cli/domains/forest"
	"source-ledger/cli/domains/journal"
	"source-ledger/cli/domains/measures"
	"source-ledger/cli/domains/policy"
	"source-ledger/cli/domains/publications"
	"source-ledger/cli/domains/recall"
	"source-ledger/cli/domains/rules"
	"source-ledger/cli/domains/scopes"

	"github.com/vrooli/api-core/localhttp/browserbridge"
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
	command := browserbridge.Command(browserbridge.Options{Scenario: "source-ledger", RPCPrefix: "/vrooli.source_ledger."})
	return []cliapp.CommandGroup{{Title: "Local Browser", Commands: []cliapp.Command{command}}}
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
	scopesGroup, err := scopes.Register(core, manifest)
	if err != nil {
		return nil, err
	}
	journalGroup, err := journal.Register(core, manifest)
	if err != nil {
		return nil, err
	}
	recallGroup, err := recall.Register(core, manifest)
	if err != nil {
		return nil, err
	}
	publicationsGroup, err := publications.Register(core, manifest)
	if err != nil {
		return nil, err
	}
	groups = append(groups, scopesGroup, journalGroup, recallGroup, publicationsGroup)
	measuresGroup, err := measures.Register(core, manifest)
	if err != nil {
		return nil, err
	}
	groups = append(groups, measuresGroup)
	policyGroup, err := policy.Register(core, manifest)
	if err != nil {
		return nil, err
	}
	groups = append(groups, policyGroup)
	forestGroup, err := forest.Register(core, manifest)
	if err != nil {
		return nil, err
	}
	facetsGroup, err := facets.Register(core, manifest)
	if err != nil {
		return nil, err
	}
	rulesGroup, err := rules.Register(core, manifest)
	if err != nil {
		return nil, err
	}
	filesGroup, err := files.Register(core, manifest)
	if err != nil {
		return nil, err
	}
	groups = append(groups, forestGroup, facetsGroup, rulesGroup, filesGroup)
	return groups, nil
}
