package main

import (
	"fmt"
	"os"

	"github.com/vrooli/vrooli/resources/reranker/cli/internal/capacitysync"
	"github.com/vrooli/vrooli/resources/reranker/cli/internal/gateway"
	"github.com/vrooli/vrooli/resources/reranker/cli/internal/models"

	"github.com/vrooli/cli-core/cliapp"
	"github.com/vrooli/vrooli/packages/capacity/activityedge"
	"github.com/vrooli/vrooli/packages/capacity/companion"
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
	edge, err := activityedge.ForResource(appName)
	if err != nil {
		return nil, err
	}
	app.SetCommandsWithSubgroups(
		append(app.StandardLifecycleCommands(), models.StatusCommand(nil), cliapp.CommandGroup{
			Title: "Capacity",
			Commands: []cliapp.Command{{
				Name:        "capacity-sync",
				Description: "Keep the reranker VRAM capacity claim alive",
				Usage:       "resource-reranker capacity-sync [--interval 15s] [--once]",
				Run:         capacitysync.Command(nil),
			}, activityedge.Command(edge), activityedge.BridgeCommand()},
		}),
		[]cliapp.SubcommandGroup{gateway.Commands(nil), models.Commands(nil), companion.LifecycleCapacityCommands(companion.LifecycleVerbsConfig{Resource: appName, Steps: capacitySteps()})},
	)
	return app, nil
}

func capacitySteps() []companion.LifecycleStep {
	return []companion.LifecycleStep{
		{Label: "gpu", Action: "restart", Env: []string{"VROOLI_GPU=on"}, Description: "Run on the accelerator, holding its declared VRAM"},
		{Label: "unloaded", Action: "stop", Env: []string{"VROOLI_CAPACITY_UNLOAD=1"}, Description: "Stop the idle reranker and release its GPU reservation"},
	}
}
