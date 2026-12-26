package resources

import (
	"testing"

	"github.com/vrooli/vrooli/internal/stateformat"
)

func TestResourceStorageStateFormatOwnsNoBytes(t *testing.T) {
	store, err := ResourceStorageStateFormat()
	if err != nil {
		t.Fatal(err)
	}
	if !store.ContractOnly || store.External || store.Discardable || len(store.StatePaths) != 0 {
		t.Fatalf("the layout owns no bytes of its own: %+v", store)
	}
	if err := stateformat.SortStores([]stateformat.Store{store}); err != nil {
		t.Fatalf("store is invalid: %v", err)
	}
}
