package repository_test

import (
	"context"
	"database/sql"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	_ "modernc.org/sqlite"

	"workspace-sandbox/internal/repository"
	"workspace-sandbox/internal/types"

	"github.com/vrooli/api-core/schedule"
	"github.com/vrooli/api-core/scheduletest"
)

// openRawSQLite returns a connected handle WITHOUT applying any
// schema. The schema_version tests need to drive the version state
// directly — using db.NewSQLite (which calls EnsureSchema) would mask
// the cases under test.
func openRawSQLite(t *testing.T) *sql.DB {
	t.Helper()
	path := filepath.Join(t.TempDir(), "test.db")
	dsn := path +
		"?_pragma=journal_mode(WAL)" +
		"&_pragma=foreign_keys(1)" +
		"&_pragma=busy_timeout(5000)"
	d, err := sql.Open("sqlite", dsn)
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	d.SetMaxOpenConns(1)
	t.Cleanup(func() { d.Close() })
	return d
}

func TestEnsureSchema_FreshInitWritesExpectedVersion(t *testing.T) {
	db := openRawSQLite(t)
	clk := scheduletest.New(time.Date(2026, 4, 29, 12, 0, 0, 0, time.UTC))

	if err := repository.EnsureSchema(context.Background(), db, clk); err != nil {
		t.Fatalf("EnsureSchema: %v", err)
	}

	var v int
	if err := db.QueryRow(`SELECT MAX(version) FROM schema_version`).Scan(&v); err != nil {
		t.Fatalf("read version: %v", err)
	}
	if v != repository.ExpectedSchemaVersion {
		t.Errorf("version = %d, want %d", v, repository.ExpectedSchemaVersion)
	}

	var appliedAt string
	if err := db.QueryRow(`SELECT applied_at FROM schema_version WHERE version = ?`, v).Scan(&appliedAt); err != nil {
		t.Fatalf("read applied_at: %v", err)
	}
	if !strings.Contains(appliedAt, "2026-04-29") {
		t.Errorf("applied_at = %q, want it to reflect the fake clock (2026-04-29)", appliedAt)
	}
}

func TestEnsureSchemaV8AddsChildIdentityToExistingDisposableRows(t *testing.T) {
	db := openRawSQLite(t)
	legacySQL := strings.Replace(repository.SchemaSQL,
		"    child_pid          INTEGER NOT NULL DEFAULT 0,\n"+
			"    child_process_group INTEGER NOT NULL DEFAULT 0,\n"+
			"    child_start_ticks  INTEGER NOT NULL DEFAULT 0,\n"+
			"    child_boot_id      TEXT NOT NULL DEFAULT '',\n", "", 1)
	if legacySQL == repository.SchemaSQL {
		t.Fatal("failed to derive the v7 disposable-scenario schema fixture")
	}
	if _, err := db.Exec(legacySQL); err != nil {
		t.Fatalf("create v7 schema: %v", err)
	}
	id := uuid.New()
	if _, err := db.Exec(`INSERT INTO sandboxes(id, scope_path, project_root, created_at, last_used_at, updated_at) VALUES (?, '/repo', '/repo', 'now', 'now', 'now')`, id.String()); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO disposable_scenario_instances (
		sandbox_id, scenario, variant, lock_key, port_namespace, source_root, build_output_root, state_root, status, created_at, updated_at
	) VALUES (?, 'alpha', 'wsb-old', 'alpha@wsb-old', 'wsb-old', '/merged/scenarios/alpha', '/state/build-output', '/state', 'running', 'then', 'then')`, id.String()); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO schema_version(version, applied_at) VALUES (7, 'then')`); err != nil {
		t.Fatal(err)
	}
	if err := repository.EnsureSchema(context.Background(), db, schedule.System()); err != nil {
		t.Fatalf("upgrade schema to v8: %v", err)
	}
	stored, err := repository.NewDisposableScenarioStore(db, schedule.System()).Get(context.Background(), id, "alpha")
	if err != nil || stored.Status != types.DisposableScenarioRunning || stored.Child != nil || stored.Variant != "wsb-old" || stored.StateRoot != "/state" {
		t.Fatalf("legacy row after additive migration = %+v err=%v", stored, err)
	}
}

