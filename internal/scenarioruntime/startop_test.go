//nolint:goconst // test data deliberately reuses stable lifecycle fixtures.
package scenarioruntime

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/vrooli/internal/testenv"
)

// These assignments intentionally pin the domain and terminal-transition
// boundary to the closed status type rather than an interchangeable string.
var _ StartOperationStatus = StartOperationStatusRunning
var _ StartOperationStatus = (StartOperation{}).Status
var _ func(*StartOperation, StartOperationStatus, string, string, time.Time) error = (*StartOperation).finish

func TestStartOperationLifecycleAndSupersede(t *testing.T) {
	ctx := context.Background()
	clk := testenv.NewClock(time.Date(2026, 7, 1, 12, 0, 0, 0, time.UTC))
	store := testenv.NewSQLiteStore(t, "runtime.db", func(path string) (*SQLiteStore, error) {
		return NewSQLiteStore(context.Background(), Config{DBPath: path, Clock: clk})
	})

	pid := 4242
	first, err := store.BeginStartOperation(ctx, StartOperation{
		Scenario:     "alpha",
		Operation:    "start",
		InitiatorPID: &pid,
	})
	if err != nil {
		t.Fatalf("BeginStartOperation() error = %v", err)
	}
	if first.OperationID == "" || first.Status != StartOperationStatusRunning {
		t.Fatalf("first = %+v, want running with generated id", first)
	}
	if first.Variant != DefaultVariant {
		t.Fatalf("variant = %q, want %q", first.Variant, DefaultVariant)
	}

	// Update: current step + steps json round-trip.
	first.CurrentStep = "develop"
	first.DependencyCurrent = "beta"
	first.DependencyIndex = 2
	first.DependencyTotal = 3
	ended := clk.Now()
	first.WithSteps([]StartOperationStep{
		{Name: "setup", Status: StartStepDone, StartedAt: clk.Now(), EndedAt: &ended},
		{Name: "develop", Status: StartStepRunning, StartedAt: clk.Now(), Evidence: map[string]string{"component": "api"}},
	})
	if _, err := store.UpdateStartOperation(ctx, first); err != nil {
		t.Fatalf("UpdateStartOperation() error = %v", err)
	}
	got, err := store.GetLatestStartOperation(ctx, "alpha", "")
	if err != nil {
		t.Fatalf("GetLatestStartOperation() error = %v", err)
	}
	if got.CurrentStep != "develop" || got.DependencyCurrent != "beta" || got.DependencyIndex != 2 || got.DependencyTotal != 3 {
		t.Fatalf("got = %+v, want develop step with dependency 2/3", got)
	}
	steps := got.Steps()
	if len(steps) != 2 || steps[0].Name != "setup" || steps[0].Status != StartStepDone || steps[1].Status != StartStepRunning {
		t.Fatalf("steps = %+v, want [setup done, develop running]", steps)
	}
	if got.InitiatorPID == nil || *got.InitiatorPID != pid {
		t.Fatalf("initiator pid = %v, want %d", got.InitiatorPID, pid)
	}

	// A second begin supersedes the still-running first record.
	clk.Advance(time.Minute)
	second, err := store.BeginStartOperation(ctx, StartOperation{Scenario: "alpha", Operation: "restart"})
	if err != nil {
		t.Fatalf("BeginStartOperation(second) error = %v", err)
	}
	latest, err := store.GetLatestStartOperation(ctx, "alpha", "live")
	if err != nil {
		t.Fatalf("GetLatestStartOperation(after second) error = %v", err)
	}
	if latest.OperationID != second.OperationID {
		t.Fatalf("latest = %s, want the new operation %s", latest.OperationID, second.OperationID)
	}
	old, err := store.getStartOperation(ctx, first.OperationID)
	if err != nil {
		t.Fatalf("getStartOperation(first) error = %v", err)
	}
	if old.Status != StartOperationStatusAbandoned || old.FinishedAt == nil {
		t.Fatalf("superseded record = %+v, want abandoned with finished_at", old)
	}
	oldSteps := old.Steps()
	if len(oldSteps) != 2 || oldSteps[1].Status != StartStepFailed || oldSteps[1].Evidence["component"] != "api" ||
		oldSteps[1].Evidence["stage"] != "develop" || oldSteps[1].Evidence["category"] != "abandoned" {
		t.Fatalf("superseded steps = %+v, want the current step sealed with its evidence", oldSteps)
	}
}

