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
				Description: "Inspect a pinned Git source (branch, tag or full commit), stage an unsigned scenario package in managed isolation, or bind an existing signed release to the exact pinned artifact",
				Usage:       "source-build --inspect --repository <url|path> --scenario <slug> --version <semver> [--branch <name>|--tag <name>|--commit <sha>] ... | source-build --execution-review <sha256> --repository <url|path> ... | source-build --bind --execution-review <sha256> --signed-entry <file> --component-archive <file> --repository <url|path> ...",
				Run:         commands.Run,
			},
		},
	}
}
