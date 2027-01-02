package installation

import (
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/testutil"

	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/vrooli/vrooli/internal/operatorstate"
)

func TestV2ScenariosDerivesResourcesAndEffectiveStateFromManifests(t *testing.T) {
	root := testutil.Root(t)
	path := filepath.Join(root, "scenarios", "alpha", ".vrooli")
	if err := os.MkdirAll(path, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(path, "service.json"), []byte(`{"service":{"name":"alpha","description":"Alpha","system_required":true},"dependencies":{"resources":{"redis":{"enabled":true},"postgres":{"enabled":true}}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, ".vrooli"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(testutil.SettingsFile(t, root), []byte(`{"version":"1.0.0","updated_at":"2026-01-01T00:00:00Z","apps":{"alpha":{"mode":"put_away"}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	models, err := Apps()
	if err != nil || len(models) != 1 {
		t.Fatalf("apps = %+v, %v", models, err)
	}
	if app := models[0]; !app.SystemRequired || app.Mode != operatorstate.ModeAlwaysOn || !slices.Contains(app.Resources, "postgres") {
		t.Fatalf("a locked app that was put away in the settings = %+v", app)
	}
}

func TestAppsForUsesTheSettingsAlreadyReadForThisRequest(t *testing.T) {
	root := testutil.Root(t)
	testutil.AppFile(t, root, "writer", "")
	path := testutil.SettingsFile(t, root)
	testutil.Write(t, path, `{"version":"1.0.0","apps":{"writer":{"mode":"always_on"}}}`)
	state, err := LoadSettings(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	testutil.Write(t, path, `{"version":"1.0.0","apps":{"writer":{"mode":"put_away"}}}`)
	apps, err := AppsFor(root, state)
	if err != nil || len(SelectedApps(apps)) != 1 || apps[0].Mode != operatorstate.ModeAlwaysOn {
		t.Fatalf("original request mixed settings revisions: %+v, %v", apps, err)
	}
	next, err := Apps()
	if err != nil || len(SelectedApps(next)) != 0 {
		t.Fatalf("subsequent request kept the old settings: %+v, %v", next, err)
	}
}

func TestManifestRootUsesBundledCatalogWhenRepositoryIsUnavailable(t *testing.T) {
	bundle := t.TempDir()
	catalog := filepath.Join(bundle, "catalog")
	if err := os.MkdirAll(filepath.Join(catalog, "scenarios"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("VROOLI_ROOT", "")
	t.Setenv("BUNDLE_ROOT", bundle)
	root, err := Catalog()
	if err != nil {
		t.Fatalf("manifestRoot: %v", err)
	}
	if root != catalog {
		t.Fatalf("manifest root = %q, want %q", root, catalog)
	}
}
