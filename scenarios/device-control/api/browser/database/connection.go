package database

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/jmoiron/sqlx"
	"github.com/sirupsen/logrus"
	coredb "github.com/vrooli/api-core/database"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/config"

	_ "modernc.org/sqlite" // registers the pure-Go sqlite driver for database/sql
)

// DB binds the browser repositories to the application-owned routed connection.
type DB struct {
	*sqlx.DB
	// Request-scoped operations always select their pool through Routed.
	Routed *coredb.RoutedDB
	log    *logrus.Logger
}

// Bind reuses the scenario pool, including the active Test Genie lease.
func Bind(pool *coredb.RoutedDB, log *logrus.Logger) *DB {
	return &DB{DB: sqlx.NewDb(pool.Primary(), "sqlite"), Routed: pool, log: log}
}

func Initialize(pool *sql.DB) error {
	return (&DB{DB: sqlx.NewDb(pool, "sqlite"), log: logrus.New()}).EnsureSchemas()
}

// HealthCheck performs a health check on the database
func (db *DB) HealthCheck() error {
	ctx, cancel := context.WithTimeout(context.Background(), config.Load().Timeouts.DatabasePing)
	defer cancel()
	return db.PingContext(ctx)
}

// EnsureSchemas creates or updates the schema for this database pool. It is
// used for both the primary pool and each leased Test Genie pool before that
// pool is made available to request routing.
func (db *DB) EnsureSchemas() error {
	if err := config.Load().Validate(); err != nil {
		return fmt.Errorf("browser runtime settings: %w", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), config.Load().Timeouts.DatabaseMigration)
	defer cancel()

	providers := SchemaProviders()
	// Apply owner migrations before generic drift checks. The shared schema
	// registry deliberately cannot infer a foreign key on a populated table.
	if err := db.ensureSchemaCompatibility(ctx); err != nil {
		return err
	}

	if err := coredb.EnsureSchemas(ctx, db.DB, providers...); err != nil {
		return fmt.Errorf("initialize domain schema registry: %w", err)
	}

	return nil
}

func (db *DB) ensureSchemaCompatibility(ctx context.Context) error {
	if err := db.ensureWorkflowSchemaCompatibility(ctx); err != nil {
		return err
	}
	if err := db.ensureExecutionSchemaCompatibility(ctx); err != nil {
		return err
	}
	return nil
}

func (db *DB) ensureWorkflowSchemaCompatibility(ctx context.Context) error {
	hasWorkflows, err := db.tableExists(ctx, "workflows")
	if err != nil {
		return fmt.Errorf("check workflows table: %w", err)
	}
	if !hasWorkflows {
		return nil
	}

	hasFilePath, err := db.columnExists(ctx, "workflows", "file_path")
	if err != nil {
		return fmt.Errorf("check workflows.file_path column: %w", err)
	}
	if hasFilePath {
		return nil
	}

	if err := db.ensureColumnCompatibility(ctx, "workflows", "file_path", "TEXT"); err != nil {
		return fmt.Errorf("ensure workflows.file_path column: %w", err)
	}
	return nil
}

func (db *DB) ensureExecutionSchemaCompatibility(ctx context.Context) error {
	hasExecutions, err := db.tableExists(ctx, "executions")
	if err != nil {
		return fmt.Errorf("check executions table: %w", err)
	}
	if !hasExecutions {
		return nil
	}

	requiredColumns := map[string]string{
		"observed_steps":    "INTEGER",
		"failed_steps":      "INTEGER",
		"selector_attempts": "INTEGER",
		"failed_selectors":  "INTEGER",

		"error_message":    "TEXT",
		"result_path":      "TEXT",
		"resumed_from_id":  "TEXT",
		"adhoc_project_id": "TEXT REFERENCES projects(id) ON DELETE CASCADE",
	}
	for columnName, columnDef := range requiredColumns {
		if err := db.ensureColumnCompatibility(ctx, "executions", columnName, columnDef); err != nil {
			return fmt.Errorf("ensure executions.%s column: %w", columnName, err)
		}
	}
	return nil
}

func (db *DB) ensureColumnCompatibility(ctx context.Context, tableName, columnName, columnDefinition string) error {
	hasColumn, err := db.columnExists(ctx, tableName, columnName)
	if err != nil {
		return fmt.Errorf("check %s.%s column: %w", tableName, columnName, err)
	}
	if hasColumn {
		return nil
	}

	statement := fmt.Sprintf("ALTER TABLE %s ADD COLUMN %s %s", tableName, columnName, columnDefinition)
	if _, err := db.ExecContext(ctx, statement); err != nil {
		if db.log != nil {
			db.log.WithError(err).Warnf("Failed to add %s.%s compatibility column", tableName, columnName)
		}
		return fmt.Errorf("add %s.%s column: %w", tableName, columnName, err)
	}
	if db.log != nil {
		db.log.Warnf("Added missing %s.%s column for SQLite compatibility", tableName, columnName)
	}
	return nil
}

func (db *DB) tableExists(ctx context.Context, tableName string) (bool, error) {
	var count int
	if err := db.GetContext(ctx, &count, `SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name=?`, tableName); err != nil {
		return false, err
	}
	return count > 0, nil
}

func (db *DB) columnExists(ctx context.Context, tableName, columnName string) (bool, error) {
	var found bool
	err := db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM pragma_table_info(?) WHERE name = ?)`, tableName, columnName).Scan(&found)
	return found, err
}
