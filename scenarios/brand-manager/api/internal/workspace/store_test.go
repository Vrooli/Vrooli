package workspace

import (
	"brand-manager/internal/assignments"
	"brand-manager/internal/brands"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func fixture(t *testing.T) (*store, *http.ServeMux) {
	t.Helper()
	return fixtureWithReviewer(t, guideReviewer{})
}

func fixtureWithReviewer(t *testing.T, model reviewer) (*store, *http.ServeMux) {
	t.Helper()
	root := t.TempDir()
	db, err := sql.Open("sqlite", filepath.Join(root, "index.db"))
	require.NoError(t, err)
	t.Cleanup(func() { db.Close() })
	_, err = db.Exec(brands.Schema() + assignments.Schema())
	require.NoError(t, err)
	s := &store{root: root, db: db}
	require.NoError(t, s.migrate())
	mux := http.NewServeMux()
	s.routes(mux, model)
	return s, mux
}

func request(t *testing.T, m *http.ServeMux, method, path, body string, status int) string {
	t.Helper()
	r := httptest.NewRequest(method, "/api/v1/workspace"+path, strings.NewReader(body))
	w := httptest.NewRecorder()
	m.ServeHTTP(w, r)
	require.Equal(t, status, w.Code, w.Body.String())
	return w.Body.String()
}

func TestBrandDraftApprovalAndArchive(t *testing.T) {
	s, m := fixture(t)
	const path = "/brands/my-brand"
	const draft = `{"id":"my-brand","name":"First","ver":0,"cols":[{"h":"#123456","r":"Main"}],"m":{"layers":[{"name":"Sky","height":4}]}}`
	request(t, m, "PUT", path, draft, 200)
	layers, err := os.ReadFile(filepath.Join(s.root, "brands", "my-brand", "work", "layers.json"))
	require.NoError(t, err)
	require.JSONEq(t, `[{"name":"Sky","height":4}]`, string(layers))
	var color string
	require.NoError(t, s.db.QueryRow("SELECT json_extract(colors,'$.Primary') FROM brands WHERE id='my-brand'").Scan(&color))
	require.Equal(t, "#123456", color)
	request(t, m, "PUT", path, `{"id":"my-brand","name":"Approved","ver":1,"pub":{"src":"blue"},"apps":["sample"],"inApp":1}`, 200)
	request(t, m, "PUT", path, `{"id":"my-brand","name":"Next draft","ver":1,"pub":{"src":"red"}}`, 200)
	require.Contains(t, request(t, m, "GET", path, "", 200), "blue")
	request(t, m, "PUT", path, draft, 409)
	request(t, m, "DELETE", path, "", 200)
	request(t, m, "GET", path, "", 404)
	require.NotContains(t, request(t, m, "GET", "", "", 200), "my-brand")
	require.Contains(t, request(t, m, "GET", path+"/versions/1", "", 200), "Approved")
}
func TestRejectInvalidDocumentsAndPaths(t *testing.T) {
	_, m := fixture(t)
	for _, body := range []string{"null", "{", `{"id":"other","name":"Wrong","ver":0}`, `{"id":"brand","name":"Bad","ver":1.2}`} {
		request(t, m, "PUT", "/brands/brand", body, 400)
	}
	request(t, m, "PUT", "/brands/..%2Fother", "{}", 400)
	request(t, m, "PUT", "/settings", `{"outside":["test"]}`, 200)
	require.Contains(t, request(t, m, "GET", "", "", 200), `"outside":["test"]`)
}
func TestStudyImportResumesAndRejectsChangedSource(t *testing.T) {
	src, dst := t.TempDir(), t.TempDir()
	name := filepath.Join(src, "source.png")
	require.NoError(t, os.WriteFile(name, []byte("first"), 0600))
	for range 2 {
		var totals report
		require.NoError(t, copyStudies(src, dst, &totals))
		require.Equal(t, 1, totals.Files)
	}
	require.NoError(t, os.WriteFile(name, []byte("other"), 0600))
	require.ErrorContains(t, copyStudies(src, dst, &report{}), "checksum mismatch")
}

// Opt in to rehearsing migration against the operator's archived material.
// Only a temporary online snapshot is opened for writing.
func TestRehearseLegacyMigration(t *testing.T) {
	repo := os.Getenv("BRAND_MANAGER_REHEARSAL_ROOT")
	if repo == "" {
		t.Skip("set BRAND_MANAGER_REHEARSAL_ROOT to a checkout with archived studies")
	}
	t.Setenv("VROOLI_ROOT", repo)
	root := filepath.Join(t.TempDir(), "brand-manager")
	require.NoError(t, os.MkdirAll(root, 0700))
	dbpath := filepath.Join(root, "index.db")
	require.NoError(t, bootstrap(filepath.Join(repo, "scenarios", "brand-manager", "data", "brand-manager.db"), dbpath))
	db, err := sql.Open("sqlite", dbpath)
	require.NoError(t, err)
	defer db.Close()
	db.SetMaxOpenConns(1)
	s := &store{root: root, db: db}
	require.NoError(t, s.migrate())
	require.NoError(t, s.migrate())
	summary, err := read(filepath.Join(root, "studies.json"))
	require.NoError(t, err)
	t.Logf("Verified migration %v", summary)
	for key, table := range map[string]string{"brands": "brands", "candidates": "logo_candidates", "versions": "brand_versions"} {
		var n int
		require.NoError(t, db.QueryRow("SELECT count(*) FROM "+table).Scan(&n))
		require.Equal(t, n, number(summary[key]))
	}
	dirs, err := os.ReadDir(filepath.Join(root, "brands"))
	require.NoError(t, err)
	for _, entry := range dirs {
		data, err := approved(root, entry.Name(), 0)
		require.NoError(t, err)
		var b doc
		require.NoError(t, json.Unmarshal(data, &b))
		for _, v := range b["att"].([]any) {
			a := v.(doc)
			var path string
			require.NoError(t, db.QueryRow("SELECT file_path FROM assets WHERE id=?", strings.TrimPrefix(str(a, "src"), assetPrefix)).Scan(&path))
			original, err := os.ReadFile(path)
			require.NoError(t, err)
			archive, err := os.ReadFile(filepath.Join(root, "studies", "app-data", "assets", filepath.Base(filepath.Dir(path)), filepath.Base(path)))
			require.NoError(t, err)
			require.Equal(t, original, archive)
		}
	}
}

func TestRecoverApprovalAndDetach(t *testing.T) {
	s, m := fixture(t)
	dir := filepath.Join(s.root, "brands", "recovered")
	b := doc{"id": "recovered", "name": "Interrupted", "ver": 1, "apps": []any{"sample"}, "inApp": 1, "legacyId": "recovered"}
	require.NoError(t, normalize(b))
	require.NoError(t, save(filepath.Join(dir, "pending.json"), doc{"brand": b, "approve": true}, true))
	require.NoError(t, save(versionFile(dir, 1), b, true))
	require.NoError(t, s.migrate())
	require.Contains(t, request(t, m, "GET", "/brands/recovered", "", 200), "Interrupted")
	var count int
	readCount := func() int {
		require.NoError(t, s.db.QueryRow("SELECT count(*) FROM assignments WHERE scenario_name='sample'").Scan(&count))
		return count
	}
	require.Equal(t, 1, readCount())
	request(t, m, "PUT", "/brands/recovered", `{"id":"recovered","name":"Detached","ver":1,"apps":[]}`, 200)
	require.Zero(t, readCount())
	require.Contains(t, request(t, m, "GET", "/brands/recovered/versions/1", "", 200), "Interrupted")
}

func TestImportedAliasesAndFinishedArtwork(t *testing.T) {
	s, _ := fixture(t)
	dir := filepath.Join(s.root, "brands", "deployed")
	require.NoError(t, save(filepath.Join(dir, "directions", "original.json"), doc{"Slug": "old-name", "ID": "origin-id", "Version": 1, "MarkAssetID": "symbol", "ContainerStyleID": ""}, false))
	old := doc{"ver": 1, "id": "deployed", "st": "live", "legacyId": "origin-id", "m": doc{"src": assetPrefix + "symbol", "bg": doc{"a": "#ffffff", "b": "#ffffff", "ang": 180, "kind": "none"}, "size": .7, "x": 0, "y": 0, "rot": 0, "round": .2237, "glow": 0, "small": 0}}
	require.NoError(t, save(versionFile(dir, 1), old, true))
	require.NoError(t, project(dir, old))
	b, err := read(filepath.Join(dir, "brand.json"))
	require.NoError(t, err)
	require.NoError(t, repairImport(dir, b))
	require.Equal(t, 1, b["m"].(doc)["whole"])
	for _, alias := range []string{"old-name", "origin-id", "deployed"} {
		raw, err := approved(s.root, alias, 0)
		require.NoError(t, err)
		require.Contains(t, string(raw), `"id":"deployed"`)
		require.NotContains(t, string(raw), `"whole"`)
	}
}