func TestStartOperationFinishTransitions(t *testing.T) {
	at := time.Date(2026, 7, 1, 8, 30, 0, 0, time.FixedZone("operator", -4*60*60))
	cases := []struct {
		name    string
		status  StartOperationStatus
		verdict string
		reason  string
	}{
		{name: "succeeded", status: StartOperationStatusSucceeded, verdict: "healthy"},
		{name: "failed", status: StartOperationStatusFailed, reason: "dependency failed"},
		{name: "abandoned", status: StartOperationStatusAbandoned, reason: "initiator exited"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			op := StartOperation{
				Status: StartOperationStatusRunning, CurrentStep: "develop",
				DependencyCurrent: "beta", DependencyIndex: 1, DependencyTotal: 2,
			}
			if err := op.finish(tc.status, tc.verdict, tc.reason, at); err != nil {
				t.Fatalf("finish(%q): %v", tc.status, err)
			}
			if op.Status != tc.status || op.Verdict != tc.verdict || op.Error != tc.reason {
				t.Fatalf("terminal outcome = %+v", op)
			}
			if op.UpdatedAt.Location() != time.UTC || !op.UpdatedAt.Equal(at) || op.FinishedAt == nil || !op.FinishedAt.Equal(at) {
				t.Fatalf("terminal timestamps = updated:%v finished:%v, want UTC %v", op.UpdatedAt, op.FinishedAt, at)
			}
			if op.CurrentStep != "develop" || op.DependencyCurrent != "beta" || op.DependencyIndex != 1 || op.DependencyTotal != 2 {
				t.Fatalf("terminal transition discarded diagnostic progress: %+v", op)
			}
			if err := op.finish(StartOperationStatusSucceeded, "healthy", "", at.Add(time.Second)); !errors.Is(err, ErrNotFound) {
				t.Fatalf("terminal-to-terminal transition = %v, want ErrNotFound", err)
			}
			if op.Status != tc.status || !op.FinishedAt.Equal(at) {
				t.Fatalf("rejected transition mutated terminal record: %+v", op)
			}
		})
	}

	op := StartOperation{Status: StartOperationStatusRunning}
	if err := op.finish(StartOperationStatusRunning, "", "", at); err == nil {
		t.Fatal("finish with running status succeeded; want a nonterminal status rejected")
	}
	if op.Status != StartOperationStatusRunning || op.FinishedAt != nil {
		t.Fatalf("invalid transition mutated running record: %+v", op)
	}
}

func TestStartOperationStatusWireCompatibility(t *testing.T) {
	for _, status := range []StartOperationStatus{
		StartOperationStatusRunning,
		StartOperationStatusSucceeded,
		StartOperationStatusFailed,
		StartOperationStatusAbandoned,
	} {
		encoded, err := json.Marshal(status)
		if err != nil {
			t.Fatalf("marshal status %q: %v", status, err)
		}
		if string(encoded) != `"`+string(status)+`"` {
			t.Errorf("status %q encoded as %s; want legacy string", status, encoded)
		}
		var decoded StartOperationStatus
		if err := json.Unmarshal(encoded, &decoded); err != nil || decoded != status {
			t.Errorf("decode status %q = %q, %v", status, decoded, err)
		}
	}

	// Rows written before the named type stored plain status text. The exported
	// record remains able to decode that legacy JSON representation.
	var legacy StartOperation
	if err := json.Unmarshal([]byte(`{"Status":"abandoned"}`), &legacy); err != nil {
		t.Fatalf("decode legacy status: %v", err)
	}
	if legacy.Status != StartOperationStatusAbandoned {
		t.Fatalf("legacy status = %q, want abandoned", legacy.Status)
	}
}

