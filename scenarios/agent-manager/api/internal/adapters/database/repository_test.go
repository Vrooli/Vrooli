package database

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jmoiron/sqlx"
	"github.com/sirupsen/logrus"
	_ "modernc.org/sqlite"
)

// setupTestDB creates a fresh SQLite database and closes it with the test.
// Cleanup belongs to testing.T so it runs after early failures as well.
func setupTestDB(t *testing.T) *DB {
	t.Helper()

	// Unit repositories need isolated durable semantics, not host disk fsyncs.
	dsn := fmt.Sprintf("file:%s?mode=memory&cache=shared&_pragma=foreign_keys(ON)&_pragma=busy_timeout(10000)", uuid.NewString())

	sqlDB, err := sqlx.Connect("sqlite", dsn)
	if err != nil {
		t.Fatalf("connect sqlite: %v", err)
	}

	log := logrus.New()
	log.SetOutput(os.Stdout)
	log.SetLevel(logrus.PanicLevel) // Suppress logs during tests

	wrapped := &DB{
		DB:  sqlDB,
		log: log,
	}
	if err := wrapped.initSchema(); err != nil {
		_ = sqlDB.Close()
		t.Fatalf("init schema: %v", err)
	}

	t.Cleanup(func() {
		_ = sqlDB.Close()
	})
	return wrapped
}

func TestInitSchemaCreatesRoleOnlyProfileTable(t *testing.T) {
	db := setupTestDB(t)

	var roleRefColumns int
	if err := db.Get(&roleRefColumns, "SELECT COUNT(*) FROM pragma_table_info('agent_profiles') WHERE name = 'role_ref'"); err != nil {
		t.Fatalf("inspect role_ref: %v", err)
	}
	if roleRefColumns != 1 {
		t.Fatalf("role_ref columns = %d, want 1", roleRefColumns)
	}

	for _, legacyColumn := range []string{"runner_type", "model", "policy_ref", "model_preset", "fallback_runner_types"} {
		var count int
		if err := db.Get(&count, "SELECT COUNT(*) FROM pragma_table_info('agent_profiles') WHERE name = ?", legacyColumn); err != nil {
			t.Fatalf("inspect %s: %v", legacyColumn, err)
		}
		if count != 0 {
			t.Fatalf("legacy column %s unexpectedly present", legacyColumn)
		}
	}
}

func TestInitSchemaUpgradesExistingConversationSearchSequenceColumns(t *testing.T) {
	db := setupTestDB(t)
	for _, statement := range []string{
		`ALTER TABLE conversation_search_catalog DROP COLUMN native_record_sequence`,
		`ALTER TABLE conversation_search_generation_documents DROP COLUMN native_record_sequence`,
		`INSERT INTO conversation_search_generation_documents (generation_id, document_id, content) VALUES ('generation', 'document', 'existing text')`,
		`CREATE TABLE conversation_search_documents AS SELECT * FROM conversation_search_generation_documents`,
	} {
		if _, err := db.Exec(statement); err != nil {
			t.Fatalf("create pre-sequence schema: %v", err)
		}
	}

	for range 2 {
		if err := db.InitializeSchema(); err != nil {
			t.Fatalf("InitializeSchema: %v", err)
		}
	}
	var catalogSequenceColumns int
	if err := db.Get(&catalogSequenceColumns, `SELECT COUNT(*) FROM pragma_table_info('conversation_search_catalog') WHERE name = 'native_record_sequence'`); err != nil || catalogSequenceColumns != 1 {
		t.Fatalf("catalog native sequence column count = %d, err = %v", catalogSequenceColumns, err)
	}
	for _, table := range []string{"conversation_search_generation_documents", "conversation_search_documents"} {
		var existing struct {
			Content  string `db:"content"`
			Sequence int    `db:"native_record_sequence"`
		}
		if err := db.Get(&existing, `SELECT content, native_record_sequence FROM `+table+` WHERE document_id = 'document'`); err != nil {
			t.Fatalf("read migrated row in %s: %v", table, err)
		}
		if existing.Content != "existing text" || existing.Sequence != 0 {
			t.Fatalf("migrated row in %s = %+v", table, existing)
		}
	}
}

