package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"log"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	_ "github.com/lib/pq"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/retry"
	"github.com/vrooli/vrooli/internal/credentialauthority"
	"github.com/vrooli/vrooli/internal/resources"
	resourceenv "github.com/vrooli/vrooli/internal/resources/env"
	manifestpkg "github.com/vrooli/vrooli/internal/resources/manifest"
	"github.com/vrooli/vrooli/internal/securestore"
)

// TestRealDatabasePassword runs a real PostgreSQL through everything that can
// happen to its password: a new computer, a database made with the public
// default, changing that password, and the data on another computer.
//
// It starts real servers, so it runs only when asked, with the PostgreSQL this
// computer has already downloaded, a private home, another port and its own
// data. From resources/:
//
//	VROOLI_PROOF_POSTGRES=$HOME/.vrooli/artifacts/postgres \
//	  ../.vrooli/work/onboarding-redesign/tools/private-run.sh \
//	  go test -buildvcs=false -count=1 -run RealDatabasePassword -v ./postgres/cli/
func TestRealDatabasePassword(t *testing.T) {
	artifacts := os.Getenv("VROOLI_PROOF_POSTGRES")
	if artifacts == "" || runtime.GOOS == "windows" {
		t.Skip("set VROOLI_PROOF_POSTGRES to a downloaded PostgreSQL artifact folder")
	}
	repo, err := filepath.Abs("../../..")
	if err != nil {
		t.Fatal(err)
	}
	stage := t.TempDir()
	// Built before the home changes, so the build keeps its caches.
	command(t, "go", "build", "-buildvcs=false", "-o", filepath.Join(stage, "resource-postgres"), ".")

	current, err := os.ReadFile(filepath.Join(repo, "resources/postgres/resource.json"))
	if err != nil {
		t.Fatal(err)
	}
	// How the manifest was before a password was made for each installation.
	old := replaceOnce(t, current, `"provisioning": "generated"`, `"provisioning": "operator"`)

	ensure := []string{"ensure", "--config-base64", base64.StdEncoding.EncodeToString([]byte(`{"database":"vrooli"}`))}

	// computer makes a private installation and makes it the current one. Each
	// has its own port.
	computer := func(t *testing.T, manifest []byte) *proofComputer {
		listener, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		c := &proofComputer{root: t.TempDir(), home: t.TempDir(), port: listener.Addr().(*net.TCPAddr).Port}
		listener.Close()
		for _, dir := range []string{".vrooli", "templates", "scenarios", "resources/postgres"} {
			if err := os.MkdirAll(filepath.Join(c.root, dir), 0o700); err != nil {
				t.Fatal(err)
			}
		}
		for _, name := range []string{"repo-contract.json", "service.json", "schemas"} {
			command(t, "cp", "-a", filepath.Join(repo, ".vrooli", name), filepath.Join(c.root, ".vrooli", name))
		}
		// The installed CLI finds the repository contract only in a whole root.
		for _, name := range []string{"cmd", "internal", "packages", "go.mod", "go.sum"} {
			if err := os.Symlink(filepath.Join(repo, name), filepath.Join(c.root, name)); err != nil {
				t.Fatal(err)
			}
		}
		c.use(t, manifest)
		bin := filepath.Join(c.home, ".vrooli", "bin")
		if err := os.MkdirAll(bin, 0o700); err != nil {
			t.Fatal(err)
		}
		command(t, "cp", filepath.Join(stage, "resource-postgres"), bin)
		command(t, "cp", "-a", artifacts, filepath.Join(c.home, "artifacts-postgres"))
		if err := os.MkdirAll(filepath.Join(c.home, ".vrooli", "artifacts"), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(filepath.Join(c.home, "artifacts-postgres"), filepath.Join(c.home, ".vrooli", "artifacts", "postgres")); err != nil {
			t.Fatal(err)
		}
		for key, value := range map[string]string{
			"HOME": c.home, "VROOLI_HOME": filepath.Join(c.home, ".vrooli"),
			"VROOLI_ROOT": c.root, "VROOLI_SOURCE_ROOT": c.root,
			"VROOLI_API_PORT": "1", "VROOLI_CREDENTIAL_BACKEND": "encrypted-file",
			"VROOLI_RESOURCE_STORAGE_ROOT": filepath.Join(c.home, "resources"),
			"VROOLI_RESOURCE_ARTIFACT_DIR": filepath.Join(c.home, ".vrooli", "artifacts"),
			"DBUS_SESSION_BUS_ADDRESS":     "", "XDG_RUNTIME_DIR": "",
			"PATH": bin + string(os.PathListSeparator) + os.Getenv("PATH"),
		} {
			t.Setenv(key, value)
		}
		dataDir, credentialDir, err := resourceenv.ServicePaths(c.home, "postgres")
		if err != nil || !strings.HasPrefix(dataDir, c.home) || !strings.HasPrefix(credentialDir, c.home) {
			t.Fatalf("the data would not be private: %q %q %v", dataDir, credentialDir, err)
		}
		c.dataDir, c.credentialDir = dataDir, credentialDir
		// A process holds one credential authority. Each computer here gets the
		// one a process of its own would make.
		previous := credentialauthority.DefaultAuthority
		t.Cleanup(func() { credentialauthority.DefaultAuthority = previous })
		credentialauthority.DefaultAuthority = sync.OnceValues(func() (*credentialauthority.Authority, error) {
			return credentialauthority.NewAuthority(securestore.Default())
		})
		if _, err := securestore.InitializeStore(""); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { c.run(t, "stop") })
		return c
	}

	t.Run("new computer", func(t *testing.T) {
		c := computer(t, current)
		c.run(t, "start")
		c.run(t, ensure...)
		password := c.password(t)
		if password == "" || password == "vrooli" {
			t.Fatal("apps were not given a made password")
		}
		c.connect(t, password, 1)
		c.refuses(t, "vrooli")
		c.run(t, "stop")
		c.run(t, "start")
		c.connect(t, c.password(t), 2)
		// A port declared anew takes effect at the next start. Until then the
		// running server is found where it is.
		started := c.port
		c.port++
		c.use(t, current)
		c.connect(t, c.password(t), 3)
		c.run(t, "content", "list")
		c.port = started
		c.use(t, current)
	})

	t.Run("database with the public default", func(t *testing.T) {
		c := computer(t, old)
		c.run(t, "start")
		c.run(t, ensure...)
		c.connect(t, "vrooli", 1)
		c.run(t, "stop")

		c.use(t, current)
		said := captureLog(t)
		c.run(t, "start")
		if !strings.Contains(said.String(), "keeps the public default one") || !strings.Contains(said.String(), "resource-postgres content change-password") {
			t.Fatalf("said = %q", said.String())
		}
		t.Log(strings.TrimSpace(said.String()))
		if got := c.password(t); got != "vrooli" {
			t.Fatal("apps were not given the old password")
		}
		c.connect(t, "vrooli", 2)
		c.run(t, "content", "list")
		if _, err := os.Stat(filepath.Join(c.credentialDir, resourceenv.ServicePasswordCopy)); err == nil {
			t.Fatal("a copy was made for the public default")
		}

		c.run(t, "content", "change-password")
		made := c.password(t)
		if made == "" || made == "vrooli" {
			t.Fatal("apps were not given the new password")
		}
		c.connect(t, made, 3)
		c.refuses(t, "vrooli")
		info, err := os.Stat(filepath.Join(c.credentialDir, resourceenv.ServicePasswordCopy))
		if err != nil || info.Mode().Perm() != 0o600 {
			t.Fatalf("private copy: %v %v", info, err)
		}
		c.run(t, "stop")
		c.run(t, "start")
		if c.password(t) != made {
			t.Fatal("the password changed at the next start")
		}
		c.connect(t, made, 4)

		// A change cut off after the database was told: the store still has
		// another value. Nothing but a start is run.
		manifest, err := manifestpkg.Load(manifestpkg.DefaultPath(c.root, "postgres"))
		if err != nil {
			t.Fatal(err)
		}
		if err := resourceenv.SetPendingServicePassword(manifest, made); err != nil {
			t.Fatal(err)
		}
		if err := resourceenv.StoreServicePassword(c.home, manifest, "not-what-the-database-takes"); err != nil {
			t.Fatal(err)
		}
		c.run(t, "stop")
		c.run(t, "start")
		if c.password(t) != made {
			t.Fatal("the start did not settle the cut-off change")
		}
		c.connect(t, made, 5)
		c.run(t, "stop")

		t.Run("its data on another computer", func(t *testing.T) {
			other := computer(t, current)
			if err := os.MkdirAll(other.dataDir, 0o700); err != nil {
				t.Fatal(err)
			}
			// What a backup or move of the data carries: the data folder only.
			command(t, "cp", "-a", c.dataDir+"/.", other.dataDir)
			said := captureLog(t)
			other.run(t, "start")
			if !strings.Contains(said.String(), "vrooli credentials recovery restore") {
				t.Fatalf("said = %q", said.String())
			}
			t.Log(strings.TrimSpace(said.String()))
			if other.password(t) != "" {
				t.Fatal("apps were given a password this computer cannot have")
			}
			other.refuses(t, "vrooli")
			other.connect(t, made, 6)
		})
	})
}

