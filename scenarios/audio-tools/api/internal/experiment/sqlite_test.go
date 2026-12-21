//go:build audio_lab

package experiment_test

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	apidb "github.com/vrooli/api-core/database"

	"audio-tools/internal/database"
	"audio-tools/internal/experiment"
	trustfloor "audio-tools/internal/qualification"

	db "github.com/vrooli/api-core/databasetest"

	"github.com/vrooli/api-core/scheduletest"
)

func newSchemaDB(t *testing.T) *sql.DB {
	t.Helper()
	d := db.NewSQLite(t)
	require.NoError(t, apidb.EnsureSchemas(context.Background(), d,
		apidb.SchemaProviderFunc(database.SystemSchema),
		apidb.SchemaProviderFunc(experiment.Schema),
		apidb.SchemaProviderFunc(trustfloor.Schema),
	))
	return d
}

func newRepo(t *testing.T) (experiment.Repository, *scheduletest.FakeClock) {
	t.Helper()
	clk := scheduletest.New(time.Date(2026, 6, 30, 12, 0, 0, 0, time.UTC))
	return experiment.NewSQLiteRepository(newSchemaDB(t), clk), clk
}

func TestRepository_CreateGetListAndUpdateExperiment(t *testing.T) {
	ctx := context.Background()
	repo, clk := newRepo(t)

	saved, err := repo.CreateExperiment(ctx, experiment.Experiment{
		Name:       "default trio",
		RecipeJSON: []byte(`{"seed":42}`),
	})
	require.NoError(t, err)
	require.NotEmpty(t, saved.ID)
	require.Equal(t, experiment.StatusQueued, saved.Status)
	require.Equal(t, []byte(`{"seed":42}`), saved.RecipeJSON)
	require.False(t, saved.CreatedAt.IsZero())

	started := clk.Now().UTC()
	finished := started.Add(time.Minute)
	saved.Status = experiment.StatusSucceeded
	saved.StartedAt = &started
	saved.FinishedAt = &finished
	saved.ResultRef = "reports/2026-06/report.json"
	saved.MachineJSON = []byte(`{"host":"test"}`)
	require.NoError(t, repo.UpdateExperiment(ctx, saved))

	got, err := repo.GetExperiment(ctx, saved.ID)
	require.NoError(t, err)
	require.Equal(t, experiment.StatusSucceeded, got.Status)
	require.Equal(t, "reports/2026-06/report.json", got.ResultRef)
	require.Equal(t, []byte(`{"host":"test"}`), got.MachineJSON)
	require.NotNil(t, got.StartedAt)
	require.NotNil(t, got.FinishedAt)

	list, err := repo.ListExperiments(ctx, experiment.ListFilter{Status: experiment.StatusSucceeded})
	require.NoError(t, err)
	require.Len(t, list, 1)
	require.Equal(t, saved.ID, list[0].ID)
}

func TestRepository_ListNonTerminal(t *testing.T) {
	ctx := context.Background()
	repo, _ := newRepo(t)

	queued, err := repo.CreateExperiment(ctx, experiment.Experiment{Name: "queued"})
	require.NoError(t, err)
	running, err := repo.CreateExperiment(ctx, experiment.Experiment{Name: "running", Status: experiment.StatusRunning})
	require.NoError(t, err)
	_, err = repo.CreateExperiment(ctx, experiment.Experiment{Name: "done", Status: experiment.StatusSucceeded})
	require.NoError(t, err)

	got, err := repo.ListNonTerminal(ctx)
	require.NoError(t, err)
	require.Len(t, got, 2)
	require.Equal(t, []string{queued.ID, running.ID}, []string{got[0].ID, got[1].ID})
}

