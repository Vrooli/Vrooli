package releases

import (
	"context"
	"database/sql"
	_ "embed"
	"fmt"
	"time"

	"deployment-manager/shared"
)

//go:embed schema.sql
var schemaSQL string

func Schema() string { return schemaSQL }

//go:embed indexes.sql
var indexesSQL string

// IndexesSchema returns indexes that depend on columns added to an existing
// release ledger. Call it after database.EnsureSchemas has reconciled additive
// column drift; applying these statements inside the declarative schema would
// make a legacy database fail before reconciliation can run.
func IndexesSchema() string { return indexesSQL }

// MigrateLegacyReleaseConstraints removes the pre-identity uniqueness rule
// that treated one source commit as one release. A rebuilt candidate can
// legitimately reuse that commit while carrying different signed bytes. The
// migration preserves every release row and leaves dependent tables pointing
// at the recreated releases table.
func MigrateLegacyReleaseConstraints(ctx context.Context, db shared.RoutedDBTX) error {
	// Inspect the index and its ordered columns in a single statement.
	// An open index_list cursor would monopolize a single-connection pool.
	var legacy bool
	err := db.QueryRowContext(ctx, `SELECT EXISTS (
 SELECT 1 FROM pragma_index_list('releases') AS idx
 JOIN pragma_index_info(idx.name) AS col
 WHERE idx."unique"=1 AND idx.partial=0
 GROUP BY idx.seq
 HAVING count(*)=3
 AND max(col.seqno=0 AND col.name='profile_id')
 AND max(col.seqno=1 AND col.name='git_commit_hash')
 AND max(col.seqno=2 AND col.name='channel')
 )`).Scan(&legacy)
	if err != nil {
		return fmt.Errorf("inspect release identity indexes: %w", err)
	}
	if !legacy {
		return nil
	}

	conn, err := db.Conn(ctx)
	if err != nil {
		return fmt.Errorf("open release schema migration connection: %w", err)
	}
	defer conn.Close()
	var enabled bool
	if err := conn.QueryRowContext(ctx, "PRAGMA foreign_keys").Scan(&enabled); err != nil {
		return fmt.Errorf("read release foreign key policy: %w", err)
	}
	if !enabled {
		return rebuildReleases(ctx, conn)
	}
	if _, err := conn.ExecContext(ctx, `PRAGMA foreign_keys = OFF`); err != nil {
		return fmt.Errorf("disable foreign keys for release schema migration: %w", err)
	}
	foreignKeysRestored := false
	defer func() {
		if !foreignKeysRestored {
			cleanupCtx, cleanupCancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
			defer cleanupCancel()
			_, _ = conn.ExecContext(cleanupCtx, `PRAGMA foreign_keys = ON`)
		}
	}()

	if err := rebuildReleases(ctx, conn); err != nil {
		return err
	}
	if _, err := conn.ExecContext(ctx, `PRAGMA foreign_keys = ON`); err != nil {
		return fmt.Errorf("restore foreign keys after release schema migration: %w", err)
	}
	foreignKeysRestored = true
	return nil
}

func rebuildReleases(ctx context.Context, conn *sql.Conn) error {
	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin release schema migration: %w", err)
	}

	defer tx.Rollback()
	// Reconciliation may have appended columns in a different order. Name
	// every source column on restore so an unknown field aborts the transaction
	// instead of silently losing history. Reapply the canonical domain schema
	// here because dropping releases also dropped its lookup indexes.
	var fields string
	if err := tx.QueryRowContext(ctx, `SELECT group_concat('"' || replace(name,'"','""') || '"', ',')
 FROM (SELECT name FROM pragma_table_info('releases') ORDER BY cid)`).Scan(&fields); err != nil {
		return fmt.Errorf("read release columns: %w", err)
	}
	const backup = "releases_legacy_identity_migration"
	steps := []struct{ label, statement string }{
		{"copy release history", "CREATE TEMP TABLE " + backup + " AS SELECT " + fields + " FROM releases"},
		{"replace legacy releases", "DROP TABLE releases"},
		{"create release tables and indexes", Schema()},
		{"restore release history", "INSERT INTO releases (" + fields + ") SELECT " + fields + " FROM temp." + backup},
		{"remove temporary release history", "DROP TABLE temp." + backup},
	}
	for _, step := range steps {
		if _, err := tx.ExecContext(ctx, step.statement); err != nil {
			return fmt.Errorf("%s: %w", step.label, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit release schema migration: %w", err)
	}
	return nil
}