type proofComputer struct {
	root, home, dataDir, credentialDir string
	port                               int
}

func (c *proofComputer) use(t *testing.T, manifest []byte) {
	t.Helper()
	manifest = replaceOnce(t, manifest, `"host": 5433`, `"host": `+strconv.Itoa(c.port))
	// The health checks name the port too. Left alone they ask whatever
	// database really is on it, and the start returns before this one is ready.
	manifest = bytes.ReplaceAll(manifest, []byte("127.0.0.1:5433"), []byte("127.0.0.1:"+strconv.Itoa(c.port)))
	if bytes.Contains(manifest, []byte("5433")) {
		t.Fatal("the manifest still names the port a real database uses")
	}
	if err := os.WriteFile(manifestpkg.DefaultPath(c.root, "postgres"), manifest, 0o600); err != nil {
		t.Fatal(err)
	}
}

func (c *proofComputer) run(t *testing.T, args ...string) {
	t.Helper()
	var out bytes.Buffer
	controller := resources.NewController(c.root, c.home)
	var err error
	if args[0] == "content" || args[0] == "ensure" {
		err = controller.RunResourceCLI("postgres", args, &out, &out)
	} else {
		err = controller.Run("postgres", args, &out, &out)
	}
	if err != nil {
		t.Fatalf("%v: %v\n%s", args, err, out.String())
	}
	t.Logf("%v: %s", args, strings.TrimSpace(out.String()))
}

