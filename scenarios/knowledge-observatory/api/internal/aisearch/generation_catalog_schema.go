package aisearch

import (
	_ "embed"

	pkg "github.com/vrooli/ai-go/search"
)

//go:embed generation_catalog_schema.sql
var generationCatalogSchemaSQL string

// GenerationCatalogSchema returns the additive DDL for KO's Qdrant generation
// catalog. Boot schema registration can include it without making this adapter
// responsible for opening a database or selecting a path.
func GenerationCatalogSchema() string {
	return generationCatalogSchemaSQL + "\n" + pkg.SQLiteFleetAliasMutationBoundarySchema()
}
