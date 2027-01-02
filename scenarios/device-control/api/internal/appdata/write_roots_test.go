package appdata

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func writeSQLiteFixture(t *testing.T, path string) {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	require.NoError(t, err)
	_, err = db.Exec(`CREATE TABLE items (id INTEGER PRIMARY KEY, name TEXT); INSERT INTO items(name) VALUES ('alpha'), ('beta');`)
	require.NoError(t, err)
	require.NoError(t, db.Close())
}

func TestValidateSQLiteMigrationStatementsAllowsSchemaAndDMLOnly(t *testing.T) {
	require.NoError(t, ValidateSQLiteMigrationStatements([]string{
		"CREATE TABLE IF NOT EXISTS notes (id INTEGER PRIMARY KEY, body TEXT)",
		"ALTER TABLE notes ADD COLUMN created_at TEXT",
		"INSERT INTO notes (id, body) VALUES (1, 'hello')",
		"UPDATE notes SET body = 'updated' WHERE id = 1",
		"CREATE INDEX IF NOT EXISTS notes_body ON notes(body)",
		"DROP TABLE IF EXISTS legacy",
	}))
	for name, list := range map[string][]string{
		"empty":            nil,
		"single select":    {"SELECT * FROM notes"},
		"select as schema": {"CREATE TABLE copy AS SELECT * FROM notes"},
		"pragma":           {"PRAGMA journal_mode=DELETE"},
		"attach":           {"ATTACH '/etc/passwd' AS x"},
		"multiple in one":  {"INSERT INTO notes(body) VALUES ('a'); DROP TABLE notes"},
		"transaction":      {"BEGIN", "INSERT INTO notes(body) VALUES ('a')"},
		"vacuum":           {"VACUUM"},
		"trigger":          {"CREATE TRIGGER t AFTER INSERT ON notes BEGIN UPDATE notes SET body='x'; END"},
	} {
		t.Run(name, func(t *testing.T) {
			require.ErrorIs(t, ValidateSQLiteMigrationStatements(list), ErrInvalidWriteStatement)
		})
	}
	require.ErrorIs(t, WriteSpec{Statement: "DELETE FROM notes", Statements: []string{"DELETE FROM notes"}}.Validate(), ErrInvalidWriteStatement)
	require.ErrorIs(t, WriteSpec{Statements: []string{"DELETE FROM notes"}, ExpectedChanges: new(int64)}.Validate(), ErrInvalidWriteStatement)
}