func TestEnsureSchema_V7PreservesDisposableIdentityAndAllowsIndeterminate(t *testing.T) {
	db := openRawSQLite(t)
	ctx := context.Background()
	clk := scheduletest.New(time.Date(2026, 11, 22, 12, 0, 0, 0, time.UTC))
	legacySchema := strings.Replace(repository.SchemaSQL,
		"'starting', 'running', 'stopping', 'indeterminate', 'stopped'",
		"'starting', 'running', 'stopping', 'stopped'", 1)
	if legacySchema == repository.SchemaSQL {
		t.Fatal("v6 fixture did not remove indeterminate from the status constraint")
	}
	if _, err := db.Exec(legacySchema); err != nil {
		t.Fatalf("apply v6 schema: %v", err)
	}
	const stamp = "2026-11-21T12:00:00Z"
	sandboxID := uuid.New()
	if _, err := db.Exec(`INSERT INTO sandboxes(id, scope_path, project_root, created_at, last_used_at, updated_at) VALUES (?, '/project', '/project', ?, ?, ?)`, sandboxID.String(), stamp, stamp, stamp); err != nil {
		t.Fatal(err)
	}
	identity := types.DisposableScenarioInstance{
		SandboxID: sandboxID, Scenario: "alpha", Variant: "alpha-test-v1", LockKey: "lock-1",
		PortNamespace: "port-1", SourceRoot: "/project/scenarios/alpha", BuildOutputRoot: "/state/build-output",
		StateRoot: "/state", Status: types.DisposableScenarioRunning,
	}
	if _, err := db.Exec(`INSERT INTO disposable_scenario_instances(sandbox_id, scenario, variant, lock_key, port_namespace, source_root, build_output_root, state_root, status, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, identity.SandboxID.String(), identity.Scenario, identity.Variant, identity.LockKey, identity.PortNamespace, identity.SourceRoot, identity.BuildOutputRoot, identity.StateRoot, identity.Status, stamp, stamp); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO schema_version(version, applied_at) VALUES (6, ?)`, stamp); err != nil {
		t.Fatal(err)
	}
	if err := repository.EnsureSchema(ctx, db, clk); err != nil {
		t.Fatalf("migrate v6 database: %v", err)
	}
	store := repository.NewDisposableScenarioStore(db, clk)
	got, err := store.Get(ctx, sandboxID, "alpha")
	if err != nil {
		t.Fatal(err)
	}
	if got.SandboxID != identity.SandboxID || got.Variant != identity.Variant || got.LockKey != identity.LockKey || got.PortNamespace != identity.PortNamespace || got.SourceRoot != identity.SourceRoot || got.BuildOutputRoot != identity.BuildOutputRoot || got.StateRoot != identity.StateRoot || got.Status != types.DisposableScenarioRunning {
		t.Fatalf("migration changed persisted identity/state: got %+v want %+v", got, identity)
	}
	if err := store.SetStatus(ctx, sandboxID, "alpha", types.DisposableScenarioIndeterminate); err != nil {
		t.Fatalf("persist indeterminate after migration: %v", err)
	}
	var version int
	if err := db.QueryRow(`SELECT MAX(version) FROM schema_version`).Scan(&version); err != nil || version != repository.ExpectedSchemaVersion {
		t.Fatalf("schema version=%d err=%v want=%d", version, err, repository.ExpectedSchemaVersion)
	}
}

func TestEnsureSchema_IdempotentReinit(t *testing.T) {
	db := openRawSQLite(t)
	clk := scheduletest.New(time.Date(2026, 4, 29, 12, 0, 0, 0, time.UTC))

	// First init writes the version.
	if err := repository.EnsureSchema(context.Background(), db, clk); err != nil {
		t.Fatalf("first EnsureSchema: %v", err)
	}
	// Second init must be a no-op — same row, same value.
	if err := repository.EnsureSchema(context.Background(), db, clk); err != nil {
		t.Fatalf("second EnsureSchema: %v", err)
	}

	var rows int
	if err := db.QueryRow(`SELECT COUNT(*) FROM schema_version`).Scan(&rows); err != nil {
		t.Fatalf("count rows: %v", err)
	}
	if rows != 1 {
		t.Errorf("schema_version row count = %d, want 1 (idempotent)", rows)
	}
}

