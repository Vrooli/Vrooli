package capacity

import (
	"context"
	"database/sql"
	"fmt"
)

func (s *SQLiteStore) ensureSchema(ctx context.Context) error {
	current, err := readSchemaVersion(ctx, s.db)
	if err != nil {
		return fmt.Errorf("read capacity ledger schema version: %w", err)
	}
	if current > SchemaVersion {
		return fmt.Errorf("capacity ledger schema_version %d > expected %d: binary is older than database", current, SchemaVersion)
	}
	if current == SchemaVersion {
		// Opening the ledger is a read path. Reapplying the declarative schema on
		// every open made every `capacity list`, every companion poll and every
		// pre-flight question take a write transaction; under normal companion
		// traffic that contention surfaced as SQLITE_BUSY ("ledger unavailable")
		// and left the broker unable to upshift a degraded claim. Verify the
		// declared objects read-only and only write when one is actually missing,
		// so additive tables and indexes still reach an existing greenfield
		// ledger exactly once.
		complete, err := schemaObjectsPresent(ctx, s.db)
		if err != nil {
			return err
		}
		if complete {
			// Additive columns reach an existing ledger the same way.
			if complete, err = addedColumnsPresent(ctx, s.db); err != nil {
				return err
			}
		}
		if complete {
			return nil
		}
		if _, err := s.db.ExecContext(ctx, schemaSQL); err != nil {
			return fmt.Errorf("ensure capacity ledger schema: %w", err)
		}
		if err := ensureDiskJobPathSampleColumns(ctx, s.db); err != nil {
			return err
		}
		if err := ensureAddedColumns(ctx, s.db); err != nil {
			return err
		}
		return ensurePlacementQualificationColumns(ctx, s.db)
	}
	if current != 0 {
		return fmt.Errorf("capacity ledger schema_version %d -> %d requires greenfield rebuild or an operator-run temporary conversion script", current, SchemaVersion)
	}
	existing, err := capacitySchemaExists(ctx, s.db)
	if err != nil {
		return fmt.Errorf("inspect capacity ledger schema: %w", err)
	}
	if existing {
		return fmt.Errorf("capacity ledger schema is unstamped or incompatible with schema_version %d: requires greenfield rebuild or an operator-run temporary conversion script", SchemaVersion)
	}
	if _, err := s.db.ExecContext(ctx, schemaSQL); err != nil {
		return fmt.Errorf("apply capacity ledger schema: %w", err)
	}
	if err := ensureDiskJobPathSampleColumns(ctx, s.db); err != nil {
		return err
	}
	if err := ensureAddedColumns(ctx, s.db); err != nil {
		return err
	}
	if err := ensurePlacementQualificationColumns(ctx, s.db); err != nil {
		return err
	}
	if _, err := s.db.ExecContext(ctx, fmt.Sprintf(`PRAGMA user_version = %d`, SchemaVersion)); err != nil {
		return fmt.Errorf("stamp capacity ledger schema version: %w", err)
	}
	return nil
}

