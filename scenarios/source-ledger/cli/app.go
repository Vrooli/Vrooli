package main

import (
	"net/http"

	"source-ledger/cli/domains"

	"github.com/vrooli/api-core/localhttp"
	"github.com/vrooli/cli-core/cliapp"
	"github.com/vrooli/cli-core/cliutil"
)

const (
	appName    = "source-ledger"
	appVersion = "0.1.0"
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
	options := cliapp.StandardScenarioOptions{
		Name:             appName,
		Version:          appVersion,
		Description:      "Source Ledger CLI",
		ExtraAPIEnvVars:  []string{"API_BASE_URL", "VITE_API_BASE_URL"},
		BuildFingerprint: buildFingerprint,
		BuildTimestamp:   buildTimestamp,
		BuildSourceRoot:  buildSourceRoot,
		AllowAnonymous:   true,
		CommandGroups:    domains.CommandGroups,
		SubcommandGroups: subcommandGroups,
	}
	if localhttp.Supported {
		options.DefaultAPIBase = localhttp.BaseURL
		options.DisableAPIPortDiscovery = true
		options.HTTPClientOptions = cliutil.HTTPClientOptions{Client: &http.Client{Transport: localhttp.NewScenarioTransport(appName, true)}}
	}
	core, err := cliapp.NewStandardScenarioApp(options)
	if err != nil {
		return nil, err
	}
	app.core = core
	return app, nil
}

func (a *App) Run(args []string) error {
	return a.core.CLI.Run(args)
}
