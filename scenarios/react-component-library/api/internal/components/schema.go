package components

import (
	"context"
	"database/sql"
	"fmt"

	_ "embed"
)

//go:embed schema.sql
var schemaSQL string

// migrationDB is the narrow SQL surface needed by the components startup
// migration. Keeping the dependency structural lets startup use the primary
// database handle without binding this domain to a concrete pool type.
type migrationDB interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

// Schema returns the components domain's SQL contribution. Applied by
// database.EnsureSchemas via the modules.AllSchemas() registry.
// Forward-only declarative — re-runs are no-ops (CREATE TABLE IF NOT
// EXISTS). New columns land as ALTER TABLE … ADD COLUMN IF NOT EXISTS
// appended to schema.sql.
func Schema() string { return schemaSQL }

// EnsureMigrations applies the additive brownfield part of the presence
// change before indexes or readers refer to the new column. SQLite cannot
// express ADD COLUMN IF NOT EXISTS, so the catalog is inspected explicitly.
func EnsureMigrations(ctx context.Context, db migrationDB) error {
	var count int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM pragma_table_info('component_versions') WHERE name='presence'`).Scan(&count); err != nil {
		return fmt.Errorf("inspect component_versions presence: %w", err)
	}
	if count == 0 {
		if _, err := db.ExecContext(ctx, `ALTER TABLE component_versions ADD COLUMN presence TEXT NOT NULL DEFAULT 'materialized'`); err != nil {
			return fmt.Errorf("add component_versions presence: %w", err)
		}
	}
	if err := ensureColumn(ctx, db, "component_test_reports", "source_revision", "TEXT NOT NULL DEFAULT ''"); err != nil {
		return err
	}
	if err := ensureColumn(ctx, db, "component_test_reports", "accessibility_gz", "BLOB NOT NULL DEFAULT x''"); err != nil {
		return err
	}
	// Existing archive paths are rewritten once. Only manifest references on
	// saved reports become addressable, through the report owner's route.
	const old = `"Reference":"/embedded/browser-automation-studio/api/v1/ux-capture/bundles/`
	if _, err := db.ExecContext(ctx, `UPDATE component_test_reports
 SET results_json=replace(results_json, ?, '"Reference":"/api/v1/component-tests/artifacts/' || id || '/')
 WHERE instr(results_json,?)>0`, old, old); err != nil {
		return fmt.Errorf("migrate report artifact links: %w", err)
	}
	if _, err := db.ExecContext(ctx, `CREATE INDEX IF NOT EXISTS idx_component_versions_component_presence ON component_versions(component_id, presence)`); err != nil {
		return fmt.Errorf("index component_versions presence: %w", err)
	}
	return nil
}

func ensureColumn(ctx context.Context, db migrationDB, table, column, definition string) error {
	var count int
	query := fmt.Sprintf("SELECT COUNT(*) FROM pragma_table_info('%s') WHERE name=?", table)
	if err := db.QueryRowContext(ctx, query, column).Scan(&count); err != nil {
		return fmt.Errorf("inspect %s %s: %w", table, column, err)
	}
	if count == 0 {
		if _, err := db.ExecContext(ctx, fmt.Sprintf("ALTER TABLE %s ADD COLUMN %s %s", table, column, definition)); err != nil {
			return fmt.Errorf("add %s %s: %w", table, column, err)
		}
	}
	return nil
}
