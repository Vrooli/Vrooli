package appdata

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func createTestDatabase(t *testing.T, root string) string {
	t.Helper()
	path := filepath.Join(root, "databases", "app.db")
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o700))
	db, err := sql.Open("sqlite", path)
	require.NoError(t, err)
	_, err = db.Exec(`CREATE TABLE items (id INTEGER PRIMARY KEY, name TEXT, payload BLOB);
INSERT INTO items(name, payload) VALUES ('alpha', X'0102'), ('beta', NULL), ('gamma', X'03');`)
	require.NoError(t, err)
	require.NoError(t, db.Close())
	return path
}

func TestQuerySQLiteRunsBoundedReadOnlyQuery(t *testing.T) {
	root := t.TempDir()
	createTestDatabase(t, root)

	result, err := QuerySQLite(context.Background(), []string{root}, "databases/app.db", "SELECT id, name, payload FROM items ORDER BY id", 50, 0)
	require.NoError(t, err)
	require.Equal(t, filepath.Join(root, "databases", "app.db"), result.Path)
	require.Equal(t, []string{"id", "name", "payload"}, result.Columns)
	require.Len(t, result.Rows, 3)
	require.Equal(t, int64(1), result.Rows[0][0])
	require.Equal(t, "alpha", result.Rows[0][1])
	require.Equal(t, "AQI=", result.Rows[0][2])
	require.Nil(t, result.Rows[1][2])
	require.False(t, result.Truncated)

	limited, err := QuerySQLite(context.Background(), []string{root}, "databases/app.db", "SELECT id FROM items ORDER BY id", 2, 0)
	require.NoError(t, err)
	require.Len(t, limited.Rows, 2)
	require.True(t, limited.Truncated)

	exact, err := QuerySQLite(context.Background(), []string{root}, "databases/app.db", "SELECT id FROM items ORDER BY id;", 3, 0)
	require.NoError(t, err)
	require.Len(t, exact.Rows, 3)
	require.False(t, exact.Truncated)

	// A keyword inside a string literal or comment is harmless, including a
	// semicolon inside a literal.
	literal, err := QuerySQLite(context.Background(), []string{root}, "databases/app.db", "SELECT 'drop /* not a comment' AS value -- delete", 1, 0)
	require.NoError(t, err)
	require.Equal(t, []any{"drop /* not a comment"}, literal.Rows[0])
	semicolon, err := QuerySQLite(context.Background(), []string{root}, "databases/app.db", "SELECT 'a;b' /* PRAGMA x */", 1, 0)
	require.NoError(t, err)
	require.Equal(t, []any{"a;b"}, semicolon.Rows[0])

	// A result bigger than max_bytes fails honestly rather than silently slicing a value.
	_, err = QuerySQLite(context.Background(), []string{root}, "databases/app.db", "SELECT name FROM items", 50, 8)
	require.ErrorIs(t, err, ErrQueryTooLarge)
}

func TestQuerySQLiteRefusesWritesDirectivesAndEscapes(t *testing.T) {
	root := t.TempDir()
	createTestDatabase(t, root)
	require.NoError(t, os.WriteFile(filepath.Join(root, "not.db"), []byte("plain"), 0o600))

	for name, query := range map[string]string{
		"empty":            "",
		"insert":           "INSERT INTO items(name) VALUES ('x')",
		"update":           "UPDATE items SET name='x'",
		"delete":           "DELETE FROM items",
		"pragma":           "PRAGMA table_info(items)",
		"attach":           "SELECT * FROM sqlite_master; ATTACH '/etc/passwd' AS x",
		"second statement": "SELECT 1; SELECT 2",
		"with delete":      "WITH x AS (SELECT 1) DELETE FROM items",
		"unterminated":     "SELECT 'abc",
	} {
		t.Run(name, func(t *testing.T) {
			_, err := QuerySQLite(context.Background(), []string{root}, "databases/app.db", query, 10, 0)
			require.ErrorIs(t, err, ErrInvalidQuery)
		})
	}
	_, err := QuerySQLite(context.Background(), []string{root}, "databases/app.db", "SELECT * FROM missing_table", 10, 0)
	require.Error(t, err)

	_, err = QuerySQLite(context.Background(), []string{root}, "not.db", "SELECT 1", 10, 0)
	require.ErrorIs(t, err, ErrNotSQLite)
	_, err = QuerySQLite(context.Background(), []string{root}, "../app.db", "SELECT 1", 10, 0)
	require.ErrorIs(t, err, ErrInvalidPath)
	_, err = QuerySQLite(context.Background(), []string{root}, "databases", "SELECT 1", 10, 0)
	require.ErrorIs(t, err, ErrNotRegular)
	_, err = QuerySQLite(context.Background(), []string{root}, "databases/app.db", "SELECT 1", MaxQueryRows+1, 0)
	require.Error(t, err)
	_, err = QuerySQLite(context.Background(), []string{root}, "databases/app.db", "SELECT 1", 1, MaxQueryBytes+1)
	require.Error(t, err)
}

func TestQuerySQLiteSnapshotQueriesCallerOwnedTemporaryCopy(t *testing.T) {
	root := t.TempDir()
	path := createTestDatabase(t, root)
	result, err := QuerySQLiteSnapshot(context.Background(), path, "SELECT name FROM items ORDER BY id", 2, 0)
	require.NoError(t, err)
	require.Equal(t, []string{"name"}, result.Columns)
	require.Equal(t, [][]any{{"alpha"}, {"beta"}}, result.Rows)
	require.True(t, result.Truncated)

	_, err = QuerySQLiteSnapshot(context.Background(), "relative.db", "SELECT 1", 0, 0)
	require.ErrorIs(t, err, ErrInvalidPath)
	_, err = QuerySQLiteSnapshot(context.Background(), filepath.Dir(path), "SELECT 1", 0, 0)
	require.ErrorIs(t, err, ErrNotRegular)
	notSQLite := filepath.Join(root, "plain.txt")
	require.NoError(t, os.WriteFile(notSQLite, []byte("plain"), 0o600))
	_, err = QuerySQLiteSnapshot(context.Background(), notSQLite, "SELECT 1", 0, 0)
	require.ErrorIs(t, err, ErrNotSQLite)
	_, err = QuerySQLiteSnapshot(context.Background(), path, "DELETE FROM items", 0, 0)
	require.ErrorIs(t, err, ErrInvalidQuery)
	require.NoError(t, ValidateSQLiteQuery("SELECT 1"))
	require.ErrorIs(t, ValidateSQLiteQuery("PRAGMA table_info(items)"), ErrInvalidQuery)
}
