package scenarioruntime

import (
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"testing"
	"time"
)

type houseClock struct{ at time.Time }

func (c *houseClock) Now() time.Time { return c.at }

func openHouseStore(t *testing.T) (*SQLiteStore, *houseClock) {
	t.Helper()
	now := &houseClock{at: time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)}
	store, err := NewSQLiteStore(t.Context(), Config{DBPath: filepath.Join(t.TempDir(), "runtime.db"), Clock: now})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	return store, now
}

func engineByName(t *testing.T, store *SQLiteStore, name string) EngineState {
	t.Helper()
	states, err := store.ListEngineStates(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for _, state := range states {
		if state.Engine == name {
			return state
		}
	}
	t.Fatalf("no state for %s in %+v", name, states)
	return EngineState{}
}

func TestEngineStateKeepsTheNewestObservationAndWhenItChanged(t *testing.T) {
	store, now := openHouseStore(t)
	yes, no := true, false
	record := func(at time.Time, running bool, healthy *bool) {
		t.Helper()
		if err := store.RecordEngineState(t.Context(), EngineState{Engine: "postgres", Installed: true, Running: running, Healthy: healthy, ObservedAt: at}); err != nil {
			t.Fatal(err)
		}
	}
	start := now.at
	record(start, true, &yes)
	record(start.Add(time.Minute), true, &yes)
	if got := engineByName(t, store, "postgres"); !got.ChangedAt.Equal(start) || !got.ObservedAt.Equal(start.Add(time.Minute)) {
		t.Fatalf("same state seen twice: %+v", got)
	}
	record(start.Add(2*time.Minute), true, &no)
	record(start.Add(90*time.Second), true, &yes) // a sweep that began earlier and finished later
	got := engineByName(t, store, "postgres")
	if got.Healthy == nil || *got.Healthy || !got.ChangedAt.Equal(start.Add(2*time.Minute)) {
		t.Fatalf("an older observation replaced a newer one: %+v", got)
	}
}

func TestEngineSleepsOnlyWhenItsGraceIsOverAndNoUserRuns(t *testing.T) {
	store, now := openHouseStore(t)
	ctx := t.Context()
	claim := func(users ...string) bool {
		t.Helper()
		ok, err := store.ClaimEngineSleep(ctx, "ollama", users)
		if err != nil {
			t.Fatal(err)
		}
		return ok
	}
	if err := store.RecordEngineState(ctx, EngineState{Engine: "ollama", Installed: true, Running: true}); err != nil {
		t.Fatal(err)
	}
	if claim() {
		t.Fatal("an engine nobody has watched yet was put to sleep")
	}
	if err := store.ExtendEngineIdle(ctx, []string{"ollama"}, now.at.Add(EngineIdleGrace)); err != nil {
		t.Fatal(err)
	}
	if err := store.ExtendEngineIdle(ctx, []string{"ollama"}, now.at); err != nil {
		t.Fatal(err)
	}
	if claim() {
		t.Fatal("put to sleep inside its grace")
	}
	now.at = now.at.Add(EngineIdleGrace)
	if _, err := store.CreateInstance(ctx, Instance{InstanceID: "i1", Scenario: "reader", Phase: "api"}); err != nil {
		t.Fatal(err)
	}
	if claim("reader") {
		t.Fatal("put to sleep under a running app")
	}
	if !claim("other-app") {
		t.Fatal("nobody uses it and its grace is over, so it should sleep")
	}
	if claim("other-app") {
		t.Fatal("two callers claimed the same sleep")
	}
}

func TestStartingAnEngineAndPuttingItToSleepExcludeEachOther(t *testing.T) {
	store, now := openHouseStore(t)
	ctx := t.Context()
	if err := store.RecordEngineState(ctx, EngineState{Engine: "redis", Installed: true, Running: true}); err != nil {
		t.Fatal(err)
	}
	if err := store.ExtendEngineIdle(ctx, []string{"redis"}, now.at); err != nil {
		t.Fatal(err)
	}
	if ok, err := store.ClaimEngineSleep(ctx, "redis", nil); err != nil || !ok {
		t.Fatalf("claim = %t, %v", ok, err)
	}
	if err := store.RequireEngineAwake(ctx, "redis"); !errors.Is(err, ErrEngineStopping) {
		t.Fatalf("a start during the stop = %v, want ErrEngineStopping", err)
	}
	now.at = now.at.Add(EngineStopLimit)
	if err := store.RequireEngineAwake(ctx, "redis"); err != nil {
		t.Fatalf("a stop that never reported back must not block a start for ever: %v", err)
	}
	if ok, err := store.ClaimEngineSleep(ctx, "redis", nil); err != nil || ok {
		t.Fatalf("claimed %t (%v) right after someone asked for it", ok, err)
	}
}

func TestEngineClaimSeesAnAppThatIsOnlyStarting(t *testing.T) {
	store, now := openHouseStore(t)
	ctx := t.Context()
	if err := store.RecordEngineState(ctx, EngineState{Engine: "redis", Installed: true, Running: true}); err != nil {
		t.Fatal(err)
	}
	if err := store.ExtendEngineIdle(ctx, []string{"redis"}, now.at); err != nil {
		t.Fatal(err)
	}
	if _, err := store.db.ExecContext(ctx, `INSERT INTO runtime_start_operations (operation_id, scenario, status, started_at, updated_at) VALUES ('o1', 'reader', ?, ?, ?)`,
		StartOperationStatusRunning, formatTime(now.at), formatTime(now.at)); err != nil {
		t.Fatal(err)
	}
	if ok, err := store.ClaimEngineSleep(ctx, "redis", []string{"reader"}); err != nil || ok {
		t.Fatalf("claimed %t (%v) while an app that needs it is starting", ok, err)
	}
}

func TestAppUseAddsUpPerDayAndKeepsTheLastOpening(t *testing.T) {
	store, now := openHouseStore(t)
	ctx := t.Context()
	add := func(at time.Time, sample AppUseSample) {
		t.Helper()
		sample.Scenario, sample.Seconds = "notes", 60
		if err := store.AddAppUse(ctx, at, []AppUseSample{sample}); err != nil {
			t.Fatal(err)
		}
	}
	add(now.at, AppUseSample{Open: true, Busy: true})
	add(now.at.Add(time.Minute), AppUseSample{Held: true, Busy: true})
	add(now.at.Add(2*time.Minute), AppUseSample{Busy: true})
	add(now.at.Add(3*time.Minute), AppUseSample{Busy: true, Unseen: true})
	add(now.at.Add(24*time.Hour), AppUseSample{})
	use, err := store.ListAppUse(ctx)
	if err != nil || len(use) != 2 {
		t.Fatalf("use = %+v, %v", use, err)
	}
	first := use[0]
	if first.Watched != 240 || first.Open != 60 || first.Held != 60 || first.BusyAlone != 60 || first.Unseen != 60 {
		t.Fatalf("first day = %+v", first)
	}
	if first.LastOpenedAt == nil || !first.LastOpenedAt.Equal(now.at) || use[1].LastOpenedAt != nil {
		t.Fatalf("last opened = %v and %v", first.LastOpenedAt, use[1].LastOpenedAt)
	}
	add(now.at.Add(AppUseRetention+48*time.Hour), AppUseSample{})
	if use, _ = store.ListAppUse(ctx); len(use) != 1 {
		t.Fatalf("days past the retention stayed: %+v", use)
	}
}

func TestOneDueTimeRunsOnceAndAskedRunsAreFree(t *testing.T) {
	store, now := openHouseStore(t)
	ctx := t.Context()
	due := now.at
	run, err := store.StartJobRun(ctx, JobRun{JobID: "backup", App: "notes", DueAt: &due})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.StartJobRun(ctx, JobRun{JobID: "backup", App: "notes", DueAt: &due}); !errors.Is(err, ErrJobRunExists) {
		t.Fatalf("second run for one due time = %v", err)
	}
	for range 2 {
		if _, err := store.StartJobRun(ctx, JobRun{JobID: "backup", App: "notes", Asked: true}); err != nil {
			t.Fatal(err)
		}
	}
	if err := store.FinishJobRun(ctx, run.RunID, JobDone, "ok"); err != nil {
		t.Fatal(err)
	}
	if err := store.FailUnfinishedClockRuns(ctx, "the supervisor stopped"); err != nil {
		t.Fatal(err)
	}
	runs, err := store.ListJobRuns(ctx, "backup", 0)
	if err != nil || len(runs) != 3 {
		t.Fatalf("runs = %+v, %v", runs, err)
	}
	for _, got := range runs {
		if want := map[bool]string{true: JobRunning, false: JobDone}[got.Asked]; got.Outcome != want {
			t.Fatalf("run %+v, want outcome %s", got, want)
		}
	}
	now.at = now.at.Add(time.Hour)
	for i := range maxJobRunsKept + 5 {
		now.at = now.at.Add(time.Second)
		if _, err := store.StartJobRun(ctx, JobRun{RunID: fmt.Sprintf("r%d", i), JobID: "backup", App: "notes", Asked: true}); err != nil {
			t.Fatal(err)
		}
	}
	if runs, _ = store.ListJobRuns(ctx, "backup", 1000); len(runs) != maxJobRunsKept || runs[0].RunID != fmt.Sprintf("r%d", maxJobRunsKept+4) {
		t.Fatalf("history holds %d runs, newest %s", len(runs), runs[0].RunID)
	}
}

func TestClockNeverMovesBack(t *testing.T) {
	store, now := openHouseStore(t)
	ctx := t.Context()
	if _, err := store.ClockCheckedUntil(ctx); !errors.Is(err, ErrNotFound) {
		t.Fatalf("a new clock = %v, want ErrNotFound", err)
	}
	for _, at := range []time.Time{now.at, now.at.Add(-time.Hour)} {
		if err := store.SetClockCheckedUntil(ctx, at); err != nil {
			t.Fatal(err)
		}
	}
	if got, err := store.ClockCheckedUntil(ctx); err != nil || !got.Equal(now.at) {
		t.Fatalf("checked until %v, %v", got, err)
	}
}

// A registry written by the previous format must come up with its rows intact
// and the new tables ready, and a reader must never be the one to migrate it.
func TestRegistryV17IsMigratedByAWriterOnly(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "runtime.db")
	old, err := schemaHistoryFS.ReadFile("schema_history/v17.sql")
	if err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", buildDSN(path))
	if err != nil {
		t.Fatal(err)
	}
	for _, statement := range []string{string(old), `PRAGMA user_version = 17`,
		`INSERT INTO runtime_instances (instance_id, scenario, generation, status, started_at, updated_at, schema_version)
VALUES ('kept', 'notes', 1, 'running', '2026-12-24T00:00:00.000000000Z', '2026-12-24T00:00:00.000000000Z', 17)`} {
		if _, err := db.ExecContext(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := NewSQLiteStore(ctx, Config{DBPath: path, ReadOnly: true}); !errors.Is(err, ErrRegistryOutdated) {
		t.Fatalf("reader on an old registry = %v, want ErrRegistryOutdated", err)
	}
	store, err := NewSQLiteStore(ctx, Config{DBPath: path})
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	instances, err := store.ListInstances(ctx, InstanceFilter{Scenario: "notes"})
	if err != nil || len(instances) != 1 {
		t.Fatalf("instances after migration = %+v, %v", instances, err)
	}
	if err := store.RecordEngineState(ctx, EngineState{Engine: "postgres"}); err != nil {
		t.Fatal(err)
	}
	reader, err := NewSQLiteStore(ctx, Config{DBPath: path, ReadOnly: true})
	if err != nil {
		t.Fatalf("reader after the migration: %v", err)
	}
	_ = reader.Close()
}

func TestTheStartAfterABootHappensOnceAndIsBelievedForALimitedTime(t *testing.T) {
	store, now := openHouseStore(t)
	ctx := t.Context()
	first, err := store.BeginBootStart(ctx, "boot-1")
	if err != nil || !first.UnderWay(now.at) {
		t.Fatalf("begin = %+v, %v", first, err)
	}
	now.at = now.at.Add(time.Minute)
	again, err := store.BeginBootStart(ctx, "boot-1") // the supervisor restarted in the middle
	if err != nil || !again.StartedAt.Equal(first.StartedAt) || !again.UnderWay(now.at) {
		t.Fatalf("resumed = %+v, %v", again, err)
	}
	if again.UnderWay(first.StartedAt.Add(BootStartLimit)) {
		t.Fatal("a start that never finished holds everybody up forever")
	}
	if err := store.FinishBootStart(ctx, "boot-1"); err != nil {
		t.Fatal(err)
	}
	if done, err := store.LatestBootStart(ctx); err != nil || done.UnderWay(now.at) || done.FinishedAt == nil {
		t.Fatalf("finished = %+v, %v", done, err)
	}
	if next, err := store.BeginBootStart(ctx, "boot-2"); err != nil || next.HostBootID != "boot-2" || !next.UnderWay(now.at) {
		t.Fatalf("next boot = %+v, %v", next, err)
	}
}

func TestAnAppThatMaySleepGetsAFullQuietSpellFirst(t *testing.T) {
	store, now := openHouseStore(t)
	ctx := t.Context()
	instance, err := store.CreateLease(ctx, Instance{Scenario: "notes", Status: StatusRunning, SupervisionPolicy: SupervisionPolicyManaged}, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if out, err := store.AllowSleep(ctx, instance.InstanceID, instance.Generation); err != nil || out.SupervisionPolicy != SupervisionPolicyDemand {
		t.Fatalf("AllowSleep = %+v, %v", out, err)
	}
	if claimed, err := store.ClaimDemandStopCandidates(ctx, now.at.Add(DemandIdleGrace-time.Second), "quiet"); err != nil || len(claimed) != 0 {
		t.Fatalf("slept too early: %+v, %v", claimed, err)
	}
	if claimed, err := store.ClaimDemandStopCandidates(ctx, now.at.Add(DemandIdleGrace+time.Second), "quiet"); err != nil || len(claimed) != 1 {
		t.Fatalf("does not sleep: %+v, %v", claimed, err)
	}
}
