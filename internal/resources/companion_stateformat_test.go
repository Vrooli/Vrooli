package resources

import (
	"testing"

	"github.com/vrooli/vrooli/internal/stateformat"
)

func TestCompanionStateFormatDescribesPIDRecords(t *testing.T) {
	store, err := CompanionStateFormat()
	if err != nil {
		t.Fatal(err)
	}
	if err := stateformat.SortStores([]stateformat.Store{store}); err != nil {
		t.Fatalf("state format is invalid: %v", err)
	}
	if got := store.Schemas[store.Write]; got != companionStateSchemaDigest {
		t.Fatalf("schema digest = %s, want pinned %s", got, companionStateSchemaDigest)
	}
	if len(store.StatePaths) != 1 || store.StatePaths[0] != "processes/resources/*/*.pid" {
		t.Fatalf("state paths = %v", store.StatePaths)
	}
}
