package runs_test

import (
	"context"
	"database/sql"
	"errors"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	apidb "github.com/vrooli/api-core/database"

	localdb "data-backup-manager/internal/database"
	"data-backup-manager/internal/destinationreadiness"
	"data-backup-manager/internal/engine"
	"data-backup-manager/internal/failures"
	"data-backup-manager/internal/makeway"
	"data-backup-manager/internal/runs"
	runsmocks "data-backup-manager/internal/runs/mocks"
	"data-backup-manager/internal/sources"
	sourcesmocks "data-backup-manager/internal/sources/mocks"
	"data-backup-manager/internal/testutil/mocks"

	db "github.com/vrooli/api-core/databasetest"

	"github.com/vrooli/api-core/scheduletest"
)

func newRunsDB(t *testing.T) *sql.DB {
	t.Helper()
	d := db.NewSQLite(t)
	if err := apidb.EnsureSchemas(context.Background(), d,
		apidb.SchemaProviderFunc(localdb.SystemSchema),
		apidb.SchemaProviderFunc(runs.Schema),
	); err != nil {
		t.Fatalf("ensure schemas: %v", err)
	}
	return d
}

// buildService wires the run service against a real sqlite repo plus fakes for
// every other seam. Returns the service and the fakes the test asserts on.
func buildService(t *testing.T, plan runs.PlanForRun, targets map[string]runs.TargetForRun, blockFn func(string, int64) (bool, string, error)) (runs.Service, *mocks.FakeKopiaEngine, *runsmocks.FakeEventSink, *sourcesmocks.FakeCapturer) {
	t.Helper()
	return buildServiceOn(t, plan, targets, &runsmocks.FakeDestinationLookup{BlockFn: blockFn}, nil)
}

// buildServiceOn is buildService with these destinations, and with disks that
// others read in the background.
func buildServiceOn(t *testing.T, plan runs.PlanForRun, targets map[string]runs.TargetForRun, dests *runsmocks.FakeDestinationLookup, disks *makeway.Disks) (runs.Service, *mocks.FakeKopiaEngine, *runsmocks.FakeEventSink, *sourcesmocks.FakeCapturer) {
	t.Helper()
	repo := runs.NewSQLiteRepository(newRunsDB(t), scheduletest.New(time.Time{}))
	eng := &mocks.FakeKopiaEngine{}
	capt := &sourcesmocks.FakeCapturer{SourceKind: sources.KindFilesystem}
	registry := sources.NewRegistry(capt)
	events := &runsmocks.FakeEventSink{}

	if dests.Destinations == nil {
		dests.Destinations = map[string]runs.DestinationForRun{"dst-1": {ID: "dst-1", Name: "nightly"}}
	}
	svc := runs.NewService(runs.Deps{
		Repo:         repo,
		Plans:        &runsmocks.FakePlanLookup{Plans: map[string]runs.PlanForRun{plan.ID: plan}},
		Targets:      &runsmocks.FakeTargetLookup{Targets: targets},
		Destinations: dests,
		Disks:        disks,
		Engine:       eng,
		Sources:      registry,
		Events:       events,
		Clock:        scheduletest.New(time.Time{}),
		StagingRoot:  t.TempDir(),
		// Inline executor: TriggerRun runs the job to completion synchronously so
		// the test can GetRun the terminal run without polling.
		Executor: runsmocks.NewSyncExecutor(),
	})
	return svc, eng, events, capt
}

type failFirstStatusRepo struct {
	runs.Repository
	err    error
	failed bool
}

func (r *failFirstStatusRepo) UpdateRunStatus(ctx context.Context, id string, event runs.RunEvent) error {
	if !r.failed {
		r.failed = true
		return r.err
	}
	return r.Repository.UpdateRunStatus(ctx, id, event)
}

func finishSeededRun(t *testing.T, ctx context.Context, repo runs.Repository, id string, at time.Time) {
	t.Helper()
	if err := repo.UpdateRunStatus(ctx, id, runs.EventStartCapture); err != nil {
		t.Fatalf("start seeded run capture: %v", err)
	}
	if err := repo.UpdateRunStatus(ctx, id, runs.EventStartSnapshot); err != nil {
		t.Fatalf("start seeded run snapshot: %v", err)
	}
	if err := repo.FinishRun(ctx, id, runs.EventComplete, "", at); err != nil {
		t.Fatalf("finish seeded run: %v", err)
	}
}

func TestSQLiteTargetStatusesExposeStableFailureCause(t *testing.T) {
	ctx := context.Background()
	repo := runs.NewSQLiteRepository(newRunsDB(t), scheduletest.New(time.Date(2026, 11, 13, 0, 0, 0, 0, time.UTC)))
	run, err := repo.CreateRun(ctx, runs.Run{ID: "failed-run", PlanID: "plan", Trigger: runs.TriggerManual})
	if err != nil {
		t.Fatalf("create run: %v", err)
	}
	for _, event := range []runs.RunEvent{runs.EventStartCapture, runs.EventStartSnapshot} {
		if err := repo.UpdateRunStatus(ctx, run.ID, event); err != nil {
			t.Fatalf("update run %s: %v", event, err)
		}
	}
	if err := repo.SaveOutcome(ctx, run.ID, runs.TargetOutcome{
		TargetID: "target", DestinationID: "destination", Status: runs.OutcomeFailed,
		FailureCode: failures.DestinationInaccessible, FailureCategory: failures.CategoryDestination,
		StartedAt: run.StartedAt, FinishedAt: run.StartedAt.Add(time.Minute),
	}); err != nil {
		t.Fatalf("save failed outcome: %v", err)
	}
	if err := repo.FinishRun(ctx, run.ID, runs.EventFail, "", run.StartedAt.Add(time.Minute)); err != nil {
		t.Fatalf("finish run: %v", err)
	}
	statuses, err := repo.TargetStatuses(ctx, []string{"target"})
	if err != nil {
		t.Fatalf("read target statuses: %v", err)
	}
	if len(statuses) != 1 || statuses[0].LastFailureCode != failures.DestinationInaccessible || statuses[0].LastFailureCategory != failures.CategoryDestination {
		t.Fatalf("target status failure cause = %+v", statuses)
	}
}

