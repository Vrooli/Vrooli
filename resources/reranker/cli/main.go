package main

import (
	"fmt"
	"os"

	"github.com/vrooli/vrooli/resources/reranker/cli/internal/gateway"
	"github.com/vrooli/vrooli/resources/reranker/cli/internal/models"

	"github.com/vrooli/cli-core/cliapp"
	"github.com/vrooli/vrooli/internal/tuning"
	"github.com/vrooli/vrooli/packages/capacity/activityedge"
	"github.com/vrooli/vrooli/packages/capacity/companion"
	"github.com/vrooli/vrooli/packages/capacity/residentcli"
)

const (
	appName    = "reranker"
	appVersion = "0.1.0"
)

var (
	buildFingerprint = "unknown"
	buildTimestamp   = "unknown"
	buildSourceRoot  = ""
)

func main() {
	app, err := newApp()
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}
	if err := app.CLI.Run(os.Args[1:]); err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}
}

func newApp() (*cliapp.ResourceApp, error) {
	env := cliapp.StandardResourceEnv(appName, cliapp.ResourceEnvOptions{})
	app, err := cliapp.NewResourceApp(cliapp.ResourceOptions{
		Name:                appName,
		Version:             appVersion,
		Description:         "Reranker resource CLI",
		SourceRootEnvVars:   env.SourceRootEnvVars,
		ControlPlaneEnvVars: env.ControlPlaneEnvVars,
		BuildFingerprint:    buildFingerprint,
		BuildTimestamp:      buildTimestamp,
		BuildSourceRoot:     buildSourceRoot,
	})
	if err != nil {
		return nil, err
	}
	edge, err := residentcli.Edge(appName)
	if err != nil {
		return nil, err
	}
	app.SetCommandsWithSubgroups(
		append(app.StandardLifecycleCommands(), models.StatusCommand(nil), cliapp.CommandGroup{
			Title: "Capacity",
			Commands: []cliapp.Command{{
				Name:        "capacity-sync",
				Description: "Renew an existing reranker claim (legacy companion)",
				Usage:       "resource-reranker capacity-sync --parent-pid pid [--interval 15s] [--once]",
				Run: func(args []string) error {
					return companion.Run(companion.CommandOptions{Config: companion.Config{
						Resource: appName, RenewOnly: true,
						Interval: companion.PollInterval(os.Getenv, "RERANKER_CAPACITY_SYNC_INTERVAL", tuning.CompanionCapacitySyncInterval()),
					}}, args)
				},
			}, activityedge.Command(edge), activityedge.BridgeCommand()},
		}),
		[]cliapp.SubcommandGroup{gateway.Commands(nil), models.Commands(nil), residentcli.Commands(appName, nil)},
	)
	return app, nil
}
