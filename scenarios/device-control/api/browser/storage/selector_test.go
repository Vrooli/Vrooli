package storage

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestStorageSelection(t *testing.T) {
	setMinIOEnvironment(t, "", "", "", "", "", "")
	for _, mode := range []string{"", "local"} {
		t.Setenv(selector, mode)
		path := filepath.Join(t.TempDir(), "selected")
		got, err := NewScreenshotStorage(nil, path)
		require.NoError(t, err)
		require.IsType(t, &FileStorage{}, got)
		require.DirExists(t, path)
	}
	for _, mode := range []string{"minio", "minio-only", "unknown"} {
		t.Setenv(selector, mode)
		path := filepath.Join(t.TempDir(), "unexpected")
		got, err := NewScreenshotStorage(nil, path)
		require.Error(t, err)
		require.Nil(t, got)
		require.NoDirExists(t, path)
		if mode == "minio" {
			require.ErrorContains(t, err, "MINIO_ENDPOINT")
		} else {
			require.ErrorContains(t, err, selector)
		}
	}
}

func TestStorageSelectionRefusesDeniedBucket(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte("<Error><Code>AccessDenied</Code></Error>"))
	}))
	defer server.Close()
	setMinIOEnvironment(t, server.URL, "", "", "fixture", "fixture-only", "fixture")
	t.Setenv(selector, "minio")
	root := filepath.Join(t.TempDir(), "unselected")
	store, err := NewScreenshotStorage(nil, root)
	require.Error(t, err)
	require.Nil(t, store)
	require.NoDirExists(t, root)
}
