package restores

import (
	"context"
	"fmt"

	"github.com/vrooli/api-core/database"

	"data-backup-manager/internal/dbschema"
)

// addedColumns lists columns introduced on the restores table after it first
// shipped. SQLite has no "ADD COLUMN IF NOT EXISTS", so EnsureColumns
// introspects PRAGMA table_info and adds only the missing ones — keeping boot
// idempotent on both fresh and existing databases. New columns must also be
// present in schema.sql so a fresh CREATE TABLE includes them.
var addedColumns = []struct {
	name string
	ddl  string
}{
	{name: "updated_at", ddl: "ALTER TABLE restores ADD COLUMN updated_at TEXT NOT NULL DEFAULT ''"},
	{name: "cancel_requested_at", ddl: "ALTER TABLE restores ADD COLUMN cancel_requested_at TEXT NOT NULL DEFAULT ''"},
	{name: "cancel_reason", ddl: "ALTER TABLE restores ADD COLUMN cancel_reason TEXT NOT NULL DEFAULT ''"},
	{name: "started_at", ddl: "ALTER TABLE restores ADD COLUMN started_at TEXT NOT NULL DEFAULT ''"},
	{name: "bytes", ddl: "ALTER TABLE restores ADD COLUMN bytes INTEGER NOT NULL DEFAULT 0"},
	{name: "limit_seconds", ddl: "ALTER TABLE restores ADD COLUMN limit_seconds INTEGER NOT NULL DEFAULT 0"},
	{name: "cut_off", ddl: "ALTER TABLE restores ADD COLUMN cut_off TEXT NOT NULL DEFAULT ''"},
}

// EnsureColumns applies additive column migrations to an existing restores
// table. It is safe to call on every boot and on a freshly created table. Call
// it after EnsureSchemas has created the base table. This is what lets the
// async-restore heartbeat and cancellation intent columns land on a database
// that predates them without losing restore history.
func EnsureColumns(ctx context.Context, db database.SQLExecutor) error {
	existing, err := dbschema.TableColumns(ctx, db, "restores")
	if err != nil {
		return err
	}
	for _, col := range addedColumns {
		if _, ok := existing[col.name]; ok {
			continue
		}
		if _, err := db.ExecContext(ctx, col.ddl); err != nil {
			return fmt.Errorf("add restores column %q: %w", col.name, err)
		}
	}
	return nil
}
