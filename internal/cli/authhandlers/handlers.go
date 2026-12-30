// Package authhandlers wires the `vrooli auth` command tree from
// internal/cli/authcli to runnable handlers backed by internal/app/auth.
package authhandlers

import (
	"context"

	"github.com/vrooli/api-core/authn"
	authapp "github.com/vrooli/vrooli/internal/app/auth"
	"github.com/vrooli/vrooli/internal/cli/authcli"
	"github.com/vrooli/vrooli/internal/cli/commandtree"
	"github.com/vrooli/vrooli/internal/cli/rootcli"
	"github.com/vrooli/vrooli/internal/cliout"
)

type statusService struct {
	probes []authapp.SignInProbe
}

func RootHandler[C any](deps rootcli.HandlerDeps[C]) rootcli.Handler[C] {
	specs := buildCommandTable(deps)
	return func(ctx C, args []string) error {
		return rootcli.RunSubcommandSpecs(ctx, args, authcli.RenderCommandHelp, "auth", specs, deps.Stdout)
	}
}

func buildCommandTable[C any](deps rootcli.HandlerDeps[C]) []commandtree.Spec[rootcli.Handler[C]] {
	handlerMap := map[authcli.CommandID]rootcli.Handler[C]{
		authcli.CommandStatus:    statusHandler(deps),
		authcli.CommandFailModes: failModesHandler(deps),
	}
	return commandtree.BindSpecs(authcli.CommandSpecs(), handlerMap)
}

// failModesHandler reads the one declared fail-mode posture from the shared
// authorization layer; it needs no service or network call.
func failModesHandler[C any](deps rootcli.HandlerDeps[C]) rootcli.Handler[C] {
	return rootcli.BindService(deps.Stdout,
		deps.OutputFormat,
		func(ctx C, _ cliout.Format) (struct{}, error) { return struct{}{}, nil },
		func(ctx C, args []string) (authcli.FailModesRequest, error) {
			return authcli.ParseFailModesRequest(args)
		},
		func(_ struct{}, _ authcli.FailModesRequest) (map[string]string, error) {
			return authn.FailModeTable(), nil
		},
		authcli.RenderFailModes,
	)
}

func statusHandler[C any](deps rootcli.HandlerDeps[C]) rootcli.Handler[C] {
	return rootcli.BindService(deps.Stdout,
		deps.OutputFormat,
		func(ctx C, _ cliout.Format) (statusService, error) {
			probes := authapp.DefaultProbes()
			if deps.Probes != nil {
				probes = deps.Probes(ctx)
			}
			return statusService{probes: probes}, nil
		},
		func(ctx C, args []string) (authcli.StatusRequest, error) {
			return authcli.ParseStatusRequest(args)
		},
		func(service statusService, req authcli.StatusRequest) (authapp.Report, error) {
			return authapp.Run(context.Background(), service.probes, authapp.ProbeOptions{CheckExpiry: req.CheckExpiry}), nil
		},
		authcli.RenderStatus,
	)
}
