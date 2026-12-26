package domains

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/vrooli/cli-core/cliapp"
)

// TestManifestMatchesRuntime keeps cli/manifest.json the single source of truth
// for the CLI surface. cli-health fails the contracts phase when the runtime
// exposes a command the manifest does not declare; this unit test catches the
// same drift earlier, and also catches a declaration whose shape (arguments or
// flags) no longer matches the command the CLI actually builds.
//
// Commands built in code (generated operation tables and REST-edge commands)
// are declared as local bindings and overlaid onto the manifest-built command
// by cli/internal/cmdmerge. Their declaration must therefore match the code
// command exactly.
func TestManifestMatchesRuntime(t *testing.T) {
	manifest := readManifestForTest(t)
	parsed, err := cliapp.ParseManifest(manifest)
	require.NoError(t, err)

	declared := map[string]map[string]cliapp.ManifestCommand{}
	for _, group := range parsed.Groups {
		commands := map[string]cliapp.ManifestCommand{}
		for _, command := range group.Commands {
			commands[command.Name] = command
		}
		declared[group.Name] = commands
	}

	core := &cliapp.ScenarioApp{}
	groups, err := SubcommandGroups(core, manifest)
	require.NoError(t, err)
	for _, group := range groups {
		assertGroupDeclared(t, declared[group.Name], group.Name, group.Subcommands)
	}

	// Root commands are declared in a flat group (runtime path has no segment).
	for _, group := range CommandGroups(core, manifest) {
		for _, command := range group.Commands {
			found := false
			for _, manifestGroup := range parsed.Groups {
				if !manifestGroup.Flat {
					continue
				}
				if _, ok := declared[manifestGroup.Name][command.Name]; ok {
					found = true
					assertCommandDeclared(t, declared[manifestGroup.Name][command.Name], "", command)
				}
			}
			require.Truef(t, found, "root command %q is not declared in any flat manifest group", command.Name)
		}
	}

	// Every local declaration must be produced by the runtime; a stale local
	// entry would otherwise read like a working command that fails when used.
	built := map[string]bool{}
	for _, group := range groups {
		for _, command := range group.Subcommands {
			built[group.Name+"\x00"+command.Name] = true
		}
	}
	for _, group := range CommandGroups(core, manifest) {
		for _, command := range group.Commands {
			built["\x00"+command.Name] = true
		}
	}
	for name, commands := range declared {
		for commandName, command := range commands {
			if command.Binding.Kind != "local" {
				continue
			}
			require.Truef(t, built[name+"\x00"+commandName] || built["\x00"+commandName],
				"manifest declares local command %q in group %q but the runtime does not build it", commandName, name)
		}
	}
}

func assertGroupDeclared(t *testing.T, commands map[string]cliapp.ManifestCommand, group string, runtime []cliapp.Command) {
	t.Helper()
	for _, command := range runtime {
		declaration, ok := commands[command.Name]
		if !ok {
			t.Errorf("runtime command %q in group %q is undeclared in cli/manifest.json", command.Name, group)
			continue
		}
		assertCommandDeclared(t, declaration, group, command)
	}
}

func assertCommandDeclared(t *testing.T, declaration cliapp.ManifestCommand, group string, command cliapp.Command) {
	t.Helper()
	label := command.Name
	if group != "" {
		label = group + " " + command.Name
	}
	require.Equalf(t, declaration.Description, command.Description, "%s: description drifted from the manifest", label)

	require.Lenf(t, command.Args.Positionals, len(declaration.Positionals), "%s: positional count drifted from the manifest", label)
	for i, positional := range declaration.Positionals {
		actual := command.Args.Positionals[i]
		require.Equalf(t, positional.Name, actual.Name, "%s: positional %d name drifted", label, i)
		require.Equalf(t, positional.Required, actual.Required, "%s: positional %q required drifted", label, positional.Name)
		require.Equalf(t, positional.Repeated, actual.Repeated, "%s: positional %q repeated drifted", label, positional.Name)
	}

	require.Lenf(t, command.Args.Flags, len(declaration.Flags), "%s: flag count drifted from the manifest", label)
	for i, flag := range declaration.Flags {
		actual := command.Args.Flags[i]
		require.Equalf(t, flag.Name, actual.Name, "%s: flag %d name drifted", label, i)
		require.Equalf(t, flag.Bool || flag.Type == "bool", actual.Bool, "%s: flag %q bool drifted", label, flag.Name)
		require.Equalf(t, flag.Required, actual.Required, "%s: flag %q required drifted", label, flag.Name)
		require.Equalf(t, flag.Repeated || flag.Repeatable, actual.Repeated, "%s: flag %q repeated drifted", label, flag.Name)
		require.Equalf(t, flag.Default, actual.Default, "%s: flag %q default drifted", label, flag.Name)
		require.ElementsMatchf(t, flag.Values, actual.Values, "%s: flag %q values drifted", label, flag.Name)
	}
}
