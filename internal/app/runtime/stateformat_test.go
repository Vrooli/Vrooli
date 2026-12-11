package runtimeapp

import (
	"encoding/json"
	"testing"

	"github.com/vrooli/vrooli/internal/stateformat"
)

// Every store the registry declares must be well formed, and every store that
// owns no bytes must say so explicitly. The registry *is* the inventory now, so
// there is no second list to fall out of step with it.
func TestNativeStateFormatManifestCoversEveryOwner(t *testing.T) {
	manifest, err := NativeStateFormatManifest()
	if err != nil {
		t.Fatal(err)
	}
	if err := manifest.Validate(); err != nil {
		t.Fatalf("generated manifest is invalid: %v", err)
	}
	if len(manifest.Stores) != len(versionedStateStores) {
		t.Fatalf("stores = %d, registry = %d; every registered owner must be emitted exactly once", len(manifest.Stores), len(versionedStateStores))
	}
	for _, store := range manifest.Stores {
		if _, declared := versionedStateStores[store.Name]; !declared {
			t.Fatalf("store %q has no registry entry", store.Name)
		}
		if len(store.Schemas) != 1 || store.Schemas[store.Write] == "" {
			t.Fatalf("store %q has no write-version digest: %+v", store.Name, store)
		}
		// A forced transition can only recover a store that declares the files
		// it owns. A store that owns no bytes must say so, so a forgotten path
		// list cannot look like a deliberate contract.
		if len(store.StatePaths) == 0 && !store.ContractOnly && !store.Discardable && !store.External {
			t.Fatalf("store %q declares no state paths and is neither contract-only, discardable nor external", store.Name)
		}
		if store.ContractOnly && store.Discardable || store.ContractOnly && store.External || store.Discardable && store.External {
			t.Fatalf("store %q declares contradictory kinds", store.Name)
		}
	}
}

func TestNativeStateFormatManifestIsDeterministic(t *testing.T) {
	first, err := NativeStateFormatManifest()
	if err != nil {
		t.Fatal(err)
	}
	second, err := NativeStateFormatManifest()
	if err != nil {
		t.Fatal(err)
	}
	if first.Digest != second.Digest {
		t.Fatalf("manifest digest is not deterministic: %s != %s", first.Digest, second.Digest)
	}
}

// TestNativeStateFormatManifestSurvivesTheWire is the contract admission
// depends on: the JSON an image prints is exactly what the other image's probe
// accepts, including the self-digest.
func TestNativeStateFormatManifestSurvivesTheWire(t *testing.T) {
	manifest, err := NativeStateFormatManifest()
	if err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}
	var decoded stateformat.Manifest
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatal(err)
	}
	if err := decoded.Validate(); err != nil {
		t.Fatalf("round-tripped manifest is invalid: %v", err)
	}
	if decoded.Digest != manifest.Digest {
		t.Fatalf("digest changed across the wire: %s != %s", decoded.Digest, manifest.Digest)
	}
}

// The reported contract is the manifest's own digest, never a separate value
// that could disagree with what --state-format prints.
func TestReportedContractIsTheManifestDigest(t *testing.T) {
	manifest, err := NativeStateFormatManifest()
	if err != nil {
		t.Fatal(err)
	}
	if got := NativeStateFormatDigest(); got != manifest.Digest {
		t.Fatalf("reported contract %s != manifest digest %s", got, manifest.Digest)
	}
}
