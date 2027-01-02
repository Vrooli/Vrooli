package schedule

import (
	"testing"

	"github.com/vrooli/vrooli/internal/stateformat"
	"github.com/vrooli/vrooli/internal/stateformat/stateformattest"
)

func TestScheduleFormat(t *testing.T) {
	store, err := StateFormat()
	if err != nil {
		t.Fatal(err)
	}
	if err := stateformat.SortStores([]stateformat.Store{store}); err != nil {
		t.Fatal(err)
	}
	if store.Name != "capacity-schedule" || store.Write != SchemaVersion || len(store.Reads) != 1 ||
		store.Reads[0] != SchemaVersion || store.MigratesFrom != 0 || store.AdditiveFrom != 0 || !store.External {
		t.Fatalf("expected the shared v2 queue only: %+v", store)
	}
	stateformattest.AssertVocabularyCoversConstants(t, stateformattest.Options{
		Dir: ".", Vocabulary: store.Vocabulary,
		Allow: []string{
			// Runner configuration, environment and process names.
			"ModeOff", "ModePassive", "ModeOn", "DefaultOwnerPrefix", "EnvDeferredJobID", "EnvDeferredAttempt", "DefaultUnitPrefix",
			// SQL fragments and the encodings covered by the schema digest.
			"activeLeaseWhere", "recordAttemptSQL", "jobSelectSQL", "timeLayout", "roundSeparator",
		},
	})
	const v2 = "694ddc08ef2776b937a6488f6fe43de1ecf439fb7f7fbc69ae1a0e69c42addea"
	if got := store.Schemas[store.Write]; got != v2 {
		t.Fatalf("v2 schema = %s; check DDL, Command JSON, timestamps and job IDs against the previous writer before declaring a new format", got)
	}
}