func TestInitSchemaMigratesExistingInvocationReadModelRunColumnsBeforeValidation(t *testing.T) {
	tmpDir := t.TempDir()
	sqlDB, err := sqlx.Connect("sqlite", fmt.Sprintf("file:%s?_pragma=foreign_keys(ON)", filepath.Join(tmpDir, "legacy.db")))
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	// This is the exact pre-cost-attribution projection shape. The schema
	// validator must not reject it before the additive migration has a chance
	// to add the new columns.
	if _, err := sqlDB.Exec(`CREATE TABLE invocation_read_model_runs (
		run_id TEXT PRIMARY KEY, occurred_at TEXT NOT NULL, created_at TEXT NOT NULL,
		started_at TEXT, ended_at TEXT, duration_ms INTEGER NOT NULL DEFAULT 0,
		status TEXT NOT NULL, profile_id TEXT NOT NULL DEFAULT 'unknown',
		runner_type TEXT NOT NULL DEFAULT 'unknown', model TEXT NOT NULL DEFAULT 'unknown',
		tag TEXT NOT NULL DEFAULT 'unknown', total_cost_usd REAL NOT NULL DEFAULT 0,
		total_tokens INTEGER NOT NULL DEFAULT 0, cost_time_basis TEXT NOT NULL DEFAULT 'terminal_projection',
		projected_at TEXT NOT NULL DEFAULT (datetime('now'))
	)`); err != nil {
		t.Fatal(err)
	}
	wrapped := NewDB(sqlDB, logrus.New())
	if err := wrapped.InitializeSchema(); err != nil {
		t.Fatalf("InitializeSchema: %v", err)
	}
	columns, err := wrapped.tableColumns(context.Background(), "invocation_read_model_runs")
	if err != nil {
		t.Fatal(err)
	}
	for _, column := range []string{"input_cost_usd", "output_cost_usd", "cache_read_cost_usd", "cache_creation_cost_usd", "input_tokens", "output_tokens", "cache_read_tokens", "cache_creation_tokens", "preamble_injected_tokens", "preamble_fixed_tokens", "preamble_token_basis", "unattributed_tokens", "unattributed_reason"} {
		if _, ok := columns[column]; !ok {
			t.Fatalf("migration did not add %s; columns=%v", column, columns)
		}
	}
}

