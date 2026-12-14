//nolint:gofumpt // golangci-lint's bundled formatter disagrees with the pinned formatter.
package main

import (
	"context"
	"database/sql"
	"fmt"

	"secrets-manager-api/internal/secrets"
	"secrets-manager-api/internal/vault"

	"github.com/vrooli/api-core/database"
)

// ensurePostgresSchema applies the scenario-owned PostgreSQL schema through
// the same api-core seam used by the routed test-pool contract. This boot-time
// application makes schema availability deterministic for normal starts and
// isolated test pools.
func ensurePostgresSchema(ctx context.Context, db *database.RoutedDB) error {
	if db == nil {
		return fmt.Errorf("database is required for PostgreSQL schema initialization")
	}
	if err := database.EnsureSchemas(ctx, db.Primary(), database.SchemaProviderFunc(secrets.Schema)); err != nil {
		return err
	}
	if _, err := db.Primary().ExecContext(ctx, secrets.ResourceSecretMetadataMigration()); err != nil {
		return fmt.Errorf("apply resource secret metadata migration: %w", err)
	}
	if _, err := db.Primary().ExecContext(ctx, secrets.CredentialAuthorityStorageMigration()); err != nil {
		return fmt.Errorf("apply credential authority storage migration: %w", err)
	}
	if _, err := db.Primary().ExecContext(ctx, secrets.CampaignIDMigration()); err != nil {
		return fmt.Errorf("apply campaign ID migration: %w", err)
	}
	return initializeVaultStorage(ctx, db.Primary(), database.DriverPostgres)
}

// initializeVaultStorage commits the vault schema and its repairs together.
// SQLite also initializes the desktop metadata schema in this transaction.
func initializeVaultStorage(ctx context.Context, db interface {
	BeginTx(context.Context, *sql.TxOptions) (*sql.Tx, error)
}, driver string) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin %s vault schema initialization: %w", driver, err)
	}
	defer tx.Rollback()
	if driver == database.DriverSQLite {
		if _, err := tx.ExecContext(ctx, secrets.DesktopSchema()); err != nil {
			return fmt.Errorf("initialize desktop schema: %w", err)
		}
	}
	if _, err := tx.ExecContext(ctx, vault.Schema()); err != nil {
		return fmt.Errorf("initialize password-manager vault schema: %w", err)
	}
	return tx.Commit()
}
