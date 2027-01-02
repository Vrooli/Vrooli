package nodebundle

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vrooli/repo-contract-go/repocontracttest"
	publicbundle "github.com/vrooli/vrooli/packages/node-bundle"
)

func TestWriteRuntimeInfoIncludesSignedCompanionSelection(t *testing.T) {
	root := t.TempDir()
	repocontracttest.WriteRepoContract(t, root, "scenarios")
	for _, name := range publicbundle.RuntimeDocuments() {
		if name == ".vrooli/repo-contract.json" {
			continue
		}
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("{}"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	out := t.TempDir()
	target := publicbundle.Target{OS: "windows", Arch: "amd64"}
	for _, file := range publicbundle.RuntimeFiles(target) {
		body := "synthetic " + file.Asset
		if strings.HasSuffix(file.Asset, publicbundle.SidecarSuffix) {
			body = strings.Repeat("c", 64) + "\n"
		}
		if err := os.WriteFile(filepath.Join(out, file.Asset), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := WriteRuntimeInfo(root, out, "v1.2.3", target); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(out, publicbundle.RuntimeAssetName(target)))
	if err != nil {
		t.Fatal(err)
	}
	var info publicbundle.RuntimeInfo
	if err := json.Unmarshal(raw, &info); err != nil {
		t.Fatal(err)
	}
	companion := publicbundle.CompanionAssetName(target)
	if info.SchemaVersion != publicbundle.RuntimeSchema || info.Assets[companion].Bytes == 0 || info.Assets[companion+publicbundle.SidecarSuffix].Bytes == 0 {
		t.Fatalf("runtime metadata = %+v", info)
	}
	signed := map[string]string{}
	for asset, entry := range info.Assets {
		signed[asset] = entry.SHA256
	}
	if _, err := publicbundle.ReadRuntimeInfo(raw, target, "v1.2.3", signed); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(out, companion)); err != nil {
		t.Fatal(err)
	}
	if err := WriteRuntimeInfo(root, out, "v1.2.3", target); err == nil {
		t.Fatal("wrote metadata without the required companion asset")
	}
}
