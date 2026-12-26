package handlers_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/google/uuid"
	_ "modernc.org/sqlite"

	"workspace-sandbox/internal/handlers"
	"workspace-sandbox/internal/process"
	"workspace-sandbox/internal/repository"
	"workspace-sandbox/internal/testutil/mocks/procmocks"
	"workspace-sandbox/internal/testutil/mocks/sandboxiface"
	"workspace-sandbox/internal/types"

	"github.com/vrooli/api-core/databasetest"
	"github.com/vrooli/api-core/schedule"
	"github.com/vrooli/api-core/storage"
)

func disposableScenarioManager(t *testing.T, starter process.Starter, ids []uuid.UUID, projectRoot, stateBase string) (*handlers.DisposableScenarioManager, *repository.DisposableScenarioStore, *sql.DB) {
	t.Helper()
	db := databasetest.NewSQLite(t)
	clk := schedule.System()
	if err := repository.EnsureSchema(t.Context(), db, clk); err != nil {
		t.Fatalf("EnsureSchema: %v", err)
	}
	for _, id := range ids {
		if _, err := db.Exec(`INSERT INTO sandboxes(id, scope_path, project_root, created_at, last_used_at, updated_at) VALUES (?, ?, ?, 'now', 'now', 'now')`, id.String(), projectRoot, projectRoot); err != nil {
			t.Fatalf("insert sandbox %s: %v", id, err)
		}
	}
	store := repository.NewDisposableScenarioStore(db, clk)
	return handlers.NewDisposableScenarioManager(store, starter), store, db
}

