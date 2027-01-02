package repository_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/vrooli/api-core/scheduletest"

	"workspace-sandbox/internal/repository"
	"workspace-sandbox/internal/types"
)

func TestDisposableScenarioStorePersistsImmutableIdentityAcrossRetries(t *testing.T) {
	ctx := context.Background()
	db := openRawSQLite(t)
	clk := scheduletest.New(time.Date(2026, 11, 22, 10, 0, 0, 0, time.UTC))
	if err := repository.EnsureSchema(ctx, db, clk); err != nil {
		t.Fatalf("EnsureSchema: %v", err)
	}
	id := uuid.New()
	if _, err := db.Exec(`INSERT INTO sandboxes(id, scope_path, project_root, created_at, last_used_at, updated_at) VALUES (?, '/repo', '/repo', 'now', 'now', 'now')`, id.String()); err != nil {
		t.Fatalf("insert sandbox: %v", err)
	}
	instance := types.DisposableScenarioInstance{
		SandboxID: id, Scenario: "alpha", Variant: "wsb-" + id.String()[:8],
		LockKey: "alpha@wsb", PortNamespace: "wsb", SourceRoot: "/merged/scenarios/alpha",
		BuildOutputRoot: "/storage/disposable/" + id.String() + "/alpha/build-output", StateRoot: "/storage/disposable/" + id.String() + "/alpha",
		Status: types.DisposableScenarioPending,
	}
	store := repository.NewDisposableScenarioStore(db, clk)
	first, err := store.Ensure(ctx, instance)
	if err != nil {
		t.Fatalf("Ensure first: %v", err)
	}
	retry, err := store.Ensure(ctx, instance)
	if err != nil {
		t.Fatalf("Ensure retry: %v", err)
	}
	if first.Variant != retry.Variant || first.SourceRoot != retry.SourceRoot || first.StateRoot != retry.StateRoot || first.BuildOutputRoot != retry.BuildOutputRoot {
		t.Fatalf("retry identity changed: first=%+v retry=%+v", first, retry)
	}
	if err := store.SetStatus(ctx, id, "alpha", types.DisposableScenarioStopping); err != nil {
		t.Fatalf("set stopping: %v", err)
	}
	loaded, err := store.Get(ctx, id, "alpha")
	if err != nil {
		t.Fatalf("Get after simulated lost acknowledgement: %v", err)
	}
	if loaded.Status != types.DisposableScenarioStopping || loaded.Variant != first.Variant || loaded.SourceRoot != first.SourceRoot || loaded.BuildOutputRoot != first.BuildOutputRoot {
		t.Fatalf("stored retry record = %+v", loaded)
	}
	changed := instance
	changed.BuildOutputRoot = "/different/output"
	if _, err := store.Ensure(ctx, changed); err == nil {
		t.Fatal("build output identity mutation on retry was accepted")
	}
}

func TestDisposableScenarioStoreMigratesOnlyNeverStartedAliasedOutput(t *testing.T) {
	ctx := context.Background()
	db := openRawSQLite(t)
	clk := scheduletest.New(time.Date(2026, 11, 22, 10, 0, 0, 0, time.UTC))
	if err := repository.EnsureSchema(ctx, db, clk); err != nil {
		t.Fatalf("EnsureSchema: %v", err)
	}
	store := repository.NewDisposableScenarioStore(db, clk)
	ids := []uuid.UUID{uuid.New(), uuid.New(), uuid.New()}
	for i, id := range ids {
		if _, err := db.Exec(`INSERT INTO sandboxes(id, scope_path, project_root, created_at, last_used_at, updated_at) VALUES (?, '/repo', '/repo', 'now', 'now', 'now')`, id.String()); err != nil {
			t.Fatalf("insert sandbox: %v", err)
		}
		status := []string{types.DisposableScenarioBlocked, types.DisposableScenarioPending, types.DisposableScenarioRunning}[i]
		legacy := types.DisposableScenarioInstance{
			SandboxID: id, Scenario: "alpha", Variant: "wsb-" + id.String()[:8],
			LockKey: "alpha@wsb-" + id.String()[:8], PortNamespace: "wsb-" + id.String()[:8],
			SourceRoot:      "/merged/" + id.String() + "/scenarios/alpha",
			BuildOutputRoot: "/merged/" + id.String() + "/scenarios/alpha",
			StateRoot:       "/storage/" + id.String() + "/alpha", Status: status,
		}
		if _, err := store.Ensure(ctx, legacy); err != nil {
			t.Fatalf("seed legacy row %s: %v", id, err)
		}
		corrected := legacy
		corrected.BuildOutputRoot = corrected.StateRoot + "/build-output"
		_, err := store.Ensure(ctx, corrected)
		if i < 2 {
			if err != nil {
				t.Fatalf("migrate blocked never-started row: %v", err)
			}
			stored, err := store.Get(ctx, id, "alpha")
			if err != nil || stored.BuildOutputRoot != corrected.BuildOutputRoot || stored.Status != status {
				t.Fatalf("migrated row = %+v, %v", stored, err)
			}
		} else {
			if err == nil {
				t.Fatal("running legacy row retargeted its output root")
			}
			stored, readErr := store.Get(ctx, id, "alpha")
			if readErr != nil || stored.BuildOutputRoot != legacy.SourceRoot || stored.Status != types.DisposableScenarioRunning {
				t.Fatalf("running row changed after rejected migration = %+v, %v", stored, readErr)
			}
		}
	}
}

