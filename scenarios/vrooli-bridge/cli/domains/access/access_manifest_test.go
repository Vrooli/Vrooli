package access

import (
	"os"
	"path/filepath"
	"testing"

	accessv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/access"

	"github.com/vrooli/cli-core/cliapp"
)

// TestAccessManifestCoversAccessService asserts every RPC on AccessService has a
// manifest command binding (or an `omitted` entry) — catching proto↔CLI drift.
func TestAccessManifestCoversAccessService(t *testing.T) {
	manifest := readManifest(t)
	cliapp.RequireProtoServiceCoverage(t, manifest, accessv1.File_vrooli_bridge_v1_access_access_proto, "AccessService")
}

func readManifest(t *testing.T) []byte {
	t.Helper()
	path := filepath.Join("..", "..", "manifest.json")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return raw
}
