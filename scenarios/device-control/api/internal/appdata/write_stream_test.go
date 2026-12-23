package appdata

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestWriteSQLiteRefusesAndThenStreamsLargeSnapshotAboveThirtyTwoMegabytes(t *testing.T) {
	root := t.TempDir()
	dbPath := filepath.Join(root, "databases", "large.db")
	require.NoError(t, os.MkdirAll(filepath.Dir(dbPath), 0o700))
	db, err := sql.Open("sqlite", dbPath)
	require.NoError(t, err)
	_, err = db.Exec(`CREATE TABLE items (id INTEGER PRIMARY KEY, payload BLOB); INSERT INTO items(payload) VALUES (zeroblob(?));`, 33<<20)
	require.NoError(t, err)
	require.NoError(t, db.Close())
	original, err := DigestFile(dbPath, 64<<20)
	require.NoError(t, err)
	require.Greater(t, original.SizeBytes, uint64(32<<20))

	one := int64(1)
	_, err = WriteSQLite(context.Background(), []string{root}, "databases/large.db", WriteSpec{
		Statement: "DELETE FROM items WHERE id = 1", ExpectedChanges: &one,
	})
	require.ErrorIs(t, err, ErrWriteSnapshotTooLarge)
	require.ErrorIs(t, err, ErrSnapshotTooLarge)
	_, err = WriteSQLite(context.Background(), []string{root}, "databases/large.db", WriteSpec{
		Statement: "DELETE FROM items WHERE id = 1", MaxSnapshotBytes: -1,
	})
	require.ErrorIs(t, err, ErrInvalidSnapshotLimit)

	outcome, err := WriteSQLite(context.Background(), []string{root}, "databases/large.db", WriteSpec{
		Statement: "DELETE FROM items WHERE id = 1", ExpectedChanges: &one, MaxSnapshotBytes: 64 << 20,
	})
	require.NoError(t, err)
	require.True(t, outcome.Verified)
	require.Equal(t, int64(1), outcome.RowsAffected)
	require.Equal(t, WriteAuthorityOnDevice, outcome.WriteAuthority)
	require.Equal(t, outcome.BackupBytes, outcome.SnapshotBytes)
	require.Equal(t, outcome.BackupSHA256, outcome.SnapshotSHA256, "live backup is the pre-write image")
	require.Equal(t, uint64(64<<20), outcome.SnapshotLimitBytes)
	require.Greater(t, outcome.SnapshotChunks, 8)
	require.Greater(t, outcome.BytesWritten, uint64(32<<20))
	require.FileExists(t, outcome.BackupPath)

	backup, err := DigestFile(outcome.BackupPath, 64<<20)
	require.NoError(t, err)
	require.Equal(t, outcome.BackupSHA256, backup.SHA256)
	written, err := DigestFile(dbPath, 64<<20)
	require.NoError(t, err)
	require.Equal(t, outcome.WrittenSHA256, written.SHA256)
	require.Equal(t, outcome.BytesWritten, written.SizeBytes)

	query, err := QuerySQLite(context.Background(), []string{root}, "databases/large.db", "SELECT count(*) AS n FROM items", 10, 0)
	require.NoError(t, err)
	require.Equal(t, [][]any{{int64(0)}}, query.Rows)
	backupQuery, err := QuerySQLiteSnapshot(context.Background(), outcome.BackupPath, "SELECT count(*) AS n FROM items", 10, 0)
	require.NoError(t, err)
	require.Equal(t, [][]any{{int64(1)}}, backupQuery.Rows)
}