func TestWriteSQLiteConfinesPathBacksUpAndAppliesLiveTransaction(t *testing.T) {
	root := t.TempDir()
	dbPath := filepath.Join(root, "databases", "app.db")
	require.NoError(t, os.MkdirAll(filepath.Dir(dbPath), 0o700))
	writeSQLiteFixture(t, dbPath)

	one := int64(1)
	outcome, err := WriteSQLite(context.Background(), []string{root}, "databases/app.db", WriteSpec{
		Statement: "UPDATE items SET name = 'written' WHERE id = 1", ExpectedChanges: &one,
	})
	require.NoError(t, err)
	require.True(t, outcome.Verified)
	require.Equal(t, int64(1), outcome.RowsAffected)
	require.Equal(t, dbPath, outcome.Path)
	require.FileExists(t, outcome.BackupPath)
	require.Contains(t, filepath.Base(outcome.BackupPath), ".dc-backup-")
	require.Greater(t, outcome.BytesWritten, uint64(0))
	require.Greater(t, outcome.SnapshotBytes, uint64(0))

	require.Equal(t, WriteAuthorityOnDevice, outcome.WriteAuthority)
	backupDigest, err := DigestFile(outcome.BackupPath, DefaultSQLiteSnapshotBytes)
	require.NoError(t, err)
	require.Equal(t, backupDigest.SizeBytes, outcome.BackupBytes)
	require.Equal(t, backupDigest.SizeBytes, outcome.SnapshotBytes)
	require.Equal(t, backupDigest.SHA256, outcome.BackupSHA256)
	require.Equal(t, backupDigest.SHA256, outcome.SnapshotSHA256)
	require.Equal(t, backupDigest.Chunks, outcome.SnapshotChunks)
	backupQuery, err := QuerySQLiteSnapshot(context.Background(), outcome.BackupPath, "SELECT name FROM items ORDER BY id", 10, 0)
	require.NoError(t, err)
	require.Equal(t, [][]any{{"alpha"}, {"beta"}}, backupQuery.Rows, "backup retains the complete pre-write database")
	query, err := QuerySQLite(context.Background(), []string{root}, "databases/app.db", "SELECT name FROM items ORDER BY id", 10, 0)
	require.NoError(t, err)
	require.Equal(t, [][]any{{"written"}, {"beta"}}, query.Rows)

	// A migration runs all statements atomically in one transaction.
	outcome, err = WriteSQLite(context.Background(), []string{root}, "databases/app.db", WriteSpec{Statements: []string{
		"CREATE TABLE audit (id INTEGER PRIMARY KEY, note TEXT)",
		"INSERT INTO audit (note) VALUES ('migrated')",
		"UPDATE items SET name = 'again' WHERE id = 2",
	}})
	require.NoError(t, err)
	require.True(t, outcome.Verified)
	require.Equal(t, int64(2), outcome.RowsAffected)
	query, err = QuerySQLite(context.Background(), []string{root}, "databases/app.db", "SELECT note FROM audit", 10, 0)
	require.NoError(t, err)
	require.Equal(t, [][]any{{"migrated"}}, query.Rows)
	query, err = QuerySQLite(context.Background(), []string{root}, "databases/app.db", "SELECT name FROM items ORDER BY id", 10, 0)
	require.NoError(t, err)
	require.Equal(t, [][]any{{"written"}, {"again"}}, query.Rows)

	// A failing migration rolls back entirely, leaves the live DB untouched and
	// does not retain a new backup.
	backupsBefore, err := filepath.Glob(dbPath + appDataBackupMarker + "*")
	require.NoError(t, err)
	before, err := os.ReadFile(dbPath)
	require.NoError(t, err)
	_, err = WriteSQLite(context.Background(), []string{root}, "databases/app.db", WriteSpec{Statements: []string{
		"UPDATE items SET name = 'never' WHERE id = 1",
		"CREATE TABLE broken (id INTEGER PRIMARY KEY, id INTEGER)",
	}})
	require.Error(t, err)
	backupsAfter, err := filepath.Glob(dbPath + appDataBackupMarker + "*")
	require.NoError(t, err)
	require.Len(t, backupsAfter, len(backupsBefore), "failed write must remove its temporary pre-write backup")
	after, err := os.ReadFile(dbPath)
	require.NoError(t, err)
	require.Equal(t, before, after, "failed migration leaves the live database untouched")
	entries, err := os.ReadDir(filepath.Dir(dbPath))
	require.NoError(t, err)
	for _, entry := range entries {
		require.NotContains(t, entry.Name(), ".dc-new-")
		require.NotContains(t, entry.Name(), ".dc-old-")
	}

	// Expectation mismatch rolls back without replacing the live database.
	mismatch := int64(7)
	before, err = os.ReadFile(dbPath)
	require.NoError(t, err)
	_, err = WriteSQLite(context.Background(), []string{root}, "databases/app.db", WriteSpec{
		Statement: "DELETE FROM items WHERE id = 2", ExpectedChanges: &mismatch,
	})
	require.ErrorIs(t, err, ErrUnexpectedChanges)
	after, err = os.ReadFile(dbPath)
	require.NoError(t, err)
	require.Equal(t, before, after)

	for name, relative := range map[string]string{
		"traversal":    "../escape.db",
		"absolute":     "/etc/passwd",
		"empty":        "",
		"outside root": "other/app.db",
		"non-sqlite":   "notes.txt",
	} {
		t.Run(name, func(t *testing.T) {
			_, err := WriteSQLite(context.Background(), []string{root}, relative, WriteSpec{Statement: "DELETE FROM items"})
			require.Error(t, err)
		})
	}
}

func TestWriteSQLiteUsesConsistentBackupAndLiveTransactionForWALDatabase(t *testing.T) {
	root := t.TempDir()
	dbPath := filepath.Join(root, "wal.db")
	db, err := sql.Open("sqlite", dbPath)
	require.NoError(t, err)
	_, err = db.Exec(`PRAGMA journal_mode=WAL; CREATE TABLE items (id INTEGER PRIMARY KEY, name TEXT); INSERT INTO items(name) VALUES ('alpha'), ('beta');`)
	require.NoError(t, err)
	// Keep the connection open so the committed rows remain in the WAL file,
	// as they would while the application is running.
	mainBefore, err := os.ReadFile(dbPath)
	require.NoError(t, err)
	walBefore, err := os.ReadFile(dbPath + "-wal")
	require.NoError(t, err)
	require.NotEmpty(t, walBefore)

	one := int64(1)
	outcome, err := WriteSQLite(context.Background(), []string{root}, "wal.db", WriteSpec{
		Statement: "DELETE FROM items WHERE id = 2", ExpectedChanges: &one,
	})
	require.NoError(t, err)
	require.True(t, outcome.Verified)
	require.NoError(t, db.Close())
	require.Equal(t, WriteAuthorityOnDevice, outcome.WriteAuthority)
	require.Greater(t, outcome.SnapshotBytes, uint64(0))
	require.Greater(t, uint64(len(mainBefore)+len(walBefore)), uint64(0))
	entries, err := os.ReadDir(root)
	require.NoError(t, err)
	for _, entry := range entries {
		require.NotContains(t, entry.Name(), ".dc-old-")
		require.NotContains(t, entry.Name(), ".dc-new-")
	}
	query, err := QuerySQLite(context.Background(), []string{root}, "wal.db", "SELECT name FROM items ORDER BY id", 10, 0)
	require.NoError(t, err)
	require.Equal(t, [][]any{{"alpha"}}, query.Rows)
	backupQuery, err := QuerySQLiteSnapshot(context.Background(), outcome.BackupPath, "SELECT name FROM items ORDER BY id", 10, 0)
	require.NoError(t, err)
	require.Equal(t, [][]any{{"alpha"}, {"beta"}}, backupQuery.Rows, "backup includes WAL-resident rows")
}
