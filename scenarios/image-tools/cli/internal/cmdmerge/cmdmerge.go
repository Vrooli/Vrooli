// Package cmdmerge overlays the exceptional code-defined CLI commands that
// cannot use the manifest handler-family contract.
//
// cli/manifest.json declares generated AI and deterministic command shapes and
// binds them to reusable handler families. This helper remains for the two
// layered REST operations whose multipart shape is not a scalar generated
// operation.
//
// TestManifestMatchesRuntime checks that the layered operation declarations
// still match their runtime implementations.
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
