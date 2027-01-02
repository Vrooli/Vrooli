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

func comparisonFloat(value float64) *float64 { return &value }

func comparisonArm(id, kind string, options map[string]any, metric, success float64, wall int64, actions int) ArmState {
	return ArmState{
		BenchmarkID: "2048", Status: "stopped", TrialsRun: 2, ValidTrials: 2, PassedTrials: int(success * 2),
		Controller:   ControllerSpec{ID: id, Kind: kind, Options: options},
		MetricMedian: comparisonFloat(metric), SuccessRate: comparisonFloat(success),
		WallMS: wall, Actions: int64(actions), InferenceCalls: 1,
		ActionsPerSecond: comparisonFloat(float64(actions) / (float64(wall) / 1000)),
	}
}

func comparisonService(t *testing.T) (*Service, *sql.DB) {
	t.Helper()
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "benchmarks.sqlite"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	_, err = db.Exec(Schema())
	require.NoError(t, err)
	catalog, err := LoadCatalog("")
	require.NoError(t, err)
	return NewService(catalog, NewPlaygroundOracle(), nil, db), db
}

func insertComparisonExperiment(t *testing.T, db *sql.DB, exp Experiment) {
	t.Helper()
	raw, err := json.Marshal(exp)
	require.NoError(t, err)
	created := exp.StartedAt.UTC().Format(time.RFC3339Nano)
	_, err = db.Exec(`INSERT INTO device_control_benchmark_experiments(id,status,request_json,experiment_json,events_json,created_at,updated_at) VALUES(?,?,?,?,?,?,?)`,
		exp.ID, exp.Status, "{}", string(raw), "[]", created, created)
	require.NoError(t, err)
}

func TestCompareExperimentsClassifiesRegressionImprovementAndMatrixDrift(t *testing.T) {
	service, db := comparisonService(t)
	baseStart := time.Date(2026, 12, 24, 1, 0, 0, 0, time.UTC)
	candStart := baseStart.Add(time.Hour)
	baseline := Experiment{
		ID: "baseline", Status: "completed", StartedAt: baseStart,
		Request: ExperimentRequest{
			Benchmarks:  []string{"2048"},
			Controllers: []ControllerSpec{{ID: "sim", Kind: ControllerSimulated}, {ID: "old", Kind: ControllerSimulated}},
		},
		Arms: []ArmState{
			comparisonArm("sim", ControllerSimulated, nil, 128, 1.0, 1000, 40),
			comparisonArm("old", ControllerSimulated, nil, 64, 1.0, 1000, 40),
		},
	}
	// sim regressed on metric; extra new arm added.
	candidate := Experiment{
		ID: "candidate", Status: "completed", StartedAt: candStart,
		Request: ExperimentRequest{
			Benchmarks:  []string{"2048"},
			Controllers: []ControllerSpec{{ID: "sim", Kind: ControllerSimulated}, {ID: "new", Kind: ControllerSimulated}},
		},
		Arms: []ArmState{
			comparisonArm("sim", ControllerSimulated, map[string]any{"max_moves": 4}, 64, 1.0, 1000, 40),
			comparisonArm("new", ControllerSimulated, nil, 256, 1.0, 1000, 40),
		},
	}
	insertComparisonExperiment(t, db, baseline)
	insertComparisonExperiment(t, db, candidate)

	comparison, err := service.CompareExperiments(context.Background(), "candidate", "baseline", 0)
	require.NoError(t, err)
	require.Equal(t, CompareRegressed, comparison.Verdict)
	require.Equal(t, 1, comparison.Summary.Regressed)
	require.Equal(t, 1, comparison.Summary.Added)
	require.Equal(t, 1, comparison.Summary.Removed)
	require.Len(t, comparison.Arms, 3)
	byKey := map[string]ArmComparison{}
	for _, arm := range comparison.Arms {
		byKey[arm.Key] = arm
	}
	sim := byKey["2048/sim"]
	require.Equal(t, CompareRegressed, sim.Classification)
	require.True(t, sim.ConfigChanged)
	require.NotNil(t, sim.Metric)
	require.NotNil(t, sim.Metric.Delta)
	require.Equal(t, -64.0, *sim.Metric.Delta)
	require.NotNil(t, sim.Metric.Improvement)
	require.False(t, *sim.Metric.Improvement)
	require.Contains(t, sim.Regressions, "metric")
	require.Equal(t, CompareAdded, byKey["2048/new"].Classification)
	require.Equal(t, CompareRemoved, byKey["2048/old"].Classification)
}

