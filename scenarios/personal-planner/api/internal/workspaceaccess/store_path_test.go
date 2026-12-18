package workspaceaccess

import (
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/database"
)

func TestPartitionFilenameUsesCanonicalSHA256Format(t *testing.T) {
	store, err := NewStore(filepath.Join(t.TempDir(), "private"), nil,
		func(*database.RoutedDB) http.Handler { return http.NotFoundHandler() }, http.NotFoundHandler(), log.New(io.Discard, "", 0))
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, store.Close()) })
	key := PartitionKey("bound", "", "fixture")
	for _, invalid := range []string{"", strings.ToUpper(key), key + "0", strings.Repeat("z", 64)} {
		_, err := store.acquire(t.Context(), invalid, true, true)
		require.ErrorIs(t, err, ErrWorkspaceMissing)
	}
	item, err := store.acquire(t.Context(), key, true, true)
	require.NoError(t, err)
	store.release(item)
	keys, err := store.ExistingKeys()
	require.NoError(t, err)
	require.Equal(t, []string{key}, keys)
}

func TestWorkspacePathRequiresRegularDatabaseAndSidecars(t *testing.T) {
	root := filepath.Join(t.TempDir(), "private")
	store, err := NewStore(root, nil,
		func(*database.RoutedDB) http.Handler { return http.NotFoundHandler() }, http.NotFoundHandler(), log.New(io.Discard, "", 0))
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, store.Close()) })
	key := PartitionKey("bound", "", "fixture")
	name := key + ".db"
	path := filepath.Join(root, name)
	target := filepath.Join(t.TempDir(), "fixture")
	require.NoError(t, os.WriteFile(target, []byte("fixture"), 0600))
	require.NoError(t, os.Symlink(target, path))

	require.ErrorContains(t, store.checkDatabaseFiles(name, true), "database is not a regular file")
	keys, err := store.ExistingKeys()
	require.NoError(t, err)
	require.Empty(t, keys)
	require.NoError(t, os.Remove(path))

	for _, suffix := range []string{"-wal", "-shm", "-journal"} {
		sidecar := path + suffix
		require.NoError(t, os.WriteFile(sidecar, []byte("fixture"), 0600))
		require.ErrorContains(t, store.checkDatabaseFiles(name, true), "invalid SQLite sidecar")
		require.NoError(t, os.Remove(sidecar))
	}

	require.NoError(t, seedBackgroundWorkspace(t.Context(), root, key))
	for _, suffix := range []string{"-wal", "-shm", "-journal"} {
		sidecar := path + suffix
		require.NoError(t, os.Symlink(target, sidecar))
		require.ErrorContains(t, store.checkDatabaseFiles(name, false), "invalid SQLite sidecar")
		require.NoError(t, os.Remove(sidecar))
	}
}

func TestWorkspaceStoreRefusesDirectoryReplacement(t *testing.T) {
	parent := t.TempDir()
	root := filepath.Join(parent, "private")
	store, err := NewStore(root, nil,
		func(*database.RoutedDB) http.Handler { return http.NotFoundHandler() }, http.NotFoundHandler(), log.New(io.Discard, "", 0))
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, store.Close()) })
	key := PartitionKey("bound", "", "fixture")
	item, err := store.acquire(t.Context(), key, true, true)
	require.NoError(t, err)
	store.release(item)

	if err := os.Rename(root, filepath.Join(parent, "moved")); err != nil {
		t.Skipf("cannot move an open directory: %v", err)
	}
	require.NoError(t, os.Mkdir(root, 0700))
	_, err = store.acquire(t.Context(), key, true, true)
	require.ErrorContains(t, err, "workspace directory changed")
	_, err = store.ExistingKeys()
	require.ErrorContains(t, err, "workspace directory changed")
	require.NoFileExists(t, filepath.Join(root, key+".db"))
}
