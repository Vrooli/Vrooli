package bundles

import (
	runtimeManifest "github.com/vrooli/vrooli/scenarios/scenario-to-desktop/runtime/manifest"
	"os"
	"path/filepath"
	"testing"
)

func TestUIAssetsUseEachEmbeddedDistribution(t *testing.T) {
	repo := t.TempDir()
	root := filepath.Join(repo, "main")
	for _, name := range []string{"main", "helper"} {
		dir := filepath.Join(repo, name, "ui", "dist")
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte(name), 0600); err != nil {
			t.Fatal(err)
		}
	}
	m := &Manifest{Peers: []runtimeManifest.Peer{{Scenario: "helper", BundlePolicy: "embed"}}, Services: []ServiceEntry{
		{ID: "ui", Type: "ui-bundle", DistRoot: "ui/dist"},
		{ID: "helper--ui", Type: "ui-bundle", DistRoot: "peers/helper/ui/dist"},
	}}
	if err := populateAssetMetadata(m, root); err != nil {
		t.Fatal(err)
	}
	main, peer := m.Services[0].Assets[0], m.Services[1].Assets[0]
	if main.Path != "ui/dist/index.html" || peer.Path != "peers/helper/ui/dist/index.html" || main.SHA256 == peer.SHA256 || peer.SizeBytes != 6 {
		t.Fatal(main, peer)
	}
	m.Services[1].DistRoot = "ui/dist"
	if err := ExpandUIAssets(m, root); err == nil {
		t.Fatal("peer accepted another owner's UI")
	}
	m.Services[1].DistRoot = "peers/helper/ui/dist"
	m.Peers[0].BundlePolicy = "discover"
	if err := ExpandUIAssets(m, root); err == nil {
		t.Fatal("unowned UI accepted")
	}
}
