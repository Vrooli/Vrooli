package sqlitemaintenance

import (
	"context"
	"fmt"
)

const incrementalMode = 2

// Initialize configures a fresh writer for incremental reclamation before
// schema creation. Existing files keep their current mode; converting one is
// an owner-controlled maintenance operation. Call before admitting queries
// that can create tables.
func Initialize(ctx context.Context, db Handle) error {
	conn, err := db.Conn(ctx)
	if err != nil {
		return fmt.Errorf("open SQLite initialization connection: %w", err)
	}
	defer conn.Close()

	var mode, pages int
	if err := conn.QueryRowContext(ctx, "PRAGMA auto_vacuum").Scan(&mode); err != nil {
		return fmt.Errorf("read SQLite auto-vacuum mode: %w", err)
	}
	if mode != 0 {
		return nil
	}
	if err := conn.QueryRowContext(ctx, "PRAGMA page_count").Scan(&pages); err != nil {
		return fmt.Errorf("read SQLite page count: %w", err)
	}
	if pages > 1 {
		return nil
	}
	var hasSchema bool
	if err := conn.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM sqlite_schema)").Scan(&hasSchema); err != nil {
		return fmt.Errorf("inspect SQLite schema before initialization: %w", err)
	}
	if hasSchema {
		return nil
	}
	if _, err := conn.ExecContext(ctx, "PRAGMA auto_vacuum = INCREMENTAL"); err != nil {
		return fmt.Errorf("initialize SQLite incremental vacuum: %w", err)
	}
	if err := conn.QueryRowContext(ctx, "PRAGMA auto_vacuum").Scan(&mode); err != nil {
		return fmt.Errorf("verify SQLite auto-vacuum mode: %w", err)
	}
	if mode == incrementalMode {
		return nil
	}
	// Opening in WAL mode can write page one before any schema exists.
	// Apply the setting to that empty header without touching existing data.
	if _, err := conn.ExecContext(ctx, "VACUUM"); err != nil {
		return fmt.Errorf("initialize empty SQLite file: %w", err)
	}
	if err := conn.QueryRowContext(ctx, "PRAGMA auto_vacuum").Scan(&mode); err != nil {
		return fmt.Errorf("verify SQLite auto-vacuum after initialization: %w", err)
	}
	if mode != incrementalMode {
		return fmt.Errorf("verify SQLite auto-vacuum mode: got %d, want %d", mode, incrementalMode)
	}
	return nil
}
