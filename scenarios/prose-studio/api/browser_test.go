package main

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	reviewH "prose-studio/handlers/review"
	"strconv"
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

	"github.com/stretchr/testify/require"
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
	if root, rootErr := filepath.Abs(".."); rootErr == nil {
		service.SetDeclarationsRoot(root)
		if _, err = service.Reindex(context.Background(), root); err != nil {
			t.Fatal(err)
		}
	}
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
	if req.Locality != "local_only" && req.Locality != "local_first" {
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
	} else if strings.Contains(req.SchemaJSON, `"target_words"`) {
		text = `[{"intent":"Opening","summary":"Set the scene","target_words":90}]`
	} else if req.Role == "write.human" || req.Role == "write.default" || req.Role == "write.diverse" {
		candidates := []string{
			"The last ferry leaves at six.",
			"The harbor lamps stay lit until the tide turns.",
			"A second path follows the seawall toward the station.",
			"The morning market opens before the first train arrives.",
			"Workers stack crates beside the quiet loading dock.",
		}
		if len(req.Negative.Rejected) > 0 || len(req.Negative.Pinned) > 0 {
			candidates = []string{
				"Rain gathers along the roof while the shutters hold.",
				"A fresh draft begins after the bell has rung.",
				"The old clock keeps time behind the counter.",
				"Two boats wait beyond the breakwater for daylight.",
				"The clerk writes each order in a new ledger.",
			}
		}
		count := req.K
		if count < 1 {
			count = 1
		}
		out := make([]prose.GatewayCandidate, 0, count)
		for i := 0; i < count; i++ {
			out = append(out, prose.GatewayCandidate{
				Text: candidates[i%len(candidates)], Model: "browser-fixture", Provider: "test",
			})
		}
		return out, nil
	}
	return []prose.GatewayCandidate{{Text: text, Model: "browser-fixture", Provider: "test"}}, nil
}

type v5Fixture struct {
	http   *httptest.Server
	db     *sql.DB
	cancel context.CancelFunc
}

func startV5Fixture(t *testing.T, dbPath string) *v5Fixture {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	if err = database.EnsureSchemas(ctx, db, modules.AllSchemas()...); err != nil {
		t.Fatal(err)
	}
	service := prose.New(db)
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
	server := httptest.NewServer(router)
	f := &v5Fixture{server, db, cancel}
	t.Cleanup(f.close)
	return f
}

func (f *v5Fixture) close() {
	f.http.Close()
	f.cancel()
	_ = f.db.Close()
}

func v5Call(t *testing.T, f *v5Fixture, method, path, body, tag, key string, want int) []byte {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), method, f.http.URL+"/api/v1/"+path, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	if tag != "" {
		req.Header.Set("If-Match", tag)
	}
	if key != "" {
		req.Header.Set("Idempotency-Key", key)
	}
	res, err := f.http.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	data, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	if res.StatusCode != want {
		t.Fatalf("%s %s: got %d want %d: %s", method, path, res.StatusCode, want, data)
	}
	return data
}

func v5Decode[T any](t *testing.T, data []byte) T {
	t.Helper()
	var out T
	require.NoError(t, json.Unmarshal(data, &out))
	return out
}

func TestV5SharedStateReload(t *testing.T) {
	t.Run("shares browser and CLI state across a reload [REQ:PS-P0-044]", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "fixture.db")
		first := startV5Fixture(t, path)
		created := v5Call(t, first, "POST", "studio/projects", `{"title":"Shared","pieces":[{"title":"One","text":"First text."}]}`, "", "create", 200)
		project := v5Decode[prose.DeskProject](t, created)
		piece := project.Pieces[0]
		working := "studio/pieces/" + piece.ID + "/working"
		browser := v5Call(t, first, "PUT", working, `{"text":"Browser edit."}`, `"1"`, "browser-1", 200)
		retry := v5Call(t, first, "PUT", working, `{"text":"Browser edit."}`, `"1"`, "browser-1", 200)
		require.Equal(t, string(browser), string(retry))
		cli := v5Call(t, first, "PUT", working, `{"text":"CLI edit."}`, `"2"`, "cli-1", 200)
		saved := v5Decode[prose.DeskPiece](t, cli)
		require.Equal(t, "CLI edit.", saved.Text)
		require.Equal(t, 3, saved.Generation)
		first.close()
		second := startV5Fixture(t, path)
		page := v5Decode[prose.DeskPage](t, v5Call(t, second, "GET", "studio/projects", "", "", "", 200))
		require.Equal(t, 1, page.Total)
		require.Equal(t, project.ID, page.Projects[0].ID)
		reloaded := v5Decode[prose.DeskPiece](t, v5Call(t, second, "GET", "studio/pieces/"+piece.ID, "", "", "", 200))
		require.Equal(t, "CLI edit.", reloaded.Text)
		require.Equal(t, 3, reloaded.Generation)
		second.close()
	})
}

