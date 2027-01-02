package livechange

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"
)

const (
	stateTableName = "livechange_state"
	triggerPrefix  = "livechange_v1_"
)

var createStateTableSQL = `CREATE TABLE IF NOT EXISTS ` + quoteIdentifier(stateTableName) + ` (
	id INTEGER PRIMARY KEY CHECK (id = 1),
	generation TEXT NOT NULL CHECK (length(generation) > 0),
	revision INTEGER NOT NULL DEFAULT 0 CHECK (revision >= 0)
)`

// InstallSQLite creates or preserves the workspace's livechange state and
// installs change triggers on the selected domain tables. Call it after
// migrations on every process that can write the workspace.
//
// A nil tables slice selects every ordinary table in the main schema except
// SQLite internals, migration metadata (schema_migrations and its per-domain
// tables), and livechange's own internal table. A non-nil slice installs only
// the named tables, each of which must already exist as an ordinary table.
// Installation is idempotent: existing triggers owned by this package are
// replaced in the same transaction, while the store generation and revision
// stay unchanged.
func InstallSQLite(ctx context.Context, db *sql.DB, tables []string) error {
	if db == nil {
		return errors.New("livechange: nil database")
	}
	if err := ctx.Err(); err != nil {
		return err
	}

	generation, err := newGeneration()
	if err != nil {
		return err
	}

	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("livechange: begin install: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.ExecContext(ctx, createStateTableSQL); err != nil {
		return fmt.Errorf("livechange: create state table: %w", err)
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT OR IGNORE INTO `+quoteIdentifier(stateTableName)+` (id, generation, revision) VALUES (1, ?, 0)`,
		generation,
	); err != nil {
		return fmt.Errorf("livechange: initialize state: %w", err)
	}

	selected, err := resolveTables(ctx, tx, tables)
	if err != nil {
		return err
	}
	if err := dropOwnedTriggers(ctx, tx); err != nil {
		return err
	}
	for _, table := range selected {
		if err := createTriggers(ctx, tx, table); err != nil {
			return err
		}
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("livechange: commit install: %w", err)
	}
	return nil
}

// SQLiteCursor returns the current opaque dataset cursor for an initialized
// SQLite workspace. It only reads the livechange state row.
func SQLiteCursor(ctx context.Context, db *sql.DB) (string, error) {
	if db == nil {
		return "", errors.New("livechange: nil database")
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}

	var generation string
	var revision int64
	err := db.QueryRowContext(ctx,
		`SELECT generation, revision FROM `+quoteIdentifier(stateTableName)+` WHERE id = 1`,
	).Scan(&generation, &revision)
	if errors.Is(err, sql.ErrNoRows) {
		return "", errors.New("livechange: state is not installed")
	}
	if err != nil {
		return "", fmt.Errorf("livechange: read cursor: %w", err)
	}
	if generation == "" || revision < 0 {
		return "", errors.New("livechange: invalid state")
	}
	return encodeCursor(generation, revision), nil
}

func newGeneration() (string, error) {
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", fmt.Errorf("livechange: generate store incarnation: %w", err)
	}
	return hex.EncodeToString(raw[:]), nil
}

func resolveTables(ctx context.Context, tx *sql.Tx, tables []string) ([]string, error) {
	if tables == nil {
		rows, err := tx.QueryContext(ctx,
			`SELECT name FROM sqlite_master WHERE type = 'table' ORDER BY name`,
		)
		if err != nil {
			return nil, fmt.Errorf("livechange: list tables: %w", err)
		}
		defer rows.Close()

		var selected []string
		for rows.Next() {
			var name string
			if err := rows.Scan(&name); err != nil {
				return nil, fmt.Errorf("livechange: scan table: %w", err)
			}
			if isInternalTable(name) {
				continue
			}
			selected = append(selected, name)
		}
		if err := rows.Err(); err != nil {
			return nil, fmt.Errorf("livechange: list tables: %w", err)
		}
		return selected, nil
	}

	selected := make([]string, 0, len(tables))
	seen := make(map[string]struct{}, len(tables))
	for _, requested := range tables {
		if err := validateTableName(requested); err != nil {
			return nil, err
		}
		var actual string
		err := tx.QueryRowContext(ctx,
			`SELECT name FROM sqlite_master WHERE type = 'table' AND name = ? COLLATE NOCASE`,
			requested,
		).Scan(&actual)
		if errors.Is(err, sql.ErrNoRows) {
			return nil, fmt.Errorf("livechange: table %q does not exist", requested)
		}
		if err != nil {
			return nil, fmt.Errorf("livechange: resolve table %q: %w", requested, err)
		}
		if isInternalTable(actual) {
			return nil, fmt.Errorf("livechange: table %q is internal", actual)
		}
		key := strings.ToLower(actual)
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		selected = append(selected, actual)
	}
	return selected, nil
}

func validateTableName(name string) error {
	if name == "" {
		return errors.New("livechange: empty table name")
	}
	if !utf8.ValidString(name) {
		return fmt.Errorf("livechange: table name %q is not valid UTF-8", name)
	}
	if strings.IndexByte(name, 0) >= 0 {
		return fmt.Errorf("livechange: table name %q contains NUL", name)
	}
	if isInternalTable(name) {
		return fmt.Errorf("livechange: table %q is internal", name)
	}
	return nil
}

func isInternalTable(name string) bool {
	lower := strings.ToLower(name)
	return strings.HasPrefix(lower, "sqlite_") ||
		lower == "schema_migrations" ||
		strings.HasPrefix(lower, "schema_migrations_") ||
		lower == stateTableName
}

func quoteIdentifier(name string) string {
	return `"` + strings.ReplaceAll(name, `"`, `""`) + `"`
}

func dropOwnedTriggers(ctx context.Context, tx *sql.Tx) error {
	rows, err := tx.QueryContext(ctx,
		`SELECT name FROM sqlite_master WHERE type = 'trigger' AND name GLOB ?`,
		triggerPrefix+"*",
	)
	if err != nil {
		return fmt.Errorf("livechange: list triggers: %w", err)
	}
	var names []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			rows.Close()
			return fmt.Errorf("livechange: scan trigger: %w", err)
		}
		if strings.HasPrefix(name, triggerPrefix) {
			names = append(names, name)
		}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return fmt.Errorf("livechange: list triggers: %w", err)
	}
	if err := rows.Close(); err != nil {
		return fmt.Errorf("livechange: close trigger list: %w", err)
	}
	for _, name := range names {
		if _, err := tx.ExecContext(ctx, `DROP TRIGGER IF EXISTS `+quoteIdentifier(name)); err != nil {
			return fmt.Errorf("livechange: drop trigger %q: %w", name, err)
		}
	}
	return nil
}

func createTriggers(ctx context.Context, tx *sql.Tx, table string) error {
	digest := sha256.Sum256([]byte(strings.ToLower(table)))
	suffix := hex.EncodeToString(digest[:8])
	for _, operation := range []struct {
		name  string
		event string
	}{
		{name: "insert", event: "INSERT"},
		{name: "update", event: "UPDATE"},
		{name: "delete", event: "DELETE"},
	} {
		triggerName := triggerPrefix + operation.name + "_" + suffix
		statement := fmt.Sprintf(
			`CREATE TRIGGER %s AFTER %s ON %s BEGIN UPDATE %s SET revision = revision + 1 WHERE id = 1; END`,
			quoteIdentifier(triggerName),
			operation.event,
			quoteIdentifier(table),
			quoteIdentifier(stateTableName),
		)
		if _, err := tx.ExecContext(ctx, statement); err != nil {
			return fmt.Errorf("livechange: create %s trigger on %q: %w", operation.name, table, err)
		}
	}
	return nil
}
