package appdata

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestWriteSQLiteReportsBoundedStageAndChunkProgress(t *testing.T) {
	root := t.TempDir()
	dbPath := filepath.Join(root, "databases", "progress.db")
	require.NoError(t, os.MkdirAll(filepath.Dir(dbPath), 0o700))
	db, err := sql.Open("sqlite", dbPath)
	require.NoError(t, err)
	_, err = db.Exec(`CREATE TABLE items (id INTEGER PRIMARY KEY, payload BLOB); INSERT INTO items(payload) VALUES (zeroblob(?));`, 9<<20)
	require.NoError(t, err)
	require.NoError(t, db.Close())

	one := int64(1)
	var progress []WriteProgress
	ctx := WithWriteProgress(context.Background(), func(item WriteProgress) {
		progress = append(progress, item)
	})
	outcome, err := WriteSQLite(ctx, []string{root}, "databases/progress.db", WriteSpec{
		Statement: "DELETE FROM items WHERE id = 1", ExpectedChanges: &one,
	})
	require.NoError(t, err)
	require.True(t, outcome.Verified)
	require.NotEmpty(t, progress)

	seenStages := map[string]bool{}
	var snapshotChunks int
	var snapshotDone uint64
	// Progress for each stage must be monotonic and bounded by its total.
	last := map[string]WriteProgress{}
	for _, item := range progress {
		seenStages[item.Stage] = true
		previous, seen := last[item.Stage]
		if seen {
			require.GreaterOrEqual(t, item.BytesDone, previous.BytesDone)
			require.GreaterOrEqual(t, item.ChunksDone, previous.ChunksDone)
		}
		if item.BytesTotal > 0 {
			require.LessOrEqual(t, item.BytesDone, item.BytesTotal)
		}
		last[item.Stage] = item
		if item.Stage == "backup" {
			snapshotChunks = item.ChunksDone
			snapshotDone = item.BytesDone
		}
	}
	for _, stage := range []string{"starting", "backup", "write", "verify"} {
		require.True(t, seenStages[stage], "missing stage %q in %+v", stage, progress)
	}
	require.GreaterOrEqual(t, snapshotChunks, 2)
	require.Equal(t, outcome.SnapshotBytes, snapshotDone)
	require.Equal(t, outcome.SnapshotChunks, snapshotChunks)
}
