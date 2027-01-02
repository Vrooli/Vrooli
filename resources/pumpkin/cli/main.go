package main

import (
	"fmt"
	"os"
	"strings"

	"github.com/vrooli/cli-core/cliapp"
	"github.com/vrooli/vrooli/internal/resources"
)

var (
	buildFingerprint = "unknown"
	buildTimestamp   = "unknown"
	buildSourceRoot  = ""
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(args []string) error {
	env := cliapp.StandardResourceEnv("pumpkin", cliapp.ResourceEnvOptions{})
	app, err := cliapp.NewResourceApp(cliapp.ResourceOptions{
		Name:                "pumpkin",
		Version:             "0.1.0",
		Description:         "Manage the local Pumpkin Minecraft server",
		SourceRootEnvVars:   env.SourceRootEnvVars,
		ControlPlaneEnvVars: env.ControlPlaneEnvVars,
		BuildFingerprint:    buildFingerprint,
		BuildTimestamp:      buildTimestamp,
		BuildSourceRoot:     buildSourceRoot,
	})
	if err != nil {
		return err
	}
	app.SetCommands(append(app.StandardLifecycleCommands(), cliapp.CommandGroup{
		Title: "World Control",
		Commands: []cliapp.Command{
			{
				Name: "command", Description: "Queue one native console command",
				Run: func(args []string) error { return resources.SendPumpkinCommand(strings.Join(args, " ")) },
			},
			{Name: "plugins-dir", Description: "Print the managed WASM plugin directory", Run: printPath(resources.PumpkinPluginDirectory)},
			{Name: "capture-executable", Description: "Print the verified Pumpkin executable for an isolated production run", Run: printPath(resources.PumpkinCaptureExecutable)},
		},
	}))
	return app.CLI.Run(args)
}

func printPath(resolve func() (string, error)) func([]string) error {
	return func(args []string) error {
		if len(args) != 0 {
			return fmt.Errorf("this command takes no arguments")
		}
		path, err := resolve()
		if err != nil {
			return err
		}
		fmt.Println(path)
		return nil
	}
}