func TestTargetDestinationStatusesTrackEachSuccessfulCopy(t *testing.T) {
	ctx := context.Background()
	clock := scheduletest.New(time.Date(2026, 11, 13, 0, 0, 0, 0, time.UTC))
	repo := runs.NewSQLiteRepository(newRunsDB(t), clock)
	seed := func(id, targetID, destinationID string, finished time.Time, status runs.OutcomeStatus) {
		t.Helper()
		run, err := repo.CreateRun(ctx, runs.Run{ID: id, PlanID: "plan", Trigger: runs.TriggerManual})
		if err != nil {
			t.Fatalf("CreateRun: %v", err)
		}
		for _, event := range []runs.RunEvent{runs.EventStartCapture, runs.EventStartSnapshot} {
			if err := repo.UpdateRunStatus(ctx, run.ID, event); err != nil {
				t.Fatalf("UpdateRunStatus: %v", err)
			}
		}
		if err := repo.SaveOutcome(ctx, run.ID, runs.TargetOutcome{TargetID: targetID, DestinationID: destinationID, Status: status, StartedAt: finished, FinishedAt: finished}); err != nil {
			t.Fatalf("SaveOutcome: %v", err)
		}
		event := runs.EventComplete
		if status != runs.OutcomeSucceeded {
			event = runs.EventFail
		}
		if err := repo.FinishRun(ctx, run.ID, event, "", finished); err != nil {
			t.Fatalf("FinishRun: %v", err)
		}
	}
	base := clock.Now()
	seed("d1-old", "t1", "d1", base, runs.OutcomeSucceeded)
	seed("d1-new", "t1", "d1", base.Add(time.Hour), runs.OutcomeSucceeded)
	seed("d2-failed", "t1", "d2", base.Add(2*time.Hour), runs.OutcomeFailed)
	got, err := repo.TargetDestinationStatuses(ctx, []string{"t1"})
	if err != nil {
		t.Fatalf("TargetDestinationStatuses: %v", err)
	}
	if len(got) != 1 || got[0].DestinationID != "d1" || !got[0].LastSuccessAt.Equal(base.Add(time.Hour)) {
		t.Fatalf("target destination success rows = %+v, want latest d1 only", got)
	}
}

func TestRunRepositoryRejectsInvalidEventsAndOutcomeMismatch(t *testing.T) {
	ctx := context.Background()
	repo := runs.NewSQLiteRepository(newRunsDB(t), scheduletest.New(time.Unix(1700000000, 0).UTC()))
	created, err := repo.CreateRun(ctx, runs.Run{PlanID: "plan-1", Trigger: runs.TriggerManual})
	if err != nil {
		t.Fatalf("CreateRun: %v", err)
	}
	if err := repo.FinishRun(ctx, created.ID, runs.EventComplete, "", time.Now().UTC()); err == nil {
		t.Fatal("cannot complete a run before capture and snapshot")
	}
	got, err := repo.GetRun(ctx, created.ID)
	if err != nil || got.Status != runs.RunPending {
		t.Fatalf("invalid completion mutated run: status=%s err=%v", got.Status, err)
	}
	if err := repo.UpdateRunStatus(ctx, created.ID, runs.EventStartCapture); err != nil {
		t.Fatalf("start capture: %v", err)
	}
	if err := repo.FinishRun(ctx, created.ID, runs.EventComplete, "", time.Now().UTC()); err == nil {
		t.Fatal("cannot complete a run before snapshot")
	}
	if err := repo.UpdateRunStatus(ctx, created.ID, runs.EventStartSnapshot); err != nil {
		t.Fatalf("start snapshot: %v", err)
	}
	if err := repo.SaveOutcome(ctx, created.ID, runs.TargetOutcome{TargetID: "target", DestinationID: "dest", Status: runs.OutcomeFailed}); err != nil {
		t.Fatalf("save failed target outcome: %v", err)
	}
	if err := repo.FinishRun(ctx, created.ID, runs.EventComplete, "", time.Now().UTC()); err == nil {
		t.Fatal("terminal success must agree with the persisted target outcomes")
	}
	got, err = repo.GetRun(ctx, created.ID)
	if err != nil || got.Status != runs.RunSnapshotting || !got.FinishedAt.IsZero() {
		t.Fatalf("mismatched terminal result mutated run: status=%s finished=%v err=%v", got.Status, got.FinishedAt, err)
	}
	if err := repo.FinishRun(ctx, created.ID, runs.EventFail, "target failed", time.Now().UTC()); err != nil {
		t.Fatalf("finish failed run: %v", err)
	}
	if err := repo.FinishRun(ctx, created.ID, runs.EventFail, "again", time.Now().UTC()); err == nil {
		t.Fatal("terminal state must reject a second finish event")
	}
}

func TestBrowseSnapshotUsesResolvedDestinationOperationBoundary(t *testing.T) {
	ctx := context.Background()
	active := false
	destination := runs.DestinationForRun{ID: "dst-1", Name: "nightly"}
	lookup := &runsmocks.FakeDestinationLookup{
		Destinations: map[string]runs.DestinationForRun{"dst-1": destination},
		WithResolvedFn: func(_ context.Context, id string, use func(runs.DestinationForRun) error) error {
			if id != destination.ID {
				t.Fatalf("resolved id = %q, want %q", id, destination.ID)
			}
			active = true
			defer func() { active = false }()
			return use(destination)
		},
	}
	eng := &mocks.FakeKopiaEngine{
		BrowseSnapshotFn: func(context.Context, string, string, string) ([]engine.SnapshotEntry, error) {
			if !active {
				t.Fatal("BrowseSnapshot ran outside the resolved destination operation boundary")
			}
			return []engine.SnapshotEntry{{Path: "notes.txt"}}, nil
		},
	}
	svc := runs.NewService(runs.Deps{Destinations: lookup, Engine: eng})
	entries, err := svc.BrowseSnapshot(ctx, destination.ID, "snapshot-1", "")
	if err != nil {
		t.Fatalf("BrowseSnapshot: %v", err)
	}
	if len(entries) != 1 || entries[0].Path != "notes.txt" {
		t.Fatalf("BrowseSnapshot entries = %+v", entries)
	}
}

func TestRun_StatusTransitionFailureIsVisibleAndStopsCapture(t *testing.T) {
	ctx := context.Background()
	clk := scheduletest.New(time.Time{})
	base := runs.NewSQLiteRepository(newRunsDB(t), clk)
	repo := &failFirstStatusRepo{Repository: base, err: errors.New("catalog is unavailable")}
	eng := &mocks.FakeKopiaEngine{}
	capt := &sourcesmocks.FakeCapturer{SourceKind: sources.KindFilesystem}
	svc := runs.NewService(runs.Deps{
		Repo: repo,
		Plans: &runsmocks.FakePlanLookup{Plans: map[string]runs.PlanForRun{
			"plan-1": {ID: "plan-1", TargetIDs: []string{"target-1"}, DestinationIDs: []string{"dst-1"}},
		}},
		Targets: &runsmocks.FakeTargetLookup{Targets: map[string]runs.TargetForRun{
			"target-1": {ID: "target-1", Kind: sources.KindFilesystem, Locator: "source"},
		}},
		Destinations: &runsmocks.FakeDestinationLookup{Destinations: map[string]runs.DestinationForRun{
			"dst-1": {ID: "dst-1", Name: "nightly"},
		}},
		Engine:      eng,
		Sources:     sources.NewRegistry(capt),
		Clock:       clk,
		StagingRoot: t.TempDir(),
		Executor:    runsmocks.NewSyncExecutor(),
	})

	created, err := svc.TriggerRun(ctx, "plan-1", runs.TriggerManual)
	if err != nil {
		t.Fatalf("TriggerRun: %v", err)
	}
	got, err := svc.GetRun(ctx, created.ID)
	if err != nil {
		t.Fatalf("GetRun: %v", err)
	}
	if got.Status != runs.RunFailed {
		t.Fatalf("status = %q, want failed: %+v", got.Status, got)
	}
	if !strings.Contains(got.Error, "capturing transition") {
		t.Fatalf("error = %q, want capturing-transition evidence", got.Error)
	}
	for _, call := range eng.Calls {
		if strings.HasPrefix(call, "SnapshotCreate") {
			t.Fatalf("snapshot started after lifecycle persistence failure: engine=%v", eng.Calls)
		}
	}
	if len(capt.Captures) != 0 {
		t.Fatalf("source capture started after lifecycle persistence failure: %v", capt.Captures)
	}
}

