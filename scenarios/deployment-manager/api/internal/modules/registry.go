package modules

import (
	"context"
	"database/sql"
	"fmt"

	"deployment-manager/internal/business"
	internaldatabase "deployment-manager/internal/database"
	internaldeployments "deployment-manager/internal/deployments"
	internalevidence "deployment-manager/internal/evidence"
	"deployment-manager/internal/listing"
	"deployment-manager/internal/office"
	internalprofiles "deployment-manager/internal/profiles"
	internalreadiness "deployment-manager/internal/readiness"
	internalreleasedecision "deployment-manager/internal/releasedecision"
	internalreleases "deployment-manager/internal/releases"
	"deployment-manager/internal/shopper"
	"deployment-manager/internal/shops"
	"deployment-manager/internal/storepackage"

	coredb "github.com/vrooli/api-core/database"
)

// AllSchemas is the single boot-time schema registry. Empty system SQL is kept
// in the registry to make cross-domain ownership explicit.
func AllSchemas() []coredb.SchemaProvider {
	return []coredb.SchemaProvider{
		coredb.SchemaProviderFunc(internaldatabase.Schema),
		coredb.SchemaProviderFunc(shopper.Schema),
		coredb.SchemaProviderFunc(business.Schema),
		coredb.SchemaProviderFunc(shops.Schema),
		coredb.SchemaProviderFunc(storepackage.Schema),
		coredb.SchemaProviderFunc(listing.Schema),
		coredb.SchemaProviderFunc(office.Schema),
		coredb.SchemaProviderFunc(internalprofiles.Schema),
		coredb.SchemaProviderFunc(internaldeployments.Schema),
		coredb.SchemaProviderFunc(internalreleases.Schema),
		coredb.SchemaProviderFunc(internalevidence.Schema),
		coredb.SchemaProviderFunc(internalreadiness.Schema),
		coredb.SchemaProviderFunc(internalreleasedecision.Schema),
	}
}

// Initialize applies the full boot sequence to one physical database. Release
// indexes depend on both additive columns and the legacy identity migration.
func Initialize(ctx context.Context, db *sql.DB) error {
	if err := coredb.EnsureSchemas(ctx, db, AllSchemas()...); err != nil {
		return fmt.Errorf("ensure database schemas: %w", err)
	}
	if err := internaldeployments.MigrateLegacyTargetConstraints(ctx, db); err != nil {
		return fmt.Errorf("migrate target and approval identities: %w", err)
	}
	if err := internalreadiness.MigrateLegacyReviewConstraints(ctx, db); err != nil {
		return fmt.Errorf("migrate review identity constraints: %w", err)
	}
	if err := internalreleases.MigrateLegacyReleaseConstraints(ctx, db); err != nil {
		return fmt.Errorf("migrate release identity constraints: %w", err)
	}
	if err := coredb.ApplySchemas(ctx, db, coredb.SchemaProviderFunc(internalreleases.IndexesSchema)); err != nil {
		return fmt.Errorf("ensure release indexes: %w", err)
	}
	return nil
}
