package main

import (
	_ "embed"
	"net/http"

	"command-center/cli/domains"

	"github.com/vrooli/api-core/localhttp"
	"github.com/vrooli/cli-core/cliapp"
	"github.com/vrooli/cli-core/cliutil"
)

const (
	appName    = "command-center"
	appVersion = "0.1.0"
)

var (
	buildFingerprint = "unknown"
	buildTimestamp   = "unknown"
	buildSourceRoot  = ""
)

//go:embed manifest.json
var cliManifest []byte

type App struct {
	core *cliapp.ScenarioApp
}

func NewApp() (*App, error) {
	app := &App{}
	options := cliapp.StandardScenarioOptions{
		Name:             appName,
		Version:          appVersion,
		Description:      "Command Center CLI",
		ExtraAPIEnvVars:  []string{"API_BASE_URL", "VITE_API_BASE_URL"},
		BuildFingerprint: buildFingerprint,
		BuildTimestamp:   buildTimestamp,
		BuildSourceRoot:  buildSourceRoot,
		AllowAnonymous:   true,
		CommandGroups:    domains.CommandGroups,
		SubcommandGroups: func(core *cliapp.ScenarioApp) []cliapp.SubcommandGroup {
			return domains.SubcommandGroups(core, cliManifest)
		},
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
