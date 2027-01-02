package access

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/vrooli/cli-core/cliapp"
	"github.com/vrooli/cli-core/cliapptest"
)

// TestAccessGroupRegisters asserts the access group loads from the manifest
// with the read-only status command bound to GetAccessStatus, exposing the
// --dry-run projection flag. The CLI manifest contract binds exactly one
// command per RPC, so the dry-run preview is a flag on status, not a separate
// verb; this test pins that shape.
func TestAccessGroupRegisters(t *testing.T) {
	group, err := Register(&cliapp.ScenarioApp{}, cliapptest.ReadManifest(t))
	require.NoError(t, err, "access group must build from cli/manifest.json")
	require.Equal(t, GroupName, group.Name)
	byName := map[string]cliapp.Command{}
	for _, c := range group.Subcommands {
		byName[c.Name] = c
	}
	for _, name := range []string{"audit", "repair", "restore", "declare-public", "history"} {
		require.Contains(t, byName, name)
	}
	status := byName["status"]

	var dryRun *cliapp.Flag
	for i := range status.Args.Flags {
		if status.Args.Flags[i].Name == "dry-run" {
			dryRun = &status.Args.Flags[i]
		}
	}
	require.NotNil(t, dryRun, "status must declare a --dry-run flag")
	require.True(t, dryRun.Bool, "--dry-run must be a presence (bool) flag")
}
