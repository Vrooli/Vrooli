// Package browser registers the browser namespace on the Device Control CLI.
package browser

import (
	"path/filepath"

	"device-control/cli/browser/agentaccess"
	"device-control/cli/browser/domains"
	"device-control/cli/browser/internal/appctx"
	"github.com/vrooli/cli-core/cliapp"
	"github.com/vrooli/cli-core/cliutil"
)

func Group(core *cliapp.ScenarioApp, manifest *cliapp.Manifest, sourceRoot string) (cliapp.SubcommandGroup, error) {
	env := cliapp.StandardScenarioEnv("device-control", cliapp.ScenarioEnvOptions{})
	root := cliutil.ResolveSourceRoot(sourceRoot, env.SourceRootEnvVars...)
	if filepath.Base(root) == "cli" {
		root = filepath.Dir(root)
	}
	ctx := &appctx.Context{Name: "device-control", Core: core, ScenarioRoot: root, TokenEnvVars: env.TokenEnvVars}
	group, err := agentaccess.Register(ctx, manifest)
	if err != nil {
		return cliapp.SubcommandGroup{}, err
	}
	group.Groups, err = domains.SubcommandGroups(ctx, manifest)
	if err != nil {
		return cliapp.SubcommandGroup{}, err
	}
	for _, flat := range domains.CommandGroups(ctx) {
		group.Subcommands = append(group.Subcommands, flat.Commands...)
	}
	return group, nil
}
