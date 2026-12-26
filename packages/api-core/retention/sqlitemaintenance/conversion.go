package sqlitemaintenance

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"time"

	"github.com/vrooli/api-core/retention"
)

func rewrite(ctx context.Context, conn *sql.Conn, opts Options, result *Result) (discardConnection bool, err error) {
	// Check the current image after checkpointing: its WAL might now be
	// empty and other connections might have committed since measurement.
	st, err := measure(ctx, conn)
	if err != nil {
		return false, err
	}
	if st.AutoVacuum != "none" {
		return false, nil
	}
	if err := checkSpace(ctx, conn, st, opts); err != nil {
		result.Deferred = err.Error()
		return false, err
	}

	// The normal database profile sets temp_store=MEMORY. Make the large
	// temporary VACUUM image use the filesystem that we just checked.
	var hasTempObjects, forceMemory int
	err = conn.QueryRowContext(ctx, `
		SELECT EXISTS(SELECT 1 FROM sqlite_temp_schema), sqlite_compileoption_used('TEMP_STORE=3')
	`).Scan(&hasTempObjects, &forceMemory)
	if err != nil {
		return false, fmt.Errorf("inspect SQLite temporary storage: %w", err)
	}
	if hasTempObjects != 0 {
		// Switching temp_store deletes temporary objects on this connection.
		result.Deferred = "SQLite conversion requires a connection without temporary schema objects"
		return false, nil
	}
	if forceMemory != 0 {
		result.Deferred = "SQLite conversion requires a build with disk-backed temporary storage"
		return false, nil
	}
	var tempStore int
	if err := conn.QueryRowContext(ctx, "PRAGMA temp_store").Scan(&tempStore); err != nil {
		return false, fmt.Errorf("read temp_store: %w", err)
	}
	if tempStore != 1 {
		defer func() { err = errors.Join(err, restorePragma(ctx, conn, "temp_store", tempStore)) }()
		if _, err := conn.ExecContext(ctx, "PRAGMA temp_store = FILE"); err != nil {
			return false, fmt.Errorf("use disk-backed SQLite temporary storage: %w", err)
		}
	}

	if err := retention.EnsureIncrementalAutoVacuum(ctx, conn, opts.Logger); err != nil {
		return true, err
	}
	result.Converted = true
	return false, nil
}

func restorePragma(ctx context.Context, conn *sql.Conn, name string, value int) error {
	cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Second)
	defer cancel()
	_, err := conn.ExecContext(cleanup, fmt.Sprintf("PRAGMA %s = %d", name, value))
	if err == nil || errors.Is(err, sql.ErrConnDone) {
		return nil
	}
	discard(conn)
	return fmt.Errorf("restore SQLite %s: %w", name, err)
}

func discard(conn *sql.Conn) {
	_ = conn.Raw(func(any) error { return driver.ErrBadConn })
}
