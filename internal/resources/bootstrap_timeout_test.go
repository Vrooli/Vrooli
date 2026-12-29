package resources

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	manifestpkg "github.com/vrooli/vrooli/internal/resources/manifest"
	"github.com/vrooli/vrooli/internal/securestore"
	"github.com/vrooli/vrooli/internal/testenv"
	resourcedeployment "github.com/vrooli/vrooli/packages/resource-deployment"
)

// A start that runs out of time during the first setup leaves nothing that looks
// set up, and the next start finishes with the same password.
func TestBootstrapKilledByATimeOutIsFinishedByTheNextStart(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the stand-in for initdb is a shell script")
	}
	for name, halfWay := range map[string]string{
		"nothing written yet":    "",
		"the marker is written":  `echo 16 > "$out/PG_VERSION"`,
		"the password is in too": `echo 16 > "$out/PG_VERSION"; cp "$2" "$out/password"`,
	} {
		t.Run(name, func(t *testing.T) {
			controller, manifest, dataRoot := postgresOnAPrivateComputer(t)
			artifact := t.TempDir()
			initdb := filepath.Join(artifact, filepath.FromSlash(manifest.ManagedService.Bootstrap.ForPlatform(runtime.GOOS, runtime.GOARCH).Executable))
			// The stand-in takes initdb's arguments: the folder, then the password file.
			manifest.ManagedService.Bootstrap.Arguments = []string{"${RESOURCE_DATA_DIR}/instances/main/data", "${RESOURCE_CONFIG_DIR}/.bootstrap-password"}
			manifest.ManagedService.Bootstrap.ArgumentsByPlatform = nil
			write := func(body string) {
				t.Helper()
				if err := os.MkdirAll(filepath.Dir(initdb), 0o700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(initdb, []byte("#!/bin/sh\nout=$1; mkdir -p \"$out\"\n"+body+"\n"), 0o700); err != nil {
					t.Fatal(err)
				}
			}
			start := func(ctx context.Context) (string, error) {
				t.Helper()
				if err := ensureGeneratedBootstrapPassword(controller, manifest); err != nil {
					t.Fatal(err)
				}
				env, err := managedServiceRuntimeEnvironment(t.Context(), controller, manifest, artifact, resourcedeployment.ServiceArtifact{Layout: "dir"})
				if err != nil {
					t.Fatal(err)
				}
				return managedServiceEnvValues(env)["POSTGRES_PASSWORD"], runManagedServiceBootstrap(ctx, controller, manifest, artifact, env)
			}
			data := filepath.Join(dataRoot, "instances", "main", "data")

			write(halfWay + "\nexec sleep 30")
			ctx, cancel := context.WithTimeout(t.Context(), 500*time.Millisecond)
			defer cancel()
			first, err := start(ctx)
			if err == nil {
				t.Fatal("the planted time-out did not happen")
			}
			if _, err := os.Stat(filepath.Join(data, "PG_VERSION")); err == nil {
				t.Fatal("half-made data is taken for set up")
			}

			write(`echo 16 > "$out/PG_VERSION"; mkdir -p "$out/global" "$out/base/4"; echo ready > "$out/global/pg_control"; cp "$2" "$out/password"`)
			second, err := start(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			kept, err := os.ReadFile(filepath.Join(data, "password"))
			if err != nil || first == "" || second != first || string(kept) != second+"\n" {
				t.Fatalf("password and data do not fit: kept the same %t, data has it %t, %v", second == first, string(kept) == second+"\n", err)
			}
			if third, err := start(t.Context()); err != nil || third != second {
				t.Fatalf("a later start changed something: %v", err)
			}
			kept2, err := filepath.Glob(filepath.Join(dataRoot, ".unfinished-bootstrap-*", "instances", "main", "data", "PG_VERSION"))
			if wrote := halfWay != ""; err != nil || (len(kept2) == 1) != wrote {
				t.Fatalf("what the unfinished setup wrote is kept: %v, expected %t", kept2, wrote)
			}
		})
	}
	t.Run("success without a complete database is never published", func(t *testing.T) {
		controller, manifest, dataRoot := postgresOnAPrivateComputer(t)
		artifact := t.TempDir()
		manifest.ManagedService.Bootstrap.Arguments = []string{"-c", `mkdir -p "$0/instances/main/data"; echo 16 > "$0/instances/main/data/PG_VERSION"`, "${RESOURCE_DATA_DIR}"}
		manifest.ManagedService.Bootstrap.ArgumentsByPlatform = nil
		manifest.ManagedService.Bootstrap.Executable, manifest.ManagedService.Bootstrap.ExecutableByPlatform = "sh", nil
		if err := os.Symlink("/bin/sh", filepath.Join(artifact, "sh")); err != nil {
			t.Fatal(err)
		}
		manifest.ManagedService.Bootstrap.PasswordEnv, manifest.ManagedService.Bootstrap.PasswordFile = "", ""
		err := runManagedServiceBootstrap(t.Context(), controller, manifest, artifact, []string{"RESOURCE_DATA_DIR=" + dataRoot})
		if err == nil || !strings.Contains(err.Error(), "global/pg_control") {
			t.Fatalf("an incomplete cluster was accepted: %v", err)
		}
		if _, err := os.Stat(filepath.Join(dataRoot, "instances", "main", "data")); !os.IsNotExist(err) {
			t.Fatal("the incomplete cluster escaped staging")
		}
	})
	t.Run("the data path must be known before staging", func(t *testing.T) {
		controller, manifest, _ := postgresOnAPrivateComputer(t)
		t.Chdir(t.TempDir())
		err := runManagedServiceBootstrap(t.Context(), controller, manifest, t.TempDir(), nil)
		if err == nil || !strings.Contains(err.Error(), "RESOURCE_DATA_DIR") {
			t.Fatalf("missing data path was not refused: %v", err)
		}
		if _, err := os.Stat(".unfinished-bootstrap"); !os.IsNotExist(err) {
			t.Fatal("started staging under the caller's working directory")
		}
	})
	t.Run("a leftover link cannot expose the next password", func(t *testing.T) {
		controller, manifest, dataRoot := postgresOnAPrivateComputer(t)
		config := t.TempDir()
		target := filepath.Join(t.TempDir(), "existing-file")
		if err := os.WriteFile(target, []byte("unchanged"), 0o644); err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(config, manifest.ManagedService.Bootstrap.PasswordFile)
		if err := os.Symlink(target, path); err != nil {
			t.Fatal(err)
		}
		// Stop at the missing initdb binary after writing the temporary password.
		env := []string{"RESOURCE_DATA_DIR=" + dataRoot, "RESOURCE_CONFIG_DIR=" + config, "POSTGRES_PASSWORD=temporary-test-value"}
		if err := runManagedServiceBootstrap(t.Context(), controller, manifest, t.TempDir(), env); err == nil || !strings.Contains(err.Error(), "run managed-service bootstrap") {
			t.Fatalf("did not reach the bootstrap command: %v", err)
		}
		if raw, err := os.ReadFile(target); err != nil || string(raw) != "unchanged" {
			t.Fatal("the bootstrap replaced an unrelated file")
		}
		if _, err := os.Lstat(path); !os.IsNotExist(err) {
			t.Fatal("temporary password file was left behind")
		}
	})
	t.Run("files without the marker are left alone", func(t *testing.T) {
		controller, manifest, dataRoot := postgresOnAPrivateComputer(t)
		artifact := t.TempDir()
		theirs := filepath.Join(dataRoot, "instances", "main", "data", "somebody-elses")
		if err := os.MkdirAll(filepath.Dir(theirs), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(theirs, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		manifest.ManagedService.Bootstrap.Arguments = []string{"-c", `out="$0/instances/main/data"; mkdir -p "$out/global" "$out/base/4"; echo 16 > "$out/PG_VERSION"; echo ready > "$out/global/pg_control"`, "${RESOURCE_DATA_DIR}"}
		manifest.ManagedService.Bootstrap.ArgumentsByPlatform = nil
		manifest.ManagedService.Bootstrap.Executable, manifest.ManagedService.Bootstrap.ExecutableByPlatform = "sh", nil
		if err := os.Symlink("/bin/sh", filepath.Join(artifact, "sh")); err != nil {
			t.Fatal(err)
		}
		manifest.ManagedService.Bootstrap.PasswordEnv, manifest.ManagedService.Bootstrap.PasswordFile = "", ""
		if err := runManagedServiceBootstrap(t.Context(), controller, manifest, artifact, []string{"RESOURCE_DATA_DIR=" + dataRoot}); err == nil {
			t.Fatal("a folder that is not ours was replaced")
		}
		if _, err := os.Stat(theirs); err != nil {
			t.Fatal(err)
		}
	})
}

// postgresOnAPrivateComputer is the real postgres manifest with a data folder
// and a credential store of the test's own.
func postgresOnAPrivateComputer(t *testing.T) (*Controller, ResourceManifest, string) {
	t.Helper()
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	manifest, err := manifestpkg.Load(filepath.Join(root, "resources", "postgres", "resource.json"))
	if err != nil {
		t.Fatal(err)
	}
	manifest.ManagedService.Acquisition = nil
	home := t.TempDir()
	t.Setenv("VROOLI_RESOURCE_STORAGE_ROOT", home)
	useCredentialStore(t, testenv.NewCredentialStore(securestore.ErrNotFound))
	controller := &Controller{Root: root, Home: home}
	dataRoot := managedServiceEnvValues(resourceEnvForResource(root, home, "postgres"))["RESOURCE_DATA_DIR"]
	if !strings.HasPrefix(dataRoot, home) {
		t.Fatalf("the data folder %s is outside the private home %s", dataRoot, home)
	}
	return controller, manifest, dataRoot
}
