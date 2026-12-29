package ops

import (
	"audio-tools/internal/evidence"
	"bytes"
	"database/sql"
	"encoding/json"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestBatchRollsBackPartialAndConflictingInput(t *testing.T) {
	ctx, dir := t.Context(), t.TempDir()
	store, err := evidence.Open(filepath.Join(dir, "db"))
	require.NoError(t, err)
	defer store.Close()
	row := dictateRecord(t, dir, "whisper-small", "cpu", "first", "test", 100, "")
	data, err := json.Marshal(row)
	require.NoError(t, err)
	load := func(b []byte) (int, error) {
		return IngestProducers(ctx, store, evidence.DefaultSensors(), bytes.NewReader(b))
	}
	bad := row
	bad.HypothesisText = "different"
	invalid, err := json.Marshal(bad)
	require.NoError(t, err)
	for _, payload := range [][]byte{nil, bytes.Join([][]byte{data, []byte("{")}, []byte("\n")), bytes.Join([][]byte{data, invalid}, []byte("\n"))} {
		n, err := load(payload)
		require.Error(t, err)
		require.Zero(t, n)
		_, err = store.GetCase(ctx, row.Job, row.CaseKey)
		require.ErrorIs(t, err, sql.ErrNoRows)
	}
	for range 2 {
		n, err := load(data)
		require.NoError(t, err)
		require.Equal(t, 1, n)
	}
	rows, err := store.ListTakes(ctx, row.Job, row.Platform, row.Condition)
	require.NoError(t, err)
	require.Len(t, rows, 1)
}
