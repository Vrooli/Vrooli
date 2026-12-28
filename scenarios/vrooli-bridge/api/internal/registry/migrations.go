package registry

import (
	"context"
	"database/sql"
	"fmt"
)

// Migrate brings an older table up to date without altering identity or grants.
// Existing nodes stay without a pairing correlation, so none is ever adopted.
func Migrate(ctx context.Context, db SQLExecutor) error {
	var one int
	err := db.QueryRowContext(ctx, "SELECT 1 FROM sqlite_master WHERE type='table' AND name='nodes'").Scan(&one)
	if err == sql.ErrNoRows {
		return nil
	}
	if err != nil {
		return err
	}
	rows, err := db.QueryContext(ctx, "PRAGMA table_info(nodes)")
	if err != nil {
		return err
	}
	defer rows.Close()
	columns := map[string]bool{}
	for rows.Next() {
		var cid, notNull, pk int
		var name, typ string
		var dflt any
		if err := rows.Scan(&cid, &name, &typ, &notNull, &dflt, &pk); err != nil {
			return err
		}
		columns[name] = true
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if !columns["kind"] {
		if _, err = db.ExecContext(ctx, "ALTER TABLE nodes ADD COLUMN kind TEXT NOT NULL DEFAULT 'agent'"); err != nil {
			return fmt.Errorf("add nodes.kind: %w", err)
		}
	}
	for _, column := range []string{"deployment_tier", "pairing_correlation_id", "machine_arch", "binary_arch", "capability_inventory", "capability_probed_at", "configuration_op_id", "configuration_state", "configuration_at", "configuration_unmet"} {
		if columns[column] {
			continue
		}
		defaultValue := "''"
		if column == "capability_inventory" {
			defaultValue = "'[]'"
		}
		if column == "configuration_unmet" {
			defaultValue = "'[]'"
		}
		if _, err = db.ExecContext(ctx, fmt.Sprintf("ALTER TABLE nodes ADD COLUMN %s TEXT NOT NULL DEFAULT %s", column, defaultValue)); err != nil {
			return fmt.Errorf("add nodes.%s: %w", column, err)
		}
	}
	if !columns["enrollment_generation"] {
		if _, err = db.ExecContext(ctx, "ALTER TABLE nodes ADD COLUMN enrollment_generation INTEGER NOT NULL DEFAULT 0"); err != nil {
			return fmt.Errorf("add nodes.enrollment_generation: %w", err)
		}
	}
	if !columns["owner_revision"] {
		if _, err = db.ExecContext(ctx, "ALTER TABLE nodes ADD COLUMN owner_revision INTEGER NOT NULL DEFAULT 1"); err != nil {
			return fmt.Errorf("add nodes.owner_revision: %w", err)
		}
	}
	if !columns["limited_at"] {
		if _, err = db.ExecContext(ctx, "ALTER TABLE nodes ADD COLUMN limited_at TEXT NOT NULL DEFAULT ''"); err != nil {
			return fmt.Errorf("add nodes.limited_at: %w", err)
		}
	}
	// Legacy scopes are authoritative, including an empty list. Record when
	// Bridge first observed the limit. Retrying after the ALTER is safe even
	// if the previous process stopped before this backfill.
	if _, err = db.ExecContext(ctx, `UPDATE nodes SET limited_at = strftime('%Y-%m-%dT%H:%M:%fZ','now')
		WHERE kind IN ('agent', '') AND revoked_at = '' AND limited_at = ''
		AND NOT EXISTS (
			SELECT 1 FROM json_each(CASE WHEN json_valid(nodes.scopes) THEN nodes.scopes ELSE '[]' END)
			WHERE value = '*'
		)`); err != nil {
		return fmt.Errorf("record existing node limits: %w", err)
	}
	return nil
}
