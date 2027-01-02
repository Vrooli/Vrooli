package hostwireless

import (
	"testing"

	"github.com/vrooli/vrooli/internal/stateformat"
)

func TestStateFormatIsExternalAndValid(t *testing.T) {
	store, err := StateFormat()
	if err != nil {
		t.Fatal(err)
	}
	if err := stateformat.SortStores([]stateformat.Store{store}); err != nil {
		t.Fatalf("store is invalid: %v", err)
	}
	// The journal is root-owned and the bundles live outside the runtime home;
	// a transition may not claim it can restore them.
	if !store.External || store.ContractOnly || store.Discardable || len(store.StatePaths) != 0 {
		t.Fatalf("host-wireless keeps authoritative bytes outside the runtime home: %+v", store)
	}
}
