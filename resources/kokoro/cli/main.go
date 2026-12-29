package main

import (
	"context"
	"fmt"
	"os"

	"github.com/vrooli/cli-core/cliapp"
	"github.com/vrooli/vrooli/internal/resources"
	"github.com/vrooli/vrooli/packages/capacity/activityedge"
	"github.com/vrooli/vrooli/packages/capacity/residentcli"
)

const (
	appName    = "kokoro"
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
		Description:         "Kokoro resource CLI",
		SourceRootEnvVars:   env.SourceRootEnvVars,
		ControlPlaneEnvVars: env.ControlPlaneEnvVars,
		BuildFingerprint:    buildFingerprint,
		BuildTimestamp:      buildTimestamp,
		BuildSourceRoot:     buildSourceRoot,
	})
	if err != nil {
		return nil, err
	}
	// Every accelerated resource answers the broker the same way. What a rung
	// means here is this resource's; how the broker asks is the fleet's.
	edge, err := residentcli.Edge(appName)
	if err != nil {
		return nil, err
	}
	app.SetCommandsWithSubgroups(
		append(app.StandardLifecycleCommands(), cliapp.CommandGroup{Title: "Capacity", Commands: []cliapp.Command{activityedge.Command(edge), activityedge.BridgeCommand()}}),
		[]cliapp.SubcommandGroup{residentcli.Commands(appName, requireManagedCPUPlacement)},
	)
	return app, nil
}

// Independent admission shares the GPU without authorizing an older
// controller to restage the service for a CPU handoff.
func requireManagedCPUPlacement(ctx context.Context, label string) error {
	if label == "cpu" {
		return resources.RequireManagedResidentEdge(ctx, appName)
	}
	return nil
}
