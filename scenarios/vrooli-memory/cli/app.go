package main

import (
	"errors"
	"net/http"
	"vrooli-memory/cli/domains"

	"github.com/vrooli/api-core/localhttp"
	"github.com/vrooli/cli-core/cliapp"
	"github.com/vrooli/cli-core/cliutil"
)

const (
	appName    = "vrooli-memory"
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
	commandGroups := func(core *cliapp.ScenarioApp) []cliapp.CommandGroup {
		groups, err := domains.CommandGroups(core, manifestBytes)
		if err != nil {
			panic(err)
		}
		return groups
	}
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
		Name:                    appName,
		Version:                 appVersion,
		Description:             "Vrooli Memory CLI",
		DefaultAPIBase:          localhttp.BaseURL,
		DisableAPIPortDiscovery: true,
		HTTPClientOptions:       cliutil.HTTPClientOptions{Client: &http.Client{Transport: subscriberTransport{localhttp.NewScenarioTransport(appName, true)}}},
		ExtraAPIEnvVars:         []string{"API_BASE_URL", "VITE_API_BASE_URL"},
		BuildFingerprint:        buildFingerprint,
		BuildTimestamp:          buildTimestamp,
		BuildSourceRoot:         buildSourceRoot,
		AllowAnonymous:          true,
		CommandGroups:           commandGroups,
		SubcommandGroups:        subcommandGroups,
	})
	if err != nil {
		return nil, err
	}
	app.core = core
	return app, nil
}

type subscriberTransport struct{ http.RoundTripper }

func (t subscriberTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.Response != nil && req.Header.Get("X-Vrooli-Subscriber-Authorization") != "" {
		return nil, errors.New("subscriber credentials require a direct Memory endpoint")
	}
	return t.RoundTripper.RoundTrip(req)
}

func (a *App) Run(args []string) error {
	return a.core.CLI.Run(args)
}
