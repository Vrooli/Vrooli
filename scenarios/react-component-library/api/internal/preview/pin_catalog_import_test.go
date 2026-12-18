package preview

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

// pinLibrary lays out a library where Child has releases 1.0.8 and 1.0.12 and a
// 1.0.13 draft, and Parent has a released 2.0.0 and a draft 2.0.1-draft.1, both
// with a ledger that observed Child 1.0.8.
func pinLibrary(t *testing.T) (released, draft string) {
	t.Helper()
	root := filepath.Join(t.TempDir(), "library")
	write := func(path, content string) {
		require.NoError(t, os.MkdirAll(filepath.Dir(filepath.Join(root, path)), 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(root, path), []byte(content), 0o644))
	}
	for _, version := range []string{"1.0.8", "1.0.12", "1.0.13-draft.1"} {
		write("components/Child/versions/"+version+"/Child.tsx", "export const Child = 1")
	}
	write("components/Child/component.json", `{"libraryId":"react-component-library:Child"}`)
	ledger := `{"dependencies":[{"libraryId":"react-component-library:Child","major":1,"observed":"1.0.8"}]}`
	for _, version := range []string{"2.0.0", "2.0.1-draft.1"} {
		write("components/Parent/versions/"+version+"/Parent.tsx", "import { Child } from \"@vrooli/react-component-library/Child/1\"")
		write("components/Parent/versions/"+version+"/dependencies.json", ledger)
	}
	return filepath.Join(root, "components/Parent/versions/2.0.0/Parent.tsx"), filepath.Join(root, "components/Parent/versions/2.0.1-draft.1/Parent.tsx")
}

// A major import means different things to a frozen release and to a draft:
// the release keeps what its ledger observed, the draft follows the newest
// release now, so publishing a dependency reaches a dependent's draft with no
// regeneration step in between.
func TestPinCatalogImportFreezesReleasesAndFollowsActiveReleaseForDrafts(t *testing.T) {
	released, draft := pinLibrary(t)
	const specifier = "@vrooli/react-component-library/Child/1"

	got, err := pinCatalogImport(specifier, released)
	require.NoError(t, err)
	require.Equal(t, "@vrooli/react-component-library/Child/1.0.8", got, "a released importer stays on its ledger")

	got, err = pinCatalogImport(specifier, draft)
	require.NoError(t, err)
	require.Equal(t, "@vrooli/react-component-library/Child/1.0.12", got, "a draft follows the active release, never the unreleased draft")

	// Publishing Child 1.0.13 moves the draft and leaves the release where it was.
	childRelease := filepath.Join(filepath.Dir(filepath.Dir(filepath.Dir(filepath.Dir(released)))), "Child", "versions", "1.0.13")
	require.NoError(t, os.MkdirAll(childRelease, 0o755))
	got, err = pinCatalogImport(specifier, draft)
	require.NoError(t, err)
	require.Equal(t, "@vrooli/react-component-library/Child/1.0.13", got)
	got, err = pinCatalogImport(specifier, released)
	require.NoError(t, err)
	require.Equal(t, "@vrooli/react-component-library/Child/1.0.8", got)
}

// A draft needs no ledger at all: nothing derived is read.
func TestPinCatalogImportDraftDoesNotReadItsLedger(t *testing.T) {
	_, draft := pinLibrary(t)
	require.NoError(t, os.Remove(filepath.Join(filepath.Dir(draft), "dependencies.json")))
	got, err := pinCatalogImport("@vrooli/react-component-library/Child/1", draft)
	require.NoError(t, err)
	require.Equal(t, "@vrooli/react-component-library/Child/1.0.12", got)
}