func TestStartOperationAbandonSealsCurrentStepCompatibility(t *testing.T) {
	at := time.Date(2026, 7, 1, 12, 0, 0, 0, time.UTC)
	cases := []struct {
		name         string
		currentStep  string
		steps        []StartOperationStep
		stepsJSON    string
		wantName     string
		wantStage    string
		wantEvidence string
	}{
		{
			name: "running step retains existing evidence", currentStep: "develop", wantName: "develop", wantStage: "develop",
			steps:        []StartOperationStep{{Name: "develop", Status: StartStepRunning, StartedAt: at.Add(-time.Minute), Evidence: map[string]string{"component": "api"}}},
			wantEvidence: "api",
		},
		{name: "stop maps to cleanup stage", currentStep: "stop", wantName: "stop", wantStage: "cleanup_runtime"},
		{name: "legacy record without step maps to preparation", wantName: "preparation", wantStage: "preparation"},
		{name: "corrupt progress still records outcome", currentStep: "setup", stepsJSON: "{", wantName: "setup", wantStage: "setup"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			op := StartOperation{Status: StartOperationStatusRunning, CurrentStep: tc.currentStep, StepsJSON: tc.stepsJSON}
			if len(tc.steps) != 0 {
				op.WithSteps(tc.steps)
			}
			if err := op.abandon("initiator interrupted", at); err != nil {
				t.Fatalf("abandon: %v", err)
			}
			steps := op.Steps()
			if op.Status != StartOperationStatusAbandoned || op.Error != "initiator interrupted" || op.FinishedAt == nil {
				t.Fatalf("abandoned operation = %+v", op)
			}
			if op.CurrentStep != tc.currentStep {
				t.Fatalf("current step = %q, want preserved %q", op.CurrentStep, tc.currentStep)
			}
			if len(steps) != 1 || steps[0].Name != tc.wantName || steps[0].Status != StartStepFailed {
				t.Fatalf("abandoned steps = %+v, want one failed %q step", steps, tc.wantName)
			}
			if steps[0].Evidence["stage"] != tc.wantStage || steps[0].Evidence["category"] != "abandoned" || steps[0].Evidence["component"] != tc.wantEvidence {
				t.Fatalf("abandoned evidence = %+v, want stage %q and preserved component %q", steps[0].Evidence, tc.wantStage, tc.wantEvidence)
			}
			if steps[0].EndedAt == nil || !steps[0].EndedAt.Equal(at) {
				t.Fatalf("abandoned step end = %v, want %v", steps[0].EndedAt, at)
			}
		})
	}
}

