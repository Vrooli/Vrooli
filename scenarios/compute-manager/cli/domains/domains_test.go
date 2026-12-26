package domains

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/vrooli/cli-core/cliapp"
)

// TestCommandGroups exercises the flat-commands aggregator. The
// template ships zero flat commands, so the contract is "returns nil";
// the test exists so a future scenario that adds CommandGroups gets
// caller-side wiring for free (the call goes through unchanged).
func TestCommandGroups(t *testing.T) {
	got := CommandGroups(&cliapp.ScenarioApp{})
	require.Nil(t, got, "CommandGroups should return nil until a domain registers a flat group")
}

func TestInstanceManifestHasNoPowerStateVerbs(t *testing.T) { // [REQ:COMPUTEM-P0-007]
	var manifest struct {
		Groups []struct {
			Commands []struct {
				Name string `json:"name"`
			} `json:"commands"`
		} `json:"groups"`
	}
	require.NoError(t, json.Unmarshal(readManifestForTest(t), &manifest))
	for _, group := range manifest.Groups {
		for _, command := range group.Commands {
			name := strings.ToLower(command.Name)
			for _, forbidden := range []string{"pause", "stop", "suspend", "halt", "shutdown"} {
				require.NotEqual(t, forbidden, name, "manifest must not expose a power-state verb")
			}
		}
	}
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

// readManifestForTest reads cli/manifest.json from the parent cli/ directory
// (this test runs in cli/domains/). Mirrors what the embed in main does,
// but at test time the embed isn't available since this package is not main.
func readManifestForTest(t *testing.T) []byte {
	t.Helper()
	bytes, err := os.ReadFile(filepath.Join("..", "manifest.json"))
	require.NoError(t, err, "read cli/manifest.json")
	return bytes
}

func TestBoundOperationsAreNotOmitted(t *testing.T) {
	type rpc struct{ Service, Method string }
	var manifest struct {
		Omitted []rpc
		Groups  []struct{ Commands []struct{ Binding rpc } }
	}
	require.NoError(t, json.Unmarshal(readManifestForTest(t), &manifest))
	for _, group := range manifest.Groups {
		for _, command := range group.Commands {
			require.NotContains(t, manifest.Omitted, command.Binding, "bound RPC is also documented as unavailable")
		}
	}
}
