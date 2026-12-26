package vault

import (
	"context"
	_ "embed"

	"github.com/vrooli/api-core/database"
)

//go:embed schema.sql
var schemaSQL string

// Schema returns the schema owned by the password-manager vault domain.
func Schema() string { return schemaSQL }

// EnsureSchema installs the schema owned by the vault domain.
func EnsureSchema(ctx context.Context, db *database.RoutedDB, _ string) error {
	_, err := db.ExecContext(ctx, schemaSQL)
	return err
}
