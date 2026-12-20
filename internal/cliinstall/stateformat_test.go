package cliinstall

import (
	"reflect"
	"testing"

	"github.com/vrooli/vrooli/internal/stateformat"
)

func TestStateFormatDescribesTheInstallationInventory(t *testing.T) {
	store, err := StateFormat()
	if err != nil {
		t.Fatal(err)
	}
	if err := stateformat.SortStores([]stateformat.Store{store}); err != nil {
		t.Fatalf("state format is invalid: %v", err)
	}
	if store.Write != 3 || !reflect.DeepEqual(store.Reads, []stateformat.Version{2, 3}) || store.AdditiveFrom != 0 {
		t.Fatalf("store = %s@v%d reads=%v additive_from=%d, want v3 reads [2 3] and no additive claim", store.Name, store.Write, store.Reads, store.AdditiveFrom)
	}
	if got := store.Schemas[store.Write]; got != installationInventoryV3SchemaDigest {
		t.Fatalf("schema digest = %s, want pinned %s; a deliberate shape change must bump the store version and re-pin", got, installationInventoryV3SchemaDigest)
	}
	if got := store.Schemas[2]; got != installationInventoryV2SchemaDigest {
		t.Fatalf("v2 schema digest = %s, want frozen %s", got, installationInventoryV2SchemaDigest)
	}
	for _, want := range []string{installationRecordPath, installationPlansPattern, installationMetadataGlob, installationManifestGlob} {
		found := false
		for _, declared := range store.StatePaths {
			if declared == want {
				found = true
			}
		}
		if !found {
			t.Fatalf("state paths %v do not declare %s", store.StatePaths, want)
		}
	}
}
