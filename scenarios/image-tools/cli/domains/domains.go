package domains

import (
	"github.com/vrooli/api-core/localhttp/browserbridge"
	"github.com/vrooli/cli-core/cliapp"

	"image-tools/cli/domains/adapters"
	"image-tools/cli/domains/ai"
	"image-tools/cli/domains/analyze"
	"image-tools/cli/domains/backends"
	"image-tools/cli/domains/diff"
	"image-tools/cli/domains/jobs"
	"image-tools/cli/domains/library"
	"image-tools/cli/domains/looks"
	"image-tools/cli/domains/measures"
	"image-tools/cli/domains/models"
	"image-tools/cli/domains/ops"
	"image-tools/cli/domains/preparation"
	"image-tools/cli/domains/quality"
	"image-tools/cli/domains/safety"
	"image-tools/cli/domains/selection"
	"image-tools/cli/domains/settings"
	"image-tools/cli/domains/tools"
	"image-tools/cli/domains/video"
)

// CommandGroups aggregates flat command groups from domain packages.
//
// Keep app.go focused on CLI metadata and cli-core wiring. As the scenario
// grows, add domains like domains/tasks or domains/projects and append their
// registrations here. For greenfield scenarios, domain packages are the
// default architecture; do not treat flat command files as the long-term plan.
func CommandGroups(core *cliapp.ScenarioApp, manifest []byte) []cliapp.CommandGroup {
	_ = core
	privateBrowser := browserbridge.Command(browserbridge.Options{Scenario: "image-tools", RPCPrefix: "/vrooli.image_tools."})
	return []cliapp.CommandGroup{
		models.RootCommands(core, manifest),
		{Title: "Local Browser", Commands: []cliapp.Command{privateBrowser}},
	}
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
// pattern. Add a domain by registering it here and adding its group to
// cli/manifest.json.
//
// For API-backed commands the manifest carries the declarative surface
// (governance, flags, positionals, RPC binding). Handlers stay in
// handlers.go and are wired via the bindings map; refer to
// templates/scenarios/react-vite/docs/internal/SEAMS.md (manifest ↔
// handlers bindings seam) for the contract.
func SubcommandGroups(core *cliapp.ScenarioApp, manifest []byte) ([]cliapp.SubcommandGroup, error) {
	// Keep help ordering and registration in the same list.
	owners := []func(*cliapp.ScenarioApp, []byte) (cliapp.SubcommandGroup, error){
		tools.Register, tools.Steps, preparation.Register, quality.Register, measures.Register, library.Register,
		jobs.Register, models.Register, adapters.Register, backends.Register, ops.Register, video.Register,
		ai.Register, analyze.Register, settings.Register, looks.Register, selection.Register, diff.Register, safety.Register,
	}
	groups := make([]cliapp.SubcommandGroup, 0, len(owners))
	for _, register := range owners {
		group, err := register(core, manifest)
		if err != nil {
			return nil, err
		}
		groups = append(groups, group)
	}
	return groups, nil
}
