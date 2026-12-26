package main

import (
	"context"
	"database/sql"
	"net/url"
	"os"
	"slices"
	"strings"
	"testing"

	"secrets-manager-api/internal/testutil"

	"github.com/google/uuid"

	"github.com/vrooli/api-core/database"
)

func isolatedPostgresDSN(t *testing.T) string {
	t.Helper()
	dsn := strings.TrimSpace(os.Getenv("TEST_DATABASE_URL"))
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}
	ctx := t.Context()
	admin, err := sql.Open("postgres", dsn)
	testutil.RequireNoError(t, err, "open disposable PostgreSQL database")
	t.Cleanup(func() { _ = admin.Close() })

	schema := "vault_rollback_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	_, err = admin.ExecContext(ctx, "CREATE SCHEMA "+schema)
	testutil.RequireNoError(t, err, "create isolated rollback schema")
	t.Cleanup(func() {
		_, err := admin.ExecContext(context.Background(), "DROP SCHEMA "+schema+" CASCADE")
		testutil.RequireNoError(t, err, "remove isolated rollback schema")
	})
	if strings.HasPrefix(dsn, "postgres://") || strings.HasPrefix(dsn, "postgresql://") {
		parsed, err := url.Parse(dsn)
		testutil.RequireNoError(t, err, "parse PostgreSQL fixture URL")
		params := parsed.Query()
		params.Set("search_path", schema)
		parsed.RawQuery = params.Encode()
		dsn = parsed.String()
	} else {
		dsn += " search_path=" + schema
	}
	return dsn
}

func TestPostgresVaultSchemaRollsBackFailedAuditIndex(t *testing.T) {
	dsn := isolatedPostgresDSN(t)
	pool, err := sql.Open("postgres", dsn)
	testutil.RequireNoError(t, err, "open isolated rollback connection")
	defer pool.Close()

	assertVaultSchemaRollback(t, pool, func(ctx context.Context) error {
		return initializeVaultStorage(ctx, pool, database.DriverPostgres)
	})
}

func assertVaultSchemaRollback(t *testing.T, pool *sql.DB, initialize func(context.Context) error) {
	t.Helper()
	ctx := t.Context()

	_, err := pool.ExecContext(ctx, `CREATE TABLE pm_audit_events (id TEXT PRIMARY KEY, workspace_id TEXT NOT NULL, event_key TEXT NOT NULL);
		INSERT INTO pm_audit_events VALUES ('legacy-a', 'fixture', ''), ('legacy-b', 'fixture', 'legacy-a');
		CREATE TABLE pm_broker_sessions (id TEXT PRIMARY KEY);
		INSERT INTO pm_broker_sessions VALUES ('legacy-session')`)
	testutil.RequireNoError(t, err, "seed a duplicate produced only by audit key backfill")

	if err := initialize(ctx); err == nil || !strings.Contains(err.Error(), "index vault audit event keys") {
		t.Fatalf("initialize() = %v, want an audit index failure", err)
	}
	var key string
	err = pool.QueryRowContext(ctx, `SELECT event_key FROM pm_audit_events WHERE id='legacy-a'`).Scan(&key)
	testutil.RequireNoError(t, err, "read the original event key")
	rows, err := pool.QueryContext(ctx, `SELECT * FROM pm_audit_events WHERE 1=0`)
	testutil.RequireNoError(t, err, "inspect the remaining audit columns")
	columns, err := rows.Columns()
	closeErr := rows.Close()
	testutil.RequireNoError(t, err, "read the remaining audit columns")
	testutil.RequireNoError(t, closeErr, "close the audit column result")
	repaired := slices.Contains(columns, "correlation_id")
	if key != "" || repaired {
		t.Fatalf("failed initialization committed vault changes: event key %q, repaired column %t", key, repaired)
	}

	_, err = pool.ExecContext(ctx, `UPDATE pm_audit_events SET event_key='legacy-b' WHERE id='legacy-b'`)
	testutil.RequireNoError(t, err, "resolve the synthetic conflict")
	testutil.RequireNoError(t, initialize(ctx), "retry vault initialization")
	err = pool.QueryRowContext(ctx, `SELECT event_key FROM pm_audit_events WHERE id='legacy-a'`).Scan(&key)
	testutil.RequireNoError(t, err, "read the repaired event key")
	if key != "legacy-a" {
		t.Fatalf("successful retry did not backfill the event key: %q", key)
	}
	var epoch int64
	const wideEpoch = int64(1) << 32
	err = pool.QueryRowContext(ctx, `UPDATE pm_broker_sessions SET recovery_epoch=$1
		WHERE id='legacy-session' AND recovery_epoch=1 RETURNING recovery_epoch`, wideEpoch).Scan(&epoch)
	testutil.RequireNoError(t, err, "round-trip a wide recovery epoch after legacy repair")
	if epoch != wideEpoch {
		t.Fatalf("repaired recovery epoch = %d, want %d", epoch, wideEpoch)
	}
}