func TestEnsureSchema_ReconcilesProvenanceColumnsAtCurrentVersion(t *testing.T) {
	db := openRawSQLite(t)
	ctx := context.Background()
	clk := scheduletest.New(time.Date(2026, 9, 10, 8, 0, 0, 0, time.UTC))
	// These columns were introduced after deployed databases had already
	// reached v4. Replaying CREATE TABLE or the v4 migration cannot repair
	// that state: startup must reconcile the declared schema at every version.
	legacySchema := strings.NewReplacer(
		"\tcontent_digest        TEXT,\n", "",
		"\tevidence_revision     TEXT,\n", "",
	).Replace(repository.SchemaSQL)
	if legacySchema == repository.SchemaSQL {
		t.Fatal("legacy schema fixture did not remove provenance columns")
	}
	if _, err := db.Exec(legacySchema); err != nil {
		t.Fatal(err)
	}
	const originalStamp = "2026-08-22T18:38:29Z"
	if _, err := db.Exec(`INSERT INTO schema_version(version, applied_at) VALUES (?, ?)`, repository.ExpectedSchemaVersion, originalStamp); err != nil {
		t.Fatal(err)
	}
	sandboxID := uuid.New()
	if _, err := db.Exec(`INSERT INTO sandboxes(id, scope_path, project_root, created_at, last_used_at, updated_at) VALUES (?, '/project', '/project', ?, ?, ?)`, sandboxID.String(), originalStamp, originalStamp, originalStamp); err != nil {
		t.Fatal(err)
	}
	oldID := uuid.New()
	if _, err := db.Exec(`INSERT INTO applied_changes(id, sandbox_id, file_path, project_root, change_type, file_size, applied_at) VALUES (?, ?, '/project/old.txt', '/project', 'added', 12, ?)`, oldID.String(), sandboxID.String(), originalStamp); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if err := repository.EnsureSchema(ctx, db, clk); err != nil {
			t.Fatalf("EnsureSchema pass %d: %v", i+1, err)
		}
	}
	repo := repository.NewSandboxRepository(db, clk)
	newChange := &types.AppliedChange{
		SandboxID: sandboxID, FilePath: "/project/new.txt", ProjectRoot: "/project",
		ChangeType: "added", FileSize: 24, ContentDigest: "sha256:new-content",
		EvidenceRevision: "checkpoint:turn-1", AgentManagerRunID: uuid.NewString(),
	}
	if err := repo.RecordAppliedChanges(ctx, []*types.AppliedChange{newChange}); err != nil {
		t.Fatalf("record provenance after upgrading existing database: %v", err)
	}
	changes, err := repo.GetPendingChangeFiles(ctx, "/project", []uuid.UUID{sandboxID})
	if err != nil {
		t.Fatalf("read retained and new provenance: %v", err)
	}
	if len(changes) != 2 {
		t.Fatalf("got %d changes, want old and new rows", len(changes))
	}
	for _, change := range changes {
		switch change.ID {
		case oldID:
			if change.FilePath != "/project/old.txt" || change.FileSize != 12 || change.ContentDigest != "" || change.EvidenceRevision != "" {
				t.Errorf("existing row changed or gained fabricated provenance: %+v", change)
			}
		case newChange.ID:
			if change.ContentDigest != newChange.ContentDigest || change.EvidenceRevision != newChange.EvidenceRevision || change.AgentManagerRunID != newChange.AgentManagerRunID {
				t.Errorf("new provenance was not retained: %+v", change)
			}
		default:
			t.Errorf("unexpected row %s", change.ID)
		}
	}
	var stamp string
	if err := db.QueryRow(`SELECT applied_at FROM schema_version WHERE version = ?`, repository.ExpectedSchemaVersion).Scan(&stamp); err != nil {
		t.Fatal(err)
	}
	if stamp != originalStamp {
		t.Errorf("existing version timestamp changed from %q to %q", originalStamp, stamp)
	}
}