func TestStartOperationAbandonAndTerminalPruning(t *testing.T) {
	ctx := context.Background()
	clk := testenv.NewClock(time.Date(2026, 7, 1, 12, 0, 0, 0, time.UTC))
	store := testenv.NewSQLiteStore(t, "runtime.db", func(path string) (*SQLiteStore, error) {
		return NewSQLiteStore(context.Background(), Config{DBPath: path, Clock: clk})
	})

	op, err := store.BeginStartOperation(ctx, StartOperation{Scenario: "alpha"})
	if err != nil {
		t.Fatalf("BeginStartOperation() error = %v", err)
	}
	op.CurrentStep = "develop"
	op.WithSteps([]StartOperationStep{{
		Name: "develop", Status: StartStepRunning, StartedAt: op.StartedAt,
		Evidence: map[string]string{"component": "api"},
	}})
	if _, err := store.UpdateStartOperation(ctx, op); err != nil {
		t.Fatalf("UpdateStartOperation() before abandon: %v", err)
	}
	abandoned, err := store.MarkStartOperationAbandoned(ctx, op.OperationID, "initiator interrupted")
	if err != nil {
		t.Fatalf("MarkStartOperationAbandoned() error = %v", err)
	}
	if abandoned.Status != StartOperationStatusAbandoned || abandoned.Error != "initiator interrupted" {
		t.Fatalf("abandoned = %+v", abandoned)
	}
	if !abandoned.IsTerminal() {
		t.Fatal("abandoned must be terminal")
	}
	steps := abandoned.Steps()
	if len(steps) != 1 || steps[0].Status != StartStepFailed {
		t.Fatalf("abandoned steps = %+v, want the in-flight step failed", steps)
	}
	if steps[0].Evidence["component"] != "api" || steps[0].Evidence["stage"] != "develop" || steps[0].Evidence["category"] != "abandoned" {
		t.Fatalf("abandoned step evidence = %+v, want existing and typed evidence", steps[0].Evidence)
	}
	// Abandoning a non-running record is a no-op error.
	if _, err := store.MarkStartOperationAbandoned(ctx, op.OperationID, "again"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("second abandon error = %v, want ErrNotFound", err)
	}

	// Terminal history is pruned to StartOperationKeepTerminal.
	for i := 0; i < StartOperationKeepTerminal+3; i++ {
		clk.Advance(time.Minute)
		next, err := store.BeginStartOperation(ctx, StartOperation{Scenario: "alpha"})
		if err != nil {
			t.Fatalf("BeginStartOperation(%d) error = %v", i, err)
		}
		next.Status = StartOperationStatusSucceeded
		now := clk.Now()
		next.FinishedAt = &now
		if _, err := store.UpdateStartOperation(ctx, next); err != nil {
			t.Fatalf("UpdateStartOperation(%d) error = %v", i, err)
		}
	}
	clk.Advance(time.Minute)
	if _, err := store.BeginStartOperation(ctx, StartOperation{Scenario: "alpha"}); err != nil {
		t.Fatalf("BeginStartOperation(final) error = %v", err)
	}
	var count int
	if err := store.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM runtime_start_operations WHERE scenario = 'alpha' AND status != ?`, StartOperationStatusRunning).Scan(&count); err != nil {
		t.Fatalf("count terminal: %v", err)
	}
	if count > StartOperationKeepTerminal {
		t.Fatalf("terminal records = %d, want ≤ %d", count, StartOperationKeepTerminal)
	}
}

// TestUpdateStartOperationDoesNotResurrectTerminalRecord proves terminal
// records are immutable: a flush racing the signal-handler abandon (or a
// takeover's supersede) gets ErrNotFound instead of rewriting the record
// back to running.
func TestUpdateStartOperationDoesNotResurrectTerminalRecord(t *testing.T) {
	ctx := context.Background()
	clk := testenv.NewClock(time.Date(2026, 7, 1, 12, 0, 0, 0, time.UTC))
	store := testenv.NewSQLiteStore(t, "runtime.db", func(path string) (*SQLiteStore, error) {
		return NewSQLiteStore(context.Background(), Config{DBPath: path, Clock: clk})
	})

	op, err := store.BeginStartOperation(ctx, StartOperation{Scenario: "alpha"})
	if err != nil {
		t.Fatalf("BeginStartOperation() error = %v", err)
	}
	if _, err := store.MarkStartOperationAbandoned(ctx, op.OperationID, "start interrupted (signal)"); err != nil {
		t.Fatalf("MarkStartOperationAbandoned() error = %v", err)
	}

	// The orchestration goroutine's late flush still carries status=running.
	op.Status = StartOperationStatusRunning
	op.CurrentStep = "develop"
	if _, err := store.UpdateStartOperation(ctx, op); !errors.Is(err, ErrNotFound) {
		t.Fatalf("UpdateStartOperation(after abandon) error = %v, want ErrNotFound", err)
	}
	got, err := store.GetLatestStartOperation(ctx, "alpha", "")
	if err != nil {
		t.Fatalf("GetLatestStartOperation() error = %v", err)
	}
	if got.Status != StartOperationStatusAbandoned || got.Error != "start interrupted (signal)" {
		t.Fatalf("got = %+v, want abandoned with signal reason preserved", got)
	}
	if got.CurrentStep == "develop" {
		t.Fatal("late flush must not modify a terminal record")
	}
}

func TestPhaseDurationEstimatesSmoothedAndPruned(t *testing.T) {
	ctx := context.Background()
	clk := testenv.NewClock(time.Date(2026, 7, 1, 12, 0, 0, 0, time.UTC))
	store := testenv.NewSQLiteStore(t, "runtime.db", func(path string) (*SQLiteStore, error) {
		return NewSQLiteStore(context.Background(), Config{DBPath: path, Clock: clk})
	})

	// No history → empty map, never a fabricated number.
	estimates, err := store.PhaseDurationEstimates(ctx, "alpha", "")
	if err != nil {
		t.Fatalf("PhaseDurationEstimates() error = %v", err)
	}
	if len(estimates) != 0 {
		t.Fatalf("estimates = %v, want empty with no history", estimates)
	}

	for _, d := range []time.Duration{2 * time.Second, 4 * time.Second} {
		clk.Advance(time.Second)
		if err := store.RecordPhaseDuration(ctx, "alpha", "", "setup", d); err != nil {
			t.Fatalf("RecordPhaseDuration() error = %v", err)
		}
	}
	estimates, err = store.PhaseDurationEstimates(ctx, "alpha", "live")
	if err != nil {
		t.Fatalf("PhaseDurationEstimates() error = %v", err)
	}
	if got := estimates["setup"]; got != 3*time.Second {
		t.Fatalf("setup estimate = %v, want 3s mean", got)
	}
	if _, ok := estimates["develop"]; ok {
		t.Fatal("develop must be absent without history")
	}

	// History is pruned to the last PhaseDurationKeep entries.
	for i := 0; i < PhaseDurationKeep+5; i++ {
		clk.Advance(time.Second)
		if err := store.RecordPhaseDuration(ctx, "alpha", "", "develop", time.Duration(i+1)*time.Second); err != nil {
			t.Fatalf("RecordPhaseDuration(develop %d) error = %v", i, err)
		}
	}
	var count int
	if err := store.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM runtime_phase_durations WHERE scenario = 'alpha' AND phase = 'develop'`).Scan(&count); err != nil {
		t.Fatalf("count durations: %v", err)
	}
	if count != PhaseDurationKeep {
		t.Fatalf("duration rows = %d, want %d", count, PhaseDurationKeep)
	}

	if err := store.RecordPhaseDuration(ctx, "", "", "setup", time.Second); err == nil {
		t.Fatal("expected error for missing scenario")
	}
	if err := store.RecordPhaseDuration(ctx, "alpha", "", "setup", -time.Second); err == nil {
		t.Fatal("expected error for negative duration")
	}
}

