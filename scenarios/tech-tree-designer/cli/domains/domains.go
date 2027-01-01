package domains

import (
	"tech-tree-designer/cli/domains/assessment"
	"tech-tree-designer/cli/domains/atlas"
	"tech-tree-designer/cli/domains/graph"
	"tech-tree-designer/cli/domains/ontology"
	"tech-tree-designer/cli/domains/planning"
	"tech-tree-designer/cli/domains/review"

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

// Each domain binds the commands it owns to the same embedded manifest.
func SubcommandGroups(core *cliapp.ScenarioApp, manifest []byte) ([]cliapp.SubcommandGroup, error) {
	domains := []func(*cliapp.ScenarioApp, []byte) (cliapp.SubcommandGroup, error){
		assessment.Register, atlas.Register, graph.Register, ontology.Register, planning.Register, review.Register,
	}
	groups := make([]cliapp.SubcommandGroup, 0, len(domains))
	for _, register := range domains {
		group, err := register(core, manifest)
		if err != nil {
			return nil, err
		}
		groups = append(groups, group)
	}
	return groups, nil
}
