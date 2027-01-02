package resources

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	testkitgo "github.com/vrooli/repo-contract-go/repocontracttest"
	"github.com/vrooli/vrooli/internal/operatorstate"
	"github.com/vrooli/vrooli/internal/scenario"
	testscenario "github.com/vrooli/vrooli/internal/scenario/scenariotest"
)

func TestResourceEnvForResourceIncludesCanonicalStorageVariables(t *testing.T) {
	root := t.TempDir()
	home := t.TempDir()
	credentialRoot := filepath.Join(t.TempDir(), "private")
	t.Setenv("VROOLI_RESOURCE_STORAGE_ROOT", "")
	t.Setenv("VROOLI_RESOURCE_CREDENTIAL_ROOT", credentialRoot)

	env := resourceEnvForResource(root, home, "fixture-resource")
	values := map[string]string{}
	for _, entry := range env {
		for i := 0; i < len(entry); i++ {
			if entry[i] == '=' {
				values[entry[:i]] = entry[i+1:]
				break
			}
		}
	}

	if got := values["RESOURCE_CONFIG_DIR"]; got == "" {
		t.Fatal("expected RESOURCE_CONFIG_DIR")
	}
	if got := values["RESOURCE_DATA_DIR"]; got == "" {
		t.Fatal("expected RESOURCE_DATA_DIR")
	}
	if got, want := values["RESOURCE_CREDENTIAL_DIR"], filepath.Join(credentialRoot, "resources", "fixture-resource"); got != want {
		t.Fatalf("RESOURCE_CREDENTIAL_DIR = %q, want %q", got, want)
	}
	wantRoot := filepath.Join(root, "resources", "fixture-resource")
	if got := values["RESOURCE_ROOT"]; got != wantRoot {
		t.Fatalf("RESOURCE_ROOT = %q, want %q", got, wantRoot)
	}
}

func TestControllerStoragePathsUsesTheResourceResolverAndCredentialOverride(t *testing.T) {
	credentialRoot := filepath.Join(t.TempDir(), "credential-root")
	t.Setenv("VROOLI_RESOURCE_STORAGE_ROOT", "")
	t.Setenv("VROOLI_RESOURCE_CREDENTIAL_ROOT", credentialRoot)
	controller := NewController(t.TempDir(), t.TempDir())
	paths, err := controller.StoragePaths("openemr")
	if err != nil {
		t.Fatal(err)
	}
	if got, want := paths.CredentialDir, filepath.Join(credentialRoot, "resources", "openemr"); got != want {
		t.Fatalf("OpenEMR credential path = %q, want %q", got, want)
	}
	other, err := controller.StoragePaths("redis")
	if err != nil {
		t.Fatal(err)
	}
	if other.CredentialDir == paths.CredentialDir {
		t.Fatalf("resource storage paths are not resource scoped: %q", paths.CredentialDir)
	}
}

func TestManagedResourceCLIReceivesProviderRuntimeContext(t *testing.T) {
	root := projectRootForResourcesTest(t)
	home := t.TempDir()
	store := filepath.Join(home, "signed-artifacts")
	t.Setenv("VROOLI_RESOURCE_ARTIFACT_DIR", store)
	writeExecutableOnPath(t, "resource-vault", "#!/usr/bin/env sh\nexit 0\n")
	controller := NewController(root, home)
	command, err := controller.commandForResource("vault", "status")
	if err != nil {
		t.Fatal(err)
	}
	values := managedServiceEnvValues(command.Env)
	if values["VROOLI_VAULT_RUNTIME"] != "managed" {
		t.Fatalf("VROOLI_VAULT_RUNTIME = %q, want managed", values["VROOLI_VAULT_RUNTIME"])
	}
	if values["VAULT_ADDR"] != "http://127.0.0.1:8200" {
		t.Fatalf("VAULT_ADDR = %q, want resolved local endpoint", values["VAULT_ADDR"])
	}
	artifact := values["VROOLI_MANAGED_SERVICE_ARTIFACT"]
	if !strings.HasPrefix(artifact, filepath.Join(store, "vault", "1.17.6")+string(filepath.Separator)) {
		t.Fatalf("managed artifact = %q, want signed artifact store path", artifact)
	}
}

func TestEnabledResourceNamesUsesControllerOperatorStateService(t *testing.T) {
	fixture := testkitgo.NewRepoFixture(t)
	fixture.WriteRepoContract(t)
	testscenario.WriteProjectService(t, fixture.Root, testscenario.ProjectServiceManifest(
		testscenario.WithDependencies(scenario.Dependencies{Resources: map[string]scenario.Dependency{
			"redis": {Enabled: true},
		}}),
	))
	statePath := filepath.Join(t.TempDir(), operatorstate.StateFile)
	state := operatorstate.New(operatorstate.Config{
		RepoRoot:  fixture.Root,
		StatePath: func(context.Context) (string, error) { return statePath, nil },
	})
	if _, err := state.Apply(context.Background(), []byte(`{"resources":{"redis":{"enabled":false}}}`)); err != nil {
		t.Fatalf("seed operator choice: %v", err)
	}
	controller := NewController(fixture.Root, t.TempDir())
	controller.operatorState = state

	names, err := controller.EnabledResourceNames()
	if err != nil {
		t.Fatalf("EnabledResourceNames: %v", err)
	}
	if len(names) != 0 {
		t.Fatalf("enabled names = %v, want operator-disabled redis omitted", names)
	}
}
