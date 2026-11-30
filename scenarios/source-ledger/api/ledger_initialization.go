package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"

	"source-ledger/internal/facets"
	"source-ledger/internal/forest"
	"source-ledger/internal/journal"
	"source-ledger/internal/modules"
	"source-ledger/internal/policy"

	"github.com/vrooli/api-core/database"
)

func initializeLedgerSchema(ctx context.Context, pool *sql.DB) error {
	for _, migration := range []struct {
		name  string
		apply func(context.Context, *sql.DB) error
	}{
		{"journal", journal.EnsureMigrations},
		{"forest", forest.EnsureMigrations},
		{"policy", policy.EnsureMigrations},
		{"facets", facets.EnsureMigrations},
	} {
		if err := migration.apply(ctx, pool); err != nil {
			return fmt.Errorf("%s schema migration: %w", migration.name, err)
		}
	}
	if err := database.EnsureSchemas(ctx, pool, modules.AllSchemas()...); err != nil {
		return fmt.Errorf("initialize ledger schemas: %w", err)
	}
	return journal.RecoverEnrichment(ctx, pool)
}

// configureLeasedLedger initializes a test pool before the routing service
// makes it available. It only touches that pool, including its ACL, scope
// registry, and facet vocabulary.
func configureLeasedLedger(db *database.RoutedDB, config policy.Config) {
	db.SetTestPoolInitializer(func(ctx context.Context, pool *sql.DB) error {
		if err := ensureDistinctLedgerFile(ctx, db.Primary(), pool); err != nil {
			return err
		}
		if err := initializeLedgerSchema(ctx, pool); err != nil {
			return err
		}
		repo := facets.NewSQLiteRepository(pool)
		if err := repo.Seed(ctx); err != nil {
			return fmt.Errorf("seed leased facet vocabulary: %w", err)
		}
		if err := repo.SeedExamples(ctx); err != nil {
			return fmt.Errorf("seed leased facet examples: %w", err)
		}
		return policy.NewRegistry(pool, config).Ensure(ctx, config)
	})
}

// Use SQLite's opened file rather than comparing DSN strings, which can
// differ when a URI, symlink, or hardlink addresses the same authority.
func ensureDistinctLedgerFile(ctx context.Context, primary, test *sql.DB) error {
	const mainFile = `SELECT file FROM pragma_database_list WHERE name='main'`
	var primaryPath, testPath string
	if err := primary.QueryRowContext(ctx, mainFile).Scan(&primaryPath); err != nil {
		return errors.New("cannot identify authoritative ledger file")
	}
	if err := test.QueryRowContext(ctx, mainFile).Scan(&testPath); err != nil {
		return errors.New("cannot identify leased ledger file")
	}
	if primaryPath == "" {
		return errors.New("test routing requires a file-backed authoritative ledger")
	}
	if testPath == "" {
		return nil
	}
	primaryInfo, err := os.Stat(primaryPath)
	if err != nil {
		return errors.New("cannot verify authoritative ledger file")
	}
	testInfo, err := os.Stat(testPath)
	if err != nil {
		return errors.New("cannot verify leased ledger file")
	}
	if os.SameFile(primaryInfo, testInfo) {
		return errors.New("leased database must differ from the authoritative ledger")
	}
	return nil
}
