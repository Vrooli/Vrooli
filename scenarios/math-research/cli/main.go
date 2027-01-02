package main

import (
	_ "embed"
	"fmt"
	"os"
	"time"

	"github.com/vrooli/cli-core/cliapp"
)

const appName = "math-research"

var (
	buildFingerprint = "unknown"
	buildTimestamp   = "unknown"
	buildSourceRoot  = ""
)

//go:embed manifest.json
var manifest []byte

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	groups, err := commandGroups()
	if err != nil {
		return err
	}
	app, err := cliapp.NewStandardScenarioApp(cliapp.StandardScenarioOptions{
		Name: appName, Version: "0.1.0", Description: "Formal mathematical research",
		BuildFingerprint: buildFingerprint, BuildTimestamp: buildTimestamp, BuildSourceRoot: buildSourceRoot,
		AllowAnonymous: true, DefaultHTTPTimeout: 150 * time.Second,
		SubcommandGroups: func(*cliapp.ScenarioApp) []cliapp.SubcommandGroup { return groups },
	})
	if err != nil {
		return err
	}
	return app.CLI.Run(args)
}
