package benchmarks

import (
	"context"
	"database/sql"
	"encoding/json"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
	_ "modernc.org/sqlite"
)

func TestStoredRunningExperimentWithoutLiveRunnerReadsAsInterrupted(t *testing.T) {
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "benchmarks.sqlite"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	_, err = db.Exec(Schema())
	require.NoError(t, err)
	catalog, err := LoadCatalog("")
	require.NoError(t, err)
	service := NewService(catalog, NewPlaygroundOracle(), nil, db)
	stale := Experiment{ID: "stale-exp", Status: "running"}
	raw, err := json.Marshal(stale)
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO device_control_benchmark_experiments(id,status,request_json,experiment_json,events_json,created_at,updated_at) VALUES(?,?,?,?,?,?,?)`,
		stale.ID, "running", "{}", string(raw), "[]", "2026-12-23T00:00:00Z", "2026-12-23T00:00:00Z")
	require.NoError(t, err)

	got, found, err := service.GetExperiment(context.Background(), stale.ID)
	require.NoError(t, err)
	require.True(t, found)
	require.Equal(t, "interrupted", got.Status)

	listed, err := service.ListExperiments(context.Background(), 5)
	require.NoError(t, err)
	require.Len(t, listed, 1)
	require.Equal(t, "interrupted", listed[0].Status)
}
