package main

import (
	"net/http"
	"os"
	"time"

	"device-control/cli/browser"
	"device-control/cli/domains"

	"github.com/vrooli/api-core/localhttp"
	"github.com/vrooli/cli-core/cliapp"
	"github.com/vrooli/cli-core/cliutil"
)

const (
	appName    = "device-control"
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

func commandTree(core *cliapp.ScenarioApp) ([]cliapp.SubcommandGroup, error) {
	manifest, err := cliapp.ParseManifest(manifestBytes)
	if err != nil {
		return nil, err
	}
	groups, err := domains.SubcommandGroups(core, manifest)
	if err != nil {
		return nil, err
	}
	web, err := browser.Group(core, manifest, buildSourceRoot)
	if err != nil {
		return nil, err
	}
	return append(groups, web), nil
}

func NewApp() (*App, error) {
	var registrationErr error
	options := cliapp.StandardScenarioOptions{
		Name:             appName,
		Version:          appVersion,
		Description:      "Device Control CLI",
		ExtraAPIEnvVars:  []string{"DEVICE_CONTROL_API_BASE_URL", "API_BASE_URL", "VITE_API_BASE_URL"},
		BuildFingerprint: buildFingerprint,
		BuildTimestamp:   buildTimestamp,
		BuildSourceRoot:  buildSourceRoot,
		AllowAnonymous:   true,
		CommandGroups:    domains.CommandGroups,
		SubcommandGroups: func(core *cliapp.ScenarioApp) []cliapp.SubcommandGroup {
			groups, err := commandTree(core)
			registrationErr = err
			return groups
		},
	}
	// A workspace agent must deliver its target credential to the scoped
	// gateway. The OS-owner transport intentionally strips agent credentials.
	if localhttp.Supported && os.Getenv(cliutil.EnvIdentityToken) == "" && os.Getenv(cliutil.AgentSessionEnv) == "" && !cliutil.IsLikelyAgentContext() {
		options.DefaultAPIBase = localhttp.BaseURL
		options.DisableAPIPortDiscovery = true
		options.HTTPClientOptions = cliutil.HTTPClientOptions{Client: &http.Client{Timeout: 30 * time.Second, Transport: localhttp.NewScenarioTransport(appName, true)}}
	}
	core, err := cliapp.NewStandardScenarioApp(options)
	if err != nil {
		return nil, err
	}
	if registrationErr != nil {
		return nil, registrationErr
	}
	return &App{core: core}, nil
}

func (a *App) Run(args []string) error {
	return a.core.CLI.Run(args)
}