func TestRun_RechecksDestinationAtSerializedSnapshotBoundary(t *testing.T) {
	ctx := context.Background()
	repo := runs.NewSQLiteRepository(newRunsDB(t), scheduletest.New(time.Time{}))
	eng := &mocks.FakeKopiaEngine{}
	capt := &sourcesmocks.FakeCapturer{SourceKind: sources.KindFilesystem}
	dests := &runsmocks.FakeDestinationLookup{
		Destinations: map[string]runs.DestinationForRun{"dst-1": {ID: "dst-1", Name: "nightly", BackendKind: "filesystem"}},
		WithResolvedFn: func(context.Context, string, func(runs.DestinationForRun) error) error {
			return errors.New("volume became unready before snapshot")
		},
	}
	svc := runs.NewService(runs.Deps{
		Repo: repo,
		Plans: &runsmocks.FakePlanLookup{Plans: map[string]runs.PlanForRun{
			"plan-1": {ID: "plan-1", TargetIDs: []string{"target-1"}, DestinationIDs: []string{"dst-1"}},
		}},
		Targets: &runsmocks.FakeTargetLookup{Targets: map[string]runs.TargetForRun{
			"target-1": {ID: "target-1", Kind: sources.KindFilesystem, Locator: "source"},
		}},
		Destinations: dests, Engine: eng, Sources: sources.NewRegistry(capt), Clock: scheduletest.New(time.Time{}),
		StagingRoot: t.TempDir(), Executor: runsmocks.NewSyncExecutor(),
	})
	created, err := svc.TriggerRun(ctx, "plan-1", runs.TriggerManual)
	if err != nil {
		t.Fatalf("TriggerRun: %v", err)
	}
	got, err := svc.GetRun(ctx, created.ID)
	if err != nil {
		t.Fatalf("GetRun: %v", err)
	}
	if got.Status != runs.RunFailed {
		t.Fatalf("status = %s, want failed at final destination gate", got.Status)
	}
	for _, call := range eng.Calls {
		if strings.HasPrefix(call, "SnapshotCreate(") {
			t.Fatalf("snapshot was created after final destination resolution failed: %v", eng.Calls)
		}
	}
}

// TestCatalog_ListAndLastSuccess proves DBM-CAT-001: after a successful run,
// ListRuns shows history and ListTargetStatus shows last-success per target.
func TestCatalog_ListAndLastSuccess(t *testing.T) {
	ctx := context.Background()
	plan := runs.PlanForRun{ID: "plan-1", TargetIDs: []string{"t1", "t2"}, DestinationIDs: []string{"dst-1"}, KeepLatest: 3}
	targets := map[string]runs.TargetForRun{
		"t1": {ID: "t1", Kind: sources.KindFilesystem, Locator: "a"},
		"t2": {ID: "t2", Kind: sources.KindFilesystem, Locator: "b"},
	}
	svc, eng, events, _ := buildService(t, plan, targets, nil)

	pending, err := svc.TriggerRun(ctx, "plan-1", runs.TriggerManual)
	if err != nil {
		t.Fatalf("TriggerRun: %v", err)
	}
	// TriggerRun returns immediately with a non-terminal run; the inline
	// executor has driven it to terminal by the time Submit returned.
	if pending.Status != runs.RunPending {
		t.Fatalf("triggered run status = %s, want pending (async contract)", pending.Status)
	}
	run, err := svc.GetRun(ctx, pending.ID)
	if err != nil {
		t.Fatalf("GetRun: %v", err)
	}
	if run.Status != runs.RunCompleted {
		t.Fatalf("run status = %s, want completed", run.Status)
	}
	if len(run.Outcomes) != 2 {
		t.Fatalf("outcomes = %d, want 2", len(run.Outcomes))
	}
	// Engine snapshotted both targets.
	var snaps int
	for _, c := range eng.Calls {
		if len(c) >= 14 && c[:14] == "SnapshotCreate" {
			snaps++
		}
	}
	if snaps != 2 {
		t.Fatalf("SnapshotCreate calls = %d, want 2 (%v)", snaps, eng.Calls)
	}
	// Event emitted.
	if len(events.Events) != 1 || events.Events[0].Status != runs.RunCompleted || events.Events[0].Succeeded != 2 {
		t.Fatalf("event wrong: %+v", events.Events)
	}

	// Catalog: one run in history.
	list, err := svc.ListRuns(ctx, "plan-1", 0)
	if err != nil || len(list) != 1 {
		t.Fatalf("ListRuns: n=%d err=%v", len(list), err)
	}
	// Last-success per target recorded for both.
	statuses, err := svc.ListTargetStatus(ctx, nil)
	if err != nil {
		t.Fatalf("ListTargetStatus: %v", err)
	}
	if len(statuses) != 2 {
		t.Fatalf("target statuses = %d, want 2", len(statuses))
	}
	for _, s := range statuses {
		if s.LastSuccessAt.IsZero() {
			t.Errorf("target %s missing last_success", s.TargetID)
		}
		if s.LastRunStatus != runs.RunCompleted {
			t.Errorf("target %s last_run_status = %s", s.TargetID, s.LastRunStatus)
		}
	}
}

// TestPreflightBlocksSharedDestinationBeforeFanout proves the production
// incident shape: one repository credential failure is probed once, persisted
// as one grouped incident, and no source capture or snapshot is attempted.
func TestPreflightBlocksSharedDestinationBeforeFanout(t *testing.T) {
	ctx := context.Background()
	plan := runs.PlanForRun{ID: "plan-1", TargetIDs: []string{"t1", "t2"}, DestinationIDs: []string{"dst-1"}}
	targets := map[string]runs.TargetForRun{
		"t1": {ID: "t1", Kind: sources.KindFilesystem, Locator: "a"},
		"t2": {ID: "t2", Kind: sources.KindFilesystem, Locator: "b"},
	}
	svc, eng, _, _ := buildServiceOn(t, plan, targets, &runsmocks.FakeDestinationLookup{
		ProveErr: errors.New("read repository passphrase: credential is not configured"),
	}, nil)
	run, err := svc.TriggerRun(ctx, "plan-1", runs.TriggerManual)
	if err != nil {
		t.Fatalf("TriggerRun: %v", err)
	}
	got, err := svc.GetRun(ctx, run.ID)
	if err != nil {
		t.Fatalf("GetRun: %v", err)
	}
	if got.Status != runs.RunFailed || len(got.Outcomes) != 2 {
		t.Fatalf("run = status %s outcomes %d", got.Status, len(got.Outcomes))
	}
	if len(got.Preflight) != 1 || got.Preflight[0].Code != "credential_missing" {
		t.Fatalf("preflight incidents = %+v", got.Preflight)
	}
	for _, outcome := range got.Outcomes {
		if outcome.Status != runs.OutcomeBlocked || outcome.FailureCode != "credential_missing" {
			t.Errorf("outcome = %+v", outcome)
		}
	}
	for _, call := range eng.Calls {
		if strings.HasPrefix(call, "SnapshotCreate") {
			t.Fatalf("snapshot was attempted after blocked preflight: %v", eng.Calls)
		}
	}
}