func ensurePlacementQualificationColumns(ctx context.Context, db *sql.DB) error {
	rows, err := db.QueryContext(ctx, `PRAGMA table_info(capacity_placement_qualifications)`)
	if err != nil {
		return fmt.Errorf("inspect placement qualification schema: %w", err)
	}
	defer rows.Close()
	hasGeneration := false
	for rows.Next() {
		var cid, notNull, primaryKey int
		var name, columnType string
		var defaultValue any
		if err := rows.Scan(&cid, &name, &columnType, &notNull, &defaultValue, &primaryKey); err != nil {
			return err
		}
		if name == "claim_generation" {
			hasGeneration = true
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if !hasGeneration {
		// Any receipts from the pre-generation development schema receive zero,
		// which fails planner identity matching and cannot be mistaken as current.
		if _, err := db.ExecContext(ctx, addPlacementGenerationSQL); err != nil {
			return fmt.Errorf("add placement receipt generation identity: %w", err)
		}
	}
	if _, err := db.ExecContext(ctx, placementGenerationIndexSQL); err != nil {
		return fmt.Errorf("ensure placement claim-generation index: %w", err)
	}
	return nil
}

// ensureDiskJobPathSampleColumns advances the table created by an earlier
// development build without rewriting or dropping sample history. Legacy rows
// receive a conservative one-byte marked-unknown reservation marker.
func ensureDiskJobPathSampleColumns(ctx context.Context, db *sql.DB) error {
	rows, err := db.QueryContext(ctx, `PRAGMA table_info(capacity_disk_job_path_samples)`)
	if err != nil {
		return fmt.Errorf("inspect disk path sample schema: %w", err)
	}
	columns := map[string]bool{}
	for rows.Next() {
		var cid, notnull, pk int
		var name, kind string
		var defaultValue any
		if err := rows.Scan(&cid, &name, &kind, &notnull, &defaultValue, &pk); err != nil {
			rows.Close()
			return err
		}
		columns[name] = true
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()
	if !columns["reserved_peak_bytes"] {
		if _, err := db.ExecContext(ctx, addReservedPeakSQL); err != nil {
			return fmt.Errorf("add disk path sample reserved peak: %w", err)
		}
	}
	if !columns["exceeded_reserved_peak"] {
		if _, err := db.ExecContext(ctx, addExceededPeakSQL); err != nil {
			return fmt.Errorf("add disk path sample overrun marker: %w", err)
		}
	}
	return nil
}

// addedColumns are the columns added to existing tables, in the order they
// are added. Older binaries on the same host name their columns explicitly,
// so these columns need no schema version bump.
var addedColumns = []struct{ table, name, add string }{
	{"capacity_claims", "holder_pid", addHolderPIDSQL},
	{"capacity_claims", "holder_start", addHolderStartSQL},
	{"capacity_claims", "holder_namespace", addHolderNamespaceSQL},
	{"capacity_claims", "deferred", addDeferredSQL},
	{"capacity_claims", "amount_changed_at", addAmountChangedAtSQL},
	{"capacity_usage", "firm_sum", addUsageFirmSumSQL},
}

func tableColumns(ctx context.Context, db *sql.DB, table string) (map[string]bool, error) {
	rows, err := db.QueryContext(ctx, `PRAGMA table_info(`+table+`)`)
	if err != nil {
		return nil, fmt.Errorf("inspect %s schema: %w", table, err)
	}
	defer rows.Close()
	columns := map[string]bool{}
	for rows.Next() {
		var cid, notNull, primaryKey int
		var name, columnType string
		var defaultValue any
		if err := rows.Scan(&cid, &name, &columnType, &notNull, &defaultValue, &primaryKey); err != nil {
			return nil, err
		}
		columns[name] = true
	}
	return columns, rows.Err()
}

// addedColumnsPresent is the read-only check that keeps a store open on a
// current ledger from taking the writer lock.
func addedColumnsPresent(ctx context.Context, db *sql.DB) (bool, error) {
	missing, err := missingAddedColumns(ctx, db)
	return len(missing) == 0, err
}

func missingAddedColumns(ctx context.Context, db *sql.DB) ([]int, error) {
	byTable := map[string]map[string]bool{}
	var missing []int
	for i, column := range addedColumns {
		columns, ok := byTable[column.table]
		if !ok {
			var err error
			if columns, err = tableColumns(ctx, db, column.table); err != nil {
				return nil, err
			}
			byTable[column.table] = columns
		}
		if !columns[column.name] {
			missing = append(missing, i)
		}
	}
	return missing, nil
}

// ensureAddedColumns adds the columns to a ledger created before them.
// Existing rows get the defaults. A concurrent opener may add a column first;
// that is success, not an error.
func ensureAddedColumns(ctx context.Context, db *sql.DB) error {
	missing, err := missingAddedColumns(ctx, db)
	if err != nil {
		return err
	}
	for _, i := range missing {
		column := addedColumns[i]
		if _, err := db.ExecContext(ctx, column.add); err != nil {
			after, inspectErr := tableColumns(ctx, db, column.table)
			if inspectErr == nil && after[column.name] {
				continue
			}
			return fmt.Errorf("add %s.%s: %w", column.table, column.name, err)
		}
	}
	return nil
}

// schemaObjectsPresent reports whether every declared table and index exists.
// It runs only reads, so a store open on a current ledger never contends for
// the writer lock.
func schemaObjectsPresent(ctx context.Context, db *sql.DB) (bool, error) {
	rows, err := db.QueryContext(ctx, `
SELECT name
FROM sqlite_master
WHERE type IN ('table', 'index')`)
	if err != nil {
		return false, fmt.Errorf("inspect capacity ledger schema objects: %w", err)
	}
	defer rows.Close()
	present := make(map[string]struct{}, len(schemaObjects))
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return false, err
		}
		present[name] = struct{}{}
	}
	if err := rows.Err(); err != nil {
		return false, err
	}
	for _, name := range schemaObjects {
		if _, ok := present[name]; !ok {
			return false, nil
		}
	}
	return true, nil
}

func readSchemaVersion(ctx context.Context, db *sql.DB) (int, error) {
	var v int
	if err := db.QueryRowContext(ctx, `PRAGMA user_version`).Scan(&v); err != nil {
		return 0, err
	}
	return v, nil
}

func capacitySchemaExists(ctx context.Context, db *sql.DB) (bool, error) {
	rows, err := db.QueryContext(ctx, `
SELECT name
FROM sqlite_master
WHERE type = 'table'
  AND name IN ('capacity_claims', 'capacity_policy')`)
	if err != nil {
		return false, err
	}
	defer rows.Close()
	return rows.Next(), rows.Err()
}
