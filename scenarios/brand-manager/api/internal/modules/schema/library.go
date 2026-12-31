// Package schema owns the library index providers shared by startup and
// archive verification. It depends only on persistence owners, so checking
// a staged database never constructs handlers or starts a server.
package schema

import (
	"brand-manager/internal/assets"
	"brand-manager/internal/assignments"
	"brand-manager/internal/brands"
	"brand-manager/internal/candidates"
	localdb "brand-manager/internal/database"
	"brand-manager/internal/styles"

	"github.com/vrooli/api-core/database"
)

// Library applies system infrastructure before the domain tables.
func Library() []database.SchemaProvider {
	return []database.SchemaProvider{
		database.SchemaProviderFunc(localdb.SystemSchema),
		database.SchemaProviderFunc(assets.Schema),
		database.SchemaProviderFunc(assignments.Schema),
		database.SchemaProviderFunc(brands.Schema),
		database.SchemaProviderFunc(candidates.Schema),
		database.SchemaProviderFunc(styles.Schema),
	}
}
