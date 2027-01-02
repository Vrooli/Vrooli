package performance

import (
	"scenario-to-cloud/cli/internal/appctx"

	"github.com/vrooli/cli-core/cliapp"
)

// Register wires the deployment performance command group.
func Register(deps appctx.Dependencies) cliapp.CommandGroup {
	return cliapp.CommandGroup{
		Title: "Performance",
		Commands: []cliapp.Command{
			{
				Name:        "performance",
				NeedsAPI:    true,
				Description: "Deployment performance measures (duration, downtime, summary)",
				Run:         deps.Performance.Run,
			},
		},
	}
}
