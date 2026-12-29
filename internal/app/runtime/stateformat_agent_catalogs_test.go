package runtimeapp

import (
	"testing"

	"github.com/vrooli/vrooli/internal/stateformat"
)

func TestAgentCatalogsStateFormatDescribesItsCaches(t *testing.T) {
	store, err := agentCatalogsStateFormat()
	if err != nil {
		t.Fatal(err)
	}
	if err := stateformat.SortStores([]stateformat.Store{store}); err != nil {
		t.Fatalf("state format is invalid: %v", err)
	}
	if got := store.Schemas[store.Write]; got != agentCatalogSchemaDigest {
		t.Fatalf("schema digest = %s, want pinned %s. Compare with `vrooli version --state-format` of the installed program: if it already declares this digest for this version, only re-pin; if not, give the store a new write version, freeze the old digest and pin the new one", got, agentCatalogSchemaDigest)
	}
	if len(store.StatePaths) != 2 {
		t.Fatalf("state paths = %v", store.StatePaths)
	}
}
