package domains

import (
	"brand-manager/cli/domains/apply"
	"brand-manager/cli/domains/assets"
	"brand-manager/cli/domains/assignments"
	"brand-manager/cli/domains/brands"
	"brand-manager/cli/domains/candidates"
	"brand-manager/cli/domains/design"
	"brand-manager/cli/domains/discovery"
	"brand-manager/cli/domains/generation"
	"brand-manager/cli/domains/provider"
	"brand-manager/cli/domains/styles"
	"brand-manager/cli/domains/workspace"

	"github.com/vrooli/cli-core/cliapp"
)

// Register managed workflows before the specialized Connect clients.
func SubcommandGroups(core *cliapp.ScenarioApp, manifest []byte) ([]cliapp.SubcommandGroup, error) {
	groups, err := workspace.Register(manifest)
	if err != nil {
		return nil, err
	}
	for _, register := range []func(*cliapp.ScenarioApp, []byte) (cliapp.SubcommandGroup, error){
		brands.Register, candidates.Register, styles.Register, assignments.Register, assets.Register,
		generation.Register, apply.Register, discovery.Register, design.Register, provider.Register,
	} {
		group, err := register(core, manifest)
		if err != nil {
			return nil, err
		}
		groups = append(groups, group)
	}
	return groups, nil
}