func TestInitSchemaMigratesExistingFindingColumnsBeforeValidation(t *testing.T) {
	tmpDir := t.TempDir()
	sqlDB, err := sqlx.Connect("sqlite", fmt.Sprintf("file:%s?_pragma=foreign_keys(ON)", filepath.Join(tmpDir, "legacy-findings.db")))
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	if _, err := sqlDB.Exec(`CREATE TABLE run_findings (
		id TEXT PRIMARY KEY, run_id TEXT NOT NULL, investigation_run_id TEXT NOT NULL,
		category TEXT NOT NULL, severity TEXT NOT NULL, recommendation_text TEXT NOT NULL,
		evidence TEXT NOT NULL DEFAULT '', target_path TEXT NOT NULL DEFAULT '',
		fingerprint TEXT NOT NULL, operator_decision TEXT NOT NULL DEFAULT '', created_at TEXT NOT NULL
	)`); err != nil {
		t.Fatal(err)
	}
	if _, err := sqlDB.Exec(`INSERT INTO run_findings
		(id,run_id,investigation_run_id,category,severity,recommendation_text,evidence,target_path,fingerprint,operator_decision,created_at)
		VALUES ('legacy-finding','run-a','investigation-a','tooling','warning','Inspect the command','command outcome owner','api/run.go','legacy-fingerprint','','2026-09-06T12:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	wrapped := NewDB(sqlDB, logrus.New())
	if err := wrapped.InitializeSchema(); err != nil {
		t.Fatalf("InitializeSchema: %v", err)
	}
	columns, err := wrapped.tableColumns(context.Background(), "run_findings")
	if err != nil {
		t.Fatal(err)
	}
	for _, column := range []string{"friction_topic", "cites_resolved_commands", "cites_real_outcome", "cites_attributed_owner", "quality_signal"} {
		if _, ok := columns[column]; !ok {
			t.Fatalf("migration did not add %s; columns=%v", column, columns)
		}
	}
	for _, column := range retiredRunFindingColumns {
		if _, ok := columns[column]; ok {
			t.Fatalf("migration kept the retired column %s; columns=%v", column, columns)
		}
	}
	var quality string
	var resolved, outcome, owner bool
	if err := sqlDB.QueryRow(`SELECT quality_signal,cites_resolved_commands,cites_real_outcome,cites_attributed_owner FROM run_findings WHERE id='legacy-finding'`).Scan(&quality, &resolved, &outcome, &owner); err != nil {
		t.Fatal(err)
	}
	if quality != "unavailable" || resolved || outcome || owner {
		t.Fatalf("legacy keyword-shaped finding was upgraded during migration: quality=%q resolved=%v outcome=%v owner=%v", quality, resolved, outcome, owner)
	}
}

func TestInitSchemaMigratesExistingInvestigationReceiptTimingColumn(t *testing.T) {
	tmpDir := t.TempDir()
	sqlDB, err := sqlx.Connect("sqlite", fmt.Sprintf("file:%s?_pragma=foreign_keys(ON)", filepath.Join(tmpDir, "legacy-investigation.db")))
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	if _, err := sqlDB.Exec(`CREATE TABLE investigation_cross_scenario_calls (
		run_id TEXT NOT NULL, receipt_event_id TEXT NOT NULL, target_scenario TEXT NOT NULL,
		operation TEXT NOT NULL, outcome TEXT NOT NULL, status_code INTEGER NOT NULL,
		duration_ms INTEGER NOT NULL, verified INTEGER NOT NULL, projection TEXT NOT NULL,
		ledger_availability TEXT NOT NULL, PRIMARY KEY (run_id, receipt_event_id)
	)`); err != nil {
		t.Fatal(err)
	}
	wrapped := NewDB(sqlDB, logrus.New())
	if err := wrapped.InitializeSchema(); err != nil {
		t.Fatalf("initialize legacy investigation schema: %v", err)
	}
	var count int
	if err := sqlDB.Get(&count, "SELECT COUNT(*) FROM pragma_table_info('investigation_cross_scenario_calls') WHERE name = 'occurred_at'"); err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("occurred_at column count = %d, want 1", count)
	}
}

func TestDataDirPrefersCanonicalStorageOverLegacyFallbackEnv(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("SQLITE_DATABASE_PATH", filepath.Join(home, "legacy-sqlite-root"))
	t.Setenv("VROOLI_DATA", filepath.Join(home, "legacy-vrooli-data"))
	t.Setenv("AM_SQLITE_PATH", "")
	// Exercise the HOME-derived default, not a host-level canonical override
	// inherited by the test process (for example from web-console).
	t.Setenv("VROOLI_STORAGE_ROOT", "")
	t.Setenv("VROOLI_DATA_ROOT", "")
	t.Setenv("VROOLI_STORAGE_NAMESPACE", "")
	t.Setenv("VROOLI_SCENARIO", "")
	t.Setenv("VROOLI_VARIANT", "")

	got, err := DataDir()
	if err != nil {
		t.Fatalf("DataDir(): %v", err)
	}
	want := filepath.Join(home, ".vrooli", "data", "vrooli", "agent-manager")
	if got != want {
		t.Fatalf("DataDir() = %q, want %q", got, want)
	}
}

func TestSQLiteDSNUsesCanonicalPathWithoutLegacyMigration(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("AM_SQLITE_PATH", "")
	t.Setenv("DATABASE_URL", "")
	t.Setenv("SQLITE_DATABASE_PATH", filepath.Join(home, "legacy-sqlite-root"))
	t.Setenv("VROOLI_DATA", filepath.Join(home, "legacy-vrooli-data"))
	t.Setenv("VROOLI_STORAGE_ROOT", "")
	t.Setenv("VROOLI_DATA_ROOT", "")
	t.Setenv("VROOLI_STORAGE_NAMESPACE", "")
	t.Setenv("VROOLI_SCENARIO", "")
	t.Setenv("VROOLI_VARIANT", "")

	dsn, err := SQLiteDSN(nil)
	if err != nil {
		t.Fatalf("SQLiteDSN() error = %v", err)
	}
	wantPath := filepath.Join(home, ".vrooli", "data", "vrooli", "agent-manager", "agent-manager.db")
	if !strings.Contains(dsn, wantPath) {
		t.Fatalf("SQLiteDSN() = %q, want path containing %q", dsn, wantPath)
	}
	if _, err := os.Stat(filepath.Dir(wantPath)); err != nil {
		t.Fatalf("expected canonical sqlite dir at %s: %v", filepath.Dir(wantPath), err)
	}
}

// ============================================================================
// Profile Repository Tests
// ============================================================================
