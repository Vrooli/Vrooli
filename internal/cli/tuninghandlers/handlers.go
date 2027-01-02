// Package tuninghandlers binds the operator-visible tuning registry to the
// manifest-owned CLI command surface.
package tuninghandlers

import (
	"github.com/vrooli/cli-core/cliapp"
	climanifest "github.com/vrooli/vrooli/cli"
	"github.com/vrooli/vrooli/internal/cli/manifestdispatch"
	"github.com/vrooli/vrooli/internal/cli/rootcli"
	"github.com/vrooli/vrooli/internal/cliout"
	"github.com/vrooli/vrooli/internal/tuning"
)

// RegisteredCommandPaths returns the manifest-bound tuning leaves.
func RegisteredCommandPaths() []string { return []string{"tuning list"} }

// RootHandler builds `vrooli tuning` from cli/manifest.json.
func RootHandler[C any](deps rootcli.HandlerDeps[C]) rootcli.Handler[C] {
	return func(ctx C, args []string) error {
		bindings := map[string]func(cliapp.RunContext) error{
			"list": func(runCtx cliapp.RunContext) error {
				levers := tuning.Levers()
				if runCtx.JSON() || deps.Globals(ctx).JSON {
					return cliout.WriteJSON(deps.Stdout(ctx), levers)
				}
				rows := make([][]string, 0, len(levers))
				for _, lever := range levers {
					rows = append(rows, []string{lever.Name, lever.Kind, lever.Environment, lever.CompiledDefault, lever.ResolvedValue, lever.Source})
				}
				return cliout.RenderTable(deps.Stdout(ctx), []string{"NAME", "KIND", "ENVIRONMENT", "COMPILED", "RESOLVED", "SOURCE"}, rows)
			},
		}
		group, err := cliapp.LoadFromManifest(climanifest.Bytes(), "tuning", bindings)
		if err != nil {
			return err
		}
		core := cliapp.NewApp(cliapp.AppOptions{Name: "vrooli tuning", Commands: []cliapp.CommandGroup{{Commands: group.Subcommands}}})
		return core.RunWithWriters(manifestdispatch.WithJSON(args, deps.Globals(ctx).JSON), deps.Stdout(ctx), deps.Stderr(ctx))
	}
}