func TestStartTimingSummariesIncludeScenarioAndFleetTail(t *testing.T) {
	ctx := context.Background()
	clk := testenv.NewClock(time.Date(2026, 7, 1, 12, 0, 0, 0, time.UTC))
	store := testenv.NewSQLiteStore(t, "runtime.db", func(path string) (*SQLiteStore, error) {
		return NewSQLiteStore(context.Background(), Config{DBPath: path, Clock: clk})
	})

	writeTerminal := func(scenario, operation string, setup, health time.Duration) {
		op, err := store.BeginStartOperation(ctx, StartOperation{Scenario: scenario, Operation: operation})
		if err != nil {
			t.Fatalf("BeginStartOperation(%s): %v", scenario, err)
		}
		start := clk.Now()
		setupEnd := start.Add(setup)
		healthEnd := setupEnd.Add(health)
		op.WithSteps([]StartOperationStep{
			{Name: "setup", Status: StartStepDone, StartedAt: start, EndedAt: &setupEnd},
			{Name: "health", Status: StartStepDone, StartedAt: setupEnd, EndedAt: &healthEnd},
		})
		op.Status = StartOperationStatusSucceeded
		op.FinishedAt = &healthEnd
		clk.Advance(time.Second)
		if _, err := store.UpdateStartOperation(ctx, op); err != nil {
			t.Fatalf("UpdateStartOperation(%s): %v", scenario, err)
		}
	}

	writeTerminal("alpha", "start", time.Second, 2*time.Second)
	writeTerminal("alpha", "restart", 3*time.Second, 4*time.Second)
	writeTerminal("beta", "start", 5*time.Second, 6*time.Second)

	rows, err := store.StartTimingSummaries(ctx, "")
	if err != nil {
		t.Fatalf("StartTimingSummaries(): %v", err)
	}
	find := func(scope, operation, step string) StartTimingSummary {
		for _, row := range rows {
			if row.Scenario == scope && row.Operation == operation && row.Step == step {
				return row
			}
		}
		t.Fatalf("missing timing row %s/%s/%s: %+v", scope, operation, step, rows)
		return StartTimingSummary{}
	}
	alphaSetup := find("alpha", "start", "setup")
	if alphaSetup.Count != 1 || alphaSetup.MeanMS != 1000 || alphaSetup.P50MS != 1000 || alphaSetup.P90MS != 1000 {
		t.Fatalf("alpha setup = %+v, want one 1000ms sample", alphaSetup)
	}
	fleetHealth := find("fleet", "start", "health")
	if fleetHealth.Count != 2 || fleetHealth.MeanMS != 4000 || fleetHealth.P50MS != 4000 || fleetHealth.P90MS != 5600 {
		t.Fatalf("fleet start health = %+v, want [2s, 6s] interpolation", fleetHealth)
	}

	filtered, err := store.StartTimingSummaries(ctx, "alpha")
	if err != nil {
		t.Fatalf("StartTimingSummaries(alpha): %v", err)
	}
	for _, row := range filtered {
		if row.Scenario != "alpha" {
			t.Fatalf("filtered row = %+v, want alpha only", row)
		}
	}

	windowed, err := store.StartTimingSummariesSince(ctx, "", time.Date(2026, 7, 1, 12, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("StartTimingSummariesSince(): %v", err)
	}
	if len(windowed) == 0 {
		t.Fatal("StartTimingSummariesSince() returned no rows after the window")
	}
	future, err := store.StartTimingSummariesSince(ctx, "", time.Date(2026, 7, 2, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("StartTimingSummariesSince(future): %v", err)
	}
	if len(future) != 0 {
		t.Fatalf("future timing window returned rows: %+v", future)
	}
}

func TestGetLatestStartOperationNotFound(t *testing.T) {
	ctx := context.Background()
	store := testenv.NewSQLiteStore(t, "runtime.db", func(path string) (*SQLiteStore, error) {
		return NewSQLiteStore(context.Background(), Config{DBPath: path, Clock: testenv.NewClock(time.Date(2026, 7, 1, 12, 0, 0, 0, time.UTC))})
	})
	if _, err := store.GetLatestStartOperation(ctx, "ghost", ""); !errors.Is(err, ErrNotFound) {
		t.Fatalf("error = %v, want ErrNotFound", err)
	}
	if _, err := store.BeginStartOperation(ctx, StartOperation{}); err == nil {
		t.Fatal("expected error for missing scenario")
	}
	if _, err := store.UpdateStartOperation(ctx, StartOperation{OperationID: "missing"}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("update missing error = %v, want ErrNotFound", err)
	}
}

// The provenance columns land on databases that already exist — including a
// 60MB registry with a hundred days of history — so the migration path is the
// one that must not be assumed to work.
func TestSchemaMigrationAddsInitiatorProvenanceToExistingDatabase(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "runtime.db")

	// Build a database at the previous version by removing the new columns
	// from the current shape, so the fixture cannot silently drift from the
	// real v7 schema the way a hand-copied DDL literal would.
	raw, err := sql.Open("sqlite", buildDSN(dbPath))
	if err != nil {
		t.Fatalf("open raw sqlite: %v", err)
	}
	if _, err := raw.ExecContext(ctx, schemaSQL); err != nil {
		t.Fatalf("apply schema: %v", err)
	}
	for _, column := range []string{"initiator_argv", "initiator_parent_pid", "initiator_parent_argv", "initiator_scope"} {
		if _, err := raw.ExecContext(ctx, "ALTER TABLE runtime_start_operations DROP COLUMN "+column); err != nil {
			t.Fatalf("drop %s to simulate v7: %v", column, err)
		}
	}
	// A pre-existing row proves the migration preserves history rather than
	// recreating the table.
	if _, err := raw.ExecContext(ctx, `
INSERT INTO runtime_start_operations (operation_id, scenario, variant, operation, status, started_at, updated_at)
VALUES ('startop-legacy', 'alpha', 'live', 'start', 'succeeded', '2026-05-01T12:00:00Z', '2026-05-01T12:00:00Z')`); err != nil {
		t.Fatalf("insert legacy row: %v", err)
	}
	if _, err := raw.ExecContext(ctx, "PRAGMA user_version = 7"); err != nil {
		t.Fatalf("stamp v7: %v", err)
	}
	if err := raw.Close(); err != nil {
		t.Fatalf("close raw sqlite: %v", err)
	}

	clk := testenv.NewClock(time.Date(2026, 5, 9, 12, 0, 0, 0, time.UTC))
	store, err := NewSQLiteStore(ctx, Config{DBPath: dbPath, Clock: clk})
	if err != nil {
		t.Fatalf("NewSQLiteStore on a v7 database: %v", err)
	}
	defer store.Close()

	version, err := readSchemaVersion(ctx, store.db)
	if err != nil {
		t.Fatalf("readSchemaVersion: %v", err)
	}
	if version != SchemaVersion {
		t.Fatalf("schema version = %d, want %d", version, SchemaVersion)
	}

	// History survived.
	legacy, err := store.getStartOperation(ctx, "startop-legacy")
	if err != nil {
		t.Fatalf("read migrated legacy row: %v", err)
	}
	if legacy.Scenario != "alpha" || legacy.InitiatorArgv != "" {
		t.Fatalf("legacy row = %+v, want preserved with empty provenance", legacy)
	}

	// And new writes carry provenance.
	pid, parent := 4242, 4241
	if _, err := store.BeginStartOperation(ctx, StartOperation{
		Scenario: "alpha", InitiatorPID: &pid, InitiatorArgv: "vrooli scenario start alpha",
		InitiatorParentPID: &parent, InitiatorParentArgv: "bash -c ...", InitiatorScope: "/user.slice/pane.scope",
	}); err != nil {
		t.Fatalf("BeginStartOperation after migration: %v", err)
	}
	got, err := store.GetLatestStartOperation(ctx, "alpha", "live")
	if err != nil {
		t.Fatalf("GetLatestStartOperation: %v", err)
	}
	if got.InitiatorArgv != "vrooli scenario start alpha" || got.InitiatorScope != "/user.slice/pane.scope" {
		t.Fatalf("provenance = %+v, want the recorded initiator", got)
	}
}

// Re-running the step must be safe: it executes against live registries and a
// half-applied migration would otherwise wedge every future open.
func TestStartOperationProvenanceMigrationIsIdempotent(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "runtime.db")
	raw, err := sql.Open("sqlite", buildDSN(dbPath))
	if err != nil {
		t.Fatalf("open raw sqlite: %v", err)
	}
	defer raw.Close()
	if _, err := raw.ExecContext(ctx, schemaSQL); err != nil {
		t.Fatalf("apply schema: %v", err)
	}
	// Columns are already present; the step must treat that as done.
	for attempt := range 2 {
		if err := addStartOperationProvenance(ctx, raw); err != nil {
			t.Fatalf("addStartOperationProvenance attempt %d: %v", attempt+1, err)
		}
	}
}

