package census

import (
	corestorage "github.com/vrooli/api-core/storage"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestOverlapSummaryPreservesPairsAndAttribution(t *testing.T) {
	root := t.TempDir()
	owner := corestorage.OwnerManifest{Kind: corestorage.OwnerResource, ID: "demo", ManifestPath: filepath.Join(root, "resources", "demo", "resource.json")}
	for _, name := range []string{"left", "right"} {
		dir := filepath.Join(root, name)
		if err := os.Mkdir(dir, 0700); err != nil {
			t.Fatal(err)
		}
		for _, file := range []string{"b", "a"} {
			if err := os.WriteFile(filepath.Join(dir, file), []byte("abc"), 0600); err != nil {
				t.Fatal(err)
			}
		}
		owner.StorageEntries = append(owner.StorageEntries, corestorage.StorageEntry{Name: name, Path: corestorage.PortablePath{Value: dir}})
	}
	owner.StorageEntries = append(owner.StorageEntries, corestorage.StorageEntry{Name: "parent", Path: corestorage.PortablePath{Value: root}})
	report, err := ScanInventoryWithPolicy(root, corestorage.OwnerInventory{RepoRoot: root, Owners: []corestorage.OwnerManifest{owner}}, ScanPolicy{Roots: []PolicyRoot{{Path: root}}, FloorBytes: 1})
	if err != nil {
		t.Fatal(err)
	}
	var count int
	for _, f := range report.Findings {
		if f.Code != "overlap" {
			continue
		}
		count++
		if filepath.Base(f.Path) != "a" || !strings.Contains(f.Message, "demo/parent also matched 2 files (6 bytes) attributed to demo/"+filepath.Base(filepath.Dir(f.Path))+".") {
			t.Fatalf("unexpected summary: %+v", f)
		}
	}
	if count != 2 || report.AttributedBytes != 12 || !report.AccountingIdentity {
		t.Fatalf("pairs %d, attributed %d, identity %t", count, report.AttributedBytes, report.AccountingIdentity)
	}
}
