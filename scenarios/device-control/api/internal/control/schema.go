package control

import (
	"context"
	"database/sql"
	_ "embed"
	"fmt"

	"github.com/vrooli/api-core/database"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/auth"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/devicehistory"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/flows"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/navigationmemory"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/sessions"
)

//go:embed schema.sql
var schema string

// PrepareDatabase runs once when opening primary storage or installing a test
// pool. Reads and input on a live surface never create or alter tables.
func PrepareDatabase(ctx context.Context, db routedDB) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := database.EnsureSchemas(ctx, tx,
		database.SchemaProviderFunc(func() string { return schema }),
		database.SchemaProviderFunc(auth.Schema),
		database.SchemaProviderFunc(flows.Schema),
		database.SchemaProviderFunc(devicehistory.Schema),
		database.SchemaProviderFunc(navigationmemory.Schema),
	); err != nil {
		return fmt.Errorf("prepare native control storage: %w", err)
	}
	if err := migrateLeaseVerifiers(ctx, tx); err != nil {
		return fmt.Errorf("retire stored native lease tokens: %w", err)
	}
	if err := migrateTransportSelection(ctx, tx); err != nil {
		return fmt.Errorf("prepare transport selection: %w", err)
	}
	return tx.Commit()
}

// Older installations kept a second copy of the selected route. Preserve the
// explicit endpoint and the richer observed profile, including its timestamp.
// A failed copy or a uniqueness violation rolls the whole upgrade back.
func migrateTransportSelection(ctx context.Context, tx *sql.Tx) error {
	if _, err := tx.ExecContext(ctx, `CREATE UNIQUE INDEX IF NOT EXISTS device_control_selected_route ON device_control_transport_profiles(device_id) WHERE selected=1`); err != nil {
		return err
	}
	var exists bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM sqlite_schema WHERE type='table' AND name='device_control_transports')`).Scan(&exists); err != nil || !exists {
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO device_control_transport_profiles
  (device_id,serial,strategy_id,transport,endpoint,updated_at,selected)
  SELECT device_id,serial,strategy_id,transport,endpoint,updated_at,1 FROM device_control_transports WHERE true
  ON CONFLICT(device_id,strategy_id,transport) DO UPDATE SET
  serial=excluded.serial,endpoint=excluded.endpoint,selected=1`); err != nil {
		return err
	}
	var missing bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS(
 SELECT device_id,serial,strategy_id,transport,endpoint FROM device_control_transports
 EXCEPT SELECT device_id,serial,strategy_id,transport,endpoint FROM device_control_transport_profiles WHERE selected=1)`).Scan(&missing); err != nil {
		return err
	}
	if missing {
		return fmt.Errorf("selected device routes could not be preserved")
	}
	_, err := tx.ExecContext(ctx, `DROP TABLE device_control_transports`)
	return err
}

// Upgrade the small set of live capabilities, then retire plaintext storage.
// Completed sessions and empty tokens can never become valid again.
func migrateLeaseVerifiers(ctx context.Context, tx *sql.Tx) error {
	var legacy bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM pragma_table_info('device_control_sessions') WHERE name='lease_token')`).Scan(&legacy); err != nil || !legacy {
		return err
	}
	rows, err := tx.QueryContext(ctx, `SELECT id,lease_token FROM device_control_sessions WHERE state='held' AND lease_token<>'' AND julianday(expires_at)>julianday('now')`)
	if err != nil {
		return err
	}
	defer rows.Close()
	live := make(map[string]string)
	for rows.Next() {
		var id, token string
		if err := rows.Scan(&id, &token); err != nil {
			return err
		}
		live[id] = sessions.Digest(token)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for id, verifier := range live {
		if _, err := tx.ExecContext(ctx, `UPDATE device_control_sessions SET lease_digest=? WHERE id=?`, verifier, id); err != nil {
			return err
		}
	}
	_, err = tx.ExecContext(ctx, `ALTER TABLE device_control_sessions DROP COLUMN lease_token`)
	return err
}