func activeSandboxWithScenario(t *testing.T, id uuid.UUID, root, merged string) *types.Sandbox {
	t.Helper()
	for _, path := range []string{
		filepath.Join(root, "scenarios", "alpha", ".vrooli"),
		filepath.Join(merged, "scenarios", "alpha", ".vrooli"),
	} {
		if err := os.MkdirAll(path, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(path, "service.json"), []byte(`{"service":{"name":"alpha"}}`), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return &types.Sandbox{ID: id, Status: types.StatusActive, ScopePath: root, ProjectRoot: root, MergedDir: merged}
}

func TestDisposableStartPersistsSameIdentityButNeverLaunchesMutableSource(t *testing.T) {
	root, stateBase := t.TempDir(), t.TempDir()
	mergedA, mergedB := filepath.Join(t.TempDir(), "a"), filepath.Join(t.TempDir(), "b")
	sandboxes := []*types.Sandbox{
		activeSandboxWithScenario(t, uuid.New(), root, mergedA),
		activeSandboxWithScenario(t, uuid.New(), root, mergedB),
	}
	starter := procmocks.NewFakeStarter()
	service := &sandboxiface.FakeService{GetFn: func(_ context.Context, id uuid.UUID) (*types.Sandbox, error) {
		for _, sb := range sandboxes {
			if sb.ID == id {
				return sb, nil
			}
		}
		return nil, types.NewNotFoundError(id.String())
	}}
	manager, store, _ := disposableScenarioManager(t, starter, []uuid.UUID{sandboxes[0].ID, sandboxes[1].ID}, root, stateBase)
	live := newLive(t, service, withStarter(starter), func(h *handlers.Handlers) {
		h.DisposableScenarioManager = manager
		h.Config.Driver.BaseDir = stateBase
	})
	var recorded []types.DisposableScenarioInstance
	for _, sb := range sandboxes {
		path := sandboxesPath(sb.ID, "/disposable-scenarios/alpha/start")
		for attempt := 0; attempt < 2; attempt++ {
			resp, body := live.DoJSON(t, http.MethodPost, path, `{}`)
			if resp.StatusCode != http.StatusServiceUnavailable {
				t.Fatalf("start status=%d body=%s, want fail-closed unavailable", resp.StatusCode, body)
			}
			var envelope struct {
				ErrorCode    string `json:"error_code"`
				Capabilities struct {
					Supported bool `json:"supported"`
					Missing   []struct {
						Capability string `json:"capability"`
						Reason     string `json:"reason"`
					} `json:"missing"`
				} `json:"capabilities"`
				Instance types.DisposableScenarioInstance `json:"instance"`
			}
			if err := json.Unmarshal(body, &envelope); err != nil {
				t.Fatalf("decode instance: %v", err)
			}
			if envelope.ErrorCode != "DISPOSABLE_SCENARIO_LAUNCH_UNAVAILABLE" || envelope.Capabilities.Supported || len(envelope.Capabilities.Missing) != 4 {
				t.Fatalf("start response omitted execution-owner capability contract: %+v", envelope)
			}
			if attempt == 0 {
				recorded = append(recorded, envelope.Instance)
			} else if envelope.Instance != recorded[len(recorded)-1] {
				t.Fatalf("start retry changed identity: first=%+v retry=%+v", recorded[len(recorded)-1], envelope.Instance)
			}
		}
	}
	if len(starter.Calls) != 0 {
		t.Fatalf("unsafe mutable-source start reached host process: %+v", starter.Calls)
	}
	if recorded[0].Variant == recorded[1].Variant || recorded[0].LockKey == recorded[1].LockKey || recorded[0].PortNamespace == recorded[1].PortNamespace || recorded[0].StateRoot == recorded[1].StateRoot {
		t.Fatalf("sandbox identities share variant/lock/port/state namespace: %+v %+v", recorded[0], recorded[1])
	}
	for _, instance := range recorded {
		rel, err := filepath.Rel(instance.StateRoot, instance.BuildOutputRoot)
		if err != nil || rel != "build-output" || instance.BuildOutputRoot == instance.SourceRoot {
			t.Fatalf("build output root is not scoped under separate instance state: %+v rel=%q err=%v", instance, rel, err)
		}
	}
	for _, sb := range sandboxes {
		stored, err := store.Get(t.Context(), sb.ID, "alpha")
		wantOutput := recorded[0].BuildOutputRoot
		if sb.ID == sandboxes[1].ID {
			wantOutput = recorded[1].BuildOutputRoot
		}
		if err != nil || stored.Status != types.DisposableScenarioBlocked || stored.BuildOutputRoot != wantOutput {
			t.Fatalf("persisted start identity for %s = %+v, %v", sb.ID, stored, err)
		}
		if err := manager.StopSandbox(t.Context(), sb.ID); err != nil {
			t.Fatalf("teardown blocked disposable intent for %s: %v", sb.ID, err)
		}
		stopped, err := store.Get(t.Context(), sb.ID, "alpha")
		if err != nil || stopped.Status != types.DisposableScenarioStopped {
			t.Fatalf("teardown state for %s = %+v, %v", sb.ID, stopped, err)
		}
	}
	if len(starter.Calls) != 0 {
		t.Fatalf("teardown of never-started intent reached host lifecycle: %+v", starter.Calls)
	}
}

func TestDisposableStopRetryReplaysExactPersistedIdentityAfterLostAck(t *testing.T) {
	root, stateBase := t.TempDir(), t.TempDir()
	id := uuid.New()
	sb := activeSandboxWithScenario(t, id, root, filepath.Join(t.TempDir(), "merged"))
	service := &sandboxiface.FakeService{
		GetFn:          func(context.Context, uuid.UUID) (*types.Sandbox, error) { return sb, nil },
		BeginProcessFn: func(context.Context, uuid.UUID) (*types.Sandbox, func(), error) { return sb, func() {}, nil },
	}
	starter := procmocks.NewFakeStarter()
	starter.SetDefault(procmocks.CommandBehavior{WaitErr: errors.New("stop completed but acknowledgement was lost")})
	manager, store, _ := disposableScenarioManager(t, starter, []uuid.UUID{id}, root, stateBase)
	live := newLive(t, service, withStarter(starter), func(h *handlers.Handlers) {
		h.DisposableScenarioManager = manager
		h.Config.Driver.BaseDir = stateBase
	})
	startPath := sandboxesPath(id, "/disposable-scenarios/alpha/start")
	if resp, _ := live.DoJSON(t, http.MethodPost, startPath, `{}`); resp.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("start status=%d, want containment refusal", resp.StatusCode)
	}

	identity, err := types.DeriveDisposableScenarioInstance(sb, "alpha", stateBase)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.Ensure(t.Context(), identity); err != nil {
		t.Fatalf("persist stop test identity: %v", err)
	}
	if err := store.SetStatus(t.Context(), id, "alpha", types.DisposableScenarioRunning); err != nil {
		t.Fatal(err)
	}
	stopPath := sandboxesPath(id, "/disposable-scenarios/alpha/stop")
	if resp, body := live.DoJSON(t, http.MethodPost, stopPath, `{}`); resp.StatusCode != http.StatusBadGateway {
		t.Fatalf("first stop status=%d body=%s, want retryable failure", resp.StatusCode, body)
	}
	if got, err := store.Get(t.Context(), id, "alpha"); err != nil || got.Status != types.DisposableScenarioStopping {
		t.Fatalf("status after lost acknowledgement = %+v, %v", got, err)
	}
	starter.SetDefault(procmocks.CommandBehavior{})
	resp, body := live.DoJSON(t, http.MethodPost, stopPath, `{}`)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("retry stop status=%d body=%s", resp.StatusCode, body)
	}
	var stopResponse types.DisposableScenarioInstance
	if err := json.Unmarshal(body, &stopResponse); err != nil || stopResponse.Status != types.DisposableScenarioStopped {
		t.Fatalf("stop route returned stale instance state %+v err=%v body=%s", stopResponse, err, body)
	}
	if len(starter.Calls) != 2 || !reflect.DeepEqual(starter.Calls[0].Args, starter.Calls[1].Args) {
		t.Fatalf("stop retries did not replay exact argv: %+v", starter.Calls)
	}
	wantArgs := []string{"scenario", "stop", "alpha", "--instance", identity.Variant, "--path", identity.SourceRoot}
	if !reflect.DeepEqual(starter.Calls[1].Args, wantArgs) {
		t.Fatalf("stop argv=%q, want %q", starter.Calls[1].Args, wantArgs)
	}
	if got, err := store.Get(t.Context(), id, "alpha"); err != nil || got.Status != types.DisposableScenarioStopped {
		t.Fatalf("status after stop replay = %+v, %v", got, err)
	}
}