// A run has the disk to itself from its first look at the store to its last
// write, and never reads a whole store to measure it.
func TestARunGoesBeforeBackgroundReadsOfItsDisk(t *testing.T) {
	disks := makeway.New()
	disk := destinationreadiness.DeviceIdentity{Serial: "usb-1"}
	dests := &runsmocks.FakeDestinationLookup{Destinations: map[string]runs.DestinationForRun{"dst-1": {ID: "dst-1", Name: "nightly", DeviceIdentity: &disk}}}
	plan := runs.PlanForRun{ID: "plan-1", TargetIDs: []string{"t1"}, DestinationIDs: []string{"dst-1"}, KeepLatest: 1}
	svc, eng, _, _ := buildServiceOn(t, plan, map[string]runs.TargetForRun{"t1": {ID: "t1", Kind: sources.KindFilesystem, Locator: "a"}}, dests, disks)
	sameDisk, endSame := disks.Background(t.Context(), destinationreadiness.DiskKey(&disk, "another-destination"))
	defer endSame()
	otherDisk, endOther := disks.Background(t.Context(), "serial:usb-2")
	defer endOther()
	eng.ApplyRetentionFn = func(context.Context, string, string, engine.RetentionPolicy) (int, error) {
		if !makeway.GaveWay(sameDisk) || otherDisk.Err() != nil || !disks.InBackup("serial:usb-1") {
			t.Errorf("same disk: %v, other disk: %v", context.Cause(sameDisk), context.Cause(otherDisk))
		}
		return 1, nil
	}
	created, err := svc.TriggerRun(t.Context(), "plan-1", runs.TriggerScheduler)
	if err != nil {
		t.Fatal(err)
	}
	if run, err := svc.GetRun(t.Context(), created.ID); err != nil || run.Status != runs.RunCompleted {
		t.Fatalf("run = %+v, %v", run, err)
	}
	if disks.InBackup("serial:usb-1") {
		t.Fatal("the disk stays taken after the run")
	}
	if calls := strings.Join(eng.Calls, " "); strings.Contains(calls, "RepoStats") || !strings.Contains(calls, "ApplyRetention") {
		t.Fatalf("engine calls = %s", calls)
	}
}

// TestSnapshotMetadataStampsOwnerNameRunDestination proves each snapshot is
// created with self-identifying kopia metadata (override-source, description,
// owner/name/kind/run/destination tags) and that the target locator never
// leaks into tags/description/override-source.
func TestSnapshotMetadataStampsOwnerNameRunDestination(t *testing.T) {
	ctx := context.Background()
	plan := runs.PlanForRun{ID: "plan-1", TargetIDs: []string{"t1"}, DestinationIDs: []string{"dst-1"}}
	const secretLocator = "/very/sensitive/path"
	targets := map[string]runs.TargetForRun{
		"t1": {ID: "t1", Owner: "acme", Name: "db", Kind: sources.KindFilesystem, Locator: secretLocator},
	}
	svc, eng, _, _ := buildService(t, plan, targets, nil)

	run, err := svc.TriggerRun(ctx, "plan-1", runs.TriggerManual)
	if err != nil {
		t.Fatalf("TriggerRun: %v", err)
	}
	if len(eng.SnapshotMetas) != 1 {
		t.Fatalf("snapshot metas = %d, want 1", len(eng.SnapshotMetas))
	}
	meta := eng.SnapshotMetas[0]
	if meta.OverrideSource != "dbm://acme/db" {
		t.Errorf("override-source = %q, want dbm://acme/db", meta.OverrideSource)
	}
	wantTags := map[string]bool{
		"dbm:true": true, "dbm.target_id:t1": true, "dbm.kind:filesystem": true,
		"dbm.run_id:" + run.ID: true, "dbm.destination_id:dst-1": true,
		"dbm.owner:acme": true, "dbm.name:db": true,
	}
	for _, tag := range meta.Tags {
		delete(wantTags, tag)
	}
	if len(wantTags) != 0 {
		t.Errorf("missing tags: %v (got %v)", wantTags, meta.Tags)
	}
	// Locator must never appear anywhere in the metadata.
	for _, tag := range meta.Tags {
		if strings.Contains(tag, secretLocator) {
			t.Errorf("locator leaked into tag %q", tag)
		}
	}
	if strings.Contains(meta.Description, secretLocator) || strings.Contains(meta.OverrideSource, secretLocator) {
		t.Errorf("locator leaked into description/override-source: %q / %q", meta.Description, meta.OverrideSource)
	}
}

func TestCaptureMigrationTargetUsesSelectedDestinationAndStableReplayTag(t *testing.T) {
	ctx := context.Background()
	plan := runs.PlanForRun{ID: "plan-1", TargetIDs: []string{"t1"}, DestinationIDs: []string{"old-destination"}, KeepLatest: 3}
	targets := map[string]runs.TargetForRun{"t1": {ID: "t1", Owner: "acme", Name: "db", Kind: sources.KindFilesystem, Locator: "/source"}}
	svc, eng, _, _ := buildService(t, plan, targets, nil)
	eng.SnapshotCreateFn = func(_ context.Context, repo, _ string, meta engine.SnapshotMetadata) (engine.Snapshot, error) {
		if repo != "nightly" {
			t.Fatalf("snapshot repository = %q, want operator-selected destination", repo)
		}
		if !containsTestTag(meta.Tags, "dbm.migration_key:stable-effect") {
			t.Fatalf("migration idempotency tag missing: %v", meta.Tags)
		}
		return engine.Snapshot{ID: "snapshot-migrated"}, nil
	}
	out, err := svc.CaptureMigrationTarget(ctx, "plan-1", "t1", "dst-1", "stable-effect")
	if err != nil {
		t.Fatal(err)
	}
	if out.Status != runs.OutcomeSucceeded || out.SnapshotID != "snapshot-migrated" {
		t.Fatalf("unexpected migration outcome: %+v", out)
	}
	if len(eng.SnapshotMetas) != 1 {
		t.Fatalf("snapshot count = %d, want 1", len(eng.SnapshotMetas))
	}
	if !containsTestTag(eng.SnapshotMetas[0].Tags, "dbm.migration_key:stable-effect") {
		t.Fatalf("snapshot lacks replay identity: %v", eng.SnapshotMetas[0].Tags)
	}
}

