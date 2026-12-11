package workspaces_test

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/gorilla/mux"
	"github.com/stretchr/testify/require"
	dbtest "github.com/vrooli/api-core/databasetest"
	"react-component-library/handlers/workspaces"
	domain "react-component-library/internal/workspaces"
)

func TestDeviceStudioNativeArchiveOwnerAPIStoresAndRetrievesExactPackage(t *testing.T) {
	sqlDB := dbtest.NewSQLite(t)
	ctx := context.Background()
	require.NoError(t, domain.Migrate(ctx, sqlDB))
	repository := domain.NewSQLiteRepository(sqlDB)
	archives := domain.NewDeviceStudioShotArchiveStore(sqlDB)
	module := workspaces.ModuleFromRepositoryWithNativeArchives(repository, archives, log.New(io.Discard, "", 0))
	mux := mux.NewRouter()
	module.Mount(mux)
	server := httptest.NewServer(mux)
	defer server.Close()

	packageBytes := zipDeviceStudioPackage(t)
	request, err := http.NewRequest(http.MethodPost, server.URL+"/api/device-studio-shot-archives", bytes.NewReader(packageBytes))
	require.NoError(t, err)
	request.Header.Set("Content-Type", "application/zip")
	response, err := server.Client().Do(request)
	require.NoError(t, err)
	defer response.Body.Close()
	require.Equal(t, http.StatusCreated, response.StatusCode)
	var created domain.DeviceStudioShotArchive
	require.NoError(t, json.NewDecoder(response.Body).Decode(&created))
	require.Equal(t, "device-studio", created.Owner)
	require.Equal(t, "551bd66f-3075-432b-a670-7de38968ab9f", created.SourceShotID)
	require.Equal(t, "UNKNOWN", created.Media[0].RightsStatus)

	retry, err := http.NewRequest(http.MethodPost, server.URL+"/api/device-studio-shot-archives", bytes.NewReader(packageBytes))
	require.NoError(t, err)
	retry.Header.Set("Content-Type", "application/zip")
	retryResponse, err := server.Client().Do(retry)
	require.NoError(t, err)
	defer retryResponse.Body.Close()
	require.Equal(t, http.StatusOK, retryResponse.StatusCode)
	var duplicate domain.DeviceStudioShotArchive
	require.NoError(t, json.NewDecoder(retryResponse.Body).Decode(&duplicate))
	require.Equal(t, created.ID, duplicate.ID)

	get, err := server.Client().Get(server.URL + "/api/device-studio-shot-archives/" + created.ID)
	require.NoError(t, err)
	defer get.Body.Close()
	require.Equal(t, http.StatusOK, get.StatusCode)
	var metadata domain.DeviceStudioShotArchive
	require.NoError(t, json.NewDecoder(get.Body).Decode(&metadata))
	require.Equal(t, created.PackageSHA256, metadata.PackageSHA256)
	require.Equal(t, "UNKNOWN", metadata.Media[0].RightsStatus)

	bundleResponse, err := server.Client().Get(server.URL + "/api/device-studio-shot-archives/" + created.ID + "/bundle")
	require.NoError(t, err)
	defer bundleResponse.Body.Close()
	require.Equal(t, http.StatusOK, bundleResponse.StatusCode)
	bundleBytes, err := io.ReadAll(bundleResponse.Body)
	require.NoError(t, err)
	require.Equal(t, packageBytes, bundleBytes)
	require.Equal(t, created.BundleSHA256, bundleResponse.Header.Get("X-Content-SHA256"))
	conditionalRequest, err := http.NewRequest(http.MethodGet, server.URL+"/api/device-studio-shot-archives/"+created.ID+"/bundle", nil)
	require.NoError(t, err)
	conditionalRequest.Header.Set("If-None-Match", `"`+created.BundleSHA256+`"`)
	conditionalResponse, err := server.Client().Do(conditionalRequest)
	require.NoError(t, err)
	defer conditionalResponse.Body.Close()
	require.Equal(t, http.StatusNotModified, conditionalResponse.StatusCode)
	conditionalBody, err := io.ReadAll(conditionalResponse.Body)
	require.NoError(t, err)
	require.Empty(t, conditionalBody)
	var workspaceCount int
	require.NoError(t, sqlDB.QueryRowContext(ctx, `SELECT COUNT(*) FROM workspaces`).Scan(&workspaceCount))
	require.Zero(t, workspaceCount, "a native package archive is separate from workspace/page aggregates")
}

func TestDeviceStudioNativeArchiveAPIFailsMalformedPackageBeforePersistence(t *testing.T) {
	sqlDB := dbtest.NewSQLite(t)
	require.NoError(t, domain.Migrate(context.Background(), sqlDB))
	module := workspaces.ModuleFromRepositoryWithNativeArchives(domain.NewSQLiteRepository(sqlDB), domain.NewDeviceStudioShotArchiveStore(sqlDB), log.New(io.Discard, "", 0))
	mux := mux.NewRouter()
	module.Mount(mux)
	server := httptest.NewServer(mux)
	defer server.Close()
	request, err := http.NewRequest(http.MethodPost, server.URL+"/api/device-studio-shot-archives", bytes.NewBufferString("not a ZIP"))
	require.NoError(t, err)
	request.Header.Set("Content-Type", "application/zip")
	response, err := server.Client().Do(request)
	require.NoError(t, err)
	defer response.Body.Close()
	require.Equal(t, http.StatusBadRequest, response.StatusCode)
	var archives int
	require.NoError(t, sqlDB.QueryRowContext(context.Background(), `SELECT COUNT(*) FROM device_studio_shot_archives`).Scan(&archives))
	require.Zero(t, archives)
}

func zipDeviceStudioPackage(t *testing.T) []byte {
	t.Helper()
	root := filepath.Join("testdata", "device-studio-shot-package")
	var buffer bytes.Buffer
	writer := zip.NewWriter(&buffer)
	_, err := writer.Create("media/")
	require.NoError(t, err)
	for _, name := range []string{"package.json", "shot.json", "design_packet.json", "media/68d490df11699ec4a1585fb897100cab85d875b3669a16142854e773bb79caba"} {
		data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(name)))
		require.NoError(t, err)
		entry, err := writer.Create(name)
		require.NoError(t, err)
		_, err = entry.Write(data)
		require.NoError(t, err)
	}
	require.NoError(t, writer.Close())
	return buffer.Bytes()
}
