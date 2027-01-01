package release

import (
	"scenario-to-cloud/cli/internal/appctx"
	releasecmd "scenario-to-cloud/cli/release"

	"github.com/vrooli/cli-core/cliapp"
)

func Register(deps appctx.Dependencies) cliapp.CommandGroup {
	return cliapp.CommandGroup{
		Title: "Releases",
		Commands: []cliapp.Command{
			{
				Name:        "release",
				NeedsAPI:    true,
				Description: "Immutable releases (build a revision-pinned release, get, verify)",
				Usage:       releasecmd.UsageLine(),
				HelpText:    releasecmd.UsageText(),
				Run: func(args []string) error {
					return releasecmd.Run(deps.ReleaseClient, args)
				},
			},
		},
	}
}
