package discovery_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"data-backup-manager/internal/discovery"
	"data-backup-manager/internal/sources"

	"github.com/vrooli/api-core/storage"
)

func writeFile(t *testing.T, path, contents string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(contents), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestResourceDataScannerUsesCanonicalOwnerInventory(t *testing.T) {
	root := t.TempDir()
	data := filepath.Join(root, "resources", "fixture", "data")
	writeFile(t, filepath.Join(data, "history.jsonl"), "history")
	writeFile(t, filepath.Join(data, "state.sqlite"), "sqlite")
	writeFile(t, filepath.Join(data, "credentials.json"), "secret")
	if err := os.MkdirAll(filepath.Join(data, "cache"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(root, "resources", "fixture", "cache", "model.bin"), "model")
	writeFile(t, filepath.Join(root, "resources", "fixture", "pinned-models", "weights.bin"), "pinned model")
	writeFile(t, filepath.Join(root, "resources", "fixture", "resource.json"), `{
      "name": "fixture",
      "retention": {"budgets":{"models":{"target":{"kind":"directory","path":"cache"},"max_bytes":"2GiB","max_age":"14d"}}},
      "storage": {"entries": {
		"cache": {"path": "cache", "kind": "dir", "rung": "owned", "class": "cache", "regenerable": true, "budget": {"max_bytes": "2GiB", "max_age": "14d"}},
        "credentials": {"path": "data/credentials.json", "kind": "file", "rung": "owned", "class": "data", "regenerable": false, "sensitive": true},
        "history": {"path": "data/history.jsonl", "kind": "file", "rung": "owned", "class": "data", "regenerable": false, "rationale": "Prompt history."},
        "state": {"path": "data/state.sqlite", "kind": "file", "format": "sqlite", "rung": "owned", "class": "data", "regenerable": false},
        "pinned-models": {"path": "pinned-models", "kind": "dir", "rung": "pinned", "class": "data", "regenerable": false, "reacquisition": {"command": "resource fixture acquire", "evidence": "model-lock.json", "requires_authorization": true, "authorization_rationale": "provider approval"}}
      }}
    }`)

	got, err := discovery.NewResourceDataScannerWithRoot(root, storage.PlatformLinux).Scan(context.Background())
	if err != nil {
		t.Fatalf("scan: %v", err)
	}
	if len(got) != 5 {
		t.Fatalf("got %d candidates, want 5: %+v", len(got), got)
	}
	byName := make(map[string]discovery.TargetCandidate, len(got))
	for _, candidate := range got {
		byName[candidate.Name] = candidate
		if candidate.Owner != "fixture" {
			t.Errorf("owner = %q, want fixture", candidate.Owner)
		}
	}
	if byName["history"].Rationale != "Prompt history." {
		t.Errorf("rationale = %q", byName["history"].Rationale)
	}
	if byName["state"].SourceKind != sources.KindSQLite {
		t.Errorf("state kind = %q, want sqlite", byName["state"].SourceKind)
	}
	if !byName["credentials"].Sensitive {
		t.Error("credentials should remain sensitive")
	}
	if cache, ok := byName["cache"]; !ok || !cache.Reacquirable || cache.BudgetMaxBytes != "2GiB" || cache.BudgetMaxAge != "14d" || cache.Retention != "models max_bytes=2GiB max_age=14d" {
		t.Errorf("owner-declared regenerable/budget evidence missing: %+v", cache)
	}
	model := byName["pinned-models"]
	if !model.Reacquirable || model.ReacquisitionCommand != "resource fixture acquire" || model.ReacquisitionEvidence != "model-lock.json" || !model.ReacquisitionNeedsOperator || model.ReacquisitionAuthReason != "provider approval" {
		t.Errorf("conditional reacquisition evidence missing: %+v", model)
	}
}

func TestResourceDataScannerCoversAllOwnerKindsAndCarriesFindings(t *testing.T) {
	root := t.TempDir()
	owners := []storage.OwnerManifest{
		{Kind: storage.OwnerScenario, ID: "scenario", StorageEntries: []storage.StorageEntry{{Name: "data", Path: storage.PortablePath{Value: filepath.Join(root, "scenario")}, Kind: "file"}}},
		{Kind: storage.OwnerResource, ID: "resource", StorageEntries: []storage.StorageEntry{{Name: "data", Path: storage.PortablePath{Value: filepath.Join(root, "resource")}, Kind: "file"}}},
		{Kind: storage.OwnerTool, ID: "tool", StorageEntries: []storage.StorageEntry{{Name: "data", Path: storage.PortablePath{Value: filepath.Join(root, "tool")}, Kind: "file"}}},
		{Kind: storage.OwnerSafeguard, ID: "safeguard", StorageEntries: []storage.StorageEntry{{Name: "data", Path: storage.PortablePath{Value: filepath.Join(root, "safeguard")}, Kind: "file"}}},
	}
	for _, owner := range owners {
		writeFile(t, filepath.Join(root, owner.ID), owner.ID)
	}
	findings := []storage.InventoryFinding{{Code: "missing_storage_rationale", Severity: "warning", OwnerKind: storage.OwnerTool, OwnerID: "tool", Message: "review"}}
	scanner := discovery.NewResourceDataScannerWithRoot(root, storage.PlatformLinux).WithInventoryLoader(func(storage.InventoryOptions) (storage.OwnerInventory, error) {
		return storage.OwnerInventory{RepoRoot: root, Owners: owners, Findings: findings}, nil
	})

	got, err := scanner.Scan(context.Background())
	if err != nil {
		t.Fatalf("scan: %v", err)
	}
	if len(got) != len(owners) {
		t.Fatalf("got %d candidates, want %d: %+v", len(got), len(owners), got)
	}
	seen := map[string]bool{}
	for _, candidate := range got {
		seen[candidate.Owner] = true
		if candidate.Owner == "tool" && len(candidate.Findings) != 1 {
			t.Fatalf("tool findings = %+v", candidate.Findings)
		}
	}
	for _, owner := range owners {
		if !seen[owner.ID] {
			t.Errorf("missing owner %q", owner.ID)
		}
	}
}

func TestResourceDataScannerSkipsNonApplicableEntries(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "portable")
	writeFile(t, path, "data")
	owner := storage.OwnerManifest{Kind: storage.OwnerResource, ID: "fixture", StorageEntries: []storage.StorageEntry{
		{Name: "windows-only", Path: storage.PortablePath{ByOS: map[storage.Platform]*string{storage.PlatformWindows: &path}}, Kind: "file"},
		{Name: "linux", Path: storage.PortablePath{Value: path}, Kind: "file"},
	}}
	scanner := discovery.NewResourceDataScannerWithRoot(root, storage.PlatformLinux).WithInventoryLoader(func(storage.InventoryOptions) (storage.OwnerInventory, error) {
		return storage.OwnerInventory{Owners: []storage.OwnerManifest{owner}}, nil
	})
	got, err := scanner.Scan(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Name != "linux" {
		t.Fatalf("got %+v, want only linux entry", got)
	}
}

func TestResourceDataScannerFindsScenarioLifecycleDataAlias(t *testing.T) {
	repo := t.TempDir()
	storageRoot := filepath.Join(t.TempDir(), "storage")
	lifecycleData := filepath.Join(repo, "scenarios", "integration-hub", storage.LifecycleDataDirName)
	database := filepath.Join(lifecycleData, "integration-hub.db")
	writeFile(t, database, "sqlite database")
	t.Setenv("VROOLI_STORAGE_ROOT", storageRoot)
	t.Setenv("SCENARIO_NAME", "data-backup-manager")
	t.Setenv("VROOLI_SCENARIO", "data-backup-manager")
	t.Setenv("SCENARIO_DATA_DIR", "")

	owner := storage.OwnerManifest{
		Kind:         storage.OwnerScenario,
		ID:           "integration-hub",
		ManifestPath: filepath.Join(repo, "scenarios", "integration-hub", ".vrooli", "service.json"),
		StorageEntries: []storage.StorageEntry{{
			Name:      "oauth-attempt-database",
			Kind:      "file",
			Class:     storage.ClassData,
			Subpath:   "integration-hub.db",
			Format:    "sqlite",
			Sensitive: true,
		}},
	}
	scanner := discovery.NewResourceDataScannerWithRoot(repo, storage.PlatformLinux).WithInventoryLoader(func(storage.InventoryOptions) (storage.OwnerInventory, error) {
		return storage.OwnerInventory{Owners: []storage.OwnerManifest{owner}}, nil
	})

	got, err := scanner.Scan(context.Background())
	if err != nil {
		t.Fatalf("scan: %v", err)
	}
	if len(got) != 1 {
		t.Fatalf("got %d candidates, want 1: %+v", len(got), got)
	}
	if got[0].Locator != database || got[0].SourceKind != sources.KindSQLite || !got[0].Sensitive {
		t.Fatalf("candidate = %+v, want lifecycle SQLite path marked sensitive", got[0])
	}
}

func TestResourceDataScannerPropagatesInventoryFailure(t *testing.T) {
	want := errors.New("inventory unavailable")
	scanner := discovery.NewResourceDataScannerWithRoot(t.TempDir(), storage.PlatformLinux).WithInventoryLoader(func(storage.InventoryOptions) (storage.OwnerInventory, error) {
		return storage.OwnerInventory{}, want
	})
	if _, err := scanner.Scan(context.Background()); !errors.Is(err, want) {
		t.Fatalf("scan error = %v, want %v", err, want)
	}
}
