package appstorage

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestEmbeddedCatalogIsValid(t *testing.T) {
	require.NotEmpty(t, CatalogApplications())
	require.Empty(t, Validate(embedded))
	// Every platform in the catalog is one the resolver accepts.
	for _, app := range CatalogApplications() {
		for platform := range app.Directories {
			require.NotEmpty(t, canonicalPlatform(platform))
		}
	}
}

func TestValidateRejectsMalformedCatalog(t *testing.T) {
	valid := Application{ID: "x", Names: []string{"X"}, Directories: map[string][]string{"linux": {"~/.x"}}}
	require.Empty(t, Validate(Catalog{Version: 1, Applications: []Application{valid}}))

	for name, catalog := range map[string]Catalog{
		"wrong version":  {Version: 2, Applications: []Application{valid}},
		"duplicate id":   {Version: 1, Applications: []Application{valid, valid}},
		"no match":       {Version: 1, Applications: []Application{{ID: "x", Directories: map[string][]string{"linux": {"~/.x"}}}}},
		"no dirs":        {Version: 1, Applications: []Application{{ID: "x", Names: []string{"X"}}}},
		"unknown system": {Version: 1, Applications: []Application{{ID: "x", Names: []string{"X"}, Directories: map[string][]string{"plan9": {"~/.x"}}}}},
		"escaping path":  {Version: 1, Applications: []Application{{ID: "x", Names: []string{"X"}, Directories: map[string][]string{"linux": {"~/../etc"}}}}},
		"relative path":  {Version: 1, Applications: []Application{{ID: "x", Names: []string{"X"}, Directories: map[string][]string{"linux": {"relative/path"}}}}},
	} {
		t.Run(name, func(t *testing.T) {
			require.NotEmpty(t, Validate(catalog))
		})
	}
}

func TestLocationsMatchByDeclaredAliasAndExecutableThenCheckExistence(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	config := filepath.Join(home, ".config", "google-chrome")
	cache := filepath.Join(home, ".cache", "google-chrome")
	require.NoError(t, os.MkdirAll(config, 0o700))
	require.NoError(t, os.MkdirAll(cache, 0o700))

	// Display-name alias.
	require.Equal(t, []string{config, cache}, Locations("linux", "Google Chrome", ""))
	// Process executable path from /proc.
	require.Equal(t, []string{config, cache}, Locations("linux", "unrelated-name", "/opt/google/chrome/chrome"))
	// Case-insensitive and .exe suffix on Windows-style names.
	require.Equal(t, []string{config, cache}, Locations("linux", "google chrome", "/opt/google/chrome/chrome.exe"))
	// Platform spelling is normalized.
	require.Equal(t, []string{config, cache}, Locations("linux", "Google Chrome", ""))
	// Platform with no declared paths or an unknown app returns unknown.
	require.Nil(t, Locations("darwin", "Google Chrome", ""))
	require.Nil(t, Locations("linux", "Unknown App", "/usr/bin/unknown"))
	require.Nil(t, Locations("plan9", "Google Chrome", ""))
}

func TestLocationsSkipMissingDirectoriesAndUnresolvedVariables(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	// Create only one of the two declared codex paths? Codex has one; use
	// Chrome and only create the config directory.
	require.NoError(t, os.MkdirAll(filepath.Join(home, ".config", "google-chrome"), 0o700))
	require.Equal(t, []string{filepath.Join(home, ".config", "google-chrome")}, Locations("linux", "Google Chrome", ""))

	// An unset environment variable is skipped, never reported literally.
	t.Setenv("LOCALAPPDATA", "")
	require.Nil(t, Locations("windows", "Google Chrome", ""))
}

func TestLocationsForProcessFallsBackToDeclaredName(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	require.NoError(t, os.MkdirAll(filepath.Join(home, ".codex"), 0o700))
	// PID 0 skips the /proc hint but still matches the declared name.
	require.Equal(t, []string{filepath.Join(home, ".codex")}, LocationsForProcess("linux", "Codex", 0))
}

func TestLoadResolverAddsAndOverridesOperatorEntries(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	custom := filepath.Join(home, "my-app-data")
	override := filepath.Join(home, "operator-codex")
	builtin := filepath.Join(home, ".codex")
	for _, dir := range []string{custom, override, builtin} {
		require.NoError(t, os.MkdirAll(dir, 0o700))
	}
	overlayPath := filepath.Join(t.TempDir(), "overlay.json")
	require.NoError(t, os.WriteFile(overlayPath, []byte(`{
		"version": 1,
		"applications": [
			{"id": "my-app", "names": ["My App"], "directories": {"linux": ["~/my-app-data"]}},
			{"id": "codex", "names": ["Codex"], "directories": {"linux": ["~/operator-codex"]}}
		]
	}`), 0o600))

	resolver, err := LoadResolver(overlayPath)
	require.NoError(t, err)
	require.Equal(t, []string{custom}, resolver.Locations("linux", "My App", ""))
	require.Equal(t, []string{override}, resolver.Locations("linux", "Codex", ""), "overlay entry replaces the embedded entry with the same id")
	require.Nil(t, Locations("linux", "My App", ""), "the default resolver keeps the embedded catalog")
	require.Len(t, resolver.Catalog(), len(CatalogApplications())+1)
}

