package benchmarks

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	_ "modernc.org/sqlite"
)

func TestExportExperimentIncludesLedgerTracesLineageAndVerifiableChecksum(t *testing.T) {
	service, db := comparisonService(t)
	started := time.Date(2026, 12, 24, 7, 0, 0, 0, time.UTC)
	exp := Experiment{
		ID: "export-exp", Status: "completed", StartedAt: started,
		Request: ExperimentRequest{
			Benchmarks:      []string{"2048"},
			Controllers:     []ControllerSpec{{ID: "sim", Kind: ControllerSimulated}},
			RouteDecisionID: "decision-export",
		},
		Context: map[string]string{"app": "chromium"},
		Arms:    []ArmState{comparisonArm("sim", ControllerSimulated, nil, 128, 1.0, 1000, 40)},
	}
	raw, err := json.Marshal(exp)
	require.NoError(t, err)
	events := []Event{
		{Sequence: 1, Type: "experiment_started", ExperimentID: exp.ID},
		{Sequence: 2, Type: "experiment_finished", ExperimentID: exp.ID},
	}
	eventsJSON, err := json.Marshal(events)
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO device_control_benchmark_experiments(id,status,request_json,experiment_json,events_json,created_at,updated_at) VALUES(?,?,?,?,?,?,?)`,
		exp.ID, "completed", "{}", string(raw), string(eventsJSON), started.Format(time.RFC3339Nano), started.Format(time.RFC3339Nano))
	require.NoError(t, err)

	trace := ObservationTrace{
		ID: "trace-export", ExperimentID: exp.ID, BenchmarkID: "2048", ControllerID: "sim",
		Trial: 1, Fixture: "2048", Source: "state", Seed: 7, CreatedAt: started,
		Entries: []TraceEntry{{Sequence: 1, State: map[string]any{"score": 0}, Action: map[string]any{"action": "left"}}},
	}
	require.NoError(t, service.RecordTrace(context.Background(), trace))

	decision := RoutePolicyDecision{
		DecisionID: "decision-export", BenchmarkID: "2048", PolicyID: "global",
		Policy: RoutePolicySpec{Kind: "global"}, Routed: true,
		Selected: &ControllerSpec{ID: "sim", Kind: ControllerSimulated}, SelectedConfigKey: "simulated-policy:abc",
		EvaluatedAt: started,
	}
	require.NoError(t, service.persistRouteDecision(context.Background(), decision))
	feedback := RouteFeedback{
		ID: "feedback-export", DecisionID: decision.DecisionID, BenchmarkID: "2048",
		PolicyID: "global", Source: "benchmark-experiment", SourceID: exp.ID,
		Reward: 1, Regret: 0, RecordedAt: started,
	}
	require.NoError(t, service.persistRouteFeedback(context.Background(), feedback))

	export, err := service.ExportExperiment(context.Background(), exp.ID, false)
	require.NoError(t, err)
	require.Equal(t, ExperimentExportSchema, export.Schema)
	require.Equal(t, exp.ID, export.Experiment.ID)
	require.Len(t, export.Events, 2)
	require.Len(t, export.TraceSummaries, 1)
	require.False(t, export.TracesIncluded)
	require.Empty(t, export.Traces)
	require.NotNil(t, export.RouteDecision)
	require.Equal(t, "decision-export", export.RouteDecision.DecisionID)
	require.Len(t, export.RouteFeedback, 1)
	require.Equal(t, "feedback-export", export.RouteFeedback[0].ID)
	require.NotEmpty(t, export.ChecksumSHA256)
	require.NoError(t, VerifyExperimentExportChecksum(export))

	withTraces, err := service.ExportExperiment(context.Background(), exp.ID, true)
	require.NoError(t, err)
	require.True(t, withTraces.TracesIncluded)
	require.Len(t, withTraces.Traces, 1)
	require.Equal(t, "trace-export", withTraces.Traces[0].ID)
	require.NoError(t, VerifyExperimentExportChecksum(withTraces))

	tampered := withTraces
	tampered.Experiment.Status = "cancelled"
	require.ErrorContains(t, VerifyExperimentExportChecksum(tampered), "checksum mismatch")

	_, err = service.ExportExperiment(context.Background(), "missing", false)
	require.ErrorIs(t, err, ErrExperimentNotFound)
}

func TestExportExperimentBoundsFullTraces(t *testing.T) {
	service, db := comparisonService(t)
	started := time.Date(2026, 12, 24, 8, 0, 0, 0, time.UTC)
	exp := Experiment{ID: "many-traces", Status: "completed", StartedAt: started}
	raw, err := json.Marshal(exp)
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO device_control_benchmark_experiments(id,status,request_json,experiment_json,events_json,created_at,updated_at) VALUES(?,?,?,?,?,?,?)`,
		exp.ID, "completed", "{}", string(raw), "[]", started.Format(time.RFC3339Nano), started.Format(time.RFC3339Nano))
	require.NoError(t, err)
	for i := 0; i < exportMaxTraces+2; i++ {
		trace := ObservationTrace{
			ID: "trace-" + string(rune('a'+i%26)) + "-" + time.Duration(i).String(), ExperimentID: exp.ID,
			Fixture: "2048", Source: "state", CreatedAt: started.Add(time.Duration(i) * time.Second),
		}
		require.NoError(t, service.RecordTrace(context.Background(), trace))
	}

	export, err := service.ExportExperiment(context.Background(), exp.ID, true)
	require.NoError(t, err)
	require.True(t, export.TracesIncluded)
	require.True(t, export.TracesTruncated)
	require.Len(t, export.Traces, exportMaxTraces)
	require.NoError(t, VerifyExperimentExportChecksum(export))
}