func TestBeginStartOperationBoundsInitiatorText(t *testing.T) {
	ctx := context.Background()
	store := testenv.NewSQLiteStore(t, "runtime.db", func(path string) (*SQLiteStore, error) {
		return NewSQLiteStore(context.Background(), Config{DBPath: path, Clock: testenv.NewClock(time.Date(2026, 5, 9, 12, 0, 0, 0, time.UTC))})
	})

	// Agent-driven command lines run to kilobytes; the record is forensics,
	// not a transcript.
	huge := strings.Repeat("x", InitiatorTextLimit*3)
	pid := 4242
	if _, err := store.BeginStartOperation(ctx, StartOperation{
		Scenario: "alpha", InitiatorPID: &pid, InitiatorArgv: huge, InitiatorParentArgv: huge,
	}); err != nil {
		t.Fatalf("BeginStartOperation: %v", err)
	}
	got, err := store.GetLatestStartOperation(ctx, "alpha", "live")
	if err != nil {
		t.Fatalf("GetLatestStartOperation: %v", err)
	}
	if len(got.InitiatorArgv) > InitiatorTextLimit+len("…(truncated)") {
		t.Fatalf("argv length = %d, want bounded", len(got.InitiatorArgv))
	}
	if !strings.HasSuffix(got.InitiatorArgv, "(truncated)") {
		t.Fatalf("truncated argv must say so, got %q", got.InitiatorArgv[len(got.InitiatorArgv)-20:])
	}
}

