// Package cmdmerge overlays code-defined CLI commands onto the declarations
// the manifest already built.
//
// cli/manifest.json is the CLI's single source of truth: every runtime leaf is
// declared there. Some commands are built in code because their shape comes
// from generated tables (one command per AI operation, one per deterministic
// op) or because they drive a REST multipart edge that a Connect binding cannot
// express. Those code-built commands carry the authoritative ArgSchema and
// RunCtx; this helper replaces the manifest-built placeholder of the same name
// instead of appending a duplicate.
//
// The manifest declarations are kept honest by TestManifestMatchesRuntime: it
// rebuilds the command groups and requires each declaration's positionals,
// flags and description to match the code-built command exactly.
package cmdmerge

import "github.com/vrooli/cli-core/cliapp"

// Overlay replaces same-name commands in group with the code-built versions and
// appends commands the manifest does not declare yet. The returned group keeps
// the manifest's ordering for declared commands and appends new ones in code
// order.
func Overlay(group cliapp.SubcommandGroup, built []cliapp.Command) cliapp.SubcommandGroup {
	if len(built) == 0 {
		return group
	}
	index := make(map[string]int, len(group.Subcommands))
	for i, command := range group.Subcommands {
		index[command.Name] = i
		for _, alias := range command.Aliases {
			index[alias] = i
		}
	}
	for _, command := range built {
		if at, ok := index[command.Name]; ok {
			group.Subcommands[at] = command
			continue
		}
		group.Subcommands = append(group.Subcommands, command)
		index[command.Name] = len(group.Subcommands) - 1
		for _, alias := range command.Aliases {
			index[alias] = len(group.Subcommands) - 1
		}
	}
	return group
}
