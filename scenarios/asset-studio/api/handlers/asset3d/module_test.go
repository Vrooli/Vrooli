package asset3d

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

func TestAsset3DLibraryReadSurface(t *testing.T) {
	dataDir := t.TempDir()
	libDir := filepath.Join(dataDir, "asset-3d-library")
	glb := []byte("glTF-test-bytes")
	sum := sha256.Sum256(glb)
	digest := hex.EncodeToString(sum[:])
	require.NoError(t, os.MkdirAll(filepath.Join(libDir, "objects", digest[:2]), 0700))
	require.NoError(t, os.WriteFile(filepath.Join(libDir, "objects", digest[:2], digest), glb, 0600))
	require.NoError(t, os.MkdirAll(filepath.Join(libDir, "assets"), 0700))
	asset := map[string]any{
		"id": "demo-model", "title": "Demo Model",
		"files": map[string]any{"mesh/model.glb": map[string]any{"object": digest, "sha256": digest, "bytes": len(glb)}},
	}
	raw, _ := json.Marshal(asset)
	require.NoError(t, os.WriteFile(filepath.Join(libDir, "assets", "demo-model.json"), raw, 0600))
	require.NoError(t, os.WriteFile(filepath.Join(libDir, "catalog.json"), []byte(`{"schema":"vrooli.asset-3d-library.catalog/v1","assets":[{"id":"demo-model"}]}`), 0600))

	router := mux.NewRouter()
	Module(filerouting.New(storage.Paths{DataDir: dataDir})).Mount(router)

	res := httptest.NewRecorder()
	router.ServeHTTP(res, httptest.NewRequest(http.MethodGet, "/api/v1/asset-3d", nil))
	require.Equal(t, http.StatusOK, res.Code)
	require.Contains(t, res.Body.String(), "demo-model")

	res = httptest.NewRecorder()
	router.ServeHTTP(res, httptest.NewRequest(http.MethodGet, "/api/v1/asset-3d/assets/demo-model", nil))
	require.Equal(t, http.StatusOK, res.Code)
	require.Contains(t, res.Body.String(), "Demo Model")

	res = httptest.NewRecorder()
	router.ServeHTTP(res, httptest.NewRequest(http.MethodGet, "/api/v1/asset-3d/assets/demo-model/file/mesh/model.glb", nil))
	require.Equal(t, http.StatusOK, res.Code)
	require.Equal(t, glb, res.Body.Bytes())

	res = httptest.NewRecorder()
	router.ServeHTTP(res, httptest.NewRequest(http.MethodGet, "/api/v1/asset-3d/assets/demo-model/file/not-in-manifest.glb", nil))
	require.Equal(t, http.StatusNotFound, res.Code)
}