func TestStartOperationFenceLinkIsWriteOnceAndOnlyForRunningAttempt(t *testing.T) {
	ctx := context.Background()
	store, err := NewSQLiteStore(ctx, Config{HomeDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	op, err := store.BeginStartOperation(ctx, StartOperation{Scenario: "alpha", Variant: "live"})
	if err != nil {
		t.Fatalf("BeginStartOperation: %v", err)
	}
	if err := store.SetStartOperationFenceOperationID(ctx, op.OperationID, "fence-a"); err != nil {
		t.Fatalf("set first fence link: %v", err)
	}
	if err := store.SetStartOperationFenceOperationID(ctx, op.OperationID, "fence-a"); err != nil {
		t.Fatalf("repeat same fence link: %v", err)
	}
	if err := store.SetStartOperationFenceOperationID(ctx, op.OperationID, "fence-b"); err == nil {
		t.Fatal("replacing an existing fence link succeeded")
	}
	got, err := store.GetLatestStartOperation(ctx, "alpha", "live")
	if err != nil {
		t.Fatal(err)
	}
	if got.FenceOperationID != "fence-a" {
		t.Fatalf("fence link = %q, want fence-a", got.FenceOperationID)
	}

	op.Status = StartOperationStatusFailed
	if _, err := store.UpdateStartOperation(ctx, op); err != nil {
		t.Fatalf("terminalize attempt: %v", err)
	}
	if err := store.SetStartOperationFenceOperationID(ctx, op.OperationID, "fence-b"); err == nil {
		t.Fatal("terminal attempt accepted a new fence link")
	}
	got, err = store.GetLatestStartOperation(ctx, "alpha", "live")
	if err != nil || got.FenceOperationID != "fence-a" {
		t.Fatalf("terminal attempt/link = %+v, err=%v; want preserved fence-a", got, err)
	}
}

func TestStartOperationFenceLinkMigrationPreservesLegacyRows(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "runtime.db")
	store, err := NewSQLiteStore(ctx, Config{DBPath: dbPath})
	if err != nil {
		t.Fatalf("open fresh store: %v", err)
	}
	legacy, err := store.BeginStartOperation(ctx, StartOperation{Scenario: "alpha", OperationID: "legacy-attempt"})
	if err != nil {
		t.Fatalf("seed legacy attempt: %v", err)
	}
	legacy.Status = StartOperationStatusFailed
	if _, err := store.UpdateStartOperation(ctx, legacy); err != nil {
		t.Fatalf("terminalize legacy attempt before migration: %v", err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	raw, err := sql.Open("sqlite", buildDSN(dbPath))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := raw.ExecContext(ctx, `ALTER TABLE runtime_start_operations DROP COLUMN fence_operation_id`); err != nil {
		_ = raw.Close()
		t.Fatalf("make v14 schema fixture: %v", err)
	}
	if _, err := raw.ExecContext(ctx, `PRAGMA user_version = 14`); err != nil {
		_ = raw.Close()
		t.Fatal(err)
	}
	if err := raw.Close(); err != nil {
		t.Fatal(err)
	}
	migrated, err := NewSQLiteStore(ctx, Config{DBPath: dbPath})
	if err != nil {
		t.Fatalf("migrate v14 store: %v", err)
	}
	defer migrated.Close()
	got, err := migrated.GetLatestStartOperation(ctx, "alpha", "live")
	if err != nil {
		t.Fatal(err)
	}
	if got.OperationID != legacy.OperationID || got.Status != StartOperationStatusFailed || got.FenceOperationID != "" {
		t.Fatalf("migrated legacy attempt = %+v; want preserved terminal with empty fence link", got)
	}
	if err := migrated.SetStartOperationFenceOperationID(ctx, got.OperationID, "recovered-only-when-proven"); err == nil {
		t.Fatal("migration made a terminal/unknown old attempt linkable")
	}
	if err := addStartOperationFenceLink(ctx, migrated.db); err != nil {
		t.Fatalf("migration idempotence: %v", err)
	}
}
