//go:build e2e

package main

import (
	"context"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	assetsH "brand-manager/handlers/assets"
	candidatesH "brand-manager/handlers/candidates"
	"brand-manager/internal/catalog"
	"brand-manager/internal/modules"
	"brand-manager/internal/server"
	"brand-manager/internal/workspace"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/schedule"
)

// TestMigratedRefinement exercises real candidate RPCs and Image Tools in a
// disposable copy of the archive. No workspace or app files are published.
func TestMigratedRefinement(t *testing.T) {
	repo := os.Getenv("BRAND_MANAGER_REHEARSAL_ROOT")
	source := os.Getenv("BRAND_MANAGER_REHEARSAL_ASSETS")
	if repo == "" || source == "" {
		t.Skip("provide BRAND_MANAGER_REHEARSAL_ROOT and BRAND_MANAGER_REHEARSAL_ASSETS for the local Image Tools rehearsal")
	}
	root := t.TempDir()
	t.Setenv("VROOLI_STORAGE_ROOT", root)
	t.Setenv("VROOLI_ROOT", repo)
	t.Setenv("VROOLI_SOURCE_ROOT", repo)
	assets := filepath.Join(root, "fixture-assets")
	t.Setenv("ASSETS_PATH", assets)
	require.NoError(t, os.CopyFS(assets, os.DirFS(source)))
	home, err := workspace.Root()
	require.NoError(t, err)
	rel, err := filepath.Rel(root, home)
	require.NoError(t, err)
	require.True(t, filepath.IsLocal(rel), home)
	dsn, err := workspace.IndexDSN()
	require.NoError(t, err)
	db, err := database.Open(context.Background(), database.Config{Driver: database.DriverSQLite, DSN: dsn, Scenario: "brand-manager", MaxOpenConns: 1, MaxIdleConns: 1})
	require.NoError(t, err)
	defer db.Close()
	require.NoError(t, database.EnsureSchemas(t.Context(), db.Primary(), modules.AllSchemas()...))
	mux := http.NewServeMux()
	require.NoError(t, workspace.Register(mux, db.Primary()))
	catalog.Register(mux)
	logger, clock := log.Default(), schedule.System()
	styles, err := buildStylesService(db, clock)
	require.NoError(t, err)
	svc, _, _ := buildCandidatesService(db, clock, assets, logger, styles)
	rpc := server.New(server.Deps{Clock: clock, Logger: logger}, assetsH.Module(db, clock, logger, assets), candidatesH.Module(db, clock, logger, svc)).Handler()
	mux.Handle("/vrooli.brand_manager.v1.assets.AssetsService/", rpc)
	mux.Handle("/vrooli.brand_manager.v1.candidates.CandidatesService/", rpc)
	dist := os.Getenv("BRAND_MANAGER_UI_DIST")
	if dist == "" {
		dist = "../ui/dist"
	}
	mux.Handle("/", http.FileServer(http.Dir(dist)))
	srv := httptest.NewServer(mux)
	defer srv.Close()
	cmd := exec.CommandContext(t.Context(), "python3", "../ui/tests/refinement.py", srv.URL)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	require.NoError(t, cmd.Run())
}
