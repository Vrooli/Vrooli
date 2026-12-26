package routedblob

import (
	"bytes"
	"context"
	"io"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/filerouting"
	"github.com/vrooli/api-core/storage"
)

func TestStoreUsesLeasedDataRootAndRecordsWrites(t *testing.T) {
	primary := storage.Paths{DataDir: t.TempDir()}
	testRoot := storage.Paths{DataDir: filepath.Join(t.TempDir(), "isolated")}
	roots := filerouting.New(primary)
	require.NoError(t, roots.InstallTestRoots(testRoot, "lease-a", time.Minute))
	store := New(roots, "artwork")
	ctx := database.WithTestMode(context.Background())

	require.NoError(t, store.Put(ctx, "sha256/example", bytes.NewReader([]byte("image")), "image/webp"))
	reader, mime, err := store.Get(ctx, "sha256/example")
	require.NoError(t, err)
	got, err := io.ReadAll(reader)
	require.NoError(t, err)
	require.NoError(t, reader.Close())
	require.Equal(t, []byte("image"), got)
	require.Equal(t, "image/webp", mime)
	require.FileExists(t, filepath.Join(testRoot.DataDir, "artwork", "sha256", "example"))
	require.NoFileExists(t, filepath.Join(primary.DataDir, "artwork", "sha256", "example"))
	stats := roots.LeaseStats()
	require.EqualValues(t, 1, stats.TestRootWrites)
	require.Zero(t, stats.PrimaryWritesDuringTestMode)
}

func TestStoreFailsClosedWithoutLeasedRoots(t *testing.T) {
	store := New(filerouting.New(storage.Paths{DataDir: t.TempDir()}), "recipe-imports")
	err := store.Put(database.WithTestMode(context.Background()), "sha256/image", bytes.NewReader([]byte("image")), "application/octet-stream")
	require.ErrorContains(t, err, "active leased root")
}