func containsTestTag(tags []string, want string) bool {
	for _, tag := range tags {
		if tag == want {
			return true
		}
	}
	return false
}

func TestListTargetStatus_DefaultsToActiveCatalogTargets(t *testing.T) {
	ctx := context.Background()
	repo := runsmocks.NewFakeRepository()
	now := time.Date(2026, 6, 1, 1, 0, 0, 0, time.UTC)
	seedRun := func(runID, planID, targetID string, startedAt time.Time) {
		t.Helper()
		if _, err := repo.CreateRun(ctx, runs.Run{ID: runID, PlanID: planID, Status: runs.RunPending, StartedAt: startedAt}); err != nil {
			t.Fatalf("seed run %s: %v", runID, err)
		}
		if err := repo.SaveOutcome(ctx, runID, runs.TargetOutcome{TargetID: targetID, Status: runs.OutcomeSucceeded, FinishedAt: startedAt}); err != nil {
			t.Fatalf("seed outcome %s: %v", runID, err)
		}
		finishSeededRun(t, ctx, repo, runID, startedAt)
	}
	seedRun("run-old", "plan-deleted", "deleted-target", now.Add(-time.Hour))
	seedRun("run-current", "plan-current", "current-target", now)

	svc := runs.NewService(runs.Deps{
		Repo:          repo,
		ActiveTargets: &runsmocks.FakeActiveTargetLookup{TargetIDs: []string{"current-target"}},
		Clock:         scheduletest.New(now),
		Executor:      runsmocks.NewSyncExecutor(),
	})
	statuses, err := svc.ListTargetStatus(ctx, nil)
	if err != nil {
		t.Fatalf("ListTargetStatus: %v", err)
	}
	if len(statuses) != 1 {
		t.Fatalf("statuses = %+v, want only current target", statuses)
	}
	if statuses[0].TargetID != "current-target" {
		t.Fatalf("target id = %q, want current-target", statuses[0].TargetID)
	}

	history, err := svc.ListTargetStatus(ctx, []string{"deleted-target"})
	if err != nil {
		t.Fatalf("ListTargetStatus explicit deleted target: %v", err)
	}
	if len(history) != 1 || history[0].TargetID != "deleted-target" {
		t.Fatalf("explicit target lookup = %+v, want deleted-target history", history)
	}
}

// fakeNextSchedule is an inline runs.NextScheduleSource returning a fixed map.
type fakeNextSchedule struct{ byTarget map[string]time.Time }

func (f fakeNextSchedule) NextScheduledByTarget(_ context.Context) (map[string]time.Time, error) {
	return f.byTarget, nil
}

// TestListTargetStatus_NextScheduledAt proves the freshness rollup carries the
// scheduler's next-fire for scheduled targets and leaves it zero for targets
// the schedule source does not report (manual-only / not scheduled).
func TestListTargetStatus_NextScheduledAt(t *testing.T) {
	ctx := context.Background()
	repo := runsmocks.NewFakeRepository()
	now := time.Date(2026, 6, 1, 1, 0, 0, 0, time.UTC)
	if _, err := repo.CreateRun(ctx, runs.Run{ID: "r1", PlanID: "p1", Status: runs.RunPending, StartedAt: now}); err != nil {
		t.Fatalf("seed run: %v", err)
	}
	if err := repo.SaveOutcome(ctx, "r1", runs.TargetOutcome{TargetID: "scheduled-target", Status: runs.OutcomeSucceeded, FinishedAt: now}); err != nil {
		t.Fatalf("seed outcome scheduled: %v", err)
	}
	if err := repo.SaveOutcome(ctx, "r1", runs.TargetOutcome{TargetID: "manual-target", Status: runs.OutcomeSucceeded, FinishedAt: now}); err != nil {
		t.Fatalf("seed outcome manual: %v", err)
	}
	finishSeededRun(t, ctx, repo, "r1", now)

	nextFire := now.Add(2 * time.Hour)
	svc := runs.NewService(runs.Deps{
		Repo:          repo,
		ActiveTargets: &runsmocks.FakeActiveTargetLookup{TargetIDs: []string{"scheduled-target", "manual-target"}},
		NextSchedule:  fakeNextSchedule{byTarget: map[string]time.Time{"scheduled-target": nextFire}},
		Clock:         scheduletest.New(now),
		Executor:      runsmocks.NewSyncExecutor(),
	})

	statuses, err := svc.ListTargetStatus(ctx, nil)
	if err != nil {
		t.Fatalf("ListTargetStatus: %v", err)
	}
	byID := map[string]runs.TargetStatus{}
	for _, s := range statuses {
		byID[s.TargetID] = s
	}
	if got := byID["scheduled-target"].NextScheduledAt; !got.Equal(nextFire) {
		t.Fatalf("scheduled target NextScheduledAt = %v, want %v", got, nextFire)
	}
	if got := byID["manual-target"].NextScheduledAt; !got.IsZero() {
		t.Fatalf("manual target NextScheduledAt = %v, want zero (not scheduled)", got)
	}
}

func TestAFileAnAppDoesNotHaveIsNotALateBackupUntilItHasDisappeared(t *testing.T) {
	ctx := t.Context()
	now := time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)
	repo := runs.NewSQLiteRepository(newRunsDB(t), scheduletest.New(now))
	seed := func(id string, at time.Time, outcomes ...runs.TargetOutcome) {
		if _, err := repo.CreateRun(ctx, runs.Run{ID: id, PlanID: "p1", Status: runs.RunPending, StartedAt: at}); err != nil {
			t.Fatal(err)
		}
		for _, o := range outcomes {
			o.FinishedAt = at
			if err := repo.SaveOutcome(ctx, id, o); err != nil {
				t.Fatal(err)
			}
		}
		for _, event := range []runs.RunEvent{runs.EventStartCapture, runs.EventStartSnapshot} {
			if err := repo.UpdateRunStatus(ctx, id, event); err != nil {
				t.Fatal(err)
			}
		}
		end := runs.EventComplete
		if len(outcomes) > 1 {
			end = runs.EventPartialFail
		}
		if err := repo.FinishRun(ctx, id, end, "", at); err != nil {
			t.Fatal(err)
		}
	}
	good := func(id string) runs.TargetOutcome {
		return runs.TargetOutcome{TargetID: id, Status: runs.OutcomeSucceeded}
	}
	missing := func(id string) runs.TargetOutcome {
		return runs.TargetOutcome{TargetID: id, Status: runs.OutcomeBlocked, FailureCode: failures.SourceMissing, FailureCategory: failures.CategorySource}
	}
	seed("r1", now.AddDate(0, 0, -9), good("disappeared"))
	seed("r2", now.Add(-20*time.Hour), good("just-deleted"))
	seed("r3", now.Add(-time.Hour), good("rest"), missing("never-there"), missing("disappeared"), missing("just-deleted"),
		runs.TargetOutcome{TargetID: "unreadable", Status: runs.OutcomeBlocked, FailureCode: failures.SourceUnreadable, FailureCategory: failures.CategorySource})
	svc := runs.NewService(runs.Deps{Repo: repo, Clock: scheduletest.New(now), OverdueAfter: 48 * time.Hour, Executor: runsmocks.NewSyncExecutor()})
	statuses, err := svc.ListTargetStatus(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	overdue := map[string]bool{}
	for _, s := range statuses {
		overdue[s.TargetID] = s.Overdue
	}
	want := map[string]bool{"rest": false, "never-there": false, "disappeared": true, "just-deleted": false, "unreadable": true}
	if !maps.Equal(overdue, want) {
		t.Fatalf("overdue = %v, want %v", overdue, want)
	}
}

