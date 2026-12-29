package main

import (
	"bytes"
	"context"
	"database/sql"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	reviewH "prose-studio/handlers/review"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/database"
	proseH "prose-studio/handlers/prose"
	settingsH "prose-studio/handlers/settings"
	studioH "prose-studio/handlers/studio"
	"prose-studio/internal/access"
	"prose-studio/internal/modules"
	"prose-studio/internal/prose"
)

// TestBrowserDesk runs the production handlers and built client on a loopback
// listener. Only the manuscript database is disposable. Never initiate external
// collection, a rental or an installation from this fixture.
func TestBrowserDesk(t *testing.T) {
	dir := os.Getenv("PROSE_BROWSER_TEST_DIR")
	if dir == "" {
		t.Skip("set PROSE_BROWSER_TEST_DIR to a private directory to run browser acceptance")
	}
	ctx, cancel := context.WithCancel(context.Background())
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "fixture.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	defer cancel()
	db.SetMaxOpenConns(1)
	if err = database.EnsureSchemas(ctx, db, modules.AllSchemas()...); err != nil {
		t.Fatal(err)
	}
	service := prose.New(db)
	if os.Getenv("PROSE_BROWSER_FIXTURE_GATEWAY") == "1" {
		service = prose.NewWithGateway(db, browserGateway{})
	}
	service.SetDeliverablesDir(t.TempDir())
	studio := prose.NewStudio(service)
	if err = studio.Start(ctx); err != nil {
		t.Fatal(err)
	}
	router := mux.NewRouter()
	router.Use(access.Workspace)
	proseH.Module(service).Mount(router)
	studioH.Module(studio).Mount(router)
	settingsH.Module(db).Mount(router)
	reviewH.Module(&reviewH.Support{
		Studio: studio, Owner: reviewH.OwnerFromDataDir(t.TempDir()),
		SettingsPath: filepath.Join(t.TempDir(), "review-settings.json"),
		Worker: func(context.Context, io.Reader, ...string) ([]byte, error) {
			return nil, fmt.Errorf("external review ledger disconnected in browser acceptance")
		},
	}).Mount(router)
	dist := filepath.Join(dir, "dist")
	index, err := os.ReadFile(dist + "/index.html")
	if err != nil {
		t.Fatal("build the UI first", err)
	}
	router.PathPrefix("/api/").Handler(http.NotFoundHandler())
	// Match the base element injected by @vrooli/api-base/server on nested URLs.
	index = bytes.Replace(index, []byte("<head>"), []byte(`<head><base href="/">`), 1)
	files := http.FileServer(http.Dir(dist))
	router.PathPrefix("/assets/").Handler(files)
	router.PathPrefix("/public/").Handler(files)
	router.Handle("/sw.js", files)
	router.PathPrefix("/").HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		w.Write(index)
	})
	server := httptest.NewServer(router)
	defer server.Close()
	marker := filepath.Join(dir, "url")
	if err = os.WriteFile(marker, []byte(server.URL), 0600); err != nil {
		t.Fatal(err)
	}
	defer os.Remove(marker)
	fmt.Println("Browser acceptance", server.URL)
	ticker := time.NewTicker(300 * time.Millisecond)
	defer ticker.Stop()
	for range ticker.C {
		if _, err = os.Stat(marker); os.IsNotExist(err) {
			return
		}
	}
}

// Keep the local queue and database real while allowing a browser test to
// exercise fresh-brief generation without loading a model or using a network.
type browserGateway struct{}

func (browserGateway) Generate(_ context.Context, req prose.GatewayRequest) ([]prose.GatewayCandidate, error) {
	if req.Locality != "local_only" {
		return nil, fmt.Errorf("expected a local-only request")
	}
	text := "The last ferry leaves at six."
	if req.Role == "classify.fast" {
		text = `"email"`
	}
	if strings.Contains(req.SchemaJSON, `"verdicts"`) {
		ids := []string{}
		for _, line := range strings.Split(req.Query, "\n") {
			if !strings.HasPrefix(line, "FINDING ") {
				continue
			}
			if id := strings.TrimSpace(strings.TrimPrefix(line, "FINDING ")); id != "" {
				ids = append(ids, fmt.Sprintf(`{"id":%s,"verdict":"contradiction"}`, id))
			}
		}
		text = `{"verdicts":[` + strings.Join(ids, ",") + `]}`
	} else if strings.Contains(req.SchemaJSON, `"findings"`) {
		text = `{"findings":[]}`
	}
	return []prose.GatewayCandidate{{Text: text, Model: "browser-fixture", Provider: "test"}}, nil
}
