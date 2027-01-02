//go:build e2e

package main

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	assignmentsH "brand-manager/handlers/assignments"
	brandsH "brand-manager/handlers/brands"
	"brand-manager/internal/agentpolicy"
	"brand-manager/internal/catalog"
	"brand-manager/internal/delivery"
	"brand-manager/internal/intake"
	"brand-manager/internal/modules"
	"brand-manager/internal/server"
	"brand-manager/internal/workspace"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/provenance"
	"github.com/vrooli/api-core/schedule"
	"github.com/vrooli/repo-contract-go/repocontracttest"
)

// Run the compiled CLI against real HTTP handlers and an isolated repository.
// This catches differences between the CLI, saved documents and app files that
// an HTTP mock (or validating only the command manifest) cannot see.
func TestWorkspaceCLI(t *testing.T) {
	root := t.TempDir()
	cli := filepath.Join(root, "brand-manager")
	build := exec.Command("go", "build", "-o", cli, ".")
	build.Dir = "../cli"
	logBuild, err := build.CombinedOutput()
	require.NoError(t, err, string(logBuild))
	repo := repocontracttest.NewRepoFixture(t)
	repo.WriteRepoContract(t)
	repo.WriteScenarioStub(t, "sample")
	app := filepath.Join(repo.Root, repo.ScenarioDir, "sample")
	repocontracttest.WriteRelativeFile(t, app, "ui/index.html", "<html><head><title>Sample</title></head><body></body></html>")
	t.Setenv("VROOLI_STORAGE_ROOT", root)
	t.Setenv("VROOLI_ROOT", repo.Root)
	t.Setenv("VROOLI_SOURCE_ROOT", repo.Root)
	dsn, err := workspace.IndexDSN()
	require.NoError(t, err)
	db, err := database.Open(context.Background(), database.Config{Driver: database.DriverSQLite, DSN: dsn, Scenario: "brand-manager", MaxOpenConns: 1, MaxIdleConns: 1})
	require.NoError(t, err)
	defer db.Close()
	require.NoError(t, database.EnsureSchemas(context.Background(), db.Primary(), modules.AllSchemas()...))
	mux := http.NewServeMux()
	require.NoError(t, workspace.Register(mux, db.Primary()))
	delivery.Register(mux)
	catalog.Register(mux)
	intake.Register(mux)
	registerLogoAssetRoutes(mux, logoAssetsHandler{})
	logger := log.Default()
	clock := schedule.System()
	mux.Handle("/", server.New(server.Deps{Clock: clock, Logger: logger}, brandsH.Module(db, clock, logger), assignmentsH.Module(db, clock, logger)).Handler())
	// The production server supplies provenance outside the scenario mux.
	// Exercise the agent path without depending on a live Agent Manager.
	handler := agentpolicy.Middleware(mux)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := provenance.NewContext(r.Context(), provenance.Provenance{Actor: provenance.ActorAgent, VerificationStatus: provenance.VerificationVerified, RunID: "isolated-proof"})
		handler.ServeHTTP(w, r.WithContext(ctx))
	}))
	defer srv.Close()
	t.Setenv("BRAND_MANAGER_API_BASE", srv.URL)
	t.Setenv("API_BASE_URL", srv.URL)
	run := func(args ...string) []byte {
		t.Helper()
		cmd := exec.Command(cli, append(args, "--json")...)
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		out, err := cmd.Output()
		require.NoError(t, err, "%q: %s", args, stderr.String())
		require.True(t, json.Valid(out), "%q: %s", args, out)
		return out
	}
	source := filepath.Join(root, "mark.png")
	img := image.NewRGBA(image.Rect(0, 0, 32, 32))
	img.Set(11, 11, color.RGBA{R: 220, A: 255})
	var original bytes.Buffer
	require.NoError(t, png.Encode(&original, img))
	require.NoError(t, os.WriteFile(source, original.Bytes(), 0600))
	require.Contains(t, string(run("intake", "name", "--name", "Mizar")), "US trademark lead")
	run("workspace", "create", "acme", "--name", "Acme")
	require.Error(t, exec.Command(cli, "workspace", "create", "acme", "--name", "Duplicate").Run())
	require.Error(t, exec.Command(cli, "workspace", "approve", "acme", "--icon", filepath.Join(app, "ui", "index.html")).Run())
	var b map[string]any
	require.NoError(t, json.Unmarshal(run("workspace", "get", "acme"), &b))
	b["cols"] = []map[string]string{{"h": "#BB0000", "r": "Main"}, {"h": "#12ABCD", "r": "Accent"}}
	path := filepath.Join(root, "record.json")
	repocontracttest.WriteJSON(t, path, b)
	run("workspace", "save", "--file", path)
	stale := exec.Command(cli, "workspace", "save", "--file", path)
	rejected, err := stale.CombinedOutput()
	require.Error(t, err)
	require.Contains(t, string(rejected), "another editor")
	run("workspace", "approve", "acme", "--icon", source)
	require.Contains(t, string(run("workspace", "list")), "Acme")
	result := filepath.Join(root, "export.png")
	run("workspace", "export", "acme", "--version", "1", "--out", result)
	data, err := os.ReadFile(result)
	require.NoError(t, err)
	require.Equal(t, original.Bytes(), data)
	require.Error(t, exec.Command(cli, "workspace", "export", "acme", "--version", "1", "--out", result).Run())
	backup := filepath.Join(root, "library.zip")
	run("workspace", "backup", "--out", backup)
	z, err := zip.OpenReader(backup)
	require.NoError(t, err)
	defer z.Close()
	_, err = z.Open("brands/acme/versions/1/brand.json")
	require.NoError(t, err)
	require.Contains(t, string(run("workspace", "storage")), "brands")
	req := []string{"acme", "--scenario", "sample", "--version", "1"}
	before, err := os.ReadFile(filepath.Join(app, ".vrooli", "service.json"))
	require.NoError(t, err)
	preview := run(append([]string{"delivery", "preview"}, req...)...)
	lock := filepath.Join(app, ".vrooli", "brand.lock.json")
	require.NoFileExists(t, lock)
	require.NoDirExists(t, filepath.Join(app, "ui", "public"))
	after, err := os.ReadFile(filepath.Join(app, ".vrooli", "service.json"))
	require.NoError(t, err)
	require.Equal(t, before, after)
	deliveryResult := run(append([]string{"delivery", "apply"}, req...)...)
	require.JSONEq(t, string(preview), string(deliveryResult))
	require.FileExists(t, lock)
	require.Contains(t, string(run("catalog", "get", "sample")), "sample")
	require.Contains(t, string(run("assignments", "status", "sample")), "acme")
	require.Contains(t, string(run("brands", "tokens", "acme")), "#12ABCD")
	resp, err := srv.Client().Get(srv.URL + "/api/v1/brand-manager/brands/mark?brand_id=acme")
	require.NoError(t, err)
	defer resp.Body.Close()
	mark, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	require.Equal(t, original.Bytes(), mark)
	t.Logf("Approved, exported and delivered through CLI. Connect assignment, palette and approved mark match. Files %s", deliveryResult)
	img.Set(1, 1, color.White)
	var next bytes.Buffer
	require.NoError(t, png.Encode(&next, img))
	require.NoError(t, os.WriteFile(source, next.Bytes(), 0600))
	run("workspace", "approve", "acme", "--icon", source)
	missing, err := srv.Client().Get(srv.URL + "/api/v1/brand-manager/brands/mark?brand_id=acme&version=999")
	require.NoError(t, err)
	missing.Body.Close()
	require.Equal(t, 404, missing.StatusCode)
	pinned, err := srv.Client().Get(srv.URL + "/api/v1/brand-manager/brands/mark?brand_id=acme&version=1")
	require.NoError(t, err)
	defer pinned.Body.Close()
	mark, err = io.ReadAll(pinned.Body)
	require.NoError(t, err)
	require.Equal(t, original.Bytes(), mark)
	run("workspace", "restore", "acme", "--version", "1")
	require.Contains(t, string(run("workspace", "get", "acme")), "draft")
	require.Contains(t, string(run("workspace", "version", "acme", "--version", "1")), "approved")
	run("delivery", "detach", "acme", "--scenario", "sample")
	require.NoFileExists(t, lock)
	require.NotContains(t, string(run("assignments", "status", "sample")), "acme")
}
