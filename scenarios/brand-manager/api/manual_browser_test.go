//go:build e2e

package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"brand-manager/handlers/guides"
	shares "brand-manager/internal/guides"

	"brand-manager/internal/catalog"
	"brand-manager/internal/delivery"
	"brand-manager/internal/intake"
	"brand-manager/internal/modules"
	"brand-manager/internal/workspace"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/repo-contract-go/repocontracttest"
)

// TestManualBrowser exercises the built UI against real handlers. The storage
// root and scenario directory are temporary so delivery cannot touch a user app.
func TestManualBrowser(t *testing.T) {
	app := runManualBrowser(t, "delivery.py", nil)
	require.FileExists(t, filepath.Join(app, ".vrooli", "brand.lock.json"))
}

func TestChecksBrowser(t *testing.T) {
	app := runManualBrowser(t, "checks.py", func(app string) {
		repocontracttest.WriteRelativeFile(t, app, ".vrooli/service.json", `{"service":{"name":"sample","displayName":"Garden Almanac"}}`)
		repocontracttest.WriteRelativeFile(t, filepath.Dir(app), "broken/.vrooli/service.json", "{")
	})
	data, err := os.ReadFile(filepath.Join(app, "ui/index.html"))
	require.NoError(t, err)
	require.Contains(t, string(data), "<title>Garden Almanac</title>")
	require.NoFileExists(t, filepath.Join(app, ".vrooli/brand.lock.json"))
}

func runManualBrowser(t *testing.T, script string, prepare func(string)) string {
	t.Helper()
	root := t.TempDir()
	repo := repocontracttest.NewRepoFixture(t)
	repo.WriteRepoContract(t)
	repo.WriteScenarioStub(t, "sample")
	app := filepath.Join(repo.Root, repo.ScenarioDir, "sample")
	repocontracttest.WriteRelativeFile(t, app, "ui/index.html", "<html><head><title>Sample</title></head><body></body></html>")
	if prepare != nil {
		prepare(app)
	}
	t.Setenv("VROOLI_STORAGE_ROOT", root)
	t.Setenv("VROOLI_ROOT", repo.Root)
	t.Setenv("VROOLI_SOURCE_ROOT", repo.Root)
	db, err := database.Open(context.Background(), database.Config{Driver: database.DriverSQLite, DSN: filepath.Join(root, "index.db"), Scenario: "brand-manager", MaxOpenConns: 1, MaxIdleConns: 1})
	require.NoError(t, err)
	t.Cleanup(func() { db.Close() })
	require.NoError(t, database.EnsureSchemas(context.Background(), db.Primary(), modules.AllSchemas()...))
	mux := http.NewServeMux()
	require.NoError(t, workspace.Register(mux, db.Primary()))
	delivery.Register(mux)
	t.Cleanup(catalog.Register(mux))
	intake.Register(mux)
	guides.Register(mux, shares.Shares{Root: workspace.Root, Now: time.Now})

	dist := os.Getenv("BRAND_UI_DIST")
	if dist == "" {
		dist = "../ui/dist"
	}
	mux.Handle("/", http.FileServer(http.Dir(dist)))
	srv := httptest.NewServer(mux)
	defer srv.Close()
	cmd := exec.Command("python3", filepath.Join("../ui/tests", script), srv.URL)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	require.NoError(t, cmd.Run())
	return app
}

func TestLibraryBrowser(t *testing.T) {
	runManualBrowser(t, "library.py", func(root string) {
		repocontracttest.WriteRelativeFile(t, root, ".vrooli/service.json", `{"service":{"name":"sample","displayName":"Garden Almanac"}}`)
		repocontracttest.WriteRelativeFile(t, root, "ui/index.html", `<html><head><title>Garden Almanac</title><link rel="icon" href="garden.svg"></head></html>`)
		repocontracttest.WriteRelativeFile(t, root, "ui/public/garden.svg", `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 96 96" width="96" height="96"><rect width="96" height="96" fill="#332272"/><circle cx="48" cy="48" r="25" fill="#dddd55"/></svg>`)
	})
}