func TestRepository_ListPagination(t *testing.T) {
	ctx := context.Background()
	repo, _ := newRepo(t)
	for i := 0; i < 5; i++ {
		_, err := repo.CreateExperiment(ctx, experiment.Experiment{Name: "exp"})
		require.NoError(t, err)
	}

	limited, err := repo.ListExperiments(ctx, experiment.ListFilter{Limit: 2})
	require.NoError(t, err)
	require.Len(t, limited, 2)

	paged, err := repo.ListExperiments(ctx, experiment.ListFilter{Limit: 2, Offset: 2})
	require.NoError(t, err)
	require.Len(t, paged, 2)

	// Offset without a limit must not throw a SQLite "OFFSET without LIMIT"
	// syntax error; it should skip rows and return the remainder.
	offsetOnly, err := repo.ListExperiments(ctx, experiment.ListFilter{Offset: 3})
	require.NoError(t, err)
	require.Len(t, offsetOnly, 2)
}

func TestService_CountCreatedInRangeUsesUTCAndHalfOpenBounds(t *testing.T) {
	ctx := context.Background()
	d := newSchemaDB(t)
	repo := experiment.NewSQLiteRepository(d, scheduletest.New(time.Date(2026, 6, 30, 12, 0, 0, 0, time.UTC)))
	svc := experiment.NewService(repo, nil)

	_, err := d.ExecContext(ctx, `INSERT INTO experiments (id,status,created_at) VALUES
		('before','queued','2026-06-30T11:59:59.999999999Z'),
		('start','queued','2026-06-30T12:00:00Z'),
		('inside','queued','2026-06-30T12:30:00Z'),
		('end','queued','2026-06-30T13:00:00Z')`)
	require.NoError(t, err)
	_, err = d.ExecContext(ctx, `INSERT INTO experiment_runs (id,experiment_id,strategy,created_at) VALUES
		('run-start','start','a','2026-06-30T12:00:00Z'),
		('run-inside','inside','a','2026-06-30T12:59:59.999999999Z'),
		('run-end','end','a','2026-06-30T13:00:00Z')`)
	require.NoError(t, err)

	// The bounds carry a non-UTC location; the method interprets them as instants
	// and queries the canonical UTC timestamps persisted by the owner.
	zone := time.FixedZone("UTC-4", -4*60*60)
	got, err := svc.CountCreatedInRange(ctx,
		time.Date(2026, 6, 30, 8, 0, 0, 0, zone),
		time.Date(2026, 6, 30, 9, 0, 0, 0, zone),
	)
	require.NoError(t, err)
	require.Equal(t, experiment.CreatedCounts{Experiments: 2, Runs: 2}, got)

	_, err = svc.CountCreatedInRange(ctx, time.Date(2026, 6, 30, 13, 0, 0, 0, time.UTC), time.Date(2026, 6, 30, 12, 0, 0, 0, time.UTC))
	require.Error(t, err, "empty or reversed intervals are invalid")
}

func TestRepository_RunsRoundTrip(t *testing.T) {
	ctx := context.Background()
	repo, _ := newRepo(t)
	exp, err := repo.CreateExperiment(ctx, experiment.Experiment{Name: "with runs"})
	require.NoError(t, err)

	run, err := repo.CreateRun(ctx, experiment.Run{
		ExperimentID:  exp.ID,
		Strategy:      "overlap_agree",
		ConditionJSON: []byte(`{"snr_db":12}`),
	})
	require.NoError(t, err)
	require.NotEmpty(t, run.ID)

	runs, err := repo.ListRuns(ctx, exp.ID)
	require.NoError(t, err)
	require.Len(t, runs, 1)
	require.Equal(t, "overlap_agree", runs[0].Strategy)
	require.Equal(t, []byte(`{"snr_db":12}`), runs[0].ConditionJSON)
}

