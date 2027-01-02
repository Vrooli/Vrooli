package manifest_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vrooli/api-core/storage"
	"github.com/vrooli/vrooli/internal/resources/manifest"
)

func TestManagedModelStorageDeclarations(t *testing.T) {
	root := findRepoRoot(t)
	inventoryRoot := t.TempDir()
	type expectedEntry struct {
		subpath       string
		reclaim       string
		reacquisition string
		sensitive     bool
	}
	expected := map[string]map[string]expectedEntry{
		"ace-step": {
			"models": {subpath: "checkpoints", reclaim: "vrooli resource acquisition model-cache ace-step", reacquisition: "vrooli resource start ace-step"},
		},
		"kokoro": {
			"models": {subpath: "models", reclaim: "vrooli resource acquisition model-cache kokoro", reacquisition: "vrooli resource install kokoro"},
		},
		"speaker-verification": {
			"profiles":        {subpath: "profiles", sensitive: true},
			"model_cache":     {subpath: "model-cache-native"},
			"model_hub_cache": {subpath: "model-cache"},
		},
		"kale-tts": {
			"models":         {subpath: "models/kale-tts-1-nano", reacquisition: "vrooli resource install kale-tts"},
			"runtime-source": {subpath: "source", reacquisition: "vrooli resource install kale-tts"},
		},
	}
	for name := range expected {
		path := filepath.Join(root, "resources", name, "resource.json")
		m, err := manifest.Load(path)
		if err != nil {
			t.Fatal(err)
		}
		if len(m.ManagedService.DataArtifacts) > 0 {
			for _, artifact := range m.ManagedService.DataArtifacts {
				covered := false
				for _, entry := range expected[name] {
					covered = covered || strings.HasPrefix(artifact.Path, entry.subpath+"/")
				}
				if !covered {
					t.Errorf("%s artifact %q lies outside declared model storage", name, artifact.Path)
				}
			}
		}
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		dest := filepath.Join(inventoryRoot, "resources", name)
		if err := os.MkdirAll(dest, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dest, "resource.json"), data, 0o600); err != nil {
			t.Fatal(err)
		}
	}

	inventory, err := storage.LoadOwnerInventory(storage.InventoryOptions{RepoRoot: inventoryRoot})
	if err != nil {
		t.Fatal(err)
	}
	found := map[string]bool{}
	for _, owner := range inventory.Owners {
		if owner.Kind != storage.OwnerResource || expected[owner.ID] == nil {
			continue
		}
		found[owner.ID] = true
		entries := make(map[string]storage.StorageEntry, len(owner.StorageEntries))
		for _, entry := range owner.StorageEntries {
			entries[entry.Name] = entry
		}
		for name, want := range expected[owner.ID] {
			entry := entries[name]
			if entry.Subpath != want.subpath || entry.Class != storage.ClassData || entry.Regenerable || entry.Sensitive != want.sensitive {
				t.Errorf("%s/%s has incorrect authority or path: %+v", owner.ID, name, entry)
			}
			if want.reclaim == "" {
				if entry.Reclaim != nil {
					t.Errorf("%s/%s grants unexpected cleanup authority", owner.ID, name)
				}
			} else if entry.Reclaim == nil || entry.Reclaim.Pruner != "custom" || entry.Reclaim.Command != want.reclaim {
				t.Errorf("%s/%s missing its fenced reclaim route", owner.ID, name)
			}
			if want.reacquisition == "" {
				if entry.Reacquisition != nil {
					t.Errorf("%s/%s claims unverified reacquisition", owner.ID, name)
				}
			} else if entry.Reacquisition == nil || entry.Reacquisition.Command != want.reacquisition || entry.Reacquisition.Evidence == "" {
				t.Errorf("%s/%s missing executable reacquisition evidence", owner.ID, name)
			}
		}
	}
	if len(found) != len(expected) {
		t.Fatalf("inventory found model owners %v, want %d", found, len(expected))
	}
}
