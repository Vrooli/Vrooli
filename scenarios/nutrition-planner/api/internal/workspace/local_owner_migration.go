package workspace

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	apidb "github.com/vrooli/api-core/database"
)

const localOwnerMigration = "non-demo-workspaces-to-local-owner-v1"

// MigrateLegacyOwners consolidates predecessor account-owned workspaces into
// the single local owner while preserving workspace IDs and all domain rows.
// The demo workspace is deliberately left under its existing owner. Workspace
// idempotency records move with their workspace so retries keep working.
func MigrateLegacyOwners(ctx context.Context, db apidb.SQLTxExecutor) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin local workspace ownership migration: %w", err)
	}
	defer tx.Rollback()

	var applied int
	err = tx.QueryRowContext(ctx, `SELECT 1 FROM workspace_migrations WHERE name=?`, localOwnerMigration).Scan(&applied)
	if err == nil {
		return tx.Commit()
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("check local workspace ownership migration: %w", err)
	}

	var key, workspaceIDs string
	err = tx.QueryRowContext(ctx, `
		SELECT i.idempotency_key, GROUP_CONCAT(i.workspace_id)
		FROM workspace_idempotency i
		JOIN workspaces w ON w.id=i.workspace_id
		WHERE w.id <> ?
		GROUP BY i.idempotency_key
		HAVING COUNT(DISTINCT i.workspace_id) > 1
		ORDER BY i.idempotency_key
		LIMIT 1`, "nooch-demo").Scan(&key, &workspaceIDs)
	if err == nil {
		return fmt.Errorf("cannot consolidate local workspace ownership: idempotency key %q is shared by non-demo workspaces %s; resolve the duplicate workspace_idempotency entries before restarting", key, workspaceIDs)
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("check workspace idempotency collisions: %w", err)
	}

	if _, err := tx.ExecContext(ctx, `UPDATE workspace_idempotency
		SET owner_subject=?
		WHERE workspace_id IN (SELECT id FROM workspaces WHERE id <> ?) AND owner_subject <> ?`,
		LocalOwnerSubject, "nooch-demo", LocalOwnerSubject); err != nil {
		return fmt.Errorf("move local workspace idempotency records: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `UPDATE workspaces
		SET owner_subject=?
		WHERE id <> ? AND owner_subject <> ?`,
		LocalOwnerSubject, "nooch-demo", LocalOwnerSubject); err != nil {
		return fmt.Errorf("move legacy workspaces to the local owner: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO workspace_migrations(name,applied_at) VALUES(?,?)`,
		localOwnerMigration, time.Now().UTC().Format(time.RFC3339Nano)); err != nil {
		return fmt.Errorf("record local workspace ownership migration: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit local workspace ownership migration: %w", err)
	}
	return nil
}
