package main

import (
	"os"

	"personal-planner/cli/domains"

	"github.com/vrooli/cli-core/cliapp"
)

const (
	appName        = "personal-planner"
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

func NewApp() (*App, error) { return newApp(os.Getenv) }

func newApp(getenv func(string) string) (*App, error) {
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
		Description:      "Personal Planner CLI",
		DefaultAPIBase:   defaultAPIBase,
		ExtraAPIEnvVars:  []string{"API_BASE_URL", "VITE_API_BASE_URL"},
		BuildFingerprint: buildFingerprint,
		BuildTimestamp:   buildTimestamp,
		BuildSourceRoot:  buildSourceRoot,
		AllowAnonymous:   true,
		CommandGroups:    domains.CommandGroups,
		SubcommandGroups: subcommandGroups,
	})
	if err != nil {
		return nil, err
	}
	core.HTTPClient.SetHeaderSource(func() map[string]string {
		if getenv("PERSONAL_PLANNER_TEST_MODE") != "1" {
			return nil
		}
		return map[string]string{
			"X-Vrooli-Test-Mode":     "1",
			"X-Vrooli-Test-Lease-ID": getenv("PERSONAL_PLANNER_TEST_LEASE_ID"),
		}
	})
	app.core = core
	return app, nil
}

func (a *App) Run(args []string) error {
	return a.core.CLI.Run(args)
}
