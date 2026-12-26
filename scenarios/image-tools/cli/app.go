package main

import (
	"os"
	"strings"

	"image-tools/cli/domains"

	"github.com/vrooli/cli-core/cliapp"
)

const (
	appName        = "image-tools"
	appVersion     = "0.1.0"
	defaultAPIBase = ""
)

var (
	buildFingerprint = "unknown"
	buildTimestamp   = "unknown"
	buildSourceRoot  = ""
)

type App struct {
	core *cliapp.ScenarioApp
}

func NewApp() (*App, error) {
	app := &App{}
	subcommandGroups := func(core *cliapp.ScenarioApp) []cliapp.SubcommandGroup {
		groups, err := domains.SubcommandGroups(core, manifestBytes)
		if err != nil {
			// Manifest parse / binding wiring is a programmer error caught
			// at NewApp time; surface it as a panic so misconfigured builds
			// fail loudly during the first CLI invocation rather than after
			// a user actually runs a command.
			panic(err)
		}
		return groups
	}
	core, err := cliapp.NewStandardScenarioApp(cliapp.StandardScenarioOptions{
		Name:             appName,
		Version:          appVersion,
		Description:      "Image Tools CLI",
		DefaultAPIBase:   defaultAPIBase,
		ExtraAPIEnvVars:  []string{"API_BASE_URL", "VITE_API_BASE_URL"},
		BuildFingerprint: buildFingerprint,
		BuildTimestamp:   buildTimestamp,
		BuildSourceRoot:  buildSourceRoot,
		AllowAnonymous:   true,
		CommandGroups: func(core *cliapp.ScenarioApp) []cliapp.CommandGroup {
			return domains.CommandGroups(core, manifestBytes)
		},
		SubcommandGroups: subcommandGroups,
	})
	if err != nil {
		return nil, err
	}
	// Attribution for local app policies. A shared server derives the
	// caller from the verified service role regardless of this declaration.
	if source := strings.TrimSpace(os.Getenv("IMAGE_TOOLS_APP")); source != "" {
		core.HTTPClient.SetHeaderSource(func() map[string]string { return map[string]string{"X-Image-Tools-App": source} })
	}
	app.core = core
	return app, nil
}

func (a *App) Run(args []string) error {
	return a.core.CLI.Run(args)
}