func TestListTargetStatus_ManualOnlyTargetDoesNotBecomeOverdueByAge(t *testing.T) {
	ctx := context.Background()
	repo := runsmocks.NewFakeRepository()
	lastSuccess := time.Date(2026, 1, 1, 1, 0, 0, 0, time.UTC)
	now := lastSuccess.Add(30 * 24 * time.Hour)
	if _, err := repo.CreateRun(ctx, runs.Run{ID: "r1", PlanID: "p1", Status: runs.RunPending, StartedAt: lastSuccess}); err != nil {
		t.Fatalf("seed run: %v", err)
	}
	for _, targetID := range []string{"scheduled-target", "manual-target"} {
		if err := repo.SaveOutcome(ctx, "r1", runs.TargetOutcome{TargetID: targetID, Status: runs.OutcomeSucceeded, FinishedAt: lastSuccess}); err != nil {
			t.Fatalf("seed outcome %s: %v", targetID, err)
		}
	}
	finishSeededRun(t, ctx, repo, "r1", lastSuccess)
	svc := runs.NewService(runs.Deps{
		Repo:          repo,
		ActiveTargets: &runsmocks.FakeActiveTargetLookup{TargetIDs: []string{"scheduled-target", "manual-target"}},
		NextSchedule:  fakeNextSchedule{byTarget: map[string]time.Time{"scheduled-target": now.Add(time.Hour)}},
		Clock:         scheduletest.New(now),
		OverdueAfter:  24 * time.Hour,
		Executor:      runsmocks.NewSyncExecutor(),
	})
	statuses, err := svc.ListTargetStatus(ctx, nil)
	if err != nil {
		t.Fatalf("ListTargetStatus: %v", err)
	}
	byID := map[string]runs.TargetStatus{}
	for _, status := range statuses {
		byID[status.TargetID] = status
	}
	if !byID["scheduled-target"].Overdue {
		t.Fatal("scheduled target with an old successful run must remain overdue")
	}
	if byID["manual-target"].Overdue {
		t.Fatal("manual-only target with a previous success must not be overdue by age")
	}
}

// TestRun_PartialFailure proves a single target's capture failure does not
// abort the others: the run is partial_failed with one success + one failure.
func TestRun_PartialFailure(t *testing.T) {
	ctx := context.Background()
	plan := runs.PlanForRun{ID: "plan-1", TargetIDs: []string{"good", "bad"}, DestinationIDs: []string{"dst-1"}}
	targets := map[string]runs.TargetForRun{
		"good": {ID: "good", Kind: sources.KindFilesystem, Locator: "good"},
		"bad":  {ID: "bad", Kind: sources.KindFilesystem, Locator: "bad"},
	}
	svc, _, events, capt := buildService(t, plan, targets, nil)
	capt.CaptureFn = func(_ context.Context, spec sources.CaptureSpec) (sources.Artifact, error) {
		if spec.Locator == "bad" {
			return sources.Artifact{}, errors.New("capture boom")
		}
		return sources.Artifact{Path: spec.StageDir, Bytes: 10}, nil
	}

	pending, err := svc.TriggerRun(ctx, "plan-1", runs.TriggerManual)
	if err != nil {
		t.Fatalf("TriggerRun: %v", err)
	}
	run, err := svc.GetRun(ctx, pending.ID)
	if err != nil {
		t.Fatalf("GetRun: %v", err)
	}
	if run.Status != runs.RunPartialFailed {
		t.Fatalf("status = %s, want partial_failed", run.Status)
	}
	var ok, failed int
	for _, o := range run.Outcomes {
		switch o.Status {
		case runs.OutcomeSucceeded:
			ok++
		case runs.OutcomeFailed:
			failed++
		}
	}
	if ok != 1 || failed != 1 {
		t.Fatalf("outcomes ok=%d failed=%d, want 1/1", ok, failed)
	}
	if events.Events[0].Status != runs.RunPartialFailed {
		t.Fatalf("event status = %s", events.Events[0].Status)
	}
}

// TestRun_CapBlock proves the storage-limit block: when the destination would
// exceed its cap, the target is BLOCKED with no snapshot written (never
// evicts). With the only target blocked, the run is failed.
func TestRun_CapBlock(t *testing.T) {
	ctx := context.Background()
	plan := runs.PlanForRun{ID: "plan-1", TargetIDs: []string{"t1"}, DestinationIDs: []string{"dst-1"}}
	targets := map[string]runs.TargetForRun{"t1": {ID: "t1", Kind: sources.KindFilesystem, Locator: "a"}}
	blockAll := func(string, int64) (bool, string, error) { return true, "over cap", nil }
	svc, eng, _, _ := buildService(t, plan, targets, blockAll)

	pending, err := svc.TriggerRun(ctx, "plan-1", runs.TriggerManual)
	if err != nil {
		t.Fatalf("TriggerRun: %v", err)
	}
	run, err := svc.GetRun(ctx, pending.ID)
	if err != nil {
		t.Fatalf("GetRun: %v", err)
	}
	if run.Status != runs.RunFailed {
		t.Fatalf("status = %s, want failed", run.Status)
	}
	if len(run.Outcomes) != 1 || run.Outcomes[0].Status != runs.OutcomeBlocked {
		t.Fatalf("outcome = %+v, want blocked", run.Outcomes)
	}
	// No snapshot was written and nothing was deleted — block, never evict.
	for _, c := range eng.Calls {
		if len(c) >= 14 && c[:14] == "SnapshotCreate" {
			t.Fatalf("SnapshotCreate must not be called when cap-blocked: %v", eng.Calls)
		}
	}
}