func TestDisposableScenarioStoreListsOnlyMatchingSandbox(t *testing.T) {
	ctx := context.Background()
	db := openRawSQLite(t)
	clk := scheduletest.New(time.Date(2026, 11, 22, 10, 0, 0, 0, time.UTC))
	if err := repository.EnsureSchema(ctx, db, clk); err != nil {
		t.Fatalf("EnsureSchema: %v", err)
	}
	store := repository.NewDisposableScenarioStore(db, clk)
	ids := []uuid.UUID{uuid.New(), uuid.New()}
	for _, id := range ids {
		if _, err := db.Exec(`INSERT INTO sandboxes(id, scope_path, project_root, created_at, last_used_at, updated_at) VALUES (?, '/repo', '/repo', 'now', 'now', 'now')`, id.String()); err != nil {
			t.Fatalf("insert sandbox: %v", err)
		}
		instance := types.DisposableScenarioInstance{SandboxID: id, Scenario: "alpha", Variant: "wsb-" + id.String()[:8], LockKey: "alpha@wsb-" + id.String()[:8], PortNamespace: "wsb-" + id.String()[:8], SourceRoot: "/merged/" + id.String(), BuildOutputRoot: "/storage/" + id.String() + "/build-output", StateRoot: "/storage/" + id.String(), Status: types.DisposableScenarioPending}
		if _, err := store.Ensure(ctx, instance); err != nil {
			t.Fatalf("Ensure(%s): %v", id, err)
		}
	}
	for _, id := range ids {
		instances, err := store.List(ctx, id)
		if err != nil || len(instances) != 1 || instances[0].SandboxID != id {
			t.Fatalf("List(%s) = %+v, %v", id, instances, err)
		}
	}
}

func TestDisposableScenarioConfirmedStopUsesReadIdentityAsCompareAndSwap(t *testing.T) {
	ctx := context.Background()
	db := openRawSQLite(t)
	clk := scheduletest.New(time.Date(2026, 11, 23, 12, 0, 0, 0, time.UTC))
	if err := repository.EnsureSchema(ctx, db, clk); err != nil {
		t.Fatal(err)
	}
	id := uuid.New()
	if _, err := db.Exec(`INSERT INTO sandboxes(id, scope_path, project_root, created_at, last_used_at, updated_at) VALUES (?, '/repo', '/repo', 'now', 'now', 'now')`, id.String()); err != nil {
		t.Fatal(err)
	}
	instance := types.DisposableScenarioInstance{SandboxID: id, Scenario: "alpha", Variant: "wsb-a", LockKey: "alpha@wsb-a", PortNamespace: "wsb-a", SourceRoot: "/merged/scenarios/alpha", BuildOutputRoot: "/state/build-output", StateRoot: "/state", Status: types.DisposableScenarioStarting}
	store := repository.NewDisposableScenarioStore(db, clk)
	if _, err := store.Ensure(ctx, instance); err != nil {
		t.Fatal(err)
	}
	child := types.DisposableScenarioChild{PID: 91001, ProcessGroup: 91001, StartTicks: 441, BootID: "00000000-0000-0000-0000-000000000001"}
	if err := store.RecordChild(ctx, id, "alpha", child); err != nil {
		t.Fatal(err)
	}
	stored, err := store.Get(ctx, id, "alpha")
	if err != nil {
		t.Fatal(err)
	}
	stale := *stored
	stale.Child = &types.DisposableScenarioChild{PID: child.PID, ProcessGroup: child.ProcessGroup, StartTicks: child.StartTicks + 1, BootID: child.BootID}
	if applied, err := store.SetConfirmedChildStopped(ctx, stale); err != nil || applied {
		t.Fatalf("stale incarnation stop applied=%v err=%v, want no update", applied, err)
	}
	if applied, err := store.SetConfirmedChildStopped(ctx, *stored); err != nil || !applied {
		t.Fatalf("exact incarnation stop applied=%v err=%v, want update", applied, err)
	}
	stopped, err := store.Get(ctx, id, "alpha")
	if err != nil || stopped.Status != types.DisposableScenarioStopped || stopped.Child == nil || *stopped.Child != child {
		t.Fatalf("confirmed stop state=%+v err=%v; want terminal status with exact identity", stopped, err)
	}
}
