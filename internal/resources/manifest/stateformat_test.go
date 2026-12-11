package manifest

import (
	"testing"

	"github.com/vrooli/vrooli/internal/stateformat"
	"github.com/vrooli/vrooli/internal/stateformat/stateformattest"
)

func TestStateFormatPinsItsShape(t *testing.T) {
	store, err := StateFormat()
	if err != nil {
		t.Fatal(err)
	}
	if err := stateformat.SortStores([]stateformat.Store{store}); err != nil {
		t.Fatalf("state format is invalid: %v", err)
	}
	if store.Write != 3 || len(store.Reads) != 3 || store.Reads[0] != 1 || store.Reads[1] != 2 || store.Reads[2] != 3 {
		t.Fatalf("state versions = write %d reads %v, want write v3 reading v1, v2 and v3", store.Write, store.Reads)
	}
	if got := store.Schemas[1]; got != resourceManifestSchemaDigestV1 {
		t.Fatalf("v1 schema digest = %s, want immutable prior digest %s", got, resourceManifestSchemaDigestV1)
	}
	if got := store.Schemas[2]; got != resourceManifestSchemaDigestV2 {
		t.Fatalf("v2 schema digest = %s, want immutable prior digest %s", got, resourceManifestSchemaDigestV2)
	}
	if got := store.Schemas[store.Write]; got != resourceManifestSchemaDigest {
		t.Fatalf("schema digest = %s, want pinned %s; a deliberate shape change must bump the write version and re-pin", got, resourceManifestSchemaDigest)
	}
	stateformattest.AssertVocabularyCoversConstants(t, stateformattest.Options{
		Dir:        ".",
		Vocabulary: store.Vocabulary,
		Allow: []string{
			"resourceManifestSchemaDigest",
			"resourceManifestSchemaDigestV1",
			"resourceManifestSchemaDigestV2",
			"SchemaPath",
		},
	})
}