func TestEnsureSchema_WalksForwardThroughRegisteredVersions(t *testing.T) {
	if repository.ExpectedSchemaVersion < 2 {
		t.Skip("requires ExpectedSchemaVersion >= 2 to exercise forward walk")
	}
	db := openRawSQLite(t)
	clk := schedule.System()

	// Simulate a pre-existing DB at version (expected-1): apply DDL,
	// stamp the older version manually, then call EnsureSchema. The
	// new behavior is to walk forward through the registered
	// migrations to ExpectedSchemaVersion and replace the version row.
	if _, err := db.Exec(repository.SchemaSQL); err != nil {
		t.Fatalf("apply schema: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO schema_version(version, applied_at) VALUES (?, ?)`,
		repository.ExpectedSchemaVersion-1, time.Now().UTC().Format(time.RFC3339Nano),
	); err != nil {
		t.Fatalf("seed older version: %v", err)
	}

	if err := repository.EnsureSchema(context.Background(), db, clk); err != nil {
		t.Fatalf("EnsureSchema: %v", err)
	}

	var rows int
	if err := db.QueryRow(`SELECT COUNT(*) FROM schema_version`).Scan(&rows); err != nil {
		t.Fatalf("count rows: %v", err)
	}
	if rows != 1 {
		t.Errorf("schema_version row count = %d, want 1 (single-row contract)", rows)
	}
	var v int
	if err := db.QueryRow(`SELECT MAX(version) FROM schema_version`).Scan(&v); err != nil {
		t.Fatalf("read version: %v", err)
	}
	if v != repository.ExpectedSchemaVersion {
		t.Errorf("version = %d, want %d", v, repository.ExpectedSchemaVersion)
	}
}

func TestEnsureSchema_RefusesNewerVersionThanExpected(t *testing.T) {
	db := openRawSQLite(t)
	clk := schedule.System()

	if _, err := db.Exec(repository.SchemaSQL); err != nil {
		t.Fatalf("apply schema: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO schema_version(version, applied_at) VALUES (?, ?)`,
		repository.ExpectedSchemaVersion+1, time.Now().UTC().Format(time.RFC3339Nano),
	); err != nil {
		t.Fatalf("seed newer version: %v", err)
	}

	err := repository.EnsureSchema(context.Background(), db, clk)
	if err == nil {
		t.Fatal("expected error for newer schema version, got nil")
	}
	if !strings.Contains(err.Error(), "binary is older than database") {
		t.Errorf("error = %v, want it to mention binary older than database", err)
	}
}

func TestEnsureSchema_RejectsNilDeps(t *testing.T) {
	if err := repository.EnsureSchema(context.Background(), nil, schedule.System()); err == nil {
		t.Error("expected error for nil db")
	}
	db := openRawSQLite(t)
	if err := repository.EnsureSchema(context.Background(), db, nil); err == nil {
		t.Error("expected error for nil clock")
	}
}

func TestEnsureSchema_AppliesLegacyMigrations(t *testing.T) {
	db := openRawSQLite(t)
	clk := schedule.System()

	// Simulate a pre-2026 database: full sandboxes schema as it existed
	// before the home-overlay refactor — columns named `driver` (not
	// `driver_id`) and no `home_overlay_state` column. Indexes from the
	// production schema reference owner/reserved_path/idempotency_key,
	// so the seed includes those columns as well to keep CREATE INDEX
	// IF NOT EXISTS valid when EnsureSchema replays the DDL.
	if _, err := db.Exec(`
        CREATE TABLE sandboxes (
            id                  TEXT PRIMARY KEY,
            name                TEXT,
            scope_path          TEXT NOT NULL DEFAULT '/tmp',
            reserved_path       TEXT,
            reserved_paths      TEXT NOT NULL DEFAULT '[]',
            no_lock             INTEGER NOT NULL DEFAULT 0,
            project_root        TEXT NOT NULL DEFAULT '/tmp',
            owner               TEXT,
            owner_type          TEXT NOT NULL DEFAULT 'user',
            status              TEXT NOT NULL DEFAULT 'active',
            error_message       TEXT,
            created_at          TEXT NOT NULL DEFAULT '',
            last_used_at        TEXT NOT NULL DEFAULT '',
            stopped_at          TEXT,
            approved_at         TEXT,
            deleted_at          TEXT,
            driver              TEXT NOT NULL DEFAULT 'overlayfs',
            driver_version      TEXT NOT NULL DEFAULT '1.0',
            lower_dir           TEXT,
            upper_dir           TEXT,
            work_dir            TEXT,
            merged_dir          TEXT,
            size_bytes          INTEGER NOT NULL DEFAULT 0,
            file_count          INTEGER NOT NULL DEFAULT 0,
            active_pids         TEXT NOT NULL DEFAULT '[]',
            session_count       INTEGER NOT NULL DEFAULT 0,
            tags                TEXT NOT NULL DEFAULT '[]',
            metadata            TEXT NOT NULL DEFAULT '{}',
            behavior            TEXT NOT NULL DEFAULT '{}',
            idempotency_key     TEXT UNIQUE,
            version             INTEGER NOT NULL DEFAULT 1,
            updated_at          TEXT NOT NULL DEFAULT '',
            base_commit_hash    TEXT,
            CHECK (status IN ('creating', 'active', 'stopped', 'checkpointed', 'approved', 'rejected', 'deleted', 'error'))
        );
    `); err != nil {
		t.Fatalf("seed pre-2026 sandboxes table: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO sandboxes (id, created_at, last_used_at, updated_at) VALUES ('11111111-1111-1111-1111-111111111111', '', '', '')`); err != nil {
		t.Fatalf("seed legacy row: %v", err)
	}

	if err := repository.EnsureSchema(context.Background(), db, clk); err != nil {
		t.Fatalf("EnsureSchema: %v", err)
	}

	// driver column → driver_id rename
	var driverIDExists, driverExists, homeOverlayExists int
	if err := db.QueryRow(`SELECT COUNT(*) FROM pragma_table_info('sandboxes') WHERE name='driver_id'`).Scan(&driverIDExists); err != nil {
		t.Fatalf("probe driver_id: %v", err)
	}
	if err := db.QueryRow(`SELECT COUNT(*) FROM pragma_table_info('sandboxes') WHERE name='driver'`).Scan(&driverExists); err != nil {
		t.Fatalf("probe driver: %v", err)
	}
	if err := db.QueryRow(`SELECT COUNT(*) FROM pragma_table_info('sandboxes') WHERE name='home_overlay_state'`).Scan(&homeOverlayExists); err != nil {
		t.Fatalf("probe home_overlay_state: %v", err)
	}
	if driverIDExists != 1 {
		t.Errorf("driver_id column missing after migration")
	}
	if driverExists != 0 {
		t.Errorf("legacy driver column still present after rename")
	}
	if homeOverlayExists != 1 {
		t.Errorf("home_overlay_state column missing after migration")
	}

	// driver_id backfill: 'overlayfs' → 'overlayfs-userns'
	var driverID string
	if err := db.QueryRow(`SELECT driver_id FROM sandboxes WHERE id = '11111111-1111-1111-1111-111111111111'`).Scan(&driverID); err != nil {
		t.Fatalf("read driver_id: %v", err)
	}
	if driverID != "overlayfs-userns" {
		t.Errorf("driver_id = %q, want overlayfs-userns", driverID)
	}

	// schema_version row written
	var v int
	if err := db.QueryRow(`SELECT MAX(version) FROM schema_version`).Scan(&v); err != nil {
		t.Fatalf("read version: %v", err)
	}
	if v != repository.ExpectedSchemaVersion {
		t.Errorf("version = %d, want %d", v, repository.ExpectedSchemaVersion)
	}
}
