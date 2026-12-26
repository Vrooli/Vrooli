package domains

import (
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
	"image-tools/cli/domains/video"

	"github.com/vrooli/api-core/localhttp/browserbridge"
	"github.com/vrooli/cli-core/cliapp"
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
	jobsGroup, err := jobs.Register(core, manifest)
	if err != nil {
		return nil, err
	}
	modelsGroup, err := models.Register(core, manifest)
	if err != nil {
		return nil, err
	}
	adaptersGroup, err := adapters.Register(core, manifest)
	if err != nil {
		return nil, err
	}
	backendsGroup, err := backends.Register(core, manifest)
	if err != nil {
		return nil, err
	}
	opsGroup, err := ops.Register(core, manifest)
	if err != nil {
		return nil, err
	}
	aiGroup, err := ai.Register(core, manifest)
	if err != nil {
		return nil, err
	}
	analyzeGroup, err := analyze.Register(core, manifest)
	if err != nil {
		return nil, err
	}
	settingsGroup, err := settings.Register(core, manifest)
	if err != nil {
		return nil, err
	}
	looksGroup, err := looks.Register(core, manifest)
	if err != nil {
		return nil, err
	}
	selectGroup, err := selection.Register(core, manifest)
	if err != nil {
		return nil, err
	}
	diffGroup, err := diff.Register(core, manifest)
	if err != nil {
		return nil, err
	}
	safetyGroup, err := safety.Register(core, manifest)
	if err != nil {
		return nil, err
	}
	preparationGroup, err := preparation.Register(core, manifest)
	if err != nil {
		return nil, err
	}
	qualityGroup, err := quality.Register(core, manifest)
	if err != nil {
		return nil, err
	}
	measuresGroup, err := measures.Register(core, manifest)
	if err != nil {
		return nil, err
	}
	libraryGroup, err := library.Register(core, manifest)
	if err != nil {
		return nil, err
	}
	return []cliapp.SubcommandGroup{preparationGroup, qualityGroup, measuresGroup, libraryGroup, jobsGroup, modelsGroup, adaptersGroup, backendsGroup, opsGroup, video.Register(core), aiGroup, analyzeGroup, settingsGroup, looksGroup, selectGroup, diffGroup, safetyGroup}, nil
}
