//go:build e2e

package main

import (
	"brand-manager/internal/catalog"
	"brand-manager/internal/delivery"
	"brand-manager/internal/intake"
	"brand-manager/internal/modules"
	"brand-manager/internal/workspace"
	"context"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/repo-contract-go/repocontracttest"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// TestManualBrowser exercises the built UI against real handlers. The storage
// root and scenario directory are temporary so delivery cannot touch a user app.
func TestManualBrowser(t *testing.T) {
	root := t.TempDir()
	repo := repocontracttest.NewRepoFixture(t)
	repo.WriteRepoContract(t)
	repo.WriteScenarioStub(t, "sample")
	app := filepath.Join(repo.Root, repo.ScenarioDir, "sample")
	repocontracttest.WriteRelativeFile(t, app, "ui/index.html", "<html><head><title>Sample</title></head><body></body></html>")
	t.Setenv("VROOLI_STORAGE_ROOT", root)
	t.Setenv("VROOLI_ROOT", repo.Root)
	t.Setenv("VROOLI_SOURCE_ROOT", repo.Root)
	db, err := database.Open(context.Background(), database.Config{Driver: database.DriverSQLite, DSN: filepath.Join(root, "index.db"), Scenario: "brand-manager", MaxOpenConns: 1, MaxIdleConns: 1})
	require.NoError(t, err)
	defer db.Close()
	require.NoError(t, database.EnsureSchemas(context.Background(), db.Primary(), modules.AllSchemas()...))
	mux := http.NewServeMux()
	require.NoError(t, workspace.Register(mux, db.Primary()))
	delivery.Register(mux)
	catalog.Register(mux)
	intake.Register(mux)

	mux.Handle("/", http.FileServer(http.Dir("../ui/dist")))
	srv := httptest.NewServer(mux)
	defer srv.Close()
	cmd := exec.Command("python3", "../ui/tests/delivery.py", srv.URL)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	require.NoError(t, cmd.Run())
	require.FileExists(t, filepath.Join(app, ".vrooli", "brand.lock.json"))
}
