package schedule

import (
	"context"
	"database/sql"
	_ "embed"
	"errors"
	"fmt"
	"strings"
	"sync"
)

// The schema we create is also the schema we check and the one the root
// manifest describes. Keep the SQL in one place.
//
//go:embed schema_history/v2.sql
var schemaSQL string

// scheduleTables are every table the schema owns, so an empty older database
// can be recognised and rebuilt.
var scheduleTables = []string{"schedule_jobs", "schedule_runs", "schedule_models"}

// countScheduleRowsTx counts the rows in every scheduler table that exists.
func countScheduleRowsTx(ctx context.Context, tx *sql.Tx) (int64, error) {
	var total int64
	for _, table := range scheduleTables {
		var exists int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = ?`, table).Scan(&exists); err != nil {
			return 0, fmt.Errorf("inspect scheduler table %s: %w", table, err)
		}
		if exists == 0 {
			continue
		}
		var rows int64
		if err := tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM "+table).Scan(&rows); err != nil {
			return 0, fmt.Errorf("count scheduler table %s: %w", table, err)
		}
		total += rows
	}
	return total, nil
}

type columnID struct{ table, name string }

// Only these columns were optional in older v2 databases. In particular, a
// nullable column like deadline_at may still be part of the original contract.
var addedColumns = []columnID{
	{"schedule_jobs", "start_mode"},
	{"schedule_jobs", "asked_by_kind"},
	{"schedule_jobs", "asked_by"},
	{"schedule_jobs", "limit_seconds"},
	{"schedule_jobs", "attempt_started_at"},
	{"schedule_jobs", "failure_kind"},
	{"schedule_jobs", "exit_code"},
	{"schedule_jobs", "peak_ram_bytes"},
	{"schedule_jobs", "peak_cpu_milli"},
	{"schedule_jobs", "peak_vram_bytes"},
	{"schedule_runs", "failure_kind"},
	{"schedule_runs", "peak_ram_bytes"},
	{"schedule_runs", "peak_cpu_milli"},
	{"schedule_runs", "peak_vram_bytes"},
}

type columnSpec struct {
	kind       string
	notNull    bool
	defaultSQL sql.NullString
	primaryKey int
	hidden     int
}

func (c columnSpec) additive() bool {
	return c.primaryKey == 0 && c.hidden == 0 &&
		(!c.notNull || c.defaultSQL.Valid && !strings.EqualFold(c.defaultSQL.String, "null"))
}

func (c columnSpec) declaration() string {
	decl := c.kind
	if c.notNull {
		decl += " NOT NULL"
	}
	if c.defaultSQL.Valid {
		decl += " DEFAULT " + c.defaultSQL.String
	}
	return decl
}

type columns map[columnID]columnSpec

type addition struct {
	columnID
	declaration string
}

// Ask SQLite to interpret the compiled DDL once. Named-column statements
// care about the type, nullability, key and default, never column order or
// the formatting of a CREATE TABLE modified by ALTER TABLE.
var compiledColumns = sync.OnceValues(func() (columns, error) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		return nil, err
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(schemaSQL); err != nil {
		return nil, err
	}
	return inspectColumns(context.Background(), db)
})

func inspectColumns(ctx context.Context, db interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}) (columns, error) {
	result := make(columns)
	for _, table := range scheduleTables {
		rows, err := db.QueryContext(ctx, `SELECT name, type, "notnull", dflt_value, pk, hidden FROM pragma_table_xinfo(?)`, table)
		if err != nil {
			return nil, fmt.Errorf("inspect scheduler table %s: %w", table, err)
		}
		for rows.Next() {
			var name string
			var c columnSpec
			if err := rows.Scan(&name, &c.kind, &c.notNull, &c.defaultSQL, &c.primaryKey, &c.hidden); err != nil {
				rows.Close()
				return nil, err
			}
			result[columnID{table, name}] = c
		}
		if err := errors.Join(rows.Err(), rows.Close()); err != nil {
			return nil, err
		}
	}
	return result, nil
}

// checkSchema returns only additions that keep earlier writers working. The
// reader can inspect the same queue without ever executing a schema change.
func checkSchema(ctx context.Context, tx *sql.Tx) ([]addition, error) {
	want, err := compiledColumns()
	if err != nil {
		return nil, err
	}
	got, err := inspectColumns(ctx, tx)
	if err != nil {
		return nil, err
	}
	// A trigger could turn a successful submission into a silent no-op. A
	// unique index or foreign key can reject a previously valid write.
	for _, table := range scheduleTables {
		var unsafe bool
		err := tx.QueryRowContext(ctx, `SELECT EXISTS (
			SELECT 1 FROM sqlite_schema WHERE type = 'trigger' AND tbl_name = ?1
			UNION ALL SELECT 1 FROM pragma_index_list(?1) WHERE "unique" AND origin <> 'pk'
			UNION ALL SELECT 1 FROM pragma_foreign_key_list(?1)
		)`, table).Scan(&unsafe)
		if err != nil {
			return nil, fmt.Errorf("inspect scheduler constraints on %s: %w", table, err)
		}
		if unsafe {
			return nil, fmt.Errorf("incompatible constraint or trigger on scheduler table %s", table)
		}
	}
	for id, c := range got {
		expected, known := want[id]
		if known && c != expected || !known && !c.additive() {
			return nil, fmt.Errorf("incompatible scheduler column %s.%s in schema v%d", id.table, id.name, SchemaVersion)
		}
	}
	var missing []addition
	for _, id := range addedColumns {
		spec, known := want[id]
		if !known || !spec.additive() {
			return nil, fmt.Errorf("invalid scheduler extension %s.%s in compiled schema", id.table, id.name)
		}
		if _, ok := got[id]; !ok {
			missing = append(missing, addition{id, spec.declaration()})
			got[id] = spec
		}
	}
	for id := range want {
		if _, ok := got[id]; !ok {
			return nil, fmt.Errorf("missing scheduler column %s.%s in schema v%d", id.table, id.name, SchemaVersion)
		}
	}
	return missing, nil
}

func schemaVersion(ctx context.Context, tx *sql.Tx) (int, error) {
	var version int
	if err := tx.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		return 0, fmt.Errorf("read scheduler schema version: %w", err)
	}
	return version, nil
}

func unsupportedVersion(version int) error {
	return fmt.Errorf("scheduler database schema version %d is unsupported (want %d); refusing to guess a migration", version, SchemaVersion)
}

func (s *Store) ensureSchema(ctx context.Context) error {
	return s.withRetryableTx(ctx, func(tx *sql.Tx) error {
		version, err := schemaVersion(ctx, tx)
		if err != nil {
			return err
		}
		switch version {
		case SchemaVersion:
			missing, err := checkSchema(ctx, tx)
			if err != nil {
				return err
			}
			for _, column := range missing {
				// Names and declarations come only from the compiled schema.
				if _, err := tx.ExecContext(ctx, "ALTER TABLE "+column.table+" ADD COLUMN "+column.name+" "+column.declaration); err != nil {
					return fmt.Errorf("add scheduler column %s.%s: %w", column.table, column.name, err)
				}
			}
			return nil
		case 1:
			// Only the known empty v1 can be rebuilt. Never guess at a
			// migration when this program is newer than the installed one.
			rows, err := countScheduleRowsTx(ctx, tx)
			if err != nil {
				return err
			}
			if rows > 0 {
				return fmt.Errorf("scheduler database %s is schema version %d with %d stored row(s) (want %d); refusing to rebuild a queue that holds work", s.dbPath, version, rows, SchemaVersion)
			}
			for _, table := range scheduleTables {
				if _, err := tx.ExecContext(ctx, "DROP TABLE IF EXISTS "+table); err != nil {
					return fmt.Errorf("drop empty scheduler table %s: %w", table, err)
				}
			}
		case 0:
			var existing bool
			if err := tx.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM sqlite_schema)").Scan(&existing); err != nil {
				return err
			}
			if existing {
				return fmt.Errorf("refusing to initialize an unversioned, nonempty scheduler database")
			}
		default:
			return unsupportedVersion(version)
		}
		if _, err := tx.ExecContext(ctx, schemaSQL); err != nil {
			return fmt.Errorf("create scheduler schema: %w", err)
		}
		if _, err := tx.ExecContext(ctx, fmt.Sprintf("PRAGMA user_version = %d", SchemaVersion)); err != nil {
			return fmt.Errorf("stamp scheduler schema version: %w", err)
		}
		return nil
	})
}
