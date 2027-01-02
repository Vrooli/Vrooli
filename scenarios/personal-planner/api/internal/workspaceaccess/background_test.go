package workspaceaccess

import (
	"context"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/storage"

	_ "modernc.org/sqlite"
)

func TestBackgroundWriterUsesExistingPrivatePartitionAndKeepsProjectionReadOnly(t *testing.T) {
	ctx := t.Context()
	root := filepath.Join(t.TempDir(), "private")
	store, err := NewStore(root, nil, func(*database.RoutedDB) http.Handler { return http.NotFoundHandler() },
		http.NotFoundHandler(), log.New(io.Discard, "", 0))
	require.NoError(t, err)
	t.Cleanup(func() { _ = store.Close() })
	key := PartitionKey("bound", "", "fixture")
	other := PartitionKey("bound", "", "other")

	require.NoError(t, seedBackgroundWorkspace(ctx, root, key))
	require.NoError(t, seedBackgroundWorkspace(ctx, root, other))
	write := func(db *database.RoutedDB) error {
		_, err := db.ExecContext(ctx, `INSERT INTO fixture VALUES (1)`)
		return err
	}
	require.ErrorIs(t, store.WithBackgroundWorkspace(ctx, PartitionKey("bound", "", "missing"), write), ErrWorkspaceMissing)
	require.ErrorIs(t, store.WithBackgroundWorkspace(database.WithTestMode(ctx), key, write), ErrWorkspaceMissing)
	require.Error(t, store.WithExistingWorkspace(ctx, key, write), "viewer handles stay read-only")
	require.NoError(t, store.WithBackgroundWorkspace(ctx, key, write))
	for owner, expected := range map[string]int{key: 1, other: 0} {
		require.NoError(t, store.WithExistingWorkspace(ctx, owner, func(db *database.RoutedDB) error {
			var count int
			err := db.QueryRowContext(ctx, `SELECT count(*) FROM fixture`).Scan(&count)
			require.Equal(t, expected, count)
			return err
		}))
	}
}

func TestStoreUsesLiteralWorkspaceDirectory(t *testing.T) {
	parent := t.TempDir()
	root := filepath.Join(parent, "workspace%20files")
	other := filepath.Join(parent, "workspace files")
	require.NoError(t, os.Mkdir(other, 0700))
	store, err := NewStore(root, nil, func(*database.RoutedDB) http.Handler { return http.NotFoundHandler() },
		http.NotFoundHandler(), log.New(io.Discard, "", 0))
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, store.Close()) })
	key := PartitionKey("bound", "", "fixture")
	item, err := store.acquire(t.Context(), key, true, true)
	require.NoError(t, err)
	_, err = item.db.ExecContext(t.Context(), `CREATE TABLE fixture (id INTEGER PRIMARY KEY)`)
	require.NoError(t, err)
	_, err = item.db.ExecContext(t.Context(), `INSERT INTO fixture VALUES (7)`)
	require.NoError(t, err)
	store.release(item)

	require.FileExists(t, filepath.Join(root, key+".db"))
	require.NoFileExists(t, filepath.Join(other, key+".db"))
	require.NoError(t, store.WithExistingWorkspace(t.Context(), key, func(db *database.RoutedDB) error {
		var id int
		err := db.QueryRowContext(t.Context(), `SELECT id FROM fixture`).Scan(&id)
		require.Equal(t, 7, id)
		return err
	}))
}

func seedBackgroundWorkspace(ctx context.Context, root, key string) error {
	dsn, err := storage.SQLiteDSNAt(filepath.Join(root, key+".db"), storage.SQLiteTuning{})
	if err != nil {
		return err
	}
	db, err := database.Open(ctx, database.Config{Driver: database.DriverSQLite, DSN: dsn})
	if err != nil {
		return err
	}
	defer db.Close()
	_, err = db.ExecContext(ctx, `CREATE TABLE fixture (id INTEGER PRIMARY KEY)`)
	return err
}
