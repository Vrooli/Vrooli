package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"connectrpc.com/connect"
	apidb "github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/databasetest"
	"github.com/vrooli/api-core/lifecycle"
	"github.com/vrooli/api-core/scheduletest"
	common "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
	"google.golang.org/protobuf/types/known/durationpb"

	db "data-backup-manager/internal/database"
	"data-backup-manager/internal/drills"
	"data-backup-manager/internal/engine"
	"data-backup-manager/internal/restores"
	restorefakes "data-backup-manager/internal/restores/mocks"
	"data-backup-manager/internal/runs"
	runfakes "data-backup-manager/internal/runs/mocks"
	"data-backup-manager/internal/sources"
	sourcefakes "data-backup-manager/internal/sources/mocks"
	"data-backup-manager/internal/testutil/mocks"
	"data-backup-manager/internal/workgate"
)

func TestLifecycleDrainsBackupRestoreAndQueuedRecoveryDrill(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	store := databasetest.NewSQLite(t)
	if err := apidb.EnsureSchemas(ctx, store, apidb.SchemaProviderFunc(db.SystemSchema),
		apidb.SchemaProviderFunc(runs.Schema), apidb.SchemaProviderFunc(restores.Schema), apidb.SchemaProviderFunc(drills.Schema)); err != nil {
		t.Fatal(err)
	}
	if err := drills.EnsureColumns(ctx, store); err != nil {
		t.Fatal(err)
	}

	var gate workgate.Gate
	backupStarted, restoreStarted := make(chan struct{}), make(chan struct{})
	allowBackup, allowRestore := make(chan struct{}), make(chan struct{})
	clock := scheduletest.New(time.Now())
	snapshotEngine := &mocks.FakeKopiaEngine{
		SnapshotCreateFn: func(worker context.Context, _, _ string, _ engine.SnapshotMetadata) (engine.Snapshot, error) {
			close(backupStarted)
			select {
			case <-allowBackup:
				return engine.Snapshot{ID: "backup-snapshot"}, nil
			case <-worker.Done():
				return engine.Snapshot{}, worker.Err()
			}
		},
	}
	restoreEngine := &mocks.FakeKopiaEngine{
		SnapshotRestoreFn: func(worker context.Context, _, snapshot, path string) error {
			if snapshot == "explicit-restore" {
				close(restoreStarted)
				select {
				case <-allowRestore:
				case <-worker.Done():
					return worker.Err()
				}
			}
			return os.WriteFile(filepath.Join(path, "artifact"), []byte("restored"), 0600)
		},
	}
	registry := sources.NewRegistry(&sourcefakes.FakeCapturer{SourceKind: sources.KindFilesystem})
	const plan, target, destination = "plan", "target", "destination"
	backup := runs.NewService(runs.Deps{
		Work: &gate, Repo: runs.NewSQLiteRepository(store, clock), BaseContext: ctx, Clock: clock,
		Plans: &runfakes.FakePlanLookup{Plans: map[string]runs.PlanForRun{plan: {
			ID: plan, TargetIDs: []string{target}, DestinationIDs: []string{destination},
		}}},
		Targets: &runfakes.FakeTargetLookup{Targets: map[string]runs.TargetForRun{
			target: {ID: target, Kind: sources.KindFilesystem, Locator: "fixture"},
		}},
		Destinations: &runfakes.FakeDestinationLookup{Destinations: map[string]runs.DestinationForRun{
			destination: {ID: destination, Name: "repo"},
		}},
		Engine: snapshotEngine, Sources: registry, StagingRoot: t.TempDir(),
	})
	defer func() { cancel(); _ = backup.Shutdown(context.Background()) }()
	restore := restores.NewService(restores.Deps{
		Work: &gate, Repo: restores.NewSQLiteRepository(store, clock), BaseContext: ctx, Clock: clock,
		Targets: &restorefakes.FakeTargetLookup{Targets: map[string]restores.TargetForRestore{
			target: {ID: target, Kind: sources.KindFilesystem, Locator: "fixture"},
		}},
		Destinations: &restorefakes.FakeDestinationLookup{Destinations: map[string]restores.DestinationForRestore{
			destination:         {ID: destination, Name: "repo"},
			"other-destination": {ID: "other-destination", Name: "repo"},
		}},
		Engine: restoreEngine, Sources: registry, ScratchRoot: t.TempDir(),
	})

	// Hold the first drill before it admits its child restore, so the second
	// stays queued and both must start their restores through the closed gate.
	verifyCalled, allowVerify := make(chan struct{}), make(chan struct{})
	drillRestore := &delayedDrillRestore{drillRestoreRunner: drillRestoreRunner{svc: restore}, called: verifyCalled, proceed: allowVerify}
	drill := drills.NewService(drills.Deps{
		Work: &gate, Repo: drills.NewSQLiteRepository(store), BaseContext: ctx, Clock: clock,
		Plans:    fixedLifecycleDrillPlan{drills.Plan{ID: plan, TargetIDs: []string{target}}},
		Restores: drillRestore, PollInterval: time.Millisecond,
	})
	defer func() {
		cancel()
		_ = drill.Shutdown(context.Background())
		_ = restore.Shutdown(context.Background())
	}()

	run, err := backup.TriggerRun(ctx, plan, runs.TriggerManual)
	if err != nil {
		t.Fatal(err)
	}
	waitWork(t, ctx, backupStarted)
	targetRestore, err := restore.RestoreTarget(ctx, target, destination, "explicit-restore", filepath.Join(t.TempDir(), "output"))
	if err != nil {
		t.Fatal(err)
	}
	waitWork(t, ctx, restoreStarted)
	first, err := drill.RunMigrationSnapshot(ctx, plan, target, destination, "drill-snapshot", "first")
	if err != nil {
		t.Fatal(err)
	}
	waitWork(t, ctx, verifyCalled)
	second, err := drill.RunMigrationSnapshot(ctx, plan, target, "other-destination", "drill-snapshot", "second")
	if err != nil {
		t.Fatal(err)
	}

	monitorsStopped := false
	provider, err := lifecycle.NewProvider("data-backup-manager", "fixture", gate.Hooks(lifecycle.Hooks{
		Quiesce: func(context.Context) error { monitorsStopped = true; return nil },
		Resume:  func(context.Context) error { monitorsStopped = false; return nil },
	}))
	if err != nil {
		t.Fatal(err)
	}
	prepared, err := provider.Prepare(ctx, connect.NewRequest(&common.LifecyclePrepareRequest{OperationId: "restart", Reason: "ordinary restart"}))
	if err != nil {
		t.Fatal(err)
	}
	s := prepared.Msg.GetStanding()
	if s.GetRemaining() != 4 || s.GetDrained() || !s.GetInventoryComplete() {
		t.Fatalf("prepare receipt = %v", s)
	}
	queued := false
	for _, item := range s.GetWork() {
		queued = queued || (item.GetId() == second.ID && item.GetKind() == "recovery_drill" && item.GetStatus() == "queued")
	}
	if !queued {
		t.Fatalf("queued drill missing from owner inventory: %v", s.GetWork())
	}
	drain := &common.LifecycleDrainRequest{OperationId: s.GetOperationId(), FenceToken: s.GetFenceToken(), Revision: s.GetRevision(),
		QuiesceComponents: true, Timeout: durationpb.New(10 * time.Millisecond)}
	if _, err := provider.Drain(ctx, connect.NewRequest(drain)); err == nil || monitorsStopped {
		t.Fatalf("pending work allowed shutdown: %v, monitors stopped = %v", err, monitorsStopped)
	}
	if _, err := backup.TriggerRun(ctx, plan, runs.TriggerScheduler); !errors.Is(err, workgate.ErrClosed) {
		t.Fatalf("scheduled backup crossed the fence: %v", err)
	}
	if _, err := restore.VerifyTarget(ctx, target, destination, "blocked"); !errors.Is(err, workgate.ErrClosed) {
		t.Fatalf("new restore crossed the fence: %v", err)
	}
	if _, err := drill.RunMigrationSnapshot(ctx, plan, target, destination, "blocked", "blocked"); !errors.Is(err, workgate.ErrClosed) {
		t.Fatalf("new drill crossed the fence: %v", err)
	}

	close(allowBackup)
	close(allowRestore)
	close(allowVerify)
	drain.Timeout = durationpb.New(5 * time.Second)
	done, err := provider.Drain(ctx, connect.NewRequest(drain))
	if err != nil || !done.Msg.GetStanding().GetDrained() || !monitorsStopped {
		t.Fatalf("drain = %v, %v, monitors stopped = %v", done, err, monitorsStopped)
	}
	if got, err := backup.GetRun(ctx, run.ID); err != nil || got.Status != runs.RunCompleted {
		t.Fatalf("backup did not finish: %+v, %v", got, err)
	}
	if got, err := restore.GetRestore(ctx, targetRestore.ID); err != nil || got.Status != restores.RestoreRestored {
		t.Fatalf("restore did not finish: %+v, %v", got, err)
	}
	if got, err := drill.Get(ctx, first.ID); err != nil || got.Status != drills.StatusVerified {
		t.Fatalf("admitted drill did not finish via child restore: %+v, %v", got, err)
	}
	if got, err := drill.Get(ctx, second.ID); err != nil || got.Status != drills.StatusVerified {
		t.Fatalf("queued drill could not admit child restore: %+v, %v", got, err)
	}
	if _, err := provider.Resume(ctx, connect.NewRequest(&common.LifecycleResumeRequest{
		OperationId: s.GetOperationId(), FenceToken: s.GetFenceToken(), Revision: s.GetRevision(),
	})); err != nil || monitorsStopped {
		t.Fatalf("resume = %v, monitors stopped = %v", err, monitorsStopped)
	}
	if work, err := gate.Admit(ctx, "fixture"); err != nil {
		t.Fatalf("resume did not reopen owner admission: %v", err)
	} else {
		work.Done()
	}
}

type fixedLifecycleDrillPlan struct{ drills.Plan }

func (p fixedLifecycleDrillPlan) PlanForDrill(context.Context, string) (drills.Plan, error) {
	return p.Plan, nil
}

func (p fixedLifecycleDrillPlan) SchedulableDrillPlans(context.Context) ([]drills.Plan, error) {
	return []drills.Plan{p.Plan}, nil
}

type delayedDrillRestore struct {
	drillRestoreRunner
	called, proceed chan struct{}
}

func (r *delayedDrillRestore) VerifyTarget(ctx context.Context, target, destination, snapshot string) (drills.Restore, error) {
	select {
	case <-r.called:
	default:
		close(r.called)
	}
	select {
	case <-ctx.Done():
		return drills.Restore{}, ctx.Err()
	case <-r.proceed:
		return r.drillRestoreRunner.VerifyTarget(ctx, target, destination, snapshot)
	}
}

func waitWork(t *testing.T, ctx context.Context, receipt <-chan struct{}) {
	t.Helper()
	select {
	case <-receipt:
	case <-ctx.Done():
		t.Fatal("worker did not enter its fixture operation")
	}
}
