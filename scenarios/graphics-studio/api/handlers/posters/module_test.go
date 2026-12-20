package posters

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/gorilla/mux"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/filerouting"
	"github.com/vrooli/api-core/storage"
)

func TestPosterLibraryReadSurface(t *testing.T) {
	dataDir := t.TempDir()
	libDir := filepath.Join(dataDir, "posters")
	png := []byte("\x89PNG\r\n\x1a\nfake-test-poster-bytes")
	sum := sha256.Sum256(png)
	digest := hex.EncodeToString(sum[:])
	require.NoError(t, os.MkdirAll(filepath.Join(libDir, "objects", digest[:2]), 0700))
	require.NoError(t, os.WriteFile(filepath.Join(libDir, "objects", digest[:2], digest), png, 0600))
	require.NoError(t, os.MkdirAll(filepath.Join(libDir, "versions"), 0700))
	version := map[string]any{
		"id": "demo-poster-v1", "work_id": "demo-poster", "title": "Demo Poster",
		"files": map[string]any{"png": map[string]any{"object": digest, "mime_type": "image/png"}},
	}
	rawVersion, _ := json.Marshal(version)
	require.NoError(t, os.WriteFile(filepath.Join(libDir, "versions", "demo-poster-v1.json"), rawVersion, 0600))
	catalog := []byte(`{"schema":"vrooli.poster-library.catalog/v1","works":[],"versions":[{"id":"demo-poster-v1"}],"showcases":[]}`)
	require.NoError(t, os.WriteFile(filepath.Join(libDir, "catalog.json"), catalog, 0600))

	router := mux.NewRouter()
	Module(filerouting.New(storage.Paths{DataDir: dataDir})).Mount(router)

	res := httptest.NewRecorder()
	router.ServeHTTP(res, httptest.NewRequest(http.MethodGet, "/api/v1/posters", nil))
	require.Equal(t, http.StatusOK, res.Code)
	require.Contains(t, res.Body.String(), "demo-poster-v1")

	res = httptest.NewRecorder()
	router.ServeHTTP(res, httptest.NewRequest(http.MethodGet, "/api/v1/posters/versions/demo-poster-v1", nil))
	require.Equal(t, http.StatusOK, res.Code)
	require.Contains(t, res.Body.String(), "Demo Poster")

	res = httptest.NewRecorder()
	router.ServeHTTP(res, httptest.NewRequest(http.MethodGet, "/api/v1/posters/versions/demo-poster-v1/asset", nil))
	require.Equal(t, http.StatusOK, res.Code)
	require.Equal(t, "image/png", res.Header().Get("Content-Type"))
	require.Equal(t, png, res.Body.Bytes())

	res = httptest.NewRecorder()
	router.ServeHTTP(res, httptest.NewRequest(http.MethodGet, "/api/v1/posters/versions/bad!id/asset", nil))
	require.Equal(t, http.StatusNotFound, res.Code)

	res = httptest.NewRecorder()
	router.ServeHTTP(res, httptest.NewRequest(http.MethodGet, "/api/v1/posters/versions/missing/asset", nil))
	require.Equal(t, http.StatusNotFound, res.Code)
}