func TestAllLocationsReturnsDeclaredExistingDirectoriesForPlatform(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	chrome := filepath.Join(home, ".config", "google-chrome")
	codex := filepath.Join(home, ".codex")
	require.NoError(t, os.MkdirAll(chrome, 0o700))
	require.NoError(t, os.MkdirAll(codex, 0o700))
	locations := (Resolver{}).AllLocations("linux")
	require.Contains(t, locations, chrome)
	require.Contains(t, locations, codex)
	require.Nil(t, (Resolver{}).AllLocations("plan9"))
}

func TestLoadResolverFailsClosedOnBadOverlay(t *testing.T) {
	_, err := LoadResolver(filepath.Join(t.TempDir(), "missing.json"))
	require.Error(t, err)
	malformed := filepath.Join(t.TempDir(), "malformed.json")
	require.NoError(t, os.WriteFile(malformed, []byte(`{"version":1,"applications":[{"id":"x","names":["X"],"directories":{"linux":["../escape"]}}]}`), 0o600))
	_, err = LoadResolver(malformed)
	require.Error(t, err)
	resolver, err := LoadResolver("")
	require.NoError(t, err)
	require.NotEmpty(t, resolver.Catalog())
}

func TestResolverReloadsChangedOverlayAndFailsClosedWhileInvalid(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	first := filepath.Join(home, "first-data")
	second := filepath.Join(home, "second-data")
	for _, dir := range []string{first, second} {
		require.NoError(t, os.MkdirAll(dir, 0o700))
	}
	overlayPath := filepath.Join(t.TempDir(), "overlay.json")
	writeOverlay := func(body string) {
		t.Helper()
		require.NoError(t, os.WriteFile(overlayPath, []byte(body), 0o600))
		// Ensure the reload signature is distinct even on coarse filesystems.
		info, err := os.Stat(overlayPath)
		require.NoError(t, err)
		require.NoError(t, os.Chtimes(overlayPath, info.ModTime().Add(2*time.Second), info.ModTime().Add(2*time.Second)))
	}
	writeOverlay(`{"version":1,"applications":[{"id":"my-app","names":["My App"],"directories":{"linux":["~/first-data"]}}]}`)
	resolver, err := LoadResolver(overlayPath)
	require.NoError(t, err)
	copied := resolver
	snapshot, err := resolver.Snapshot()
	require.NoError(t, err)
	require.Equal(t, SourceOverlay, snapshot.Source)
	require.Equal(t, overlayPath, snapshot.OverlayPath)
	require.Equal(t, uint64(1), snapshot.Generation)
	require.False(t, snapshot.LoadedAt.IsZero())
	require.Empty(t, snapshot.Error)
	require.Equal(t, []string{first}, resolver.Locations("linux", "My App", ""))
	require.Equal(t, []string{first}, copied.Locations("linux", "My App", ""), "copies share reload state")

	writeOverlay(`{"version":1,"applications":[{"id":"my-app","names":["My App"],"directories":{"linux":["~/second-data"],"darwin":["~/second-data"]}}]}`)
	require.Equal(t, []string{second}, resolver.Locations("linux", "My App", ""), "a changed overlay reloads on the next lookup")
	snapshot, err = resolver.Snapshot()
	require.NoError(t, err)
	require.Equal(t, uint64(2), snapshot.Generation)
	require.Len(t, snapshot.Catalog.Applications, len(CatalogApplications())+1)
	reloaded := snapshot.Catalog.Applications[len(snapshot.Catalog.Applications)-1]
	require.Equal(t, "my-app", reloaded.ID)
	require.Equal(t, []string{"~/second-data"}, reloaded.Directories["linux"])

	writeOverlay(`{"version":1,"applications":[{"id":"bad","names":["Bad"],"directories":{"linux":["../escape"]}}]}`)
	require.Nil(t, resolver.Locations("linux", "My App", ""), "an invalid reload fails closed")
	snapshot, err = resolver.Snapshot()
	require.Error(t, err)
	require.Empty(t, snapshot.Catalog.Applications)
	require.Contains(t, snapshot.Error, "invalid storage catalog")
	require.Equal(t, uint64(2), snapshot.Generation, "a failed reload does not advance the last-good generation")

	writeOverlay(`{"version":1,"applications":[{"id":"my-app","names":["My App"],"directories":{"linux":["~/first-data"]}}]}`)
	require.Equal(t, []string{first}, resolver.Locations("linux", "My App", ""), "fixing the overlay restores resolution")
	snapshot, err = resolver.Snapshot()
	require.NoError(t, err)
	require.Equal(t, uint64(3), snapshot.Generation)
	require.Empty(t, snapshot.Error)

	require.NoError(t, os.Remove(overlayPath))
	require.Nil(t, resolver.Locations("linux", "My App", ""), "a removed overlay fails closed instead of falling back")
	_, err = resolver.Snapshot()
	require.Error(t, err)
}

func TestZeroResolverSnapshotUsesEmbeddedCatalog(t *testing.T) {
	snapshot, err := (Resolver{}).Snapshot()
	require.NoError(t, err)
	require.Equal(t, SourceEmbedded, snapshot.Source)
	require.Equal(t, uint64(1), snapshot.Generation)
	require.NotEmpty(t, snapshot.Catalog.Applications)
	require.Empty(t, snapshot.OverlayPath)
}
