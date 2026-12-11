package defaults

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	capabilityregistry "github.com/vrooli/vrooli/packages/capability-registry-go"
)

func TestNewManifestRegistryProjectsDependenciesAndUsesHTTPReadiness(t *testing.T) {
	manifest := `{"dependencies":{"scenarios":{"agent-manager":{"required":true,"description":"Manage agents."}},"resources":{"android-sdk":{"description":"Build Android apps."}}}}`
	path := filepath.Join(t.TempDir(), "service.json")
	if err := os.WriteFile(path, []byte(manifest), 0o600); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/health" {
			t.Errorf("health path = %q", r.URL.Path)
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()
	registry, err := NewManifestRegistry(path, func(context.Context, string) (string, error) { return server.URL, nil }, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := registry.Validate(); err != nil {
		t.Fatalf("Validate() error = %v", err)
	}
	defs := registry.Definitions()
	if len(defs) != 2 {
		t.Fatalf("definitions = %d, want 2", len(defs))
	}
	if defs[0].DependencyKind != capabilityregistry.DependencyResource && defs[1].DependencyKind != capabilityregistry.DependencyResource {
		t.Fatal("resource dependency was not projected from manifest")
	}
}

func TestFindServiceManifestWalksUpFromNestedDirectory(t *testing.T) {
	t.Setenv("VROOLI_RUNTIME_RELEASE_ID", "")
	root := t.TempDir()
	manifest := filepath.Join(root, ".vrooli", "service.json")
	if err := os.MkdirAll(filepath.Dir(manifest), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(manifest, []byte(`{}`), 0o600); err != nil {
		t.Fatal(err)
	}
	nested := filepath.Join(root, "api", "internal")
	if err := os.MkdirAll(nested, 0o700); err != nil {
		t.Fatal(err)
	}
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(nested); err != nil {
		t.Fatal(err)
	}
	defer os.Chdir(cwd)
	got, err := capabilityregistry.FindServiceManifest()
	if err != nil {
		t.Fatal(err)
	}
	if got != manifest {
		t.Fatalf("manifest = %q, want %q", got, manifest)
	}
}

func TestFindServiceManifestUsesCanonicalRetainedScenarioPath(t *testing.T) {
	source, retained := t.TempDir(), t.TempDir()
	for _, directory := range []string{source, retained} {
		config := filepath.Join(directory, ".vrooli")
		if err := os.Mkdir(config, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(config, "service.json"), []byte("{}"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	t.Chdir(retained)
	t.Setenv("VROOLI_RUNTIME_RELEASE_ID", "fixture-release")
	t.Setenv("SCENARIO_PATH", source)
	got, err := capabilityregistry.FindServiceManifest()
	if want := filepath.Join(source, ".vrooli", "service.json"); err != nil || got != want {
		t.Fatalf("manifest = %q, err = %v, want %q", got, err, want)
	}

	t.Setenv("SCENARIO_PATH", "")
	if _, err := capabilityregistry.FindServiceManifest(); err == nil {
		t.Fatal("retained launch fell back to a manifest in the artifact tree")
	}
}
