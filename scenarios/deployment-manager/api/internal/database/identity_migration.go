package database

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"strings"
	"time"

	"deployment-manager/shared"
)

// IdentityMigration removes a legacy UNIQUE constraint after additive column
// reconciliation. Each domain supplies the exact old key and its current DDL.
type IdentityMigration struct {
	Table         string
	LegacyColumns []string
	Schema        string
	History       string
}

func (m IdentityMigration) Apply(ctx context.Context, db shared.RoutedDBTX) (result error) {
	// A single statement also works with a one-connection pool. Exclude partial
	// and expression indexes, whose NULL column names group_concat would skip.
	var legacy bool
	err := db.QueryRowContext(ctx, `SELECT EXISTS (
 SELECT 1 FROM pragma_index_list(?) AS idx
 JOIN pragma_index_info(idx.name) AS col
 WHERE idx."unique"=1 AND idx.partial=0
 GROUP BY idx.seq
 HAVING count(*)=count(col.name) AND count(*)=?
 AND group_concat(col.name ORDER BY col.seqno)=?
 )`, m.Table, len(m.LegacyColumns), strings.Join(m.LegacyColumns, ",")).Scan(&legacy)
	if err != nil {
		return fmt.Errorf("inspect %s identity indexes: %w", m.Table, err)
	}
	if !legacy {
		return nil
	}

	conn, err := db.Conn(ctx)
	if err != nil {
		return fmt.Errorf("open migration connection: %w", err)
	}
	defer conn.Close()
	var enabled bool
	if err := conn.QueryRowContext(ctx, "PRAGMA foreign_keys").Scan(&enabled); err != nil {
		return fmt.Errorf("read foreign key policy: %w", err)
	}
	if enabled {
		// DROP TABLE would otherwise cascade to dependent records. This setting
		// belongs to the connection and must change outside the transaction.
		if _, err := conn.ExecContext(ctx, "PRAGMA foreign_keys = OFF"); err != nil {
			return fmt.Errorf("disable foreign keys for migration: %w", err)
		}
		defer func() {
			cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
			defer cancel()
			if _, err := conn.ExecContext(cleanup, "PRAGMA foreign_keys = ON"); err != nil {
				// Never return a connection with weakened enforcement to the pool.
				_ = conn.Raw(func(any) error { return driver.ErrBadConn })
				result = errors.Join(result, fmt.Errorf("restore foreign keys after migration: %w", err))
			}
		}()
	}
	return m.rebuild(ctx, conn)
}

func (m IdentityMigration) rebuild(ctx context.Context, conn *sql.Conn) error {
	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin schema migration: %w", err)
	}
	defer tx.Rollback()

	// Reconciliation may have appended columns in a different order. Name
	// every source column on restore so an unknown field aborts the transaction
	// instead of silently losing history. Include generated columns as well.
	var fields string
	if err := tx.QueryRowContext(ctx, `SELECT group_concat('"' || replace(name,'"','""') || '"', ',' ORDER BY cid)
 FROM pragma_table_xinfo(?)`, m.Table).Scan(&fields); err != nil {
		return fmt.Errorf("read %s columns: %w", m.Table, err)
	}
	table := `main."` + strings.ReplaceAll(m.Table, `"`, `""`) + `"`
	steps := []struct{ label, statement string }{
		{"copy " + m.History, "CREATE TEMP TABLE identity_backup AS SELECT " + fields + " FROM " + table},
		{"replace legacy " + m.Table, "DROP TABLE " + table},
		{"create tables and indexes", m.Schema},
		{"restore " + m.History, "INSERT INTO " + table + " (" + fields + ") SELECT " + fields + " FROM temp.identity_backup"},
		{"remove temporary history", "DROP TABLE temp.identity_backup"},
	}
	for _, step := range steps {
		if _, err := tx.ExecContext(ctx, step.statement); err != nil {
			return fmt.Errorf("%s: %w", step.label, err)
		}
	}
	// A child table from another version may reference the entire legacy
	// unique key. Detect that mismatch while we can still roll back.
	var invalid bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS (
 SELECT 1 FROM pragma_foreign_key_check WHERE parent=?
 )`, m.Table).Scan(&invalid); err != nil {
		return fmt.Errorf("check foreign keys referencing %s: %w", m.Table, err)
	}
	if invalid {
		return fmt.Errorf("invalid foreign key referencing %s", m.Table)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit schema migration: %w", err)
	}
	return nil
}