func TestRepository_QualificationEvidenceRoundTripAndCellFilter(t *testing.T) {
	ctx := context.Background()
	repo, _ := newRepo(t)
	first, err := repo.CreateQualificationEvidence(ctx, experiment.QualificationEvidence{
		EngineID: "kyutai", ModelID: "kyutai/stt-1b-en_fr", Strategy: "passthrough", Kind: "fault", FaultProfile: "provider_busy",
		ProviderTier: "local", Passed: true, ArtifactRef: "device-control:provider-busy", MachineJSON: []byte(`{"host":"runner"}`),
	})
	require.NoError(t, err)
	second, err := repo.CreateQualificationEvidence(ctx, experiment.QualificationEvidence{
		EngineID: "whisper-local", ModelID: "medium", Strategy: "vad_segment", Kind: "browser_product_path",
		Passed: false, ArtifactRef: "device-control:whisper-browser", Notes: "expected failure",
	})
	require.NoError(t, err)
	require.NotEmpty(t, first.ID)
	require.NotEmpty(t, second.ID)

	all, err := repo.ListQualificationEvidence(ctx, experiment.QualificationEvidenceFilter{})
	require.NoError(t, err)
	require.Len(t, all, 2)
	kyutai, err := repo.ListQualificationEvidence(ctx, experiment.QualificationEvidenceFilter{EngineID: "kyutai", ModelID: "kyutai/stt-1b-en_fr", Strategy: "passthrough"})
	require.NoError(t, err)
	require.Len(t, kyutai, 1)
	require.Equal(t, "provider_busy", kyutai[0].FaultProfile)
	require.Equal(t, "local", kyutai[0].ProviderTier)
	require.True(t, kyutai[0].Passed)
}

func TestRepository_CompleteSucceededPersistsRunsAndTerminalStatusAtomically(t *testing.T) {
	ctx := context.Background()
	repo, _ := newRepo(t)
	exp, err := repo.CreateExperiment(ctx, experiment.Experiment{Name: "complete"})
	require.NoError(t, err)
	exp.Status = experiment.StatusSucceeded

	err = repo.CompleteSucceeded(ctx, exp, []experiment.Run{
		{Strategy: "batch", ConditionJSON: []byte(`{"strategy":"batch"}`)},
		{Strategy: "vad_segment", ConditionJSON: []byte(`{"strategy":"vad_segment"}`)},
	})
	require.NoError(t, err)

	got, err := repo.GetExperiment(ctx, exp.ID)
	require.NoError(t, err)
	require.Equal(t, experiment.StatusSucceeded, got.Status)
	runs, err := repo.ListRuns(ctx, exp.ID)
	require.NoError(t, err)
	require.Len(t, runs, 2)
	conditionsByStrategy := map[string][]byte{}
	for _, run := range runs {
		conditionsByStrategy[run.Strategy] = run.ConditionJSON
	}
	require.Equal(t, []byte(`{"strategy":"batch"}`), conditionsByStrategy["batch"])
	require.Equal(t, []byte(`{"strategy":"vad_segment"}`), conditionsByStrategy["vad_segment"])
}

func TestRepository_ForeignKeysCascadeRunRows(t *testing.T) {
	ctx := context.Background()
	d := newSchemaDB(t)
	repo := experiment.NewSQLiteRepository(d, scheduletest.New(time.Date(2026, 6, 30, 12, 0, 0, 0, time.UTC)))
	exp, err := repo.CreateExperiment(ctx, experiment.Experiment{Name: "cascade"})
	require.NoError(t, err)
	_, err = repo.CreateRun(ctx, experiment.Run{
		ExperimentID:  exp.ID,
		Strategy:      "batch",
		ConditionJSON: []byte(`{"strategy":"batch"}`),
	})
	require.NoError(t, err)

	require.NoError(t, repo.DeleteExperiment(ctx, exp.ID))
	runs, err := repo.ListRuns(ctx, exp.ID)
	require.NoError(t, err)
	require.Empty(t, runs)
}

func TestRepository_NotFound(t *testing.T) {
	repo, _ := newRepo(t)

	_, err := repo.GetExperiment(context.Background(), "missing")
	require.ErrorAs(t, err, &experiment.ErrNotFound{})

	err = repo.UpdateExperiment(context.Background(), experiment.Experiment{ID: "missing"})
	require.ErrorAs(t, err, &experiment.ErrNotFound{})
}
