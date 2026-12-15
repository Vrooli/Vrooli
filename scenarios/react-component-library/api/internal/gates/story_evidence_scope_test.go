package gates

import (
	"path/filepath"
	"testing"
)

func TestStoryEvidenceScopeMatchesCatalogAliases(t *testing.T) {
	root, err := filepath.Abs("../../../../..")
	if err != nil {
		t.Fatal(err)
	}
	ids, err := libraryAssetIDs(root)
	if err != nil {
		t.Fatal(err)
	}
	matched := 0
	for _, catalogID := range ids {
		if scopeReportsAsset(Scope{Assets: []string{"controls.button"}}, catalogID) {
			matched++
		}
	}
	if matched == 0 {
		t.Fatalf("controls.button did not match any catalog/library identity")
	}
	for _, removedID := range []string{"console-clean", "performance", "story_rendered"} {
		if _, ok := Lookup(removedID); ok {
			t.Errorf("retired gate %q remains registered", removedID)
		}
	}
	if _, ok := Lookup("rendered"); !ok {
		t.Fatal("merged rendered gate is not registered")
	}
}