func TestImportExperimentRoundTripsExportAndRefusesOverwrite(t *testing.T) {
	source, db := comparisonService(t)
	started := time.Date(2026, 12, 24, 9, 0, 0, 0, time.UTC)
	exp := Experiment{
		ID: "roundtrip-exp", Status: "completed", StartedAt: started,
		Request: ExperimentRequest{
			Benchmarks:      []string{"2048"},
			Controllers:     []ControllerSpec{{ID: "sim", Kind: ControllerSimulated}},
			RouteDecisionID: "roundtrip-decision",
		},
		Context: map[string]string{"app": "chromium"},
		Arms:    []ArmState{comparisonArm("sim", ControllerSimulated, nil, 256, 1.0, 1000, 40)},
	}
	raw, err := json.Marshal(exp)
	require.NoError(t, err)
	events := []Event{{Sequence: 1, Type: "experiment_started", ExperimentID: exp.ID}, {Sequence: 2, Type: "experiment_finished", ExperimentID: exp.ID}}
	eventsJSON, err := json.Marshal(events)
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO device_control_benchmark_experiments(id,status,request_json,experiment_json,events_json,created_at,updated_at) VALUES(?,?,?,?,?,?,?)`,
		exp.ID, "completed", "{}", string(raw), string(eventsJSON), started.Format(time.RFC3339Nano), started.Format(time.RFC3339Nano))
	require.NoError(t, err)
	require.NoError(t, source.RecordTrace(context.Background(), ObservationTrace{
		ID: "roundtrip-trace", ExperimentID: exp.ID, BenchmarkID: "2048", ControllerID: "sim",
		Trial: 1, Fixture: "2048", Source: "state", CreatedAt: started,
		Entries: []TraceEntry{{Sequence: 1, State: map[string]any{"score": 0}, Action: map[string]any{"action": "left"}}},
	}))
	require.NoError(t, source.persistRouteDecision(context.Background(), RoutePolicyDecision{
		DecisionID: "roundtrip-decision", BenchmarkID: "2048", PolicyID: "global",
		Policy: RoutePolicySpec{Kind: "global"}, Routed: true,
		Selected: &ControllerSpec{ID: "sim", Kind: ControllerSimulated}, SelectedConfigKey: "simulated-policy:abc",
		EvaluatedAt: started,
	}))
	require.NoError(t, source.persistRouteFeedback(context.Background(), RouteFeedback{
		ID: "roundtrip-feedback", DecisionID: "roundtrip-decision", BenchmarkID: "2048",
		PolicyID: "global", Source: "benchmark-experiment", SourceID: exp.ID,
		Reward: 1, Regret: 0, RecordedAt: started,
	}))

	export, err := source.ExportExperiment(context.Background(), exp.ID, true)
	require.NoError(t, err)
	require.NoError(t, VerifyExperimentExportChecksum(export))

	// Fresh store at the same catalog version.
	target, targetDB := comparisonService(t)
	result, err := target.ImportExperiment(context.Background(), export)
	require.NoError(t, err)
	require.True(t, result.Imported)
	require.Equal(t, exp.ID, result.ExperimentID)
	require.Equal(t, 2, result.Events)
	require.Equal(t, 1, result.Traces)
	require.Equal(t, export.ChecksumSHA256, result.ChecksumSHA256)

	restored, found, err := target.GetExperiment(context.Background(), exp.ID)
	require.NoError(t, err)
	require.True(t, found)
	require.Equal(t, "completed", restored.Status)
	require.Len(t, restored.Arms, 1)
	backlog, channel, err := target.Subscribe(context.Background(), exp.ID, 0)
	require.NoError(t, err)
	require.Len(t, backlog, 2)
	_, open := <-channel
	require.False(t, open)
	trace, found, err := target.GetTrace(context.Background(), "roundtrip-trace")
	require.NoError(t, err)
	require.True(t, found)
	require.Equal(t, exp.ID, trace.ExperimentID)
	decision, found, err := target.GetRouteDecision(context.Background(), "roundtrip-decision")
	require.NoError(t, err)
	require.True(t, found)
	require.Equal(t, "roundtrip-decision", decision.DecisionID)
	feedback, found, err := target.GetRouteFeedback(context.Background(), "roundtrip-feedback")
	require.NoError(t, err)
	require.True(t, found)
	require.Equal(t, exp.ID, feedback.SourceID)

	// Re-import is refused rather than overwriting evidence.
	_, err = target.ImportExperiment(context.Background(), export)
	require.ErrorIs(t, err, ErrExperimentExists)

	// Tampered checksum is refused before any write.
	tampered := export
	tampered.Experiment.Status = "failed"
	_, err = target.ImportExperiment(context.Background(), tampered)
	require.ErrorContains(t, err, "checksum mismatch")

	// A trace pointing at another experiment is refused even with a valid
	// checksum; recompute the digest so validation reaches the identity check.
	mismatched := export
	mismatched.Experiment.ID = "other-exp"
	mismatched.Traces = append([]ObservationTrace(nil), export.Traces...)
	mismatched.Traces[0].ExperimentID = exp.ID
	mismatched.ChecksumSHA256, err = ExperimentExportChecksum(mismatched)
	require.NoError(t, err)
	_, err = target.ImportExperiment(context.Background(), mismatched)
	require.ErrorContains(t, err, "belongs to experiment")

	var count int
	require.NoError(t, targetDB.QueryRow(`SELECT COUNT(*) FROM device_control_benchmark_experiments`).Scan(&count))
	require.Equal(t, 1, count)
}
