package control

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/gorilla/mux"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/appstorage"
	internal "github.com/vrooli/vrooli/scenarios/device-control/api/internal/control"
	strategyregistry "github.com/vrooli/vrooli/scenarios/device-control/api/strategy/registry"
)

func appStorageTestRouter(t *testing.T) *mux.Router {
	t.Helper()
	router := mux.NewRouter()
	Module(internal.New(strategyregistry.New())).Mount(router)
	return router
}

func TestAppStorageCatalogReportsEmbeddedOverlayAndLiveReload(t *testing.T) {
	overlay := filepath.Join(t.TempDir(), "overlay.json")
	t.Setenv("DEVICE_CONTROL_APP_STORAGE_CATALOG", overlay)
	writeOverlay := func(body string) {
		t.Helper()
		require.NoError(t, os.WriteFile(overlay, []byte(body), 0o600))
		info, err := os.Stat(overlay)
		require.NoError(t, err)
		future := info.ModTime().Add(2 * time.Second)
		require.NoError(t, os.Chtimes(overlay, future, future))
	}
	writeOverlay(`{"version":1,"applications":[{"id":"acme","names":["Acme"],"directories":{"linux":["~/acme"]}}]}`)
	router := appStorageTestRouter(t)

	get := func() (*httptest.ResponseRecorder, appstorage.Snapshot) {
		response := httptest.NewRecorder()
		router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/v1/app-storage/catalog", nil))
		var snapshot appstorage.Snapshot
		if response.Code == http.StatusOK {
			require.NoError(t, json.Unmarshal(response.Body.Bytes(), &snapshot))
		}
		return response, snapshot
	}

	response, snapshot := get()
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	require.Equal(t, appstorage.SourceOverlay, snapshot.Source)
	require.Equal(t, overlay, snapshot.OverlayPath)
	require.Equal(t, uint64(1), snapshot.Generation)
	found := false
	for _, app := range snapshot.Catalog.Applications {
		if app.ID == "acme" {
			found = true
			require.Equal(t, []string{"~/acme"}, app.Directories["linux"])
		}
	}
	require.True(t, found, "overlay entry is merged into the queryable catalog")
	require.GreaterOrEqual(t, len(snapshot.Catalog.Applications), len(appstorage.CatalogApplications())+1)

	writeOverlay(`{"version":1,"applications":[{"id":"acme","names":["Acme"],"directories":{"linux":["~/acme-v2"]}}]}`)
	response, snapshot = get()
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	require.Equal(t, uint64(2), snapshot.Generation, "a changed overlay reloads without restarting the API")
	for _, app := range snapshot.Catalog.Applications {
		if app.ID == "acme" {
			require.Equal(t, []string{"~/acme-v2"}, app.Directories["linux"])
		}
	}

	writeOverlay(`{"version":1,"applications":[{"id":"bad","names":["Bad"],"directories":{"linux":["../escape"]}}]}`)
	response, _ = get()
	require.Equal(t, http.StatusConflict, response.Code)
	var failure map[string]any
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &failure))
	require.Equal(t, "app_storage_catalog_invalid", failure["code"])
	require.Equal(t, float64(2), failure["generation"])

	writeOverlay(`{"version":1,"applications":[{"id":"acme","names":["Acme"],"directories":{"linux":["~/acme-v3"]}}]}`)
	response, snapshot = get()
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	require.Equal(t, uint64(3), snapshot.Generation)
}

func TestAppStorageCatalogDefaultsToEmbeddedWhenOverlayUnset(t *testing.T) {
	t.Setenv("DEVICE_CONTROL_APP_STORAGE_CATALOG", "")
	router := appStorageTestRouter(t)
	response := httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/v1/app-storage/catalog", nil))
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	var snapshot appstorage.Snapshot
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &snapshot))
	require.Equal(t, appstorage.SourceEmbedded, snapshot.Source)
	require.Equal(t, uint64(1), snapshot.Generation)
	require.Empty(t, snapshot.OverlayPath)
	require.Len(t, snapshot.Catalog.Applications, len(appstorage.CatalogApplications()))
}

func TestAppStorageCatalogFailsClosedOnInvalidStartupOverlay(t *testing.T) {
	overlay := filepath.Join(t.TempDir(), "bad.json")
	require.NoError(t, os.WriteFile(overlay, []byte(`{"version":1,"applications":[{"id":"bad","names":["Bad"],"directories":{"linux":["../escape"]}}]}`), 0o600))
	t.Setenv("DEVICE_CONTROL_APP_STORAGE_CATALOG", overlay)
	response := httptest.NewRecorder()
	appStorageTestRouter(t).ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/v1/app-storage/catalog", nil))
	require.Equal(t, http.StatusConflict, response.Code)
	require.Contains(t, response.Body.String(), "app_storage_catalog_invalid")
}
