package appdata

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestValidateSQLiteWriteStatementAcceptsOnlySingleDML(t *testing.T) {
	for _, statement := range []string{
		"INSERT INTO items(name) VALUES ('x')",
		"UPDATE items SET name = 'x' WHERE id = 1;",
		"DELETE FROM items WHERE id = 1",
		"REPLACE INTO items(id, name) VALUES (1, 'x')",
		"INSERT OR REPLACE INTO items(id, name) VALUES (1, 'x')",
		"UPDATE items SET name = 'delete from x' WHERE id = 1 -- comment",
	} {
		require.NoError(t, ValidateSQLiteWriteStatement(statement), statement)
	}
	for name, statement := range map[string]string{
		"empty":         "",
		"select":        "SELECT * FROM items",
		"with":          "WITH x AS (SELECT 1) DELETE FROM items",
		"create":        "CREATE TABLE x(a)",
		"drop":          "DROP TABLE items",
		"pragma":        "PRAGMA writable_schema=ON",
		"attach":        "INSERT INTO items(name) VALUES ('x'); ATTACH '/etc/passwd' AS x",
		"multiple":      "DELETE FROM items; DELETE FROM items",
		"transaction":   "BEGIN; DELETE FROM items",
		"insert-select": "INSERT INTO items(name) SELECT name FROM other",
		"unterminated":  "DELETE FROM items WHERE name = 'x",
	} {
		t.Run(name, func(t *testing.T) {
			require.ErrorIs(t, ValidateSQLiteWriteStatement(statement), ErrInvalidWriteStatement)
		})
	}
}

func TestExecuteSQLiteWriteSnapshotAppliesTransactionVerifiesAndRollsBackOnExpectationMismatch(t *testing.T) {
	root := t.TempDir()
	path := createTestDatabase(t, root)
	zero, one := int64(0), int64(1)
	result, err := ExecuteSQLiteWriteSnapshot(context.Background(), path, "UPDATE items SET name = 'changed' WHERE id = 1", &zero)
	require.ErrorIs(t, err, ErrUnexpectedChanges)
	require.Equal(t, int64(1), result.RowsAffected)
	verify, err := QuerySQLiteSnapshot(context.Background(), path, "SELECT name FROM items WHERE id = 1", 1, 0)
	require.NoError(t, err)
	require.Equal(t, []any{"alpha"}, verify.Rows[0], "a mismatch rolls back")

	result, err = ExecuteSQLiteWriteSnapshot(context.Background(), path, "DELETE FROM items WHERE id = 2", &one)
	require.NoError(t, err)
	require.Equal(t, int64(1), result.RowsAffected)
	require.True(t, result.Verified)
	verify, err = QuerySQLiteSnapshot(context.Background(), path, "SELECT id FROM items ORDER BY id", 10, 0)
	require.NoError(t, err)
	require.Equal(t, [][]any{{int64(1)}, {int64(3)}}, verify.Rows)

	_, err = ExecuteSQLiteWriteSnapshot(context.Background(), path, "SELECT * FROM items", nil)
	require.ErrorIs(t, err, ErrInvalidWriteStatement)
	_, err = ExecuteSQLiteWriteSnapshot(context.Background(), path, "CREATE TABLE x(a)", nil)
	require.ErrorIs(t, err, ErrInvalidWriteStatement)
}

func TestCheckpointSQLiteSnapshotConsolidatesWALIntoMainFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "wal.db")
	db, err := sql.Open("sqlite", path)
	require.NoError(t, err)
	_, err = db.Exec(`PRAGMA journal_mode=WAL; CREATE TABLE items (id INTEGER PRIMARY KEY, name TEXT); INSERT INTO items(name) VALUES ('in-wal');`)
	require.NoError(t, err)
	require.NoError(t, CheckpointSQLiteSnapshot(context.Background(), path))
	require.NoError(t, db.Close())
	mainBytes, err := os.ReadFile(path)
	require.NoError(t, err)
	// Copy only the consolidated main file into a fresh root and query it.
	fresh := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(fresh, "databases"), 0o700))
	copyPath := filepath.Join(fresh, "databases", "copy.db")
	require.NoError(t, os.WriteFile(copyPath, mainBytes, 0o600))
	result, err := QuerySQLiteSnapshot(context.Background(), copyPath, "SELECT name FROM items", 10, 0)
	require.NoError(t, err)
	require.Equal(t, [][]any{{"in-wal"}}, result.Rows)
}
