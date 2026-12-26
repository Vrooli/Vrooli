package qemu

import (
	"scenario-to-cloud/cli/internal/appctx"
	qemucmd "scenario-to-cloud/cli/qemu"

	"github.com/vrooli/cli-core/cliapp"
)

func Register(deps appctx.Dependencies) cliapp.CommandGroup {
	return cliapp.CommandGroup{
		Title: "QEMU",
		Commands: []cliapp.Command{{
			Name:        "qemu",
			NeedsAPI:    true,
			Description: "Disposable QEMU instance references delegated to Compute Manager",
			Run: func(args []string) error {
				return qemucmd.Run(deps.QEMUClient, args)
			},
		}},
	}
}
