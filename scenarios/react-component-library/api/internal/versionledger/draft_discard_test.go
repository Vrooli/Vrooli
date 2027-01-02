package versionledger

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/databasetest"
)

// draftFixture is an asset with release 2.0.4 and a draft 2.0.5-draft.1 begun
// from it: the draft carries the release's files with the version restamped.
type draftFixture struct {
	root, draftDir string
	repo           *Repository
}

func newDraftFixture(t *testing.T, release bool) draftFixture {
	t.Helper()
	database := databasetest.NewSQLite(t)
	root := t.TempDir()
	asset := filepath.Join(root, "components", "Input")
	draftDir := filepath.Join(asset, "versions", "2.0.5-draft.1")
	write := func(dir, name, body string) {
		require.NoError(t, os.MkdirAll(dir, 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644))
	}
	latest := ""
	if release {
		latest = "2.0.4"
		releaseDir := filepath.Join(asset, "versions", "2.0.4")
		write(releaseDir, "Input.tsx", "export const version = \"2.0.4\"\nexport const x = 1\n")
		write(releaseDir, "dependencies.json", `{"lock":"2.0.4"}`)
	}
	write(draftDir, "Input.tsx", "export const version = \"2.0.5-draft.1\"\nexport const x = 1\n")
	write(draftDir, "dependencies.json", `{"lock":"2.0.5-draft.1","extra":true}`)
	write(draftDir, "preview.png", "regenerated")
	write(asset, "component.json", `{"draft":"2.0.5-draft.1"}`)
	_, err := database.ExecContext(context.Background(), `
CREATE TABLE components (id TEXT PRIMARY KEY, library_id TEXT NOT NULL, draft_version TEXT NOT NULL, manifest_path TEXT NOT NULL, latest_version TEXT NOT NULL);
CREATE TABLE component_versions (component_id TEXT NOT NULL, library_id TEXT NOT NULL, version TEXT NOT NULL, status TEXT NOT NULL, source_path TEXT NOT NULL, created_at TEXT NOT NULL);
INSERT INTO components VALUES ('c1', 'react-component-library:Input', '2.0.5-draft.1', 'components/Input/component.json', ?);
INSERT INTO component_versions VALUES ('c1', 'react-component-library:Input', '2.0.5-draft.1', 'draft', 'components/Input/versions/2.0.5-draft.1/Input.tsx', '2025-01-01T00:00:00Z');`, latest)
	require.NoError(t, err)
	return draftFixture{root: root, draftDir: draftDir, repo: NewRepository(database, root)}
}

func (f draftFixture) edit(t *testing.T, name, body string) {
	t.Helper()
	require.NoError(t, os.WriteFile(filepath.Join(f.draftDir, name), []byte(body), 0o644))
}

func TestDiscardingADraftThatCarriesNoWorkNeedsNoForce(t *testing.T) {
	f := newDraftFixture(t, true)
	// A formatter pass over the stamped source is not work either.
	f.edit(t, "Input.tsx", "export const version =\n  \"2.0.5-draft.1\"\nexport const x = 1\n")
	item, err := f.repo.CleanupDraft(context.Background(), "react-component-library:Input", 0, true, false)
	require.NoError(t, err)
	require.True(t, item.Eligible, item.Reason)
	require.NoDirExists(t, f.draftDir)
	manifest, err := os.ReadFile(filepath.Join(f.root, "components/Input/component.json"))
	require.NoError(t, err)
	require.Contains(t, string(manifest), `"draft": ""`)
	require.DirExists(t, filepath.Join(f.root, "components/Input/versions/2.0.4"), "the release is untouched")
}

func TestDiscardingADraftWithContentChangesIsRefusedUnlessForced(t *testing.T) {
	f := newDraftFixture(t, true)
	f.edit(t, "Input.tsx", "export const version = \"2.0.5-draft.1\"\nexport const x = 2\n")
	f.edit(t, "story.tsx", "added")

	item, err := f.repo.CleanupDraft(context.Background(), "react-component-library:Input", 0, true, false)
	require.NoError(t, err)
	require.False(t, item.Eligible)
	require.Contains(t, item.Reason, "draft has content changes (Input.tsx, story.tsx)")
	require.DirExists(t, f.draftDir, "a refused discard removes nothing")

	item, err = f.repo.CleanupDraft(context.Background(), "react-component-library:Input", 0, true, true)
	require.NoError(t, err)
	require.True(t, item.Eligible)
	require.NoDirExists(t, f.draftDir)
}

func TestDiscardPreviewReportsWithoutRemoving(t *testing.T) {
	f := newDraftFixture(t, true)
	item, err := f.repo.CleanupDraft(context.Background(), "react-component-library:Input", 0, false, false)
	require.NoError(t, err)
	require.True(t, item.Eligible)
	require.DirExists(t, f.draftDir)
}

func TestADraftOfAnAssetWithNoReleaseAlwaysCarriesWork(t *testing.T) {
	f := newDraftFixture(t, false)
	item, err := f.repo.CleanupDraft(context.Background(), "react-component-library:Input", 0, true, false)
	require.NoError(t, err)
	require.False(t, item.Eligible)
	require.Contains(t, item.Reason, "Input.tsx")
	require.DirExists(t, f.draftDir)
}

// A draft's own tests live under library/tests and import the draft's folder.
// They are work a discard would lose, and they are removed with the draft.
func TestDraftOwnTestsCountAsWorkAndAreRemovedWithTheDraft(t *testing.T) {
	f := newDraftFixture(t, true)
	tests := filepath.Join(f.root, "tests", "components", "Input", "2.0.5-draft.1")
	require.NoError(t, os.MkdirAll(tests, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(tests, "Input.behavior.test.tsx"), []byte("test"), 0o644))

	item, err := f.repo.CleanupDraft(context.Background(), "react-component-library:Input", 0, true, false)
	require.NoError(t, err)
	require.False(t, item.Eligible)
	require.Contains(t, item.Reason, "components/Input/2.0.5-draft.1/Input.behavior.test.tsx")
	require.DirExists(t, f.draftDir)
	require.DirExists(t, tests)

	item, err = f.repo.CleanupDraft(context.Background(), "react-component-library:Input", 0, true, true)
	require.NoError(t, err)
	require.True(t, item.Eligible)
	require.NoDirExists(t, f.draftDir)
	require.NoDirExists(t, tests, "the tests import the discarded draft and go with it")
}
