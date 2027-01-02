package benchmarks

import (
	"context"
	"database/sql"
	"encoding/json"
	"path/filepath"
	"testing"
	"time"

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

func TestSubscribeReplaysPersistedEventsAfterRestart(t *testing.T) {
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "benchmarks.sqlite"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	_, err = db.Exec(Schema())
	require.NoError(t, err)
	catalog, err := LoadCatalog("")
	require.NoError(t, err)
	service := NewService(catalog, NewPlaygroundOracle(), nil, db)

	finished := Experiment{ID: "completed-exp", Status: "completed"}
	raw, err := json.Marshal(finished)
	require.NoError(t, err)
	stored := []Event{
		{Sequence: 1, Type: "experiment_started", ExperimentID: finished.ID},
		{Sequence: 2, Type: "trial_started", ExperimentID: finished.ID, BenchmarkID: "2048", ControllerID: "sim"},
		{Sequence: 3, Type: "trial_finished", ExperimentID: finished.ID, BenchmarkID: "2048", ControllerID: "sim"},
		{Sequence: 4, Type: "experiment_finished", ExperimentID: finished.ID},
	}
	eventsJSON, err := json.Marshal(stored)
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO device_control_benchmark_experiments(id,status,request_json,experiment_json,events_json,created_at,updated_at) VALUES(?,?,?,?,?,?,?)`,
		finished.ID, "completed", "{}", string(raw), string(eventsJSON), "2026-12-23T00:00:00Z", "2026-12-23T00:00:00Z")
	require.NoError(t, err)

	backlog, events, err := service.Subscribe(context.Background(), finished.ID, 0)
	require.NoError(t, err)
	require.Len(t, backlog, 4)
	require.Equal(t, "experiment_started", backlog[0].Type)
	require.Equal(t, int64(4), backlog[3].Sequence)
	require.Equal(t, "experiment_finished", backlog[3].Type)
	_, open := <-events
	require.False(t, open)

	backlog, events, err = service.Subscribe(context.Background(), finished.ID, 2)
	require.NoError(t, err)
	require.Len(t, backlog, 2)
	require.Equal(t, int64(3), backlog[0].Sequence)
	require.Equal(t, "trial_finished", backlog[0].Type)
	_, open = <-events
	require.False(t, open)

	backlog, events, err = service.Subscribe(context.Background(), finished.ID, 4)
	require.NoError(t, err)
	require.Empty(t, backlog)
	_, open = <-events
	require.False(t, open)
}

func TestSubscribeLegacyCompletedExperimentFallsBackToSyntheticState(t *testing.T) {
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "benchmarks.sqlite"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	_, err = db.Exec(Schema())
	require.NoError(t, err)
	catalog, err := LoadCatalog("")
	require.NoError(t, err)
	service := NewService(catalog, NewPlaygroundOracle(), nil, db)

	legacy := Experiment{ID: "legacy-exp", Status: "cancelled"}
	raw, err := json.Marshal(legacy)
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO device_control_benchmark_experiments(id,status,request_json,experiment_json,events_json,created_at,updated_at) VALUES(?,?,?,?,?,?,?)`,
		legacy.ID, "cancelled", "{}", string(raw), "[]", "2026-12-23T00:00:00Z", "2026-12-23T00:00:00Z")
	require.NoError(t, err)

	backlog, events, err := service.Subscribe(context.Background(), legacy.ID, 0)
	require.NoError(t, err)
	require.Len(t, backlog, 1)
	require.Equal(t, "experiment_state", backlog[0].Type)
	require.Equal(t, "cancelled", backlog[0].Message)
	_, open := <-events
	require.False(t, open)

	backlog, _, err = service.Subscribe(context.Background(), legacy.ID, 1)
	require.NoError(t, err)
	require.Empty(t, backlog)
}

func TestPublishCheckpointsEventsForInterruptedReplay(t *testing.T) {
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "benchmarks.sqlite"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	_, err = db.Exec(Schema())
	require.NoError(t, err)
	catalog, err := LoadCatalog("")
	require.NoError(t, err)
	service := NewService(catalog, NewPlaygroundOracle(), nil, db)
	live := &liveExperiment{
		experiment:  Experiment{ID: "checkpoint-exp", Status: "running", StartedAt: time.Now().UTC()},
		subscribers: map[chan Event]struct{}{},
		done:        make(chan struct{}),
	}
	service.live[live.experiment.ID] = live
	require.NoError(t, service.persist(live, nil))
	service.publish(live, Event{Sequence: 1, Type: "experiment_started"})
	service.publish(live, Event{Sequence: 2, Type: "trial_started", BenchmarkID: "2048", ControllerID: "sim"})

	// Simulate a new process after the runner died mid-experiment: the row is
	// interrupted and its checkpointed ledger still replays.
	restarted := NewService(catalog, NewPlaygroundOracle(), nil, db)
	backlog, events, err := restarted.Subscribe(context.Background(), "checkpoint-exp", 0)
	require.NoError(t, err)
	require.Len(t, backlog, 2)
	require.Equal(t, "trial_started", backlog[1].Type)
	_, open := <-events
	require.False(t, open)
	got, found, err := restarted.GetExperiment(context.Background(), "checkpoint-exp")
	require.NoError(t, err)
	require.True(t, found)
	require.Equal(t, "interrupted", got.Status)
}
