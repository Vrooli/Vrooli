package replay

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/storage"
)

func TestAssetCatalogAndReaderAgreeOnPrivacy(t *testing.T) {
	root := t.TempDir()
	id := uuid.New()
	dir := filepath.Join(root, id.String())
	traces := filepath.Join(dir, "artifacts", "traces")
	require.NoError(t, os.MkdirAll(traces, 0700))
	for _, path := range []string{"result.json", "inputs.json", "artifacts/traces/unsafe.HAR", "artifacts/traces/trace #1.zip"} {
		require.NoError(t, os.WriteFile(filepath.Join(dir, path), []byte("fixture"), 0600))
	}
	catalog := NewArtifactCatalog(root)
	rows, err := catalog.List(context.Background(), id, "traces")
	require.NoError(t, err)
	require.Len(t, rows, 2)
	require.Contains(t, rows[0].StorageURL, "trace%20%231.zip")
	require.Empty(t, rows[1].StorageURL)
	for _, name := range []string{"result.json", "inputs.json", "artifacts/traces/unsafe.HAR", "artifacts/HAR/capture.json", "artifacts/har/capture", "artifacts//traces/trace #1.zip", "screenshots/../result.json", "artifacts\\traces\\unsafe.har", "raw.html"} {
		f, err := catalog.OpenAsset(id, name)
		require.Error(t, err, name)
		require.Nil(t, f)
	}
}

func TestAssetCatalogDeniesSymlinksWithinRecordings(t *testing.T) {
	root := t.TempDir()
	id := uuid.New()
	artifacts := filepath.Join(root, id.String(), "artifacts")
	require.NoError(t, os.MkdirAll(filepath.Join(artifacts, "har"), 0700))
	require.NoError(t, os.WriteFile(filepath.Join(artifacts, "har", "private.zip"), []byte("fixture"), 0600))
	if err := os.Symlink("har", filepath.Join(artifacts, "traces")); err != nil {
		t.Skipf("cannot create symlinks: %v", err)
	}
	catalog := NewArtifactCatalog(root)
	_, err := catalog.List(context.Background(), id, "traces")
	require.ErrorIs(t, err, storage.ErrInvalidAsset)
	_, err = catalog.OpenAsset(id, "artifacts/traces/private.zip")
	require.ErrorIs(t, err, storage.ErrInvalidAsset)
	require.NoError(t, os.MkdirAll(filepath.Join(artifacts, "videos"), 0700))
	require.NoError(t, os.Symlink(filepath.Join("..", "har", "private.zip"), filepath.Join(artifacts, "videos", "video.mp4")))
	rows, err := catalog.List(context.Background(), id, "videos")
	require.NoError(t, err)
	require.Empty(t, rows)
	_, err = catalog.OpenAsset(id, "artifacts/videos/video.mp4")
	require.ErrorIs(t, err, storage.ErrInvalidAsset)
}
