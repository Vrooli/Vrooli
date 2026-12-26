package main

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	"secrets-manager-api/internal/secrets"
	"secrets-manager-api/internal/vault"

	"github.com/vrooli/api-core/database"
)

// ensurePostgresSchema applies the scenario-owned PostgreSQL schema through
// the same api-core seam used by the routed test-pool contract. This boot-time
// application makes schema availability deterministic for normal starts and
// isolated test pools.
func ensurePostgresSchema(ctx context.Context, db *database.RoutedDB) error {
	if db == nil {
		return fmt.Errorf("database is required for PostgreSQL schema initialization")
	}
	if err := database.EnsureSchemas(ctx, db.Primary(), database.SchemaProviderFunc(secrets.Schema)); err != nil {
		return err
	}
	if _, err := db.Primary().ExecContext(ctx, secrets.ResourceSecretMetadataMigration()); err != nil {
		return fmt.Errorf("apply resource secret metadata migration: %w", err)
	}
	if _, err := db.Primary().ExecContext(ctx, secrets.CredentialAuthorityStorageMigration()); err != nil {
		return fmt.Errorf("apply credential authority storage migration: %w", err)
	}
	return initializeVaultStorage(ctx, db.Primary(), database.DriverPostgres)
}

// initializeVaultStorage commits the vault schema and its repairs together.
// SQLite also initializes the desktop metadata schema in this transaction.
func initializeVaultStorage(ctx context.Context, db database.SQLTxExecutor, driver string) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin %s vault schema initialization: %w", driver, err)
	}
	defer func() { _ = tx.Rollback() }()
	if driver == database.DriverSQLite {
		if _, err := tx.ExecContext(ctx, secrets.DesktopSchema()); err != nil {
			return fmt.Errorf("initialize desktop schema: %w", err)
		}
	}
	if _, err := tx.ExecContext(ctx, vault.Schema()); err != nil {
		return fmt.Errorf("initialize password-manager vault schema: %w", err)
	}
	if err := migrateVaultColumns(ctx, tx, driver); err != nil {
		return err
	}
	if err := allowRequestsBeforeGrants(ctx, tx, driver); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, backfillItemChangeTimes); err != nil {
		return fmt.Errorf("initialize password age: %w", err)
	}
	if err := repairVaultAudit(ctx, tx); err != nil {
		return err
	}
	return tx.Commit()
}

// A pending request can refer to an item before the first grant exists.
// PostgreSQL can relax the constraint directly. SQLite must rebuild it.
func allowRequestsBeforeGrants(ctx context.Context, tx *sql.Tx, driver string) error {
	switch driver {
	case database.DriverSQLite:
		return migrateAccessRequestAsking(ctx, tx)
	case database.DriverPostgres:
		if _, err := tx.ExecContext(ctx, `ALTER TABLE pm_access_requests ALTER COLUMN grant_id DROP NOT NULL`); err != nil {
			return fmt.Errorf("migrate access request asking state: %w", err)
		}
		return nil
	default:
		return fmt.Errorf("unsupported vault storage driver %q", driver)
	}
}

