package setup

import (
	"testing"

	"github.com/vrooli/vrooli/internal/stateformat"
)

func TestStateFormatDescribesSetupState(t *testing.T) {
	store, err := StateFormat()
	if err != nil {
		t.Fatal(err)
	}
	if err := stateformat.SortStores([]stateformat.Store{store}); err != nil {
		t.Fatalf("state format is invalid: %v", err)
	}
	if got := store.Schemas[store.Write]; got != setupStateSchemaDigest {
		t.Fatalf("schema digest = %s, want pinned %s; a deliberate shape change must bump the version and re-pin", got, setupStateSchemaDigest)
	}
	if len(store.StatePaths) != 1 || store.StatePaths[0] != setupProgressPathPattern {
		t.Fatalf("state paths = %v, want [%s]", store.StatePaths, setupProgressPathPattern)
	}
}
