package modules

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/vrooli/api-core/endpoints/gen"
)

func TestAllEndpointsExposeStableConnectContracts(t *testing.T) {
	endpoints := AllEndpoints()
	seen := map[string]bool{}
	for _, endpoint := range endpoints {
		if endpoint.ID == "" || endpoint.Path == "" || endpoint.Method == "" || endpoint.Category == "" {
			t.Errorf("incomplete endpoint: %#v", endpoint)
		}
		if seen[endpoint.ID] {
			t.Errorf("duplicate endpoint id %q", endpoint.ID)
		}
		seen[endpoint.ID] = true
	}
}

// Validate both sides of the published API and CLI inventory. A count alone
// misses individual commands that disappeared while other endpoints grew.
func TestEndpointInventoryMatchesManifest(t *testing.T) {
	root := filepath.Join("..", "..", "..")
	output := filepath.Join(t.TempDir(), "endpoints.json")
	if err := gen.Generate(AllEndpoints(), filepath.Join(root, "cli", "manifest.json"), output); err != nil {
		t.Fatal(err)
	}
	want, err := os.ReadFile(output)
	if err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(root, ".vrooli", "endpoints.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Fatal("published endpoint inventory is stale. Run make endpoints from deployment-manager")
	}
}