// Opening a large repository on a slow disk takes half an hour. Without a word
// about it a run looks stuck.
func TestARunSaysWhatItIsBusyWithAndWhatIsNotChecked(t *testing.T) {
	plan := runs.PlanForRun{ID: "plan-1", TargetIDs: []string{"t1", "t2"}, DestinationIDs: []string{"dst-1"}}
	targets := map[string]runs.TargetForRun{"t1": {ID: "t1", Kind: sources.KindFilesystem, Locator: "a"}, "t2": {ID: "t2", Kind: sources.KindFilesystem, Locator: "b"}}
	const unchecked = "The storage limit isn't checked yet."
	dests := &runsmocks.FakeDestinationLookup{
		Destinations: map[string]runs.DestinationForRun{"dst-1": {ID: "dst-1", Name: "nightly", LastOpening: 31 * time.Minute}},
		BlockFn:      func(string, int64) (bool, string, error) { return false, unchecked, nil },
	}
	svc, eng, _, _ := buildServiceOn(t, plan, targets, dests, nil)
	doing := func() string {
		list, err := svc.ListRuns(t.Context(), "plan-1", 1)
		if err != nil || len(list) != 1 {
			t.Fatalf("runs = %v, %v", list, err)
		}
		return list[0].Doing
	}
	var opening, writing string
	dests.OnProve = func() { opening = doing() }
	eng.SnapshotCreateFn = func(context.Context, string, string, engine.SnapshotMetadata) (engine.Snapshot, error) {
		writing = doing()
		return engine.Snapshot{ID: "s"}, nil
	}
	pending, err := svc.TriggerRun(t.Context(), "plan-1", runs.TriggerManual)
	if err != nil {
		t.Fatal(err)
	}
	for _, said := range []string{opening, writing} {
		if !strings.Contains(said, "nightly") || !strings.Contains(said, "31 minutes") {
			t.Errorf("while the repository is opened the run says %q", said)
		}
	}
	run, err := svc.GetRun(t.Context(), pending.ID)
	if err != nil || run.Status != runs.RunCompleted || run.Doing != "" || !slices.Equal(run.Notes, []string{unchecked}) {
		t.Fatalf("afterwards: %+v, %v", run, err)
	}
}

// TestPreflightBlocksOnlyTheAffectedTargets proves a stale target registration
// does not stop the rest of the plan.
//
// Preflight groups incidents per shared prerequisite, but a *target*-scope
// incident belongs to that target alone. Treating it as a plan-wide abort means
// one deregistered path silently stops every other backup in the plan — the
// failure mode that left 14 healthy targets unprotected while two stale ones
// were blocked.
func TestPreflightBlocksOnlyTheAffectedTargets(t *testing.T) {
	ctx := context.Background()
	plan := runs.PlanForRun{ID: "plan-1", TargetIDs: []string{"t1", "t2", "stale"}, DestinationIDs: []string{"dst-1"}}
	targets := map[string]runs.TargetForRun{
		"t1": {ID: "t1", Owner: "acme", Name: "one", Kind: sources.KindFilesystem, Locator: "a"},
		"t2": {ID: "t2", Owner: "acme", Name: "two", Kind: sources.KindFilesystem, Locator: "b"},
		// "stale" is deliberately absent: its registration outlived its source.
	}
	svc, eng, _, _ := buildService(t, plan, targets, nil)

	run, err := svc.TriggerRun(ctx, "plan-1", runs.TriggerManual)
	if err != nil {
		t.Fatalf("TriggerRun: %v", err)
	}
	got, err := svc.GetRun(ctx, run.ID)
	if err != nil {
		t.Fatalf("GetRun: %v", err)
	}

	if len(got.Outcomes) != 3 {
		t.Fatalf("outcomes = %d, want one per planned unit", len(got.Outcomes))
	}
	byTarget := map[string]runs.TargetOutcome{}
	for _, o := range got.Outcomes {
		byTarget[o.TargetID] = o
	}
	if blocked := byTarget["stale"]; blocked.Status != runs.OutcomeBlocked {
		t.Fatalf("stale target outcome = %+v, want blocked", blocked)
	}
	for _, id := range []string{"t1", "t2"} {
		if o := byTarget[id]; o.Status != runs.OutcomeSucceeded {
			t.Fatalf("target %s outcome = %+v, want succeeded", id, o)
		}
	}
	if got.Status != runs.RunPartialFailed {
		t.Fatalf("run status = %s, want partial_failed", got.Status)
	}
	// The grouped incident must still be persisted as the root cause.
	if len(got.Preflight) != 1 {
		t.Fatalf("preflight incidents = %+v, want the grouped target incident", got.Preflight)
	}
	// The healthy targets must actually have been backed up, not merely marked.
	snapshots := 0
	for _, call := range eng.Calls {
		if strings.HasPrefix(call, "SnapshotCreate") {
			snapshots++
		}
	}
	if snapshots != 2 {
		t.Fatalf("snapshots created = %d, want 2 (one per unblocked target); calls=%v", snapshots, eng.Calls)
	}
}

// A blocked shared destination still stops everything that uses it: there is no
// unit left that could succeed.
func TestPreflightStillBlocksEveryUnitWhenTheDestinationIsUnusable(t *testing.T) {
	ctx := context.Background()
	plan := runs.PlanForRun{ID: "plan-1", TargetIDs: []string{"t1", "t2", "stale"}, DestinationIDs: []string{"dst-1"}}
	targets := map[string]runs.TargetForRun{
		"t1": {ID: "t1", Kind: sources.KindFilesystem, Locator: "a"},
		"t2": {ID: "t2", Kind: sources.KindFilesystem, Locator: "b"},
	}
	svc, eng, _, _ := buildServiceOn(t, plan, targets, &runsmocks.FakeDestinationLookup{
		ProveErr: errors.New("read repository passphrase: credential is not configured"),
	}, nil)

	run, err := svc.TriggerRun(ctx, "plan-1", runs.TriggerManual)
	if err != nil {
		t.Fatalf("TriggerRun: %v", err)
	}
	got, err := svc.GetRun(ctx, run.ID)
	if err != nil {
		t.Fatalf("GetRun: %v", err)
	}
	if got.Status != runs.RunFailed {
		t.Fatalf("run status = %s, want failed", got.Status)
	}
	for _, o := range got.Outcomes {
		if o.Status != runs.OutcomeBlocked {
			t.Fatalf("outcome = %+v, want blocked", o)
		}
	}
	for _, call := range eng.Calls {
		if strings.HasPrefix(call, "SnapshotCreate") {
			t.Fatalf("snapshot attempted with an unusable destination: %v", eng.Calls)
		}
	}
}

// TestRetentionTargetsTheRecordedSnapshotSource proves keep_latest acts on the
// source kopia recorded the snapshot under, not the captured path: with an
// override source the two differ and a policy on the path governs nothing.
func TestRetentionTargetsTheRecordedSnapshotSource(t *testing.T) {
	ctx := context.Background()
	plan := runs.PlanForRun{ID: "plan-1", TargetIDs: []string{"t1"}, DestinationIDs: []string{"dst-1"}, KeepLatest: 3}
	targets := map[string]runs.TargetForRun{"t1": {ID: "t1", Kind: sources.KindFilesystem, Locator: "a", Owner: "acme", Name: "db"}}
	svc, eng, _, _ := buildService(t, plan, targets, nil)

	pending, err := svc.TriggerRun(ctx, "plan-1", runs.TriggerManual)
	if err != nil {
		t.Fatalf("TriggerRun: %v", err)
	}
	run, err := svc.GetRun(ctx, pending.ID)
	if err != nil {
		t.Fatalf("GetRun: %v", err)
	}
	if run.Status != runs.RunCompleted || run.Outcomes[0].Warning != "" {
		t.Fatalf("run = %s warning=%q, want completed without warning", run.Status, run.Outcomes[0].Warning)
	}
	wantSource := mocks.FakeSnapshotSource(eng.SnapshotMetas[0], "")
	want := "ApplyRetention(nightly," + wantSource + ",3,0,0,0,0,0)"
	var retained []string
	for _, c := range eng.Calls {
		if strings.HasPrefix(c, "ApplyRetention") {
			retained = append(retained, c)
		}
	}
	if len(retained) != 1 || retained[0] != want {
		t.Fatalf("retention calls = %v, want [%s]", retained, want)
	}
}

