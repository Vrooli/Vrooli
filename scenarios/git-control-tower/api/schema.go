package main

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"git-control-tower/internal/dbschema"
	"git-control-tower/internal/proposals"

	coredb "github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/storage"
)

func ensureAuditSchema(db *sql.DB) error {
	return ensureDatabaseSchema(db)
}

func ensureRepoSchema(db *sql.DB) error {
	if err := ensureDatabaseSchema(db); err != nil {
		return err
	}
	if db == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := ensurePrecommitHookColumns(ctx, db); err != nil {
		return err
	}
	if err := ensureCommitCheckIdentityColumns(ctx, db); err != nil {
		return err
	}
	if err := ensureSourceMirrorTargetColumns(ctx, db); err != nil {
		return err
	}
	return ensureSourceMirrorOrderingColumn(ctx, db)
}

func ensureSourceMirrorOrderingColumn(ctx context.Context, db *sql.DB) error {
	cols, err := tableColumns(ctx, db, "git_source_mirror_operations")
	if err != nil {
		return err
	}
	if !cols["created_at_ns"] {
		if _, err := db.ExecContext(ctx, "ALTER TABLE git_source_mirror_operations ADD COLUMN created_at_ns INTEGER NOT NULL DEFAULT 0"); err != nil {
			return fmt.Errorf("add source mirror creation order: %w", err)
		}
	}
	rows, err := db.QueryContext(ctx, "SELECT operation_id, created_at FROM git_source_mirror_operations WHERE created_at_ns = 0")
	if err != nil {
		return err
	}
	type legacyTime struct{ id, createdAt string }
	var pending []legacyTime
	for rows.Next() {
		var item legacyTime
		if err := rows.Scan(&item.id, &item.createdAt); err != nil {
			_ = rows.Close()
			return err
		}
		pending = append(pending, item)
	}
	if err := rows.Close(); err != nil {
		return err
	}
	for _, item := range pending {
		createdAt, err := time.Parse(time.RFC3339Nano, item.createdAt)
		if err != nil {
			return fmt.Errorf("parse source mirror creation time for %s: %w", item.id, err)
		}
		if _, err := db.ExecContext(ctx, "UPDATE git_source_mirror_operations SET created_at_ns = ? WHERE operation_id = ? AND created_at_ns = 0", createdAt.UnixNano(), item.id); err != nil {
			return fmt.Errorf("backfill source mirror creation order for %s: %w", item.id, err)
		}
	}
	_, err = db.ExecContext(ctx, "CREATE INDEX IF NOT EXISTS idx_source_mirror_distribution_created ON git_source_mirror_operations(distribution_id, created_at_ns DESC, operation_id DESC)")
	return err
}

func ensureSourceMirrorTargetColumns(ctx context.Context, db *sql.DB) error {
	cols, err := tableColumns(ctx, db, "git_source_mirror_operations")
	if err != nil {
		return err
	}
	for _, addition := range []struct{ name, ddl string }{
		{"source_target_kind", "ALTER TABLE git_source_mirror_operations ADD COLUMN source_target_kind TEXT NOT NULL DEFAULT ''"},
		{"source_target_id", "ALTER TABLE git_source_mirror_operations ADD COLUMN source_target_id TEXT NOT NULL DEFAULT ''"},
	} {
		if cols[addition.name] {
			continue
		}
		if _, err := db.ExecContext(ctx, addition.ddl); err != nil {
			return fmt.Errorf("add source mirror column %s: %w", addition.name, err)
		}
	}
	return nil
}

func ensureCommitCheckIdentityColumns(ctx context.Context, db *sql.DB) error {
	cols, err := tableColumns(ctx, db, "git_commit_check_runs")
	if err != nil {
		return err
	}
	for _, addition := range []struct{ name, ddl string }{
		{"check_job_id", "ALTER TABLE git_commit_check_runs ADD COLUMN check_job_id TEXT"},
		{"candidate_digest", "ALTER TABLE git_commit_check_runs ADD COLUMN candidate_digest TEXT"},
		{"config_digest", "ALTER TABLE git_commit_check_runs ADD COLUMN config_digest TEXT"},
	} {
		if cols[addition.name] {
			continue
		}
		if _, err := db.ExecContext(ctx, addition.ddl); err != nil {
			return fmt.Errorf("add column %s: %w", addition.name, err)
		}
	}
	return nil
}

func ensureDatabaseSchema(db *sql.DB) error {
	if db == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := coredb.EnsureSchemas(ctx, db, coredb.SchemaProviderFunc(dbschema.Schema), coredb.SchemaProviderFunc(proposals.Schema)); err != nil {
		return fmt.Errorf("apply schema: %w", err)
	}
	return nil
}

func ensurePrecommitHookColumns(ctx context.Context, db *sql.DB) error {
	cols, err := tableColumns(ctx, db, "git_repo_precommit")
	if err != nil {
		return err
	}
	additions := []struct {
		name string
		ddl  string
	}{
		{"hook_install_status", "ALTER TABLE git_repo_precommit ADD COLUMN hook_install_status TEXT"},
		{"hook_install_reason", "ALTER TABLE git_repo_precommit ADD COLUMN hook_install_reason TEXT"},
		{"hook_existing_kind", "ALTER TABLE git_repo_precommit ADD COLUMN hook_existing_kind TEXT"},
		{"hook_installed_at", "ALTER TABLE git_repo_precommit ADD COLUMN hook_installed_at TEXT"},
		{"declared_inputs_json", "ALTER TABLE git_repo_precommit ADD COLUMN declared_inputs_json TEXT NOT NULL DEFAULT '[]'"},
	}
	for _, addition := range additions {
		if cols[addition.name] {
			continue
		}
		if _, err := db.ExecContext(ctx, addition.ddl); err != nil {
			return fmt.Errorf("add column %s: %w", addition.name, err)
		}
	}
	return nil
}

func tableColumns(ctx context.Context, db *sql.DB, table string) (map[string]bool, error) {
	rows, err := db.QueryContext(ctx, fmt.Sprintf("PRAGMA table_info(%s)", table))
	if err != nil {
		return nil, fmt.Errorf("inspect table %s: %w", table, err)
	}
	defer rows.Close()
	cols := map[string]bool{}
	for rows.Next() {
		var (
			cid     int
			name    string
			ctype   string
			notnull int
			dflt    sql.NullString
			pk      int
		)
		if err := rows.Scan(&cid, &name, &ctype, &notnull, &dflt, &pk); err != nil {
			return nil, fmt.Errorf("scan table_info(%s): %w", table, err)
		}
		cols[name] = true
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate table_info(%s): %w", table, err)
	}
	return cols, nil
}

// sqliteDSN returns the DSN for git-control-tower's own database.
//
// The tuning deviates from the fleet default in two typed ways, both suited to
// a repository index that is read far more than it is written: a 4 KiB page
// size, and a 256 MiB memory map so reads bypass the page cache.
func sqliteDSN() (string, error) {
	return storage.SQLiteDSN(storage.SQLiteConfig{
		Scenario: "git-control-tower",
		Tuning: storage.SQLiteTuning{
			PageSizeBytes: 4096,
			MMapSizeBytes: 268435456,
		},
	})
}