// password is what an app that needs the database is given.
func (c *proofComputer) password(t *testing.T) string {
	t.Helper()
	values, err := resources.LoadResourceEnvironment(c.root, c.home, "postgres")
	if err != nil {
		t.Fatal(err)
	}
	return values["POSTGRES_PASSWORD"]
}

func (c *proofComputer) open(t *testing.T, password string) (rows int, err error) {
	t.Helper()
	values, err := resources.LoadResourceEnvironment(c.root, c.home, "postgres")
	if err != nil {
		t.Fatal(err)
	}
	// Only the parts a connection is made of: the URLs apps are also given
	// carry the right password already.
	app := map[string]string{"POSTGRES_PASSWORD": password}
	for _, key := range []string{"POSTGRES_HOST", "POSTGRES_PORT", "POSTGRES_USER", "POSTGRES_DB", "POSTGRES_SSLMODE"} {
		app[key] = values[key]
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	db, err := database.Connect(ctx, database.Config{Driver: "postgres", EnvGetter: func(key string) string { return app[key] }, Retry: &retry.Config{MaxAttempts: 1}})
	if err != nil {
		return 0, err
	}
	defer db.Close()
	for _, statement := range []string{"CREATE TABLE IF NOT EXISTS proof(n int)", "INSERT INTO proof VALUES (1)"} {
		if _, err := db.ExecContext(ctx, statement); err != nil {
			return 0, err
		}
	}
	err = db.QueryRowContext(ctx, "SELECT count(*) FROM proof").Scan(&rows)
	return rows, err
}

// connect writes a row and checks that every earlier row is still there.
func (c *proofComputer) connect(t *testing.T, password string, wantRows int) {
	t.Helper()
	rows, err := c.open(t, password)
	if err != nil || rows != wantRows {
		t.Fatalf("rows = %d, want %d: %v", rows, wantRows, err)
	}
}

func (c *proofComputer) refuses(t *testing.T, password string) {
	t.Helper()
	if _, err := c.open(t, password); err == nil || !strings.Contains(err.Error(), "password authentication failed") {
		t.Fatalf("the server did not refuse the password: %v", err)
	}
}

func captureLog(t *testing.T) *bytes.Buffer {
	var said bytes.Buffer
	previous := log.Writer()
	log.SetOutput(&said)
	t.Cleanup(func() { log.SetOutput(previous) })
	return &said
}

func replaceOnce(t *testing.T, data []byte, old, new string) []byte {
	t.Helper()
	if n := bytes.Count(data, []byte(old)); n != 1 {
		t.Fatalf("%q appears %d times", old, n)
	}
	return bytes.Replace(data, []byte(old), []byte(new), 1)
}

func command(t *testing.T, name string, args ...string) {
	t.Helper()
	if out, err := exec.Command(name, args...).CombinedOutput(); err != nil {
		t.Fatal(fmt.Errorf("%s: %w: %s", name, err, out))
	}
}