func TestRetentionRechecksDestinationBeforeApplyingPolicy(t *testing.T) {
	ctx := context.Background()
	plan := runs.PlanForRun{ID: "plan-1", TargetIDs: []string{"t1"}, DestinationIDs: []string{"dst-1"}, KeepLatest: 3}
	targets := map[string]runs.TargetForRun{"t1": {ID: "t1", Kind: sources.KindFilesystem, Locator: "a", Owner: "acme", Name: "db"}}
	eng := &mocks.FakeKopiaEngine{}
	capt := &sourcesmocks.FakeCapturer{SourceKind: sources.KindFilesystem}
	dest := &runsmocks.FakeDestinationLookup{Destinations: map[string]runs.DestinationForRun{"dst-1": {ID: "dst-1", Name: "nightly"}}}
	resolvedCalls := 0
	dest.WithResolvedFn = func(ctx context.Context, id string, use func(runs.DestinationForRun) error) error {
		resolvedCalls++
		if resolvedCalls == 2 { // The snapshot was the first write.
			return errors.New("volume readiness changed")
		}
		return (&runsmocks.FakeDestinationLookup{Destinations: dest.Destinations}).WithResolvedDestination(ctx, id, use)
	}
	repo := runs.NewSQLiteRepository(newRunsDB(t), scheduletest.New(time.Time{}))
	svc := runs.NewService(runs.Deps{
		Repo:         repo,
		Plans:        &runsmocks.FakePlanLookup{Plans: map[string]runs.PlanForRun{plan.ID: plan}},
		Targets:      &runsmocks.FakeTargetLookup{Targets: targets},
		Destinations: dest,
		Engine:       eng,
		Sources:      sources.NewRegistry(capt),
		Events:       &runsmocks.FakeEventSink{},
		Clock:        scheduletest.New(time.Time{}),
		StagingRoot:  t.TempDir(),
		Executor:     runsmocks.NewSyncExecutor(),
	})
	pending, err := svc.TriggerRun(ctx, "plan-1", runs.TriggerManual)
	if err != nil {
		t.Fatalf("TriggerRun: %v", err)
	}
	run, err := svc.GetRun(ctx, pending.ID)
	if err != nil {
		t.Fatalf("GetRun: %v", err)
	}
	if run.Status != runs.RunPartialFailed || !strings.Contains(run.Outcomes[0].Warning, "destination readiness or identity changed before retention") {
		t.Fatalf("run = %s warning=%q, want a retained snapshot with a loud readiness warning", run.Status, run.Outcomes[0].Warning)
	}
	for _, call := range eng.Calls {
		if strings.HasPrefix(call, "ApplyRetention") {
			t.Fatalf("retention ran after destination readiness changed: %v", eng.Calls)
		}
	}
}

// TestRetentionFailureIsLoudOnTheRunAndOutcome proves a source left above its
// bound, an engine failure, or an unknown source each surface as a specific
// outcome warning and a partial_failed run instead of a silent success.
func TestRetentionFailureIsLoudOnTheRunAndOutcome(t *testing.T) {
	cases := []struct {
		name    string
		apply   func(context.Context, string, string, engine.RetentionPolicy) (int, error)
		create  func(context.Context, string, string, engine.SnapshotMetadata) (engine.Snapshot, error)
		wantSub string
	}{
		{
			name:    "source above bound after expiry",
			apply:   func(context.Context, string, string, engine.RetentionPolicy) (int, error) { return 12, nil },
			wantSub: "still holds 12 snapshots after expiry; configured tiers allow at most 3",
		},
		{
			name: "engine error carries its cause",
			apply: func(context.Context, string, string, engine.RetentionPolicy) (int, error) {
				return 0, errors.New("snapshot expire: repository is read-only")
			},
			wantSub: "GFS policy could not be applied to fake@host:/recorded/dbm://acme/db: snapshot expire: repository is read-only",
		},
		{
			name: "unknown source",
			create: func(context.Context, string, string, engine.SnapshotMetadata) (engine.Snapshot, error) {
				return engine.Snapshot{ID: "k1"}, nil
			},
			wantSub: "kopia did not report the snapshot source",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			plan := runs.PlanForRun{ID: "plan-1", TargetIDs: []string{"t1"}, DestinationIDs: []string{"dst-1"}, KeepLatest: 3}
			targets := map[string]runs.TargetForRun{"t1": {ID: "t1", Kind: sources.KindFilesystem, Locator: "a", Owner: "acme", Name: "db"}}
			svc, eng, _, _ := buildService(t, plan, targets, nil)
			eng.ApplyRetentionFn = tc.apply
			eng.SnapshotCreateFn = tc.create

			pending, err := svc.TriggerRun(ctx, "plan-1", runs.TriggerManual)
			if err != nil {
				t.Fatalf("TriggerRun: %v", err)
			}
			run, err := svc.GetRun(ctx, pending.ID)
			if err != nil {
				t.Fatalf("GetRun: %v", err)
			}
			if run.Status != runs.RunPartialFailed {
				t.Fatalf("run status = %s, want partial_failed", run.Status)
			}
			if !strings.Contains(run.Error, "retention_failed") {
				t.Fatalf("run error = %q, want retention_failed", run.Error)
			}
			o := run.Outcomes[0]
			if o.Status != runs.OutcomeSucceeded || o.SnapshotID == "" {
				t.Fatalf("outcome = %+v, want the good snapshot kept", o)
			}
			if !strings.HasPrefix(o.Warning, "retention_failed: ") || !strings.Contains(o.Warning, tc.wantSub) {
				t.Fatalf("warning = %q, want it to contain %q", o.Warning, tc.wantSub)
			}
		})
	}
}

// TestRetentionSkippedWithoutKeepLatest proves a plan with no bound leaves the
// source's policy alone.
func TestRetentionSkippedWithoutKeepLatest(t *testing.T) {
	ctx := context.Background()
	plan := runs.PlanForRun{ID: "plan-1", TargetIDs: []string{"t1"}, DestinationIDs: []string{"dst-1"}}
	targets := map[string]runs.TargetForRun{"t1": {ID: "t1", Kind: sources.KindFilesystem, Locator: "a"}}
	svc, eng, _, _ := buildService(t, plan, targets, nil)
	if _, err := svc.TriggerRun(ctx, "plan-1", runs.TriggerManual); err != nil {
		t.Fatalf("TriggerRun: %v", err)
	}
	for _, c := range eng.Calls {
		if strings.HasPrefix(c, "ApplyRetention") {
			t.Fatalf("retention applied without keep_latest: %v", eng.Calls)
		}
	}
}
