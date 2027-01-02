package scholarly

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/cli-core/cliapp"
	pb "github.com/vrooli/vrooli/packages/proto/gen/go/web-search/v1/scholarly"
)

func TestScholarlyManifestCoversService(t *testing.T) {
	manifest, err := os.ReadFile(filepath.Join("..", "..", "manifest.json"))
	require.NoError(t, err)
	cliapp.RequireProtoServiceCoverage(t, manifest, pb.File_web_search_v1_scholarly_scholarly_proto, "ScholarlyService")
}