func TestCompareExperimentsToleranceAndImprovements(t *testing.T) {
	service, db := comparisonService(t)
	baseStart := time.Date(2026, 12, 24, 2, 0, 0, 0, time.UTC)
	baseline := Experiment{
		ID: "base", Status: "completed", StartedAt: baseStart,
		Request: ExperimentRequest{Benchmarks: []string{"2048"}, Controllers: []ControllerSpec{{ID: "sim", Kind: ControllerSimulated}}},
		Arms:    []ArmState{comparisonArm("sim", ControllerSimulated, nil, 100, 0.5, 1000, 40)},
	}
	candidate := Experiment{
		ID: "cand", Status: "completed", StartedAt: baseStart.Add(time.Minute),
		Request: ExperimentRequest{Benchmarks: []string{"2048"}, Controllers: []ControllerSpec{{ID: "sim", Kind: ControllerSimulated}}},
		Arms:    []ArmState{comparisonArm("sim", ControllerSimulated, nil, 110, 1.0, 500, 80)},
	}
	insertComparisonExperiment(t, db, baseline)
	insertComparisonExperiment(t, db, candidate)

	comparison, err := service.CompareExperiments(context.Background(), "cand", "base", 0)
	require.NoError(t, err)
	require.Equal(t, CompareImproved, comparison.Verdict)
	arm := comparison.Arms[0]
	require.Equal(t, CompareImproved, arm.Classification)
	require.NotNil(t, arm.Metric.Improvement)
	require.True(t, *arm.Metric.Improvement)
	require.Contains(t, arm.Improvements, "metric")
	require.Contains(t, arm.Improvements, "success_rate")
	require.Contains(t, arm.Improvements, "wall_ms")
	require.Contains(t, arm.Improvements, "actions_per_second")

	// Within a 15% tolerance the 10% metric improvement is unchanged, but the
	// success-rate and latency changes still make this arm an improvement.
	comparison, err = service.CompareExperiments(context.Background(), "cand", "base", 0.15)
	require.NoError(t, err)
	require.Nil(t, comparison.Arms[0].Metric.Improvement)
	require.Equal(t, CompareImproved, comparison.Verdict)
}

func TestCompareExperimentsAutoBaselineUsesMostRecentOlderMatchingRun(t *testing.T) {
	service, db := comparisonService(t)
	baseStart := time.Date(2026, 12, 24, 3, 0, 0, 0, time.UTC)
	makeExp := func(id string, started time.Time, metric float64, context map[string]string) Experiment {
		return Experiment{
			ID: id, Status: "completed", StartedAt: started, Context: context,
			Request: ExperimentRequest{
				Benchmarks:  []string{"2048"},
				Controllers: []ControllerSpec{{ID: "sim", Kind: ControllerSimulated}},
				Context:     context,
			},
			Arms: []ArmState{comparisonArm("sim", ControllerSimulated, nil, metric, 1.0, 1000, 40)},
		}
	}
	older := makeExp("older", baseStart, 32, map[string]string{"app": "chromium"})
	newer := makeExp("newer", baseStart.Add(2*time.Minute), 64, map[string]string{"app": "chromium"})
	otherContext := makeExp("other", baseStart.Add(time.Minute), 512, map[string]string{"app": "firefox"})
	candidate := makeExp("candidate", baseStart.Add(3*time.Minute), 128, map[string]string{"app": "chromium"})
	insertComparisonExperiment(t, db, older)
	insertComparisonExperiment(t, db, newer)
	insertComparisonExperiment(t, db, otherContext)
	insertComparisonExperiment(t, db, candidate)

	comparison, err := service.CompareExperiments(context.Background(), "candidate", "", 0)
	require.NoError(t, err)
	require.True(t, comparison.BaselineAuto)
	require.Equal(t, "newer", comparison.Baseline.ID)
	require.Equal(t, CompareImproved, comparison.Verdict)

	_, err = service.CompareExperiments(context.Background(), "older", "", 0)
	require.ErrorIs(t, err, ErrBaselineNotFound)
	_, err = service.CompareExperiments(context.Background(), "missing", "", 0)
	require.ErrorIs(t, err, ErrExperimentNotFound)
	_, err = service.CompareExperiments(context.Background(), "candidate", "", 2)
	require.ErrorContains(t, err, "tolerance")
}