func TestDisposableRestartKeepsUncertainChildIndeterminateAndNeverRestartsIt(t *testing.T) {
	root, stateBase := t.TempDir(), t.TempDir()
	id := uuid.New()
	sb := activeSandboxWithScenario(t, id, root, filepath.Join(t.TempDir(), "merged"))
	service := &sandboxiface.FakeService{
		GetFn:          func(context.Context, uuid.UUID) (*types.Sandbox, error) { return sb, nil },
		BeginProcessFn: func(context.Context, uuid.UUID) (*types.Sandbox, func(), error) { return sb, func() {}, nil },
	}
	starter := procmocks.NewFakeStarter()
	_, store, db := disposableScenarioManager(t, starter, []uuid.UUID{id}, root, stateBase)
	identity, err := types.DeriveDisposableScenarioInstance(sb, "alpha", stateBase)
	if err != nil {
		t.Fatal(err)
	}
	identity.Status = types.DisposableScenarioRunning
	if _, err := store.Ensure(t.Context(), identity); err != nil {
		t.Fatalf("persist prior API child identity: %v", err)
	}
	terminal := identity
	terminal.Scenario = "beta"
	terminal.Variant += "-beta"
	terminal.LockKey = "beta@" + terminal.Variant
	terminal.PortNamespace = terminal.Variant
	terminal.SourceRoot = filepath.Join(sb.MergedDir, "scenarios", "beta")
	terminal.StateRoot = filepath.Join(stateBase, "disposable-scenarios", id.String(), "beta")
	terminal.BuildOutputRoot = filepath.Join(terminal.StateRoot, "build-output")
	terminal.Status = types.DisposableScenarioStopped
	if _, err := store.Ensure(t.Context(), terminal); err != nil {
		t.Fatalf("persist terminal sibling instance: %v", err)
	}
	oldAPITracker := process.NewTracker(schedule.System())
	starter.SetDefault(procmocks.CommandBehavior{Hold: true})
	priorHandle, err := starter.Start(t.Context(), process.StartOpts{Path: "fake-child"})
	if err != nil {
		t.Fatalf("create fake prior-incarnation child: %v", err)
	}
	if _, err := oldAPITracker.TrackHandle(id, priorHandle, "fake-child", "prior-api"); err != nil {
		t.Fatalf("track prior-incarnation child: %v", err)
	}
	if len(oldAPITracker.GetProcesses(id)) != 1 {
		t.Fatal("old tracker did not retain its fake child handle")
	}

	// Simulate an API process crash by closing its SQLite connection, then open
	// the persisted database through the production DSN and create new owner
	// objects. This models a fresh repository object and process tracker.
	var seq int
	var name, dbPath string
	if err := db.QueryRowContext(t.Context(), `PRAGMA database_list`).Scan(&seq, &name, &dbPath); err != nil {
		t.Fatalf("read test database path: %v", err)
	}
	dsn, err := storage.SQLiteDSNAt(dbPath, storage.SQLiteTuning{TxLock: "immediate"})
	if err != nil {
		t.Fatalf("build restarted API SQLite DSN: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close first API database handle: %v", err)
	}
	restartedDB, err := sql.Open("sqlite", dsn)
	if err != nil {
		t.Fatalf("open restarted API database handle: %v", err)
	}
	restartedDB.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = restartedDB.Close() })
	if err := repository.EnsureSchema(t.Context(), restartedDB, schedule.System()); err != nil {
		t.Fatalf("reconcile schema for restarted API: %v", err)
	}
	restartedStore := repository.NewDisposableScenarioStore(restartedDB, schedule.System())
	newAPITracker := process.NewTracker(schedule.System())
	manager := handlers.NewDisposableScenarioManager(restartedStore, starter)
	if len(newAPITracker.GetProcesses(id)) != 0 {
		t.Fatal("new tracker unexpectedly recovered a prior process handle")
	}
	// The old fake child is abandoned with its tracker, but is never waited on,
	// killed, or mistaken for an absent real process by this source-only test.
	starter.Reset()
	changed, err := manager.ReconcileAfterRestart(t.Context())
	if err != nil || changed != 1 {
		t.Fatalf("restart reconciliation changed=%d err=%v, want one indeterminate instance", changed, err)
	}
	stored, err := restartedStore.Get(t.Context(), id, "alpha")
	if err != nil || stored.Status != types.DisposableScenarioIndeterminate {
		t.Fatalf("reconciled state=%+v err=%v", stored, err)
	}
	if stored.Variant != identity.Variant || stored.SourceRoot != identity.SourceRoot || stored.StateRoot != identity.StateRoot || stored.BuildOutputRoot != identity.BuildOutputRoot {
		t.Fatalf("restart changed durable child identity: got %+v want %+v", stored, identity)
	}
	terminalAfterRestart, err := restartedStore.Get(t.Context(), id, "beta")
	if err != nil || terminalAfterRestart.Status != types.DisposableScenarioStopped || terminalAfterRestart.Variant != terminal.Variant || terminalAfterRestart.SourceRoot != terminal.SourceRoot || terminalAfterRestart.StateRoot != terminal.StateRoot || terminalAfterRestart.BuildOutputRoot != terminal.BuildOutputRoot {
		t.Fatalf("restart changed terminal row: got %+v want %+v err=%v", terminalAfterRestart, terminal, err)
	}
	changed, err = manager.ReconcileAfterRestart(t.Context())
	if err != nil || changed != 0 {
		t.Fatalf("repeat restart reconciliation changed=%d err=%v; indeterminate and terminal rows should be stable", changed, err)
	}

	live := newLive(t, service, withStarter(starter), func(h *handlers.Handlers) {
		h.DisposableScenarioManager = manager
		h.Config.Driver.BaseDir = stateBase
	})
	startPath := sandboxesPath(id, "/disposable-scenarios/alpha/start")
	resp, body := live.DoJSON(t, http.MethodPost, startPath, `{}`)
	if resp.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("retry start status=%d body=%s, want fail-closed unavailable", resp.StatusCode, body)
	}
	var envelope struct {
		Instance types.DisposableScenarioInstance `json:"instance"`
	}
	if err := json.Unmarshal(body, &envelope); err != nil || envelope.Instance.Status != types.DisposableScenarioIndeterminate {
		t.Fatalf("retry start did not return indeterminate state: instance=%+v err=%v body=%s", envelope.Instance, err, body)
	}
	stopPath := sandboxesPath(id, "/disposable-scenarios/alpha/stop")
	resp, body = live.DoJSON(t, http.MethodPost, stopPath, `{}`)
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("uncertain stop status=%d body=%s, want conflict", resp.StatusCode, body)
	}
	stored, err = restartedStore.Get(t.Context(), id, "alpha")
	if err != nil || stored.Status != types.DisposableScenarioIndeterminate {
		t.Fatalf("uncertain child was falsely stopped: state=%+v err=%v", stored, err)
	}
	if len(starter.Calls) != 0 {
		t.Fatalf("restart retry reached process or host lifecycle starter: %+v", starter.Calls)
	}
}

