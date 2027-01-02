package domains

import (
	"github.com/vrooli/cli-core/cliapp"
	"graphics-studio/cli/domains/catalog"
	"graphics-studio/cli/domains/compose"
	"graphics-studio/cli/domains/generators"
	"graphics-studio/cli/domains/legibility"
	"graphics-studio/cli/domains/release"
	"graphics-studio/cli/domains/render"
	"graphics-studio/cli/domains/scaffold"
	"graphics-studio/cli/domains/surfaces"
)

// CommandGroups aggregates flat command groups from domain packages.
//
// Keep app.go focused on CLI metadata and cli-core wiring. As the scenario
// grows, add domains like domains/tasks or domains/projects and append their
// registrations here. For greenfield scenarios, domain packages are the
// default architecture; do not treat flat command files as the long-term plan.
func CommandGroups(core *cliapp.ScenarioApp) []cliapp.CommandGroup {
	return []cliapp.CommandGroup{{Title: "Listing", Commands: []cliapp.Command{compose.SetCommand(core)}}}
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
	surfacesGroup, err := surfaces.Register(core, manifest)
	if err != nil {
		return nil, err
	}
	catalogGroup, err := catalog.Register(core, manifest)
	if err != nil {
		return nil, err
	}
	scaffoldGroup, err := scaffold.Register(core, manifest)
	if err != nil {
		return nil, err
	}
	generatorsGroup, err := generators.Register(core, manifest)
	if err != nil {
		return nil, err
	}
	composeGroup, err := compose.Register(core, manifest)
	if err != nil {
		return nil, err
	}
	renderGroup, err := render.Register(core, manifest)
	if err != nil {
		return nil, err
	}
	legibilityGroup, err := legibility.Register(core, manifest)
	if err != nil {
		return nil, err
	}
	releaseGroup, err := release.Register(core, manifest)
	if err != nil {
		return nil, err
	}
	return []cliapp.SubcommandGroup{surfacesGroup, catalogGroup, scaffoldGroup, generatorsGroup, composeGroup, renderGroup, legibilityGroup, releaseGroup}, nil
}