func TestV5StaleWrites(t *testing.T) {
	t.Run("rejects stale writes and returns the current copy [REQ:PS-P0-044]", func(t *testing.T) {
		f := startV5Fixture(t, filepath.Join(t.TempDir(), "fixture.db"))
		created := v5Call(t, f, "POST", "studio/projects", `{"title":"Stale","pieces":[{"title":"One","text":"First."}]}`, "", "create", 200)
		project := v5Decode[prose.DeskProject](t, created)
		working := "studio/pieces/" + project.Pieces[0].ID + "/working"
		v5Call(t, f, "PUT", working, `{"text":"Current text."}`, `"1"`, "write-1", 200)
		stale := v5Call(t, f, "PUT", working, `{"text":"Stale text."}`, `"1"`, "write-2", 412)
		require.Contains(t, string(stale), "Current text.")
		require.Contains(t, string(stale), `"code":"stale"`)
		v5Call(t, f, "PUT", working, `{"text":"No generation."}`, "", "write-3", 428)
		piece := v5Decode[prose.DeskPiece](t, v5Call(t, f, "GET", "studio/pieces/"+project.Pieces[0].ID, "", "", "", 200))
		require.Equal(t, "Current text.", piece.Text)
	})
}

func TestV5RollbackPreview(t *testing.T) {
	t.Run("restores a revision as a child and rolls back previews [REQ:PS-P0-044]", func(t *testing.T) {
		f := startV5Fixture(t, filepath.Join(t.TempDir(), "fixture.db"))
		created := v5Call(t, f, "POST", "studio/projects", `{"title":"Rollback","pieces":[{"title":"One","text":"First."}]}`, "", "create", 200)
		project := v5Decode[prose.DeskProject](t, created)
		id := project.Pieces[0].ID
		working := "studio/pieces/" + id + "/working"
		v5Call(t, f, "PUT", working, `{"text":"Second."}`, `"1"`, "second", 200)
		named := v5Call(t, f, "POST", "studio/pieces/"+id+"/versions", `{"label":"Named"}`, `"2"`, "named", 200)
		snap := v5Decode[prose.DeskPiece](t, named)
		v5Call(t, f, "PUT", working, `{"text":"Third."}`, `"3"`, "third", 200)
		restored := v5Call(t, f, "POST", "studio/pieces/"+id+"/restore", `{"revisionId":"`+snap.HeadID+`"}`, `"4"`, "restore", 200)
		child := v5Decode[prose.DeskPiece](t, restored)
		require.Equal(t, "Second.", child.Text)
		require.NotEqual(t, snap.HeadID, child.HeadID)
		history := v5Call(t, f, "GET", "studio/pieces/"+id+"/versions", "", "", "", 200)
		require.Contains(t, string(history), `"label":"Restored version"`)
		require.Contains(t, string(history), `"restoreId":"`+snap.HeadID+`"`)
		backup := v5Call(t, f, "GET", "settings/backup", "", "", "", 200)
		preview := v5Call(t, f, "POST", "settings/restore-preview", string(backup), "", "", 200)
		var report struct {
			Digest string
		}
		require.NoError(t, json.Unmarshal(preview, &report))
		require.Len(t, report.Digest, 64)
		before := v5Decode[prose.DeskPage](t, v5Call(t, f, "GET", "studio/projects", "", "", "", 200))
		require.Equal(t, 1, before.Total)
		v5Call(t, f, "POST", "settings/restore", string(backup), `"`+report.Digest+`"`, "restore-1", 200)
		after := v5Decode[prose.DeskPage](t, v5Call(t, f, "GET", "studio/projects", "", "", "", 200))
		require.Equal(t, 2, after.Total)
	})
}

func TestV5CleanExport(t *testing.T) {
	t.Run("exports clean copy without private notes [REQ:PS-P0-044]", func(t *testing.T) {
		f := startV5Fixture(t, filepath.Join(t.TempDir(), "fixture.db"))
		body := `{"title":"Export","pieces":[{"title":"One","text":"First chapter."},{"title":"Two","text":"Second chapter."}]}`
		created := v5Call(t, f, "POST", "studio/projects", body, "", "create", 200)
		project := v5Decode[prose.DeskProject](t, created)
		first, second := project.Pieces[0], project.Pieces[1]
		v5Call(t, f, "POST", "studio/pieces/"+first.ID+"/notes", `{"text":"Private note"}`, `"1"`, "note", 200)
		outline := v5Call(t, f, "GET", "studio/projects/"+project.ID, "", "", "", 200)
		current := v5Decode[prose.DeskProject](t, outline)
		pieces := make([]prose.HandbackPiece, 0, len(current.Pieces))
		for _, piece := range current.Pieces {
			pieces = append(pieces, prose.HandbackPiece{ID: piece.ID, Generation: piece.Generation})
		}
		handbackBody, err := json.Marshal(prose.HandbackInput{Pieces: pieces})
		require.NoError(t, err)
		handback := v5Call(t, f, "POST", "studio/projects/"+project.ID+"/handback", string(handbackBody), `"`+strconv.Itoa(current.Generation)+`"`, "export", 200)
		require.NotContains(t, string(handback), "Private note")
		require.Contains(t, string(handback), "First chapter.")
		manuscript := v5Decode[prose.Manuscript](t, handback)
		require.Len(t, manuscript.Pieces, 2)
		require.Equal(t, second.Title, manuscript.Pieces[1].Title)
		chapters := make([]map[string]string, 0, len(manuscript.Pieces))
		for _, piece := range manuscript.Pieces {
			chapters = append(chapters, map[string]string{"title": piece.Title, "text": piece.Text})
		}
		exportBody, err := json.Marshal(map[string]any{"format": "txt", "title": manuscript.Title, "chapters": chapters})
		require.NoError(t, err)
		exported := v5Call(t, f, "POST", "formats/export", string(exportBody), "", "", 200)
		require.Equal(t, "One\n\nFirst chapter.\n\n⁂\n\nTwo\n\nSecond chapter.", string(exported))
	})
}
