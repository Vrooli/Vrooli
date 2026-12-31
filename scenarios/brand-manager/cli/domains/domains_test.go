package domains

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/vrooli/cli-core/cliapp"
	"github.com/vrooli/cli-core/cliapptest"
	candidates "github.com/vrooli/vrooli/packages/proto/gen/go/brand-manager/v1/candidates"
	styles "github.com/vrooli/vrooli/packages/proto/gen/go/brand-manager/v1/styles"
)

// Every domain must construct successfully from the same embedded manifest.
func TestSubcommandGroups(t *testing.T) {
	manifest := readManifestForTest(t)
	got, err := SubcommandGroups(&cliapp.ScenarioApp{}, manifest)
	require.NoError(t, err, "SubcommandGroups must build cleanly from cli/manifest.json")
	require.NotNil(t, got, "SubcommandGroups must return a slice (possibly empty), not nil")
	cliapptest.RequireAllHandlers(t, got)
	parsed, err := cliapp.ParseManifest(manifest)
	require.NoError(t, err)
	require.Len(t, got, len(parsed.Groups))
	for i, g := range got {
		declared := parsed.FindGroup(g.Name)
		require.NotNil(t, declared)
		require.Len(t, g.Subcommands, len(declared.Commands), g.Name)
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

func TestManifestCoversCandidatesAndStyles(t *testing.T) {
	manifest := readManifestForTest(t)
	cliapp.RequireProtoServiceCoverage(t, manifest, candidates.File_brand_manager_v1_candidates_candidates_proto, "CandidatesService")
	cliapp.RequireProtoServiceCoverage(t, manifest, styles.File_brand_manager_v1_styles_styles_proto, "StylesService")
}
