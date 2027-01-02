package census

import (
	"os"
	"path/filepath"
	"testing"

	corestorage "github.com/vrooli/api-core/storage"
	"github.com/vrooli/repo-contract-go/repocontracttest"
)

func TestAnAddedAppAndEverythingKeptOfItIsMeasuredUnderItsName(t *testing.T) {
	root, home := t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("VROOLI_HOME", "")
	repocontracttest.WriteRepoContract(t, root, "scenarios")
	folder := filepath.Join(home, ".vrooli", "apps", "tide-notes")
	write := func(path string, bytes int) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, make([]byte, bytes), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	manifest, pointer := `{"service":{"name":"tide-notes"}}`, `{"schema_version":1,"app":"tide-notes","current":"2.0.0-new","previous":"1.0.0-old"}`
	for _, release := range []string{"1.0.0-old", "2.0.0-new"} {
		write(filepath.Join(folder, release, ".vrooli", "service.json"), 0)
		if err := os.WriteFile(filepath.Join(folder, release, ".vrooli", "service.json"), []byte(manifest), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(folder, "current.json"), []byte(pointer), 0o600); err != nil {
		t.Fatal(err)
	}
	write(filepath.Join(folder, "1.0.0-old", "api", "program"), 100_000)
	write(filepath.Join(folder, "2.0.0-new", "api", "program"), 200_000)
	write(filepath.Join(folder, "data-1766600000000", "data", "app.db"), 50_000)

	inventory, err := corestorage.LoadOwnerInventory(corestorage.InventoryOptions{RepoRoot: root})
	if err != nil {
		t.Fatal(err)
	}
	report, err := ScanInventoryWithPolicy(home, inventory, ScanPolicy{})
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]int64{"app": 200_000, "kept.1.0.0-old": 100_000, "kept.data-1766600000000": 50_000}
	for _, entry := range report.Entries {
		least, ok := want[entry.Name]
		if entry.Owner != "tide-notes" || !ok {
			continue
		}
		if entry.Bytes < least || entry.Bytes > least+1000 {
			t.Errorf("%s holds %d bytes, want about %d", entry.Name, entry.Bytes, least)
		}
		delete(want, entry.Name)
	}
	if len(want) != 0 {
		t.Errorf("not measured: %v", want)
	}
	for _, finding := range report.Findings {
		if finding.Code == "overlap" {
			t.Errorf("counted twice: %+v", finding)
		}
	}
}
