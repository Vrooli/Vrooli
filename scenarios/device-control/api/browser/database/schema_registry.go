package database

import (
	"context"
	"database/sql"
	"fmt"

	coredb "github.com/vrooli/api-core/database"
	coreSchema "github.com/vrooli/vrooli/scenarios/device-control/api/browser/internal/core"
	lifecycleSchema "github.com/vrooli/vrooli/scenarios/device-control/api/browser/internal/lifecycle"
	recordingSchema "github.com/vrooli/vrooli/scenarios/device-control/api/browser/internal/recording"
)

type schemaExecutor interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}

// SchemaProviders returns embedded SQL in dependency order. Browser
// startup, leased pools and packaged binaries have no repository dependency.
func SchemaProviders() []coredb.SchemaProvider {
	return []coredb.SchemaProvider{
		coredb.SchemaProviderFunc(coreSchema.Schema),
		coredb.SchemaProviderFunc(recordingSchema.Schema),
		coredb.SchemaProviderFunc(lifecycleSchema.Schema),
	}
}

// ApplySchemaRegistry initializes every domain schema in dependency order.
// It is shared by production startup and focused repository tests so they
// cannot drift to a private, incomplete schema setup.
func ApplySchemaRegistry(ctx context.Context, executor schemaExecutor) error {
	for i, provider := range SchemaProviders() {
		if _, err := executor.ExecContext(ctx, provider.Schema()); err != nil {
			return fmt.Errorf("initialize browser schema %d: %w", i, err)
		}
	}
	return nil
}