func TestDisposableRestartStopsOnlyAProvenAbsentChildGroup(t *testing.T) {
	root, stateBase := t.TempDir(), t.TempDir()
	ids := []uuid.UUID{uuid.New()}
	_, store, db := disposableScenarioManager(t, procmocks.NewFakeStarter(), ids, root, stateBase)
	merged := t.TempDir()
	for _, scenario := range []string{"alpha", "beta"} {
		for _, base := range []string{root, merged} {
			manifestDir := filepath.Join(base, "scenarios", scenario, ".vrooli")
			if err := os.MkdirAll(manifestDir, 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(manifestDir, "service.json"), []byte(`{"service":{"name":"`+scenario+`"}}`), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	sb := &types.Sandbox{ID: ids[0], Status: types.StatusActive, ScopePath: root, ProjectRoot: root, MergedDir: merged}
	instances := make([]types.DisposableScenarioInstance, 0, 2)
	for _, scenario := range []string{"alpha", "beta"} {
		instance, err := types.DeriveDisposableScenarioInstance(sb, scenario, stateBase)
		if err != nil {
			t.Fatal(err)
		}
		instance.Status = types.DisposableScenarioStarting
		if _, err := store.Ensure(t.Context(), instance); err != nil {
			t.Fatalf("persist %s starting intent: %v", scenario, err)
		}
		child := types.DisposableScenarioChild{PID: 91001, ProcessGroup: 91001, StartTicks: 441, BootID: "00000000-0000-0000-0000-000000000001"}
		if scenario == "beta" {
			child.PID, child.ProcessGroup = 91002, 91002
		}
		if err := store.RecordChild(t.Context(), ids[0], scenario, child); err != nil {
			t.Fatalf("persist %s child identity: %v", scenario, err)
		}
		if err := store.RecordChild(t.Context(), ids[0], scenario, child); err == nil {
			t.Fatalf("%s child identity was overwritten on retry", scenario)
		}
		instance.Child = &child
		instance.Status = types.DisposableScenarioRunning
		instances = append(instances, instance)
	}

	var seq int
	var name, dbPath string
	if err := db.QueryRowContext(t.Context(), `PRAGMA database_list`).Scan(&seq, &name, &dbPath); err != nil {
		t.Fatalf("read test database path: %v", err)
	}
	dsn, err := storage.SQLiteDSNAt(dbPath, storage.SQLiteTuning{TxLock: "immediate"})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	restartedDB, err := sql.Open("sqlite", dsn)
	if err != nil {
		t.Fatal(err)
	}
	restartedDB.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = restartedDB.Close() })
	if err := repository.EnsureSchema(t.Context(), restartedDB, schedule.System()); err != nil {
		t.Fatalf("reconcile schema after API restart: %v", err)
	}
	restartedStore := repository.NewDisposableScenarioStore(restartedDB, schedule.System())
	starter := procmocks.NewFakeStarter()
	restartedManager := handlers.NewDisposableScenarioManagerWithChildInspector(restartedStore, starter, func(child types.DisposableScenarioChild) process.ChildGroupState {
		if child.PID == 91001 {
			return process.ChildGroupAbsent
		}
		return process.ChildGroupPresent
	})
	changed, err := restartedManager.ReconcileAfterRestart(t.Context())
	if err != nil || changed != 2 {
		t.Fatalf("restart reconciliation changed=%d err=%v, want both child records reconciled", changed, err)
	}
	alpha, err := restartedStore.Get(t.Context(), ids[0], "alpha")
	if err != nil || alpha.Status != types.DisposableScenarioStopped || !reflect.DeepEqual(alpha.Child, instances[0].Child) {
		t.Fatalf("proven absent child = %+v err=%v; want stopped with identity preserved", alpha, err)
	}
	beta, err := restartedStore.Get(t.Context(), ids[0], "beta")
	if err != nil || beta.Status != types.DisposableScenarioIndeterminate || !reflect.DeepEqual(beta.Child, instances[1].Child) {
		t.Fatalf("live child = %+v err=%v; want indeterminate with identity preserved", beta, err)
	}
	service := &sandboxiface.FakeService{
		GetFn:          func(context.Context, uuid.UUID) (*types.Sandbox, error) { return sb, nil },
		BeginProcessFn: func(context.Context, uuid.UUID) (*types.Sandbox, func(), error) { return sb, func() {}, nil },
	}
	live := newLive(t, service, withStarter(starter), func(h *handlers.Handlers) {
		h.DisposableScenarioManager = restartedManager
		h.Config.Driver.BaseDir = stateBase
	})
	if resp, body := live.DoJSON(t, http.MethodPost, sandboxesPath(ids[0], "/disposable-scenarios/alpha/stop"), `{}`); resp.StatusCode != http.StatusOK {
		t.Fatalf("stop for proven absent child status=%d body=%s, want recovered success", resp.StatusCode, body)
	} else if strings.Contains(string(body), "91001") || strings.Contains(string(body), "bootId") || strings.Contains(string(body), `"child"`) {
		t.Fatalf("public stop response leaked internal process identity: %s", body)
	}
	if resp, body := live.DoJSON(t, http.MethodPost, sandboxesPath(ids[0], "/disposable-scenarios/beta/stop"), `{}`); resp.StatusCode != http.StatusConflict {
		t.Fatalf("stop for live child status=%d body=%s, want fail-closed conflict", resp.StatusCode, body)
	}
	if err := restartedManager.StopSandbox(t.Context(), ids[0]); err == nil {
		t.Fatal("teardown must remain blocked while a live child has no adopted handle")
	}
	if len(starter.Calls) != 0 {
		t.Fatalf("restart reconciliation invoked a host process: %+v", starter.Calls)
	}
}
