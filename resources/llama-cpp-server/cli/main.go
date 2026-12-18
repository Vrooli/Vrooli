package main

import (
	"fmt"
	"os"

	"github.com/vrooli/cli-core/cliapp"
	"github.com/vrooli/vrooli/resources/llama-cpp-server/cli/internal/models"
	"github.com/vrooli/vrooli/resources/llama-cpp-server/cli/internal/runtimecmd"
)

const (
	appName    = "llama-cpp-server"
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
		Name: appName, Version: appVersion,
		Description:       "Managed llama.cpp server runtime owner",
		SourceRootEnvVars: env.SourceRootEnvVars, ControlPlaneEnvVars: env.ControlPlaneEnvVars,
		BuildFingerprint: buildFingerprint, BuildTimestamp: buildTimestamp, BuildSourceRoot: buildSourceRoot,
	})
	if err != nil {
		return nil, err
	}
	groups := app.StandardLifecycleCommands()
	groups = append(groups, cliapp.CommandGroup{Title: "Managed runtime", Commands: []cliapp.Command{runtimecmd.HealthReadyCommand()}})
	app.SetCommandsWithSubgroups(groups, []cliapp.SubcommandGroup{
		models.Commands(os.Getenv, os.Stdout, os.Stderr),
		runtimecmd.Commands(os.Getenv, os.Stdout, os.Stderr),
		runtimecmd.CapacityCommands(os.Getenv, os.Stdout, os.Stderr),
	})
	return app, nil
}
