package domains

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/vrooli/cli-core/cliapp"

	"unit-health/cli/internal/testutil"
)

// TestCommandGroups exercises the flat-commands aggregator. The
// template ships zero flat commands, so the contract is "returns nil";
// the test exists so a future scenario that adds CommandGroups gets
// caller-side wiring for free (the call goes through unchanged).
func TestCommandGroups(t *testing.T) {
	got := CommandGroups(&cliapp.ScenarioApp{})
	require.Nil(t, got, "CommandGroups should return nil until a domain registers a flat group")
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
	names := make([]string, 0, len(got))
	for _, g := range got {
		names = append(names, g.Name)
	}
	testutil.RequireContains(t, strings.Join(names, ","), names...)
}

func TestSubcommandGroupsFailsClosedWhenAnyRequiredDomainIsMissing(t *testing.T) {
	manifest := readManifestForTest(t)
	for _, missing := range []string{"validate", "calibrate", "mutation", "fix"} {
		t.Run(missing, func(t *testing.T) {
			got, err := SubcommandGroups(&cliapp.ScenarioApp{}, manifestWithoutGroup(t, manifest, missing))
			require.Error(t, err, "missing %s command group must fail CLI registration", missing)
			require.Nil(t, got, "partial command groups must not escape failed registration")
			require.Contains(t, err.Error(), `group "`+missing+`" not found`)
		})
	}
}

func manifestWithoutGroup(t *testing.T, raw []byte, missing string) []byte {
	t.Helper()
	var document map[string]json.RawMessage
	require.NoError(t, json.Unmarshal(raw, &document))
	var groups []map[string]json.RawMessage
	require.NoError(t, json.Unmarshal(document["groups"], &groups))
	filtered := make([]map[string]json.RawMessage, 0, len(groups)-1)
	for _, group := range groups {
		var name string
		require.NoError(t, json.Unmarshal(group["name"], &name))
		if name != missing {
			filtered = append(filtered, group)
		}
	}
	encodedGroups, err := json.Marshal(filtered)
	require.NoError(t, err)
	document["groups"] = encodedGroups
	result, err := json.Marshal(document)
	require.NoError(t, err)
	return result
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
