package lifecycle

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	testkitgo "github.com/vrooli/repo-contract-go/repocontracttest"
	"github.com/vrooli/vrooli/internal/operatorstate"
	"github.com/vrooli/vrooli/internal/resources"
	resourceenv "github.com/vrooli/vrooli/internal/resources/env"
	"github.com/vrooli/vrooli/internal/scenario"
	"github.com/vrooli/vrooli/internal/testenv"
)

// The authenticator treats an injected Redis host as an explicit selection.
// It must never connect to a default port on a machine without Redis, or
// switch to an unshared store because a previously used service went down.
func TestFailedOptionalServiceNeedsARealBinding(t *testing.T) {
	testenv.IsolateStorage(t)
	root, home := testkitgo.ProjectRoot(t), testenv.RuntimeHome(t)
	t.Setenv("VROOLI_RESOURCE_STORAGE_ROOT", t.TempDir())
	t.Setenv("VROOLI_RESOURCE_ARTIFACT_DIR", t.TempDir())
	runner := &Runner{Root: root, Home: home}
	manifest, err := scenario.LoadServiceManifest(filepath.Join(root, "scenarios", "scenario-authenticator", ".vrooli", "service.json"))
	if err != nil {
		t.Fatal(err)
	}
	app := scenario.Scenario{Slug: "scenario-authenticator", Manifest: manifest}
	verify := func(want bool, failed ...string) {
		t.Helper()
		bound := runner.environmentBindings(t.Context(), app, failed)
		env, err := resourceenv.ResolveScenario(root, home, app.Slug, "", bound.Manifest)
		if err != nil {
			t.Fatal(err)
		}
		for _, key := range []string{"REDIS_HOST", "REDIS_PORT", "REDIS_URL"} {
			if _, present := env.Values[key]; present != want {
				t.Errorf("%s present = %t, want %t", key, present, want)
			}
		}
		if _, ok := app.Manifest.Dependencies.Resources["redis"]; !ok {
			t.Fatal("mutated scenario manifest")
		}
	}
	verify(false, "redis")
	verify(true)
	dep := app.Manifest.Dependencies.Resources["redis"]
	original := dep
	dep.Required = true
	app.Manifest.Dependencies.Resources["redis"] = dep
	verify(true, "redis")
	dep = original
	dep.Config = []byte(`{"access_method":"explicit"}`)
	app.Manifest.Dependencies.Resources["redis"] = dep
	verify(true, "redis")
	app.Manifest.Dependencies.Resources["redis"] = original

	data, _, err := resourceenv.ServicePaths(home, "redis")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(data, 0o700); err != nil {
		t.Fatal(err)
	}
	verify(false, "redis")
	path := filepath.Join(data, "retained")
	if err := os.WriteFile(path, []byte("previous installation"), 0o600); err != nil {
		t.Fatal(err)
	}
	verify(true, "redis")
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}

	resource, err := resources.NewController(root, home).ResourceManifest("redis")
	if err != nil {
		t.Fatal(err)
	}
	filename, err := resource.ManagedService.Artifact.BundleArtifactForPlatform(runtime.GOOS, runtime.GOARCH)
	if err != nil {
		t.Fatal(err)
	}
	artifact, err := resources.BundledServiceArtifactPath(home, "redis", resource.ManagedService.Artifact.Version, filename)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(artifact), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(artifact, []byte("corrupt executable"), 0o600); err != nil {
		t.Fatal(err)
	}
	verify(true, "redis")
	if err := os.Remove(artifact); err != nil {
		t.Fatal(err)
	}
	verify(false, "redis")
	state := operatorstate.New(operatorstate.ConfigForOperator(root, home))
	if _, err := state.Apply(t.Context(), []byte(`{"resources":{"redis":{"enabled":true}}}`)); err != nil {
		t.Fatal(err)
	}
	verify(true, "redis")
}
