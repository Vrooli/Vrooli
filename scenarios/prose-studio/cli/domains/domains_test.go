package domains

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/vrooli/cli-core/cliapp"
)

// TestCommandGroups ensures the first-class writing command is wired into
// the scenario app's top-level command surface.
func TestCommandGroups(t *testing.T) {
	got := CommandGroups(&cliapp.ScenarioApp{})
	require.Len(t, got, 1)
	require.Equal(t, "write", got[0].Commands[0].Name)
	require.True(t, got[0].Commands[0].NeedsAPI)
}

// TestSubcommandGroups proves the aggregator returns whatever domains
// are wired in domains.go without panicking, and that every registered
// group has the load-bearing fields (Name + Subcommands) populated.
//
// Deliberately flexible on count and name: scenarios add and remove
// domain packages over time, and pinning "exactly 1 group named X"
// breaks the moment a scenario swaps the canonical reference for its
// own first domain. The catch-the-typo failure mode (a domain registers
// but forgets to set Name or has no
// subcommands) still fails this test loudly.
func TestSubcommandGroups(t *testing.T) {
	manifest := readManifestForTest(t)
	got, err := SubcommandGroups(&cliapp.ScenarioApp{}, manifest)
	require.NoError(t, err, "SubcommandGroups must build cleanly from cli/manifest.json")
	require.NotNil(t, got, "SubcommandGroups must return a slice (possibly empty), not nil")
	for i, g := range got {
		require.NotEmpty(t, g.Name, "group[%d].Name must be set", i)
		require.NotEmpty(t, g.Subcommands, "group[%d] (%s) must register at least one subcommand", i, g.Name)
	}
}

// TestDocumentOperationsHaveCLICommands prevents agents from falling back to
// direct HTTP calls for document lifecycle and deliverable operations. Each
// command must be declared in the manifest and resolve to a registered RPC
// handler, which SubcommandGroups validates while loading the manifest.
func TestDocumentOperationsHaveCLICommands(t *testing.T) {
	groups, err := SubcommandGroups(&cliapp.ScenarioApp{}, readManifestForTest(t))
	require.NoError(t, err)

	commands := make(map[string]bool)
	for _, group := range groups {
		for _, command := range group.Subcommands {
			commands[command.Name] = true
		}
	}

	for _, name := range []string{
		"document-list", "document-show", "document-create", "document-assemble",
		"document-resume", "document-asset-add", "document-asset-remove", "document-render",
	} {
		require.True(t, commands[name], "prose-studio prose %s must be available", name)
	}
}

// readManifestForTest reads cli/manifest.json from the parent cli/ directory
// (this test runs in cli/domains/). Mirrors what the embed in main does,
// but at test time the embed isn't available since this package is not main.
func readManifestForTest(t *testing.T) []byte {
	t.Helper()
	bytes, err := os.ReadFile(filepath.Join("..", "manifest.json"))
	require.NoError(t, err, "read cli/manifest.json")
	return bytes
}
