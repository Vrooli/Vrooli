package main

import (
	"fmt"
	"io"
	"strings"

	"github.com/vrooli/cli-core/cliapp"
)

// The writing commands accept free-form text and file streams, so their
// argument parsers run outside the generated RPC tree. Expose the same
// command hierarchy to people and help-tree readers without opening the API.
func localHelp(out io.Writer, args []string) (bool, error) {
	if len(args) < 2 || (args[len(args)-1] != "--help" && args[len(args)-1] != "-h") {
		return false, nil
	}
	switch args[0] {
	case "write", "corpus", "training", "voice":
	default:
		return false, nil
	}
	m, err := cliapp.ParseManifest(manifestBytes)
	if err != nil {
		return true, err
	}
	path := args[:len(args)-1]
	return renderPath(out, cliapp.ManifestGroup{Groups: m.Groups}, path, path)
}

func renderPath(out io.Writer, group cliapp.ManifestGroup, path, remaining []string) (bool, error) {
	if len(remaining) == 0 {
		printGroup(out, group, path)
		return true, nil
	}
	for _, child := range group.Groups {
		if child.Name == remaining[0] {
			return renderPath(out, child, path, remaining[1:])
		}
	}
	if len(remaining) != 1 {
		return false, nil
	}
	for _, cmd := range group.Commands {
		if cmd.Name == remaining[0] {
			printLeaf(out, cmd, path)
			return true, nil
		}
	}
	return false, nil
}

func printLeaf(out io.Writer, cmd cliapp.ManifestCommand, path []string) {
	fmt.Fprintf(out, "%s\n\nUsage: prose-studio %s", cmd.Description, strings.Join(path, " "))
	for _, arg := range cmd.Positionals {
		if arg.Required {
			fmt.Fprintf(out, " <%s>", arg.Name)
		} else {
			fmt.Fprintf(out, " [%s]", arg.Name)
		}
	}
	fmt.Fprintln(out)
	for _, flag := range cmd.Flags {
		fmt.Fprintf(out, "  --%-22s %s\n", flag.Name, flag.Description)
	}
}

func printGroup(out io.Writer, group cliapp.ManifestGroup, path []string) {
	name := strings.Join(path, " ")
	fmt.Fprintf(out, "%s\n\nUsage: prose-studio %s <command> [options]\n", group.Description, name)
	if name == "write" {
		fmt.Fprintln(out, "       prose-studio write <message> [options]")
	}
	fmt.Fprintln(out, "\nCommands:")
	for _, g := range group.Groups {
		fmt.Fprintf(out, "  %-22s %s\n", g.Name, g.Description)
	}
	for _, c := range group.Commands {
		fmt.Fprintf(out, "  %-22s %s\n", c.Name, c.Description)
	}
	if len(path) == 1 || name == "write desk" {
		fmt.Fprintf(out, "\nRun prose-studio %s help for examples.\n", name)
	}
}
