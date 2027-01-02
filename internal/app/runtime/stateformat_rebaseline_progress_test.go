package runtimeapp

import (
	"path/filepath"
	"testing"

	"github.com/vrooli/vrooli/internal/stateformat"
)

func TestRebaselineProgressStateFormatDescribesItsFiles(t *testing.T) {
	store, err := rebaselineProgressStateFormat()
	if err != nil {
		t.Fatal(err)
	}
	if err := stateformat.SortStores([]stateformat.Store{store}); err != nil {
		t.Fatalf("state format is invalid: %v", err)
	}
	if got := store.Schemas[store.Write]; got != rebaselineProgressSchemaDigest {
		t.Fatalf("schema digest = %s, want pinned %s; a deliberate shape change must bump Progress.Version and re-pin", got, rebaselineProgressSchemaDigest)
	}
	// The descriptor must name the same file the transition writer uses, or a
	// forced transition would snapshot a path nothing writes.
	home := t.TempDir()
	paths, err := preparedRebaselineStatePathsForHome(home)
	if err != nil {
		t.Fatal(err)
	}
	// The descriptor's paths are relative to the runtime home; the writer
	// returns absolute paths under it.
	runtimeHome := filepath.Dir(filepath.Dir(paths.transitions))
	written, err := filepath.Rel(runtimeHome, paths.progress)
	if err != nil {
		t.Fatal(err)
	}
	if len(store.StatePaths) != 1 || store.StatePaths[0] != filepath.ToSlash(written) {
		t.Fatalf("state paths = %v, want exactly [%s]", store.StatePaths, filepath.ToSlash(written))
	}
}
