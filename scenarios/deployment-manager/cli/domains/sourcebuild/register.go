package sourcebuild

import (
	sourcecmd "deployment-manager/cli/sourcebuild"

	"github.com/vrooli/cli-core/cliapp"
)

func Register(app *cliapp.ScenarioApp) cliapp.CommandGroup {
	commands := sourcecmd.New(app.APIClient)
	return cliapp.CommandGroup{
		Title: "Source",
		Commands: []cliapp.Command{
			{
				Name:        "source-build",
				NeedsAPI:    true,
				Description: "Acquire a pinned Git commit and build a scenario source package in managed isolation",
				Usage:       "source-build --repository <url|path> --scenario <slug> --version <semver> [--branch <name> | --tag <name>] [--target package|desktop] [--platform <os>] [--format json]",
				Run:         commands.Run,
			},
		},
	}
}