// Keep the same defaults for newly introduced permissions on both engines.
// All table names and definitions are constants owned by this migration.
var vaultColumnUpgrades = []struct {
	table       string
	definitions []string
}{
	{"pm_broker_sessions", []string{
		"resolved_ips TEXT NOT NULL DEFAULT ''", "one_use BOOLEAN NOT NULL DEFAULT FALSE",
		"use_count INTEGER NOT NULL DEFAULT 0", "run_id TEXT NOT NULL DEFAULT ''",
		"recovery_epoch BIGINT NOT NULL DEFAULT 1",
	}},
	{"pm_grants", []string{
		"parent_grant_id TEXT", "one_use BOOLEAN NOT NULL DEFAULT FALSE",
		"use_count INTEGER NOT NULL DEFAULT 0", "rolling BOOLEAN NOT NULL DEFAULT FALSE",
	}},
	{"pm_access_requests", []string{
		"refused_id TEXT NOT NULL DEFAULT ''", "sensitive_action TEXT NOT NULL DEFAULT ''",
		"username TEXT NOT NULL DEFAULT ''", "origin TEXT NOT NULL DEFAULT ''",
		"kind TEXT NOT NULL DEFAULT 'job'", "replaces_id TEXT", "reason TEXT",
		"rolling BOOLEAN NOT NULL DEFAULT FALSE",
	}},
	{"pm_access_request_items", []string{
		"item_revision INTEGER NOT NULL DEFAULT 0", "sensitive BOOLEAN NOT NULL DEFAULT FALSE", "grant_id TEXT",
	}},
	{"pm_items", []string{
		"who TEXT NOT NULL DEFAULT 'only_me'", "acts_for_you BOOLEAN NOT NULL DEFAULT FALSE", "password_changed_at TIMESTAMP",
	}},
	{"pm_audit_events", []string{
		"item_id TEXT", "action TEXT NOT NULL DEFAULT 'unknown'", "outcome TEXT NOT NULL DEFAULT 'unknown'",
		"correlation_id TEXT NOT NULL DEFAULT ''", "event_key TEXT NOT NULL DEFAULT ''",
		"decision TEXT NOT NULL DEFAULT ''", "destination TEXT NOT NULL DEFAULT ''",
		"integrity_hash TEXT NOT NULL DEFAULT ''", "integrity_status TEXT NOT NULL DEFAULT 'unknown'",
	}},
}

func migrateVaultColumns(ctx context.Context, tx *sql.Tx, driver string) error {
	for _, upgrade := range vaultColumnUpgrades {
		for _, definition := range upgrade.definitions {
			column, _, _ := strings.Cut(definition, " ")
			add := " ADD COLUMN IF NOT EXISTS "
			if driver == database.DriverSQLite {
				// SQLite has no IF NOT EXISTS for ADD COLUMN.
				var present bool
				if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM pragma_table_info(?) WHERE name=? COLLATE NOCASE)`, upgrade.table, column).Scan(&present); err != nil {
					return fmt.Errorf("inspect %s.%s: %w", upgrade.table, column, err)
				}
				if present {
					continue
				}
				add = " ADD COLUMN "
			}
			if _, err := tx.ExecContext(ctx, "ALTER TABLE "+upgrade.table+add+definition); err != nil {
				return fmt.Errorf("migrate %s.%s: %w", upgrade.table, column, err)
			}
		}
	}
	if driver == database.DriverPostgres {
		if _, err := tx.ExecContext(ctx, `ALTER TABLE pm_broker_sessions ALTER COLUMN recovery_epoch TYPE BIGINT`); err != nil {
			return fmt.Errorf("migrate broker recovery epoch: %w", err)
		}
	}
	return nil
}

// Repair legacy audit rows before adding either index. An event-key collision
// must roll back both the backfill and the column upgrades.
func repairVaultAudit(ctx context.Context, tx *sql.Tx) error {
	if _, err := tx.ExecContext(ctx, `UPDATE pm_audit_events SET event_key=id WHERE event_key=''`); err != nil {
		return fmt.Errorf("backfill audit event keys: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `CREATE UNIQUE INDEX IF NOT EXISTS pm_audit_events_workspace_event_key_idx ON pm_audit_events(workspace_id,event_key)`); err != nil {
		return fmt.Errorf("index vault audit event keys: %w", err)
	}
	if _, err := tx.ExecContext(ctx, itemUsageIndex); err != nil {
		return fmt.Errorf("index item usage: %w", err)
	}
	return nil
}

const itemUsageIndex = "CREATE INDEX IF NOT EXISTS pm_audit_item_usage_idx ON pm_audit_events(workspace_id,item_id,outcome,action)"
