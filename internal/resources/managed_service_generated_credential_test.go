package resources

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vrooli/vrooli/internal/credentialauthority"
	resourceenv "github.com/vrooli/vrooli/internal/resources/env"
	manifestpkg "github.com/vrooli/vrooli/internal/resources/manifest"
	"github.com/vrooli/vrooli/internal/securestore"
	"github.com/vrooli/vrooli/internal/testenv"
	resourcedeployment "github.com/vrooli/vrooli/packages/resource-deployment"
)

// The real postgres manifest must declare a password no person has to type, and
// the start path must make it once, keep it, and leave older data alone.
func TestGeneratedBootstrapPasswordOfPostgres(t *testing.T) {
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	manifest, err := manifestpkg.Load(filepath.Join(root, "resources", "postgres", "resource.json"))
	if err != nil {
		t.Fatal(err)
	}
	setup := func(t *testing.T) (*Controller, string, func() (string, error)) {
		home := t.TempDir()
		t.Setenv("VROOLI_RESOURCE_STORAGE_ROOT", home)
		authority := useCredentialStore(t, testenv.NewCredentialStore(securestore.ErrNotFound))
		controller := &Controller{Root: root, Home: home}
		dataRoot := managedServiceEnvValues(resourceEnvForResource(root, home, "postgres"))["RESOURCE_DATA_DIR"]
		marker := filepath.Join(dataRoot, filepath.FromSlash(manifest.ManagedService.Bootstrap.Marker))
		read := func() (string, error) {
			return authority.Resolve(credentialauthority.Identity("vrooli/postgres"), "password")
		}
		if !strings.HasPrefix(marker, home) {
			t.Fatalf("the data folder %s is outside the private home %s", marker, home)
		}
		return controller, marker, read
	}
	// One answer for the service's start, its CLI and an app that uses it.
	writeExecutableOnPath(t, "resource-postgres", "#!/usr/bin/env sh\nexit 0\n")
	appPassword := func(t *testing.T, controller *Controller) string {
		t.Helper()
		started, err := managedServiceRuntimeEnvironment(t.Context(), controller, manifest, t.TempDir(), resourcedeployment.ServiceArtifact{Layout: "dir"})
		if err != nil {
			t.Fatal(err)
		}
		command, err := controller.commandForResource("postgres", "status")
		if err != nil {
			t.Fatal(err)
		}
		app, err := LoadResourceEnvironment(root, controller.Home, "postgres")
		if err != nil {
			t.Fatal(err)
		}
		given := app["POSTGRES_PASSWORD"]
		for who, value := range map[string]string{
			"the service's start": managedServiceEnvValues(started)["POSTGRES_PASSWORD"],
			"its CLI":             managedServiceEnvValues(command.Env)["POSTGRES_PASSWORD"],
		} {
			if value != given {
				t.Fatalf("%s is given another password than apps (public default: start or CLI %t, app %t)", who, value == "vrooli", given == "vrooli")
			}
		}
		return given
	}
	writeMarker := func(t *testing.T, marker string) {
		if err := os.MkdirAll(filepath.Dir(marker), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(marker, []byte("16"), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	t.Run("new data is never given the public password", func(t *testing.T) {
		controller, _, _ := setup(t)
		if manifestpkg.PasswordBeforeGeneration(manifest) != "vrooli" {
			t.Fatal("old data's password is not where the installed program reads it")
		}
		if got := appPassword(t, controller); got != "" {
			t.Fatalf("before one is made there is none to give (public default %t)", got == "vrooli")
		}
		if err := ensureGeneratedBootstrapPassword(controller, manifest); err != nil {
			t.Fatal(err)
		}
		if got := appPassword(t, controller); got == "" || got == "vrooli" {
			t.Fatal("new data was not given a password of its own")
		}
	})
	t.Run("a change under way is kept until it is settled", func(t *testing.T) {
		setup(t)
		for _, want := range []string{"", "on-its-way", ""} {
			if err := resourceenv.SetPendingServicePassword(manifest, want); want != "" && err != nil {
				t.Fatal(err)
			}
			if got, err := resourceenv.PendingServicePassword(manifest); err != nil || got != want {
				t.Fatalf("pending: kept %t, %v", got == want, err)
			}
		}
	})
	t.Run("first install makes one and the second keeps it", func(t *testing.T) {
		controller, marker, read := setup(t)
		if err := ensureGeneratedBootstrapPassword(controller, manifest); err != nil {
			t.Fatal(err)
		}
		first, err := read()
		if err != nil || len(first) != 43 {
			t.Fatalf("no 32-byte password was stored (length %d, error %v)", len(first), err)
		}
		writeMarker(t, marker)
		if err := ensureGeneratedBootstrapPassword(controller, manifest); err != nil {
			t.Fatal(err)
		}
		if second, _ := read(); second != first {
			t.Fatal("the password was replaced")
		}
		if appPassword(t, controller) != first {
			t.Fatal("apps are not given the password the data was set up with")
		}
		// The store cannot be reached at a later restart.
		useCredentialStore(t, securestore.Unavailable("keyring session is unreachable"))
		if err := ensureGeneratedBootstrapPassword(controller, manifest); err != nil {
			t.Fatal(err)
		}
		if appPassword(t, controller) != first {
			t.Fatal("apps lost the password while the store is unreachable")
		}
	})
	t.Run("a stored password is kept for new data", func(t *testing.T) {
		controller, _, read := setup(t)
		authority, _ := credentialauthority.DefaultAuthority()
		if err := authority.Put(credentialauthority.Identity("vrooli/postgres"), "password", "chosen-earlier"); err != nil {
			t.Fatal(err)
		}
		if err := ensureGeneratedBootstrapPassword(controller, manifest); err != nil {
			t.Fatal(err)
		}
		if value, _ := read(); value != "chosen-earlier" {
			t.Fatal("the stored password was replaced")
		}
		if appPassword(t, controller) != "chosen-earlier" {
			t.Fatal("apps are not given the stored password")
		}
	})
	t.Run("existing data without a password gets none", func(t *testing.T) {
		controller, marker, read := setup(t)
		writeMarker(t, marker)
		if err := ensureGeneratedBootstrapPassword(controller, manifest); err != nil {
			t.Fatal(err)
		}
		if _, err := read(); err == nil {
			t.Fatal("a password was made for data that already had one of its own")
		}
		if appPassword(t, controller) != manifestpkg.PasswordBeforeGeneration(manifest) {
			t.Fatal("apps of old data no longer get its password")
		}
	})
	t.Run("data with a made password is not taken for old data elsewhere", func(t *testing.T) {
		controller, marker, read := setup(t)
		writeMarker(t, marker)
		dataRoot := managedServiceEnvValues(resourceEnvForResource(root, controller.Home, "postgres"))["RESOURCE_DATA_DIR"]
		if err := resourceenv.MarkMadePassword(manifest, dataRoot); err != nil {
			t.Fatal(err)
		}
		if appPassword(t, controller) != "" {
			t.Fatal("apps were offered a password this computer cannot have")
		}
		if err := ensureGeneratedBootstrapPassword(controller, manifest); err != nil {
			t.Fatal(err)
		}
		if _, err := read(); err == nil {
			t.Fatal("a password was made for data that already had one")
		}
	})
	t.Run("an unreachable store stops only new data", func(t *testing.T) {
		controller, marker, _ := setup(t)
		useCredentialStore(t, securestore.Unavailable("keyring session is unreachable"))
		if appPassword(t, controller) != "" {
			t.Fatal("new data was offered a password nobody stored")
		}
		if err := ensureGeneratedBootstrapPassword(controller, manifest); err == nil {
			t.Fatal("new data was allowed without a password of its own")
		}
		writeMarker(t, marker)
		if err := ensureGeneratedBootstrapPassword(controller, manifest); err != nil {
			t.Fatalf("existing data was stopped: %v", err)
		}
		if appPassword(t, controller) != manifestpkg.PasswordBeforeGeneration(manifest) {
			t.Fatal("apps of old data lost their password while the store is unreachable")
		}
	})
}

func useCredentialStore(t *testing.T, store securestore.Store) *credentialauthority.Authority {
	t.Helper()
	authority, err := credentialauthority.NewAuthority(store)
	if err != nil {
		t.Fatal(err)
	}
	previous := credentialauthority.DefaultAuthority
	credentialauthority.DefaultAuthority = func() (*credentialauthority.Authority, error) { return authority, nil }
	t.Cleanup(func() { credentialauthority.DefaultAuthority = previous })
	return authority
}
